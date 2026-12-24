package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
	virt "kubevirt.io/api/core/v1"
)

const serviceVMLabel = "clusterdesk.local/vm-uid"
const serviceManager = "app.kubernetes.io/managed-by"

type guestServices struct {
	base, ns, name string
	http           *http.Client
	vm             virt.VirtualMachine
	instance       *virt.VirtualMachineInstance
	report         client.VMServices
}

func missingServiceObject(err error) bool {
	var e *kube.Error
	return errors.As(err, &e) && e.Code == 404
}

func (s *Server) vmServices(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	q := guestServices{base: s.Cluster.Base, ns: r.PathValue("ns"), name: r.PathValue("name"), http: c}
	ctx := r.Context()
	if err := q.load(ctx, uid); err != nil {
		return err
	}
	switch r.Method {
	case http.MethodGet:
		if err := q.inventory(ctx); err != nil {
			return err
		}
		output(w, 200, q.report)
	case http.MethodPost:
		var in client.VMPublishService
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if err := q.publish(ctx, in); err != nil {
			return err
		}
		w.WriteHeader(http.StatusCreated)
	case http.MethodDelete:
		var in client.VMWithdrawService
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if err := q.withdraw(ctx, in); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
	}
	return nil
}

func (q *guestServices) load(ctx context.Context, uid string) error {
	if err := kube.ReadVM(ctx, q.http, q.base, q.ns, q.name, &q.vm); err != nil {
		return err
	}
	vm := &q.vm
	if string(vm.UID) != uid || vm.ResourceVersion == "" || vm.Name != q.name || vm.Namespace != q.ns || vm.DeletionTimestamp != nil {
		return kube.E(409, "The VM changed. Refresh service access.")
	}
	q.report = client.VMServices{ResourceVersion: vm.ResourceVersion, Services: []client.VMService{}}
	core, err := kube.Core(q.base, q.http)
	if err != nil {
		return err
	}
	i, err := core.VirtualMachineInstances(q.ns).Get(ctx, q.name, meta.GetOptions{})
	if err != nil && !missingServiceObject(kube.SDKError(err)) {
		return kube.SDKError(err)
	}
	if err == nil {
		o := meta.GetControllerOf(i)
		if o == nil || o.APIVersion != "kubevirt.io/v1" || o.Kind != "VirtualMachine" ||
			o.Name != q.name || o.UID != vm.UID || i.UID == "" || i.Name != q.name || i.Namespace != q.ns {
			return kube.E(409, "The running instance does not belong to the reviewed VM.")
		}
		q.instance = i
		q.report.InstanceUID = string(i.UID)
		q.report.Node = i.Status.NodeName
	}
	q.report.PublishReason = q.publishReason()
	return nil
}

func (q *guestServices) publishReason() string {
	vm := &q.vm
	if vm.Spec.Template == nil {
		return "Wait for a complete VM template."
	}
	if len(vm.Status.StateChangeRequests) > 0 || vm.Status.RestoreInProgress != nil || vm.Status.SnapshotInProgress != nil {
		return "Wait for the current VM operation to finish."
	}
	if q.instance != nil {
		migration := q.instance.Status.MigrationState
		if q.instance.DeletionTimestamp != nil || q.instance.Status.Phase != virt.Running ||
			(migration != nil && !migration.Completed) {
			return "Wait for a running instance with no migration in progress."
		}
		if _, ok := podInterface(&q.instance.Spec); !ok {
			return "Publishing requires a supported primary pod network."
		}
		return ""
	}
	strategy, err := vm.RunStrategy()
	if err != nil || (strategy != virt.RunStrategyManual && strategy != virt.RunStrategyHalted) ||
		vm.Status.PrintableStatus != "Stopped" || vm.Status.Ready || vm.Status.Created {
		return "Wait for a running guest or stop the VM with Manual or Halted strategy."
	}
	if meta.GetControllerOf(vm) != nil {
		return "Configure persistent access through the owning controller."
	}
	if len(validation.IsValidLabelValue(q.name)) != 0 {
		return "Start this VM to publish temporary access. Its name exceeds the persistent selector limit."
	}
	id := vm.Spec.Template.ObjectMeta.Labels[serviceVMLabel]
	if id != "" && id != string(vm.UID) {
		return "The template has another VM’s access label. Resolve the label in the source manifest first."
	}
	// Both publication routes may reuse an existing identity, but only the
	// source of an externally managed template may add one.
	if id == "" && (externallyManaged(vm.ObjectMeta) || externallyManaged(vm.Spec.Template.ObjectMeta)) {
		return "Review the persistent identity in the VM source."
	}
	if _, ok := podInterface(&vm.Spec.Template.Spec); !ok {
		return "Publishing requires a supported primary pod network."
	}
	return ""
}

