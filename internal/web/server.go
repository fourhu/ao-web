package web

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The browser permits eight inline attachments of up to 10 MiB each. Their
// base64 JSON representation is under 107 MiB, so leave bounded headroom while
// keeping policy-protected request buffering finite.
const maxAgentPolicyBody = 112 << 20

type Server struct {
	cfg          Config
	proxy        *httputil.ReverseProxy
	publicHost   string
	publicOrigin string
}

func NewServer(cfg Config) (*Server, error) {
	if cfg.AOBaseURL == nil {
		return nil, errors.New("AO base URL is required")
	}
	if err := cfg.validateNoPassword(); err != nil {
		return nil, err
	}
	if cfg.EnableAccountManagement {
		if cfg.PublicURL != nil && cfg.PublicURL.Scheme != "https" && !isLoopbackHost(cfg.PublicURL.Host) {
			return nil, errors.New("account management requires HTTPS for a public origin")
		}
		if cfg.PublicURL != nil && cfg.PublicURL.Scheme == "https" && !cfg.CookieSecure {
			return nil, errors.New("account management on a public HTTPS origin requires secure session cookies")
		}
		if cfg.PublicURL == nil && cfg.ListenAddr != "" {
			host, _, err := net.SplitHostPort(cfg.ListenAddr)
			if err != nil || !isLoopbackHost(host) {
				return nil, errors.New("account management requires loopback listen or configured HTTPS public origin")
			}
		}
	}
	defaultAgent, err := normalizeDefaultAgent(cfg.DefaultAgent)
	if err != nil {
		return nil, err
	}
	cfg.DefaultAgent = defaultAgent
	if err := validateCodexApprovalMode(cfg.CodexApprovalMode); err != nil {
		return nil, err
	}
	if err := cfg.normalizeRoleDefaults(); err != nil {
		return nil, err
	}

	p := httputil.NewSingleHostReverseProxy(cfg.AOBaseURL)
	origDirector := p.Director
	p.Director = func(req *http.Request) {
		origDirector(req)
		// keep path/query from incoming request.
		// Strip browser-origin markers so AO daemon treats this as trusted server-side proxy traffic.
		req.Header.Del("Origin")
		req.Header.Del("Referer")
		req.Header.Del("Sec-Fetch-Site")
		req.Header.Del("Sec-Fetch-Mode")
		req.Header.Del("Sec-Fetch-Dest")
		req.Header.Del("Sec-Fetch-User")
		// Never forward browser-side auth material to the loopback daemon.
		req.Header.Del("Cookie")
		req.Header.Del("Authorization")
		req.Header.Del("Proxy-Authorization")
	}

	s := &Server{cfg: cfg, proxy: p}
	if cfg.PublicURL != nil {
		s.publicHost = cfg.PublicURL.Host
		s.publicOrigin = cfg.PublicURL.Scheme + "://" + cfg.PublicURL.Host
	}
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.setSecurityHeaders(w)
	if !s.trustedHost(r.Host) {
		http.Error(w, "untrusted host", http.StatusForbidden)
		return
	}

	if s.cfg.NoPassword && !s.allowLocalRequest(r) {
		http.Error(w, "local same-origin access required", http.StatusForbidden)
		return
	}

	if (r.URL.Path == "/" || r.URL.Path == "/index.html") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if _, ok := s.authenticate(r); !ok {
			serveLoginPage(w, r)
			return
		}
	}
	if r.URL.Path == "/login" || r.URL.Path == "/auth/login" {
		if s.cfg.NoPassword && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if serveLoginPage(w, r) {
			return
		}
	}
	if serveUI(w, r, s.cfg) {
		return
	}

	switch {
	case r.URL.Path == "/healthz":
		s.proxy.ServeHTTP(w, r.Clone(r.Context()))
		return
	case !s.cfg.NoPassword && r.URL.Path == "/auth/login" && r.Method == http.MethodPost:
		s.handleLogin(w, r)
		return
	case !s.cfg.NoPassword && r.URL.Path == "/auth/logout" && r.Method == http.MethodPost:
		if !s.trustedOriginForRequest(r, r.Header.Get("Origin")) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		s.clearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)
		return
	case r.URL.Path == "/auth/me" && r.Method == http.MethodGet:
		_, ok := s.authenticate(r)
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": ok})
		return
	}

	if r.URL.Path == "/mux" || r.URL.Path == "/api/v1/dictation/stream" {
		if !isWebSocketUpgrade(r) {
			http.Error(w, "route not allowed", http.StatusNotFound)
			return
		}
		if _, ok := s.authenticate(r); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !s.trustedOriginForRequest(r, r.Header.Get("Origin")) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		s.proxy.ServeHTTP(w, r.Clone(r.Context()))
		return
	}

	sensitiveResponse := isSensitiveAccountResponsePath(r.Method, r.URL.Path)
	if sensitiveResponse {
		w.Header().Set("Cache-Control", "no-store")
	}
	if !s.allowedPathAndMethod(r.Method, r.URL.Path) {
		http.Error(w, "route not allowed", http.StatusNotFound)
		return
	}
	if _, ok := s.authenticate(r); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if isUnsafeMethod(r.Method) && !s.trustedOriginForRequest(r, r.Header.Get("Origin")) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPatch && isLocalSettingsPath(r.URL.Path) {
		body, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		if len(body) > 64<<10 {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		if !validLocalSettingsPatch(r.URL.Path, body) {
			http.Error(w, "settings field not allowed", http.StatusForbidden)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if isCodexAccountLoginPath(r.Method, r.URL.Path) {
		body, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
		_ = r.Body.Close()
		if err != nil || len(body) > 64<<10 || !validCodexAccountLoginBody(body) {
			http.Error(w, "account login request not allowed", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	// Forward only whitelisted paths as-is.
	rp := r.Clone(r.Context())
	rp.URL = cloneURL(r.URL)
	rp.Host = ""
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/agents/chat/permission-modes" {
		for _, agent := range strings.Split(r.URL.Query().Get("agents"), ",") {
			if strings.TrimSpace(agent) != "" && !IsAllowedWebAgent(agent) {
				http.Error(w, "agent not allowed", http.StatusForbidden)
				return
			}
		}
	}
	if isAgentPolicyPath(r.Method, r.URL.Path) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxAgentPolicyBody+1))
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		if len(body) > maxAgentPolicyBody {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		if !json.Valid(body) {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		denied, ambiguous := InspectCreateOrRoleBody(body)
		if ambiguous {
			http.Error(w, "ambiguous json fields", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/agents/readiness/ensure" {
			rewritten, _, ok := RestrictEnsureAgentReadinessBody(body)
			if !ok {
				http.Error(w, "agent not allowed", http.StatusForbidden)
				return
			}
			body = rewritten
		} else if len(denied) > 0 {
			http.Error(w, "agent not allowed", http.StatusForbidden)
			return
		}
		body, err = s.withCodexApprovalDefault(r, body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects" {
			body, err = s.withProjectRoleDefaults(body)
			if err != nil {
				http.Error(w, "could not apply project role defaults", http.StatusBadRequest)
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		rp.Body = io.NopCloser(bytes.NewReader(body))
		rp.ContentLength = int64(len(body))
		rp.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
	}
	if isAgentCatalogFilterPath(r.Method, r.URL.Path) || (r.Method == http.MethodPost && r.URL.Path == "/api/v1/agents/readiness/ensure") {
		s.proxyFilteredAgentsList(w, rp)
		return
	}
	if isStaticRenderPath(r.Method, r.URL.Path) && r.URL.Query().Get("source") != "1" {
		s.proxyStaticRender(w, rp)
		return
	}
	if sensitiveResponse {
		s.proxy.ServeHTTP(noStoreResponseWriter{ResponseWriter: w}, rp)
		return
	}
	s.proxy.ServeHTTP(w, rp)
}

type noStoreResponseWriter struct{ http.ResponseWriter }

func (w noStoreResponseWriter) WriteHeader(status int) {
	w.Header().Set("Cache-Control", "no-store")
	w.ResponseWriter.WriteHeader(status)
}

func (w noStoreResponseWriter) Write(body []byte) (int, error) {
	w.Header().Set("Cache-Control", "no-store")
	return w.ResponseWriter.Write(body)
}

func isSensitiveAccountResponsePath(method, p string) bool {
	return isAccountManagementRoute(method, p) ||
		(strings.HasPrefix(p, "/api/v1/agents/") && (strings.Contains(p, "/auth") || strings.Contains(p, "/provider-keys"))) ||
		p == "/api/v1/agents/accounts/api-keys" || (strings.HasPrefix(p, "/api/v1/agents/accounts/") && strings.Contains(p, "/api-key"))
}

func isCodexAccountLoginPath(method, p string) bool {
	return method == http.MethodPost && p == "/api/v1/agents/accounts/login"
}

func validCodexAccountLoginBody(body []byte) bool {
	if !json.Valid(body) {
		return false
	}
	if _, ambiguous := InspectCreateOrRoleBody(body); ambiguous {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		return false
	}
	for key := range fields {
		switch key {
		case "provider", "method", "secret", "name":
		default:
			return false
		}
		raw := bytes.TrimSpace(fields[key])
		if len(raw) == 0 || raw[0] != '"' {
			return false
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return false
		}
	}
	var req struct {
		Provider string `json:"provider"`
		Method   string `json:"method"`
	}
	if json.Unmarshal(body, &req) != nil || req.Provider != "codex" {
		return false
	}
	if req.Method != "" {
		switch req.Method {
		case "browser", "console", "sso", "setup_token", "device_code", "api_key", "access_token", "cloud_project":
		default:
			return false
		}
	}
	return true
}

func (s *Server) proxyFilteredAgentsList(w http.ResponseWriter, r *http.Request) {
	rec := httptest.NewRecorder()
	s.proxy.ServeHTTP(rec, r)
	body := FilterListAgentsResponse(rec.Body.Bytes())
	for k, vals := range rec.Header() {
		if strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(rec.Code)
	_, _ = w.Write(body)
}

func (s *Server) allowedPathAndMethod(method, p string) bool {
	if !safePathSegments(strings.Split(strings.Trim(p, "/"), "/")) {
		return false
	}
	if isAccountManagementRoute(method, p) {
		return s.cfg.EnableAccountManagement
	}
	if isSCMNetworkRoute(method, p) {
		return s.cfg.EnableSCMNetwork
	}
	if isSyncedLocalRoute(method, p) || isRetainedLocalExactRoute(method, p) {
		return true
	}
	if method == http.MethodGet {
		switch p {
		case "/api/v1/projects", "/api/v1/sessions",
			"/api/v1/settings", "/api/v1/awake", "/api/v1/fs/dirs",
			"/api/v1/system/requirements", "/api/v1/agents", "/api/v1/agents/readiness",
			"/api/v1/agents/installers", "/api/v1/agents/auth-plans", "/api/v1/agents/install-jobs",
			"/api/v1/kept-artifacts", "/api/v1/automations", "/api/v1/pr-preview",
			"/api/v1/notifications/stream", "/api/v1/events":
			return true
		case "/api/v1/notifications":
			return true
		}
		if isShellTerminalPath(p, method) || isReviewPath(p, method) {
			return true
		}
		if isExactProjectItemPath(p) || isProjectReadPath(p) {
			return true
		}
		if isAgentModelsPath(p) || isAgentAccountSessionPath(p) || isAgentUpdateAdvisoryPath(p) || p == "/api/v1/agents/accounts" || p == "/api/v1/agents/chat/unavailable" || p == "/api/v1/agents/chat/permission-modes" || isAutomationRunsPath(p) {
			return true
		}
		if tail, ok := sessionPathTail(p); ok {
			if allowedSideChat(http.MethodGet, tail) {
				return true
			}
			return allowedSessionGetTail(tail)
		}
		return false
	}

	switch p {
	case "/api/v1/projects", "/api/v1/projects/initialize", "/api/v1/imports/validate", "/api/v1/imports/prepare-git", "/api/v1/attachment-uploads",
		"/api/v1/projects/clone/check", "/api/v1/projects/clone/prepare",
		"/api/v1/projects/clone/prepare/stream", "/api/v1/projects/clone/cleanup",
		"/api/v1/sessions":
		return method == http.MethodPost
	}
	if isLocalSettingsPath(p) {
		return method == http.MethodPatch
	}
	if p == "/api/v1/sessions" { // session attachment staging/upload
		return false
	}
	if isSessionAttachmentPath(p) {
		return method == http.MethodPost
	}
	if p == "/api/v1/notifications/read-all" {
		return method == http.MethodPost
	}
	if p == "/api/v1/notifications" {
		return method == http.MethodDelete
	}
	if isNotificationItemPath(p) {
		return method == http.MethodPatch || method == http.MethodDelete
	}
	if isShellTerminalPath(p, method) || isReviewPath(p, method) {
		return true
	}
	if isExactProjectItemPath(p) {
		return method == http.MethodPut || method == http.MethodDelete
	}
	if isProjectPermissionsPath(p) {
		return method == http.MethodPatch || method == http.MethodDelete
	}
	if isProjectTaskPreparePath(p) {
		return method == http.MethodPost
	}
	if p == "/api/v1/orchestrators" || p == "/api/v1/orchestrators/delegate" {
		return method == http.MethodPost
	}
	if p == "/api/v1/agents/readiness/ensure" {
		return method == http.MethodPost
	}
	if isAgentModelsRefreshPath(p) {
		return method == http.MethodPost
	}
	if isAutomationCollectionPath(p) {
		return method == http.MethodPost
	}
	if isAutomationItemPath(p) {
		return method == http.MethodPatch || method == http.MethodDelete
	}

	if tail, ok := sessionPathTail(p); ok {
		if allowedSideChat(method, tail) {
			return true
		}
		switch method {
		case http.MethodPost:
			return allowedSessionPostTail(tail)
		case http.MethodPut:
			return allowedSessionPutTail(tail)
		case http.MethodPatch:
			return allowedSessionPatchTail(tail)
		case http.MethodDelete:
			return len(tail) == 0 || (len(tail) == 1 && (tail[0] == "pin" || tail[0] == "interface-transition"))
		}
	}
	return false
}

func isAccountManagementRoute(method, p string) bool {
	if p == "/api/v1/agents/accounts" {
		return method == http.MethodGet
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && IsAllowedWebAgent(parts[3]) {
		tail := parts[4:]
		if len(tail) == 2 && tail[0] == "auth" && tail[1] == "providers" {
			return method == http.MethodGet
		}
		if len(tail) == 2 && tail[0] == "auth" && tail[1] == "operations" {
			return method == http.MethodPost
		}
		if len(tail) == 3 && tail[0] == "auth" && tail[1] == "operations" && tail[2] != "" {
			return method == http.MethodGet || method == http.MethodDelete
		}
		if len(tail) == 4 && tail[0] == "auth" && tail[1] == "operations" && tail[2] != "" && (tail[3] == "actions" || tail[3] == "code") {
			return method == http.MethodPost
		}
		if len(tail) == 1 && (tail[0] == "auth" || tail[0] == "logout" || tail[0] == "probe" || tail[0] == "verify") {
			return method == http.MethodPost
		}
	}
	if p == "/api/v1/agents/refresh" {
		return method == http.MethodPost
	}
	if p == "/api/v1/agents/provider-keys" {
		return method == http.MethodGet
	}
	if len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "provider-keys" && parts[4] != "" {
		return method == http.MethodDelete
	}
	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "provider-keys" && parts[4] != "" && parts[5] == "check" {
		return method == http.MethodPost
	}
	if p == "/api/v1/agents/accounts/usage" {
		return method == http.MethodGet
	}
	if p == "/api/v1/agents/accounts/login" {
		return method == http.MethodPost
	}
	if len(parts) == 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "accounts" && parts[4] == "login" && parts[5] != "" && (parts[6] == "verify" || parts[6] == "cancel") {
		return method == http.MethodPost
	}
	if len(parts) >= 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "accounts" && parts[4] != "" {
		tail := parts[5:]
		if len(tail) == 1 && tail[0] == "login" {
			return method == http.MethodPost
		}
		if len(tail) == 1 && tail[0] == "default" {
			return method == http.MethodPost
		}
		if len(tail) == 1 && tail[0] == "reset-credit" {
			return method == http.MethodPost
		}
		if len(tail) == 0 {
			return method == http.MethodDelete
		}
	}
	if p == "/api/v1/settings/account-handoff" {
		return method == http.MethodPatch
	}
	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "accounts" && parts[4] == "sessions" && parts[5] != "" {
		return method == http.MethodPut
	}
	return false
}

func isSCMNetworkRoute(method, p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "prs" && parts[3] != "" {
		return method == http.MethodGet
	}
	if len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "prs" && parts[3] != "" {
		switch parts[4] {
		case "details", "state", "merge", "dequeue", "comments":
			return method == http.MethodPost
		case "stack":
			return method == http.MethodGet || method == http.MethodPost
		case "attachment-access", "merge-access":
			return method == http.MethodGet
		}
	}
	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "prs" && parts[3] != "" && parts[4] == "stack" && parts[5] == "merge" {
		return method == http.MethodPost
	}
	if len(parts) == 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "pr" && parts[5] != "" && parts[6] == "file" {
		return method == http.MethodGet
	}
	if len(parts) == 8 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "pr" && parts[5] != "" && parts[6] == "file" && parts[7] == "revision" {
		return method == http.MethodGet
	}
	if p == "/api/v1/github/repository" || p == "/api/v1/github/status" || p == "/api/v1/system/github-auth" {
		return method == http.MethodGet
	}
	if p == "/api/v1/system/github-auth/terminal" {
		return method == http.MethodPost
	}
	return false
}

// isRetainedLocalExactRoute covers renderer-backed operations on local AO
// state. Provider credentials and SCM network actions remain excluded.
func isRetainedLocalExactRoute(method, p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) >= 3 && parts[0] == "api" && parts[1] == "v1" {
		switch p {
		case "/api/v1/conversations/search", "/api/v1/search/sessions", "/api/v1/search/index-status", "/api/v1/terminal-shells", "/api/v1/terminal-shells/check":
			return method == http.MethodGet
		case "/api/v1/session-import":
			return method == http.MethodGet || method == http.MethodPost
		case "/api/v1/sessions/cleanup":
			return method == http.MethodPost
		}
		if len(parts) == 5 && parts[2] == "conversations" && parts[3] != "" && (parts[4] == "find" || parts[4] == "find-window") {
			return method == http.MethodGet
		}
		if len(parts) == 4 && parts[2] == "task-preparations" && parts[3] != "" {
			return method == http.MethodDelete
		}
		if len(parts) == 5 && parts[2] == "reviews" && parts[3] != "" && parts[4] == "conversation" {
			return method == http.MethodGet
		}
		if len(parts) == 6 && parts[2] == "reviews" && parts[3] != "" && parts[4] == "conversation" && parts[5] == "models" {
			return method == http.MethodGet
		}
		if len(parts) == 1 {
			return false
		}
	}
	if len(parts) >= 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "reviews" && parts[3] != "" && parts[4] == "conversation" {
		tail := parts[5:]
		if len(tail) == 0 {
			return method == http.MethodGet
		}
		if len(tail) == 1 && tail[0] == "models" {
			return method == http.MethodGet
		}
		if len(tail) == 1 && tail[0] == "settings" {
			return method == http.MethodPatch
		}
		if len(tail) == 1 && (tail[0] == "messages" || tail[0] == "interrupt") {
			return method == http.MethodPost
		}
		if len(tail) == 3 && (tail[0] == "approvals" || tail[0] == "inputs") && tail[1] != "" && tail[2] == "resolve" {
			return method == http.MethodPost
		}
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" {
		tail := parts[4:]
		if len(tail) == 1 && tail[0] == "stop-turn" {
			return method == http.MethodPost
		}
		if len(tail) == 2 && tail[0] == "renders" && tail[1] != "" && tail[1] != "check" {
			return method == http.MethodGet
		}
		if len(tail) == 3 && tail[0] == "renders" && tail[1] != "" && tail[2] == "artifact" {
			return method == http.MethodPost
		}
		if len(tail) == 1 && tail[0] == "artifact-versions" {
			return method == http.MethodGet
		}
		if len(tail) == 2 && tail[0] == "artifact-versions" && (tail[1] == "sync" || tail[1] == "restore") {
			return method == http.MethodPost
		}
		if len(tail) == 2 && tail[0] == "artifact-versions" && tail[1] != "" {
			return method == http.MethodGet
		}
		if len(tail) == 1 && tail[0] == "artifact-events" {
			return method == http.MethodGet
		}
		if len(tail) == 1 && tail[0] == "artifact-files" {
			return method == http.MethodPut || method == http.MethodDelete || method == http.MethodGet
		}
		if len(tail) >= 2 && tail[0] == "artifact-files" && safePathSegments(tail[1:]) {
			return method == http.MethodGet
		}
		if len(tail) == 2 && tail[0] == "pr" && (tail[1] == "file" || tail[1] == "file/revision") {
			return method == http.MethodGet
		}
		if len(tail) == 3 && tail[0] == "interface-transition" && tail[1] != "" && tail[2] == "notice-acknowledgement" {
			return method == http.MethodPut
		}
		if len(tail) == 1 && (tail[0] == "auto-inject-ci" || tail[0] == "auto-inject-review" || tail[0] == "merge-policy") {
			return method == http.MethodPatch
		}
		if len(tail) == 1 && tail[0] == "auto-review" {
			return method == http.MethodPut
		}
		if len(tail) == 2 && tail[0] == "reviews" && tail[1] == "rerequest" {
			return method == http.MethodPost
		}
	}
	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "desktop" && parts[3] == "sessions" && parts[4] != "" && parts[5] == "artifacts" {
		return method == http.MethodGet
	}
	return false
}

func allowedSideChat(method string, tail []string) bool {
	if len(tail) < 2 || tail[0] != "conversation" || tail[1] != "side-chats" {
		return false
	}
	rest := tail[2:]
	if len(rest) == 0 {
		return method == http.MethodGet || method == http.MethodPost
	}
	if rest[0] == "" {
		return false
	}
	if len(rest) == 1 {
		return method == http.MethodGet || method == http.MethodDelete
	}
	if len(rest) == 2 {
		switch rest[1] {
		case "events":
			return method == http.MethodGet
		case "draft":
			return method == http.MethodGet || method == http.MethodPut
		case "messages", "interrupt", "compact", "recover":
			return method == http.MethodPost
		case "settings", "label":
			return method == http.MethodPatch
		}
	}
	if len(rest) == 3 && rest[1] == "turns" && rest[2] != "" {
		return method == http.MethodPatch
	}
	if len(rest) == 3 && (rest[1] == "approvals" || rest[1] == "inputs") && rest[2] != "" {
		return false
	}
	if len(rest) == 4 && (rest[1] == "approvals" || rest[1] == "inputs") && rest[2] != "" && rest[3] == "resolve" {
		return method == http.MethodPost
	}
	if len(rest) == 4 && rest[1] == "turns" && rest[2] != "" && (rest[3] == "cancel" || rest[3] == "retry") {
		return method == http.MethodPost
	}
	return false
}

func isShellTerminalPath(p, method string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) == 3 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "shell-terminals" {
		return method == http.MethodGet || method == http.MethodPost
	}
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "shell-terminals" && parts[3] != "" {
		return method == http.MethodGet || method == http.MethodPatch || method == http.MethodDelete
	}
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "shell-terminals" && parts[3] != "" && parts[4] == "reopen" && method == http.MethodPost
}

func isSessionAttachmentPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "attachments"
}

func isReviewPath(p, method string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "reviews" {
		return method == http.MethodGet
	}
	if len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "reviews" && method == http.MethodPost {
		switch parts[5] {
		case "trigger", "cancel", "switch", "kill", "restore":
			return true
		}
	}
	return len(parts) == 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "sessions" && parts[3] != "" && parts[4] == "reviews" && parts[5] == "comments" && parts[6] == "resolve" && method == http.MethodPost
}

func isNotificationItemPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "notifications" && parts[3] != "read-all" && parts[3] != ""
}

func isHarnessDefaultSettingPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "settings" && parts[3] == "harness-defaults" && IsAllowedWebAgent(parts[4])
}

func isLocalSettingsPath(p string) bool {
	switch p {
	case "/api/v1/settings/session-interface", "/api/v1/settings/session-retention",
		"/api/v1/settings/orchestrator-mode", "/api/v1/settings/orchestrator-notifications",
		"/api/v1/settings/archive-on-merge", "/api/v1/settings/canvas", "/api/v1/settings/commit-attribution", "/api/v1/settings/notifications-revamp":
		return true
	}
	return isHarnessDefaultSettingPath(p)
}

func validLocalSettingsPatch(path string, body []byte) bool {
	var fields map[string]json.RawMessage
	if !json.Valid(body) || json.Unmarshal(body, &fields) != nil || fields == nil {
		return false
	}
	var allowed string
	switch {
	case path == "/api/v1/settings/orchestrator-mode":
		var mode string
		return len(fields) == 1 && json.Unmarshal(fields["mode"], &mode) == nil && (mode == "v1" || mode == "v2")
	case path == "/api/v1/settings/orchestrator-notifications":
		for key, value := range fields {
			if (key != "needsYou" && key != "routines") || (string(value) != "true" && string(value) != "false") {
				return false
			}
		}
		return len(fields) > 0
	case path == "/api/v1/settings/archive-on-merge", path == "/api/v1/settings/canvas", path == "/api/v1/settings/commit-attribution", path == "/api/v1/settings/notifications-revamp":
		return len(fields) == 1 && (string(fields["enabled"]) == "true" || string(fields["enabled"]) == "false")
	case path == "/api/v1/settings/session-interface":
		allowed = "defaultSessionMode"
	case path == "/api/v1/settings/session-retention":
		allowed = "days"
	case isHarnessDefaultSettingPath(path):
		allowed = "disabledModels"
	default:
		return false
	}
	if len(fields) != 1 {
		return false
	}
	_, ok := fields[allowed]
	return ok
}

func isProjectPermissionsPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "projects" &&
		parts[3] != "" && parts[4] == "permissions"
}

func isProjectTaskPreparePath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "projects" &&
		parts[3] != "" && parts[4] == "tasks" && parts[5] == "prepare"
}

func isProjectReadPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "projects" &&
		parts[3] != "" && (parts[4] == "config" || parts[4] == "permissions")
}

