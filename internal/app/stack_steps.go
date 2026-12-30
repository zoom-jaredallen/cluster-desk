package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

func (q *stackRequest) prepare(in client.StackRequest) error {
	q.run = stackRun{NamespaceUID: q.nsUID, Action: in.Action, Bindings: map[string]string{}}
	if in.Action == "create" {
		if in.Draft == nil || in.OperationId != "" {
			return kube.E(400, "Choose a draft for this stack.")
		}
		d, err := normalizeStack(*in.Draft, q.ns)
		if err != nil {
			return err
		}
		q.run.Draft = d
	} else {
		if in.OperationId == "" || in.Action != "update" && in.Draft != nil {
			return kube.E(400, "Choose the operation to continue.")
		}
		prior, err := q.load(in.OperationId)
		if err != nil {
			return err
		}
		if prior.ID == "" {
			return kube.E(404, "No stack operation was found for this actor and namespace.")
		}
		var head string
		if err := q.db.View(func(tx state.Tx) error { head = string(tx.Get(state.Meta, q.head(prior))); return nil }); err != nil {
			return err
		}
		if head != q.prefix+prior.ID || prior.Phase == "retired" {
			return stackConflict()
		}
		q.before = prior
		q.run = prior
		q.run.Steps = slices.Clone(prior.Steps)
		q.run.Bindings = maps.Clone(prior.Bindings)
		q.run.Message = ""
		switch in.Action {
		case "update":
			if in.Draft == nil || prior.Action == "retire" {
				return kube.E(400, "Choose a completed stack and a draft with one changed image.")
			}
			report := q.observe(prior)
			if report.Phase != "complete" {
				return kube.E(409, "Wait for the preceding operation to complete before updating an image.")
			}
			q.run = prior
			q.run.Steps = slices.Clone(prior.Steps)
			q.run.Bindings = maps.Clone(prior.Bindings)
			q.run.Action = "update"
			if err := q.chooseUpdate(*in.Draft); err != nil {
				return err
			}
		case "retire":
			q.run.Action = "retire"
		case "resume":
			if prior.Phase == "complete" {
				return kube.E(409, "This stack operation is already complete.")
			}
		}
	}
	var err error
	q.objects, err = planStack(q.run.Draft, true)
	if err != nil {
		return err
	}
	if in.Action == "create" {
		for _, v := range q.run.Draft.Volumes {
			q.run.Steps = append(q.run.Steps, stackNewStep("PersistentVolumeClaim", v.Claim, v.Slot))
		}
		for _, id := range q.objects.order {
			name := q.objects.deployments[id].Name
			q.run.Steps = append(q.run.Steps, stackNewStep("Deployment", name, id))
			if q.objects.services[id] != nil {
				q.run.Steps = append(q.run.Steps, stackNewStep("Service", name, id))
			}
		}
	}
	return nil
}

func stackNewStep(kind, name, id string) stackStep {
	row := client.StackStep{Kind: kind, Name: name, ComponentId: id, State: "planned"}
	if kind == "PersistentVolumeClaim" {
		row.Retained = new(true)
	}
	return stackStep{StackStep: row}
}

func (q *stackRequest) chooseUpdate(desired stackDraft) error {
	d, err := normalizeStack(desired, q.ns)
	if err != nil {
		return err
	}
	if len(d.Components) != len(q.run.Draft.Components) {
		return kube.E(422, "Edit only one component's image.")
	}
	original := d
	original.Components = slices.Clone(d.Components)
	changed := ""
	previous := ""
	for i, c := range d.Components {
		old := q.run.Draft.Components[i]
		if old.Id != c.Id {
			return kube.E(422, "Keep component identities and ordering unchanged.")
		}
		if c.Deployment.Image == old.Deployment.Image {
			continue
		}
		if changed != "" {
			return kube.E(422, "Choose one image per stack update.")
		}
		changed, previous = c.Id, old.Deployment.Image
		reset := *c.Deployment
		reset.Image, reset.Selection = old.Deployment.Image, old.Deployment.Selection
		original.Components[i].Image, original.Components[i].Deployment = old.Deployment.Image, &reset
	}
	if changed == "" || sgDigest(original) != sgDigest(q.run.Draft) {
		return kube.E(422, "Edit only one component's image and its registry selection.")
	}
	q.run.PreviousImage, q.run.UpdatedComponent, q.run.Draft = previous, changed, d
	return nil
}