// Implicit pod networking is valid before KubeVirt defaults the template.
func podInterface(spec *virt.VirtualMachineInstanceSpec) ([]virt.Port, bool) {
	d := spec.Domain.Devices
	if len(spec.Networks) == 0 && len(d.Interfaces) == 0 {
		return nil, d.AutoattachPodInterface == nil || *d.AutoattachPodInterface
	}
	for _, n := range spec.Networks {
		if n.Pod == nil {
			continue
		}
		for _, i := range d.Interfaces {
			if i.Name == n.Name && (i.Masquerade != nil || i.Bridge != nil) && i.State != "absent" {
				return i.Ports, true
			}
		}
	}
	return nil, false
}

func (q *guestServices) path() string { return "/api/v1/namespaces/" + q.ns + "/services" }
func (q *guestServices) binding(temporary bool) (meta.OwnerReference, map[string]string) {
	o := meta.OwnerReference{APIVersion: "kubevirt.io/v1", Kind: "VirtualMachine", Name: q.name, UID: q.vm.UID}
	selector := map[string]string{serviceVMLabel: string(q.vm.UID), virt.VirtualMachineInstanceIDLabel: q.name}
	if temporary {
		o.Kind = "VirtualMachineInstance"
		o.UID = types.UID(q.report.InstanceUID)
		selector = map[string]string{virt.CreatedByLabel: q.report.InstanceUID}
	}
	return o, selector
}

func validServiceName(name string) bool { return len(validation.IsDNS1035Label(name)) == 0 }

func (q *guestServices) publish(ctx context.Context, in client.VMPublishService) error {
	if !validServiceName(in.Name) || in.ConfirmName != q.name || in.Port < 1 || in.Port > 65535 || in.TargetPort < 1 || in.TargetPort > 65535 ||
		!slices.Contains([]string{"TCP", "UDP"}, in.Protocol) || !slices.Contains([]string{"ClusterIP", "NodePort", "LoadBalancer"}, in.Type) {
		return kube.E(400, "Confirm the VM and provide a valid Service name, type, protocol and ports.")
	}
	if (in.Type != "ClusterIP") != in.AllowExternal {
		return kube.E(400, "Review and confirm external exposure for this Service type.")
	}
	if in.ResourceVersion != q.vm.ResourceVersion || in.InstanceUID != q.report.InstanceUID {
		return kube.E(409, "The VM or instance changed. Refresh and review service access.")
	}
	if q.report.PublishReason != "" {
		return kube.E(409, q.report.PublishReason)
	}
	temporary := q.instance != nil
	spec := &q.vm.Spec.Template.Spec
	if temporary {
		spec = &q.instance.Spec
	}
	ports, _ := podInterface(spec)
	if len(ports) > 0 && !slices.ContainsFunc(ports, func(p virt.Port) bool {
		return int(p.Port) == in.TargetPort && (strings.EqualFold(p.Protocol, in.Protocol) || p.Protocol == "" && in.Protocol == "TCP")
	}) {
		return kube.E(422, "The guest port and protocol are outside the primary interface’s declared ports.")
	}
	if !temporary && (in.AllowTemplateLabel == nil || !*in.AllowTemplateLabel) {
		return kube.E(400, "Confirm persistent access and the VM template label.")
	}
	if temporary && in.AllowTemplateLabel != nil && *in.AllowTemplateLabel {
		return kube.E(400, "Review this running instance for temporary access.")
	}
	owner, selector := q.binding(temporary)
	svc := v1.Service{
		TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: meta.ObjectMeta{
			Name: in.Name, Namespace: q.ns,
			Labels:          map[string]string{serviceManager: "cluster-desk", serviceVMLabel: string(q.vm.UID)},
			OwnerReferences: []meta.OwnerReference{owner},
		},
		Spec: v1.ServiceSpec{
			Type: v1.ServiceType(in.Type), Selector: selector,
			Ports: []v1.ServicePort{{
				Name: "guest", Protocol: v1.Protocol(in.Protocol),
				Port: int32(in.Port), TargetPort: intstr.FromInt(in.TargetPort),
			}},
		},
	}
	patched := false
	if !temporary && q.vm.Spec.Template.ObjectMeta.Labels[serviceVMLabel] != string(q.vm.UID) {
		// Avoid changing a stopped template for an already occupied name. The
		// subsequent create is still create-only if the name races another writer.
		err := kube.JSON(ctx, q.http, "GET", q.base+q.path()+"/"+in.Name, "", nil, nil)
		if err == nil {
			return kube.E(409, "This Service name is already in use.")
		}
		if !missingServiceObject(err) {
			return err
		}
		templateMeta := map[string]any{"labels": map[string]string{serviceVMLabel: string(q.vm.UID)}}
		patch := map[string]any{
			"metadata": map[string]any{"uid": q.vm.UID, "resourceVersion": q.vm.ResourceVersion},
			"spec":     map[string]any{"template": map[string]any{"metadata": templateMeta}},
		}
		if err := kube.PatchVM(ctx, q.http, q.base, q.ns, q.name, types.MergePatchType, patch); err != nil {
			return err
		}
		patched = true
	}
	err := kube.JSON(ctx, q.http, "POST", q.base+q.path(), "application/json", svc, nil)
	if err != nil && patched {
		code := 502
		var upstream *kube.Error
		if errors.As(err, &upstream) {
			code = upstream.Code
		}
		return kube.E(code, "The VM label was saved. Service creation was not confirmed. Refresh and check the name, quota and permissions before retrying.")
	}
	return err
}

