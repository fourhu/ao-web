package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLoadConfigFromEnvRequiresLoginToken(t *testing.T) {
	t.Setenv("AO_WEB_NO_PASSWORD", "")
	t.Setenv("AO_WEB_LOGIN_TOKEN", "")
	t.Setenv("AO_WEB_AO_URL", "http://127.0.0.1:3001")
	if _, err := LoadConfigFromEnv(); err == nil {
		t.Fatal("AO_WEB_LOGIN_TOKEN missing must fail")
	}
}

func TestLoadConfigFromEnvAcceptsToken(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	t.Setenv("AO_WEB_AO_URL", "http://127.0.0.1:3001")
	t.Setenv("AO_WEB_SESSION_SECRET", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("s"), 32)))
	cfg, err := LoadConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LoginToken != "unit-test-login" {
		t.Fatalf("token: %q", cfg.LoginToken)
	}
}

func TestLoadConfigDefaultAgent(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	for _, tc := range []struct {
		web, ao, want string
	}{
		{"", "", "pi"},
		{"", "opencode", "opencode"},
		{"codex", "pi", "codex"},
		{"cursor", "", ""},
	} {
		t.Setenv("AO_WEB_DEFAULT_AGENT", tc.web)
		t.Setenv("AO_AGENT", tc.ao)
		cfg, err := LoadConfigFromEnv()
		if tc.want == "" {
			if err == nil {
				t.Fatal("unsupported default agent must fail")
			}
		} else if err != nil || cfg.DefaultAgent != tc.want {
			t.Fatalf("default agent: got %q, err=%v, want %q", cfg.DefaultAgent, err, tc.want)
		}
	}
}

func TestLoadConfigCodexApprovalMode(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	for _, mode := range []string{"", "auto", "accept-edits", "default", "unsupported"} {
		t.Setenv("AO_WEB_CODEX_APPROVAL_MODE", mode)
		cfg, err := LoadConfigFromEnv()
		if mode == "unsupported" {
			if err == nil {
				t.Fatal("invalid approval mode must fail")
			}
		} else if err != nil || cfg.CodexApprovalMode != mode {
			t.Fatalf("approval mode: got %q, err=%v, want %q", cfg.CodexApprovalMode, err, mode)
		}
	}
}

func TestLoadConfigOrchestratorDefaults(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	t.Setenv("AO_WEB_DEFAULT_AGENT", "pi")
	t.Setenv("AO_WEB_ORCHESTRATOR_MODEL", "gpt-5.4")
	t.Setenv("AO_WEB_ORCHESTRATOR_EFFORT", "high")
	t.Setenv("AO_WEB_ORCHESTRATOR_AGENT", "codex")
	cfg, err := LoadConfigFromEnv()
	if err != nil || cfg.DefaultOrchestrator != (RoleDefaults{Agent: "codex", Model: "gpt-5.4", Effort: "high"}) {
		t.Fatalf("unexpected config %+v, err %v", cfg.DefaultOrchestrator, err)
	}
	t.Setenv("AO_WEB_ORCHESTRATOR_AGENT", "")
	cfg, err = LoadConfigFromEnv()
	if err != nil || cfg.DefaultOrchestrator.Agent != "pi" {
		t.Fatalf("orchestrator should inherit default agent: %+v, err %v", cfg.DefaultOrchestrator, err)
	}
	t.Setenv("AO_WEB_ORCHESTRATOR_AGENT", "cursor")
	if _, err = LoadConfigFromEnv(); err == nil {
		t.Fatal("unsupported orchestrator should be rejected")
	}
}

