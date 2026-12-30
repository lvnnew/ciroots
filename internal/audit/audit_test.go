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
	if !rep.FailOn("high") {
		t.Fatal("expected fail on high")
	}
	if rep.FailOn("critical") {
		t.Fatal("no critical")
	}
}
