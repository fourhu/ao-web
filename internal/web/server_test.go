package web

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"
)

type repeatByteReader struct {
	remaining int64
	value     byte
}

func (r *repeatByteReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	for i := range p {
		p[i] = r.value
	}
	r.remaining -= int64(len(p))
	return len(p), nil
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	return u
}

func newTestServer(t *testing.T, upstream http.HandlerFunc) (*Server, *httptest.Server) {
	t.Helper()
	u := httptest.NewServer(upstream)
	t.Cleanup(u.Close)

	s, err := NewServer(Config{
		AOBaseURL:     mustURL(t, u.URL),
		LoginToken:    "test-token",
		SessionSecret: []byte("0123456789abcdef0123456789abcdef"),
		SessionTTL:    2 * time.Hour,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return s, u
}

func login(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": "test-token"})
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie")
	}
	return cookies[0]
}

func TestUIRouteShowsLoginWithoutAuth(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:8080"
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Orchestrator Web") || !strings.Contains(rr.Body.String(), "action=\"/auth/login\"") {
		t.Fatalf("expected login page, got: %q", rr.Body.String())
	}
	if got := rr.Header().Get("Content-Security-Policy"); got == "" {
		t.Fatal("expected CSP header")
	}
}

func TestLoginPageAllowsSameOriginFormSubmission(t *testing.T) {
	srv, err := NewServer(Config{AOBaseURL: mustURL(t, "http://127.0.0.1:3001")})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/index.html", "/login", "/auth/login"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			t.Run(method+" "+path, func(t *testing.T) {
				req := httptest.NewRequest(method, "http://localhost:8090"+path, nil)
				rr := httptest.NewRecorder()
				srv.ServeHTTP(rr, req)

				if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("status=%d headers=%v", rr.Code, rr.Header())
				}
				if got := rr.Header().Get("Referrer-Policy"); got != "same-origin" {
					t.Fatalf("login form Referrer-Policy=%q, want same-origin", got)
				}
				if method == http.MethodGet && !strings.Contains(rr.Body.String(), `<form method="post" action="/auth/login">`) {
					t.Fatal("expected login form")
				}
				if method == http.MethodHead && rr.Body.Len() != 0 {
					t.Fatal("HEAD must not return a body")
				}
			})
		}
	}
}

func TestFormLoginRejectsUntrustedOrigin(t *testing.T) {
	srv, _ := newTestServer(t, http.NotFound)
	for _, origin := range []string{"", "null", "http://localhost:8091", "https://example.org"} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:8090/auth/login", strings.NewReader("token=test-token"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden || len(rr.Result().Cookies()) != 0 {
			t.Errorf("origin %q: expected 403 without session, got %d", origin, rr.Code)
		}
	}
}

func TestAuthenticatedUIReceivesRuntimeDefaultAgent(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("UI must be served locally")
	})
	for _, agent := range []string{"pi", "codex", "opencode"} {
		cfg := srv.cfg
		cfg.DefaultAgent = agent
		cfg.CodexApprovalMode = "auto"
		cfg.DefaultOrchestrator = RoleDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}
		cfg.DefaultWorker = RoleDefaults{Agent: "pi"}
		cfg.DefaultReviewer = RoleDefaults{Agent: "opencode"}
		configured, err := NewServer(cfg)
		if err != nil {
			t.Fatal(err)
		}
		cookie := login(t, configured)
		for _, path := range []string{"/", "/index.html"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Host = "127.0.0.1:8080"
			req.AddCookie(cookie)
			rr := httptest.NewRecorder()
			configured.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `<meta name="ao-web-default-agent" content="`+agent+`">`) {
				t.Fatalf("runtime default agent %s at %s: status=%d", agent, path, rr.Code)
			}
			if !strings.Contains(rr.Body.String(), `<meta name="ao-web-codex-approval-mode" content="auto">`) {
				t.Fatal("index is missing the runtime Codex approval mode")
			}
			if !strings.Contains(rr.Body.String(), `<meta name="ao-web-orchestrator-agent" content="codex">`) {
				t.Fatal("index is missing the runtime orchestrator agent")
			}
			if !strings.Contains(rr.Body.String(), `<meta name="ao-web-worker-agent" content="pi">`) ||
				!strings.Contains(rr.Body.String(), `<meta name="ao-web-reviewer-agent" content="opencode">`) {
				t.Fatal("index is missing worker or reviewer default")
			}
			if rr.Header().Get("Cache-Control") != "no-store" || rr.Header().Get("Content-Security-Policy") == "" {
				t.Fatal("index must retain CSP and no-store")
			}
		}
	}
	cfg := srv.cfg
	cfg.DefaultAgent = "cursor"
	if _, err := NewServer(cfg); err == nil {
		t.Fatal("unsupported default agent must fail")
	}
}

func TestRuntimeCapabilitiesAreFixedBooleanMeta(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal("UI must be served locally") })
	for _, enabled := range []bool{false, true} {
		cfg := srv.cfg
		cfg.EnableAccountManagement, cfg.EnableSCMNetwork = enabled, enabled
		configured, err := NewServer(cfg)
		if err != nil {
			t.Fatal(err)
		}
		cookie := login(t, configured)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = "127.0.0.1:8080"
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		configured.ServeHTTP(rr, req)
		want := "false"
		if enabled {
			want = "true"
		}
		for _, name := range []string{"ao-web-enable-account-management", "ao-web-enable-scm-network"} {
			if !strings.Contains(rr.Body.String(), `<meta name="`+name+`" content="`+want+`">`) {
				t.Errorf("missing %s=%s", name, want)
			}
		}
	}
}

func TestSensitiveRouteGatesDefaultOffAndOptInExact(t *testing.T) {
	srv, _ := newTestServer(t, http.NotFound)
	cases := []struct {
		method, path        string
		accounts, scm, want bool
	}{
		{http.MethodGet, "/api/v1/agents/codex/auth/providers", true, false, true},
		{http.MethodGet, "/api/v1/agents/accounts", true, false, true},
		{http.MethodPost, "/api/v1/agents/codex/auth/operations", true, false, true},
		{http.MethodGet, "/api/v1/agents/cursor/auth/providers", true, false, false},
		{http.MethodGet, "/api/v1/agents/codex/auth/providers/extra", true, false, false},
		{http.MethodPost, "/api/v1/agents/codex/auth/operations/x/code", true, false, true},
		{http.MethodPost, "/api/v1/agents/accounts/login/op1/verify", true, false, true},
		{http.MethodPost, "/api/v1/agents/accounts/login/op1/cancel", true, false, true},
		{http.MethodPost, "/api/v1/agents/accounts/login/op1/other", true, false, false},
		{http.MethodDelete, "/api/v1/agents/provider-keys/OPENAI_API_KEY", true, false, true},
		{http.MethodGet, "/api/v1/prs/12/stack", false, true, true},
		{http.MethodPost, "/api/v1/prs/12/merge", false, true, true},
		{http.MethodPost, "/api/v1/prs/12/merge/extra", false, true, false},
		{http.MethodPost, "/api/v1/system/github-auth/terminal", false, true, true},
		{http.MethodGet, "/api/cloud/v1/me", true, true, false},
	}
	for _, tc := range cases {
		for _, enabled := range []bool{false, true} {
			cfg := srv.cfg
			cfg.EnableAccountManagement = tc.accounts && enabled
			cfg.EnableSCMNetwork = tc.scm && enabled
			configured, err := NewServer(cfg)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.want && enabled
			if got := configured.allowedPathAndMethod(tc.method, tc.path); got != want {
				t.Errorf("%s %s enabled=%v got=%v want=%v", tc.method, tc.path, enabled, got, want)
			}
		}
	}
}

