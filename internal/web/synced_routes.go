package web

import (
	"net/http"
	"strings"
)

// The V2 renderer uses the same projects and sessions as V1. Only forward
// the local operations the browser needs, never a whole API subtree.
func isSyncedLocalRoute(method, path string) bool {
	if !strings.HasPrefix(path, "/api/v1/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	if !safePathSegments(parts) {
		return false
	}
	get, post := method == http.MethodGet, method == http.MethodPost
	put, patch, del := method == http.MethodPut, method == http.MethodPatch, method == http.MethodDelete
	switch path {
	case "/api/v1/usage/report", "/api/v1/usage/sessions", "/api/v1/usage/sessions/memory", "/api/v1/usage/memory/pressure":
		return get
	case "/api/v1/usage/prices":
		return get || put
	}
	if path == "/api/v1/dictation" {
		return get || post
	}
	if path == "/api/v1/settings/standalone-default" {
		return put
	}
	if len(parts) < 3 {
		return false
	}
	tail := strings.Join(parts[2:], "/")
	switch parts[0] {
	case "projects":
		switch tail {
		case "orchestrator/ensure-chat":
			return post
		case "follow-ups", "routines":
			return get
		case "repos":
			return get || post
		case "identity", "instructions":
			return patch
		}
		if len(parts) == 4 && parts[2] == "repos" {
			return del
		}
		return post && len(parts) == 5 && ((parts[2] == "follow-ups" && parts[4] == "cancel") || (parts[2] == "routines" && parts[4] == "pause"))
	case "sessions":
		switch tail {
		case "read", "attachments/leases", "conversation/switch-and-continue", "canvas/comments", "canvas/comments/resolve", "canvas/comments/sent", "canvas/export", "canvas/frames":
			return post
		case "canvas":
			return get
		case "conversation/goal":
			return get || patch || del || post
		case "conversation/composer-draft":
			return put
		case "memory/file":
			return get || put
		}
		if len(parts) == 5 && parts[2] == "media" && parts[4] == "artifact" {
			return post
		}
		return get && len(parts) == 6 && parts[2] == "canvas" && parts[3] == "frames" && parts[5] == "source"
	case "agents":
		return get && IsAllowedWebAgent(parts[1]) && (tail == "models/efforts" || tail == "skills")
	case "automations":
		return post && tail == "run"
	case "task-preparations":
		return (put || del) && tail == "agent"
	}
	return false
}
