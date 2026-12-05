package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	snapshotclient "github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/typed/volumesnapshot/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	storageclient "k8s.io/client-go/kubernetes/typed/storage/v1"
)

const recoveryReviewLifetime = 5 * time.Minute

var recoveryReviewKey = func() [32]byte {
	var key [32]byte
	rand.Read(key[:])
	return key
}()

type recoveryRevision struct {
	UID, Version string
}

type recoveryReview struct {
	Actor, Role, Cluster, Namespace string
	Expires                         int
	Intent                          client.StorageRecoveryRequest
	Revisions                       []recoveryRevision
}

func (r recoveryReview) token() []byte {
	data, _ := json.Marshal(r)
	mac := hmac.New(sha256.New, recoveryReviewKey[:])
	mac.Write(data)
	return mac.Sum(nil)
}

func (r *recoveryReview) bind(items ...meta.ObjectMeta) {
	for _, item := range items {
		r.Revisions = append(r.Revisions, recoveryRevision{string(item.UID), item.ResourceVersion})
	}
}

type recoveryClients struct {
	snapshots snapshotclient.SnapshotV1Interface
	core      coreclient.CoreV1Interface
	storage   storageclient.StorageV1Interface
}

type recoveryPlan struct {
	review recoveryReview
	result client.StorageRecoveryResult

	newSnapshot *snapshot.VolumeSnapshot
	newClaim    *core.PersistentVolumeClaim
	toDelete    *snapshot.VolumeSnapshot
}

func validateRecoveryIntent(in *client.StorageRecoveryRequest) error {
	if !storageValidName(in.Name) {
		return kube.E(400, "Enter a valid snapshot name.")
	}
	switch in.Operation {
	case "snapshot", "backup":
		if !storageValidName(in.SourceClaim) || !storageValidName(in.SnapshotClass) || in.DestinationClaim != "" || in.StorageClass != "" || in.Size != "" || in.AccessMode != "" || in.SnapshotUid != "" || len(in.SourceClaimUid) > 128 {
			return kube.E(400, "Supply a source claim and an explicit snapshot class in the selected scope.")
		}
	case "restore":
		if !storageValidName(in.DestinationClaim) || !storageValidName(in.StorageClass) || in.SourceClaim != "" || in.SnapshotClass != "" || in.SourceClaimUid != "" || len(in.SnapshotUid) > 128 || len(in.Size) > 32 {
			return kube.E(400, "Supply a new claim name, an explicit storage class and a restoration size.")
		}
		qty, err := resource.ParseQuantity(in.Size)
		if err != nil || qty.Sign() <= 0 || qty.Cmp(*resource.NewQuantity(qty.Value(), resource.DecimalSI)) != 0 {
			return kube.E(400, "Enter a positive Kubernetes quantity in whole bytes, such as 20Gi.")
		}
		in.Size = qty.String()
		if in.AccessMode == "" {
			in.AccessMode = string(core.ReadWriteOnce)
		}
		switch core.PersistentVolumeAccessMode(in.AccessMode) {
		case core.ReadWriteOnce, core.ReadOnlyMany, core.ReadWriteMany, core.ReadWriteOncePod:
		default:
			return kube.E(400, "Select a supported Kubernetes claim access mode.")
		}
	case "delete":
		if in.SourceClaim != "" || in.SnapshotClass != "" || in.DestinationClaim != "" || in.StorageClass != "" || in.Size != "" || in.AccessMode != "" || in.SourceClaimUid != "" || len(in.SnapshotUid) > 128 {
			return kube.E(400, "Supply only the snapshot to delete.")
		}
	default:
		return kube.E(400, "Select snapshot, backup, restore or delete.")
	}
	return nil
}