func TestCodexAccountLoginProviderAndFieldPolicy(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusAccepted) })
	cookie := login(t, srv)
	cfg := srv.cfg
	cfg.EnableAccountManagement = true
	enabled, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"provider":"codex"}`, http.StatusAccepted},
		{`{"provider":"codex","method":"browser"}`, http.StatusAccepted},
		{`{"provider":"codex","Provider":"claude"}`, http.StatusBadRequest},
		{`{"provider":"claude"}`, http.StatusBadRequest},
		{`{"provider":"agy"}`, http.StatusBadRequest},
		{`{"provider":"Codex"}`, http.StatusBadRequest},
		{`{"provider":"codex","extra":true}`, http.StatusBadRequest},
		{`{"provider":"codex","secret":{"value":"x"}}`, http.StatusBadRequest},
		{`{"provider":"codex","name":null}`, http.StatusBadRequest},
	} {
		rr := doAuthedJSON(t, enabled, cookie, http.MethodPost, "/api/v1/agents/accounts/login", tc.body)
		if rr.Code != tc.want {
			t.Errorf("body=%s status=%d want=%d", tc.body, rr.Code, tc.want)
		}
	}
	if calls != 2 {
		t.Fatalf("allowed requests=%d want=2", calls)
	}
}

func TestSensitiveAccountResponsesAlwaysNoStore(t *testing.T) {
	for _, upstreamHeader := range []string{"", "public, max-age=600"} {
		for _, path := range []string{"/api/v1/agents/accounts", "/api/v1/agents/accounts/usage", "/api/v1/agents/codex/auth/providers", "/api/v1/agents/provider-keys"} {
			for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
				srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
					if upstreamHeader != "" {
						w.Header().Set("Cache-Control", upstreamHeader)
					}
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"fixture":true}`))
				})
				cookie := login(t, srv)
				cfg := srv.cfg
				cfg.EnableAccountManagement = true
				enabled, err := NewServer(cfg)
				if err != nil {
					t.Fatal(err)
				}
				rr := doAuthedJSON(t, enabled, cookie, http.MethodGet, path, "")
				if rr.Code != status || rr.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("upstream cache=%q status=%d response cache=%q", upstreamHeader, status, rr.Header().Get("Cache-Control"))
				}
			}
		}
	}
}

func TestReviewTriggerUsesAllowedAgentPolicy(t *testing.T) {
	var forwarded []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		forwarded = append(forwarded, string(b))
		w.WriteHeader(http.StatusAccepted)
	})
	cookie := login(t, srv)
	for _, agent := range []string{"pi", "codex", "opencode"} {
		rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions/s1/reviews/trigger", `{"harness":"`+agent+`"}`)
		if rr.Code != http.StatusAccepted {
			t.Fatalf("allowed reviewer %s status=%d", agent, rr.Code)
		}
	}
	for _, body := range []string{`{"harness":"cursor"}`, `{"harness":"codex","Harness":"cursor"}`} {
		rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions/s1/reviews/trigger", body)
		want := http.StatusForbidden
		if strings.Contains(body, `"Harness"`) {
			want = http.StatusBadRequest
		}
		if rr.Code != want {
			t.Errorf("body=%s status=%d want=%d", body, rr.Code, want)
		}
	}
	if len(forwarded) != 3 {
		t.Fatalf("forwarded bodies=%v", forwarded)
	}
}

func TestAccountManagementRequiresSafePublicTransport(t *testing.T) {
	for _, tc := range []struct {
		public  string
		secure  bool
		wantErr bool
	}{
		{"http://example.test", false, true},
		{"https://example.test", false, true},
		{"https://example.test", true, false},
		{"http://127.0.0.1:8080", false, false},
	} {
		cfg := Config{AOBaseURL: mustURL(t, "http://127.0.0.1:3001"), EnableAccountManagement: true, CookieSecure: tc.secure}
		if tc.public != "" {
			cfg.PublicURL = mustURL(t, tc.public)
		}
		_, err := NewServer(cfg)
		if (err != nil) != tc.wantErr {
			t.Errorf("public=%q secure=%v err=%v wantErr=%v", tc.public, tc.secure, err, tc.wantErr)
		}
	}
}

func TestRetainedLocalRouteProxyAndSensitiveNoForward(t *testing.T) {
	var calls []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	})
	cookie := login(t, srv)
	const origin = "http://127.0.0.1:8080"
	paths := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/reviews/r1/conversation", ""},
		{http.MethodGet, "/api/v1/conversations/c1/find?query=needle", ""},
		{http.MethodPost, "/api/v1/sessions/s1/stop-turn", ""},
		{http.MethodGet, "/api/v1/session-import", ""},
		{http.MethodDelete, "/api/v1/task-preparations/t1", ""},
	}
	for _, tc := range paths {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", origin)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusAccepted || rr.Body.String() != `{"accepted":true}` {
			t.Errorf("%s %s passthrough status=%d body=%s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	denied := httptest.NewRequest(http.MethodPost, "/api/v1/agents/codex/auth/operations", strings.NewReader(`{"method":"login"}`))
	denied.Host = "127.0.0.1:8080"
	denied.Header.Set("Origin", origin)
	denied.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, denied)
	if rr.Code != http.StatusNotFound || len(calls) != len(paths) {
		t.Fatalf("default sensitive route status=%d calls=%v", rr.Code, calls)
	}
	cfg := srv.cfg
	cfg.EnableAccountManagement = true
	enabled, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agents/codex/auth/operations", strings.NewReader(`{"method":"login"}`))
	request.Host = "127.0.0.1:8080"
	request.Header.Set("Origin", origin)
	request.AddCookie(cookie)
	rr = httptest.NewRecorder()
	enabled.ServeHTTP(rr, request)
	if rr.Code != http.StatusAccepted || len(calls) != len(paths)+1 {
		t.Fatalf("opt-in sensitive route status=%d calls=%v", rr.Code, calls)
	}
	cfg.EnableSCMNetwork = true
	scmEnabled, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/prs/42/merge", strings.NewReader(`{"prUrl":"https://fixture.invalid/owner/repo/pull/42","expectedHeadSha":"deadbeef"}`))
	request.Host = "127.0.0.1:8080"
	request.Header.Set("Origin", origin)
	request.AddCookie(cookie)
	rr = httptest.NewRecorder()
	scmEnabled.ServeHTTP(rr, request)
	if rr.Code != http.StatusAccepted || len(calls) != len(paths)+2 || !strings.Contains(calls[len(calls)-1], `"expectedHeadSha":"deadbeef"`) {
		t.Fatalf("opt-in SCM fake request status=%d calls=%v", rr.Code, calls)
	}
	for _, tc := range []struct {
		authenticated bool
		origin        string
		want          int
	}{
		{false, origin, http.StatusUnauthorized}, {true, "https://elsewhere.invalid", http.StatusForbidden},
	} {
		request = httptest.NewRequest(http.MethodPost, "/api/v1/prs/42/merge", strings.NewReader(`{}`))
		request.Host = "127.0.0.1:8080"
		request.Header.Set("Origin", tc.origin)
		if tc.authenticated {
			request.AddCookie(cookie)
		}
		rr = httptest.NewRecorder()
		scmEnabled.ServeHTTP(rr, request)
		if rr.Code != tc.want {
			t.Errorf("SCM auth/origin status=%d want=%d", rr.Code, tc.want)
		}
	}
	if len(calls) != len(paths)+2 {
		t.Fatalf("rejected SCM requests reached fake upstream: %v", calls)
	}
}

