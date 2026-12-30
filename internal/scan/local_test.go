package scan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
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

func TestScanLocalNoGitCustomCIAndTemplate(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "acme", "nogit")
	if err := os.MkdirAll(filepath.Join(app, "ci"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Custom CI path without .git
	if err := os.WriteFile(filepath.Join(app, "ci", ".gitlab-ci.yml"), []byte(`
include:
  - template: Jobs/Code-Quality.gitlab-ci.yml
  - local: missing/*.yml
job:
  script: ["true"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := Run(context.Background(), Options{LocalDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Meta.ProjectN < 1 {
		t.Fatal("expected project without .git")
	}
	var sawTemplate, sawEmptyGlob, sawBrokenTemplate bool
	for _, e := range snap.Edges {
		if e.Kind == "template" {
			sawTemplate = true
			if e.Broken {
				sawBrokenTemplate = true
			}
		}
		if e.Extra["empty_glob"] == "1" {
			sawEmptyGlob = true
		}
	}
	if !sawTemplate {
		t.Fatal("expected template edge")
	}
	if sawBrokenTemplate {
		t.Fatal("template must not be reported broken locally")
	}
	if !sawEmptyGlob {
		t.Fatal("empty glob should be a finding edge")
	}
}

func TestScanLocalGitRefs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	app := filepath.Join(root, "acme", "tagged")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", app}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init")
	run("checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(app, ".gitlab-ci.yml"), []byte("include:\n  - local: a.yml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "a.yml"), []byte("job:\n  script: [\"true\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	run("tag", "v1.2.3")

	snap, err := Run(context.Background(), Options{LocalDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Meta.ProjectN < 1 {
		t.Fatal("expected project")
	}
}

func TestScanTimeoutPartial(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "acme", "app")
	_ = os.MkdirAll(filepath.Join(app, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(app, ".gitlab-ci.yml"), []byte("job:\n  script: [\"true\"]\n"), 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	snap, err := Run(ctx, Options{LocalDir: root, Timeout: time.Nanosecond})
	if err != nil {
		// timeout may surface as error or partial snap depending on timing
		return
	}
	if snap != nil && snap.Meta.Partial {
		if snap.Meta.PartialReason == "" {
			t.Fatal("partial reason empty")
		}
	}
}
