package app

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	advicePath          = configOperations + "resource-advice"
	advicePolicy        = "p95 × 1.25, rounded up to 10m CPU and 16 MiB memory. Memory also covers the observed peak."
	adviceMaxPods       = 8
	adviceMaxContainers = 12
	adviceMaxClaims     = 8
)

type resourceAdviceReport struct {
	Namespace     string                `json:"namespace"`
	NamespaceUID  string                `json:"namespaceUID"`
	Target        client.CapacityTarget `json:"target"`
	State         string                `json:"state"`
	Window        string                `json:"window"`
	ObservedAt    string                `json:"observedAt"`
	Start         string                `json:"start"`
	End           string                `json:"end"`
	StepSeconds   int                   `json:"stepSeconds"`
	Policy        string                `json:"policy"`
	Owner         string                `json:"owner"`
	Replicas      int                   `json:"replicas"`
	ReadyReplicas int                   `json:"readyReplicas"`
	Rollout       string                `json:"rollout"`
	CanReview     bool                  `json:"canReview"`
	Reasons       []string              `json:"reasons"`
	Containers    []resourceAdvice      `json:"containers"`
	Claims        []adviceClaim         `json:"claims"`
}

type resourceAdvice struct {
	Name        string       `json:"name"`
	CPU         adviceMetric `json:"cpu"`
	Memory      adviceMetric `json:"memory"`
	OOM         bool         `json:"oom"`
	Throttled   bool         `json:"throttled"`
	RiskCovered bool         `json:"riskCovered"`
	Reasons     []string     `json:"reasons"`
}

type adviceMetric struct {
	Request        string  `json:"request,omitempty"`
	Limit          string  `json:"limit,omitempty"`
	Coverage       float64 `json:"coverage"`
	Samples        int     `json:"samples"`
	Expected       int     `json:"expected"`
	P95            float64 `json:"p95"`
	Peak           float64 `json:"peak"`
	Proposed       string  `json:"proposed,omitempty"`
	RequestedTotal string  `json:"requestedTotal,omitempty"`
	ProjectedDelta string  `json:"projectedDelta,omitempty"`
}

type usageWindow struct {
	cpu, memory                                      []float64
	memoryPeak                                       float64
	expected, replicas                               int
	riskCovered, oom, throttled, comparable          bool
	cpuRequest, memoryRequest, cpuLimit, memoryLimit string
}

func adviceStats(values []float64, request, limit string, expected, replicas int) adviceMetric {
	out := adviceMetric{Request: request, Limit: limit, Expected: expected}
	if request != "" {
		amount := resource.MustParse(request)
		if amount.Mul(int64(replicas)) {
			out.RequestedTotal = amount.String()
		}
	}
	points := make([]float64, 0, len(values))
	for _, value := range values {
		if historyFinite(value) {
			points = append(points, value)
		}
	}
	out.Samples = len(points)
	if expected > 0 {
		out.Coverage = min(1, float64(len(points))/float64(expected))
	}
	if len(points) > 0 {
		slices.Sort(points)
		out.P95 = points[(95*len(points)+99)/100-1]
		out.Peak = points[len(points)-1]
	}
	return out
}

func recommendRequests(in usageWindow) resourceAdvice {
	out := resourceAdvice{
		CPU:    adviceStats(in.cpu, in.cpuRequest, in.cpuLimit, in.expected, in.replicas),
		Memory: adviceStats(in.memory, in.memoryRequest, in.memoryLimit, in.expected, in.replicas),
		OOM:    in.oom, Throttled: in.throttled, RiskCovered: in.riskCovered, Reasons: []string{},
	}
	out.Memory.Peak = max(out.Memory.Peak, in.memoryPeak)
	switch {
	case !in.comparable:
		out.Reasons = append(out.Reasons, "The current replicas do not have comparable history from one rollout.")
	case out.CPU.Coverage < 0.9 || out.Memory.Coverage < 0.9:
		out.Reasons = append(out.Reasons, "At least 90% CPU and memory sample coverage is required.")
	case in.oom || in.throttled:
		out.Reasons = append(out.Reasons, "Review OOM events or sustained CPU throttling before changing requests.")
	case !in.riskCovered:
		out.Reasons = append(out.Reasons, "OOM, CPU throttling or memory peak evidence is incomplete.")
	case out.CPU.P95 <= 0 || out.Memory.P95 <= 0:
		out.Reasons = append(out.Reasons, "The workload appears idle. Review its traffic and startup needs.")
	default:
		setAdviceAmount(&out.CPU, math.Ceil(out.CPU.P95*125)*10, resource.DecimalSI, true, in.replicas, &out.Reasons)
		setAdviceAmount(&out.Memory, math.Ceil(max(out.Memory.P95*1.25, out.Memory.Peak)/(16<<20))*(16<<20), resource.BinarySI, false, in.replicas, &out.Reasons)
	}
	return out
}

func setAdviceAmount(out *adviceMetric, value float64, format resource.Format, cpu bool, replicas int, reasons *[]string) {
	if value <= 0 || value > 1e16 {
		*reasons = append(*reasons, "The measured usage exceeds the supported request range.")
		return
	}
	want := resource.NewQuantity(int64(value), format)
	if cpu {
		want = resource.NewMilliQuantity(int64(value), format)
	}
	have := resource.MustParse("0")
	if out.Request != "" {
		have = resource.MustParse(out.Request)
	}
	if want.Cmp(have) == 0 {
		return
	}
	if out.Limit != "" {
		limit := resource.MustParse(out.Limit)
		if want.Cmp(limit) > 0 {
			*reasons = append(*reasons, "The proposed request exceeds an existing limit.")
			return
		}
	}
	out.Proposed = want.String()
	delta := want.DeepCopy()
	delta.Sub(have)
	if delta.Mul(int64(replicas)) {
		out.ProjectedDelta = delta.String()
	}
}