func TestFormLoginRedirectsAndSetsCookie(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader("token=test-token"))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d body=%s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Location"); got != "/" {
		t.Fatalf("expected redirect to root, got %q", got)
	}
	if len(rr.Result().Cookies()) == 0 {
		t.Fatal("expected session cookie")
	}
}

func TestAssetRouteDoesNotRequireAuth(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/assets/not-found.js", nil)
	req.Host = "127.0.0.1:8080"
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code == http.StatusUnauthorized {
		t.Fatalf("asset route should be handled as UI/static route, got 401")
	}
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing embedded asset, got %d", rr.Code)
	}
}

func TestHealthzProxiesAOProbe(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Fatalf("unexpected upstream path: %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","pid":1234,"workingDirectory":"/tmp/ao"}`))
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Host = "127.0.0.1:8080"
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"pid":1234`) {
		t.Fatalf("expected AO health payload, got %s", rr.Body.String())
	}
}

func TestRendererReadRoutesAreExplicitlyWhitelisted(t *testing.T) {
	var calls []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	for _, path := range []string{
		"/api/v1/settings",
		"/api/v1/awake",
		"/api/v1/system/requirements",
		"/api/v1/agents",
		"/api/v1/agents/readiness",
		"/api/v1/agents/installers",
		"/api/v1/agents/auth-plans",
		"/api/v1/agents/install-jobs",
		"/api/v1/agents/accounts/sessions/abc",
		"/api/v1/agents/pi/update-advisory",
		"/api/v1/agents/chat/unavailable",
		"/api/v1/kept-artifacts",
		"/api/v1/automations",
		"/api/v1/fs/dirs",
		"/api/v1/pr-preview",
		"/api/v1/automations/automation-1/runs",
		"/api/v1/notifications",
		"/api/v1/notifications/stream",
		"/api/v1/events",
		"/api/v1/agents/pi/models",
		"/api/v1/sessions/abc/fork-options",
		"/api/v1/sessions/abc/background-tasks",
		"/api/v1/sessions/abc/conversation/side-chats",
		"/api/v1/sessions/abc/preview/files/README.md",
		"/api/v1/sessions/abc/workspace/manifest",
		"/api/v1/sessions/abc/workspace/history",
		"/api/v1/sessions/abc/pr",
		"/api/v1/sessions/abc/interface-transition",
		"/api/v1/sessions/abc/workspace/events",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "127.0.0.1:8080"
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", path, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/computer-use/remote", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unsupported computer-use route: expected 404, got %d", rr.Code)
	}
	if len(calls) != 29 {
		t.Fatalf("expected 29 upstream calls, got %d (%v)", len(calls), calls)
	}
}