func (s *Server) changeStorageRecovery(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns := r.Context(), r.PathValue("ns")
	actor := s.principal(r)
	if !kube.Label(ns) {
		return kube.E(400, "Select a valid namespace.")
	}
	if !s.writable(r) || s.Mode == "managed" && (s.Managed == nil || actor.role != "administrator" || !s.managesNamespace(r, ns)) {
		return kube.E(403, "Storage recovery changes require administrator access to the selected namespace.")
	}
	var in client.StorageRecoveryRequest
	if err := decodeLimit(w, r, &in, 8<<10); err != nil {
		return err
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.action = "review"
		if in.Confirm != nil {
			rec.action = "apply"
		}
	}
	if err := validateRecoveryIntent(&in); err != nil {
		return err
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.storageOperation = in.Operation
	}
	name := in.Name
	if in.Operation == "restore" {
		name = in.DestinationClaim
	}
	created(w, name)
	confirm := in.Confirm
	in.Confirm = nil
	now := time.Now()
	review := recoveryReview{Actor: actor.actor, Role: actor.role, Cluster: s.Cluster.Base, Namespace: ns, Expires: int(now.Add(recoveryReviewLifetime).Unix()), Intent: in}
	var reviewedToken []byte
	if confirm != nil {
		if confirm.Name != name || confirm.Expires <= int(now.Unix()) || confirm.Expires > review.Expires || len(confirm.Token) != sha256.Size*2 {
			return kube.E(409, "Review the change again and enter the exact resource name.")
		}
		var err error
		reviewedToken, err = hex.DecodeString(confirm.Token)
		if err != nil {
			return kube.E(409, "Review the change again and enter the exact resource name.")
		}
		review.Expires = confirm.Expires
	}
	dependencies, err := s.recoveryClients(h, in.Operation == "restore")
	if err != nil {
		return err
	}
	plan, err := dependencies.resolve(ctx, review)
	if err != nil {
		return err
	}
	token := plan.review.token()
	if confirm != nil && !hmac.Equal(reviewedToken, token) {
		return kube.E(409, "The reviewed request, actor, or Kubernetes resource changed. Review the change again.")
	}
	if _, err := dependencies.commit(ctx, plan, true); err != nil {
		return err
	}
	if confirm == nil {
		plan.result.State, plan.result.Token, plan.result.Expires = "review", hex.EncodeToString(token), &review.Expires
		output(w, http.StatusOK, plan.result)
		return nil
	}

	// Admission dry run does not reserve a name or lock a dependency. Resolve
	// the same live objects again before committing the single-object write.
	plan, err = dependencies.resolve(ctx, review)
	if err != nil {
		return err
	}
	if time.Now().Unix() >= int64(confirm.Expires) || !hmac.Equal(reviewedToken, plan.review.token()) {
		return kube.E(409, "The reviewed change expired or a dependency changed. Review the change again.")
	}
	uid, err := dependencies.commit(ctx, plan, false)
	if err != nil {
		return err
	}
	plan.result.State, plan.result.UID = "accepted", uid
	output(w, http.StatusAccepted, plan.result)
	return nil
}

func (s *Server) recoveryClients(h *http.Client, usesStorage bool) (recoveryClients, error) {
	base := s.Cluster.Base
	var c recoveryClients
	var err error
	c.snapshots, err = kube.CSISnapshots(base, h)
	if err != nil {
		return c, recoveryError(err, "The CSI snapshot API could not be opened.")
	}
	c.core, err = kube.NewClients(base, h).CoreV1()
	if err != nil {
		return c, recoveryError(err, "The Kubernetes core API could not be opened.")
	}
	if usesStorage {
		c.storage, err = kube.Storage(base, h)
		if err != nil {
			return c, recoveryError(err, "The StorageClass API could not be opened.")
		}
	}
	return c, nil
}