func (s *Server) registerResourceAdvice(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	service := &adviceService{server: s, provider: newHistoryProvider(os.Getenv("CLUSTERDESK_PROMETHEUS_URL")), reviews: make(map[string]*adviceTicket)}
	route("GET "+advicePath, false, service.read)
	route("POST "+advicePath+"/review", true, service.review)
	route("POST "+advicePath+"/apply", true, service.apply)
}

type adviceSelection struct {
	namespace, name, uid, window string
}

func (s adviceSelection) valid() bool {
	return kube.Label(s.namespace) && storageValidName(s.name) && historyUID.MatchString(s.uid) && (s.window == "7d" || s.window == "30d")
}

func readAdviceSelection(r *http.Request) (adviceSelection, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	bad := kube.E(400, "Select a current Deployment and a 7-day or 30-day window.")
	if err != nil {
		return adviceSelection{}, bad
	}
	for key, value := range q {
		if len(value) != 1 || (key != "name" && key != "uid" && key != "window") {
			return adviceSelection{}, bad
		}
	}
	s := adviceSelection{r.PathValue("ns"), q.Get("name"), q.Get("uid"), q.Get("window")}
	if s.window == "" {
		s.window = "7d"
	}
	if !kube.Label(s.namespace) || !historyUID.MatchString(s.uid) || (s.window != "7d" && s.window != "30d") ||
		(s.name != "" && !storageValidName(s.name)) || q.Has("name") && s.name == "" {
		return adviceSelection{}, bad
	}
	return s, nil
}

// An initial lookup may use only the UID. A supplied name skips the bounded
// list and both paths resolve the same live identity before accessing history.
func (s *adviceSelection) resolveName(ctx context.Context, k *kube.Clients) error {
	if s.name != "" {
		return nil
	}
	api, err := k.AppsV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the Deployment inventory.")
	}
	list, err := api.Deployments(s.namespace).List(ctx, meta.ListOptions{Limit: 100})
	if err != nil {
		return diagnosticReadError(err, "Could not find the Deployment by UID. Supply its current name to read it directly.")
	}
	if list.Items == nil || len(list.Items) > 100 {
		return kube.E(502, "The Deployment inventory could not be verified.")
	}
	for i := range list.Items {
		d := &list.Items[i]
		if string(d.UID) != s.uid {
			continue
		}
		if s.name != "" || !diagnosticIdentity(d, s.namespace, "") {
			return kube.E(502, "The Deployment identity was ambiguous.")
		}
		s.name = d.Name
	}
	if s.name != "" {
		return nil
	}
	if list.Continue != "" {
		return kube.E(422, "Supply the Deployment name to read it directly. The UID lookup did not cover the whole namespace.")
	}
	return kube.E(409, "The Deployment UID is no longer present. Reopen it from the workload list.")
}

func (s adviceSelection) target(ctx context.Context, k *kube.Clients) (*apps.Deployment, error) {
	api, err := k.AppsV1()
	if err != nil {
		return nil, diagnosticReadError(err, "Could not open the workload API.")
	}
	d, err := api.Deployments(s.namespace).Get(ctx, s.name, meta.GetOptions{})
	stale := kube.E(409, "The Deployment changed. Reopen it from the workload list.")
	if storageReadState(err, false) == "missing" {
		return nil, stale
	}
	if err != nil {
		return nil, diagnosticReadError(err, "Could not read this Deployment.")
	}
	if !diagnosticIdentity(d, s.namespace, s.name) || string(d.UID) != s.uid || d.DeletionTimestamp != nil || d.Spec.Replicas == nil || *d.Spec.Replicas < 0 {
		return nil, stale
	}
	if len(d.Spec.Template.Spec.Containers) == 0 || len(d.Spec.Template.Spec.Containers) > 100 {
		return nil, kube.E(502, "The container inventory is empty or above the response limit.")
	}
	return d, nil
}

func adviceOwner(d *apps.Deployment) string {
	if len(d.OwnerReferences) != 0 || externallyManaged(d.ObjectMeta) || k3sManaged(d.ObjectMeta) {
		return "external"
	}
	return "direct"
}

func adviceQuantity(values core.ResourceList, name core.ResourceName) string {
	if q, ok := values[name]; ok {
		return q.String()
	}
	return ""
}

func adviceRollout(d *apps.Deployment) string {
	if d.Status.ObservedGeneration < d.Generation || d.Spec.Paused {
		return "pending"
	}
	for _, condition := range d.Status.Conditions {
		if condition.Reason == "ProgressDeadlineExceeded" || (condition.Type == apps.DeploymentReplicaFailure && condition.Status == core.ConditionTrue) {
			return "degraded"
		}
	}
	if d.Status.ReadyReplicas == *d.Spec.Replicas && d.Status.AvailableReplicas == *d.Spec.Replicas && d.Status.UpdatedReplicas == *d.Spec.Replicas {
		return "ready"
	}
	return "pending"
}
