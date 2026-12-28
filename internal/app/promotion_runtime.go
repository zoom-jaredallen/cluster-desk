package app

import (
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

var promotionRuntimeMismatch = kube.E(409, "A running container digest does not match its verified node platform.")

func (q *promotionSession) runtime(dep *apps.Deployment, container, image string, evidence promotionEvidence) error {
	missing := kube.E(409, "Current ReplicaSet or Pod evidence is incomplete.")
	selector, err := meta.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil || selector.Empty() {
		return missing
	}
	api, err := q.updates.clients.AppsV1()
	if err != nil {
		return err
	}
	opts := meta.ListOptions{LabelSelector: selector.String()}
	budget := rolloutMaxPages
	owner := rolloutOwner{"Deployment", dep.Name, dep.UID}
	var current rolloutOwner
	err = rolloutList(q.ctx, &budget, opts, func(o meta.ListOptions) ([]apps.ReplicaSet, string, error) {
		page, err := api.ReplicaSets(q.ns).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(rs *apps.ReplicaSet) error {
		owned, ambiguous := owner.owns(rs)
		if ambiguous {
			return missing
		}
		if owned && rolloutSameTemplate(rs.Spec.Template, dep.Spec.Template) {
			if current.uid != "" || !rolloutIdentity(rs, q.ns, "") || rs.DeletionTimestamp != nil {
				return missing
			}
			current = rolloutOwner{"ReplicaSet", rs.Name, rs.UID}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if current.uid == "" {
		return missing
	}
	seen := map[types.UID]bool{}
	arches := map[string]string{}
	err = rolloutList(q.ctx, &budget, opts, func(o meta.ListOptions) ([]core.Pod, string, error) {
		page, err := q.updates.core.Pods(q.ns).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(p *core.Pod) error {
		owned, ambiguous := current.owns(p)
		if ambiguous {
			return missing
		}
		if !owned || p.DeletionTimestamp != nil {
			return nil
		}
		if !rolloutIdentity(p, q.ns, "") || seen[p.UID] || !selector.Matches(labels.Set(p.Labels)) ||
			p.Status.Phase != core.PodRunning || diagnosticPodCondition(p, core.PodReady) != core.ConditionTrue {
			return missing
		}
		seen[p.UID] = true
		specMatches, matches := 0, 0
		for _, row := range p.Spec.Containers {
			if row.Name == container && row.Image == image {
				specMatches++
			}
		}
		if specMatches != 1 {
			return promotionRuntimeMismatch
		}
		arch := arches[p.Spec.NodeName]
		if arch == "" {
			if !storageValidName(p.Spec.NodeName) || len(arches) >= 32 {
				return missing
			}
			node, err := q.updates.core.Nodes().Get(q.ctx, p.Spec.NodeName, meta.GetOptions{})
			if err != nil {
				return diagnosticReadError(err, "Could not verify the scheduled node platform.")
			}
			arch = node.Status.NodeInfo.Architecture
			if !diagnosticIdentity(node, "", p.Spec.NodeName) || node.DeletionTimestamp != nil ||
				node.Status.NodeInfo.OperatingSystem != "linux" || !knownImagePlatform("linux", arch) ||
				node.Labels[core.LabelOSStable] != "linux" || node.Labels[core.LabelArchStable] != arch {
				return missing
			}
			arches[p.Spec.NodeName] = arch
		}
		for _, status := range p.Status.ContainerStatuses {
			if status.Name != container || !status.Ready {
				continue
			}
			id := status.ImageID
			if i := strings.LastIndex(id, "@"); i >= 0 {
				id = id[i+1:]
			}
			if !imageDigestPattern.MatchString(id) || evidence.Platforms[arch] != id {
				return promotionRuntimeMismatch
			}
			matches++
		}
		if matches != 1 {
			return missing
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) == 0 || len(seen) != rolloutDeployment(dep).Desired {
		return missing
	}
	return nil
}
