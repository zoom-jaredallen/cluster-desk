package app

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	apps "k8s.io/api/apps/v1"
)

// The disposable K3s driver supplies real objects on stdin. Keep synthetic
// history and rollback inputs out of the server and the Kubernetes transport.
func TestAdviceAdmissionFixture(t *testing.T) {
	if os.Getenv("M6_ADMISSION_FIXTURE") != "stdin" {
		t.Skip("invoked by scripts/e2e/resilience.py")
	}
	var input struct {
		Before   *apps.Deployment
		Admitted *apps.Deployment
		Rollback bool
	}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		t.Fatal(err)
	}
	d := input.Before
	if d == nil || d.Name != "fieldnotes" || !strings.HasPrefix(d.Namespace, "m6-") || d.UID == "" || d.ResourceVersion == "" {
		t.Fatal("unknown fixture")
	}
	recommendation := recommendRequests(usageWindow{cpu: slices.Repeat([]float64{0.06}, 336), memory: slices.Repeat([]float64{8 << 20}, 336), expected: 336, replicas: 2, cpuRequest: "50m", memoryRequest: "16Mi", comparable: true, riskCovered: true})
	if recommendation.CPU.Proposed != "80m" || recommendation.CPU.ProjectedDelta != "60m" {
		t.Fatal("unexpected projected delta")
	}
	cpu := recommendation.CPU.Proposed
	if input.Rollback {
		cpu = recommendation.CPU.Request
	}
	next, patch, err := buildAdvicePatch(d, []adviceChange{{Container: "web", CPU: cpu}}, &adviceChangeReport{})
	if err != nil {
		t.Fatal(err)
	}
	if input.Admitted != nil && !adviceAdmitted(d, next, input.Admitted) {
		t.Fatal("unexpected admission result")
	}
	fmt.Printf("fixture-patch %s\n", patch)
}
