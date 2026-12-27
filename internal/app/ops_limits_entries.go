package app

import (
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

var policyQuantitySyntax = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)(m|Ki|[MGTPE]i?|k|[eE][+-]?[0-9]{1,2})?$`)

func policyQuotaUnit(name string) string {
	if class, ok := strings.CutSuffix(name, setupClassSuffix); ok && storageValidName(class) && len(validation.IsQualifiedName(name)) == 0 {
		return "bytes"
	}
	switch name {
	case "cpu", "requests.cpu", "limits.cpu":
		return "cpu"
	case "memory", "requests.memory", "limits.memory", "requests.storage", "requests.ephemeral-storage", "limits.ephemeral-storage":
		return "bytes"
	case "pods", "services", "services.nodeports", "services.loadbalancers", "persistentvolumeclaims", "configmaps", "secrets", "replicationcontrollers", "resourcequotas":
		return "count"
	}
	return ""
}

func policyRangeUnit(kind, field, name string) string {
	switch kind {
	case "Container", "Pod":
		if !slices.Contains([]string{"cpu", "memory"}, name) {
			break
		}
		switch field {
		case "maxLimitRequestRatio":
			return "ratio"
		case "default", "defaultRequest":
			if kind != "Container" {
				break
			}
			fallthrough
		case "min", "max":
			return policyQuotaUnit(name)
		}
	case "PersistentVolumeClaim":
		if name == "storage" && (field == "min" || field == "max") {
			return "bytes"
		}
	}
	return ""
}

func policyQuantity(raw, unit string) (resource.Quantity, error) {
	invalid := kube.E(http.StatusBadRequest, "Enter a supported non-negative quantity. CPUs use whole millicores, memory and storage use whole bytes, counts use whole numbers, and ratios start at 1.")
	var empty resource.Quantity
	if len(raw) == 0 || len(raw) > 32 {
		return empty, invalid
	}
	part := policyQuantitySyntax.FindStringSubmatch(raw)
	if part == nil {
		return empty, invalid
	}
	mantissa, suffix := part[1], part[2]
	whole, fraction, _ := strings.Cut(mantissa, ".")
	if suffix == "m" && unit != "cpu" || (unit == "count" || unit == "ratio") && suffix != "" || unit == "count" && fraction != "" {
		return empty, invalid
	}
	coefficient, ok := new(big.Int).SetString(whole+fraction, 10)
	if !ok {
		return empty, invalid
	}
	scale := -len(fraction)
	binaryPower := strings.Index("KMGTPE", strings.TrimSuffix(suffix, "i")) + 1
	switch {
	case strings.HasSuffix(suffix, "i"):
		if unit != "bytes" {
			return empty, invalid
		}
		coefficient.Lsh(coefficient, uint(10*binaryPower))
	case len(suffix) >= 2:
		exponent, err := strconv.Atoi(suffix[1:])
		if err != nil || exponent < -18 || exponent > 18 {
			return empty, invalid
		}
		scale += exponent
	case suffix == "m":
		scale -= 3
	case suffix != "":
		if unit != "bytes" {
			return empty, invalid
		}
		scale += 3 * (strings.Index("kMGTPE", suffix) + 1)
	}
	if unit == "cpu" || unit == "ratio" {
		scale += 3
	}
	// Bound before ParseQuantity can round or clamp a value. Work in the
	// smallest supported unit and require an exact non-negative integer.
	multiplier := func(power int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(power)), nil) }
	if scale >= 0 {
		coefficient.Mul(coefficient, multiplier(scale))
	} else {
		remainder := new(big.Int)
		coefficient.QuoRem(coefficient, multiplier(-scale), remainder)
		if remainder.Sign() != 0 {
			return empty, invalid
		}
	}
	if !coefficient.IsInt64() || unit == "ratio" && coefficient.Int64() < 1000 {
		return empty, invalid
	}
	want := resource.NewQuantity(coefficient.Int64(), resource.DecimalSI)
	if unit == "cpu" || unit == "ratio" {
		want = resource.NewMilliQuantity(coefficient.Int64(), resource.DecimalSI)
	}
	parsed, err := resource.ParseQuantity(raw)
	if err != nil || parsed.Cmp(*want) != 0 {
		return empty, invalid
	}
	return parsed, nil
}

type policyEntryKey struct{ Type, Field, Resource string }

type policyEdit struct {
	policyEntryKey
	quantity resource.Quantity
}

func validatePolicyChange(in client.NamespacePolicyChange) ([]policyEdit, error) {
	bad := kube.E(http.StatusBadRequest, "Select a valid policy kind, name and action, and provide the required policy fields.")
	if !storageValidName(in.Name) || in.Kind != policyQuota && in.Kind != policyRange || len(in.TargetUid) > 128 || len(in.TargetRevision) > 128 {
		return nil, bad
	}
	switch in.Action {
	case "create":
		if in.TargetUid != "" || in.TargetRevision != "" {
			return nil, bad
		}
	case "update", "delete":
		if in.TargetUid == "" || in.TargetRevision == "" {
			return nil, bad
		}
	default:
		return nil, bad
	}
	if in.Action == "delete" {
		if len(in.Entries) != 0 {
			return nil, bad
		}
		return nil, nil
	}
	if len(in.Entries) == 0 || len(in.Entries) > 32 {
		return nil, bad
	}
	edits := make([]policyEdit, 0, len(in.Entries))
	seen := map[policyEntryKey]bool{}
	for _, e := range in.Entries {
		key := policyEntryKey{e.Type, e.Field, e.Resource}
		unit := ""
		if in.Kind == policyQuota && e.Type == "" && e.Field == "" {
			unit = policyQuotaUnit(e.Resource)
		} else if in.Kind == policyRange {
			unit = policyRangeUnit(e.Type, e.Field, e.Resource)
		}
		if unit == "" || seen[key] {
			return nil, kube.E(http.StatusBadRequest, "Use one value for each supported policy field and resource.")
		}
		q, err := policyQuantity(e.Value, unit)
		if err != nil {
			return nil, err
		}
		seen[key] = true
		edits = append(edits, policyEdit{key, q})
	}
	return edits, nil
}

func policyRangeFields(item *core.LimitRangeItem) map[string]*core.ResourceList {
	return map[string]*core.ResourceList{
		"min": &item.Min, "max": &item.Max, "default": &item.Default, "defaultRequest": &item.DefaultRequest,
		"maxLimitRequestRatio": &item.MaxLimitRequestRatio,
	}
}

func policyLimitEntries(items []core.LimitRangeItem) []client.NamespacePolicyEntry {
	out := []client.NamespacePolicyEntry{}
	for i := range items {
		kind := string(items[i].Type)
		if len(validation.IsQualifiedName(kind)) != 0 {
			continue
		}
		for field, values := range policyRangeFields(&items[i]) {
			for name, q := range *values {
				if len(validation.IsQualifiedName(string(name))) != 0 {
					continue
				}
				out = append(out, client.NamespacePolicyEntry{
					Type: kind, Field: field, Resource: string(name), Value: q.String(),
					Editable: policyBool(policyRangeUnit(kind, field, string(name)) != ""),
				})
			}
		}
	}
	slices.SortFunc(out, func(a, b client.NamespacePolicyEntry) int {
		return strings.Compare(a.Type+" "+a.Resource+" "+a.Field, b.Type+" "+b.Resource+" "+b.Field)
	})
	return out
}
