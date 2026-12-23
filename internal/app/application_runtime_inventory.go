package app

import (
	"context"
	"maps"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typedapps "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
)

// A privateObservation lives for one read. It never changes the input
// journal's pins or shares workload evidence with a future confirmation.
type privateObservation struct {
	rec        *applicationRecord
	k          *kube.Clients
	api        *typedcore.CoreV1Client
	workloads  *typedapps.AppsV1Client
	owners     map[string]meta.ObjectMeta
	services   []*core.Service
	deployment *apps.Deployment
	stateful   *apps.StatefulSet
}

func observePrivateInventory(ctx context.Context, k *kube.Clients, rec applicationRecord, owners map[string]meta.ObjectMeta) (applicationRecord, error) {
	api, err := k.CoreV1()
	if err != nil {
		return rec, err
	}
	workloads, err := k.AppsV1()
	if err != nil {
		return rec, err
	}
	rec.UIDs = maps.Clone(rec.UIDs)
	if rec.UIDs == nil {
		rec.UIDs = map[string]string{}
	}

	o := privateObservation{rec: &rec, k: k, api: api, workloads: workloads, owners: owners}
	// A stage can stop without an error while resources converge or when
	// the operation requires investigation. Never fall through to access.
	if ok, err := o.checkInputs(ctx); !ok || err != nil {
		return rec, err
	}
	if ok, err := o.checkObjects(ctx); !ok || err != nil {
		return rec, err
	}
	if ok, err := o.checkEndpoints(ctx); !ok || err != nil {
		return rec, err
	}
	o.recordAccess()
	return rec, nil
}

func (o *privateObservation) drift(id string) (bool, error) {
	o.rec.Operation.State = "investigate"
	o.rec.Operation.NextCheck = "Verify ownership and reviewed settings for " + id + "."
	return false, nil
}

func (o *privateObservation) checkInputs(ctx context.Context) (bool, error) {
	rec, ns, api := o.rec, o.rec.Scope.Namespace, o.api
	if rec.ArchiveDigest == "" {
		return true, nil
	}
	for _, b := range rec.Attachments {
		if b.check(ctx, api, ns).State != a.Satisfied {
			return o.drift(b.Kind + "/" + b.Name)
		}
	}
	for name, uid := range rec.ClaimUIDs {
		claim, e := api.PersistentVolumeClaims(ns).Get(ctx, name, meta.GetOptions{})
		if e != nil && applicationDiscoveryFailure(e).State != a.Missing {
			return false, kube.SDKError(e)
		}
		if e != nil || uid == "" || uid != string(claim.UID) || claim.DeletionTimestamp != nil {
			return o.drift("PersistentVolumeClaim/" + name)
		}
		id := "PersistentVolumeClaim/" + name
		if b, ok := rec.Delayed[name]; ok {
			if !kube.Name(b.Grant.Class) || claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName != b.Grant.Class {
				return o.drift(id)
			}
			sc, err := b.Grant.class(ctx, o.k)
			if err != nil || !b.Grant.matches(sc) {
				return o.drift(id)
			}
			if claim.Status.Phase == core.ClaimPending && rec.UIDs[id] == "" {
				rec.updateProgress("storage", time.Now())
				return false, nil
			}
			if !acceptableClaim(claim, b.Mount) || !kube.Name(claim.Spec.VolumeName) {
				return o.drift(id)
			}
			volume, err := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
			if err != nil || !validVolume(volume, claim) || volume.Spec.StorageClassName != b.Grant.Class || rec.UIDs[id] != "" && rec.UIDs[id] != string(volume.UID) {
				return o.drift(id)
			}
			rec.UIDs[id] = string(volume.UID)
		} else if claim.Status.Phase != core.ClaimBound {
			return o.drift(id)
		}
	}
	if rec.Flux != nil {
		return true, nil
	}
	name := "chart-content-" + rec.Operation.Name
	id := "ConfigMap/" + name
	cm, e := api.ConfigMaps(ns).Get(ctx, name, meta.GetOptions{})
	if e != nil {
		if applicationDiscoveryFailure(e).State != a.Missing {
			return false, kube.SDKError(e)
		}
		if rec.UIDs[id] != "" {
			return o.drift(id)
		}
		return false, nil
	}
	if !matchesControllerArchive(cm, *rec) || rec.UIDs[id] != "" && rec.UIDs[id] != string(cm.UID) {
		return o.drift(id)
	}
	rec.UIDs[id] = string(cm.UID)
	return true, nil
}

