package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSyncedWebRoutes(t *testing.T) {
	s := &Server{}
	for _, tc := range []struct {
		method, path string
		allowed      bool
	}{
		{"GET", "usage/report", true},
		{"GET", "usage/sessions", true},
		{"GET", "usage/sessions/memory", true},
		{"GET", "usage/memory/pressure", true},
		{"GET", "usage/prices", true},
		{"PUT", "usage/prices", true},
		{"POST", "usage/report/cloud", false},
		{"PUT", "usage/report", false},
		{"GET", "usage/prices/other", false},
		{"GET", "projects/p/follow-ups", true},
		{"POST", "projects/p/follow-ups/id/cancel", true},
		{"POST", "projects/p/routines/id/pause", true},
		{"POST", "projects/p/orchestrator/ensure-chat", true},
		{"PATCH", "projects/p/identity", true},
		{"GET", "projects/p/repos", true},
		{"PUT", "sessions/s/conversation/composer-draft", true},
		{"POST", "sessions/s/conversation/steer-or-send", true},
		{"POST", "sessions/s/conversation/turns/t/steer", true},
		{"POST", "sessions/s/conversation/queue", true},
		{"POST", "sessions/s/conversation/switch-and-continue", true},
		{"PATCH", "settings/orchestrator-mode", true},
		{"GET", "agents/pi/models/efforts", true},
		{"GET", "agents/not-supported/models/efforts", false},
		{"GET", "projects/p/follow-ups/id/cancel", false},
		{"POST", "projects/p/follow-ups//cancel", false},
		{"POST", "projects/p/follow-ups/../cancel", false},
		{"POST", "projects/p/follow-ups/id/cancel/more", false},
		{"DELETE", "projects/p/orchestrator/ensure-chat", false},
		{"POST", "settings/orchestrator-mode", false},
		{"PATCH", "settings/orchestrator-mode/other", false},
	} {
		if got := s.allowedPathAndMethod(tc.method, "/api/v1/"+tc.path); got != tc.allowed {
			t.Errorf("%s %s = %v", tc.method, tc.path, got)
		}
	}
}

func TestSyncedWritesRequireSameOriginAndValidPayload(t *testing.T) {
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer daemon.Close()
	const origin = "http://127.0.0.1:8090"
	s, err := NewServer(Config{AOBaseURL: mustURL(t, daemon.URL), NoPassword: true, ListenAddr: "127.0.0.1:8090"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, body, origin string
		want                       int
	}{
		{"PATCH", "settings/orchestrator-mode", `{"mode":"v2"}`, origin, 204},
		{"PATCH", "settings/orchestrator-mode", `{"mode":"v1"}`, "https://other.example", 403},
		{"PATCH", "settings/orchestrator-mode", `{"mode":"v3"}`, origin, 403},
		{"PATCH", "settings/orchestrator-mode", `{"mode":"v2","other":true}`, origin, 403},
		{"PATCH", "settings/orchestrator-notifications", `{"needsYou":false,"routines":true}`, origin, 204},
		{"PATCH", "settings/orchestrator-notifications", `{"routines":"on"}`, origin, 403},
		{"POST", "sessions/s/conversation/switch-and-continue", `{"targetHarness":"pi"}`, origin, 204},
		{"POST", "sessions/s/conversation/switch-and-continue", `{"targetHarness":"unknown"}`, origin, 403},
		{"PUT", "settings/standalone-default", `{"agent":"unknown"}`, origin, 403},
	} {
		r := httptest.NewRequest(tc.method, origin+"/api/v1/"+tc.path, strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:4567"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s = %d, want %d: %s", tc.path, tc.body, w.Code, tc.want, w.Body.String())
		}
	}
}
