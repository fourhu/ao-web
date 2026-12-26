package web

import (
	"bytes"
	"encoding/json"
	"io"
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
	denied, _ := InspectCreateOrRoleBody(raw)
	return denied
}

// InspectCreateOrRoleBody follows encoding/json's case-insensitive struct
// field matching while preserving every object member. Duplicate keys that
// could be resolved differently by a map-based policy check and a downstream
// DTO are rejected as ambiguous.
func InspectCreateOrRoleBody(raw []byte) (denied []string, ambiguous bool) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	payload, err := decodePolicyJSONValue(dec)
	if err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	seen := map[string]struct{}{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || IsAllowedWebAgent(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		denied = append(denied, id)
	}
	inspectPolicySelections(payload, add, &ambiguous)
	return denied, ambiguous
}

type policyJSONField struct {
	name  string
	value any
}

type policyJSONObject []policyJSONField

func decodePolicyJSONValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		object := make(policyJSONObject, 0)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, io.ErrUnexpectedEOF
			}
			value, err := decodePolicyJSONValue(dec)
			if err != nil {
				return nil, err
			}
			object = append(object, policyJSONField{name: key, value: value})
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return nil, io.ErrUnexpectedEOF
		}
		return object, nil
	case '[':
		array := make([]any, 0)
		for dec.More() {
			value, err := decodePolicyJSONValue(dec)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return nil, io.ErrUnexpectedEOF
		}
		return array, nil
	default:
		return nil, io.ErrUnexpectedEOF
	}
}

func inspectPolicySelections(value any, add func(string), ambiguous *bool) {
	switch value := value.(type) {
	case policyJSONObject:
		var names []string
		for _, field := range value {
			for _, name := range names {
				if strings.EqualFold(name, field.name) {
					*ambiguous = true
					break
				}
			}
			names = append(names, field.name)
			switch {
			case strings.EqualFold(field.name, "agent") || strings.EqualFold(field.name, "harness") || strings.EqualFold(field.name, "targetHarness"):
				if id, ok := field.value.(string); ok {
					add(id)
				}
			case strings.EqualFold(field.name, "agentIds"):
				if ids, ok := field.value.([]any); ok {
					for _, item := range ids {
						if id, ok := item.(string); ok {
							add(id)
						}
					}
				}
			}
			inspectPolicySelections(field.value, add, ambiguous)
		}
	case []any:
		for _, item := range value {
			inspectPolicySelections(item, add, ambiguous)
		}
	}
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
	denied, ambiguous := InspectCreateOrRoleBody(raw)
	if ambiguous || len(denied) > 0 {
		return raw, denied, false
	}
	idsValue, present := caseInsensitiveJSONField(payload, "agentIds")
	ids, idsAreArray := idsValue.([]any)
	if !present || !idsAreArray || len(ids) == 0 {
		for key := range payload {
			if strings.EqualFold(key, "agentIds") {
				delete(payload, key)
			}
		}
		payload["agentIds"] = []string{AllowedAgentPi, AllowedAgentCodex, AllowedAgentOpenCode}
		b, err := json.Marshal(payload)
		if err != nil {
			return raw, nil, true
		}
		return b, nil, true
	}
	return raw, nil, true
}

func caseInsensitiveJSONField(payload map[string]any, name string) (any, bool) {
	for key, value := range payload {
		if strings.EqualFold(key, name) {
			return value, true
		}
	}
	return nil, false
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
	if method == "PUT" && (isExactProjectItemPath(p) || p == "/api/v1/settings/standalone-default" || (strings.HasPrefix(p, "/api/v1/task-preparations/") && strings.HasSuffix(p, "/agent"))) {
		return true
	}
	if method == "PATCH" && isAutomationItemPath(p) {
		return true
	}
	if method == "POST" {
		if tail, ok := sessionPathTail(p); ok {
			if len(tail) == 2 && tail[0] == "conversation" && tail[1] == "switch-and-continue" {
				return true
			}
			if len(tail) == 1 && tail[0] == "provider-switch" {
				return true
			}
			if len(tail) == 2 && tail[0] == "reviews" && (tail[1] == "switch" || tail[1] == "trigger") {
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
