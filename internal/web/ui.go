package web

import (
	"embed"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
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

func embeddedIndexCSP() string {
	data, err := fs.ReadFile(uiFS, "ui/index.html")
	if err != nil {
		return ""
	}
	return extractCSPMeta(data)
}

func serveUI(w http.ResponseWriter, r *http.Request) bool {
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
		if csp := embeddedIndexCSP(); csp != "" {
			w.Header().Set("Content-Security-Policy", csp)
		}
	}
	http.FileServerFS(sub).ServeHTTP(w, r.WithContext(r.Context()))
	return true
}
