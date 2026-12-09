package app

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"sort"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/virtualnet"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

const bridgeOwner = "clusterdesk.local/bridge-definition"
const bridgeManager = "cluster-desk-bridge"
const bridgeVersion = "k8s.cni.cncf.io/v1"

type bridgeDefinition = virtualnet.Definition

func bridgeConfig(ns, name, device string) string { return networkConfig(ns, name, device, nil, false) }
func networkConfig(ns, name, device string, vlan *int, modern bool) string {
	cfg := map[string]any{"cniVersion": "0.3.1", "type": "bridge", "name": "desk." + ns + "." + name, "bridge": device}
	if modern {
		cfg["disableContainerInterface"] = true
	} else {
		cfg["ipam"] = struct{}{}
	}
	if vlan != nil && *vlan > 0 {
		cfg["vlan"] = *vlan
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}
func bridgeNotes(subnet string, hosts []string) map[string]string {
	m := map[string]string{}
	if subnet != "" {
		m[virtualnet.Subnet] = subnet
	}
	if len(hosts) > 0 {
		m[virtualnet.Hosts] = strings.Join(hosts, ",")
	}
	return m
}
func describeBridge(obj *bridgeDefinition) client.BridgeNetwork {
	m := obj.Metadata
	row := virtualnet.Describe(obj)
	if row.Issue != "" {
		return row
	}
	managed := false
	for _, field := range m.ManagedFields {
		if field.Manager == bridgeManager && field.Subresource == "" {
			managed = true
		}
	}
	row.Managed = managed && len(m.Labels) == 1 && m.Labels[bridgeOwner] == "v1" &&
		m.DeletionTimestamp == nil && len(m.OwnerReferences) == 0 && len(m.Finalizers) == 0 &&
		maps.Equal(m.Annotations, bridgeNotes(row.Subnet, row.Hosts)) && kube.Label(m.Name) && m.UID != "" && m.ResourceVersion != "" &&
		(obj.Spec.Config == networkConfig(m.Namespace, m.Name, row.Bridge, row.Vlan, true) || obj.Spec.Config == bridgeConfig(m.Namespace, m.Name, row.Bridge))
	return row
}
func (s *Server) bridgeManifest(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	return s.handleBridges(w, r, c, true)
}
func (s *Server) bridgeNetworks(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	return s.handleBridges(w, r, c, false)
}
func (s *Server) handleBridges(w http.ResponseWriter, r *http.Request, c *http.Client, preview bool) error {
	ctx := r.Context()
	q := runtimeReview{base: s.Cluster.Base, ns: r.PathValue("ns"), http: c}
	path := "/apis/" + bridgeVersion + "/namespaces/" + q.ns + "/network-attachment-definitions"
	if q.ns == "" && r.Method == http.MethodGet {
		path = "/apis/" + bridgeVersion + "/network-attachment-definitions"
	}
	switch r.Method {
	case http.MethodGet:
		report := client.BridgeInventory{Available: true, Items: []client.BridgeNetwork{}}
		err := corePages(ctx, &q, path, func(obj *bridgeDefinition) {
			if (obj.Metadata.Namespace == q.ns || q.ns == "" && kube.Label(obj.Metadata.Namespace)) && kube.Name(obj.Metadata.Name) && obj.Metadata.UID != "" && obj.Metadata.ResourceVersion != "" {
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
		sort.Slice(report.Items, func(i, j int) bool {
			a, b := report.Items[i], report.Items[j]
			if a.Namespace != b.Namespace {
				return a.Namespace < b.Namespace
			}
			return a.Name < b.Name
		})
		output(w, 200, report)
	case http.MethodPost:
		var in client.BridgeCreate
		if err := decode(w, r, &in); err != nil {
			return err
		}

		if !kube.Label(in.Name) || !virtualnet.ValidBridge(in.Bridge) || !virtualnet.ValidMetadata(in.Subnet, in.Hosts) || in.Vlan != nil && (*in.Vlan < 0 || *in.Vlan > 4094) || !preview && (in.ConfirmNamespace != q.ns || !in.Acknowledge) {
			return kube.E(400, "Check the name, bridge, VLAN, subnet, host names and namespace confirmation.")
		}
		obj := bridgeDefinition{APIVersion: bridgeVersion, Kind: "NetworkAttachmentDefinition", Metadata: meta.ObjectMeta{Namespace: q.ns, Name: in.Name, Labels: map[string]string{bridgeOwner: "v1"}}}
		obj.Metadata.Annotations = bridgeNotes(in.Subnet, in.Hosts)
		obj.Spec.Config = networkConfig(q.ns, in.Name, in.Bridge, in.Vlan, true)
		if preview {
			obj.Metadata.Labels = nil
			doc, err := yaml.Marshal(obj)
			if err != nil {
				return err
			}
			output(w, 200, client.BridgeManifest{Yaml: string(doc)})
			return nil
		}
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