func TestDirectoryImportRequiresSessionAndTrustedOrigin(t *testing.T) {
	var paths []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	for _, tc := range []struct {
		method, path, origin string
		authenticated        bool
		want                 int
	}{
		{"GET", "/api/v1/fs/dirs?path=%2Fsome%20folder", "", false, http.StatusUnauthorized},
		{"GET", "/api/v1/fs/dirs?path=%2Fsome%20folder", "", true, http.StatusOK},
		{"POST", "/api/v1/imports/validate", "https://elsewhere.example", true, http.StatusForbidden},
		{"POST", "/api/v1/imports/validate", "http://127.0.0.1:8080", true, http.StatusOK},
		{"GET", "/api/v1/link-preview", "", true, http.StatusNotFound},
		{"GET", "/api/cloud/v1/remote-hosts", "", true, http.StatusNotFound},
		{"GET", "/api/v1/telemetry/identity", "", true, http.StatusNotFound},
		{"GET", "/api/v1/mobile/status", "", true, http.StatusNotFound},
		{"POST", "/api/v1/mobile/enable", "http://127.0.0.1:8080", true, http.StatusNotFound},
		{"GET", "/api/v1/settings/cloud-skills/local", "", true, http.StatusNotFound},
		{"GET", "/api/v1/settings/cloud-skills/local/example/bundle", "", true, http.StatusNotFound},
		{"PUT", "/api/cloud/v1/me/providers/codex", "http://127.0.0.1:8080", true, http.StatusNotFound},
		{"GET", "/api/v1/projects/example/cues", "", true, http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"importKind":"project","path":"/some folder"}`))
		req.Host = "127.0.0.1:8080"
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.authenticated {
			req.AddCookie(cookie)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != tc.want {
			t.Errorf("%s %s got %d, want %d", tc.method, tc.path, rr.Code, tc.want)
		}
	}
	if got := strings.Join(paths, ","); got != "/api/v1/fs/dirs?path=%2Fsome%20folder,/api/v1/imports/validate" {
		t.Fatalf("unexpected upstream requests: %s", got)
	}
}

func TestLocalProjectAndSessionActionsAreProxied(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	const origin = "http://127.0.0.1:8080"
	for _, tc := range []struct {
		method, path, body, origin string
		authenticated              bool
		want                       int
	}{
		{"POST", "/api/v1/sessions/s1/resume-agent", "", origin, false, http.StatusUnauthorized},
		{"POST", "/api/v1/sessions/s1/resume-agent", "", "https://elsewhere.example", true, http.StatusForbidden},
		{"POST", "/api/v1/sessions/s1/resume-agent", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/resume-agent", "", origin, true, http.StatusNotFound},
		{"POST", "/api/v1/sessions/s1/resume-agent/extra", "", origin, true, http.StatusNotFound},
		{"POST", "/api/v1/sessions", `{"harness":"pi"}`, origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions", `{"harness":"codex"}`, origin, true, http.StatusOK},
		{"POST", "/api/v1/orchestrators", `{"harness":"codex"}`, origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions", `{"harness":"cursor"}`, origin, true, http.StatusForbidden},
		{"POST", "/api/v1/sessions/s1/restore", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/exit-agent", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/kill", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/fork", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/interface-transition", "", origin, true, http.StatusOK},
		{"DELETE", "/api/v1/sessions/s1/interface-transition", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/pin", "", origin, true, http.StatusOK},
		{"DELETE", "/api/v1/sessions/s1/pin", "", origin, true, http.StatusOK},
		{"PATCH", "/api/v1/sessions/s1", "", origin, true, http.StatusOK},
		{"DELETE", "/api/v1/sessions/s1", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/projects/clone/check", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/projects/clone/prepare", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/projects/clone/prepare/stream", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/projects/clone/cleanup", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/projects/p1/tasks/prepare", "", origin, true, http.StatusOK},
		{"PATCH", "/api/v1/projects/p1/permissions", "", origin, true, http.StatusOK},
		{"DELETE", "/api/v1/projects/p1/permissions", "", origin, true, http.StatusOK},
		{"DELETE", "/api/v1/projects/p1", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/workspace/file", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/workspace/file/revision", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/workspace/file/blob", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/workspace/search/content", "", origin, true, http.StatusOK},
		{"PUT", "/api/v1/sessions/s1/workspace/file", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/workspace/history/selection", "", origin, true, http.StatusOK},
		{"GET", "/api/v1/sessions/s1/background-tasks/task/output", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/background-tasks/task/stop", "", origin, true, http.StatusOK},
		{"PATCH", "/api/v1/sessions/s1/conversation/settings", "", origin, true, http.StatusOK},
		{"PATCH", "/api/v1/sessions/s1/conversation/config-options/model", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/conversation/compact", "", origin, true, http.StatusOK},
		{"POST", "/api/v1/sessions/s1/conversation/file-references/resolve", "", origin, true, http.StatusOK},
		{"POST", "/api/cloud/v1/remote-hosts", "", origin, true, http.StatusNotFound},
		{"POST", "/api/v1/sessions/s1/cloud", "", origin, true, http.StatusNotFound},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", tc.origin)
		if tc.authenticated {
			req.AddCookie(cookie)
		}
		before := calls
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != tc.want {
			t.Errorf("%s %s got %d, want %d", tc.method, tc.path, rr.Code, tc.want)
		}
		if forwarded := calls > before; forwarded != (tc.want == http.StatusOK) {
			t.Errorf("%s %s forwarded=%v, want %v", tc.method, tc.path, forwarded, tc.want == http.StatusOK)
		}
	}
}

func TestAgentReadinessEnsureIsExplicitlyWhitelisted(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/readiness/ensure", bytes.NewReader([]byte(`{"purpose":"display"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if calls != 1 {
		t.Fatalf("expected one upstream call, got %d", calls)
	}
}

func TestPromptSuggestionPostIsExplicitlyWhitelisted(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/prompt-suggestion", bytes.NewReader([]byte(`{"text":"context"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if calls != 1 {
		t.Fatalf("expected one upstream call, got %d", calls)
	}
}

func TestAutomationWriteRoutesAreExplicitlyWhitelisted(t *testing.T) {
	var calls []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/automations"},
		{http.MethodPatch, "/api/v1/automations/automation-1"},
		{http.MethodDelete, "/api/v1/automations/automation-1"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(`{"name":"web-check"}`)))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s: expected 200, got %d", tc.method, tc.path, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/automations/automation-1/runs", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("POST automation runs: expected 404, got %d", rr.Code)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 3 upstream calls, got %d (%v)", len(calls), calls)
	}
}

func TestProxyRequiresAuth(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Host = "127.0.0.1:8080"
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
}

func TestAllowedProxyPath(t *testing.T) {
	var gotPath string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"projects":[]}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/projects" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
}

func TestDisallowUnknownPath(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestCSRFOriginCheckOnPost(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/send", bytes.NewReader([]byte(`{"message":"hi"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called, got calls=%d", calls)
	}
}

func TestTrustedOriginMustMatchRequestAuthorityAndScheme(t *testing.T) {
	s := &Server{}
	for _, tc := range []struct {
		name, host, scheme, origin string
		want                       bool
	}{
		{"matching loopback port", "127.0.0.1:8080", "http", "http://127.0.0.1:8080", true},
		{"default port", "localhost", "http", "http://localhost:80", true},
		{"cross port", "127.0.0.1:8080", "http", "http://127.0.0.1:8081", false},
		{"cross loopback name", "127.0.0.1:8080", "http", "http://localhost:8080", false},
		{"cross scheme", "localhost:8080", "http", "https://localhost:8080", false},
		{"invalid scheme", "localhost:8080", "http", "javascript://localhost:8080", false},
		{"userinfo", "localhost:8080", "http", "http://localhost@evil:8080", false},
		{"malformed port", "localhost:8080", "http", "http://localhost:99999", false},
		{"empty port", "localhost:8080", "http", "http://localhost:", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.Host = tc.host
			if tc.scheme == "https" {
				r.TLS = &tls.ConnectionState{}
			}
			if got := s.trustedOriginForRequest(r, tc.origin); got != tc.want {
				t.Fatalf("trustedOriginForRequest(%q, %q) = %v, want %v", tc.host, tc.origin, got, tc.want)
			}
		})
	}
}

func TestConfiguredPublicOriginRequiresConfiguredAuthority(t *testing.T) {
	publicURL := mustURL(t, "https://web.example.test:8443")
	s := &Server{cfg: Config{PublicURL: publicURL}, publicHost: publicURL.Host, publicOrigin: "https://" + publicURL.Host}
	for _, tc := range []struct {
		host, origin string
		want         bool
	}{
		{"web.example.test:8443", "https://web.example.test:8443", true},
		{"web.example.test:9443", "https://web.example.test:8443", false},
		{"web.example.test:8443", "https://web.example.test:9443", false},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Host = tc.host
		if got := s.trustedOriginForRequest(r, tc.origin); got != tc.want {
			t.Errorf("host=%s origin=%s got=%v want=%v", tc.host, tc.origin, got, tc.want)
		}
	}
}

