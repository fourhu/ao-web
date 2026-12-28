//go:build race

package main

import (
	"os"
	"strings"
	"testing"
)

func TestReleaseMarker(t *testing.T) {
	data, err := os.ReadFile("testdata/release-marker.txt")
	if err != nil {
		t.Fatal(err)
	}
	if value := strings.TrimSpace(string(data)); value != "verified" {
		t.Fatalf("error: cmd/ao-web/testdata/release-marker.txt expected verified, got %q (update the fixture only)", value)
	}
}
