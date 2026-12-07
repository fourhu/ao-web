package web

import "testing"

func TestExtractCSPMetaUnescapesOfficialRendererPolicy(t *testing.T) {
	input := []byte(`<meta http-equiv="Content-Security-Policy" content="default-src &#39;self&#39;; script-src &#39;self&#39; &#39;wasm-unsafe-eval&#39;; connect-src &#39;self&#39; ws://127.0.0.1:*">`)
	got := extractCSPMeta(input)
	want := "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self' ws://127.0.0.1:*"
	if got != want {
		t.Fatalf("CSP=%q, want %q", got, want)
	}
}

func TestExtractCSPMetaMissing(t *testing.T) {
	if got := extractCSPMeta([]byte(`<html><head></head></html>`)); got != "" {
		t.Fatalf("CSP=%q, want empty", got)
	}
}
