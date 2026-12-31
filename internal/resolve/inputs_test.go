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
