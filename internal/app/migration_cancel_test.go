package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMigrationProgressAndCancellation(t *testing.T) {
	const move = `{"metadata":{"name":"move","uid":"migration","resourceVersion":"7"},"spec":{"vmiName":"guest"},"status":{"phase":"Running"}}`
	const state = `"migrationState":{"migrationUid":"migration","mode":"PreCopy","migrationConfiguration":{"allowPostCopy":false},"sourceNode":"one","targetNode":"two","startTimestamp":"2026-12-01T00:00:00Z"}`
	const body = `{"name":"move","uid":"migration","resourceVersion":"7","instanceUID":"instance"}`
	for _, tc := range []struct {
		name, m, s, b string
		code          int
	}{
		{"cancel", move, state, body, 202},
		{"unknown configuration", move, strings.Replace(state, `"migrationConfiguration":{"allowPostCopy":false},`, "", 1), body, 409},
		{"unspecified postcopy", move, strings.Replace(state, `"allowPostCopy":false`, "", 1), body, 409},
		{"possible postcopy", move, strings.Replace(state, `"allowPostCopy":false`, `"allowPostCopy":true`, 1), body, 409},
		{"postcopy", move, strings.Replace(state, "PreCopy", "PostCopy", 1), body, 409},
		{"different request", move, strings.Replace(state, `:"migration"`, `:"other"`, 1), body, 409},
		{"stale revision", move, state, strings.Replace(body, `"7"`, `"8"`, 1), 409},
		{"replaced instance", move, state, strings.Replace(body, `"instance"`, `"new"`, 1), 409},
		{"finished", strings.Replace(move, "Running", "Succeeded", 1), state, body, 409},
		{"other guest", strings.Replace(move, "guest", "other", 1), state, body, 409},
		{"evacuation", strings.Replace(move, `"name"`, `"annotations":{"kubevirt.io/evacuationMigration":""},"name"`, 1), state, body, 409},
		{"aborting", move, strings.Replace(state, `"mode"`, `"abortRequested":true,"mode"`, 1), body, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := runtimeFixture(false)
			fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"nodeName"`, tc.s+`,"nodeName"`, 1)
			fixture[rtMigrations] = `{"items":[` + tc.m + `]}`
			fixture[rtMigrations+"/move"] = tc.m
			writes := 0
			handler := func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "DELETE" {
					writes++
					b, _ := io.ReadAll(r.Body)
					if r.URL.Path != rtMigrations+"/move" || !strings.Contains(string(b), `"uid":"migration"`) || !strings.Contains(string(b), `"resourceVersion":"7"`) {
						t.Error("wrong delete", r.URL, string(b))
					}
					io.WriteString(w, `{}`)
					return
				}
				data, ok := fixture[r.URL.Path]
				if !ok {
					t.Error("unexpected path", r.URL)
				}
				io.WriteString(w, data)
			}
			if tc.code == 202 {
				got := advancedCall(t, handler, "GET", "vms/guest/runtime", "", 200)
				for _, want := range []string{`"migration":{`, `"mode":"PreCopy"`, `"target":"two"`, `"active":true`, `"cancelReason":""`} {
					if !strings.Contains(got, want) {
						t.Error("missing", want, got)
					}
				}
			}
			advancedCall(t, handler, "DELETE", "vms/guest/migration", tc.b, tc.code)
			if (tc.code == 202) != (writes == 1) || writes > 1 {
				t.Error("unexpected deletes", writes)
			}
		})
	}
}

func TestPoolAndMigrationManagedRoles(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, route := range []string{"POST /api/v1/namespaces/{ns}/load-balancers", "PATCH /api/v1/namespaces/{ns}/load-balancers/{name}", "DELETE /api/v1/namespaces/{ns}/load-balancers/{name}", "POST /api/v1/namespaces/{ns}/pools", "PATCH /api/v1/namespaces/{ns}/pools/{name}", "DELETE /api/v1/namespaces/{ns}/pools/{name}", "DELETE /api/v1/namespaces/{ns}/vms/{name}/migration"} {
		for _, role := range []string{"viewer", "operator", "administrator"} {
			for _, ns := range []string{"lab", "elsewhere"} {
				r := httptest.NewRequest(strings.Fields(route)[0], "/", nil)
				r.SetPathValue("ns", ns)
				r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
				if s.permitWrite(r, route) != (ns == "lab" && role == "administrator") {
					t.Error(route, role, ns)
				}
			}
		}
	}
}

func TestConfirmedCancellationInRuntime(t *testing.T) {
	fixture := runtimeFixture(false)
	fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"nodeName"`, `"migrationState":{"migrationUid":"migration","failed":true,"abortStatus":"Succeeded","sourceNode":"one","targetNode":"two"},"nodeName"`, 1)
	fixture[rtMigrations] = `{"items":[{"metadata":{"name":"move","uid":"migration","resourceVersion":"8"},"spec":{"vmiName":"guest"},"status":{"phase":"Failed"}}]}`
	got := advancedCall(t, func(w http.ResponseWriter, r *http.Request) {
		data, ok := fixture[r.URL.Path]
		if !ok {
			t.Error("unexpected path", r.URL.Path)
		}
		io.WriteString(w, data)
	}, "GET", "vms/guest/runtime", "", 200)
	for _, want := range []string{`"phase":"Cancelled"`, `"active":false`, `"migrationStatus":"Cancelled`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}