func (q *stackRequest) preview() error {
	if err := q.verifyNamespace(); err != nil {
		return err
	}
	if err := q.stackOwnership(); err != nil {
		return err
	}
	if q.run.Action != "retire" {
		if err := q.verifyDiscovery(); err != nil {
			return err
		}
		q.warnings = append(q.warnings, "Services use private ClusterIP addresses. Startup dependencies wait for ready replicas and private endpoints.")
		for _, c := range q.run.Draft.Components {
			if q.run.Action == "update" && c.Id != q.run.UpdatedComponent {
				continue
			}
			warnings, err := q.s.imageCheck(q.ctx, *c.Deployment)
			if err != nil {
				return err
			}
			q.warnings = append(q.warnings, warnings...)
			if len(c.Deployment.Mounts) > 0 {
				q.warnings = append(q.warnings, c.Name+" restarts its storage-backed replicas without a surge. Review data protection before changing its image.")
			}
		}
		if err := q.references(); err != nil {
			return err
		}
	} else {
		if err := q.verifyRetention(); err != nil {
			return err
		}
		q.warnings = append(q.warnings, "Retirement removes only recorded Deployments and internal Services in reverse dependency order. All claims and key references are retained.")
	}
	for i := range q.run.Steps {
		step := &q.run.Steps[i]
		if q.run.Action == "retire" {
			if step.skipRetirement() {
				continue
			}
		} else if step.Kind == "PersistentVolumeClaim" && q.objects.claims[step.ComponentId] == nil {
			continue
		}
		obj, err := q.readStep(step, true)
		if err != nil {
			return err
		}
		if obj != nil {
			q.observeObject(obj)
		}
		switch {
		case q.run.Action == "retire":
			step.observeRetirement(obj)
			if step.State == "awaiting-removal" {
				if err := q.remove(step, obj, true); err != nil {
					return err
				}
			}
		case q.run.Action == "update" && step.Kind == "Deployment" && step.ComponentId == q.run.UpdatedComponent:
			dep, ok := obj.(*apps.Deployment)
			if !ok {
				return stackConflict()
			}
			if dep.Spec.Template.Spec.Containers[0].Image != q.objects.deployments[step.ComponentId].Spec.Template.Spec.Containers[0].Image {
				if err := q.patchImage(step, dep, true); err != nil {
					return err
				}
			}
		case q.run.Action == "create" && obj == nil:
			if _, err := q.createStep(step, true); err != nil {
				return err
			}
		}
	}
	if q.run.Action != "retire" {
		return q.stackQuota()
	}
	return nil
}

func (q *stackRequest) observeObject(obj meta.Object) {
	q.evidence = append(q.evidence, obj.GetName()+"/"+string(obj.GetUID())+"/"+obj.GetResourceVersion())
}

func stackStatus(err error) int {
	if err == nil {
		return 200
	}
	var issue *kube.Error
	if errors.As(err, &issue) {
		return issue.Code
	}
	var api apierrors.APIStatus
	if errors.As(err, &api) && api.Status().Code != 0 {
		return int(api.Status().Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return 504
	}
	return 502
}

func stackUpstream(err error, message string) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return kube.E(stackStatus(err), message)
}

func (q *stackRequest) permit(group, resource, verb, name string) error {
	key := group + "/" + resource + "/" + verb + "/" + name
	if q.permissions[key] {
		return nil
	}
	ok, err := q.allowed(group, resource, verb, name)
	if err != nil {
		return stackUpstream(err, "Kubernetes permission checks are unavailable.")
	}
	if !ok {
		return kube.E(403, "Kubernetes denied "+verb+" for "+resource+" in the destination scope.")
	}
	q.permissions[key] = true
	return nil
}

func stackStepGVR(kind string) (string, string) {
	switch kind {
	case "Deployment":
		return "apps", "deployments"
	case "Service":
		return "", "services"
	default:
		return "", "persistentvolumeclaims"
	}
}

