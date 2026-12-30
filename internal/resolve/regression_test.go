package resolve

import (
	"context"
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestCIConfigPathCrossProjectEdge(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/overlays", "main", "ci/operator.yml"): `
include:
  - local: steps.yml
`,
			snapshot.FileKey("acme/overlays", "main", "steps.yml"): "job:\n  script: [\"true\"]\n",
			snapshot.FileKey("acme/overlays", "HEAD", "ci/operator.yml"): `
include:
  - local: steps.yml
`,
			snapshot.FileKey("acme/overlays", "HEAD", "steps.yml"): "job:\n  script: [\"true\"]\n",
		},
		refs: map[string]string{"acme/overlays@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/overlays": "main"}})
	err := eng.ResolveProject(context.Background(), snapshot.Project{
		Path: "acme/consumer", DefaultBranch: "main",
		CIConfigPath: "ci/operator.yml@acme/overlays",
	})
	if err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var found bool
	for _, e := range snap.Edges {
		if e.Extra["via"] == "ci_config_path" {
			found = true
			if e.FromPath == "" || e.FromProject != "acme/consumer" {
				t.Fatalf("FromPath/FromProject missing: %+v", e)
			}
			if e.ToProject != "acme/overlays" || e.ToPath != "ci/operator.yml" {
				t.Fatalf("cross-project target wrong: %+v", e)
			}
		}
	}
	if !found {
		t.Fatalf("missing ci_config_path edge; edges=%+v", snap.Edges)
	}
}

func TestLeadingSlashLocalInclude(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: /ci/danger-review.yml
`,
			snapshot.FileKey("acme/app", "main", "ci/danger-review.yml"): "danger:\n  script: [\"true\"]\n",
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{
		Path: "acme/app", DefaultBranch: "main", CIConfigPath: ".gitlab-ci.yml",
	}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	for _, f := range snap.Files {
		if f.Broken {
			t.Fatalf("should not be broken after path normalize: %+v", f)
		}
		if strings.HasPrefix(f.Path, "/") {
			t.Fatalf("path not normalized: %q", f.Path)
		}
	}
	var ok bool
	for _, e := range snap.Edges {
		if e.ToPath == "ci/danger-review.yml" && e.FromPath == ".gitlab-ci.yml" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("expected local edge to ci/danger-review.yml: %+v", snap.Edges)
	}
}

func TestProjectAndTriggerFromPath(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - project: acme/templates
    file: /templates/base.yml
    ref: v1.0.0
child:
  trigger:
    include:
      - project: acme/templates
        file: templates/base.yml
        ref: main
`,
			snapshot.FileKey("acme/templates", "v1.0.0", "templates/base.yml"): ".base:\n  script: [\"true\"]\n",
			snapshot.FileKey("acme/templates", "main", "templates/base.yml"):   ".base:\n  script: [\"true\"]\n",
		},
		refs: map[string]string{
			"acme/templates@v1.0.0": "tag",
			"acme/templates@main":   "branch",
		},
	}
	eng := NewEngine(f, Options{})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{
		Path: "acme/app", DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var projectEdge, triggerEdge bool
	for _, e := range snap.Edges {
		if e.FromPath == "" {
			t.Fatalf("FromPath empty on %+v", e)
		}
		if e.Kind == "project" && e.ToPath == "templates/base.yml" {
			projectEdge = true
		}
		if e.Kind == "trigger" && e.ToPath == "templates/base.yml" {
			triggerEdge = true
			if e.ConsumerJob != "child" {
				t.Fatalf("consumer job: %+v", e)
			}
		}
	}
	if !projectEdge || !triggerEdge {
		t.Fatalf("project=%v trigger=%v edges=%+v", projectEdge, triggerEdge, snap.Edges)
	}
}

func TestEmptyGlobFinding(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: missing/*.yml
`,
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{})
	_ = eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"})
	snap := eng.Snapshot(nil, "test", "", "")
	var found bool
	for _, e := range snap.Edges {
		if e.Broken && e.Extra["empty_glob"] == "1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected empty_glob edge: %+v", snap.Edges)
	}
}

func TestNoCIVsBrokenVsForbidden(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{},
		refs:  map[string]string{},
	}
	// Override Fetch via wrapper
	w := &classifyingFetcher{mem: f}
	eng := NewEngine(w, Options{})
	_ = eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/empty", DefaultBranch: "main"})
	_ = eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/denied", DefaultBranch: "main"})
	snap := eng.Snapshot([]snapshot.Project{
		{Path: "acme/empty", DefaultBranch: "main"},
		{Path: "acme/denied", DefaultBranch: "main"},
	}, "test", "", "")
	var noCI, forbidden, broken int
	for _, file := range snap.Files {
		if file.NoCI {
			noCI++
		}
		if file.Forbidden {
			forbidden++
		}
		if file.Broken {
			broken++
		}
	}
	if noCI != 1 || forbidden != 1 || broken != 0 {
		t.Fatalf("noCI=%d forbidden=%d broken=%d files=%+v", noCI, forbidden, broken, snap.Files)
	}
}

type classifyingFetcher struct{ mem *memFetcher }

func (c *classifyingFetcher) Fetch(ctx context.Context, project, filePath, ref string) ([]byte, string, error) {
	if project == "acme/denied" {
		return nil, "", ErrForbidden("403")
	}
	return c.mem.Fetch(ctx, project, filePath, ref)
}
func (c *classifyingFetcher) ListGlob(ctx context.Context, project, ref, pattern string) ([]string, error) {
	return c.mem.ListGlob(ctx, project, ref, pattern)
}
func (c *classifyingFetcher) RefKind(ctx context.Context, project, ref string) (string, string, error) {
	return c.mem.RefKind(ctx, project, ref)
}

func TestTemplateOfflineNotBroken(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - template: Jobs/Code-Quality.gitlab-ci.yml
`,
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{RecordTemplatesOnly: true})
	_ = eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"})
	snap := eng.Snapshot(nil, "local", "", "")
	for _, file := range snap.Files {
		if strings.Contains(file.Path, "templates/") && file.Broken {
			t.Fatalf("template should not be broken locally: %+v", file)
		}
	}
	var edgeOK bool
	for _, e := range snap.Edges {
		if e.Kind == "template" && !e.Broken {
			edgeOK = true
		}
	}
	if !edgeOK {
		t.Fatalf("expected template edge: %+v", snap.Edges)
	}
}

func TestTemplateMissingOnInstanceNotBroken(t *testing.T) {
	// Self-managed: gitlab-org/gitlab is absent → fetch 404 must not become HIGH broken.
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - template: Jobs/Code-Quality.gitlab-ci.yml
`,
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{})
	_ = eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"})
	snap := eng.Snapshot(nil, "gitlab", "http://gitlab.example", "")
	for _, file := range snap.Files {
		if file.ProjectPath != "gitlab-org/gitlab" {
			continue
		}
		if file.Broken {
			t.Fatalf("built-in template must not be broken: %+v", file)
		}
		if !file.External {
			t.Fatalf("expected External placeholder: %+v", file)
		}
	}
}
