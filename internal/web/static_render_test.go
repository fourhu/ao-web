package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStaticRenderProxy(t *testing.T) {
	const path = "/api/v1/sessions/s1/renders/r1"
	const original = `<!doctype html><html><head><meta http-equiv="refresh" content="0;url=http://127.0.0.1:9999/"><link rel="prefetch" href="http://127.0.0.1:9999/"><style>table{border:1px solid red}</style></head><body onload="fetch('/secret')"><script>parent.document.body.dataset.leaked=1</script><table><tr><td style="color: red">Visible cell</td></tr></table><img src="http://127.0.0.1:9999/a"><img src="data:image/png;base64,iVBORw0KGgo="><form action="/secret"><button>send</button></form><iframe src="/secret"></iframe><a href="/secret">link text</a></body></html>`
	var forwarded []string
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		forwarded = append(forwarded, r.URL.RequestURI())
		if r.URL.Query().Get("json") == "1" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"error":"unavailable"}`))
			return
		}
		if r.URL.Query().Get("error") == "1" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"missing"}`))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms")
		w.Header().Set("ETag", `"upstream"`)
		w.Header().Set("Refresh", "0;url=/secret")
		w.Header().Set("Link", "</secret>; rel=prefetch")
		w.Header().Set("Location", "/secret")
		_, _ = w.Write([]byte(original))
	})
	cookie := login(t, srv)
	request := func(target string, auth bool, etag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Host = "127.0.0.1:8080"
		if auth {
			req.AddCookie(cookie)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}
	if got := request(path, false, ""); got.Code != http.StatusUnauthorized || len(forwarded) != 0 {
		t.Fatalf("unauthorized render: status=%d forwarded=%v", got.Code, forwarded)
	}
	got := request(path, true, "")
	if got.Code != http.StatusOK || len(forwarded) != 1 {
		t.Fatalf("render status=%d forwarded=%v", got.Code, forwarded)
	}
	for _, want := range []string{"Visible cell", "border:1px solid red", "color: red", "data:image/png;base64,"} {
		if !strings.Contains(got.Body.String(), want) {
			t.Errorf("render missing %q", want)
		}
	}
	for _, forbidden := range []string{"<script", "onload", "<meta", "<link", "<iframe", "<form", "http://127.0.0.1:9999", "href=", "<button"} {
		if strings.Contains(got.Body.String(), forbidden) {
			t.Errorf("render retained unsafe content %q", forbidden)
		}
	}
	if got.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(got.Header().Get("Content-Security-Policy"), "sandbox; default-src 'none'") || len(got.Header().Values("Content-Security-Policy")) != 1 {
		t.Errorf("unsafe render headers: %v", got.Header())
	}
	if got.Header().Get("X-DNS-Prefetch-Control") != "off" || got.Header().Get("ETag") == `"upstream"` {
		t.Errorf("render cache/privacy headers: %v", got.Header())
	}
	for _, name := range []string{"Refresh", "Link", "Location"} {
		if got.Header().Get(name) != "" {
			t.Errorf("unsafe upstream %s header survived", name)
		}
	}
	etag := got.Header().Get("ETag")
	if next := request(path, true, etag); next.Code != http.StatusNotModified || next.Body.Len() != 0 || next.Header().Get("Content-Security-Policy") != staticRenderCSP {
		t.Fatalf("revalidation: status=%d body=%q", next.Code, next.Body.String())
	}
	if source := request(path+"?source=1", true, ""); source.Body.String() != original || source.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("source changed: status=%d", source.Code)
	}
	if wrong := request(path+"/extra", true, ""); wrong.Code != http.StatusNotFound || len(forwarded) != 3 {
		t.Fatalf("wrong path forwarded: status=%d forwarded=%v", wrong.Code, forwarded)
	}
	if check := request("/api/v1/sessions/s1/renders/check", true, ""); check.Code != http.StatusNotFound || len(forwarded) != 3 {
		t.Fatalf("desktop check forwarded: status=%d forwarded=%v", check.Code, forwarded)
	}
	wrongMethod := httptest.NewRequest(http.MethodPost, path, nil)
	wrongMethod.Host = "127.0.0.1:8080"
	wrongMethod.Header.Set("Origin", "http://127.0.0.1:8080")
	wrongMethod.AddCookie(cookie)
	wrongMethodResult := httptest.NewRecorder()
	srv.ServeHTTP(wrongMethodResult, wrongMethod)
	if wrongMethodResult.Code != http.StatusNotFound || len(forwarded) != 3 {
		t.Fatalf("wrong render method forwarded: status=%d forwarded=%v", wrongMethodResult.Code, forwarded)
	}
	if json := request(path+"?json=1", true, ""); json.Body.String() != `{"error":"unavailable"}` || json.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("non-HTML response lost default security headers: status=%d headers=%v", json.Code, json.Header())
	}
	if missing := request(path+"?error=1", true, ""); missing.Code != http.StatusNotFound || missing.Body.String() != `{"error":"missing"}` || missing.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("upstream error changed: status=%d headers=%v", missing.Code, missing.Header())
	}
	localhost := httptest.NewRequest(http.MethodGet, path, nil)
	localhost.Host = "localhost:8080"
	localhost.AddCookie(cookie)
	localResult := httptest.NewRecorder()
	srv.ServeHTTP(localResult, localhost)
	if localResult.Code != http.StatusOK || !strings.Contains(localResult.Body.String(), "Visible cell") {
		t.Fatalf("localhost render status=%d", localResult.Code)
	}
}

