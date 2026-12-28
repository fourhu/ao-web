package web

import (
	"os"
	"strings"
	"testing"
)

func TestDispatchStatus(t *testing.T) {
	data, err := os.ReadFile("testdata/dispatch-status.txt")
	if err != nil {
		t.Fatal(err)
	}
	if value := strings.TrimSpace(string(data)); value != "ready" {
		t.Fatalf("error: internal/web/testdata/dispatch-status.txt expected ready, got %q (update the fixture only)", value)
	}
}
