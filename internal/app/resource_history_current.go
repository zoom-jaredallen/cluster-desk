package app

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

type historyUsage struct {
	meta.TypeMeta   `json:",inline"`
	meta.ObjectMeta `json:"metadata"`
	Timestamp       meta.Time         `json:"timestamp"`
	Window          meta.Duration     `json:"window"`
	Usage           core.ResourceList `json:"usage"`
	Containers      []struct {
		Name  string            `json:"name"`
		Usage core.ResourceList `json:"usage"`
	} `json:"containers"`
}

func (s historySelection) current(ctx context.Context, api rest.Interface, target historyTarget, now time.Time) (*client.ResourceHistoryCurrent, string) {
	path := "/apis/metrics.k8s.io/v1beta1"
	kind := "NodeMetrics"
	if s.namespace != "" {
		path += "/namespaces/" + s.namespace + "/pods"
		kind = "PodMetrics"
	} else {
		path += "/nodes"
	}
	list := s.scope == "cluster" || s.scope == "namespace"
	if !list {
		path += "/" + s.name
	}
	req := api.Get().AbsPath(path)
	if list {
		req.Param("limit", strconv.Itoa(historyInventoryLimit))
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := req.DoRaw(ctx)
	if err != nil {
		return nil, storageReadState(err, false)
	}
	var items []historyUsage
	partial := false
	const version = "metrics.k8s.io/v1beta1"
	if list {
		var page struct {
			meta.TypeMeta `json:",inline"`
			meta.ListMeta `json:"metadata"`
			Items         []historyUsage `json:"items"`
		}
		if json.Unmarshal(data, &page) != nil || len(page.Items) > historyInventoryLimit ||
			page.APIVersion != version || page.Kind != kind+"List" {
			return nil, "unavailable"
		}
		items, partial = page.Items, page.Continue != "" || target.truncated
	} else {
		var item historyUsage
		if json.Unmarshal(data, &item) != nil || item.APIVersion != version || item.Kind != kind {
			return nil, "unavailable"
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		if partial || len(target.nodes) > 0 {
			return nil, "unavailable"
		}
		return nil, "empty"
	}
	seen := make(map[string]struct{}, len(items))
	cpu, memory := 0.0, 0.0
	hasCPU, hasMemory := false, false
	var oldest time.Time
	for _, item := range items {
		if item.Namespace != s.namespace || !list && item.Name != s.name || !historyValidReading(item, now) {
			partial = true
			continue
		}
		var identity historyIdentity
		switch s.scope {
		case "cluster":
			var exists bool
			if identity, exists = target.nodes[item.Name]; !exists {
				partial = true
				continue
			}
		case "namespace":
			identity.created = target.identity.GetCreationTimestamp().Time
		default:
			identity = historyIdentity{
				uid: string(target.identity.GetUID()), created: target.identity.GetCreationTimestamp().Time,
			}
		}
		if _, duplicate := seen[item.Name]; duplicate || !historyMatchesReading(item, identity) {
			partial = true
			continue
		}
		seen[item.Name] = struct{}{}
		c, m := historyReading(item, kind == "PodMetrics")
		if c == nil || m == nil {
			partial = true
		}
		if c == nil && m == nil {
			continue
		}
		if c != nil {
			cpu, hasCPU = cpu+*c, true
		}
		if m != nil {
			memory, hasMemory = memory+*m, true
		}
		if oldest.IsZero() || item.Timestamp.Time.Before(oldest) {
			oldest = item.Timestamp.Time
		}
	}
	if !hasCPU && !hasMemory {
		return nil, "unavailable"
	}
	out := &client.ResourceHistoryCurrent{Timestamp: historyTime(oldest)}
	if hasCPU {
		out.CPU = &cpu
	}
	if hasMemory {
		out.Memory = &memory
	}
	switch {
	case partial || s.scope == "cluster" && len(seen) < len(target.nodes):
		return out, "partial"
	case now.Sub(oldest) > 2*time.Minute:
		return out, "stale"
	default:
		return out, "available"
	}
}

func historyAmount(resources core.ResourceList, name core.ResourceName) *float64 {
	quantity, ok := resources[name]
	if !ok {
		return nil
	}
	value := quantity.AsApproximateFloat64()
	if !historyFinite(value) {
		return nil
	}
	return &value
}

func historyValidReading(item historyUsage, now time.Time) bool {
	return kube.Name(item.Name) && !item.Timestamp.IsZero() && !item.Timestamp.Time.After(now.Add(30*time.Second)) &&
		item.Window.Duration > 0 && item.Window.Duration <= 5*time.Minute
}

func historyMatchesReading(item historyUsage, identity historyIdentity) bool {
	if item.UID != "" && identity.uid != "" {
		return string(item.UID) == identity.uid
	}
	return !identity.created.IsZero() && !item.Timestamp.Add(-item.Window.Duration).Before(identity.created)
}

func historyReading(item historyUsage, pod bool) (cpu, memory *float64) {
	if !pod {
		return historyAmount(item.Usage, core.ResourceCPU), historyAmount(item.Usage, core.ResourceMemory)
	}
	if len(item.Containers) == 0 || len(item.Containers) > 256 {
		return nil, nil
	}
	totalCPU, totalMemory := 0.0, 0.0
	hasCPU, hasMemory := true, true
	seen := make(map[string]struct{}, len(item.Containers))
	for _, container := range item.Containers {
		_, duplicate := seen[container.Name]
		if !kube.Name(container.Name) || duplicate {
			return nil, nil
		}
		seen[container.Name] = struct{}{}
		c := historyAmount(container.Usage, core.ResourceCPU)
		m := historyAmount(container.Usage, core.ResourceMemory)
		if c != nil {
			totalCPU += *c
		} else {
			hasCPU = false
		}
		if m != nil {
			totalMemory += *m
		} else {
			hasMemory = false
		}
	}
	if hasCPU && historyFinite(totalCPU) {
		cpu = &totalCPU
	}
	if hasMemory && historyFinite(totalMemory) {
		memory = &totalMemory
	}
	return cpu, memory
}

func historyFinite(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0)
}
