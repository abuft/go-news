package web

import (
	"io/fs"
	"strings"
	"testing"
)

func TestFSContainsUI(t *testing.T) {
	ui := FS()

	for _, name := range []string{
		"index.html",
		"css/styles.css",
		"css/docs.css",
		"js/app.js",
		"js/docs.js",
		"docs/index.html",
	} {
		info, err := fs.Stat(ui, name)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.IsDir() {
			t.Errorf("%s is a directory, want a file", name)
		}
	}
}

func TestIndexReferencesAssets(t *testing.T) {
	index, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}

	for _, ref := range []string{
		`href="css/styles.css"`,
		`src="js/app.js"`,
		`href="docs/"`,
		`href="openapi.json"`,
		`href="openapi.yaml"`,
	} {
		if !strings.Contains(string(index), ref) {
			t.Errorf("index.html does not reference %s", ref)
		}
	}
}

func TestIndexOffersSummaryEndpoint(t *testing.T) {
	index, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}

	if !strings.Contains(string(index), `value="/summary"`) {
		t.Error("index.html does not offer the /summary endpoint")
	}
}

func TestDocsPageReferencesAssets(t *testing.T) {
	index, err := fs.ReadFile(FS(), "docs/index.html")
	if err != nil {
		t.Fatalf("read docs/index.html: %v", err)
	}

	for _, ref := range []string{
		`href="../css/styles.css"`,
		`href="../css/docs.css"`,
		`src="../js/docs.js"`,
		`href="../"`,
		`href="../openapi.json"`,
		`href="../openapi.yaml"`,
	} {
		if !strings.Contains(string(index), ref) {
			t.Errorf("docs/index.html does not reference %s", ref)
		}
	}
}
