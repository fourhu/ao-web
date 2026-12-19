package web

import (
	"bytes"
	"embed"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"
)

//go:embed all:ui
var uiFS embed.FS

var embeddedCSPMeta = regexp.MustCompile(`(?is)<meta\s+http-equiv=["']Content-Security-Policy["']\s+content=["']([^"']+)["']`)

var uiFiles = map[string]struct{}{
	"/":                        {},
	"/index.html":              {},
	"/app.js":                  {},
	"/bridge.js":               {},
	"/session-chat-adapter.js": {},
	"/styles.css":              {},
}

func isUIPath(path string) bool {
	if _, ok := uiFiles[path]; ok {
		return true
	}
	if strings.HasPrefix(path, "/assets/") {
		return true
	}
	return false
}

func extractCSPMeta(data []byte) string {
	match := embeddedCSPMeta.FindSubmatch(data)
	if len(match) != 2 {
		return ""
	}
	return html.UnescapeString(string(match[1]))
}

func serveUI(w http.ResponseWriter, r *http.Request, cfg Config) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if !isUIPath(r.URL.Path) {
		return false
	}

	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		http.Error(w, "ui unavailable", http.StatusInternalServerError)
		return true
	}

	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-store")
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			http.Error(w, "ui unavailable", http.StatusInternalServerError)
			return true
		}
		if csp := extractCSPMeta(data); csp != "" {
			w.Header().Set("Content-Security-Policy", csp)
		}
		meta := `<head><meta name="ao-web-default-agent" content="` + html.EscapeString(cfg.DefaultAgent) + `">`
		meta += `<meta name="ao-web-enable-account-management" content="` + boolMeta(cfg.EnableAccountManagement) + `">`
		meta += `<meta name="ao-web-enable-scm-network" content="` + boolMeta(cfg.EnableSCMNetwork) + `">`
		if cfg.CodexApprovalMode != "" {
			meta += `<meta name="ao-web-codex-approval-mode" content="` + html.EscapeString(cfg.CodexApprovalMode) + `">`
		}
		for _, item := range []struct{ role, agent string }{
			{"worker", cfg.DefaultWorker.Agent},
			{"orchestrator", cfg.DefaultOrchestrator.Agent},
			{"reviewer", cfg.DefaultReviewer.Agent},
		} {
			if item.agent != "" {
				meta += `<meta name="ao-web-` + item.role + `-agent" content="` + html.EscapeString(item.agent) + `">`
			}
		}
		data = bytes.Replace(data, []byte("<head>"), []byte(meta), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
		return true
	}
	http.FileServerFS(sub).ServeHTTP(w, r.WithContext(r.Context()))
	return true
}

func boolMeta(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
