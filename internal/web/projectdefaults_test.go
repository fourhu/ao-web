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
	srv.cfg.DefaultOrchestrator = RoleDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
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
	srv.cfg.DefaultOrchestrator = RoleDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
	body := []byte(`{"config":{"orchestrator":{"agent":"codex","agentConfig":{"defaultModel":true}}}}`)
	got, err := srv.withProjectRoleDefaults(body)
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

func TestIndependentProjectRoleDefaults(t *testing.T) {
	var forwarded map[string]any
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&forwarded); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	})
	srv.cfg.DefaultWorker = RoleDefaults{Agent: "pi", Model: "provider/worker", Effort: "medium"}
	srv.cfg.DefaultOrchestrator = RoleDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
	srv.cfg.DefaultReviewer = RoleDefaults{Agent: "opencode", Model: "provider/review", Effort: "low"}
	cookie := login(t, srv)
	for _, tc := range []struct {
		method, path, body, want string
	}{
		{"POST", "/api/v1/projects", `{"path":"/repo"}`,
			`{"path":"/repo","config":{"worker":{"agent":"pi","agentConfig":{"model":"provider/worker","effort":"medium"}},"orchestrator":{"agent":"codex","agentConfig":{"model":"gpt-5.4","effort":"high"}},"reviewers":[{"harness":"opencode","agentConfig":{"model":"provider/review","effort":"low"}}]}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"worker":{"agent":"pi","agentConfig":{"effort":"high"}},"orchestrator":{"agent":"codex"},"reviewers":[{"harness":"opencode"}]}}`,
			`{"path":"/repo","config":{"worker":{"agent":"pi","agentConfig":{"model":"provider/worker","effort":"high"}},"orchestrator":{"agent":"codex","agentConfig":{"model":"gpt-5.4","effort":"high"}},"reviewers":[{"harness":"opencode","agentConfig":{"model":"provider/review","effort":"low"}}]}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"worker":{"agent":"codex"},"orchestrator":{"agent":"pi"},"reviewers":[{"harness":"codex"},{"harness":"opencode","agentConfig":{"model":"different"}}]}}`,
			`{"path":"/repo","config":{"worker":{"agent":"codex"},"orchestrator":{"agent":"pi"},"reviewers":[{"harness":"codex"},{"harness":"opencode","agentConfig":{"model":"different"}}]}}`},
		{"PUT", "/api/v1/projects/p1", `{"config":{"worker":{"agent":"opencode","agentConfig":{"effort":"low"}},"reviewers":[{"harness":"pi"}]}}`,
			`{"config":{"worker":{"agent":"opencode","agentConfig":{"effort":"low"}},"reviewers":[{"harness":"pi"}]}}`},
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

func TestDefaultOrchestratorRulesApplyOnlyToNewProjects(t *testing.T) {
	var forwarded map[string]any
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&forwarded); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	})
	srv.cfg.DefaultOrchestratorRules = "优先采用最简单的实现。\n确保充分测试。"
	cookie := login(t, srv)
	for _, tc := range []struct {
		method, path, body, want string
	}{
		{"POST", "/api/v1/projects", `{"path":"/repo"}`, `{"path":"/repo","config":{"orchestratorRules":"优先采用最简单的实现。\n确保充分测试。"}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestratorRules":"Project instructions"}}`, `{"path":"/repo","config":{"orchestratorRules":"Project instructions"}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestratorRulesFile":"instructions.md"}}`, `{"path":"/repo","config":{"orchestratorRulesFile":"instructions.md"}}`},
		{"POST", "/api/v1/projects", `{"path":"/repo","config":{"orchestratorRules":""}}`, `{"path":"/repo","config":{"orchestratorRules":""}}`},
		{"PUT", "/api/v1/projects/p1", `{"config":{"orchestratorRules":"Updated instructions"}}`, `{"config":{"orchestratorRules":"Updated instructions"}}`},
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
