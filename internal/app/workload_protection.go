package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const protectionRoute = "/api/v1/namespaces/{ns}/protection"
const protectionManager = "cluster-desk-workload-protection"
const protectionLabel = "clusterdesk.local/workload-protection"
const protectionMarker = "clusterdesk.local/protection-intent"
const protectionConfig = "clusterdesk.local/backup-config"
const protectionReader = "cluster-desk-protection-reader"
const protectionRehearsal = "clusterdesk.local/protection-rehearsal"
const protectionMaxRefs = 8

var protectionImage = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./_:\-]*@sha256:[a-f0-9]{64}$`)

func (s *Server) registerWorkloadProtection(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+protectionRoute, false, s.workloadProtection)
	route("POST "+protectionRoute+"/review", true, s.reviewProtection)
	route("POST "+protectionRoute+"/apply", true, s.applyProtection)
	route("GET "+protectionRoute+"/operations/{id}", false, s.protectionOperation)
}

type protectionRef struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	UID     string `json:"uid,omitempty"`
	Version string `json:"resourceVersion,omitempty"`
	State   string `json:"state"`
	Detail  string `json:"detail,omitempty"`
}

type protectionClaim struct {
	Name    string                          `json:"name"`
	UID     string                          `json:"uid"`
	Version string                          `json:"resourceVersion"`
	Class   string                          `json:"storageClass"`
	Size    string                          `json:"size"`
	Mode    core.PersistentVolumeAccessMode `json:"accessMode"`
}

type protectionManifest struct {
	Version      int                          `json:"version"`
	NamespaceUID string                       `json:"namespaceUid"`
	Workload     protectionRef                `json:"workload"`
	Claim        *protectionClaim             `json:"claim,omitempty"`
	Consistency  string                       `json:"consistency"`
	Images       []string                     `json:"images"`
	Services     []string                     `json:"services"`
	Secrets      []string                     `json:"secretReferences"`
	Configs      map[string]map[string]string `json:"configMaps,omitempty"`
	Pod          *core.PodSpec                `json:"pod,omitempty"`
}

type protectionInput struct {
	NamespaceUID string
	Deployment   *apps.Deployment
	Claims       map[string]*core.PersistentVolumeClaim
	Services     []core.Service
	ConfigMaps   map[string]*core.ConfigMap
	Secrets      map[string]protectionRef
	Partial      []string
}

type protectionPlan struct {
	Generation int64

	Manifest                                  protectionManifest
	Covered, Excluded                         []protectionRef
	Warnings, BackupBlockers, RestoreBlockers []string
	Unknown                                   bool
}

func (p protectionPlan) backupReady() bool { return !p.Unknown && len(p.BackupBlockers) == 0 }
func (p protectionPlan) state() string {
	switch {
	case p.Unknown:
		return "unknown"
	case len(p.Excluded) > 0 || len(p.BackupBlockers) > 0 || len(p.RestoreBlockers) > 0:
		return "partial"
	default:
		return "unprotected"
	}
}

func buildProtectionPlan(in protectionInput) (protectionPlan, error) {
	d := in.Deployment
	if d == nil || !rolloutIdentity(d, d.Namespace, d.Name) || d.DeletionTimestamp != nil || !kube.Name(d.Name) {
		return protectionPlan{}, kube.E(409, "Choose the current Deployment.")
	}
	p := protectionPlan{Generation: d.Generation, Covered: []protectionRef{}, Excluded: []protectionRef{}, Warnings: append([]string{}, in.Partial...), BackupBlockers: []string{}, RestoreBlockers: []string{}, Unknown: len(in.Partial) > 0, Manifest: protectionManifest{
		Version: 1, NamespaceUID: in.NamespaceUID, Workload: protectionRef{Kind: "Deployment", Name: d.Name, UID: string(d.UID), Version: d.ResourceVersion, State: "included"}, Consistency: "live filesystem copy", Images: []string{}, Services: []string{}, Secrets: []string{}, Configs: map[string]map[string]string{},
	}}
	p.Covered = append(p.Covered, p.Manifest.Workload)
	if len(d.OwnerReferences) > 0 || externallyManaged(d.ObjectMeta) || k3sManaged(d.ObjectMeta) {
		p.BackupBlockers = append(p.BackupBlockers, "This Deployment is managed by an external source. Review recovery with its owner.")
	}
	pod := d.Spec.Template.Spec
	claimNames := map[string]bool{}
	hasOtherVolume := false
	for _, v := range pod.Volumes {
		if pvc := v.PersistentVolumeClaim; pvc != nil {
			claimNames[pvc.ClaimName] = true
			continue
		}
		if v.Secret != nil || v.ConfigMap != nil || v.DownwardAPI != nil {
			continue
		}
		p.Excluded = append(p.Excluded, protectionRef{Kind: "Volume", Name: v.Name, State: "excluded", Detail: "This volume source is outside filesystem backup coverage."})
		if v.EmptyDir == nil {
			hasOtherVolume = true
		}
	}
	switch len(claimNames) {
	case 0:
		p.Manifest.Consistency = "configuration only"
	case 1:
		for name := range claimNames {
			c := in.Claims[name]
			if !kube.Name(name) || c == nil || !rolloutIdentity(c, d.Namespace, name) || c.DeletionTimestamp != nil {
				p.Unknown = true
				p.Excluded = append(p.Excluded, protectionRef{Kind: "PersistentVolumeClaim", Name: name, State: "unknown", Detail: "Claim identity could not be confirmed."})
				continue
			}
			q := c.Spec.Resources.Requests[core.ResourceStorage]
			var access core.PersistentVolumeAccessMode
			if len(c.Spec.AccessModes) == 1 {
				access = c.Spec.AccessModes[0]
			}
			if c.Status.Phase != core.ClaimBound || c.Spec.VolumeName == "" || c.Spec.StorageClassName == nil || !kube.Name(*c.Spec.StorageClassName) ||
				c.Spec.VolumeMode != nil && *c.Spec.VolumeMode != core.PersistentVolumeFilesystem ||
				(access != core.ReadWriteOnce && access != core.ReadWriteMany) || q.Sign() <= 0 || q.Cmp(maxProtectionVolume) > 0 {
				p.BackupBlockers = append(p.BackupBlockers, "Use a bound filesystem claim with one supported access mode, a storage class and a request of at most 64 GiB.")
				p.Excluded = append(p.Excluded, protectionRef{Kind: "PersistentVolumeClaim", Name: name, State: "excluded", Detail: "Unsupported filesystem claim."})
				continue
			}
			p.Manifest.Claim = &protectionClaim{Name: name, UID: string(c.UID), Version: c.ResourceVersion, Class: *c.Spec.StorageClassName, Size: q.String(), Mode: access}
			p.Covered = append(p.Covered, protectionRef{Kind: "PersistentVolumeClaim", Name: name, UID: string(c.UID), Version: c.ResourceVersion, State: "included", Detail: "Live filesystem copy. Pause writes or arrange an application-native export separately."})
		}
	default:
		p.BackupBlockers = append(p.BackupBlockers, "This worker supports one filesystem claim per Deployment.")
	}
	if hasOtherVolume {
		p.BackupBlockers = append(p.BackupBlockers, "The Deployment uses an unsupported volume source.")
	}
	for _, svc := range in.Services {
		if !rolloutIdentity(&svc, d.Namespace, "") || svc.DeletionTimestamp != nil {
			continue
		}
		if len(svc.Spec.Selector) == 0 || !labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(d.Spec.Template.Labels)) {
			continue
		}
		p.Manifest.Services = append(p.Manifest.Services, svc.Name)
		p.Covered = append(p.Covered, protectionRef{Kind: "Service", Name: svc.Name, UID: string(svc.UID), Version: svc.ResourceVersion, State: "inventory", Detail: "Service reference only. A rehearsal creates no Service or public route."})
	}
	slices.Sort(p.Manifest.Services)
	seen := map[string]bool{}
	for _, u := range collectConfigRefs(pod) {
		r := u.Configuration
		key := r.Kind + "/" + r.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(seen) > protectionMaxRefs {
			p.Unknown = true
			p.Warnings = append(p.Warnings, "Configuration references exceed the review limit.")
			break
		}
		if r.Kind == "Secret" {
			p.Manifest.Secrets = append(p.Manifest.Secrets, r.Name)
			r := in.Secrets[r.Name]
			p.Excluded = append(p.Excluded, protectionRef{Kind: "Secret", Name: u.Configuration.Name, UID: r.UID, Version: r.Version, State: "reference", Detail: "Supply this Secret independently in the rehearsal namespace."})
			if r.State != "present" {
				p.RestoreBlockers = append(p.RestoreBlockers, "A source Secret reference cannot be confirmed.")
			}
			continue
		}
		m := in.ConfigMaps[r.Name]
		if m == nil || !rolloutIdentity(m, d.Namespace, r.Name) || m.DeletionTimestamp != nil || m.Labels[protectionConfig] != "true" || len(m.BinaryData) > 0 {
			p.Excluded = append(p.Excluded, protectionRef{Kind: "ConfigMap", Name: r.Name, State: "excluded", Detail: "Only ConfigMaps explicitly approved for backup and containing text are copied."})
			p.RestoreBlockers = append(p.RestoreBlockers, "An unapproved or unavailable ConfigMap is required to start the application.")
			continue
		}
		p.Manifest.Configs[r.Name] = m.Data
		p.Covered = append(p.Covered, protectionRef{Kind: "ConfigMap", Name: r.Name, UID: string(m.UID), Version: m.ResourceVersion, State: "included"})
	}
	spec, why := protectionPod(pod)
	if why != "" {
		p.RestoreBlockers = append(p.RestoreBlockers, why)
	} else {
		p.Manifest.Pod = spec
	}
	for _, c := range pod.Containers {
		if protectionImage.MatchString(c.Image) {
			p.Manifest.Images = append(p.Manifest.Images, c.Image)
		} else {
			p.RestoreBlockers = append(p.RestoreBlockers, "Pin each container image to a digest for a reproducible rehearsal.")
		}
	}
	if len(p.RestoreBlockers) > 0 {
		p.Manifest.Pod = nil
	}
	data, _ := json.Marshal(p.Manifest)
	if len(data) > 32<<10 {
		p.BackupBlockers = append(p.BackupBlockers, "The portable manifest exceeds 32 KiB.")
	}
	return p, nil
}

func (s *Server) protectionCanWrite(r *http.Request) bool {
	return !reservedNamespace(r.PathValue("ns")) && s.permitWrite(r, "POST "+protectionRoute+"/apply") && (s.Mode != "managed" || s.principal(r).role == "administrator") && os.Getenv("CLUSTERDESK_WORKLOAD_PROTECTION") == "true" && s.Desk != nil && s.Desk.db != nil && s.Desk.path != ""
}

func (s *Server) protectionScope(r *http.Request, k *kube.Clients, ns string) (applicationScope, error) {
	if !kube.Label(ns) || reservedNamespace(ns) {
		return applicationScope{}, kube.E(403, "Choose an application namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return applicationScope{}, err
	}
	c, err := k.CoreV1()
	if err != nil {
		return applicationScope{}, rolloutReadError(err, "Namespace access unavailable.")
	}
	n, err := c.Namespaces().Get(r.Context(), ns, meta.GetOptions{})
	if err != nil {
		return applicationScope{}, rolloutReadError(err, "Could not verify namespace identity.")
	}
	if n.Name != ns || n.UID == "" || n.ResourceVersion == "" || n.Status.Phase != core.NamespaceActive || n.DeletionTimestamp != nil {
		return applicationScope{}, kube.E(409, "Choose an active application namespace.")
	}
	return applicationScope{Cluster: s.Cluster.Base, Namespace: ns, NamespaceUID: string(n.UID), Actor: s.principal(r).actor, Mode: s.Mode}, nil
}

func resolveProtection(ctx context.Context, k *kube.Clients, scope applicationScope, name, uid string) (protectionPlan, error) {
	if !kube.Name(name) || uid == "" || len(uid) > 128 {
		return protectionPlan{}, kube.E(400, "Choose a Deployment and its current UID.")
	}
	a, err := k.AppsV1()
	if err != nil {
		return protectionPlan{}, rolloutReadError(err, "Deployment access unavailable.")
	}
	c, err := k.CoreV1()
	if err != nil {
		return protectionPlan{}, rolloutReadError(err, "Volume and configuration access unavailable.")
	}
	ns := scope.Namespace
	d, err := a.Deployments(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return protectionPlan{}, rolloutReadError(err, "Could not read the source Deployment.")
	}
	if !rolloutIdentity(d, ns, name) || string(d.UID) != uid || d.DeletionTimestamp != nil {
		return protectionPlan{}, kube.E(409, "The source Deployment changed. Reload its workspace.")
	}
	in := protectionInput{NamespaceUID: scope.NamespaceUID, Deployment: d, Claims: map[string]*core.PersistentVolumeClaim{}, ConfigMaps: map[string]*core.ConfigMap{}, Secrets: map[string]protectionRef{}}
	for _, v := range d.Spec.Template.Spec.Volumes {
		if len(in.Claims) >= protectionMaxRefs {
			break
		}
		if ref := v.PersistentVolumeClaim; ref != nil && kube.Name(ref.ClaimName) {
			if _, ok := in.Claims[ref.ClaimName]; ok {
				continue
			}
			p, err := c.PersistentVolumeClaims(ns).Get(ctx, ref.ClaimName, meta.GetOptions{})
			if err != nil {
				p = nil
			}
			in.Claims[ref.ClaimName] = p
		}
	}
	for _, u := range collectConfigRefs(d.Spec.Template.Spec) {
		if len(in.ConfigMaps)+len(in.Secrets) >= protectionMaxRefs {
			break
		}
		ref := u.Configuration
		if ref.Kind == "Secret" {
			if _, ok := in.Secrets[ref.Name]; ok {
				continue
			}
			r := readConfigReference(ctx, k, ns, "Secret", ref.Name)
			in.Secrets[ref.Name] = protectionRef{Kind: r.Kind, Name: r.Name, UID: r.UID, Version: r.ResourceVersion, State: r.State}
			continue
		}
		if _, ok := in.ConfigMaps[ref.Name]; ok {
			continue
		}
		r, err := readProtectionMetadata(ctx, k, ns, "configmaps", ref.Name)
		if err != nil || r.Labels[protectionConfig] != "true" {
			in.ConfigMaps[ref.Name] = nil
			continue
		}
		cm, err := c.ConfigMaps(ns).Get(ctx, ref.Name, meta.GetOptions{})
		if err != nil || cm.UID != r.UID || cm.ResourceVersion != r.ResourceVersion {
			cm = nil
		}
		in.ConfigMaps[ref.Name] = cm
	}
	svc, err := c.Services(ns).List(ctx, meta.ListOptions{Limit: 100})
	if err != nil || svc.Continue != "" {
		in.Partial = append(in.Partial, "Service discovery is incomplete. Check namespace access.")
	} else {
		in.Services = svc.Items
	}
	return buildProtectionPlan(in)
}

func protectionRepo(r *http.Request, h *http.Client, base, ns, name string) (protectionRef, error) {
	if !kube.Label(name) || !strings.HasPrefix(name, "desk-repo-") {
		return protectionRef{}, kube.E(400, "Choose an initialized desk-repo- repository Secret.")
	}
	rmeta, err := readProtectionMetadata(r.Context(), kube.NewClients(base, h), ns, "secrets", name)
	if err != nil {
		if resourceMissing(err) {
			return protectionRef{}, kube.E(409, "The repository Secret is missing.")
		}
		return protectionRef{}, err
	}
	if rmeta.Labels[repoLabel] != "true" {
		return protectionRef{}, kube.E(409, "The repository Secret lacks the backup-repository label.")
	}
	return protectionRef{Kind: "Secret", Name: name, UID: string(rmeta.UID), Version: rmeta.ResourceVersion, State: "present"}, nil
}

func readProtectionMetadata(ctx context.Context, k *kube.Clients, ns, resource, name string) (meta.PartialObjectMetadata, error) {
	var out meta.PartialObjectMetadata
	c, err := k.CoreV1()
	if err != nil {
		return out, rolloutReadError(err, "Metadata access unavailable.")
	}
	resp, err := c.RESTClient().Get().Namespace(ns).Resource(resource).Name(name).
		SetHeader("Accept", "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1").Stream(ctx)
	if err != nil {
		return out, rolloutReadError(err, "Resource metadata unavailable.")
	}
	defer resp.Close()
	data, err := io.ReadAll(io.LimitReader(resp, (128<<10)+1))
	if err != nil || len(data) > 128<<10 || json.Unmarshal(data, &out) != nil || out.Kind != "PartialObjectMetadata" || out.APIVersion != "meta.k8s.io/v1" || !rolloutIdentity(&out, ns, name) || out.DeletionTimestamp != nil {
		return out, kube.E(409, "Resource metadata identity cannot be confirmed.")
	}
	return out, nil
}

func protectionAPIError(err error, what string) error {
	if apierrors.IsAlreadyExists(err) || apierrors.IsConflict(err) {
		return kube.E(409, what+" changed or already exists.")
	}
	return rolloutReadError(err, what+" could not be admitted or read.")
}

// Keep references in a stable order when binding a review to an inventory.
func protectionPlanDigest(plan protectionPlan) string {
	for _, refs := range [][]protectionRef{plan.Covered, plan.Excluded} {
		slices.SortFunc(refs, func(a, b protectionRef) int { return strings.Compare(a.Kind+"/"+a.Name, b.Kind+"/"+b.Name) })
	}
	return setupDigest(plan)
}

func protectionNow() time.Time { return time.Now().UTC() }

func protectionMissing(err error) bool {
	return apierrors.IsNotFound(err) || resourceMissing(kube.SDKError(err))
}