func (q *stackRequest) readStep(step *stackStep, review bool) (meta.Object, error) {
	if review {
		g, r := stackStepGVR(step.Kind)
		if err := q.permit(g, r, "get", step.Name); err != nil {
			return nil, err
		}
	}
	opts := meta.GetOptions{}
	var obj meta.Object
	var err error
	switch step.Kind {
	case "Deployment":
		obj, err = q.apps.Get(q.ctx, step.Name, opts)
	case "Service":
		obj, err = q.core.Services(q.ns).Get(q.ctx, step.Name, opts)
	case "PersistentVolumeClaim":
		obj, err = q.core.PersistentVolumeClaims(q.ns).Get(q.ctx, step.Name, opts)
	}
	if stackStatus(err) == 404 {
		if step.UID != "" && !step.Deleting {
			return nil, kube.E(409, "A previously recorded "+step.Kind+" is missing. Refusing to replace it.")
		}
		return nil, nil
	}
	if err != nil {
		return nil, stackUpstream(err, "Cannot read the "+step.Kind+" for this stack.")
	}
	if !step.Submitted || !q.owned(step, obj) || step.UID != "" && string(obj.GetUID()) != step.UID {
		return nil, kube.E(409, "A same-name "+step.Kind+" exists with different identity or management. Refusing to adopt it.")
	}
	if q.run.Action != "retire" || step.UID == "" {
		if err := q.matchesStep(step, obj); err != nil {
			return nil, err
		}
	}
	return obj, nil
}

func (q *stackRequest) owned(step *stackStep, obj meta.Object) bool {
	return diagnosticIdentity(obj, q.ns, step.Name) && q.marked(step, obj) &&
		(obj.GetDeletionTimestamp() == nil || step.Deleting)
}

func (q *stackRequest) marked(step *stackStep, obj meta.Object) bool {
	l, a := obj.GetLabels(), obj.GetAnnotations()
	management := meta.ObjectMeta{Labels: l, Annotations: a, ManagedFields: obj.GetManagedFields()}
	return q.run.Owner != "" && step.Marker != "" && a[stackOwnerKey] == q.run.Owner && a[stackOperationKey] == step.Marker &&
		l[stackNameKey] == q.run.Draft.Name && len(obj.GetOwnerReferences()) == 0 && !externallyManaged(management) && !k3sManaged(management)
}

func (q *stackRequest) matchesStep(step *stackStep, obj meta.Object) error {
	ok := false
	switch actual := obj.(type) {
	case *apps.Deployment:
		want := q.objects.deployments[step.ComponentId]
		if want != nil && len(actual.Spec.Template.Spec.Containers) == 1 {
			observedImage := actual.Spec.Template.Spec.Containers[0].Image
			if q.run.Action == "update" && q.run.UpdatedComponent == step.ComponentId && observedImage == q.run.PreviousImage {
				want = want.DeepCopy()
				want.Spec.Template.Spec.Containers[0].Image = observedImage
			}
			ok = imageFingerprint(actual) == imageFingerprint(want) && !actual.Spec.Paused
		}
	case *core.Service:
		want := q.objects.services[step.ComponentId]
		ok = want != nil && actual.Spec.Type == core.ServiceTypeClusterIP && actual.Spec.ClusterIP != "None" &&
			len(actual.Spec.ExternalIPs) == 0 && len(actual.Spec.Ports) == 1 && actual.Spec.Ports[0].NodePort == 0 &&
			reflect.DeepEqual(actual.Spec.Selector, want.Spec.Selector) && reflect.DeepEqual(actual.Spec.Ports, want.Spec.Ports)
	case *core.PersistentVolumeClaim:
		want := q.objects.claims[step.ComponentId]
		if want != nil {
			class := want.Spec.StorageClassName
			if admitted := q.run.Bindings["default-class/"+step.Name]; class == nil && admitted != "" {
				class = &admitted
			}
			need, have := want.Spec.Resources.Requests.Storage(), actual.Spec.Resources.Requests.Storage()
			ok = slices.Equal(actual.Spec.AccessModes, want.Spec.AccessModes) && need.Cmp(*have) == 0 &&
				(class == nil || actual.Spec.StorageClassName != nil && *actual.Spec.StorageClassName == *class) &&
				(actual.Spec.VolumeMode == nil || *actual.Spec.VolumeMode == core.PersistentVolumeFilesystem) &&
				actual.Spec.DataSource == nil && actual.Spec.DataSourceRef == nil && actual.Spec.Selector == nil
		}
	}
	if !ok {
		return kube.E(409, "Admission or an external change altered the reviewed "+step.Kind+" settings. Inspect the resource before continuing.")
	}
	return nil
}

