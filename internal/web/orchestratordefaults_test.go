package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestOrchestratorDefaultsApplyOnlyWhenRegisteringProject(t *testing.T) {
	var forwarded map[string]any
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&forwarded); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	})
	srv.cfg.DefaultOrchestrator = OrchestratorDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
	cookie := login(t, srv)
	for _, tc := range []struct {
		method, path, body, want string
	}{
		{"POST", "/api/v1/projects", `{"path":"/repo"}`, `{"path":"/repo","config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"gpt-5.4","effort":"high"}}}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"worker":{"agent":"pi"},"orchestrator":{"agent":"codex"},"reviewers":[{"harness":"pi"}],"defaultBranch":"main"}}`,
			`{"path":"/repo","config":{"worker":{"agent":"pi"},"orchestrator":{"agent":"codex","agentConfig":{"model":"gpt-5.4","effort":"high"}},"reviewers":[{"harness":"pi"}],"defaultBranch":"main"}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestrator":{"agent":"codex","agentConfig":{"effort":"low","permissions":"auto"}}}}`,
			`{"path":"/repo","config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"gpt-5.4","effort":"low","permissions":"auto"}}}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"different-model"}}}}`,
			`{"path":"/repo","config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"different-model"}}}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestrator":{"agent":"opencode"}}}`,
			`{"path":"/repo","config":{"orchestrator":{"agent":"opencode"}}}`},
		{"PUT", "/api/v1/projects/p1", `{"config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"new-model","effort":"low"}}}}`,
			`{"config":{"orchestrator":{"agent":"codex","agentConfig":{"model":"new-model","effort":"low"}}}}`},
	} {
		forwarded = nil
		rr := doAuthedJSON(t, srv, cookie, tc.method, tc.path, tc.body)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s: status %d: %s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
		var want map[string]any
		if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(forwarded, want) {
			t.Errorf("%s %s got %+v, want %+v", tc.method, tc.body, forwarded, want)
		}
	}
}

func TestOrchestratorDefaultsPreserveExplicitDefaultModel(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {})
	srv.cfg.DefaultOrchestrator = OrchestratorDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
	body := []byte(`{"config":{"orchestrator":{"agent":"codex","agentConfig":{"defaultModel":true}}}}`)
	got, err := srv.withOrchestratorDefaults(body)
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected map[string]any
	_ = json.Unmarshal(got, &actual)
	_ = json.Unmarshal(body, &expected)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("explicit provider default model was changed: %s", got)
	}
}
