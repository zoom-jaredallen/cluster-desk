package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const storageReviewLife = 5 * time.Minute

var operationReviewKey = func() [32]byte {
	var key [32]byte
	rand.Read(key[:])
	return key
}()

var storageStaleReview = kube.E(http.StatusConflict, "The review expired or the request or a live dependency changed. Review the change again.")

func storageOwned(m meta.ObjectMeta) bool {
	if m.Labels[storageManagedLabel] != "true" || len(m.OwnerReferences) != 0 || externallyManaged(m) {
		return false
	}
	owned := false
	for _, f := range m.ManagedFields {
		if f.Subresource != "" || f.FieldsV1 == nil {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(f.FieldsV1.Raw, &fields) != nil {
			return false
		}
		if f.Manager == storageFieldManager {
			var metadata struct {
				Labels map[string]json.RawMessage `json:"f:labels"`
			}
			if json.Unmarshal(fields["f:metadata"], &metadata) == nil && metadata.Labels["f:"+storageManagedLabel] != nil {
				owned = true
			}
			continue
		}
		var spec map[string]json.RawMessage
		if raw := fields["f:spec"]; raw != nil && json.Unmarshal(raw, &spec) != nil {
			return false
		}
		for key := range spec {
			if key != "f:volumeName" && key != "." {
				return false
			}
		}
		for _, field := range []string{"f:provisioner", "f:parameters", "f:reclaimPolicy", "f:allowVolumeExpansion", "f:volumeBindingMode", "f:mountOptions", "f:allowedTopologies"} {
			if fields[field] != nil {
				return false
			}
		}
	}
	return owned
}

type storageVersion struct {
	UID      types.UID
	Revision string
}

func storageRevision(v meta.Object) storageVersion {
	return storageVersion{v.GetUID(), v.GetResourceVersion()}
}

type storageReviewBinding struct {
	Actor, Cluster, Kind, Namespace string
	Versions                        []storageVersion
	Intent                          client.StorageChange
	Expires                         int
}

func (b storageReviewBinding) token() string {
	return signReview(b)
}

func signReview(binding any) string {
	data, _ := json.Marshal(binding)
	mac := hmac.New(sha256.New, operationReviewKey[:])
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func storageValidateChange(kind string, in *client.StorageChange) (resource.Quantity, error) {
	bad := kube.E(http.StatusBadRequest, "Supply an allowed storage action with a valid resource name and the fields required for that action.")
	var q resource.Quantity
	if !storageValidName(in.Name) || len(in.TargetUid) > 128 || (in.Action == "create") != (in.TargetUid == "") {
		return q, bad
	}
	switch kind {
	case "claim":
		if in.Profile != "" || in.ReclaimPolicy != "" {
			return q, bad
		}
		if in.Action == "create" {
			if !storageValidName(in.StorageClass) ||
				!slices.Contains([]string{"ReadWriteOnce", "ReadOnlyMany", "ReadWriteMany", "ReadWriteOncePod"}, in.AccessMode) ||
				!slices.Contains([]string{"Filesystem", "Block"}, in.VolumeMode) {
				return q, bad
			}
		} else if in.StorageClass != "" || in.AccessMode != "" || in.VolumeMode != "" || in.Action != "grow" && in.Action != "delete" {
			return q, bad
		}
	case "class":
		if in.Capacity != "" || in.AccessMode != "" || in.VolumeMode != "" {
			return q, bad
		}
		switch in.Action {
		case "create":
			if !storageValidName(in.StorageClass) || in.StorageClass == in.Name ||
				!slices.Contains([]string{"local-path", "longhorn"}, in.Profile) ||
				!slices.Contains([]string{"Delete", "Retain"}, in.ReclaimPolicy) {
				return q, bad
			}
		case "delete":
			if in.StorageClass != "" || in.Profile != "" || in.ReclaimPolicy != "" {
				return q, bad
			}
		default:
			return q, bad
		}
	case "volume":
		if in.Action != "retain" || in.StorageClass != "" || in.Capacity != "" || in.AccessMode != "" ||
			in.VolumeMode != "" || in.Profile != "" || in.ReclaimPolicy != "" {
			return q, bad
		}
	default:
		return q, bad
	}
	if kind == "claim" && (in.Action == "create" || in.Action == "grow") {
		if len(in.Capacity) > 48 {
			return q, bad
		}
		parsed, err := parseStorageQuantity(in.Capacity)
		max := resource.NewQuantity(math.MaxInt64, resource.DecimalSI)
		if err != nil || parsed.Sign() <= 0 || parsed.Cmp(*max) > 0 ||
			parsed.Cmp(*resource.NewQuantity(parsed.Value(), resource.DecimalSI)) != 0 {
			return q, kube.E(http.StatusBadRequest, "Enter positive whole bytes or a Kubernetes quantity such as 8Gi.")
		}
		q = parsed
		in.Capacity = q.String()
	} else if in.Capacity != "" {
		return q, bad
	}
	return q, nil
}

type storageCorePlan struct {
	versions []storageVersion
	result   client.StorageChangeResult
	execute  func(context.Context, bool) error
}

func (s *Server) storageChange(kind string) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		w.Header().Set("Cache-Control", "no-store")
		var in client.StorageChange
		if err := decodeLimit(w, r, &in, 8<<10); err != nil {
			return err
		}
		if recorder, ok := w.(*activityWriter); ok {
			recorder.action = "review"
			recorder.storageOperation = in.Action
			if in.Confirm != nil {
				recorder.action = "apply"
			}
		}
		q, err := storageValidateChange(kind, &in)
		if err != nil {
			return err
		}
		created(w, in.Name)
		ns := r.PathValue("ns")
		if kind == "claim" && !kube.Label(ns) {
			return kube.E(http.StatusBadRequest, "Select a valid namespace.")
		}
		now := time.Now()
		confirm := in.Confirm
		in.Confirm = nil
		binding := storageReviewBinding{
			Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Kind: kind,
			Namespace: ns, Intent: in, Expires: int(now.Add(storageReviewLife).Unix()),
		}
		if confirm != nil {
			if confirm.Name != in.Name || len(confirm.Token) != sha256.Size*2 ||
				confirm.Expires <= int(now.Unix()) || confirm.Expires > binding.Expires {
				return storageStaleReview
			}
			binding.Expires = confirm.Expires
		}

		a, err := openStorage(s.Cluster.Base, h)
		if err != nil {
			return err
		}
		ctx := r.Context()
		resolve := func() (storageCorePlan, error) {
			var nsVersion storageVersion
			if ns != "" {
				namespace, err := a.core.Namespaces().Get(ctx, ns, meta.GetOptions{})
				if err != nil {
					return storageCorePlan{}, storageError(err, "Could not verify the destination namespace.")
				}
				if !storageIdentity(namespace, "", ns) || namespace.Status.Phase != core.NamespaceActive || namespace.DeletionTimestamp != nil {
					return storageCorePlan{}, kube.E(http.StatusConflict, "The destination namespace is unavailable for storage changes.")
				}
				nsVersion = storageRevision(namespace)
			}
			var plan storageCorePlan
			var err error
			switch kind {
			case "claim":
				plan, err = a.planClaim(ctx, ns, in, q)
			case "class":
				plan, err = a.planClass(ctx, in)
			case "volume":
				plan, err = a.planVolume(ctx, in)
			}
			if ns != "" {
				plan.versions = append(plan.versions, nsVersion)
				plan.result.Namespace = ns
			}
			plan.result.Name = in.Name
			binding.Versions = plan.versions
			return plan, err
		}
		plan, err := resolve()
		if err != nil {
			return err
		}
		token := binding.token()
		if confirm != nil && !hmac.Equal([]byte(confirm.Token), []byte(token)) {
			return storageStaleReview
		}
		if err := plan.execute(ctx, true); err != nil {
			return err
		}
		if confirm == nil {
			plan.result.State, plan.result.Token, plan.result.Expires = "review", token, &binding.Expires
			storageOutput(w, http.StatusOK, plan.result)
			return nil
		}

		// Dry run cannot reserve identities or guarantee admission later.
		// Re-read dependencies just before issuing the one persistent request.
		plan, err = resolve()
		if err != nil {
			return err
		}
		if time.Now().Unix() >= int64(confirm.Expires) || !hmac.Equal([]byte(confirm.Token), []byte(binding.token())) {
			return storageStaleReview
		}
		if err := plan.execute(ctx, false); err != nil {
			return err
		}
		plan.result.State = "accepted"
		storageOutput(w, http.StatusAccepted, plan.result)
		return nil
	}
}

