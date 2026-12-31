package resolve

import (
	"context"
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestExpandInputsWithFuncs(t *testing.T) {
	known := map[string]string{"CI_DEFAULT_BRANCH": "main", "CI_PROJECT_NAME": "api"}
	inputs := map[string]string{
		"leaf":   "templates/$CI_DEFAULT_BRANCH.yml",
		"name":   "Hello World!",
		"quoted": "a b|c",
		"long":   "abcdefghij",
	}

	r := ExpandInputsWith("$[[ inputs.leaf | expand_vars ]]", inputs, known)
	if r.Expanded != "templates/main.yml" {
		t.Fatalf("expand_vars: %q unresolved=%v", r.Expanded, r.Unresolved)
	}

	r = ExpandInputsWith("$[[ inputs.name | slugify ]]", inputs, known)
	if r.Expanded != "hello-world" {
		t.Fatalf("slugify: %q", r.Expanded)
	}

	r = ExpandInputsWith("$[[ inputs.quoted | posix_escape ]]", inputs, known)
	if !strings.Contains(r.Expanded, `\ `) || !strings.Contains(r.Expanded, `\|`) {
		t.Fatalf("posix_escape: %q", r.Expanded)
	}
	r = ExpandInputsWith("$[[ inputs.quoted | posix_quote ]]", inputs, known)
	if !strings.Contains(r.Expanded, `\ `) {
		t.Fatalf("posix_quote alias: %q", r.Expanded)
	}

	r = ExpandInputsWith("$[[ inputs.long | truncate(2, 4) ]]", inputs, known)
	if r.Expanded != "cdef" {
		t.Fatalf("truncate: %q", r.Expanded)
	}

	r = ExpandInputsWith("$[[ inputs.leaf | expand_vars | truncate(0, 10) ]]", inputs, known)
	if r.Expanded != "templates/" {
		t.Fatalf("chained: %q", r.Expanded)
	}

	r = ExpandInputsWith("$[[ inputs.leaf | no_such_fn ]]", inputs, known)
	if r.Expanded != inputs["leaf"] {
		t.Fatalf("unknown fn should leave value: %q", r.Expanded)
	}
	if len(r.UnknownFunctions) != 1 || r.UnknownFunctions[0] != "no_such_fn" {
		t.Fatalf("unknown=%v", r.UnknownFunctions)
	}
}

func TestEngine_WarnsUnknownInputFunc(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/wrapper.yml
    inputs:
      x: go-test
`,
			snapshot.FileKey("acme/app", "main", "templates/wrapper.yml"): `
include:
  - local: templates/$[[ inputs.x | mystery ]].yml
`,
			snapshot.FileKey("acme/app", "main", "templates/go-test.yml"): "job:\n  script: [true]\n",
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/app": "main"}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	found := false
	for _, w := range snap.Warnings {
		if strings.Contains(w, "mystery") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected warning for unknown function; warnings=%v", snap.Warnings)
	}
}

func TestEngine_InputsCacheKeyedByEffectiveInputs(t *testing.T) {
	entry := `
spec:
  inputs:
    which:
      default: other
---
include:
  - local: templates/$[[ inputs.which ]].yml
`
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/param-include.yml
  - local: templates/param-include.yml
    inputs:
      which: go-test
`,
			snapshot.FileKey("acme/app", "main", "templates/param-include.yml"): entry,
			snapshot.FileKey("acme/app", "main", "templates/go-test.yml"):       ".go:\n  script: [go test]\n",
			snapshot.FileKey("acme/app", "main", "templates/other.yml"):         ".other:\n  script: [echo]\n",
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/app": "main"}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var gotOther, gotGo bool
	for _, e := range snap.Edges {
		if e.FromPath != "templates/param-include.yml" {
			continue
		}
		switch e.ToPath {
		case "templates/other.yml":
			gotOther = true
		case "templates/go-test.yml":
			gotGo = true
		}
	}
	if !gotOther || !gotGo {
		t.Fatalf("want edges for both default and override; edges=%+v", snap.Edges)
	}
}

func TestParseCIYAML_TooManyDocuments(t *testing.T) {
	raw := "a: 1\n---\nb: 2\n---\ninclude:\n  - local: x.yml\n"
	p, err := ParseCIYAML([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !p.InvalidConfig {
		t.Fatal("expected InvalidConfig")
	}
	if len(p.Includes) != 0 {
		t.Fatalf("includes must be cleared: %+v", p.Includes)
	}
	if p.DocCount != 3 {
		t.Fatalf("DocCount=%d", p.DocCount)
	}
}

func TestEngine_InvalidConfigNoOutboundEdges(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: templates/too-many-docs.yml
`,
			snapshot.FileKey("acme/app", "main", "templates/too-many-docs.yml"): "a: 1\n---\nb: 2\n---\ninclude:\n  - local: templates/nested-child.yml\n",
			snapshot.FileKey("acme/app", "main", "templates/nested-child.yml"):  ".child:\n  script: [true]\n",
		},
		refs: map[string]string{"acme/app@main": "branch"},
	}
	eng := NewEngine(f, Options{DefaultBranches: map[string]string{"acme/app": "main"}})
	if err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"}); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	var invalidFile bool
	for _, file := range snap.Files {
		if file.Path == "templates/too-many-docs.yml" {
			if !file.InvalidConfig || !file.Broken {
				t.Fatalf("file flags: %+v", file)
			}
			invalidFile = true
		}
	}
	if !invalidFile {
		t.Fatal("expected invalid_config file recorded")
	}
	for _, e := range snap.Edges {
		if e.FromPath == "templates/too-many-docs.yml" {
			t.Fatalf("must not create outbound edges from invalid config: %+v", e)
		}
		if e.ToPath == "templates/nested-child.yml" && e.FromPath == "templates/too-many-docs.yml" {
			t.Fatal("nested child must not be reached via invalid config")
		}
	}
	var nestedReached bool
	for _, file := range snap.Files {
		if file.Path == "templates/nested-child.yml" {
			nestedReached = true
		}
	}
	if nestedReached {
		t.Fatal("nested-child must not be fetched via invalid multi-doc include")
	}
}
