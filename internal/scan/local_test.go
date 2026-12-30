package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestScanLocal(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "acme", "app")
	if err := os.MkdirAll(filepath.Join(app, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ci := []byte(`
include:
  - local: ci/extra.yml
job:
  script: ["true"]
`)
	if err := os.WriteFile(filepath.Join(app, ".gitlab-ci.yml"), ci, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(app, "ci"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "ci", "extra.yml"), []byte(".x:\n  script: [\"true\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	snap, err := Run(context.Background(), Options{LocalDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Meta.ProjectN < 1 || snap.Meta.EdgeN < 1 {
		t.Fatalf("meta=%+v files=%d edges=%d", snap.Meta, len(snap.Files), len(snap.Edges))
	}
}