func storageDryRun(dry bool) []string {
	if dry {
		return []string{meta.DryRunAll}
	}
	return nil
}

func storageCreateOptions(dry bool) meta.CreateOptions {
	return meta.CreateOptions{DryRun: storageDryRun(dry), FieldManager: storageFieldManager, FieldValidation: meta.FieldValidationStrict}
}

func storagePatchOptions(dry bool) meta.PatchOptions {
	return meta.PatchOptions{DryRun: storageDryRun(dry), FieldManager: storageFieldManager, FieldValidation: meta.FieldValidationStrict}
}

func storageDeleteOptions(v meta.Object, dry bool) meta.DeleteOptions {
	uid, version := v.GetUID(), v.GetResourceVersion()
	return meta.DeleteOptions{DryRun: storageDryRun(dry), Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &version}}
}

func storageAbsent(err error, message string) error {
	if storageReadState(err, false) == "missing" {
		return nil
	}
	if err == nil {
		return kube.E(http.StatusConflict, "A resource already has this name.")
	}
	return storageError(err, message)
}

func storageAdmitted(want, got meta.Object) bool {
	return got.GetName() == want.GetName() && got.GetNamespace() == want.GetNamespace() &&
		got.GetGenerateName() == want.GetGenerateName() && got.GetDeletionTimestamp() == nil &&
		(want.GetUID() == "" || got.GetUID() == want.GetUID()) &&
		equality.Semantic.DeepEqual(want.GetOwnerReferences(), got.GetOwnerReferences()) &&
		equality.Semantic.DeepEqual(want.GetLabels(), got.GetLabels()) &&
		equality.Semantic.DeepEqual(want.GetAnnotations(), got.GetAnnotations())
}