func isAutomationCollectionPath(p string) bool {
	return p == "/api/v1/automations"
}

func isAutomationItemPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "automations" && parts[3] != ""
}

func isAutomationRunsPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "automations" && parts[3] != "" && parts[4] == "runs"
}

func sessionPathTail(p string) ([]string, bool) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	// api v1 sessions {id}
	if len(parts) < 4 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "sessions" || parts[3] == "" {
		return nil, false
	}
	return parts[4:], true
}

func allowedSessionGetTail(tail []string) bool {
	if len(tail) == 0 {
		return true // /api/v1/sessions/{id}
	}
	if len(tail) == 1 {
		switch tail[0] {
		case "history", "fork-options", "pr", "interface-transition", "background-tasks":
			return true
		}
	}
	if len(tail) >= 3 && tail[0] == "preview" && tail[1] == "files" {
		return safePathSegments(tail[2:])
	}
	if len(tail) >= 1 && tail[0] == "conversation" {
		if len(tail) == 1 {
			return true
		}
		if len(tail) == 2 {
			switch tail[1] {
			case "models", "config-options", "skills", "side-chats":
				return true
			}
		}
		if len(tail) == 4 && tail[1] == "turns" && tail[2] != "" && tail[3] == "rollback" {
			return true
		}
	}
	if len(tail) == 2 && tail[0] == "workspace" {
		switch tail[1] {
		case "paths", "files", "file", "manifest", "history", "events", "branches", "tree", "search", "resolve":
			return true
		}
	}
	if len(tail) == 3 && tail[0] == "workspace" {
		return (tail[1] == "file" && (tail[2] == "revision" || tail[2] == "blob")) ||
			(tail[1] == "search" && tail[2] == "content")
	}
	if len(tail) == 3 && tail[0] == "background-tasks" {
		return tail[1] != "" && tail[2] == "output"
	}
	return false
}

func isAgentModelsPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && IsAllowedWebAgent(parts[3]) && parts[4] == "models"
}

func isAgentModelsRefreshPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" &&
		IsAllowedWebAgent(parts[3]) && parts[4] == "models" && parts[5] == "refresh"
}

func isAgentAccountSessionPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && parts[3] == "accounts" && parts[4] == "sessions" && parts[5] != ""
}

func isAgentUpdateAdvisoryPath(p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return len(parts) == 5 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "agents" && IsAllowedWebAgent(parts[3]) && parts[4] == "update-advisory"
}

func safePathSegments(parts []string) bool {
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func allowedSessionPostTail(tail []string) bool {
	if len(tail) == 1 {
		switch tail[0] {
		case "send", "chat-view", "provider-switch",
			"resume-agent", "exit-agent", "restore", "kill", "fork", "pin", "interface-transition":
			return true
		}
	}
	if len(tail) == 2 && tail[0] == "workspace" && tail[1] == "diffs" {
		return true
	}
	if len(tail) == 3 && tail[0] == "workspace" && tail[1] == "history" && tail[2] == "selection" {
		return true
	}
	if len(tail) == 3 && tail[0] == "background-tasks" && tail[1] != "" && tail[2] == "stop" {
		return true
	}
	if len(tail) >= 1 && tail[0] == "conversation" {
		if len(tail) == 2 {
			switch tail[1] {
			case "messages", "steer", "interrupt", "steer-or-send", "prompt-suggestion", "compact", "queue":
				return true
			}
		}
		if len(tail) == 3 && tail[1] == "queue" && tail[2] == "reorder" {
			return true
		}
		if len(tail) == 4 && tail[1] == "turns" && tail[2] != "" {
			switch tail[3] {
			case "rollback", "retry", "edit", "steer", "cancel", "queue":
				return true
			}
		}
		if len(tail) == 5 && tail[1] == "turns" && tail[2] != "" && tail[3] == "queue" && tail[4] == "edit" {
			return true
		}
		if len(tail) == 4 && tail[1] == "branches" && tail[2] != "" && tail[3] == "activate" {
			return true
		}
		if len(tail) == 3 && tail[1] == "file-references" && tail[2] == "resolve" {
			return true
		}
		if len(tail) == 4 && (tail[1] == "approvals" || tail[1] == "inputs") && tail[2] != "" && tail[3] == "resolve" {
			return true
		}
	}
	return false
}

func allowedSessionPutTail(tail []string) bool {
	return len(tail) == 2 && ((tail[0] == "conversation" && tail[1] == "title") ||
		(tail[0] == "workspace" && tail[1] == "file"))
}

func allowedSessionPatchTail(tail []string) bool {
	return len(tail) == 0 ||
		(len(tail) == 2 && tail[0] == "conversation" && tail[1] == "settings") ||
		(len(tail) == 3 && tail[0] == "conversation" && tail[1] == "config-options" && tail[2] != "") ||
		(len(tail) == 4 && tail[0] == "conversation" && tail[1] == "turns" && tail[2] != "" && tail[3] == "auto-resume")
}

type loginRequest struct {
	Token string `json:"token"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	formRequest := strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded")
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if !s.trustedOriginForRequest(r, origin) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	var req loginRequest
	if formRequest {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		req.Token = r.FormValue("token")
	} else {
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		defer r.Body.Close()
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
	}
	if req.Token == "" || !hmac.Equal([]byte(req.Token), []byte(s.cfg.LoginToken)) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}

	expiresAt := time.Now().Add(s.cfg.SessionTTL).Unix()
	payload := strconv.FormatInt(expiresAt, 10)
	sig := sign([]byte(payload), s.cfg.SessionSecret)
	cookieValue := base64.RawURLEncoding.EncodeToString([]byte(payload + "." + sig))

	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    cookieValue,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(expiresAt, 0),
		MaxAge:   int(s.cfg.SessionTTL.Seconds()),
	})
	if formRequest {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "expiresAt": expiresAt})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
}

// allowLocalRequest restricts passwordless access before serving any route.
// Write requests and WebSocket upgrades still require a matching Origin.
func (s *Server) allowLocalRequest(r *http.Request) bool {
	// Use the socket peer, never a client-supplied forwarding header.
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && !s.trustedOriginForRequest(r, origin) {
		return false
	}
	// Permit an external link to the homepage, but no cross-origin data reads.
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return r.Method == http.MethodGet && r.URL.Path == "/" && r.Header.Get("Sec-Fetch-Mode") == "navigate"
	}
	return true
}

func (s *Server) authenticate(r *http.Request) (int64, bool) {
	if s.cfg.NoPassword {
		return 0, true
	}
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil || c.Value == "" {
		return 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return 0, false
	}
	parts := strings.Split(string(raw), ".")
	if len(parts) != 2 {
		return 0, false
	}
	payload, sig := parts[0], parts[1]
	expected := sign([]byte(payload), s.cfg.SessionSecret)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return 0, false
	}
	expiresAt, err := strconv.ParseInt(payload, 10, 64)
	if err != nil {
		return 0, false
	}
	if time.Now().Unix() >= expiresAt {
		return 0, false
	}
	return expiresAt, true
}

func sign(payload, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func isUnsafeMethod(m string) bool {
	switch m {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	default:
		return false
	}
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") && headerContainsToken(r.Header.Get("Connection"), "upgrade")
}

func headerContainsToken(value, want string) bool {
	for _, token := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(token), want) {
			return true
		}
	}
	return false
}

func (s *Server) trustedHost(hostHeader string) bool {
	host := strings.TrimSpace(hostHeader)
	if host == "" || strings.Contains(host, ",") || strings.ContainsAny(host, " \t\r\n@") {
		return false
	}
	if port := portFromAuthority(host); port == "invalid" {
		return false
	}
	if s.publicHost != "" && equalAuthority(host, s.publicHost, s.cfg.PublicURL.Scheme) {
		return true
	}
	return isLoopbackHost(host)
}

func portFromAuthority(host string) string {
	if strings.HasPrefix(host, "[") {
		_, port, err := net.SplitHostPort(host)
		if err == nil {
			if validPort(port) {
				return port
			}
			return "invalid"
		}
		if strings.HasSuffix(host, "]") && net.ParseIP(strings.Trim(host, "[]")) != nil {
			return ""
		}
		return "invalid"
	}
	if strings.Count(host, ":") > 1 {
		return "invalid"
	}
	if strings.Contains(host, ":") {
		_, port, err := net.SplitHostPort(host)
		if err != nil || !validPort(port) {
			return "invalid"
		}
		return port
	}
	return ""
}

func validPort(raw string) bool {
	port, err := strconv.Atoi(raw)
	return err == nil && port > 0 && port <= 65535
}

func (s *Server) trustedOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return false
	}
	if s.publicOrigin != "" && origin == s.publicOrigin {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Host)
}

func (s *Server) trustedOriginForRequest(r *http.Request, origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" || origin == "null" || strings.Contains(origin, ",") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Host == "" || portFromAuthority(u.Host) == "invalid" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	port, err := strconv.Atoi(effectivePort(scheme, u.Port()))
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	if s.publicOrigin != "" && equalAuthority(r.Host, s.publicHost, s.cfg.PublicURL.Scheme) {
		return canonicalOrigin(scheme, u.Host) == canonicalOrigin(s.cfg.PublicURL.Scheme, s.publicHost)
	}
	requestScheme := "http"
	if r.TLS != nil {
		requestScheme = "https"
	}
	return scheme == requestScheme && equalAuthority(u.Host, r.Host, scheme) && isLoopbackHost(r.Host)
}

func canonicalOrigin(scheme, authority string) string {
	scheme = strings.ToLower(scheme)
	host := authority
	port := ""
	if h, p, err := net.SplitHostPort(authority); err == nil {
		host, port = h, p
	} else if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		host = strings.Trim(authority, "[]")
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if port == "" {
		port = effectivePort(scheme, "")
	}
	if port == effectivePort(scheme, "") {
		port = ""
	}
	authority = host
	if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}
	if port != "" {
		authority = net.JoinHostPort(host, port)
	}
	return scheme + "://" + authority
}

func effectivePort(scheme, port string) string {
	if port != "" {
		return port
	}
	if scheme == "https" {
		return "443"
	}
	return "80"
}

func equalAuthority(a, b, scheme string) bool {
	ah, ap, errA := net.SplitHostPort(a)
	if errA != nil {
		ah, ap = a, ""
	}
	bh, bp, errB := net.SplitHostPort(b)
	if errB != nil {
		bh, bp = b, ""
	}
	return strings.EqualFold(strings.Trim(ah, "[]"), strings.Trim(bh, "[]")) && effectivePort(scheme, ap) == effectivePort(scheme, bp)
}

func isLoopbackHost(host string) bool {
	h := host
	if strings.Contains(host, ":") {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			h = parsedHost
		}
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func cloneURL(u *url.URL) *url.URL {
	v := *u
	return &v
}

func (s *Server) setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
