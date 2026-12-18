package web

import (
	"strings"
	"testing"
)

func TestIsAllowedWebAgent(t *testing.T) {
	if !IsAllowedWebAgent("pi") || !IsAllowedWebAgent("codex") || !IsAllowedWebAgent("OpenCode") {
		t.Fatal("pi, codex and opencode must be allowed")
	}
	for _, id := range []string{"claude-code", "opencode-v2", "cursor", ""} {
		if id != "" && IsAllowedWebAgent(id) {
			t.Fatalf("%q should be rejected", id)
		}
	}
}

func TestDisallowedAgentsInCreateOrRoleBody(t *testing.T) {
	if got := DisallowedAgentsInCreateOrRoleBody([]byte(`{"config":{"worker":{"agent":"pi"},"orchestrator":{"agent":"opencode"}}}`)); len(got) != 0 {
		t.Fatalf("allowed body rejected: %v", got)
	}
	got := DisallowedAgentsInCreateOrRoleBody([]byte(`{"agent":"claude-code","config":{"reviewers":[{"harness":"cursor"}]}}`))
	if len(got) != 2 {
		t.Fatalf("expected two denials, got %v", got)
	}
	if DisallowedAgentsInCreateOrRoleBody([]byte(`{"config":{"worker":{}}}`)) != nil {
		t.Fatal("omitted agent must not be treated as a bypass")
	}
	if DisallowedAgentsInCreateOrRoleBody([]byte(`not-json`)) != nil {
		t.Fatal("invalid json must not fail closed on an unknown body")
	}
	got = DisallowedAgentsInCreateOrRoleBody([]byte(`{"targetHarness":"cursor"}`))
	if len(got) != 1 || got[0] != "cursor" {
		t.Fatalf("provider-switch: %v", got)
	}
	got = DisallowedAgentsInCreateOrRoleBody([]byte(`{"harness":"claude-code"}`))
	if len(got) != 1 || got[0] != "claude-code" {
		t.Fatalf("automation harness: %v", got)
	}
	got = DisallowedAgentsInCreateOrRoleBody([]byte(`{"agentIds":["pi","codex","cursor"]}`))
	if len(got) != 1 || got[0] != "cursor" {
		t.Fatalf("ensure agentIds: %v", got)
	}
}

func TestInspectCreateOrRoleBodyMatchesGoFieldNamesAndRejectsDuplicates(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		wantAgent string
		wantDup   bool
	}{
		{name: "canonical allowed", body: `{"harness":"codex"}`},
		{name: "case-insensitive allowed", body: `{"Harness":"OpenCode"}`},
		{name: "case-insensitive denied", body: `{"Harness":"cursor"}`, wantAgent: "cursor"},
		{name: "nested config denied", body: `{"config":{"worker":{"Agent":"cursor"}}}`, wantAgent: "cursor"},
		{name: "nested reviewer denied", body: `{"config":{"reviewers":[{"Harness":"cursor"}]}}`, wantAgent: "cursor"},
		{name: "canonical and alias conflict", body: `{"harness":"codex","Harness":"cursor"}`, wantAgent: "cursor", wantDup: true},
		{name: "exact duplicate last value denied", body: `{"harness":"codex","harness":"cursor"}`, wantAgent: "cursor", wantDup: true},
		{name: "nested duplicate", body: `{"config":{"worker":{"agent":"pi","Agent":"cursor"}}}`, wantAgent: "cursor", wantDup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ambiguous := InspectCreateOrRoleBody([]byte(tc.body))
			if ambiguous != tc.wantDup {
				t.Fatalf("ambiguous=%v, want %v", ambiguous, tc.wantDup)
			}
			if tc.wantAgent == "" && len(got) != 0 {
				t.Fatalf("unexpected denied agents %v", got)
			}
			if tc.wantAgent != "" && (len(got) != 1 || got[0] != tc.wantAgent) {
				t.Fatalf("denied agents=%v, want [%s]", got, tc.wantAgent)
			}
		})
	}
}

