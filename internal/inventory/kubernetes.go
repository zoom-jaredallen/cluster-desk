package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

type ownerReference struct {
	UID, APIVersion, Kind string
	Controller            bool
}
type volume struct {
	DataVolume            struct{ Name string }
	PersistentVolumeClaim struct{ ClaimName string }
}
type storageSpec struct {
	VolumeMode       string
	StorageClassName string
	Resources        struct{ Requests struct{ Storage string } }
}

// Decode only the fields the UI may return, never the whole object to a generic
// map. Kubernetes may include unrelated template details and annotations.
type object struct {
	Metadata struct {
		Name, Namespace, UID string
		Labels               struct {
			FluxName      string `json:"kustomize.toolkit.fluxcd.io/name"`
			FluxNamespace string `json:"kustomize.toolkit.fluxcd.io/namespace"`
			Application   string `json:"app.kubernetes.io/name"`
			App           string `json:"app"`
		}
		OwnerReferences []ownerReference
		Annotations     struct {
			Format string `json:"clusterdesk.local/format"`
		}
	}
	Spec struct {
		RunStrategy  string
		Architecture string
		Domain       bootDomain
		Template     struct {
			Spec struct {
				Architecture string
				Networks     []struct {
					Pod    *struct{}
					Multus *struct{ NetworkName string }
				}
				Volumes []volume
				Domain  bootDomain
			}
		}
		Storage, PVC *storageSpec
		Source       struct{ Blank, HTTP, Registry, PVC *struct{} }
	}
	Status struct {
		NodeName, Phase, PrintableStatus, Progress string
		Ready, Created                             bool
		StateChangeRequests                        []struct{}
		Interfaces                                 []struct {
			Name, InterfaceName, IPAddress, MAC, InfoSource string
			IPAddresses                                     []string
		}
		NodeInfo              struct{ Architecture string }
		Capacity, Allocatable map[string]string
	}
	Usage map[string]string
}
type listResult struct {
	cursor string
	status int
	items  []*object
	err    error
}

func listPage(ctx context.Context, c *http.Client, endpoint, cursor string, limit int) listResult {
	// Let the decoder grow a slice of pointers instead of repeatedly copying
	// every wide object. Empty and short pages pay only for actual rows.
	var items []*object
	r := decodePage(ctx, c, endpoint, cursor, limit, &items)
	for i, item := range items {
		if item == nil {
			// Preserve the zero value previously decoded for a JSON null.
			items[i] = &object{}
		}
	}
	r.items = items
	return r
}

func decodePage[T any](ctx context.Context, c *http.Client, endpoint, cursor string, limit int, items *[]T) listResult {
	params := url.Values{"limit": {strconv.Itoa(limit)}}
	if cursor != "" {
		params.Set("continue", cursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return listResult{err: err}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return listResult{err: err}
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return listResult{status: resp.StatusCode}
	}
	var result struct {
		Metadata struct{ Continue string }
		Items    []T
	}
	result.Items = (*items)[:0]
	err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&result)
	resp.Body.Close()
	if err != nil {
		return listResult{err: err}
	}

	if cursor != "" && result.Metadata.Continue == cursor {
		return listResult{err: errors.New("API returned a repeated list cursor")}
	}
	*items = result.Items
	return listResult{status: 200, cursor: result.Metadata.Continue}
}

func list(ctx context.Context, c *http.Client, endpoint string) listResult {
	items := []*object{}
	cursor := ""
	for page := 0; page < 100; page++ {
		result := listPage(ctx, c, endpoint, cursor, 100)
		if result.err != nil || result.status != 200 {
			return result
		}
		if result.items == nil {
			return listResult{err: errors.New("inventory response is missing items")}
		}
		if page == 0 {
			items = result.items
		} else {
			items = append(items, result.items...)
		}
		cursor = result.cursor
		if cursor == "" {
			return listResult{status: 200, items: items}
		}
	}
	return listResult{err: errors.New("inventory list exceeds 100 pages; select a smaller namespace")}
}

var quantityRE = regexp.MustCompile(`^([+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?)(n|u|m|k|M|G|T|P|E|Ki|Mi|Gi|Ti|Pi|Ei)?$`)
var units = map[string]float64{"": 1, "n": 1e-9, "u": 1e-6, "m": 1e-3, "k": 1e3, "M": 1e6, "G": 1e9, "T": 1e12, "P": 1e15, "E": 1e18, "Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30, "Ti": 1 << 40, "Pi": 1 << 50, "Ei": 1 << 60}

func quantity(q string, divisor float64) *float64 {
	value, ok := quantityValue(q, divisor)
	if !ok {
		return nil
	}
	return &value
}

func quantityValue(q string, divisor float64) (float64, bool) {
	m := quantityRE.FindStringSubmatch(q)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	result := n * units[m[2]] / divisor
	if math.IsInf(result, 0) || math.IsNaN(result) {
		return 0, false
	}
	return result, true
}
