package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCodexApprovalDefaultAppliesToNewSessions(t *testing.T) {
	for _, mode := range []string{"auto", "accept-edits", "default"} {
		t.Run(mode, func(t *testing.T) {
			var forwarded map[string]any
			var lookups int
			srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/projects/mixed" {
					lookups++
					_, _ = w.Write([]byte(`{"status":"ok","project":{"agent":"pi","config":{"worker":{"agent":"pi"},"orchestrator":{"agent":"codex"}}}}`))
					return
				}
				if r.URL.Path == "/api/v1/projects/codex" {
					lookups++
					_, _ = w.Write([]byte(`{"status":"ok","project":{"config":{"worker":{"agent":"codex"},"orchestrator":{"agent":"codex"}}}}`))
					return
				}
				if r.URL.Path == "/api/v1/projects/missing" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if err := json.NewDecoder(r.Body).Decode(&forwarded); err != nil {
					t.Errorf("decode forwarded request: %v", err)
				}
				w.WriteHeader(http.StatusOK)
			})
			srv.cfg.CodexApprovalMode = mode
			cookie := login(t, srv)
			for _, tc := range []struct {
				path, body, want string
			}{
				{"/api/v1/sessions", `{"harness":"codex"}`, mode},
				{"/api/v1/sessions", `{"harness":"codex","approvalMode":"bypass-permissions"}`, "bypass-permissions"},
				{"/api/v1/sessions", `{"harness":"pi","projectId":"codex"}`, ""},
				{"/api/v1/sessions", `{"projectId":"mixed","kind":"orchestrator"}`, mode},
				{"/api/v1/sessions", `{"projectId":"mixed"}`, ""},
				{"/api/v1/orchestrators", `{"projectId":"mixed"}`, mode},
				{"/api/v1/orchestrators/delegate", `{"agent":"codex","projectId":"mixed"}`, mode},
				{"/api/v1/orchestrators/delegate", `{"projectId":"codex"}`, mode},
				{"/api/v1/sessions/s1/resume-agent", `{}`, ""},
			} {
				forwarded = nil
				rr := doAuthedJSON(t, srv, cookie, http.MethodPost, tc.path, tc.body)
				if rr.Code != http.StatusOK {
					t.Fatalf("%s: %d %s", tc.path, rr.Code, rr.Body.String())
				}
				if got := stringField(forwarded, "approvalMode"); got != tc.want {
					t.Errorf("%s %s approval = %q, want %q", tc.path, tc.body, got, tc.want)
				}
			}
			if lookups != 4 {
				t.Errorf("expected four inherited-harness lookups, got %d", lookups)
			}
			forwarded = nil
			rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators", `{"projectId":"missing"}`)
			if rr.Code != http.StatusBadGateway || forwarded != nil {
				t.Fatal("failed project lookup must not start a session with unknown permissions")
			}
		})
	}
}

func TestCodexPermissionModesAreProxiedForSupportedAgents(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"agents":[{"agent":"codex","modes":["auto","accept-edits","default"]},{"agent":"cursor","modes":["auto"]}]}`))
	})
	cookie := login(t, srv)
	rr := doAuthedJSON(t, srv, cookie, http.MethodGet, "/api/v1/agents/chat/permission-modes?agents=codex", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "codex") || strings.Contains(rr.Body.String(), "cursor") {
		t.Fatalf("unexpected permission modes response: %d %s", rr.Code, rr.Body.String())
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodGet, "/api/v1/agents/chat/permission-modes?agents=cursor", "")
	if rr.Code != http.StatusForbidden || calls != 1 {
		t.Fatalf("disallowed agent reached daemon: status %d, calls %d", rr.Code, calls)
	}
}