func storageAdmissionResult(dry, valid bool) error {
	if valid {
		return nil
	}
	if dry {
		return kube.E(http.StatusConflict, "Admission changed the reviewed object. Check cluster policy and review again.")
	}
	return kube.E(http.StatusConflict, "Kubernetes returned an unexpected result. Inspect the live object before retrying.")
}

func storageWriteError(err error, dry bool) error {
	if dry {
		return storageError(err, "Kubernetes did not admit the storage dry run. Check access and admission policy.")
	}
	return storageError(err, "The storage change was not confirmed. Inspect the live object before retrying.")
}

func (a storageAPI) planClaim(ctx context.Context, ns string, in client.StorageChange, q resource.Quantity) (storageCorePlan, error) {
	if in.Action == "create" {
		return a.planClaimCreate(ctx, ns, in, q)
	}
	plan := storageCorePlan{}
	pvc, err := a.claim(ctx, ns, in.Name)
	if err != nil {
		return plan, storageError(err, "Could not verify the storage claim.")
	}
	if string(pvc.UID) != in.TargetUid {
		return plan, kube.E(409, "The selected resource was replaced. Refresh its details and review again.")
	}
	if !storageOwned(pvc.ObjectMeta) {
		return plan, kube.E(http.StatusConflict, "The claim is externally managed or its ownership could not be verified.")
	}
	plan.versions = []storageVersion{storageRevision(pvc)}
	plan.result.StorageClass = storageClassName(pvc)
	plan.result.VolumeName = storageName(pvc.Spec.VolumeName)
	plan.result.Requested = storageQuantity(pvc.Spec.Resources.Requests)
	var pv *core.PersistentVolume
	if pvc.Spec.VolumeName != "" {
		if plan.result.VolumeName == "" {
			return plan, kube.E(http.StatusConflict, "The volume identity is invalid.")
		}
		pv, err = a.volume(ctx, pvc.Spec.VolumeName)
		if err != nil {
			return plan, storageError(err, "Could not verify the bound volume.")
		}
		if !storageBinding(pvc, pv) || pv.DeletionTimestamp != nil {
			return plan, kube.E(http.StatusConflict, "The claim and volume binding could not be verified.")
		}
		plan.versions = append(plan.versions, storageRevision(pv))
		plan.result.ReclaimPolicy = storageReclaim(pv.Spec.PersistentVolumeReclaimPolicy)
	} else if pvc.Status.Phase != core.ClaimPending {
		return plan, kube.E(http.StatusConflict, "The claim must be pending or have a verified binding.")
	}
	if in.Action == "grow" {
		return a.planClaimGrow(ctx, pvc, pv, q, plan)
	}
	return a.planClaimDelete(ctx, pvc, pv, plan)
}

