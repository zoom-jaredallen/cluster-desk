package projection

import "testing"

func TestDaemonSetReadyRequiresTargets(t *testing.T) {
	for _, tc := range []struct {
		ready, desired int64
		want           string
	}{{0, 0, "Unknown"}, {0, 1, "Progressing"}, {1, 1, "Ready"}} {
		var o Object
		o.Status.NumberReady, o.Status.DesiredNumberScheduled = tc.ready, tc.desired
		got, _ := Summarize(Resource{Group: "apps", Resource: "daemonsets"}, o, map[string]string{})
		if got != tc.want {
			t.Errorf("%d/%d: got %s, want %s", tc.ready, tc.desired, got, tc.want)
		}
	}
}