func (q *stackRequest) createStep(step *stackStep, dry bool) (meta.Object, error) {
	g, r := stackStepGVR(step.Kind)
	if err := q.permit(g, r, "create", ""); err != nil {
		return nil, err
	}
	opt := meta.CreateOptions{FieldValidation: meta.FieldValidationStrict}
	mark := func(obj meta.Object) {
		owner, marker := q.run.Owner, step.Marker
		if owner == "" {
			owner = "review"
		}
		if marker == "" {
			marker = "review"
		}
		obj.SetAnnotations(map[string]string{stackOwnerKey: owner, stackOperationKey: marker})
	}
	if dry {
		opt.DryRun = []string{meta.DryRunAll}
	}
	var obj meta.Object
	var err error
	switch step.Kind {
	case "Deployment":
		dep := q.objects.deployments[step.ComponentId].DeepCopy()
		mark(dep)
		obj, err = q.apps.Create(q.ctx, dep, opt)
	case "Service":
		svc := q.objects.services[step.ComponentId].DeepCopy()
		mark(svc)
		obj, err = q.core.Services(q.ns).Create(q.ctx, svc, opt)
	case "PersistentVolumeClaim":
		claim := q.objects.claims[step.ComponentId].DeepCopy()
		if admitted := q.run.Bindings["default-class/"+step.Name]; !dry && claim.Spec.StorageClassName == nil && admitted != "" {
			claim.Spec.StorageClassName = &admitted
		}
		mark(claim)
		obj, err = q.core.PersistentVolumeClaims(q.ns).Create(q.ctx, claim, opt)
	}
	if err != nil {
		return nil, stackUpstream(err, "Kubernetes could not "+stackWriteVerb(dry, "create")+" the "+step.Kind+". Check access, API availability and admission policy.")
	}
	if obj.GetNamespace() != q.ns || obj.GetName() != step.Name || !dry && !q.owned(step, obj) ||
		len(obj.GetOwnerReferences()) != 0 || externallyManaged(meta.ObjectMeta{Labels: obj.GetLabels(), Annotations: obj.GetAnnotations()}) || k3sManaged(meta.ObjectMeta{Labels: obj.GetLabels(), Annotations: obj.GetAnnotations()}) {
		return nil, stackConflict()
	}
	if err := q.matchesStep(step, obj); err != nil {
		return nil, err
	}
	if claim, ok := obj.(*core.PersistentVolumeClaim); dry && ok && q.objects.claims[step.ComponentId].Spec.StorageClassName == nil {
		if claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName == "" {
			return nil, kube.E(422, "No default StorageClass was admitted. Choose a visible class or bind an existing claim.")
		}
		class := *claim.Spec.StorageClassName
		if err := q.storageClass(class); err != nil {
			return nil, err
		}
		key := "default-class/" + step.Name
		if q.run.Bindings[key] == "" {
			q.run.Bindings[key] = class
			q.warnings = append(q.warnings, step.Name+" uses the reviewed default StorageClass "+class+".")
		}
	}
	return obj, nil
}

func stackWriteVerb(dry bool, verb string) string {
	if dry {
		return "dry-run " + verb + " of"
	}
	return verb
}

