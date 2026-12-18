package web

import (
	"encoding/json"
	"strings"
)

const (
	AllowedAgentPi       = "pi"
	AllowedAgentCodex    = "codex"
	AllowedAgentOpenCode = "opencode"
)

// Install-job targets that are tools, not harness pickers (schema InstallJob.target).
var installJobToolTargets = map[string]struct{}{
	"tmux":        {},
	"gh":          {},
	"cloudflared": {},
	"cua-driver":  {},
}

// IsAllowedWebAgent reports whether a harness may be selected through the Web BFF.
// Desktop/native AO still owns the full catalog; this is a browser-entry policy only.
func IsAllowedWebAgent(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case AllowedAgentPi, AllowedAgentCodex, AllowedAgentOpenCode:
		return true
	default:
		return false
	}
}

func keepInstallJobTarget(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" || IsAllowedWebAgent(id) {
		return true
	}
	_, ok := installJobToolTargets[id]
	return ok
}

func DisallowedAgentsInCreateOrRoleBody(raw []byte) []string {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || IsAllowedWebAgent(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}

	add(stringField(payload, "agent"))
	add(stringField(payload, "targetHarness"))
	add(stringField(payload, "harness"))
	if ids, ok := payload["agentIds"].([]any); ok {
		for _, item := range ids {
			s, ok := item.(string)
			if !ok {
				continue
			}
			add(s)
		}
	}
	if config, ok := payload["config"].(map[string]any); ok {
		if worker, ok := config["worker"].(map[string]any); ok {
			add(stringField(worker, "agent"))
		}
		if orch, ok := config["orchestrator"].(map[string]any); ok {
			add(stringField(orch, "agent"))
		}
		if reviewers, ok := config["reviewers"].([]any); ok {
			for _, item := range reviewers {
				reviewer, ok := item.(map[string]any)
				if !ok {
					continue
				}
				add(stringField(reviewer, "harness"))
				add(stringField(reviewer, "agent"))
			}
		}
	}
	return out
}

// RestrictEnsureAgentReadinessBody keeps POST /api/v1/agents/readiness/ensure
// from probing the full desktop catalog. Explicit disallowed ids are denied.
// Missing or empty agentIds is limited to the Web-supported harnesses.
func RestrictEnsureAgentReadinessBody(raw []byte) (out []byte, denied []string, ok bool) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = []byte(`{}`)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return raw, nil, true
	}
	if denied := DisallowedAgentsInCreateOrRoleBody(raw); len(denied) > 0 {
		return raw, denied, false
	}
	ids, present := payload["agentIds"].([]any)
	if !present || len(ids) == 0 {
		payload["agentIds"] = []string{AllowedAgentPi, AllowedAgentCodex, AllowedAgentOpenCode}
		b, err := json.Marshal(payload)
		if err != nil {
			return raw, nil, true
		}
		return b, nil, true
	}
	return raw, nil, true
}

func FilterListAgentsResponse(raw []byte) []byte {
	return FilterWebAgentCatalogJSON(raw)
}

func FilterWebAgentCatalogJSON(raw []byte) []byte {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return raw
	}
	changed := false
	filterKey := func(key string, jobMode bool) {
		arr, ok := payload[key].([]any)
		if !ok {
			return
		}
		filtered := make([]any, 0, len(arr))
		for _, item := range arr {
			agent, ok := item.(map[string]any)
			if !ok {
				filtered = append(filtered, item)
				continue
			}
			id := catalogItemAgentID(agent)
			keep := true
			if id != "" {
				if jobMode {
					keep = keepInstallJobTarget(id)
				} else {
					keep = IsAllowedWebAgent(id)
				}
			}
			if keep {
				filtered = append(filtered, item)
			} else {
				changed = true
			}
		}
		payload[key] = filtered
	}
	for _, key := range []string{"authorized", "installed", "supported", "agents", "plans", "unavailable"} {
		filterKey(key, false)
	}
	filterKey("jobs", true)
	if !changed {
		return raw
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return out
}

func catalogItemAgentID(m map[string]any) string {
	for _, key := range []string{"id", "agentId", "agent", "targetHarness", "harness", "target"} {
		if s := stringField(m, key); s != "" {
			return s
		}
	}
	return ""
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func isAgentPolicyPath(method, p string) bool {
	if method == "POST" && (p == "/api/v1/projects" || p == "/api/v1/sessions" || p == "/api/v1/orchestrators" || p == "/api/v1/orchestrators/delegate" || p == "/api/v1/agents/readiness/ensure" || p == "/api/v1/automations") {
		return true
	}
	if method == "PUT" && isExactProjectItemPath(p) {
		return true
	}
	if method == "PATCH" && isAutomationItemPath(p) {
		return true
	}
	if method == "POST" {
		if tail, ok := sessionPathTail(p); ok {
			if len(tail) == 1 && tail[0] == "provider-switch" {
				return true
			}
			if len(tail) == 2 && tail[0] == "reviews" && tail[1] == "switch" {
				return true
			}
		}
	}
	return false
}

func isAgentCatalogFilterPath(method, p string) bool {
	if method != "GET" {
		return false
	}
	switch p {
	case "/api/v1/agents",
		"/api/v1/agents/readiness",
		"/api/v1/agents/installers",
		"/api/v1/agents/auth-plans",
		"/api/v1/agents/install-jobs",
		"/api/v1/agents/chat/unavailable", "/api/v1/agents/chat/permission-modes":
		return true
	default:
		return false
	}
}

func isExactProjectItemPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) != 4 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "projects" || parts[3] == "" {
		return false
	}
	switch parts[3] {
	case "initialize", "clone":
		return false
	default:
		return true
	}
}
