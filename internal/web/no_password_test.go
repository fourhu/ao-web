package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNoPasswordConfig(t *testing.T) {
	t.Setenv("AO_WEB_LOGIN_TOKEN", "")
	t.Setenv("AO_WEB_PUBLIC_URL", "")
	t.Setenv("AO_WEB_LISTEN", "127.0.0.1:8080")
	for _, disabled := range []string{"", "0", "true", "yes"} {
		t.Setenv("AO_WEB_NO_PASSWORD", disabled)
		if _, err := LoadConfigFromEnv(); err == nil {
			t.Fatalf("AO_WEB_NO_PASSWORD=%q must still require a token", disabled)
		}
	}
	t.Setenv("AO_WEB_NO_PASSWORD", "1")
	for _, addr := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		t.Setenv("AO_WEB_LISTEN", addr)
		cfg, err := LoadConfigFromEnv()
		if err != nil || !cfg.NoPassword || cfg.LoginToken != "" {
			t.Fatalf("passwordless %q: %v", addr, err)
		}
		if addr == "localhost:8080" && cfg.ListenAddr != "127.0.0.1:8080" {
			t.Fatal("localhost should bind a literal loopback address")
		}
	}
	for _, addr := range []string{":8080", "0.0.0.0:8080", "[::]:8080", "192.168.1.5:8080", "example.org:8080", "localhost:bad"} {
		t.Setenv("AO_WEB_LISTEN", addr)
		if _, err := LoadConfigFromEnv(); err == nil {
			t.Fatalf("accepted listener %q", addr)
		}
	}
	t.Setenv("AO_WEB_LISTEN", "127.0.0.1:8080")
	t.Setenv("AO_WEB_PUBLIC_URL", "https://example.org")
	if _, err := LoadConfigFromEnv(); err == nil {
		t.Fatal("accepted public URL")
	}
}

func TestNoPasswordLocalRequests(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("browser credentials or origin leaked upstream")
		}
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"text":"hello"}` {
				t.Errorf("changed message: %q", body)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	cfg := Config{AOBaseURL: mustURL(t, upstream.URL), NoPassword: true, ListenAddr: "0.0.0.0:8080"}
	if _, err := NewServer(cfg); err == nil {
		t.Fatal("accepted passwordless public listener")
	}
	cfg.ListenAddr = "127.0.0.1:8080"
	s, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const local = "http://localhost:8080"
	const peer = "127.0.0.1:4567"
	const messages = "/api/v1/sessions/demo/conversation/messages"
	for _, tc := range []struct {
		method, path, remote, origin, site string
		want                               int
	}{
		{"GET", "/", peer, "", "none", 200},
		{"GET", "/auth/me", "[::1]:4567", "", "same-origin", 200},
		{"GET", "/login", peer, "", "", 303},
		{"GET", "/auth/login", peer, "", "", 303},
		{"POST", "/auth/login", peer, local, "", 404},
		{"POST", "/auth/logout", peer, local, "", 404},
		{"GET", "/api/v1/projects", peer, "", "", 204},
		{"GET", "/api/v1/events", peer, local, "same-origin", 204},
		{"POST", messages, peer, local, "same-origin", 204},
		{"POST", messages, peer, "", "", 403},
		{"POST", messages, peer, "null", "", 403},
		{"POST", messages, peer, "http://localhost:8081", "", 403},
		{"GET", "/mux", peer, "", "", 403},
		{"GET", "/mux", peer, local, "same-origin", 204},
		{"GET", "/api/v1/projects", peer, "https://example.org", "", 403},
		{"GET", "/api/v1/projects", peer, "", "same-site", 403},
		{"GET", "/api/v1/projects", peer, "", "cross-site", 403},
		{"GET", "/api/v1/projects", "192.0.2.1:4444", "", "", 403},
		{"GET", "/", "unknown", "", "", 403},
		{"GET", "/api/v1/unknown", peer, "", "", 404},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, local+tc.path, strings.NewReader(`{"text":"hello"}`))
			r.RemoteAddr = tc.remote
			r.Header.Set("X-Forwarded-For", "127.0.0.1")
			r.Header.Set("Cookie", "ao_web_session=stale")
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			r.Header.Set("Sec-Fetch-Site", tc.site)
			if tc.path == "/mux" {
				r.Header.Set("Connection", "Upgrade")
				r.Header.Set("Upgrade", "websocket")
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != tc.want || w.Header().Get("Set-Cookie") != "" {
				t.Fatalf("got status %d, want %d without a cookie", w.Code, tc.want)
			}
			if tc.path == "/" && w.Code == 200 && !strings.Contains(w.Body.String(), "ao-web-default-agent") {
				t.Fatal("expected renderer, not login form")
			}
			if tc.path == "/auth/me" && !strings.Contains(w.Body.String(), `"authenticated":true`) {
				t.Fatal("expected authenticated status")
			}
			if w.Code == 303 && w.Header().Get("Location") != "/" {
				t.Fatal("expected redirect to home")
			}
		})
	}
}
