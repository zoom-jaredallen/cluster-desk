package app

import (
	"context"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

// applicationStorage belongs to one assessment. Rechecking a review always
// reads the objects again, even when the proposed bindings have not changed.
type applicationStorage struct {
	grant          applicationApproval
	prepared       *preparedApplication
	facts          map[string]a.Evidence
	volumes        []core.PersistentVolume
	writable       resource.Quantity
	writableClaims int
}

func (s *applicationStorage) assess(ctx context.Context, k *kube.Clients, api typed.CoreV1Interface, in client.ApplicationIntent, mounts []a.Mount, templates map[string]a.TemplateClaim) *client.ApplicationAssessment {
	seen := map[string]bool{}
	for _, m := range mounts {
		// Profile validation guarantees identical constraints at every mount.
		if seen[m.Input] {
			continue
		}
		seen[m.Input] = true
		var stop *client.ApplicationAssessment
		if m.ClaimTemplate != "" {
			stop = s.template(ctx, k, api, m, templates)
		} else {
			stop = s.existing(ctx, k, api, m, in.Answers[m.Input])
		}
		if stop != nil {
			return stop
		}
	}
	if len(s.prepared.templates) != len(templates) || len(templates) != len(s.grant.TemplateClasses) || len(s.prepared.delayed) != len(s.grant.Delayed) {
		return assessmentStop("blocked", "storage", "Review the approved storage bindings.")
	}
	return nil
}

func selectClaimTemplate(m a.Mount, rule applicationDelayedClaim, reconciler string, templates map[string]a.TemplateClaim) (string, *client.ApplicationAssessment) {
	if !kube.Name(rule.Class) || reconciler != "k3s" {
		return "", assessmentStop("blocked", "storage", "Approve the exact storage class for this StatefulSet.")
	}
	for name, d := range templates {
		if name != "" && d.Template == m.ClaimTemplate && d.Class == rule.Class && d.Size == m.MinimumCapacity {
			return name, nil
		}
	}
	return "", assessmentStop("blocked", "storage", "Verify the chart's retained claim template.")
}

func (s *applicationStorage) template(ctx context.Context, k *kube.Clients, api typed.CoreV1Interface, m a.Mount, templates map[string]a.TemplateClaim) *client.ApplicationAssessment {
	rule := s.grant.TemplateClasses[m.Input]
	name, stop := selectClaimTemplate(m, rule, s.grant.Reconciler, templates)
	if stop != nil {
		return stop
	}
	if _, err := api.PersistentVolumeClaims(s.grant.Namespace).Get(ctx, name, meta.GetOptions{}); err == nil || applicationDiscoveryFailure(err).State != a.Missing {
		return assessmentStop("blocked", "storage", "Verify the chart will create a new volume without adopting existing data.")
	}
	class, err := rule.class(ctx, k)
	if err != nil || !rule.templateClass(class) {
		return assessmentStop("unverified", "storage", "Verify the approved provisioner and storage class.")
	}
	if s.prepared.templates == nil {
		s.prepared.templates = map[string]observedDelayedClaim{}
	}
	s.prepared.templates[name] = observedDelayedClaim{rule, m}
	s.facts["template/"+name] = a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{class.UID, class.ResourceVersion, templates[name]})}
	s.addWritable(resource.MustParse(m.MinimumCapacity))
	return nil
}

func (s *applicationStorage) addWritable(size resource.Quantity) {
	s.writableClaims++
	s.writable.Add(size)
}