func (q *guestServices) ownership(s *v1.Service) (string, bool) {
	if s.Namespace != q.ns || !validServiceName(s.Name) || s.UID == "" || s.ResourceVersion == "" ||
		lbExternal(s) || !lbSupported(s) || s.Labels[serviceManager] != "cluster-desk" ||
		s.Labels[serviceVMLabel] != string(q.vm.UID) || len(s.OwnerReferences) != 1 ||
		len(s.Spec.Ports) != 1 || s.Spec.Ports[0].Name != "guest" {
		return "", false
	}
	ref := s.OwnerReferences[0]
	temporary := ref.Kind == "VirtualMachineInstance"
	owner, selector := q.binding(temporary)
	if owner.UID == "" || ref.APIVersion != owner.APIVersion || ref.Kind != owner.Kind ||
		ref.Name != owner.Name || ref.UID != owner.UID || (ref.Controller != nil && *ref.Controller) ||
		!maps.Equal(selector, s.Spec.Selector) {
		return "", false
	}
	if temporary {
		return "instance", true
	}
	return "vm", true
}

func (q *guestServices) withdraw(ctx context.Context, in client.VMWithdrawService) error {
	if !validServiceName(in.Name) || in.ConfirmName != in.Name || in.ServiceUID == "" || in.ServiceVersion == "" {
		return kube.E(400, "Confirm the exact Service name and reviewed identity.")
	}
	if in.ResourceVersion != q.vm.ResourceVersion {
		return kube.E(409, "The VM changed. Refresh and review service access.")
	}
	path := q.base + q.path() + "/" + in.Name
	var svc v1.Service
	if err := kube.JSON(ctx, q.http, "GET", path, "", nil, &svc); err != nil {
		return err
	}
	if _, ok := q.ownership(&svc); !ok || svc.Name != in.Name || string(svc.UID) != in.ServiceUID || svc.ResourceVersion != in.ServiceVersion {
		return kube.E(409, "The Service changed or its ownership cannot be verified. Refresh and review it.")
	}
	options := meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &svc.UID, ResourceVersion: &svc.ResourceVersion}}
	return kube.JSON(ctx, q.http, "DELETE", path, "application/json", options, nil)
}

