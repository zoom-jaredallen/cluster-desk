package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const bridgeOwner = "clusterdesk.local/bridge-definition"
const bridgeManager = "cluster-desk-bridge"
const bridgeVersion = "k8s.cni.cncf.io/v1"

var bridgeDevice = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,14}$`)

type bridgeDefinition struct {
	APIVersion string          `json:"apiVersion"`
	Kind       string          `json:"kind"`
	Metadata   meta.ObjectMeta `json:"metadata"`
	Spec       struct {
		Config string `json:"config"`
	} `json:"spec"`
}

// Restrict the CNI to a single, fixed layer-two bridge. No host addresses,
// routes, executable names, chained plugins or free-form configuration enter
// the request. Provisioning and validating host bridges stays with the operator.
func bridgeConfig(ns, name, device string) string {
	b, _ := json.Marshal(map[string]any{"cniVersion": "0.3.1", "type": "bridge", "name": "desk." + ns + "." + name, "bridge": device, "ipam": struct{}{}})
	return string(b)
}
func validBridge(device string) bool { return bridgeDevice.MatchString(device) && device != "lo" }
func describeBridge(obj *bridgeDefinition) client.BridgeNetwork {
	m := obj.Metadata
	plugin, _ := pluginSummary(obj.Spec.Config)
	row := client.BridgeNetwork{Name: m.Name, UID: string(m.UID), ResourceVersion: m.ResourceVersion, Plugin: plugin}
	var cfg struct{ Bridge string }
	if plugin != "bridge" || json.Unmarshal([]byte(obj.Spec.Config), &cfg) != nil || !validBridge(cfg.Bridge) {
		return row
	}
	row.Bridge = cfg.Bridge
	managed := false
	for _, field := range m.ManagedFields {
		if field.Manager == bridgeManager && field.Subresource == "" {
			managed = true
		}
	}
	row.Managed = managed && len(m.Labels) == 1 && m.Labels[bridgeOwner] == "v1" &&
		m.DeletionTimestamp == nil && len(m.OwnerReferences) == 0 && len(m.Finalizers) == 0 &&
		len(m.Annotations) == 0 && kube.Label(m.Name) && m.UID != "" && m.ResourceVersion != "" &&
		obj.Spec.Config == bridgeConfig(m.Namespace, m.Name, cfg.Bridge)
	return row
}
func (s *Server) bridgeNetworks(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx := r.Context()
	q := runtimeReview{base: s.Cluster.Base, ns: r.PathValue("ns"), http: c}
	path := "/apis/" + bridgeVersion + "/namespaces/" + q.ns + "/network-attachment-definitions"
	switch r.Method {
	case http.MethodGet:
		report := client.BridgeInventory{Available: true, Items: []client.BridgeNetwork{}}
		err := corePages(ctx, &q, path, func(obj *bridgeDefinition) {
			if obj.Metadata.Namespace == q.ns && kube.Name(obj.Metadata.Name) && obj.Metadata.UID != "" && obj.Metadata.ResourceVersion != "" {
				report.Items = append(report.Items, describeBridge(obj))
			}
		})
		if err != nil {
			var e *kube.Error
			if !errors.As(err, &e) || e.Code != 404 {
				return err
			}
			report.Available = false
			report.Items = []client.BridgeNetwork{}
		}
		sort.Slice(report.Items, func(i, j int) bool { return report.Items[i].Name < report.Items[j].Name })
		output(w, 200, report)
	case http.MethodPost:
		var in client.BridgeCreate
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if !kube.Label(in.Name) || !validBridge(in.Bridge) || in.ConfirmNamespace != q.ns || !in.Acknowledge {
			return kube.E(400, "Check the network name, bridge and namespace confirmation.")
		}
		obj := bridgeDefinition{APIVersion: bridgeVersion, Kind: "NetworkAttachmentDefinition", Metadata: meta.ObjectMeta{Namespace: q.ns, Name: in.Name, Labels: map[string]string{bridgeOwner: "v1"}}}
		obj.Spec.Config = bridgeConfig(q.ns, in.Name, in.Bridge)
		if err := kube.JSON(ctx, c, "POST", q.base+path+"?fieldManager="+bridgeManager, "application/json", &obj, nil); err != nil {
			return err
		}
		created(w, in.Name)
		w.WriteHeader(201)
	case http.MethodDelete:
		var in client.BridgeRemoval
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if !kube.Label(in.Name) || in.ConfirmName != in.Name || !in.Acknowledge || in.UID == "" || in.ResourceVersion == "" {
			return kube.E(400, "Confirm the exact network and review external consumers.")
		}
		var obj bridgeDefinition
		uri := q.base + path + "/" + in.Name
		if err := kube.JSON(ctx, c, "GET", uri, "", nil, &obj); err != nil {
			return err
		}
		current := describeBridge(&obj)
		if !current.Managed || obj.Metadata.Namespace != q.ns || current.Name != in.Name || current.UID != in.UID || current.ResourceVersion != in.ResourceVersion {
			return kube.E(409, "Ownership or configuration changed. Refresh the network inventory.")
		}
		if err := q.checkBridgeConsumers(ctx, in.Name); err != nil {
			return err
		}
		policy := meta.DeletePropagationOrphan
		opts := meta.DeleteOptions{PropagationPolicy: &policy, Preconditions: &meta.Preconditions{UID: &obj.Metadata.UID, ResourceVersion: &obj.Metadata.ResourceVersion}}
		if err := kube.JSON(ctx, c, "DELETE", uri, "application/json", opts, nil); err != nil {
			return err
		}
		created(w, in.Name)
		w.WriteHeader(202)
	}
	return nil
}