func (c recoveryClients) resolve(ctx context.Context, review recoveryReview) (recoveryPlan, error) {
	ns, in := review.Namespace, review.Intent
	plan := recoveryPlan{review: review, result: client.StorageRecoveryResult{Namespace: ns, Operation: in.Operation, Name: in.Name, Snapshot: in.Name}}
	namespace, err := c.core.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return plan, recoveryError(err, "The namespace identity could not be verified.")
	}
	if !recoveryIdentity(namespace.ObjectMeta, "", ns) || namespace.DeletionTimestamp != nil || namespace.Status.Phase != core.NamespaceActive {
		return plan, kube.E(409, "Select an active namespace with a known identity.")
	}
	plan.review.bind(namespace.ObjectMeta)
	switch in.Operation {
	case "snapshot", "backup":
		err = c.resolveSnapshotCreate(ctx, &plan)
	case "restore":
		err = c.resolveRestore(ctx, &plan)
	case "delete":
		err = c.resolveSnapshotDelete(ctx, &plan)
	}
	return plan, err
}

func recoveryDestinationFree(err error, kind string) error {
	switch {
	case err == nil:
		return kube.E(409, "A "+kind+" with the destination name already exists. Choose a new name.")
	case recoveryCode(err) == http.StatusNotFound:
		return nil
	default:
		return recoveryError(err, "The destination name could not be checked for conflicts.")
	}
}

func (c recoveryClients) resolveSnapshotCreate(ctx context.Context, p *recoveryPlan) error {
	ns, in := p.review.Namespace, p.review.Intent
	_, err := c.snapshots.VolumeSnapshots(ns).Get(ctx, in.Name, meta.GetOptions{})
	if err := recoveryDestinationFree(err, "snapshot"); err != nil {
		return err
	}
	class, err := c.snapshots.VolumeSnapshotClasses().Get(ctx, in.SnapshotClass, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The selected snapshot class could not be verified.")
	}
	if !validRecoveryClass(class, in.SnapshotClass) {
		return kube.E(409, "The selected snapshot class has an unexpected identity, driver or retention policy.")
	}
	if recoveryClassKind(class.Driver, class.Parameters["type"]) != in.Operation {
		return kube.E(422, "Select a snapshot class whose recovery type matches this action. Longhorn uses backup when its type is omitted.")
	}
	claim, err := c.core.PersistentVolumeClaims(ns).Get(ctx, in.SourceClaim, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The source claim could not be read in the selected namespace.")
	}
	if !recoveryIdentity(claim.ObjectMeta, ns, in.SourceClaim) || claim.DeletionTimestamp != nil || claim.Status.Phase != core.ClaimBound || !storageValidName(claim.Spec.VolumeName) {
		return kube.E(409, "Select a bound source claim with a verified identity.")
	}
	if in.SourceClaimUid != "" && in.SourceClaimUid != string(claim.UID) {
		return kube.E(409, "The source claim was replaced. Refresh the claim before creating a recovery point.")
	}
	pv, err := c.core.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The source claim's persistent volume could not be verified.")
	}
	ref := pv.Spec.ClaimRef
	if !recoveryIdentity(pv.ObjectMeta, "", claim.Spec.VolumeName) || pv.DeletionTimestamp != nil || pv.Status.Phase != core.VolumeBound ||
		ref == nil || ref.Name != claim.Name || ref.Namespace != claim.Namespace || ref.UID != claim.UID || ref.FieldPath != "" ||
		ref.Kind != "" && ref.Kind != "PersistentVolumeClaim" || ref.APIVersion != "" && ref.APIVersion != "v1" {
		return kube.E(409, "The source claim and persistent volume do not have a matching binding.")
	}
	csi := pv.Spec.CSI
	if csi == nil || csi.VolumeHandle == "" {
		return kube.E(422, "This volume has no CSI driver binding. Local-path volumes do not support CSI recovery.")
	}
	if csi.Driver != class.Driver {
		return kube.E(422, "The snapshot class driver does not match the source volume's CSI driver.")
	}
	p.review.bind(class.ObjectMeta, claim.ObjectMeta, pv.ObjectMeta)
	p.result.SourceClaim, p.result.SnapshotClass = claim.Name, class.Name
	p.result.Kind, p.result.Driver, p.result.RetentionPolicy = in.Operation, class.Driver, string(class.DeletionPolicy)
	p.newSnapshot = &snapshot.VolumeSnapshot{
		TypeMeta: meta.TypeMeta{APIVersion: recoveryAPIVersion, Kind: "VolumeSnapshot"},
		ObjectMeta: meta.ObjectMeta{
			Name: in.Name, Namespace: ns,
			Labels: map[string]string{recoveryOwnedLabel: "true"},
			Annotations: map[string]string{
				recoverySourceKey: recoverySourceDigest(csi.Driver, csi.VolumeHandle),
				recoveryKindKey:   in.Operation,
			},
		},
		Spec: snapshot.VolumeSnapshotSpec{
			VolumeSnapshotClassName: &class.Name,
			Source:                  snapshot.VolumeSnapshotSource{PersistentVolumeClaimName: &claim.Name},
		},
	}
	return nil
}

