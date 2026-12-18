package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// RoleDefaults are copied into newly registered projects. After
// registration the project's own saved role settings govern its sessions.
type RoleDefaults struct {
	Agent  string
	Model  string
	Effort string
}

func normalizeRoleDefaults(defaultAgent, role string, defaults RoleDefaults) (RoleDefaults, error) {
	defaults.Agent = strings.ToLower(strings.TrimSpace(defaults.Agent))
	defaults.Model = strings.TrimSpace(defaults.Model)
	defaults.Effort = strings.TrimSpace(defaults.Effort)
	if defaults.Agent == "" && (defaults.Model != "" || defaults.Effort != "") {
		defaults.Agent = defaultAgent
	}
	if defaults.Agent != "" && !IsAllowedWebAgent(defaults.Agent) {
		return RoleDefaults{}, fmt.Errorf("invalid %s agent %q (expected pi, codex or opencode)", role, defaults.Agent)
	}
	if len(defaults.Model) > 256 || strings.IndexFunc(defaults.Model, unicode.IsControl) >= 0 {
		return RoleDefaults{}, fmt.Errorf("invalid %s model", role)
	}
	if len(defaults.Effort) > 32 || strings.IndexFunc(defaults.Effort, unicode.IsControl) >= 0 {
		return RoleDefaults{}, fmt.Errorf("invalid %s reasoning effort", role)
	}
	return defaults, nil
}

func (s *Server) withProjectRoleDefaults(body []byte) ([]byte, error) {
	worker, orchestrator, reviewer := s.cfg.DefaultWorker, s.cfg.DefaultOrchestrator, s.cfg.DefaultReviewer
	rules := s.cfg.DefaultOrchestratorRules
	if worker.Agent == "" && orchestrator.Agent == "" && reviewer.Agent == "" && rules == "" {
		return body, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return body, nil
	}
	config, ok := projectConfigObject(payload, "config")
	if !ok {
		return body, nil
	}
	for _, item := range []struct {
		name     string
		defaults RoleDefaults
	}{
		{"worker", worker},
		{"orchestrator", orchestrator},
	} {
		if item.defaults.Agent == "" {
			continue
		}
		role, ok := projectConfigObject(config, item.name)
		if !ok || !applyRoleDefaults(role, "agent", item.defaults) {
			return body, nil
		}
	}
	if reviewer.Agent != "" && !applyReviewerDefaults(config, reviewer) {
		return body, nil
	}
	if rules != "" && config["orchestratorRules"] == nil &&
		(config["orchestratorRulesFile"] == nil || config["orchestratorRulesFile"] == "") {
		config["orchestratorRules"] = rules
	}
	return json.Marshal(payload)
}

func applyRoleDefaults(role map[string]any, agentKey string, defaults RoleDefaults) bool {
	if agent := role[agentKey]; agent == nil || agent == "" {
		role[agentKey] = defaults.Agent
	} else if agent != defaults.Agent {
		// Model and effort belong to the configured harness. An explicit
		// different role agent owns its own model selection.
		return true
	}

	if defaults.Model != "" || defaults.Effort != "" {
		tuning, ok := projectConfigObject(role, "agentConfig")
		if !ok {
			return false
		}
		if (tuning["model"] == nil || tuning["model"] == "") && tuning["defaultModel"] != true && defaults.Model != "" {
			tuning["model"] = defaults.Model
		}
		if defaults.Effort != "" && (tuning["effort"] == nil || tuning["effort"] == "") &&
			(defaults.Model == "" || tuning["model"] == defaults.Model) {
			tuning["effort"] = defaults.Effort
		}
	}
	return true
}

func applyReviewerDefaults(config map[string]any, defaults RoleDefaults) bool {
	var reviewers []any
	if config["reviewers"] != nil {
		var ok bool
		reviewers, ok = config["reviewers"].([]any)
		if !ok {
			return false
		}
	}
	if len(reviewers) == 0 {
		role := map[string]any{"harness": defaults.Agent}
		if !applyRoleDefaults(role, "harness", defaults) {
			return false
		}
		config["reviewers"] = []any{role}
		return true
	}
	for _, reviewer := range reviewers {
		role, ok := reviewer.(map[string]any)
		if !ok {
			return false
		}
		// Preserve the chosen reviewer list and its order.
		if role["harness"] == defaults.Agent && !applyRoleDefaults(role, "harness", defaults) {
			return false
		}
	}
	return true
}

func projectConfigObject(parent map[string]any, key string) (map[string]any, bool) {
	if parent[key] == nil {
		parent[key] = map[string]any{}
	}
	object, ok := parent[key].(map[string]any)
	return object, ok
}
