package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

// Supply the launcher's Codex permission mode only when a new session
// request leaves its approval mode unspecified. Restore/resume keep their
// saved settings, and an explicit selection in the UI wins.
func (s *Server) withCodexApprovalDefault(r *http.Request, body []byte) ([]byte, error) {
	if s.cfg.CodexApprovalMode == "" || r.Method != http.MethodPost {
		return body, nil
	}
	switch r.URL.Path {
	case "/api/v1/sessions", "/api/v1/orchestrators", "/api/v1/orchestrators/delegate":
	default:
		return body, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return body, nil
	}
	if mode := payload["approvalMode"]; mode != nil && mode != "" {
		return body, nil
	}
	harness := stringField(payload, "harness")
	if r.URL.Path == "/api/v1/orchestrators/delegate" {
		harness = stringField(payload, "agent")
	}
	if harness == "" {
		projectID := stringField(payload, "projectId")
		if projectID == "" || stringField(payload, "parentSessionId") != "" || stringField(payload, "kind") == "subagent" {
			return body, nil
		}
		orchestrator := r.URL.Path == "/api/v1/orchestrators" || stringField(payload, "kind") == "orchestrator"
		var err error
		harness, err = s.projectLaunchAgent(r, projectID, orchestrator)
		if err != nil {
			return nil, err
		}
	}
	if harness != AllowedAgentCodex {
		return body, nil
	}
	payload["approvalMode"] = s.cfg.CodexApprovalMode
	return json.Marshal(payload)
}

// Some project launch endpoints inherit a role's harness. Consult the local
// daemon so the default applies only to Codex, even in a mixed-agent project.
func (s *Server) projectLaunchAgent(r *http.Request, projectID string, orchestrator bool) (string, error) {
	failure := errors.New("could not resolve project agent for configured Codex approval mode")
	if !safePathSegments([]string{projectID}) || strings.ContainsAny(projectID, "/\\") {
		return "", failure
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID), nil)
	if err != nil {
		return "", failure
	}
	response := httptest.NewRecorder()
	s.proxy.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		return "", failure
	}
	type role struct {
		Agent string `json:"agent"`
	}
	var result struct {
		Project struct {
			Agent  string `json:"agent"`
			Config struct {
				Worker       role `json:"worker"`
				Orchestrator role `json:"orchestrator"`
			} `json:"config"`
		} `json:"project"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		return "", failure
	}
	harness := result.Project.Config.Worker.Agent
	if orchestrator {
		harness = result.Project.Config.Orchestrator.Agent
	}
	if harness == "" {
		harness = result.Project.Agent
	}
	if harness == "" {
		return "", failure
	}
	return harness, nil
}