func (q *stackRequest) patchImage(step *stackStep, dep *apps.Deployment, dry bool) error {
	if err := q.permit("apps", "deployments", "patch", step.Name); err != nil {
		return err
	}
	if len(dep.Spec.Template.Spec.Containers) != 1 || dep.Spec.Template.Spec.Containers[0].Image != q.run.PreviousImage {
		return stackConflict()
	}
	evidence := q.s.protectionFor(q.nsUID, string(dep.UID), dep.Generation, len(dep.Spec.Template.Spec.Volumes))
	for _, volume := range dep.Spec.Template.Spec.Volumes {
		ref := volume.PersistentVolumeClaim
		if ref == nil || !evidence.verified(q.ctx, q.run.Bindings["claim/"+ref.ClaimName]) {
			return kube.E(409, "Verify a recovery point for each attached claim before changing this image.")
		}
	}
	path := "/spec/template/spec/containers/0/"
	image := q.objects.deployments[step.ComponentId].Spec.Template.Spec.Containers[0].Image
	ops := []map[string]string{
		{"op": "test", "path": "/metadata/uid", "value": string(dep.UID)},
		{"op": "test", "path": "/metadata/resourceVersion", "value": dep.ResourceVersion},
		{"op": "test", "path": path + "name", "value": "main"},
		{"op": "test", "path": path + "image", "value": q.run.PreviousImage},
		{"op": "replace", "path": path + "image", "value": image},
	}
	body, _ := json.Marshal(ops)
	opt := meta.PatchOptions{FieldValidation: meta.FieldValidationStrict}
	if dry {
		opt.DryRun = []string{meta.DryRunAll}
	}
	got, err := q.apps.Patch(q.ctx, step.Name, types.JSONPatchType, body, opt)
	if err != nil {
		return stackUpstream(err, "Kubernetes denied or could not confirm the image-only patch.")
	}
	want := dep.DeepCopy()
	want.Spec.Template.Spec.Containers[0].Image = image
	if !q.owned(step, got) || got.UID != dep.UID || !reflect.DeepEqual(want.Spec, got.Spec) {
		return kube.E(409, "Admission altered the image-only patch. Check the workload before continuing.")
	}
	return nil
}

func (q *stackRequest) remove(step *stackStep, obj meta.Object, dry bool) error {
	g, r := stackStepGVR(step.Kind)
	if err := q.permit(g, r, "delete", step.Name); err != nil {
		return err
	}
	uid, rv := obj.GetUID(), obj.GetResourceVersion()
	policy := meta.DeletePropagationForeground
	opt := meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &rv}, PropagationPolicy: &policy}
	if dry {
		opt.DryRun = []string{meta.DryRunAll}
	}
	var err error
	switch step.Kind {
	case "Deployment":
		err = q.apps.Delete(q.ctx, step.Name, opt)
	case "Service":
		err = q.core.Services(q.ns).Delete(q.ctx, step.Name, opt)
	default:
		return stackConflict()
	}
	if err != nil {
		return stackUpstream(err, "Kubernetes denied or could not confirm the preconditioned retirement step.")
	}
	return nil
}

func (q *stackRequest) observe(run stackRun) client.StackReport {
	q.run = run
	q.run.Steps = slices.Clone(run.Steps)
	if run.Phase == "retired" {
		return q.report()
	}
	var err error
	q.objects, err = planStack(run.Draft, true)
	if err == nil {
		switch run.Action {
		case "retire":
			err = q.retire(false)
		default:
			err = q.reconcile(false)
		}
	}
	if err != nil {
		q.recordProblem(nil, err)
	} else if run.Action == "retire" && q.run.Phase == "retired" {
		q.run.Phase = "pending"
		q.run.Message = "Kubernetes has removed the workloads. Review resume to finalize the retirement receipt."
	} else if run.Phase == "failed" && q.run.Phase == "pending" {
		q.run.Phase, q.run.Message = run.Phase, run.Message
	}
	return q.report()
}

func (q *stackRequest) dispatch() {
	var err error
	switch q.run.Action {
	case "retire":
		err = q.retire(true)
	default:
		err = q.reconcile(true)
	}
	if err != nil {
		q.recordProblem(nil, err)
	}
	if err := q.save(); err != nil {
		q.recordProblem(nil, stackStoreError())
	}
}