func TestConfiguredLoopbackPublicOriginCanonicalizationAndScheme(t *testing.T) {
	for _, tc := range []struct {
		public, host, origin string
		want                 bool
	}{
		{"https://EXAMPLE.com:443", "example.com:443", "https://example.com", true},
		{"https://EXAMPLE.com:443", "EXAMPLE.com:443", "https://EXAMPLE.com:443", true},
		{"https://127.0.0.1:8443", "127.0.0.1:8443", "http://127.0.0.1:8443", false},
	} {
		publicURL := mustURL(t, tc.public)
		s := &Server{cfg: Config{PublicURL: publicURL}, publicHost: publicURL.Host, publicOrigin: "https://" + publicURL.Host}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Host = tc.host
		if got := s.trustedOriginForRequest(r, tc.origin); got != tc.want {
			t.Errorf("host=%s origin=%s got=%v want=%v", tc.host, tc.origin, got, tc.want)
		}
	}
}

func TestLocalRouteAllowlistExactMethods(t *testing.T) {
	s := &Server{}
	cases := []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/api/v1/shell-terminals", true},
		{http.MethodPost, "/api/v1/shell-terminals", true},
		{http.MethodPost, "/api/v1/shell-terminals/x/reopen", true},
		{http.MethodPost, "/api/v1/shell-terminals/x/anything", false},
		{http.MethodPost, "/api/v1/sessions/s/attachments", true},
		{http.MethodPost, "/api/v1/attachment-uploads", true},
		{http.MethodGet, "/api/v1/attachment-uploads", false},
		{http.MethodPost, "/api/v1/imports/prepare-git", true},
		{http.MethodGet, "/api/v1/imports/prepare-git", false},
		{http.MethodGet, "/api/v1/sessions/s/attachments", false},
		{http.MethodGet, "/api/v1/sessions/s/reviews", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/trigger", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/cancel", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/switch", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/kill", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/restore", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/comments/resolve", true},
		{http.MethodPost, "/api/v1/sessions/s/reviews/submit", false},
		{http.MethodPost, "/api/v1/sessions/s/reviews/rerequest", true},
		{http.MethodPost, "/api/v1/sessions/s/conversation/side-chats", true},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/id", true},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/id/events", true},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/id/draft", true},
		{http.MethodPatch, "/api/v1/sessions/s/conversation/side-chats/id/turns/t", true},
		{http.MethodPost, "/api/v1/sessions/s/conversation/side-chats/id/turns/t", false},
		{http.MethodPost, "/api/v1/sessions/s/conversation/side-chats/x/messages", true},
		{http.MethodDelete, "/api/v1/sessions/s/conversation/side-chats/x", true},
		{http.MethodPost, "/api/v1/notifications/read-all", true},
		{http.MethodDelete, "/api/v1/notifications", true},
		{http.MethodPost, "/api/v1/notifications/cloud", false},
		{http.MethodPatch, "/api/v1/settings/session-interface", true},
		{http.MethodPatch, "/api/v1/settings/harness-defaults/codex", true},
		{http.MethodPatch, "/api/v1/settings/version-refresh", false},
		{http.MethodPatch, "/api/v1/settings/cloud", false},
		{http.MethodPost, "/api/v1/mobile/push", false},
		{http.MethodGet, "/api/v1/reviews/r1/conversation", true},
		{http.MethodGet, "/api/v1/reviews/r1/conversation/models", true},
		{http.MethodPatch, "/api/v1/reviews/r1/conversation/settings", true},
		{http.MethodPost, "/api/v1/reviews/r1/conversation/messages", true},
		{http.MethodPost, "/api/v1/reviews/r1/conversation/approvals/a1/resolve", true},
		{http.MethodGet, "/api/v1/reviews/r1/conversation/unknown", false},
		{http.MethodGet, "/api/v1/conversations/c1/find", true},
		{http.MethodPost, "/api/v1/conversations/c1/find", false},
		{http.MethodPost, "/api/v1/sessions/s1/stop-turn", true},
		{http.MethodPost, "/api/v1/sessions/s1/artifact-versions/sync", true},
		{http.MethodPost, "/api/v1/sessions/s1/artifact-versions/restore", true},
		{http.MethodGet, "/api/v1/sessions/s1/artifact-versions/sync", false},
		{http.MethodPost, "/api/v1/sessions/s1/artifact-versions/12", false},
		{http.MethodGet, "/api/v1/session-import", true},
		{http.MethodPost, "/api/v1/session-import", true},
		{http.MethodPost, "/api/v1/sessions/cleanup", true},
		{http.MethodPut, "/api/v1/sessions/s1/interface-transition/t1/notice-acknowledgement", true},
		{http.MethodDelete, "/api/v1/task-preparations/token", true},
		{http.MethodPost, "/api/v1/agents/provider-keys/name/check", false},
		{http.MethodPost, "/api/v1/prs/1/merge", false},
		{http.MethodPost, "/api/v1/agents/accounts/api-keys", false},
		{http.MethodGet, "/api/v1/agents/accounts", false},
		{http.MethodPut, "/api/v1/agents/accounts/ac1/api-key", false},
		{http.MethodPut, "/api/v1/agents/accounts/ac1/api-key/extra", false},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			if got := s.allowedPathAndMethod(tc.method, tc.path); got != tc.want {
				t.Fatalf("allowedPathAndMethod = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReviewAttachmentAndSideChatRoutesProxyOnlyExactMethods(t *testing.T) {
	var got []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	cookie := login(t, srv)
	allowed := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/attachment-uploads"},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/side"},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/side/events"},
		{http.MethodGet, "/api/v1/sessions/s/conversation/side-chats/side/draft"},
		{http.MethodPatch, "/api/v1/sessions/s/conversation/side-chats/side/turns/turn"},
		{http.MethodPost, "/api/v1/sessions/s/reviews/switch"},
		{http.MethodPost, "/api/v1/sessions/s/reviews/kill"},
		{http.MethodPost, "/api/v1/sessions/s/reviews/comments/resolve"},
	}
	for _, tc := range allowed {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"sample":true}`))
		req.Host = "127.0.0.1:8080"
		if isUnsafeMethod(tc.method) {
			req.Header.Set("Origin", "http://127.0.0.1:8080")
		}
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		want := http.StatusAccepted
		if tc.method == http.MethodGet {
			want = http.StatusOK
		}
		if rr.Code != want {
			t.Errorf("%s %s: got %d body=%s want %d", tc.method, tc.path, rr.Code, rr.Body.String(), want)
		}
	}
	if len(got) != len(allowed) {
		t.Fatalf("forwarded %d requests, want %d: %v", len(got), len(allowed), got)
	}
	unauth := httptest.NewRequest(http.MethodPost, "/api/v1/attachment-uploads", strings.NewReader("bytes"))
	unauth.Host = "127.0.0.1:8080"
	unauth.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, unauth)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload got %d", rr.Code)
	}
	for _, path := range []string{"/api/v1/attachment-uploads/anything", "/api/v1/sessions/s/conversation/side-chats/side/events/extra", "/api/v1/sessions/s/reviews/kill-extra", "/api/v1/sessions/s/reviews/comments/resolve/extra"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Errorf("near route %s got %d, want 404", path, rr.Code)
		}
	}
	if len(got) != len(allowed) {
		t.Fatalf("denied routes reached daemon: %v", got)
	}
}

func TestReviewerSwitchRetainsWebAgentPolicy(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusAccepted) })
	cookie := login(t, srv)
	for _, harness := range []string{"pi", "codex", "opencode"} {
		allowed := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions/s/reviews/switch", `{"harness":"`+harness+`"}`)
		if allowed.Code != http.StatusAccepted {
			t.Fatalf("allowed reviewer switch for %s got %d: %s", harness, allowed.Code, allowed.Body.String())
		}
	}
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"canonical disallowed", `{"harness":"cursor"}`, http.StatusForbidden},
		{"case variant disallowed", `{"Harness":"cursor"}`, http.StatusForbidden},
		{"nested disallowed", `{"config":{"reviewers":[{"Harness":"cursor"}]}}`, http.StatusForbidden},
		{"conflicting canonical and alias", `{"harness":"codex","Harness":"cursor"}`, http.StatusBadRequest},
		{"duplicate key last value", `{"harness":"codex","harness":"cursor"}`, http.StatusBadRequest},
		{"duplicate key last value allowed", `{"harness":"cursor","harness":"codex"}`, http.StatusBadRequest},
		{"malformed JSON", `{"harness":`, http.StatusBadRequest},
	} {
		got := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions/fixture/reviews/switch", tc.body)
		if got.Code != tc.status {
			t.Errorf("%s: got %d body=%s, want %d", tc.name, got.Code, got.Body.String(), tc.status)
		}
	}
	tooLarge := &repeatByteReader{remaining: int64(maxAgentPolicyBody + 1), value: ' '}
	oversized := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/fixture/reviews/switch", nil)
	oversized.Body = io.NopCloser(tooLarge)
	oversized.ContentLength = int64(maxAgentPolicyBody + 1)
	oversized.Host = "127.0.0.1:8080"
	oversized.Header.Set("Origin", "http://127.0.0.1:8080")
	oversized.AddCookie(cookie)
	response := httptest.NewRecorder()
	srv.ServeHTTP(response, oversized)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized reviewer switch: got %d, want 413", response.Code)
	}
	if calls != 3 {
		t.Fatalf("expected only three allowed reviewer switches to reach daemon, got %d", calls)
	}
}

func TestLocalSettingsPatchFieldsAreNarrow(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		want       bool
	}{
		{"/api/v1/settings/session-interface", `{"defaultSessionMode":"chat"}`, true},
		{"/api/v1/settings/session-interface", `{"defaultSessionMode":"chat","cloudEnabled":true}`, false},
		{"/api/v1/settings/session-retention", `{"days":30}`, true},
		{"/api/v1/settings/session-retention", `{"days":30,"telemetry":true}`, false},
		{"/api/v1/settings/harness-defaults/codex", `{"disabledModels":[]}`, true},
		{"/api/v1/settings/harness-defaults/cursor", `{"disabledModels":[]}`, false},
		{"/api/v1/settings/session-interface", `{bad`, false},
	} {
		if got := validLocalSettingsPatch(tc.path, []byte(tc.body)); got != tc.want {
			t.Errorf("validLocalSettingsPatch(%s,%s)=%v want %v", tc.path, tc.body, got, tc.want)
		}
	}
}

func TestAgentPolicyBodyLimitAndJSONValidation(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusAccepted) })
	cookie := login(t, srv)
	validLarge := `{"agent":"pi","brief":"` + strings.Repeat("x", 1_100_000) + `"}`
	if rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", validLarge); rr.Code != http.StatusAccepted {
		t.Fatalf("1.1 MB valid body: expected 202, got %d: %s", rr.Code, rr.Body.String())
	}
	invalid := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", `{"agent":"pi"`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON: expected 400, got %d", invalid.Code)
	}
	// A 7 MiB file is inline at the renderer's existing 10 MiB threshold;
	// base64 expansion pushes even one attachment past the old 8 MiB BFF cap.
	sevenMiBBase64 := strings.Repeat("A", 4*(((7<<20)+2)/3))
	inline := `{"agent":"pi","attachments":[{"mimeType":"application/octet-stream","data":"` + sevenMiBBase64 + `"}]}`
	if rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions", inline); rr.Code != http.StatusAccepted {
		t.Fatalf("7 MiB inline attachment: expected 202, got %d: %s", rr.Code, rr.Body.String())
	}
	tenMiBBase64 := strings.Repeat("A", 4*(((10<<20)+2)/3))
	tenMiBInline := `{"agent":"pi","attachments":[{"mimeType":"application/octet-stream","data":"` + tenMiBBase64 + `"}]}`
	if rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/sessions", tenMiBInline); rr.Code != http.StatusAccepted {
		t.Fatalf("10 MiB inline attachment: expected 202, got %d: %s", rr.Code, rr.Body.String())
	}
	multiple := `{"agent":"pi","attachments":[{"data":"` + sevenMiBBase64 + `"},{"data":"` + sevenMiBBase64 + `"}]}`
	if rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", multiple); rr.Code != http.StatusAccepted {
		t.Fatalf("multiple inline attachments: expected 202, got %d: %s", rr.Code, rr.Body.String())
	}
	prefix, suffix := `{"agent":"pi","brief":"`, `"}`
	atLimit := prefix + strings.Repeat("x", maxAgentPolicyBody-len(prefix)-len(suffix)) + suffix
	if rr := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", atLimit); rr.Code != http.StatusAccepted {
		t.Fatalf("exact body limit: expected 202, got %d: %s", rr.Code, rr.Body.String())
	}
	tooLarge := prefix + strings.Repeat("x", maxAgentPolicyBody-len(prefix)-len(suffix)+1) + suffix
	oversized := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", tooLarge)
	if oversized.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized JSON: expected 413, got %d", oversized.Code)
	}
	deniedAgent := `{"agent":"cursor","brief":"` + strings.Repeat("x", 9<<20) + `"}`
	denied := doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/orchestrators/delegate", deniedAgent)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("large disallowed agent: expected 403, got %d", denied.Code)
	}
	if calls != 5 {
		t.Fatalf("only valid allowed bodies should reach daemon, got %d calls", calls)
	}
}

func TestSendPostProxySuccess(t *testing.T) {
	var body string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/send", bytes.NewReader([]byte(`{"message":"hello"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if body != `{"message":"hello"}` {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestSteerOrSendPostProxySuccess(t *testing.T) {
	var gotPath, body string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"outcome":"sent","duplicate":false}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer-or-send", bytes.NewReader([]byte(`{"text":"hello"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/conversation/steer-or-send" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
	if body != `{"text":"hello"}` {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestSteerPostProxySuccess(t *testing.T) {
	var gotPath, body string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"outcome":"steered"}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer", bytes.NewReader([]byte(`{"text":"guidance"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/conversation/steer" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
	if body != `{"text":"guidance"}` {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestSteerPostUnauthorized(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusAccepted)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer", bytes.NewReader([]byte(`{"text":"guidance"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called, got calls=%d", calls)
	}
}

func TestSteerPostBlockedByOrigin(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusAccepted)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer", bytes.NewReader([]byte(`{"text":"guidance"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called, got calls=%d", calls)
	}
}

func TestSteerUnknownPathRejected(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusAccepted)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer-extra", bytes.NewReader([]byte(`{"text":"guidance"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called, got calls=%d", calls)
	}
}

