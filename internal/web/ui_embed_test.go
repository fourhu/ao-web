package web

import (
	"io/fs"
	"regexp"
	"testing"
)

var embeddedAssetRef = regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)

func TestEmbeddedOfficialRendererAssetsExist(t *testing.T) {
	pages := []string{"ui/index.html", "ui/artifact-snapshot.html"}
	for _, page := range pages {
		data, err := fs.ReadFile(uiFS, page)
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		if page == "ui/index.html" && extractCSPMeta(data) == "" {
			t.Fatalf("%s missing Content-Security-Policy meta", page)
		}
		matches := embeddedAssetRef.FindAllSubmatch(data, -1)
		if len(matches) == 0 {
			t.Fatalf("%s has no /assets/ references", page)
		}
		for _, m := range matches {
			name := "ui" + string(m[1])
			if _, err := fs.ReadFile(uiFS, name); err != nil {
				t.Errorf("%s references missing %s: %v", page, name, err)
			}
		}
	}
}