func TestRestrictEnsureAgentReadinessBody(t *testing.T) {
	out, denied, ok := RestrictEnsureAgentReadinessBody([]byte(`{"purpose":"display"}`))
	if !ok || len(denied) != 0 {
		t.Fatalf("empty agentIds should rewrite, denied=%v ok=%v", denied, ok)
	}
	if !strings.Contains(string(out), `"pi"`) || !strings.Contains(string(out), `"codex"`) || !strings.Contains(string(out), `"opencode"`) {
		t.Fatalf("rewrite missing allowlist: %s", out)
	}
	_, denied, ok = RestrictEnsureAgentReadinessBody([]byte(`{"purpose":"launch","agentIds":["claude-code"]}`))
	if ok || len(denied) == 0 {
		t.Fatal("claude-code ensure must deny")
	}
	out, denied, ok = RestrictEnsureAgentReadinessBody([]byte(`{"purpose":"display","agentIds":["pi"]}`))
	if !ok || len(denied) != 0 || !strings.Contains(string(out), "pi") {
		t.Fatalf("pi ensure: %s denied=%v", out, denied)
	}
	out, denied, ok = RestrictEnsureAgentReadinessBody([]byte(`{"AgentIds":["codex"]}`))
	if !ok || len(denied) != 0 || !strings.Contains(string(out), `"codex"`) {
		t.Fatalf("case-insensitive agentIds: %s denied=%v ok=%v", out, denied, ok)
	}
	_, denied, ok = RestrictEnsureAgentReadinessBody([]byte(`{"agentIds":["pi"],"AgentIds":["cursor"]}`))
	if ok || len(denied) == 0 {
		t.Fatal("conflicting case-insensitive agentIds must be rejected")
	}
}

func TestFilterWebAgentCatalogJSON(t *testing.T) {
	readiness := FilterWebAgentCatalogJSON([]byte(`{"agents":[{"id":"claude-code","label":"Claude"},{"id":"pi","label":"Pi"}]}`))
	if strings.Contains(string(readiness), "claude-code") || !strings.Contains(string(readiness), `"id":"pi"`) {
		t.Fatalf("readiness filter: %s", readiness)
	}
	plans := FilterWebAgentCatalogJSON([]byte(`{"plans":[{"agentId":"codex"},{"agentId":"opencode"}]}`))
	if !strings.Contains(string(plans), "codex") || !strings.Contains(string(plans), "opencode") {
		t.Fatalf("auth-plans filter: %s", plans)
	}
	jobs := FilterWebAgentCatalogJSON([]byte(`{"jobs":[{"target":"tmux"},{"target":"claude-code"},{"target":"pi"}]}`))
	s := string(jobs)
	if strings.Contains(s, "claude-code") {
		t.Fatalf("jobs leaked harness: %s", s)
	}
	if !strings.Contains(s, "tmux") || !strings.Contains(s, `"target":"pi"`) {
		t.Fatalf("jobs dropped tools/pi: %s", s)
	}
	unavail := FilterWebAgentCatalogJSON([]byte(`{"agents":[{"agent":"cursor","reason":"x"},{"agent":"opencode","reason":"y"}]}`))
	if strings.Contains(string(unavail), "cursor") || !strings.Contains(string(unavail), "opencode") {
		t.Fatalf("unavailable filter: %s", unavail)
	}
}

func TestFilterListAgentsResponse(t *testing.T) {
	in := []byte(`{"authorized":[{"id":"claude-code","label":"Claude"},{"id":"pi","label":"Pi"}],"installed":[{"id":"opencode","label":"OpenCode"},{"id":"codex","label":"Codex"}],"supported":[{"id":"pi","label":"Pi"},{"id":"cursor","label":"Cursor"}]}`)
	out := FilterListAgentsResponse(in)
	s := string(out)
	if strings.Contains(s, "claude-code") || strings.Contains(s, "cursor") {
		t.Fatalf("disallowed agents leaked: %s", s)
	}
	if !strings.Contains(s, `"id":"pi"`) || !strings.Contains(s, `"id":"codex"`) || !strings.Contains(s, `"id":"opencode"`) {
		t.Fatalf("allowed agents missing: %s", s)
	}
	passthrough := []byte(`{"ok":true}`)
	if string(FilterListAgentsResponse(passthrough)) != string(passthrough) {
		t.Fatal("non-list payloads must pass through")
	}
}