func (c recoveryClients) resolveRestore(ctx context.Context, p *recoveryPlan) error {
	ns, in := p.review.Namespace, p.review.Intent
	_, err := c.core.PersistentVolumeClaims(ns).Get(ctx, in.DestinationClaim, meta.GetOptions{})
	if err := recoveryDestinationFree(err, "claim"); err != nil {
		return err
	}
	class, err := c.storage.StorageClasses().Get(ctx, in.StorageClass, meta.GetOptions{})
	if err != nil {
		return recoveryError(err, "The destination storage class could not be verified.")
	}
	if !recoveryIdentity(class.ObjectMeta, "", in.StorageClass) || class.DeletionTimestamp != nil {
		return kube.E(409, "The destination storage class identity changed or is unavailable.")
	}
	item, err := recoveryReadSnapshot(ctx, c.snapshots, ns, in.Name)
	if err != nil {
		return err
	}
	if in.SnapshotUid != "" && in.SnapshotUid != string(item.UID) {
		return kube.E(409, "The snapshot was replaced. Refresh its details before reviewing again.")
	}
	info, content := recoverySnapshotDetails(ctx, c.snapshots, item)
	if !info.Restorable {
		return recoveryUnverified(info, "The snapshot is not ready for restore.")
	}
	if class.Provisioner != info.Driver {
		return kube.E(422, "The destination storage class provisioner does not match the snapshot's CSI driver.")
	}
	// Longhorn sets one of these parameters from the reviewed recovery point
	// and can preserve the other from the StorageClass. An alternate source
	// in the class makes the requested restore ambiguous.
	if info.Driver == recoveryLonghorn && (class.Parameters["fromBackup"] != "" || class.Parameters["dataSource"] != "") {
		return kube.E(422, "Select a Longhorn storage class without a preconfigured data source.")
	}
	requested := resource.MustParse(in.Size)
	minimum := resource.MustParse(info.RestoreSize)
	if requested.Cmp(minimum) < 0 {
		return kube.E(422, "Request at least the minimum restore size shown for this snapshot.")
	}
	p.review.bind(class.ObjectMeta, item.ObjectMeta, content.ObjectMeta)
	p.result.Name, p.result.StorageClass, p.result.Size = in.DestinationClaim, class.Name, requested.String()
	p.result.SourceClaim, p.result.SnapshotClass = info.SourceClaim, info.SnapshotClass
	p.result.Kind, p.result.Driver, p.result.VolumeMode, p.result.AccessMode = info.Kind, info.Driver, info.VolumeMode, in.AccessMode
	group, mode := recoveryGroup, core.PersistentVolumeMode(info.VolumeMode)
	p.newClaim = &core.PersistentVolumeClaim{
		TypeMeta:   meta.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
		ObjectMeta: meta.ObjectMeta{Name: in.DestinationClaim, Namespace: ns, Labels: map[string]string{recoveryOwnedLabel: "true"}},
		Spec: core.PersistentVolumeClaimSpec{
			StorageClassName: &class.Name,
			VolumeMode:       &mode,
			AccessModes:      []core.PersistentVolumeAccessMode{core.PersistentVolumeAccessMode(in.AccessMode)},
			Resources:        core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: requested}},
			DataSource:       &core.TypedLocalObjectReference{APIGroup: &group, Kind: "VolumeSnapshot", Name: item.Name},
		},
	}
	return nil
}