func (q *stackRequest) recordProblem(step *stackStep, err error) error {
	q.run.Phase, q.run.Message = "failed", stackErrorText(err)
	if step != nil {
		step.State, step.Message = "failed", q.run.Message
	}
	return err
}

func (q *stackRequest) reconcile(write bool) error {
	ready := map[string]bool{}
	deployments := map[string]*apps.Deployment{}
	all := true
	for i := range q.run.Steps {
		step := &q.run.Steps[i]
		if step.Kind == "PersistentVolumeClaim" && q.objects.claims[step.ComponentId] == nil {
			step.UID = q.run.Bindings["claim/"+step.Name]
			step.State = "retained"
			continue
		}
		blocked := false
		for _, c := range q.run.Draft.Components {
			if c.Id != step.ComponentId || step.Kind == "PersistentVolumeClaim" {
				continue
			}
			for _, dep := range c.DependsOn {
				blocked = blocked || !ready[dep]
			}
			break
		}
		if step.Kind == "Service" && deployments[step.ComponentId] == nil {
			blocked = true
		}
		if blocked && !step.Submitted {
			step.State = "waiting"
			all = false
			continue
		}
		obj, err := q.readStep(step, false)
		if err != nil {
			return q.recordProblem(step, err)
		}
		if obj == nil && write && q.run.Action == "create" {
			if err := q.verifyNamespace(); err != nil {
				return q.recordProblem(step, err)
			}
			if err := q.references(); err != nil {
				return q.recordProblem(step, err)
			}
			if step.Marker == "" {
				step.Marker = deskID() + deskID()
			}
			if _, err := q.createStep(step, true); err != nil {
				return q.recordProblem(step, err)
			}
			step.Submitted, step.State = true, "applying"
			if err := q.save(); err != nil {
				return q.recordProblem(step, stackStoreError())
			}
			obj, err = q.createStep(step, false)
			if err != nil {
				return q.recordProblem(step, err)
			}
		}
		if obj == nil {
			step.State = "waiting"
			all = false
			continue
		}
		step.UID, step.Message = string(obj.GetUID()), ""
		verified := true
		switch v := obj.(type) {
		case *apps.Deployment:
			if q.run.Action == "update" && step.ComponentId == q.run.UpdatedComponent &&
				v.Spec.Template.Spec.Containers[0].Image != q.objects.deployments[step.ComponentId].Spec.Template.Spec.Containers[0].Image {
				if write {
					if err := q.verifyNamespace(); err != nil {
						return q.recordProblem(step, err)
					}
					if err := q.references(); err != nil {
						return q.recordProblem(step, err)
					}
					if err := q.stackOwnership(); err != nil {
						return q.recordProblem(step, err)
					}
					if err := q.patchImage(step, v, true); err != nil {
						return q.recordProblem(step, err)
					}
					step.State = "applying"
					if err := q.save(); err != nil {
						return q.recordProblem(step, stackStoreError())
					}
					if err := q.patchImage(step, v, false); err != nil {
						return q.recordProblem(step, err)
					}
					got, err := q.readStep(step, false)
					if err != nil {
						return q.recordProblem(step, err)
					}
					v = got.(*apps.Deployment)
				}
				verified = v.Spec.Template.Spec.Containers[0].Image == q.objects.deployments[step.ComponentId].Spec.Template.Spec.Containers[0].Image
			}
			deployments[step.ComponentId] = v
			want := desiredPrivateReplicas(v)
			verified = verified && !blocked && v.Status.ObservedGeneration >= v.Generation && v.Generation > 0 && v.Status.UpdatedReplicas == want &&
				v.Status.Replicas == want && v.Status.ReadyReplicas == want && v.Status.AvailableReplicas == want
			ready[step.ComponentId] = verified
		case *core.Service:
			verified, err = q.endpoints(v)
			if err != nil {
				return q.recordProblem(step, err)
			}
			ready[step.ComponentId] = ready[step.ComponentId] && verified
		}
		if verified {
			step.State = "ready"
		} else {
			step.State = "waiting"
			all = false
		}
		if write {
			if err := q.save(); err != nil {
				return q.recordProblem(step, stackStoreError())
			}
		}
	}
	q.run.Phase, q.run.Message = "pending", "Waiting for ready replicas, private endpoints or the next reviewed step."
	if all {
		q.run.Phase, q.run.Message = "complete", "All submitted workloads and internal Services are ready. Application reachability is unverified."
	}
	return nil
}

