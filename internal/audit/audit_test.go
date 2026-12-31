package audit

import (
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestAuditFindings(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Projects: []snapshot.Project{
			{Path: "acme/templates", CIConfigPath: ".gitlab-ci.yml", DefaultBranch: "main"},
			{Path: "acme/app", CIConfigPath: ".gitlab-ci.yml", DefaultBranch: "main"},
		},
		Files: []snapshot.File{
			{Key: snapshot.FileKey("acme/templates", "main", ".gitlab-ci.yml"), ProjectPath: "acme/templates", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: snapshot.FileKey("acme/templates", "main", "templates/unused.yml"), ProjectPath: "acme/templates", Path: "templates/unused.yml", Ref: "main",
				Jobs: []snapshot.Job{{Name: ".never", Hidden: true}}},
			{Key: snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"), ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: snapshot.FileKey("acme/templates", "main", "templates/used.yml"), ProjectPath: "acme/templates", Path: "templates/used.yml", Ref: "main", Broken: true, Error: "boom"},
			{Key: snapshot.FileKey("acme/empty", "main", ".gitlab-ci.yml"), ProjectPath: "acme/empty", Path: ".gitlab-ci.yml", Ref: "main", NoCI: true, Error: "no CI config"},
			{Key: snapshot.FileKey("acme/secret", "main", ".gitlab-ci.yml"), ProjectPath: "acme/secret", Path: ".gitlab-ci.yml", Ref: "main", Forbidden: true, Error: "403"},
		},
		Edges: []snapshot.Edge{
			{ID: "1", Kind: "project", FromProject: "acme/app", FromPath: ".gitlab-ci.yml", FromKey: "a",
				ToProject: "acme/templates", ToPath: "templates/used.yml", ToRef: "main", Moving: true, RefKind: "branch"},
			{ID: "2", Kind: "project", FromProject: "acme/app", FromPath: ".gitlab-ci.yml", FromKey: "a",
				ToProject: "acme/templates", ToPath: "templates/used.yml", ToRef: "v1", Pinned: true, RefKind: "tag"},
			{ID: "3", Kind: "project", FromProject: "acme/app", FromPath: ".gitlab-ci.yml", FromKey: "a",
				Broken: true, Error: "missing", ToProject: "x", ToPath: "y.yml"},
			{ID: "4", Kind: "local", FromProject: "acme/app", FromPath: ".gitlab-ci.yml", FromKey: "a",
				ToPath: "missing/*.yml", Broken: true, Error: "local glob matched nothing: missing/*.yml",
				Extra: map[string]string{"empty_glob": "1"}},
		},
	}
	rep := Run(snap)
	if rep.Counts["total"] == 0 {
		t.Fatal("expected findings")
	}
	rules := map[string]bool{}
	for _, f := range rep.Findings {
		rules[f.Rule] = true
		if f.Rule == "broken-include" && f.Project == "acme/empty" {
			t.Fatal("NoCI must not be HIGH broken-include")
		}
		if f.Rule == "broken-include" && f.Project == "acme/secret" {
			t.Fatal("Forbidden must not be HIGH broken-include")
		}
		if f.Rule == "broken-include" && f.Message == "include could not be resolved" {
			t.Fatalf("message should name the include: %+v", f)
		}
	}
	for _, want := range []string{"unpinned-include", "broken-include", "unused-template-file", "version-spread", "unused-hidden-job", "no-ci", "no-access", "empty-glob"} {
		if !rules[want] {
			t.Fatalf("missing rule %s in %#v", want, rules)
		}
	}
	// NotScanned must not become HIGH broken-include.
	snap.Files = append(snap.Files, snapshot.File{
		Key:         snapshot.FileKey("acme/cut", "main", ".gitlab-ci.yml"),
		ProjectPath: "acme/cut", Path: ".gitlab-ci.yml", Ref: "main",
		NotScanned: true, Error: "not scanned: timeout",
	})
	rep2 := Run(snap)
	for _, f := range rep2.Findings {
		if f.Rule == "broken-include" && f.Project == "acme/cut" {
			t.Fatal("not_scanned must not be broken-include")
		}
	}
	// Unpinned findings are grouped (one row for same target@ref).
	unpinned := 0
	for _, f := range rep.Findings {
		if f.Rule == "unpinned-include" {
			unpinned++
			if !contains(f.Message, "consumer") {
				t.Fatalf("grouped message: %s", f.Message)
			}
		}
	}
	if unpinned != 1 {
		t.Fatalf("want 1 grouped unpinned, got %d", unpinned)
	}
	if !rep.FailOn("high") {
		t.Fatal("expected fail on high")
	}
	if rep.FailOn("critical") {
		t.Fatal("no critical")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || stringIndex(s, sub) >= 0)
}
func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestAuditIgnoresGitLabTemplatesAsUnpinned(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Edges: []snapshot.Edge{{
			ID: "1", Kind: "template", FromProject: "acme/app", FromPath: ".gitlab-ci.yml",
			ToProject: "gitlab-org/gitlab", ToPath: "lib/gitlab/ci/templates/Jobs/Code-Quality.gitlab-ci.yml",
			ToRef: "master", Moving: false, RefKind: "template",
			Extra: map[string]string{"template": "Jobs/Code-Quality.gitlab-ci.yml", "gitlab_template": "1"},
		}},
	}
	rep := Run(snap)
	for _, f := range rep.Findings {
		if f.Rule == "unpinned-include" {
			t.Fatalf("template should not be unpinned: %+v", f)
		}
	}
}

func TestAuditInvalidConfig(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Files: []snapshot.File{
			{
				Key:         snapshot.FileKey("acme/tpl", "main", "templates/bad.yml"),
				ProjectPath: "acme/tpl", Path: "templates/bad.yml", Ref: "main",
				InvalidConfig: true, Broken: true,
				Error: "CI YAML has 3 documents (GitLab allows at most 2: spec header + body)",
			},
		},
	}
	rep := Run(snap)
	var found bool
	for _, f := range rep.Findings {
		if f.Rule == "broken-include" && f.File == "templates/bad.yml" {
			t.Fatal("invalid_config must not also emit broken-include on the file")
		}
		if f.Rule == "invalid-config" && f.File == "templates/bad.yml" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected invalid-config finding; got %+v", rep.Findings)
	}
}

func TestAuditUnpinnedComponentVersionNotDuplicated(t *testing.T) {
	const name = "gitlab.example.com/acme/comp/sast"
	edge := func(id, from, version string) snapshot.Edge {
		return snapshot.Edge{ID: id, Kind: "component", FromProject: from, FromPath: ".gitlab-ci.yml",
			Component: name + "@" + version, Moving: true, RefKind: "branch"}
	}
	rep := Run(&snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Edges:   []snapshot.Edge{edge("1", "acme/app", "main"), edge("2", "acme/web", "main"), edge("3", "acme/api", "~latest")},
	})
	got := map[string]Finding{}
	for _, f := range rep.Findings {
		if f.Rule == "unpinned-include" {
			got[f.Ref] = f
		}
	}
	if len(got) != 2 {
		t.Fatalf("want one group per version, got %+v", got)
	}
	f := got["main"]
	if f.Project != name || f.Message != "2 consumers use sast on main" {
		t.Fatalf("%+v", f)
	}
	if want := name + " @ main (branch); e.g. acme/app, acme/web"; f.Evidence != want {
		t.Fatalf("evidence %q", f.Evidence)
	}
}