type countingRenderBody struct {
	reader io.Reader
	read   int
}

func (b *countingRenderBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.read += n
	return n, err
}

func (b *countingRenderBody) Close() error { return nil }

type renderTransportFunc func(*http.Request) (*http.Response, error)

func (fn renderTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestStaticRenderBoundsUpstreamRead(t *testing.T) {
	srv, _ := newTestServer(t, func(http.ResponseWriter, *http.Request) {})
	cookie := login(t, srv)
	body := &countingRenderBody{reader: &repeatByteReader{remaining: maxStaticRenderBytes + 4096, value: 'a'}}
	srv.proxy.Transport = renderTransportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: http.Header{"Content-Type": []string{"text/html"}}, Request: r}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/s1/renders/r1", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || body.read != maxStaticRenderBytes+1 {
		t.Fatalf("oversize status=%d read=%d want %d", rr.Code, body.read, maxStaticRenderBytes+1)
	}
	if rr.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("oversized response must keep the default frame denial")
	}
}

func TestStaticRenderRejectsUnrecognizedCompression(t *testing.T) {
	srv, _ := newTestServer(t, func(http.ResponseWriter, *http.Request) {})
	cookie := login(t, srv)
	srv.proxy.Transport = renderTransportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("encoded")), Header: http.Header{"Content-Type": []string{"text/html"}, "Content-Encoding": []string{"gzip"}}, Request: r}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/s1/renders/r1", nil)
	req.Host = "127.0.0.1:8080"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadGateway || rr.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("encoded upstream status=%d headers=%v", rr.Code, rr.Header())
	}
}

func TestStaticRenderConfiguredPublicHost(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<table><tr><td>public edge</td></tr></table>"))
	}))
	defer upstream.Close()
	srv, err := NewServer(Config{
		AOBaseURL: mustURL(t, upstream.URL), PublicURL: mustURL(t, "https://web.example.test"),
		LoginToken: "test-token", SessionSecret: []byte("0123456789abcdef0123456789abcdef"), SessionTTL: 2 * time.Hour, CookieName: "ao_web_session", CookieSecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cookie := login(t, srv)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/s1/renders/r1", nil)
	req.Host = "web.example.test"
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "public edge") || rr.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("public render status=%d headers=%v", rr.Code, rr.Header())
	}
}

func TestStaticRenderInChromium(t *testing.T) {
	if os.Getenv("AO_WEB_BROWSER_TEST") != "1" {
		t.Skip("set AO_WEB_BROWSER_TEST=1 to run the local Chromium fixture")
	}
	const page = `<!doctype html><style>td{color:rgb(12, 34, 56)}</style><meta http-equiv="refresh" content="0;url=http://127.0.0.1:9999/escape"><link rel="dns-prefetch" href="//external.invalid"><script>parent.document.body.dataset.leaked=1;fetch('/secret')</script><table><tr><td>Visible cell</td></tr></table><img src="http://127.0.0.1:9999/image"><form action="/secret"><button>submit</button></form><iframe src="/secret"></iframe>`
	var secretCalls int
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/sessions/s1/renders/r1" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Refresh", "0;url=/secret")
			w.Header().Set("Link", "</secret>; rel=prefetch")
			_, _ = w.Write([]byte(page))
			return
		}
		secretCalls++
		http.NotFound(w, r)
	})
	front := httptest.NewServer(srv)
	defer front.Close()
	script := filepath.Join("..", "..", "scripts", "static-render-browser-fixture.cjs")
	cmd := exec.Command("node", script, front.URL)
	cmd.Env = append(os.Environ(), "AO_WEB_BROWSER_FIXTURE_TOKEN=test-token")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Chromium render fixture: %v\n%s", err, output)
	}
	if secretCalls != 0 {
		t.Fatalf("render attempted %d blocked local requests", secretCalls)
	}
}