func (o *privateObservation) checkTemplates(ctx context.Context, id string, d *apps.StatefulSet) (bool, error) {
	rec, ns, api := o.rec, o.rec.Scope.Namespace, o.api
	_, templates, valid := a.StatefulClaims(d)
	if !valid || len(templates) != len(rec.Templates) {
		return o.drift(id)
	}
	for claimName, decl := range templates {
		b, approved := rec.Templates[claimName]
		claimID := "PersistentVolumeClaim/" + claimName
		if !approved || b.Grant.Class != decl.Class || b.Mount.ClaimTemplate != decl.Template {
			return o.drift(claimID)
		}
		claim, e := api.PersistentVolumeClaims(ns).Get(ctx, claimName, meta.GetOptions{})
		if e != nil {
			if rec.UIDs[claimID] == "" && applicationDiscoveryFailure(e).State == a.Missing {
				rec.updateProgress("storage", time.Now())
				return false, nil
			}
			return o.drift(claimID)
		}
		if claim.UID == "" || claim.DeletionTimestamp != nil || len(claim.OwnerReferences) != 0 || claim.Spec.StorageClassName == nil ||
			*claim.Spec.StorageClassName != decl.Class || claim.CreationTimestamp.Before(&d.CreationTimestamp) ||
			rec.UIDs[claimID] != "" && rec.UIDs[claimID] != string(claim.UID) || claim.Spec.DataSource != nil || claim.Spec.DataSourceRef != nil {
			return o.drift(claimID)
		}
		rec.UIDs[claimID] = string(claim.UID)
		volumeID := "VolumeFor/" + claimName
		if claim.Status.Phase == core.ClaimPending && rec.UIDs[volumeID] == "" {
			rec.updateProgress("storage", time.Now())
			return false, nil
		}
		sc, e := b.Grant.class(ctx, o.k)
		if e != nil || !b.Grant.templateClass(sc) || !acceptableClaim(claim, b.Mount) || !kube.Name(claim.Spec.VolumeName) {
			return o.drift(claimID)
		}
		volume, e := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
		if e != nil || !validVolume(volume, claim) || volume.Spec.StorageClassName != decl.Class || rec.UIDs[volumeID] != "" && rec.UIDs[volumeID] != string(volume.UID) {
			return o.drift(claimID)
		}
		rec.UIDs[volumeID] = string(volume.UID)
	}
	return true, nil
}

func (o *privateObservation) checkObjects(ctx context.Context) (bool, error) {
	rec, ns, api := o.rec, o.rec.Scope.Namespace, o.api
	ready := true
	var scheduled *batch.CronJob
	for _, id := range rec.Objects {
		kind, name, _ := strings.Cut(id, "/")
		var err error
		var obj meta.Object
		var fingerprint string
		switch kind {
		case "CronJob":
			jobs, e := o.k.BatchV1()
			if e != nil {
				return false, e
			}
			scheduled, err = jobs.CronJobs(ns).Get(ctx, name, meta.GetOptions{})
			if err == nil {
				obj = scheduled
				fingerprint = scheduleFingerprint(scheduled)
				if scheduled.Spec.Suspend == nil || !*scheduled.Spec.Suspend || len(scheduled.Status.Active) > 0 || scheduled.Status.LastScheduleTime != nil || scheduled.Status.LastSuccessfulTime != nil {
					return o.drift(id)
				}
			}
		case "ConfigMap":
			cm, e := api.ConfigMaps(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = cm
				fingerprint = configFingerprint(cm)
			}
		case "StatefulSet":
			d, e := o.workloads.StatefulSets(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = d
				fingerprint = statefulFingerprint(d)
				o.stateful = d
				if ok, err := o.checkTemplates(ctx, id, d); !ok || err != nil {
					return false, err
				}
				ready = ready && d.Status.ObservedGeneration >= d.Generation && d.Status.ReadyReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1 && d.Status.CurrentRevision != "" && d.Status.CurrentRevision == d.Status.UpdateRevision
			}
		case "Deployment":
			d, e := o.workloads.Deployments(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = d
				o.deployment = d
				fingerprint = workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas)
				ready = ready && deploymentConverged(d)
			}
		case "Service":
			service, e := api.Services(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if err == nil {
				o.services = append(o.services, service)
				obj = service
				fingerprint = serviceFingerprint(service)
			}
		case "ServiceAccount":
			sa, e := api.ServiceAccounts(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = sa
				fingerprint = accountFingerprint(sa)
			}
		default:
			return o.drift(id)
		}
		if err != nil {
			if applicationDiscoveryFailure(err).State != a.Missing {
				return false, kube.SDKError(err)
			}
			if rec.UIDs[id] != "" {
				return o.drift(id)
			}
			ready = false
			continue
		}
		labels := obj.GetAnnotations()
		uid := string(obj.GetUID())
		if uid == "" || obj.GetDeletionTimestamp() != nil || labels["meta.helm.sh/release-name"] != rec.Operation.Name || labels["meta.helm.sh/release-namespace"] != ns || rec.Fingerprints[id] != fingerprint || rec.UIDs[id] != "" && rec.UIDs[id] != uid {
			return o.drift(id)
		}
		rec.UIDs[id] = uid
	}
	if ready && scheduled != nil {
		rec.Operation.State = "suspended"
		rec.Operation.NextCheck = "Schedule " + scheduled.Spec.Schedule + " is suspended. No scheduled run observed. Check repository permissions before enabling it."
		return false, nil
	}
	if !ready || len(o.services) == 0 {
		rec.updateProgress(waitingStage(ctx, o.k, ns, o.deployment, o.stateful), time.Now())
		return false, nil
	}
	return true, nil
}
