package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"
)

var pkiReasonPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func pkiReason(value string) string {
	if pkiReasonPattern.MatchString(value) {
		return value
	}
	return ""
}

// Events and solver failures can contain challenge data or provider responses.
// Translate known causes to guidance instead of returning the upstream payload.
func pkiGuidance(message string) string {
	text := strings.ToLower(message)
	for _, hint := range []struct{ match, help string }{
		{"rate limit", "Check the issuer retry window before requesting another issuance."},
		{"ratelimited", "Check the issuer retry window before requesting another issuance."},
		{"propagat", "Check the authoritative DNS delegation, TXT record and solver zone."},
		{"nxdomain", "Check the DNS zone and authoritative records."},
		{"accessdenied", "Check provider credentials, role permissions and the hosted zone."},
		{"http-01", "Check the solver Ingress class, Service endpoints and public HTTP reachability."},
		{"wrong status code", "Check HTTP routing, redirects and solver reachability."},
		{"webhook", "Check webhook readiness, CA injection and admission connectivity."},
		{"secret", "Check the Secret reference, namespace, required keys and permissions."},
		{"denied", "Inspect the signer authorization and approval policy."},
		{"issuer", "Check issuer readiness, scope and account registration."},
	} {
		if strings.Contains(text, hint.match) {
			return hint.help
		}
	}
	if message != "" {
		return "Inspect the related conditions and controller logs for details."
	}
	return ""
}

func pkiNamespace() string {
	if ns := os.Getenv("CLUSTERDESK_PKI_NAMESPACE"); ns != "" {
		return ns
	}
	return "cert-manager"
}

