package resolve

import (
	"context"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestExpandInputsInPaths(t *testing.T) {
	got, unresolved := ExpandPath(
		"templates/$[[ inputs.name ]].yml",
		map[string]string{},
		map[string]string{"name": "go-test"},
	)
	if got != "templates/go-test.yml" {
		t.Fatalf("got %q", got)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved=%v", unresolved)
	}

	got, unresolved = ExpandPath(
		"$[[ inputs.dir ]]/$CI_PROJECT_NAME.yml",
		map[string]string{"CI_PROJECT_NAME": "api"},
		map[string]string{"dir": "ci"},
	)
	if got != "ci/api.yml" {
		t.Fatalf("got %q", got)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved=%v", unresolved)
	}

	got, unresolved = ExpandInputs("x/$[[ inputs.missing ]]/y.yml", nil)
	if got != "x/$[[ inputs.missing ]]/y.yml" {
		t.Fatalf("should leave unresolved: %q", got)
	}
	if len(unresolved) != 1 || unresolved[0] != "inputs.missing" {
		t.Fatalf("unresolved=%v", unresolved)
	}
}

func TestEngine_InputsInIncludePaths(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/wrapper.yml
    inputs:
      child: templates/nested-child.yml
`,
			snapshot.FileKey("acme/app", "main", "templates/wrapper.yml"): `
include:
  - local: $[[ inputs.child ]]
`,
			snapshot.FileKey("acme/app", "main", "templates/nested-child.yml"): `
job:
  script: ["true"]
`,
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/app": "main"}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	found := false
	for _, file := range snap.Files {
		if file.Path == "templates/nested-child.yml" && !file.Broken {
			found = true
		}
	}
	if !found {
		var paths []string
		for _, file := range snap.Files {
			paths = append(paths, file.Path)
		}
		t.Fatalf("expected templates/nested-child.yml resolved via inputs; files=%v", paths)
	}
}

func TestParseCIYAML_MultiDocSpecAndBody(t *testing.T) {
	raw := `
spec:
  inputs:
    which:
      default: go-test
    unused:
      default: x
---
include:
  - local: templates/$[[ inputs.which ]].yml
.job:
  script: ["true"]
`
	p, err := ParseCIYAML([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasSpec {
		t.Fatal("expected HasSpec")
	}
	if len(p.InputKeys) < 2 {
		t.Fatalf("InputKeys=%v", p.InputKeys)
	}
	if p.InputDefaults["which"] != "go-test" {
		t.Fatalf("defaults=%v", p.InputDefaults)
	}
	if len(p.Includes) != 1 || p.Includes[0].Local != "templates/$[[ inputs.which ]].yml" {
		t.Fatalf("includes=%+v", p.Includes)
	}
	if len(p.Jobs) != 1 || p.Jobs[0].Name != ".job" {
		t.Fatalf("jobs=%+v", p.Jobs)
	}
}

func TestEngine_MultiDocSpecInputsExpand(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/inputs-entry.yml
    inputs:
      which: go-test
`,
			snapshot.FileKey("acme/app", "main", "templates/inputs-entry.yml"): `
spec:
  inputs:
    which:
      default: other
---
include:
  - local: templates/$[[ inputs.which ]].yml

.hidden-from-spec:
  script: ["echo header-only-would-miss-this"]
`,
			snapshot.FileKey("acme/app", "main", "templates/go-test.yml"): `
.go-test:
  script: ["go test"]
`,
			snapshot.FileKey("acme/app", "main", "templates/other.yml"): `
.other:
  script: ["echo"]
`,
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/app": "main"}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var gotGo, gotEntryHidden bool
	for _, file := range snap.Files {
		if file.Path == "templates/go-test.yml" && !file.Broken {
			gotGo = true
		}
		if file.Path == "templates/inputs-entry.yml" {
			for _, j := range file.Jobs {
				if j.Name == ".hidden-from-spec" {
					gotEntryHidden = true
				}
			}
		}
	}
	if !gotGo {
		t.Fatal("expected templates/go-test.yml via $[[ inputs.which ]] in multi-doc body")
	}
	if !gotEntryHidden {
		t.Fatal("expected jobs from body document after ---")
	}
	// Default alone (no caller inputs) should use spec default.
	f2 := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/b", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/inputs-entry.yml
`,
			snapshot.FileKey("acme/b", "main", "templates/inputs-entry.yml"): f.files[snapshot.FileKey("acme/app", "main", "templates/inputs-entry.yml")],
			snapshot.FileKey("acme/b", "main", "templates/other.yml"):        f.files[snapshot.FileKey("acme/app", "main", "templates/other.yml")],
			snapshot.FileKey("acme/b", "main", "templates/go-test.yml"):      f.files[snapshot.FileKey("acme/app", "main", "templates/go-test.yml")],
		},
		refs: map[string]string{"acme/b@main": "branch"},
	}
	eng2 := NewEngine(f2, Options{DefaultBranches: map[string]string{"acme/b": "main"}})
	if err := eng2.ResolveProject(context.Background(), snapshot.Project{Path: "acme/b", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap2 := eng2.Snapshot(nil, "test", "", "")
	foundOther := false
	for _, file := range snap2.Files {
		if file.Path == "templates/other.yml" && !file.Broken {
			foundOther = true
		}
	}
	if !foundOther {
		t.Fatal("expected templates/other.yml from spec default when caller omits inputs")
	}
}

func TestEngine_BrokenProjectIncludeMarksEdge(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - project: acme/templates
    file: missing.yml
    ref: main
`,
		},
		refs: map[string]string{
			"acme/app@main":       "branch",
			"acme/templates@main": "branch",
		},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{
		"acme/app":       "main",
		"acme/templates": "main",
	}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var brokenEdge bool
	for _, e := range snap.Edges {
		if e.Kind == "project" && e.ToPath == "missing.yml" && e.Broken && e.FromProject == "acme/app" {
			brokenEdge = true
		}
	}
	if !brokenEdge {
		t.Fatalf("expected broken edge on consumer; edges=%+v", snap.Edges)
	}
}