func (s *applicationStorage) existing(ctx context.Context, k *kube.Clients, api typed.CoreV1Interface, m a.Mount, answer client.ApplicationAnswer) *client.ApplicationAssessment {
	if answer.Name == "" || answer.UID == "" {
		return assessmentStop("needsInput", "storage", "Choose an existing claim and its current identity.")
	}
	if s.grant.ClaimUIDs[m.Input] != answer.UID {
		return assessmentStop("blocked", "claim-identity", "Reapprove the selected volume before proceeding.")
	}
	key := "binding/" + m.Input + "/" + answer.Name
	claim, err := api.PersistentVolumeClaims(s.grant.Namespace).Get(ctx, answer.Name, meta.GetOptions{})
	if err != nil {
		s.facts[key] = applicationDiscoveryFailure(err)
		return nil
	}
	if rule, ok := s.grant.Delayed[m.Input]; ok {
		if s.grant.Reconciler != "k3s" || !kube.Name(rule.Class) || string(claim.UID) != answer.UID || claim.Name != answer.Name || claim.Namespace != s.grant.Namespace {
			return assessmentStop("blocked", "claim-identity", "Check the approved pending claim and namespace.")
		}
		class, err := rule.class(ctx, k)
		fact, stop := delayedEvidence(rule, m, claim, class, err)
		if stop != nil {
			return stop
		}
		if s.prepared.delayed == nil {
			s.prepared.delayed = map[string]observedDelayedClaim{}
		}
		s.prepared.delayed[answer.Name] = observedDelayedClaim{rule, m}
		s.facts[key] = fact
		s.addWritable(claim.Spec.Resources.Requests[core.ResourceStorage])
		return nil
	}
	if string(claim.UID) != answer.UID || !acceptableClaim(claim, m) {
		s.facts[key] = a.Evidence{State: a.Incompatible}
		return nil
	}
	volume, err := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
	fact := retainedEvidence(claim, volume, err)
	s.facts[key] = fact
	if fact.State == a.Satisfied {
		s.volumes = append(s.volumes, *volume)
		if !m.ReadOnly {
			s.addWritable(claim.Status.Capacity[core.ResourceStorage])
		}
	}
	return nil
}

func delayedEvidence(rule applicationDelayedClaim, m a.Mount, claim *core.PersistentVolumeClaim, class *storage.StorageClass, err error) (a.Evidence, *client.ApplicationAssessment) {
	if err != nil {
		return a.Evidence{}, assessmentStop("unverified", "storage", "Verify access to the selected storage class.")
	}
	if !rule.allowed(claim, class, m) {
		return a.Evidence{}, assessmentStop("blocked", "storage", "Review the pending claim and delayed storage class again.")
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{claim.UID, claim.ResourceVersion, class.UID, class.ResourceVersion})}, nil
}

func retainedEvidence(claim *core.PersistentVolumeClaim, volume *core.PersistentVolume, err error) a.Evidence {
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if !validVolume(volume, claim) {
		return a.Evidence{State: a.Incompatible}
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{claim.UID, claim.ResourceVersion, volume.UID, volume.ResourceVersion})}
}

func acceptableClaim(c *core.PersistentVolumeClaim, m a.Mount) bool {
	if c.UID == "" || c.DeletionTimestamp != nil || c.Status.Phase != core.ClaimBound || c.Spec.VolumeName == "" || c.Spec.VolumeMode != nil && *c.Spec.VolumeMode != core.PersistentVolumeFilesystem {
		return false
	}
	return claimResources(c.Status.Capacity, c.Status.AccessModes, m)
}
func claimResources(capacity core.ResourceList, modes []core.PersistentVolumeAccessMode, m a.Mount) bool {
	if m.MinimumCapacity != "" {
		q := capacity[core.ResourceStorage]
		if q.Cmp(resource.MustParse(m.MinimumCapacity)) < 0 {
			return false
		}
	}
	for _, mode := range modes {
		if m.AccessMode != "" && m.AccessMode != string(mode) {
			continue
		}
		if mode == core.ReadWriteMany || mode == core.ReadWriteOnce || mode == core.ReadWriteOncePod || m.ReadOnly && mode == core.ReadOnlyMany {
			return true
		}
	}
	return false
}
func validVolume(v *core.PersistentVolume, c *core.PersistentVolumeClaim) bool {
	ref := v.Spec.ClaimRef
	return v.UID != "" && v.Status.Phase == core.VolumeBound && v.DeletionTimestamp == nil && ref != nil && ref.Namespace == c.Namespace && ref.Name == c.Name && ref.UID == c.UID
}