func (q *stackRequest) endpoints(svc *core.Service) (bool, error) {
	page, err := q.discovery.List(q.ctx, meta.ListOptions{LabelSelector: labels.Set{discovery.LabelServiceName: svc.Name}.String(), Limit: 100})
	if err != nil {
		return false, stackUpstream(err, "Cannot verify internal EndpointSlices. Check the discovery API and its list permission.")
	}
	if page.Continue != "" {
		return false, kube.E(409, "EndpointSlice evidence is incomplete. Review the Service manually.")
	}
	for i := range page.Items {
		slice := &page.Items[i]
		if !diagnosticIdentity(slice, q.ns, "") || slice.Labels[discovery.LabelServiceName] != svc.Name ||
			!exclusiveOwner(slice.OwnerReferences, "v1", "Service", svc.Name, svc.UID) {
			continue
		}
		for _, ep := range slice.Endpoints {
			if len(ep.Addresses) > 0 && ep.Conditions.Ready != nil && *ep.Conditions.Ready && (ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (step *stackStep) skipRetirement() bool {
	switch {
	case step.Kind == "PersistentVolumeClaim":
		step.State, step.Message = "retained", ""
	case !step.Submitted:
		step.State, step.Message = "skipped", ""
	default:
		return false
	}
	return true
}

// The journal's Deleting flag is written before dispatch. Only a live
// deletion timestamp confirms that Kubernetes is removing the object.
func (step *stackStep) observeRetirement(obj meta.Object) {
	switch {
	case obj == nil:
		step.State, step.Message = "removed", ""
	case obj.GetDeletionTimestamp() != nil:
		step.State, step.Message = "removing", "Waiting for Kubernetes to confirm deletion before removing prerequisites."
	default:
		step.State, step.Message = "awaiting-removal", "Retirement will delete this resource after its dependents are removed."
	}
}

func (q *stackRequest) retire(write bool) error {
	all := true
	waiting := false
	for i := len(q.run.Steps) - 1; i >= 0; i-- {
		step := &q.run.Steps[i]
		if step.skipRetirement() {
			continue
		}
		obj, err := q.readStep(step, false)
		if err != nil {
			return q.recordProblem(step, err)
		}
		step.observeRetirement(obj)
		if obj == nil {
			continue
		}
		step.UID = string(obj.GetUID())
		if !write {
			if all {
				waiting = step.State == "removing"
			}
			all = false
			continue
		}
		if obj.GetDeletionTimestamp() == nil {
			if err := q.verifyNamespace(); err != nil {
				return q.recordProblem(step, err)
			}
			if err := q.verifyRetention(); err != nil {
				return q.recordProblem(step, err)
			}
			if err := q.stackOwnership(); err != nil {
				return q.recordProblem(step, err)
			}
			if err := q.remove(step, obj, true); err != nil {
				return q.recordProblem(step, err)
			}
			step.Deleting, step.State = true, "removing"
			if err := q.save(); err != nil {
				return q.recordProblem(step, stackStoreError())
			}
			if err := q.remove(step, obj, false); err != nil {
				return q.recordProblem(step, err)
			}
			obj, err = q.readStep(step, false)
			if err != nil {
				return q.recordProblem(step, err)
			}
			if obj == nil {
				step.State, step.Message = "removed", ""
				continue
			}
		}
		step.State, step.Message = "removing", "Waiting for Kubernetes to confirm deletion before removing prerequisites."
		all, waiting = false, true
		break
	}
	q.run.Phase, q.run.Message = "pending", "Review resume to continue retirement of the remaining resources."
	if waiting {
		q.run.Message = "Waiting for Kubernetes to confirm removal."
	}
	if all {
		q.run.Phase, q.run.Message = "retired", "Recorded workloads and internal Services were removed. Claims and key references were retained."
	}
	return nil
}
