package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// OrchestratorDefaults are copied into newly registered projects. After
// registration the project's own saved role settings govern its sessions.
type OrchestratorDefaults struct {
	Agent  string
	Model  string
	Effort string
}

func normalizeOrchestratorDefaults(defaultAgent string, defaults OrchestratorDefaults) (OrchestratorDefaults, error) {
	defaults.Agent = strings.ToLower(strings.TrimSpace(defaults.Agent))
	defaults.Model = strings.TrimSpace(defaults.Model)
	defaults.Effort = strings.TrimSpace(defaults.Effort)
	if defaults.Agent == "" && (defaults.Model != "" || defaults.Effort != "") {
		defaults.Agent = defaultAgent
	}
	if defaults.Agent != "" && !IsAllowedWebAgent(defaults.Agent) {
		return OrchestratorDefaults{}, fmt.Errorf("invalid orchestrator agent %q (expected pi, codex or opencode)", defaults.Agent)
	}
	if len(defaults.Model) > 256 || strings.IndexFunc(defaults.Model, unicode.IsControl) >= 0 {
		return OrchestratorDefaults{}, fmt.Errorf("invalid orchestrator model")
	}
	if len(defaults.Effort) > 32 || strings.IndexFunc(defaults.Effort, unicode.IsControl) >= 0 {
		return OrchestratorDefaults{}, fmt.Errorf("invalid orchestrator reasoning effort")
	}
	return defaults, nil
}

func (s *Server) withOrchestratorDefaults(body []byte) ([]byte, error) {
	defaults := s.cfg.DefaultOrchestrator
	if defaults.Agent == "" {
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
	role, ok := projectConfigObject(config, "orchestrator")
	if !ok {
		return body, nil
	}
	if agent := role["agent"]; agent == nil || agent == "" {
		role["agent"] = defaults.Agent
	} else if agent != defaults.Agent {
		// Model and effort belong to the configured harness. An explicit
		// different role agent owns its own model selection.
		return body, nil
	}

	if defaults.Model != "" || defaults.Effort != "" {
		tuning, ok := projectConfigObject(role, "agentConfig")
		if !ok {
			return body, nil
		}
		if (tuning["model"] == nil || tuning["model"] == "") && tuning["defaultModel"] != true && defaults.Model != "" {
			tuning["model"] = defaults.Model
		}
		if defaults.Effort != "" && (tuning["effort"] == nil || tuning["effort"] == "") &&
			(defaults.Model == "" || tuning["model"] == defaults.Model) {
			tuning["effort"] = defaults.Effort
		}
	}
	return json.Marshal(payload)
}

func projectConfigObject(parent map[string]any, key string) (map[string]any, bool) {
	if parent[key] == nil {
		parent[key] = map[string]any{}
	}
	object, ok := parent[key].(map[string]any)
	return object, ok
}