func (c recoveryClients) resolveSnapshotDelete(ctx context.Context, p *recoveryPlan) error {
	ns, name := p.review.Namespace, p.review.Intent.Name
	item, err := recoveryReadSnapshot(ctx, c.snapshots, ns, name)
	if err != nil {
		return err
	}
	if want := p.review.Intent.SnapshotUid; want != "" && want != string(item.UID) {
		return kube.E(409, "The snapshot was replaced. Refresh its details before reviewing again.")
	}
	info, content := recoverySnapshotDetails(ctx, c.snapshots, item)
	if !info.Managed {
		return kube.E(409, "Manage this snapshot through its owner. Cluster Desk deletes only snapshots it manages.")
	}
	if content != nil && (externallyManaged(content.ObjectMeta) || len(content.OwnerReferences) != 0) {
		return kube.E(409, "The snapshot content has an external owner or protection marker.")
	}
	if !info.Deletable {
		return recoveryUnverified(info, "The snapshot and its retention policy could not be verified for removal.")
	}
	if err := c.checkRecoveryConsumers(ctx, ns, name); err != nil {
		return err
	}
	p.review.bind(item.ObjectMeta, content.ObjectMeta)
	p.result.SourceClaim, p.result.SnapshotClass = info.SourceClaim, info.SnapshotClass
	p.result.Kind, p.result.Driver, p.result.RetentionPolicy = info.Kind, info.Driver, info.RetentionPolicy
	p.toDelete = item
	return nil
}

func recoveryUnverified(info client.RecoverySnapshot, fallback string) error {
	switch info.Binding {
	case "denied":
		return kube.E(403, info.Message)
	case "unavailable":
		return kube.E(502, info.Message)
	}
	if info.Message != "" {
		return kube.E(409, info.Message)
	}
	return kube.E(409, fallback)
}