func TestSteerOrSendPostBlockedByOrigin(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusAccepted)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/steer-or-send", bytes.NewReader([]byte(`{"text":"hello"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called, got calls=%d", calls)
	}
}

func TestConversationMessagesPostProxySuccess(t *testing.T) {
	var gotPath, body string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"state":"accepted","turnId":"t1"}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/messages", bytes.NewReader([]byte(`{"text":"hello"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/conversation/messages" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
	if body != `{"text":"hello"}` {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestConversationApproveResolvePostProxySuccess(t *testing.T) {
	var gotPath string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/approvals/acp%3A1/resolve", bytes.NewReader([]byte(`{"decision":"approve"}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/conversation/approvals/acp:1/resolve" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
}

func TestChatViewPostProxySuccess(t *testing.T) {
	var gotPath string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/chat-view", bytes.NewReader([]byte(`{"active":true}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/chat-view" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
}

func TestWorkspacePathsGetProxySuccess(t *testing.T) {
	var gotPath string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"paths":[]}`))
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/abc/workspace/paths", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if gotPath != "/api/v1/sessions/abc/workspace/paths" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
}

func TestMuxWebSocketUpgradeProxySuccess(t *testing.T) {
	var gotPath, gotOrigin string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotOrigin = r.Header.Get("Origin")
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("upstream response writer does not support hijacking")
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			t.Fatalf("hijack upstream connection: %v", err)
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n")
		_ = rw.Flush()
	}))
	t.Cleanup(upstream.Close)

	s, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	parsedUpstream, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream URL: %v", err)
	}
	s.proxy = httputil.NewSingleHostReverseProxy(parsedUpstream)
	origDirector := s.proxy.Director
	s.proxy.Director = func(r *http.Request) {
		origDirector(r)
		r.Header.Del("Origin")
	}
	cookie := login(t, s)

	front := httptest.NewServer(s)
	t.Cleanup(front.Close)
	frontURL, err := url.Parse(front.URL)
	if err != nil {
		t.Fatalf("parse frontend URL: %v", err)
	}
	conn, err := net.Dial("tcp", frontURL.Host)
	if err != nil {
		t.Fatalf("dial frontend: %v", err)
	}
	defer conn.Close()
	_, _ = fmt.Fprintf(conn, "GET /mux HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nOrigin: http://%s\r\nCookie: %s=%s\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", frontURL.Host, frontURL.Host, cookie.Name, cookie.Value)
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read websocket response: %v", err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("expected 101, got %d", response.StatusCode)
	}
	if gotPath != "/mux" {
		t.Fatalf("unexpected upstream path: %q", gotPath)
	}
	if gotOrigin != "" {
		t.Fatalf("upstream should not receive browser Origin, got %q", gotOrigin)
	}
}

func TestMuxUpgradeRequiresAuthAndTrustedOrigin(t *testing.T) {
	var calls int
	s, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusSwitchingProtocols)
	})

	for _, tc := range []struct {
		name       string
		origin     string
		cookie     *http.Cookie
		wantStatus int
	}{
		{name: "unauthenticated", origin: "http://127.0.0.1:8080", wantStatus: http.StatusUnauthorized},
		{name: "untrusted origin", origin: "https://evil.example", cookie: login(t, s), wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/mux", nil)
			req.Host = "127.0.0.1:8080"
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Origin", tc.origin)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rr := httptest.NewRecorder()
			s.ServeHTTP(rr, req)
			if rr.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d", tc.wantStatus, rr.Code)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("upstream should not be called for rejected upgrades, got %d calls", calls)
	}
}

func TestMuxRejectsPlainHTTP(t *testing.T) {
	var calls int
	s, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, s)
	req := httptest.NewRequest(http.MethodGet, "/mux", nil)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
	if calls != 0 {
		t.Fatalf("plain mux request should not reach upstream, got %d calls", calls)
	}
}

func TestConversationRouteStillWhitelistedStrictly(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/abc/conversation/unknown-op", bytes.NewReader([]byte(`{}`)))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestMainConversationRetainedRoutesProxyOnlyExactMethods(t *testing.T) {
	var calls []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	cookie := login(t, srv)
	const session = "/api/v1/sessions/s1/conversation"
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, session + "/turns/t1/rollback", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/rollback", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/retry", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/edit", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/steer", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/cancel", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/queue", http.StatusOK},
		{http.MethodPost, session + "/turns/t1/queue/edit", http.StatusOK},
		{http.MethodPost, session + "/queue/reorder", http.StatusOK},
		{http.MethodPost, session + "/branches/b1/activate", http.StatusOK},
		{http.MethodGet, session + "/turns/t1/rollback/extra", http.StatusNotFound},
		{http.MethodDelete, session + "/turns/t1/rollback", http.StatusNotFound},
		{http.MethodPost, session + "/branches/../activate", http.StatusNotFound},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"text":"fixture"}`))
		if strings.Contains(tc.path, "/../") {
			req.URL.Path = tc.path
		}
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != tc.want {
			t.Errorf("%s %s status=%d, want %d", tc.method, tc.path, rr.Code, tc.want)
		}
	}
	if len(calls) != 10 {
		t.Fatalf("upstream calls=%v, want exactly 10 allowed calls", calls)
	}
}

