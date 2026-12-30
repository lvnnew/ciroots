package resolve

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

type memFetcher struct {
	files map[string]string // project@ref:path -> content
	refs  map[string]string // project@ref -> kind
}

func (m *memFetcher) key(project, path, ref string) string {
	return snapshot.FileKey(project, ref, path)
}

func (m *memFetcher) Fetch(_ context.Context, project, filePath, ref string) ([]byte, string, error) {
	filePath = NormalizeRepoPath(filePath)
	k := m.key(project, filePath, ref)
	c, ok := m.files[k]
	if !ok {
		// try HEAD alias
		k2 := m.key(project, filePath, "HEAD")
		c, ok = m.files[k2]
		if !ok {
			return nil, "", ErrNotFound(fmt.Sprintf("404 %s", k))
		}
	}
	return []byte(c), "sha", nil
}

func (m *memFetcher) ListGlob(_ context.Context, project, ref, pattern string) ([]string, error) {
	prefix := project + "@" + ref + ":"
	var paths []string
	for k := range m.files {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		p := strings.TrimPrefix(k, prefix)
		paths = append(paths, GlobMatch(pattern, []string{p})...)
	}
	return paths, nil
}

func (m *memFetcher) RefKind(_ context.Context, project, ref string) (string, string, error) {
	if k, ok := m.refs[project+"@"+ref]; ok {
		return k, "", nil
	}
	if looksSHA(ref) {
		return "sha", ref, nil
	}
	if strings.HasPrefix(ref, "v") {
		return "tag", "", nil
	}
	return "branch", "", nil
}

func TestEngine_ResolveIncludesCycleAndKinds(t *testing.T) {
	f := &memFetcher{
		files: map[string]string{
			snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"): `
include:
  - local: ci/a.yml
  - project: acme/templates
    file: base.yml
    ref: v1.0.0
  - remote: https://example.com/r.yml
  - component: gitlab.com/acme/comp/x@v2
`,
			snapshot.FileKey("acme/app", "main", "ci/a.yml"): `
include:
  - local: ci/b.yml
.hidden:
  script: ["true"]
job:
  extends: .hidden
`,
			snapshot.FileKey("acme/app", "main", "ci/b.yml"): `
include:
  - local: ci/a.yml
`,
			snapshot.FileKey("acme/templates", "v1.0.0", "base.yml"): `
.base:
  image: alpine
`,
		},
		refs: map[string]string{
			"acme/templates@v1.0.0": "tag",
			"acme/app@main":         "branch",
		},
	}
	eng := NewEngine(f, Options{})
	err := eng.ResolveProject(context.Background(), snapshot.Project{
		Path: "acme/app", DefaultBranch: "main", CIConfigPath: ".gitlab-ci.yml",
	})
	if err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot([]snapshot.Project{{Path: "acme/app"}}, "test", "", "")
	if len(snap.Files) < 3 {
		t.Fatalf("files=%d", len(snap.Files))
	}
	var hasRemote, hasComponent, hasPinned, hasCycleWarn bool
	for _, e := range snap.Edges {
		if e.Kind == "remote" {
			hasRemote = true
		}
		if e.Kind == "component" {
			hasComponent = true
		}
		if e.Pinned {
			hasPinned = true
		}
	}
	for _, w := range snap.Warnings {
		if strings.Contains(w, "cycle") {
			hasCycleWarn = true
		}
	}
	if !hasRemote || !hasComponent || !hasPinned {
		t.Fatalf("edges incomplete remote=%v component=%v pinned=%v edges=%+v", hasRemote, hasComponent, hasPinned, snap.Edges)
	}
	if !hasCycleWarn {
		// Cycle a→b→a should be reported while a is still being resolved.
		t.Fatalf("expected cycle warning, warnings=%v files=%v", snap.Warnings, len(snap.Files))
	}
}

func TestGlobMatch(t *testing.T) {
	got := GlobMatch("ci/*.yml", []string{"ci/a.yml", "ci/b.yaml", "other.yml"})
	if len(got) != 1 || got[0] != "ci/a.yml" {
		t.Fatalf("%v", got)
	}
}