func (s *Server) pkiDiagnostics(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := pkiNamespace()
	if !kube.Label(ns) {
		return kube.E(503, "Configure a valid cert-manager namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	report := newPKIReport()
	for _, group := range []string{certGroup, "acme.cert-manager.io"} {
		resources, err := c.Discover(ctx, schema.GroupVersion{Group: group, Version: "v1"})
		if err != nil {
			state, msg := certReadState(err, false)
			report.Items = append(report.Items, client.PKIRecord{Kind: "API", Name: group + "/v1", State: state, Detail: msg})
			continue
		}
		for _, resource := range resources.APIResources {
			if strings.Contains(resource.Name, "/") {
				continue
			}
			report.Items = append(report.Items, client.PKIRecord{Kind: "API", Name: resource.Kind, State: "Available", Detail: group + "/v1"})
		}
	}
	apps, err := c.AppsV1()
	if err != nil {
		return err
	}
	pkiCollect(ctx, &report, "Controller deployments", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		list, err := apps.Deployments(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if !pkiComponent(v.Spec.Template.Labels["app.kubernetes.io/component"]) {
				continue
			}
			state := "Progressing"
			count := ptr.Deref(v.Spec.Replicas, int32(1))
			if count == 0 {
				state = "Scaled down"
			} else if v.Status.ObservedGeneration >= v.Generation && v.Status.AvailableReplicas >= count && v.Status.UpdatedReplicas == count {
				state = "Ready"
			}
			row := pkiRow("Deployment", v, state)
			row.Detail = strconv.Itoa(int(v.Status.ReadyReplicas)) + " of " + strconv.Itoa(int(count)) + " ready · " + v.Labels["app.kubernetes.io/version"]
			rows = append(rows, row)
		}
		return rows, list.Continue, nil
	})
	output(w, 200, report)
	return nil
}

func pkiComponent(v string) bool {
	return slices.Contains([]string{"controller", "webhook", "cainjector"}, v)
}

var pkiSensitive = regexp.MustCompile(`(?i)(-----|https?://|authorization|credential|password|passphrase|token|(?:private|access|api)[_-]?key|signature|cookie|\b(?:key|secret|value|data|payload|challenge|hmac|bearer)["']?\s*[:=]|^\s*[A-Za-z0-9+/]+={0,2}\s*$|[A-Za-z0-9+/=_-]{48,})`)

func pkiLogText(line string) string {
	if pkiSensitive.MatchString(line) {
		return "[sensitive line withheld] " + pkiGuidance(line)
	}
	text, _ := new(logbookRedactor).line(line)
	return text
}

var pkiLogSlots = make(chan struct{}, 4)

func (s *Server) pkiLogs(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		return kube.E(403, "Component logs span namespaces. Cluster-wide administration is required.")
	}
	q := r.URL.Query()
	component := q.Get("component")
	if !pkiComponent(component) {
		return kube.E(400, "Select a cert-manager component.")
	}
	minutes := 15
	if raw := q.Get("minutes"); raw != "" {
		minutes, _ = strconv.Atoi(raw)
	}
	if minutes < 1 || minutes > 1440 {
		return kube.E(400, "Choose a log interval from one minute to one day.")
	}
	name, scope := q.Get("certificate"), q.Get("namespace")
	if (name != "" || scope != "") && (!kube.Name(name) || !kube.Label(scope)) {
		return kube.E(400, "Choose both a certificate and a namespace.")
	}
	select {
	case pkiLogSlots <- struct{}{}:
		defer func() { <-pkiLogSlots }()
	default:
		return kube.E(429, "Log search is busy. Try again shortly.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	k, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return err
	}
	ns := pkiNamespace()
	if !kube.Label(ns) {
		return kube.E(503, "Configure a valid cert-manager namespace.")
	}
	pods := k.Pods(ns)
	appName := component
	if component == "controller" {
		appName = "cert-manager"
	}
	list, err := pods.List(ctx, meta.ListOptions{LabelSelector: "app.kubernetes.io/name=" + appName + ",app.kubernetes.io/component=" + component, Limit: 4})
	if err != nil {
		return certError(err, "Cannot list component pods. Check the installation namespace and permissions.")
	}
	report := client.PKILogs{Items: []client.PKILog{}, Warnings: []string{}}
	if len(list.Items) == 0 {
		report.Warnings = append(report.Warnings, "No matching component pods were found. Check the installation namespace.")
	}
	if len(list.Items) > 3 || list.Continue != "" {
		report.Warnings = append(report.Warnings, "Showing up to three component pods.")
	}
	if name != "" {
		report.Warnings = append(report.Warnings, "Matches use namespace and name text. Check resource identity in the issuance trace.")
	}
	const limit = 80 << 10
	for _, pod := range list.Items[:min(3, len(list.Items))] {
		if pod.Namespace != ns || pod.Labels["app.kubernetes.io/name"] != appName || pod.Labels["app.kubernetes.io/component"] != component || len(pod.Spec.Containers) == 0 {
			continue
		}
		opts := &core.PodLogOptions{Container: pod.Spec.Containers[0].Name, Previous: q.Get("previous") == "true" || q.Get("previous") == "1", Timestamps: true, TailLines: ptr.To(int64(200)), LimitBytes: ptr.To(int64(limit)), SinceSeconds: ptr.To(int64(minutes * 60))}
		stream, err := pods.GetLogs(pod.Name, opts).Stream(ctx)
		if err != nil {
			report.Warnings = append(report.Warnings, "Logs unavailable for "+pod.Name+". Check pod log access and the selected container history.")
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(stream, limit+1))
		stream.Close()
		if err != nil {
			report.Warnings = append(report.Warnings, "Interrupted log read for "+pod.Name+".")
			continue
		}
		lines := strings.Split(string(raw), "\n")
		if len(raw) >= limit || len(lines) >= 200 {
			report.Warnings = append(report.Warnings, "The excerpt for "+pod.Name+" may be truncated.")
		}
		pemBlock := false
		for _, line := range lines {
			stamp, text, ok := strings.Cut(line, " ")
			if !ok {
				continue
			}
			t, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil {
				continue
			}
			if strings.Contains(text, "-----BEGIN ") {
				pemBlock = true
			}
			hide := pemBlock
			if strings.Contains(text, "-----END ") {
				pemBlock = false
			}
			if name != "" && (!strings.Contains(text, name) || !strings.Contains(text, scope)) {
				continue
			}
			if hide {
				text = "[PEM withheld]"
			}
			report.Items = append(report.Items, client.PKILog{Pod: pod.Name, Time: t.UTC().Format(time.RFC3339Nano), Text: pkiLogText(text)})
		}
	}
	sort.SliceStable(report.Items, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, report.Items[i].Time)
		b, _ := time.Parse(time.RFC3339Nano, report.Items[j].Time)
		return a.After(b)
	})
	output(w, 200, report)
	return nil
}