func doAuthedJSON(t *testing.T, srv *Server, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	return rr
}

func TestWebAgentPolicyAllowsPiCodexAndOpenCodeWrites(t *testing.T) {
	var calls []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	cases := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/v1/projects", `{"path":"/tmp/demo","config":{"worker":{"agent":"pi"},"orchestrator":{"agent":"opencode"}}}`},
		{http.MethodPut, "/api/v1/projects/proj-1", `{"displayName":"demo","config":{"worker":{"agent":"pi"}}}`},
		{http.MethodPost, "/api/v1/orchestrators", `{"projectId":"proj-1"}`},
		{http.MethodPost, "/api/v1/orchestrators/delegate", `{"projectId":"proj-1","brief":"x","agent":"pi"}`},
		{http.MethodPost, "/api/v1/sessions/abc/provider-switch", `{"targetHarness":"opencode"}`},
		{http.MethodPost, "/api/v1/sessions/abc/provider-switch", `{"targetHarness":"codex"}`},
		{http.MethodPut, "/api/v1/projects/proj-1", `{"config":{"orchestrator":{"agent":"codex"}}}`},
		{http.MethodGet, "/api/v1/agents/codex/models", ""},
		{http.MethodPost, "/api/v1/agents/codex/models/refresh", ""},
		{http.MethodPost, "/api/v1/projects/initialize", `{"path":"/tmp/demo"}`},
	}
	for _, tc := range cases {
		rr := doAuthedJSON(t, srv, cookie, tc.method, tc.path, tc.body)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s: expected 200, got %d body=%s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("expected %d upstream calls, got %d %v", len(cases), len(calls), calls)
	}
}