func (q *guestServices) inventory(ctx context.Context) error {
	byName := map[string]int{}
	params := url.Values{"labelSelector": {serviceManager + "=cluster-desk," + serviceVMLabel + "=" + string(q.vm.UID)}}
	err := runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
		params.Set("limit", "100")
		params.Set("continue", opts.Continue)
		var list v1.ServiceList
		if err := kube.JSON(ctx, q.http, "GET", q.base+q.path()+"?"+params.Encode(), "", nil, &list); err != nil {
			return "", err
		}
		if list.Items == nil || int64(len(list.Items)) > opts.Limit {
			return "", kube.E(502, "Incomplete Service inventory")
		}
		for _, svc := range list.Items {
			if svc.Namespace != q.ns || svc.Labels[serviceManager] != "cluster-desk" || svc.Labels[serviceVMLabel] != string(q.vm.UID) {
				continue
			}
			lifetime, ok := q.ownership(&svc)
			if len(svc.Spec.Ports) != 1 {
				continue
			}
			p := svc.Spec.Ports[0]
			if p.TargetPort.IntVal < 1 || (p.Protocol != "TCP" && p.Protocol != "UDP") ||
				!slices.Contains([]v1.ServiceType{"ClusterIP", "NodePort", "LoadBalancer"}, svc.Spec.Type) {
				continue
			}
			row := client.VMService{
				Name: svc.Name, UID: string(svc.UID), ResourceVersion: svc.ResourceVersion,
				Type: string(svc.Spec.Type), Protocol: string(p.Protocol), Port: int(p.Port),
				TargetPort: int(p.TargetPort.IntVal), ClusterIP: svc.Spec.ClusterIP,
				Lifetime: lifetime, ExternalAddresses: []string{},
			}
			if !ok {
				row.RemovalReason = "Ownership changed or deletion is in progress. Inspect the Service in Kubernetes."
			}
			if p.NodePort > 0 {
				n := int(p.NodePort)
				row.NodePort = &n
			}
			for _, ingress := range svc.Status.LoadBalancer.Ingress {
				if ingress.IP != "" {
					row.ExternalAddresses = append(row.ExternalAddresses, ingress.IP)
				}
				if ingress.Hostname != "" {
					row.ExternalAddresses = append(row.ExternalAddresses, ingress.Hostname)
				}
			}
			q.report.Services = append(q.report.Services, row)
		}
		return list.Continue, nil
	})
	if err != nil || len(q.report.Services) == 0 {
		return err
	}
	rows := q.report.Services
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	counts := make([]int, len(rows))
	for i, row := range rows {
		byName[row.Name] = i
	}
	// Request only the selected Services' slices. Batch names to keep query
	// strings short and discard partial counts when a page fails.
	for batch := range slices.Chunk(rows, 40) {
		names := make([]string, len(batch))
		for i, row := range batch {
			names[i] = row.Name
		}
		err = runtimePages(ctx, func(opts meta.ListOptions) (string, error) {
			params := url.Values{
				"limit": {"100"}, "continue": {opts.Continue},
				"labelSelector": {discovery.LabelServiceName + " in (" + strings.Join(names, ",") + ")"},
			}
			var list discovery.EndpointSliceList
			uri := q.base + "/apis/discovery.k8s.io/v1/namespaces/" + q.ns + "/endpointslices?" + params.Encode()
			if err := kube.JSON(ctx, q.http, "GET", uri, "", nil, &list); err != nil {
				return "", err
			}
			if list.Items == nil || int64(len(list.Items)) > opts.Limit {
				return "", kube.E(502, "Incomplete endpoint inventory")
			}
			for i := range list.Items {
				slice := &list.Items[i]
				owner := meta.GetControllerOf(slice)
				i, ok := byName[slice.Labels[discovery.LabelServiceName]]
				if !ok || owner == nil || owner.APIVersion != "v1" || owner.Kind != "Service" ||
					owner.Name != rows[i].Name || string(owner.UID) != rows[i].UID {
					continue
				}
				for _, e := range slice.Endpoints {
					if e.Conditions.Ready != nil && *e.Conditions.Ready && (e.Conditions.Terminating == nil || !*e.Conditions.Terminating) {
						counts[i]++
					}
				}
			}
			return list.Continue, nil
		})
		if err != nil {
			q.report.EndpointWarning = "Endpoint readiness is unavailable. Check permission to list EndpointSlices."
			return nil
		}
	}
	for i := range rows {
		rows[i].ReadyEndpoints = &counts[i]
	}
	return nil
}
