package app

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	strict "sigs.k8s.io/json"
)

const (
	setupName        = "cluster-desk-profile"
	setupAnnotation  = "clusterdesk.local/namespace-setup"
	setupClassSuffix = ".storageclass.storage.k8s.io/requests.storage"
)

var setupQuotaKeys = []string{"requests.cpu", "requests.memory", "requests.storage", "services.loadbalancers"}

func (s *Server) registerNamespaceProfiles(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	setups := &namespaceSetups{server: s}
	if s.Desk != nil && s.Desk.db != nil {
		setups.db = s.Desk.db
	} else {
		setups.db, _ = state.Open("")
	}
	route("GET /api/v1/namespace-profiles", false, setups.list)
	route("POST /api/v1/namespace-setups/review", true, setups.handle)
	route("POST /api/v1/namespace-setups/apply", true, setups.handle)
	route("GET /api/v1/namespace-setups/{requestId}", false, setups.handle)
}

func (s *Server) setupAdmin(r *http.Request) bool {
	return s.writable(r) && (s.Mode != "managed" || s.Managed != nil && s.principal(r).role == "administrator")
}

func (s *namespaceSetups) list(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.server.setupAdmin(r) {
		return kube.E(403, "Namespace profiles require administrator access.")
	}
	items, err := s.server.namespaceProfiles()
	if err != nil {
		return err
	}
	output(w, 200, client.NamespaceProfileList{Items: items})
	return nil
}

// Reload on every request. A rotated mount must invalidate an outstanding
// confirmation even if an operator forgot to bump the public version.
func (s *Server) namespaceProfiles() ([]client.NamespaceProfile, error) {
	if s.NamespaceProfileDir == "" {
		quota := map[string]string{"requests.cpu": "2", "requests.memory": "4Gi", "requests.storage": "20Gi", "services.loadbalancers": "0"}
		return []client.NamespaceProfile{
			{Id: "development", Name: "Development", Version: "v3", Quota: quota, DefaultRequest: map[string]string{"cpu": "100m", "memory": "128Mi"}},
			{Id: "quota-only", Name: "Development · quota only", Version: "v3", Quota: maps.Clone(quota)},
		}, nil
	}
	invalid := kube.E(503, "Check the mounted namespace profiles.json configuration.")
	raw, err := imageProfileFile(s.NamespaceProfileDir, "profiles.json")
	if err != nil {
		return nil, invalid
	}
	var profiles []client.NamespaceProfile
	issues, err := strict.UnmarshalStrict(raw, &profiles)
	if err != nil || len(issues) > 0 || profiles == nil || len(profiles) > 32 {
		return nil, invalid
	}
	seen := map[string]bool{}
	for i := range profiles {
		p := &profiles[i]
		if !kube.Label(p.Id) || !kube.Label(p.Version) || seen[p.Id] || strings.TrimSpace(p.Name) == "" || len(p.Name) > 100 || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 || len(p.RegistryProfileIds) > 8 {
			return nil, invalid
		}
		seen[p.Id] = true
		for j, id := range p.RegistryProfileIds {
			if !kube.Label(id) || slices.Contains(p.RegistryProfileIds[:j], id) {
				return nil, invalid
			}
		}
		// Kubernetes derives omitted requests from default limits. Make this
		// visible before review, including in the catalog preview.
		for k, v := range p.DefaultLimit {
			if p.DefaultRequest == nil {
				p.DefaultRequest = map[string]string{}
			}
			if _, ok := p.DefaultRequest[k]; !ok {
				p.DefaultRequest[k] = v
			}
		}
		if _, err := profileRows(*p, nil); err != nil {
			return nil, invalid
		}
	}
	return profiles, nil
}

func profileRows(p client.NamespaceProfile, overrides map[string]string) ([]client.NamespaceSetupRow, error) {
	invalid := kube.E(400, "Use supported quota keys and non-negative quantities. Container requests must fit the default limits.")
	if len(p.Quota) == 0 || len(p.Quota) > 12 {
		return nil, invalid
	}
	for key := range overrides {
		if _, ok := p.Quota[key]; !ok {
			return nil, invalid
		}
	}
	keys := slices.Clone(setupQuotaKeys)
	for key := range p.Quota {
		if slices.Contains(setupQuotaKeys, key) {
			continue
		}
		class, ok := strings.CutSuffix(key, setupClassSuffix)
		if !ok || !storageValidName(class) || len(class+".storageclass.storage.k8s.io") > 253 {
			return nil, invalid
		}
		keys = append(keys, key)
	}
	slices.Sort(keys[len(setupQuotaKeys):])
	var rows []client.NamespaceSetupRow
	for _, key := range keys {
		raw, ok := p.Quota[key]
		if !ok {
			continue
		}
		if v, override := overrides[key]; override {
			raw = v
		}
		q, err := policyQuantity(raw, policyQuotaUnit(key))
		if err != nil {
			return nil, err
		}
		rows = append(rows, client.NamespaceSetupRow{Key: key, Proposed: q.String()})
	}
	for _, group := range []struct {
		prefix string
		values map[string]string
	}{{"defaultRequest", p.DefaultRequest}, {"defaultLimit", p.DefaultLimit}} {
		for _, key := range slices.Sorted(maps.Keys(group.values)) {
			if key != "cpu" && key != "memory" {
				return nil, invalid
			}
			q, err := policyQuantity(group.values[key], policyQuotaUnit(key))
			if err != nil {
				return nil, err
			}
			if group.prefix == "defaultLimit" {
				req, err := policyQuantity(p.DefaultRequest[key], policyQuotaUnit(key))
				if err != nil || req.Cmp(q) > 0 {
					return nil, invalid
				}
			}
			rows = append(rows, client.NamespaceSetupRow{Key: group.prefix + "." + key, Proposed: q.String()})
		}
	}
	return rows, nil
}

func setupEdits(rows []client.NamespaceSetupRow) (quota, limits []policyEdit) {
	for _, row := range rows {
		e := policyEdit{policyEntryKey: policyEntryKey{Resource: row.Key}, quantity: resource.MustParse(row.Proposed)}
		field, key, _ := strings.Cut(row.Key, ".")
		if field == "defaultRequest" || field == "defaultLimit" {
			if field == "defaultLimit" {
				field = "default"
			}
			e.Type, e.Field, e.Resource = string(core.LimitTypeContainer), field, key
			limits = append(limits, e)
		} else {
			quota = append(quota, e)
		}
	}
	return
}