func TestWebAgentPolicyRejectsDisallowedHarnesses(t *testing.T) {
	var calls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	})
	cookie := login(t, srv)
	cases := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/v1/projects", `{"path":"/tmp/demo","config":{"worker":{"agent":"claude-code"}}}`},
		{http.MethodPut, "/api/v1/projects/proj-1", `{"config":{"orchestrator":{"agent":"cursor"}}}`},
		{http.MethodPost, "/api/v1/orchestrators/delegate", `{"projectId":"proj-1","brief":"x","agent":"cursor"}`},
		{http.MethodPost, "/api/v1/sessions/abc/provider-switch", `{"targetHarness":"opencode-v2"}`},
		{http.MethodPut, "/api/v1/projects/proj-1", `{"config":{"reviewers":[{"harness":"claude-code"}]}}`},
	}
	for _, tc := range cases {
		rr := doAuthedJSON(t, srv, cookie, tc.method, tc.path, tc.body)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("%s %s: expected 403, got %d body=%s", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	if calls != 0 {
		t.Fatalf("disallowed agents must not reach AO, got %d calls", calls)
	}
}

func TestAgentsListIsFilteredToPiCodexAndOpenCode(t *testing.T) {
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"supported":[{"id":"claude-code","label":"Claude"},{"id":"pi","label":"Pi"},{"id":"opencode","label":"OpenCode"}],"installed":[{"id":"codex","label":"Codex"}],"authorized":[]}`))
	})
	cookie := login(t, srv)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	body := rr.Body.String()
	if strings.Contains(body, "claude-code") {
		t.Fatalf("filtered list leaked disallowed agents: %s", body)
	}
	if !strings.Contains(body, `"id":"pi"`) || !strings.Contains(body, `"id":"codex"`) || !strings.Contains(body, `"id":"opencode"`) {
		t.Fatalf("filtered list missing allowed agents: %s", body)
	}
}

func TestAgentCatalogEndpointsFilterAndKeepOrdinaryResources(t *testing.T) {
	var paths []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/agents/readiness":
			_, _ = w.Write([]byte(`{"agents":[{"id":"claude-code","label":"Claude"},{"id":"pi","label":"Pi"}]}`))
		case "/api/v1/agents/installers":
			_, _ = w.Write([]byte(`{"agents":[{"agentId":"codex"},{"agentId":"opencode"}]}`))
		case "/api/v1/agents/auth-plans":
			_, _ = w.Write([]byte(`{"plans":[{"agentId":"cursor"},{"agentId":"pi"}]}`))
		case "/api/v1/agents/install-jobs":
			_, _ = w.Write([]byte(`{"jobs":[{"target":"tmux"},{"target":"claude-code"},{"target":"pi"}]}`))
		case "/api/v1/settings":
			_, _ = w.Write([]byte(`{"ok":true,"hint":"claude-code"}`))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
	cookie := login(t, srv)
	get := func(path string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "127.0.0.1:8080"
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s status %d body=%s", path, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	if body := get("/api/v1/agents/readiness"); strings.Contains(body, "claude-code") || !strings.Contains(body, `"id":"pi"`) {
		t.Fatalf("readiness: %s", body)
	}
	if body := get("/api/v1/agents/installers"); !strings.Contains(body, "codex") || !strings.Contains(body, "opencode") {
		t.Fatalf("installers: %s", body)
	}
	if body := get("/api/v1/agents/auth-plans"); strings.Contains(body, "cursor") || !strings.Contains(body, `"agentId":"pi"`) {
		t.Fatalf("auth-plans: %s", body)
	}
	jobs := get("/api/v1/agents/install-jobs")
	if strings.Contains(jobs, "claude-code") || !strings.Contains(jobs, "tmux") || !strings.Contains(jobs, `"target":"pi"`) {
		t.Fatalf("install-jobs: %s", jobs)
	}
	settings := get("/api/v1/settings")
	if !strings.Contains(settings, "claude-code") {
		t.Fatalf("ordinary resource must not be rewritten: %s", settings)
	}
}

func TestDisallowedAgentModelsAndEnsureAreBlocked(t *testing.T) {
	var upstream []string
	var lastEnsure string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		upstream = append(upstream, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/v1/agents/readiness/ensure" {
			b, _ := io.ReadAll(r.Body)
			lastEnsure = string(b)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"agents":[{"id":"pi"},{"id":"claude-code"}]}`))
	})
	cookie := login(t, srv)

	rr := doAuthedJSON(t, srv, cookie, http.MethodGet, "/api/v1/agents/claude-code/models", "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("claude-code models: expected 404, got %d", rr.Code)
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodGet, "/api/v1/agents/claude-code/update-advisory", "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("claude-code update-advisory: expected 404, got %d", rr.Code)
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodGet, "/api/v1/agents/pi/models", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("pi models: expected 200, got %d", rr.Code)
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/agents/readiness/ensure", `{"purpose":"display","agentIds":["claude-code"]}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("ensure claude-code: expected 403, got %d", rr.Code)
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/agents/readiness/ensure", `{"purpose":"display"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("ensure rewrite: expected 200, got %d body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "claude-code") {
		t.Fatalf("ensure response leaked: %s", rr.Body.String())
	}
	if !strings.Contains(lastEnsure, "pi") || !strings.Contains(lastEnsure, "codex") || !strings.Contains(lastEnsure, "opencode") {
		t.Fatalf("ensure body not rewritten: %s", lastEnsure)
	}
	rr = doAuthedJSON(t, srv, cookie, http.MethodPost, "/api/v1/automations", `{"displayName":"x","kind":"worker","projectId":"p","prompt":"p","timezone":"UTC","harness":"cursor"}`)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("automation harness: expected 403, got %d", rr.Code)
	}
	for _, u := range upstream {
		if strings.Contains(u, "claude-code") || strings.Contains(u, "automations") {
			t.Fatalf("disallowed request reached upstream: %v", upstream)
		}
	}
}