func TestLoadConfigWorkerAndReviewerDefaults(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	t.Setenv("AO_WEB_DEFAULT_AGENT", "codex")
	t.Setenv("AO_WEB_WORKER_AGENT", "pi")
	t.Setenv("AO_WEB_WORKER_MODEL", "worker-model")
	t.Setenv("AO_WEB_WORKER_EFFORT", "medium")
	t.Setenv("AO_WEB_REVIEWER_AGENT", "")
	t.Setenv("AO_WEB_REVIEWER_MODEL", "review-model")
	t.Setenv("AO_WEB_REVIEWER_EFFORT", "high")
	cfg, err := LoadConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultWorker != (RoleDefaults{Agent: "pi", Model: "worker-model", Effort: "medium"}) ||
		cfg.DefaultReviewer != (RoleDefaults{Agent: "codex", Model: "review-model", Effort: "high"}) {
		t.Fatalf("unexpected role defaults: worker=%+v reviewer=%+v", cfg.DefaultWorker, cfg.DefaultReviewer)
	}
	t.Setenv("AO_WEB_REVIEWER_AGENT", "cursor")
	if _, err = LoadConfigFromEnv(); err == nil {
		t.Fatal("unsupported reviewer agent must be rejected")
	}
}

func TestLoadConfigOrchestratorRules(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "unit-test-login")
	t.Setenv("AO_WEB_ORCHESTRATOR_RULES", " 优先采用最简单的实现。\n确保充分测试。 ")
	cfg, err := LoadConfigFromEnv()
	if err != nil || cfg.DefaultOrchestratorRules != "优先采用最简单的实现。\n确保充分测试。" {
		t.Fatalf("orchestrator rules: got %q, err %v", cfg.DefaultOrchestratorRules, err)
	}
}

func TestLoginRejectsOldTokenAfterRotation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	secret := bytes.Repeat([]byte("a"), 32)
	oldSrv, err := NewServer(Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "old-token",
		SessionSecret: secret,
		SessionTTL:    time.Hour,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := loginWithToken(t, oldSrv, "old-token"); code != http.StatusOK {
		t.Fatalf("old token login: %d", code)
	}
	if code := loginWithToken(t, oldSrv, "new-token"); code != http.StatusUnauthorized {
		t.Fatalf("new token against old server: %d", code)
	}
	newSrv, err := NewServer(Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "new-token",
		SessionSecret: secret,
		SessionTTL:    time.Hour,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := loginWithToken(t, newSrv, "old-token"); code != http.StatusUnauthorized {
		t.Fatalf("old token after rotation: %d", code)
	}
	if code := loginWithToken(t, newSrv, "new-token"); code != http.StatusOK {
		t.Fatalf("new token login: %d", code)
	}
}

func TestSessionCookieValidAfterRestartWithSameSecret(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	secret := bytes.Repeat([]byte("b"), 32)
	cfg := Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "test-token",
		SessionSecret: secret,
		SessionTTL:    time.Hour,
		CookieName:    "ao_web_session",
	}
	s1, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cookie := login(t, s1)
	s2, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if code := authedSettingsStatus(t, s2, cookie); code != http.StatusOK {
		t.Fatalf("same secret restart: %d", code)
	}
}

func TestSessionCookieRejectedAfterSecretRotation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	s1, err := NewServer(Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "test-token",
		SessionSecret: bytes.Repeat([]byte("c"), 32),
		SessionTTL:    time.Hour,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	cookie := login(t, s1)
	s2, err := NewServer(Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "test-token",
		SessionSecret: bytes.Repeat([]byte("d"), 32),
		SessionTTL:    time.Hour,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := authedSettingsStatus(t, s2, cookie); code != http.StatusUnauthorized {
		t.Fatalf("rotated secret: expected 401, got %d", code)
	}
}

func TestSessionCookieExpiresWithTTL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	s, err := NewServer(Config{
		AOBaseURL:     mustURL(t, upstream.URL),
		LoginToken:    "test-token",
		SessionSecret: bytes.Repeat([]byte("e"), 32),
		SessionTTL:    40 * time.Millisecond,
		CookieName:    "ao_web_session",
	})
	if err != nil {
		t.Fatal(err)
	}
	cookie := login(t, s)
	time.Sleep(80 * time.Millisecond)
	if code := authedSettingsStatus(t, s, cookie); code != http.StatusUnauthorized {
		t.Fatalf("expired cookie: expected 401, got %d", code)
	}
}

func loginWithToken(t *testing.T, srv *Server, token string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": token})
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	return rr.Code
}

func authedSettingsStatus(t *testing.T, srv *Server, cookie *http.Cookie) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	return rr.Code
}