func (a storageAPI) planClaimCreate(ctx context.Context, ns string, in client.StorageChange, q resource.Quantity) (storageCorePlan, error) {
	plan := storageCorePlan{}
	sc, err := a.class(ctx, in.StorageClass)
	if err != nil {
		return plan, storageError(err, "Could not verify the requested StorageClass.")
	}
	if sc.Provisioner == longhornDriver && (sc.Parameters["fromBackup"] != "" || sc.Parameters["dataSource"] != "") {
		return plan, kube.E(422, "Select a Longhorn storage class without a preconfigured data source.")
	}
	if sc.DeletionTimestamp != nil || storageDriverName(sc.Provisioner) == "" {
		return plan, kube.E(http.StatusConflict, "The selected StorageClass is unavailable for new claims.")
	}
	if sc.Provisioner == storageLocalPath && (in.AccessMode != string(core.ReadWriteOnce) || in.VolumeMode != string(core.PersistentVolumeFilesystem)) {
		return plan, kube.E(http.StatusBadRequest, "The local-path provisioner requires ReadWriteOnce filesystem claims.")
	}
	_, err = a.claim(ctx, ns, in.Name)
	if err := storageAbsent(err, "Could not verify whether the claim name is available."); err != nil {
		return plan, err
	}
	volumeMode := core.PersistentVolumeMode(in.VolumeMode)
	v := &core.PersistentVolumeClaim{
		ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: ns, Labels: map[string]string{storageManagedLabel: "true"}},
		Spec: core.PersistentVolumeClaimSpec{
			StorageClassName: &in.StorageClass, AccessModes: []core.PersistentVolumeAccessMode{core.PersistentVolumeAccessMode(in.AccessMode)},
			VolumeMode: &volumeMode, Resources: core.VolumeResourceRequirements{
				Requests: core.ResourceList{core.ResourceStorage: q},
			},
		},
	}
	class := storageClassSummary(sc)
	plan.versions = []storageVersion{storageRevision(sc)}
	plan.result = client.StorageChangeResult{
		StorageClass: sc.Name, Requested: q.String(), ReclaimPolicy: class.ReclaimPolicy,
		Impact: []string{"Kubernetes creates a new claim. The selected provisioner handles binding and allocation."},
	}
	if class.BindingMode == string(storage.VolumeBindingWaitForFirstConsumer) {
		plan.result.Impact = append(plan.result.Impact, "This class waits for a scheduled consumer before binding.")
	}
	plan.execute = func(ctx context.Context, dry bool) error {
		got, err := a.core.PersistentVolumeClaims(ns).Create(ctx, v, storageCreateOptions(dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return storageAdmissionResult(dry, storageAdmitted(v, got) &&
			(dry || storageIdentity(got, ns, v.Name)) &&
			equality.Semantic.DeepEqual(v.Spec, got.Spec) && storageSafeClaimFinalizers(got))
	}
	return plan, nil
}

func storagePatch(v meta.Object, path, value string) []byte {
	data, _ := json.Marshal([]map[string]string{
		{"op": "test", "path": "/metadata/uid", "value": string(v.GetUID())},
		{"op": "test", "path": "/metadata/resourceVersion", "value": v.GetResourceVersion()},
		{"op": "replace", "path": path, "value": value},
	})
	return data
}

func (a storageAPI) planClaimGrow(ctx context.Context, pvc *core.PersistentVolumeClaim, pv *core.PersistentVolume, q resource.Quantity, plan storageCorePlan) (storageCorePlan, error) {
	if pv == nil || pv.Spec.CSI == nil || plan.result.StorageClass == "" {
		return plan, kube.E(http.StatusConflict, "Growth requires a bound CSI volume and a named StorageClass.")
	}
	sc, err := a.class(ctx, plan.result.StorageClass)
	if err != nil {
		return plan, storageError(err, "Could not verify the claim's StorageClass.")
	}
	if sc.DeletionTimestamp != nil || sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion ||
		sc.Provisioner != pv.Spec.CSI.Driver || sc.Name != pv.Spec.StorageClassName {
		return plan, kube.E(http.StatusConflict, "The live StorageClass and CSI binding do not support this expansion.")
	}
	current := pvc.Spec.Resources.Requests[core.ResourceStorage]
	capacity := pvc.Status.Capacity[core.ResourceStorage]
	if current.Sign() <= 0 || q.Cmp(current) <= 0 {
		return plan, kube.E(http.StatusBadRequest, "Enter a size greater than the current request.")
	}
	if capacity.Cmp(current) < 0 || len(pvc.Status.AllocatedResourceStatuses) != 0 ||
		slices.ContainsFunc(pvc.Status.Conditions, func(c core.PersistentVolumeClaimCondition) bool {
			return c.Status == core.ConditionTrue && (c.Type == core.PersistentVolumeClaimResizing || c.Type == core.PersistentVolumeClaimFileSystemResizePending)
		}) {
		return plan, kube.E(http.StatusConflict, "The previous resize has not finished. Check claim conditions and pod activity.")
	}
	plan.versions = append(plan.versions, storageRevision(sc))
	plan.result.PreviousRequest, plan.result.Requested = current.String(), q.String()
	plan.result.Impact = []string{
		"The CSI provisioner and kubelet reconcile the capacity increase after apply.",
		"Growth is irreversible. A filesystem resize can remain pending until a consumer mounts the volume.",
	}
	want := pvc.DeepCopy()
	want.Spec.Resources.Requests[core.ResourceStorage] = q
	patch := storagePatch(pvc, "/spec/resources/requests/storage", q.String())
	plan.execute = func(ctx context.Context, dry bool) error {
		got, err := a.core.PersistentVolumeClaims(pvc.Namespace).Patch(ctx, pvc.Name, types.JSONPatchType, patch, storagePatchOptions(dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return storageAdmissionResult(dry, storageAdmitted(want, got) &&
			equality.Semantic.DeepEqual(want.Spec, got.Spec) &&
			equality.Semantic.DeepEqual(want.Finalizers, got.Finalizers))
	}
	return plan, nil
}

func storageSafeClaimFinalizers(pvc *core.PersistentVolumeClaim) bool {
	return !slices.ContainsFunc(pvc.Finalizers, func(f string) bool { return f != "kubernetes.io/pvc-protection" })
}

func storageDynamicPV(pv *core.PersistentVolume, pvc *core.PersistentVolumeClaim) bool {
	return pv.Name == "pvc-"+string(pvc.UID) && pv.Annotations["pv.kubernetes.io/provisioned-by"] != "" &&
		len(pv.OwnerReferences) == 0 && !externallyManaged(pv.ObjectMeta)
}

func (a storageAPI) planClaimDelete(ctx context.Context, pvc *core.PersistentVolumeClaim, pv *core.PersistentVolume, plan storageCorePlan) (storageCorePlan, error) {
	if !storageSafeClaimFinalizers(pvc) {
		return plan, kube.E(http.StatusConflict, "Another controller protects this claim. Check its reconciliation before removing it.")
	}
	if pv != nil {
		switch pv.Spec.PersistentVolumeReclaimPolicy {
		case core.PersistentVolumeReclaimRetain:
			plan.result.Impact = []string{"The Retain policy leaves the PV and its data for manual reclamation."}
		case core.PersistentVolumeReclaimDelete:
			if !storageDynamicPV(pv, pvc) {
				return plan, kube.E(http.StatusConflict, "The Delete-policy PV could not be verified as provisioned for this claim. Confirm its ownership before removing it.")
			}
			plan.result.Impact = []string{"The Delete policy allows the provisioner to permanently remove this PV and its data after the claim is deleted."}
		default:
			return plan, kube.E(http.StatusConflict, "The volume's reclaim policy does not support removal here.")
		}
		attachments, err := a.storageAttachments(ctx, pv.Name)
		if err != nil {
			return plan, storageError(err, "Could not verify all volume attachments. Refresh before trying again.")
		}
		if len(attachments.Items) != 0 {
			return plan, kube.E(http.StatusConflict, "A VolumeAttachment still exists. Wait for the storage driver to detach the volume.")
		}
	} else {
		plan.result.Impact = []string{"The claim is pending and has no bound PV. Kubernetes will reconcile any concurrent provisioning."}
	}
	_, err := a.storageConsumers(ctx, storageReference{namespace: pvc.Namespace, claim: pvc.Name}, true)
	if err != nil {
		var status = storageError(err, "Could not verify all claim consumers, or a workload, clone, or snapshot still references the claim.")
		return plan, status
	}
	if err := (storageSource{ns: pvc.Namespace, name: pvc.Name}).check(ctx, a.base, a.caller); err != nil {
		return plan, err
	}
	if pv != nil && pv.Spec.CSI != nil {
		if err := a.checkSnapshotContents(ctx, pv.Spec.CSI); err != nil {
			return plan, err
		}
		plan.result.Impact = append(plan.result.Impact, "Verify independent recovery data first. Provider snapshots outside CSI and application-specific references may depend on this volume.")
	}
	plan.result.Impact = append(plan.result.Impact, "The checked dependency inventories are clear. Kubernetes still enforces claim protection as controllers reconcile.")
	plan.execute = func(ctx context.Context, dry bool) error {
		err := a.core.PersistentVolumeClaims(pvc.Namespace).Delete(ctx, pvc.Name, storageDeleteOptions(pvc, dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return nil
	}
	return plan, nil
}

func (a storageAPI) planClass(ctx context.Context, in client.StorageChange) (storageCorePlan, error) {
	if in.Action == "delete" {
		return a.planClassDelete(ctx, in.Name, in.TargetUid)
	}
	plan := storageCorePlan{}
	provisioner, binding, expansion := storageLocalPath, storage.VolumeBindingWaitForFirstConsumer, false
	if in.Profile == "longhorn" {
		provisioner, binding, expansion = storageLonghorn, storage.VolumeBindingImmediate, true
	}
	sc, err := a.class(ctx, in.StorageClass)
	if err != nil {
		return plan, storageError(err, "Could not verify the selected provisioner class.")
	}
	if sc.DeletionTimestamp != nil || sc.Provisioner != provisioner {
		return plan, kube.E(http.StatusConflict, "The selected class does not use the requested provisioner.")
	}
	plan.versions = []storageVersion{storageRevision(sc)}
	if in.Profile == "longhorn" {
		driver, err := a.driver.CSIDrivers().Get(ctx, provisioner, meta.GetOptions{})
		if err != nil {
			return plan, storageError(err, "Could not verify the installed Longhorn CSI driver.")
		}
		if !storageIdentity(driver, "", provisioner) || driver.DeletionTimestamp != nil {
			return plan, kube.E(http.StatusConflict, "The Longhorn CSI driver is unavailable.")
		}
		plan.versions = append(plan.versions, storageRevision(driver))
	}
	_, err = a.class(ctx, in.Name)
	if err := storageAbsent(err, "Could not verify whether the class name is available."); err != nil {
		return plan, err
	}
	reclaim := core.PersistentVolumeReclaimPolicy(in.ReclaimPolicy)
	draft := &storage.StorageClass{
		ObjectMeta:  meta.ObjectMeta{Name: in.Name, Labels: map[string]string{storageManagedLabel: "true"}},
		Provisioner: provisioner, ReclaimPolicy: &reclaim, VolumeBindingMode: &binding, AllowVolumeExpansion: &expansion,
	}
	plan.result = client.StorageChangeResult{StorageClass: in.Name, ReclaimPolicy: in.ReclaimPolicy, Impact: []string{
		"Kubernetes creates a non-default StorageClass using the selected provisioner's defaults.",
		"The reclaim policy applies to new PVs provisioned by this class.",
	}}
	plan.execute = func(ctx context.Context, dry bool) error {
		got, err := a.driver.StorageClasses().Create(ctx, draft, storageCreateOptions(dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return storageAdmissionResult(dry, storageAdmitted(draft, got) &&
			(dry || storageIdentity(got, "", draft.Name)) && got.Provisioner == draft.Provisioner &&
			equality.Semantic.DeepEqual(got.ReclaimPolicy, draft.ReclaimPolicy) &&
			equality.Semantic.DeepEqual(got.VolumeBindingMode, draft.VolumeBindingMode) &&
			equality.Semantic.DeepEqual(got.AllowVolumeExpansion, draft.AllowVolumeExpansion) &&
			len(got.Parameters) == 0 && len(got.MountOptions) == 0 && len(got.AllowedTopologies) == 0 && len(got.Finalizers) == 0)
	}
	return plan, nil
}

func (a storageAPI) planClassDelete(ctx context.Context, name, uid string) (storageCorePlan, error) {
	plan := storageCorePlan{}
	sc, err := a.class(ctx, name)
	if err != nil {
		return plan, storageError(err, "Could not verify the StorageClass.")
	}
	if string(sc.UID) != uid {
		return plan, kube.E(409, "The selected resource was replaced. Refresh its details and review again.")
	}
	if !storageOwned(sc.ObjectMeta) || storageDefault(sc) || len(sc.Finalizers) != 0 {
		return plan, kube.E(http.StatusConflict, "Only a verified, non-default Cluster Desk class can be removed.")
	}
	claims, err := a.claims(ctx, "")
	if err != nil {
		return plan, storageError(err, "Could not verify all claim references.")
	}
	volumes, err := a.volumes(ctx)
	if err != nil {
		return plan, storageError(err, "Could not verify all volume references.")
	}
	if slices.ContainsFunc(claims, func(v core.PersistentVolumeClaim) bool { return storageClassName(&v) == name }) ||
		slices.ContainsFunc(volumes, func(v core.PersistentVolume) bool { return v.Spec.StorageClassName == name }) {
		return plan, kube.E(http.StatusConflict, "At least one claim or PV still uses this StorageClass.")
	}
	if _, err := a.storageConsumers(ctx, storageReference{class: name}, true); err != nil {
		return plan, storageError(err, "Could not verify all class consumers, or a workload template still references the class.")
	}
	plan.versions = []storageVersion{storageRevision(sc)}
	plan.result = client.StorageChangeResult{StorageClass: name, Impact: []string{
		"New requests for this class will stop provisioning. The checked inventories show no references.",
	}}
	plan.execute = func(ctx context.Context, dry bool) error {
		err := a.driver.StorageClasses().Delete(ctx, name, storageDeleteOptions(sc, dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return nil
	}
	return plan, nil
}

func storageCanRetain(pv *core.PersistentVolume, pvc *core.PersistentVolumeClaim) bool {
	return storageBinding(pvc, pv) && storageOwned(pvc.ObjectMeta) && storageDynamicPV(pv, pvc) &&
		pv.Spec.PersistentVolumeReclaimPolicy == core.PersistentVolumeReclaimDelete
}

func (a storageAPI) planVolume(ctx context.Context, in client.StorageChange) (storageCorePlan, error) {
	plan := storageCorePlan{}
	pv, err := a.volume(ctx, in.Name)
	if err != nil {
		return plan, storageError(err, "Could not verify the persistent volume.")
	}
	if string(pv.UID) != in.TargetUid {
		return plan, kube.E(409, "The selected resource was replaced. Refresh its details and review again.")
	}
	ref := pv.Spec.ClaimRef
	if ref == nil || ref.UID == "" || !kube.Label(ref.Namespace) || !storageValidName(ref.Name) {
		return plan, kube.E(http.StatusConflict, "The persistent volume has no verified claim reference.")
	}
	pvc, err := a.claim(ctx, ref.Namespace, ref.Name)
	if err != nil {
		return plan, storageError(err, "Could not verify the bound claim.")
	}
	if !storageCanRetain(pv, pvc) {
		return plan, kube.E(http.StatusConflict, "Only a Delete-policy PV provisioned for a verified Cluster Desk claim can be set to Retain.")
	}
	plan.versions = []storageVersion{storageRevision(pv), storageRevision(pvc)}
	plan.result = client.StorageChangeResult{
		Namespace: pvc.Namespace, VolumeName: pv.Name, ReclaimPolicy: "Retain",
		Impact: []string{"If the claim is later removed, Kubernetes leaves this PV and its data for manual reclamation."},
	}
	want := pv.DeepCopy()
	want.Spec.PersistentVolumeReclaimPolicy = core.PersistentVolumeReclaimRetain
	patch := storagePatch(pv, "/spec/persistentVolumeReclaimPolicy", "Retain")
	plan.execute = func(ctx context.Context, dry bool) error {
		got, err := a.core.PersistentVolumes().Patch(ctx, pv.Name, types.JSONPatchType, patch, storagePatchOptions(dry))
		if err != nil {
			return storageWriteError(err, dry)
		}
		return storageAdmissionResult(dry, storageAdmitted(want, got) &&
			equality.Semantic.DeepEqual(want.Spec, got.Spec) &&
			equality.Semantic.DeepEqual(want.Finalizers, got.Finalizers))
	}
	return plan, nil
}

// Bound decimal scale before apimachinery rounds tiny numbers using big.Int.
// E and Ei without an exponent are ordinary Kubernetes size suffixes.
func parseStorageQuantity(raw string) (resource.Quantity, error) {
	if i := strings.IndexAny(raw, "eE"); i >= 0 && raw[i:] != "E" && raw[i:] != "Ei" {
		if _, err := strconv.ParseInt(raw[i+1:], 10, 8); err != nil {
			return resource.Quantity{}, resource.ErrFormatWrong
		}
	}
	return resource.ParseQuantity(raw)
}