func (c recoveryClients) checkRecoveryConsumers(ctx context.Context, ns, name string) error {
	inUse := kube.E(409, "A claim is still restoring from this snapshot. Wait for it to bind before removing the snapshot.")
	err := recoveryEach(func(opts meta.ListOptions) ([]core.PersistentVolumeClaim, string, error) {
		page, err := c.core.PersistentVolumeClaims(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(item core.PersistentVolumeClaim) error {
		if !recoveryIdentity(item.ObjectMeta, ns, item.Name) {
			return kube.E(502, "Kubernetes returned an unexpected claim identity.")
		}
		if item.Status.Phase == core.ClaimBound {
			return nil
		}
		source, ref := item.Spec.DataSource, item.Spec.DataSourceRef
		if source != nil && recoveryReferencesSnapshot(source.APIGroup, source.Kind, source.Name, name) ||
			ref != nil && (ref.Namespace == nil || *ref.Namespace == "" || *ref.Namespace == ns) && recoveryReferencesSnapshot(ref.APIGroup, ref.Kind, ref.Name, name) {
			return inUse
		}
		return nil
	})
	if err == nil || err == inUse {
		return err
	}
	return recoveryError(err, "Claims restoring from this snapshot could not be checked. Refresh to retry.")
}

func recoveryReferencesSnapshot(group *string, kind, got, name string) bool {
	return group != nil && *group == recoveryGroup && kind == "VolumeSnapshot" && got == name
}

func (c recoveryClients) commit(ctx context.Context, p recoveryPlan, dryRun bool) (string, error) {
	create := meta.CreateOptions{FieldManager: recoveryManager, FieldValidation: meta.FieldValidationStrict}
	if dryRun {
		create.DryRun = []string{meta.DryRunAll}
	}
	ns := p.review.Namespace
	switch {
	case p.newSnapshot != nil:
		want := p.newSnapshot
		got, err := c.snapshots.VolumeSnapshots(ns).Create(ctx, want, create)
		if err != nil {
			return "", recoveryCommitError(err, dryRun)
		}
		if !recoveryAdmittedMeta(want.ObjectMeta, got.ObjectMeta, nil, dryRun) || !reflect.DeepEqual(want.Spec, got.Spec) {
			return "", recoveryAdmissionMismatch(dryRun)
		}
		return string(got.UID), nil
	case p.newClaim != nil:
		want := p.newClaim
		got, err := c.core.PersistentVolumeClaims(ns).Create(ctx, want, create)
		if err != nil {
			return "", recoveryCommitError(err, dryRun)
		}
		if !recoveryAdmittedMeta(want.ObjectMeta, got.ObjectMeta, []string{"kubernetes.io/pvc-protection"}, dryRun) || !recoveryAdmittedClaim(want.Spec, got.Spec) {
			return "", recoveryAdmissionMismatch(dryRun)
		}
		return string(got.UID), nil
	case p.toDelete != nil:
		item := p.toDelete
		deleteOptions := meta.DeleteOptions{
			Preconditions: &meta.Preconditions{UID: &item.UID, ResourceVersion: &item.ResourceVersion},
			DryRun:        create.DryRun,
		}
		if err := c.snapshots.VolumeSnapshots(ns).Delete(ctx, item.Name, deleteOptions); err != nil {
			return "", recoveryCommitError(err, dryRun)
		}
		return string(item.UID), nil
	default:
		return "", kube.E(502, "The storage recovery operation has no verified write plan.")
	}
}

func recoveryAdmittedMeta(want, got meta.ObjectMeta, allowedFinalizers []string, dryRun bool) bool {
	return got.Name == want.Name && got.Namespace == want.Namespace && got.GenerateName == "" && got.DeletionTimestamp == nil && len(got.OwnerReferences) == 0 &&
		maps.Equal(want.Labels, got.Labels) && maps.Equal(want.Annotations, got.Annotations) &&
		!slices.ContainsFunc(got.Finalizers, func(value string) bool { return !slices.Contains(allowedFinalizers, value) }) &&
		(dryRun || got.UID != "" && got.ResourceVersion != "")
}

func recoveryAdmittedClaim(want, got core.PersistentVolumeClaimSpec) bool {
	// Kubernetes may mirror a same-namespace DataSource to DataSourceRef.
	if ref := got.DataSourceRef; ref != nil {
		if ref.Namespace != nil && *ref.Namespace != "" || !recoveryReferencesSnapshot(ref.APIGroup, ref.Kind, ref.Name, want.DataSource.Name) {
			return false
		}
		got.DataSourceRef = nil
	}
	storage := got.Resources.Requests[core.ResourceStorage]
	if storage.Cmp(want.Resources.Requests[core.ResourceStorage]) != 0 || len(got.Resources.Requests) != 1 {
		return false
	}
	got.Resources.Requests = want.Resources.Requests
	return reflect.DeepEqual(want, got)
}

func recoveryCommitError(err error, dryRun bool) error {
	if dryRun {
		return recoveryError(err, "Kubernetes did not admit the dry run. Check the current resource state, access and admission policy.")
	}
	return recoveryError(err, "The change was not confirmed. Refresh and check the target before reviewing again.")
}

func recoveryAdmissionMismatch(dryRun bool) error {
	if dryRun {
		return kube.E(409, "Admission changed the reviewed resource or destination. Check cluster admission policy before reviewing again.")
	}
	return kube.E(409, "Kubernetes returned an unexpected resource after the write. Check the target before reviewing again.")
}
