package impact

import (
	"context"
	"strings"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestAnalyzeFiles(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Projects: []snapshot.Project{
			{Path: "acme/templates"},
			{Path: "acme/app"},
		},
		Files: []snapshot.File{
			{Key: snapshot.FileKey("acme/templates", "main", "t.yml"), ProjectPath: "acme/templates", Path: "t.yml", Ref: "main"},
			{Key: snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"), ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"},
		},
		Edges: []snapshot.Edge{
			{ID: "e1", FromKey: snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"),
				ToKey: snapshot.FileKey("acme/templates", "main", "t.yml"), Kind: "project",
				FromProject: "acme/app", FromPath: ".gitlab-ci.yml",
				ToProject: "acme/templates", ToPath: "t.yml", ToRef: "main", Moving: true, RefKind: "branch"},
		},
	}
	res, err := Analyze(context.Background(), snap, Options{
		Project:      "acme/templates",
		ChangedFiles: []string{"t.yml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Affected) != 1 || res.Moving != 1 {
		t.Fatalf("%+v", res)
	}
	md := Markdown(res)
	if !strings.Contains(md, "acme/app") {
		t.Fatal(md)
	}
	job := ExampleJob()
	if !strings.Contains(job, "ciroots impact") {
		t.Fatal(job)
	}
}

func TestAnalyzeDedupeKeepsRefs(t *testing.T) {
	appKey := snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml")
	webKey := snapshot.FileKey("acme/web", "main", ".gitlab-ci.yml")
	tplMain := snapshot.FileKey("acme/templates", "main", "t.yml")
	tplTag := snapshot.FileKey("acme/templates", "v1.2.0", "t.yml")
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Projects: []snapshot.Project{
			{Path: "acme/templates"}, {Path: "acme/app"}, {Path: "acme/web"},
		},
		Files: []snapshot.File{
			{Key: tplMain, ProjectPath: "acme/templates", Path: "t.yml", Ref: "main"},
			{Key: tplTag, ProjectPath: "acme/templates", Path: "t.yml", Ref: "v1.2.0"},
			{Key: appKey, ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: webKey, ProjectPath: "acme/web", Path: ".gitlab-ci.yml", Ref: "main"},
		},
		Edges: []snapshot.Edge{
			{ID: "e1", FromKey: appKey, ToKey: tplMain, Kind: "project",
				FromProject: "acme/app", FromPath: ".gitlab-ci.yml",
				ToProject: "acme/templates", ToPath: "t.yml", ToRef: "main", Moving: true, RefKind: "branch"},
			{ID: "e2", FromKey: appKey, ToKey: tplTag, Kind: "project",
				FromProject: "acme/app", FromPath: ".gitlab-ci.yml",
				ToProject: "acme/templates", ToPath: "t.yml", ToRef: "v1.2.0", Pinned: true, RefKind: "tag"},
			{ID: "e3", FromKey: webKey, ToKey: tplMain, Kind: "project",
				FromProject: "acme/web", FromPath: ".gitlab-ci.yml",
				ToProject: "acme/templates", ToPath: "t.yml", ToRef: "main", Moving: true, RefKind: "branch"},
		},
	}
	res, err := Analyze(context.Background(), snap, Options{
		Project: "acme/templates", ChangedFiles: []string{"t.yml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Affected) != 3 {
		t.Fatalf("want affected=3 got %d %+v", len(res.Affected), res.Affected)
	}
	if res.Moving != 2 || res.Pinned != 1 {
		t.Fatalf("want moving=2 pinned=1 got moving=%d pinned=%d", res.Moving, res.Pinned)
	}
	if res.Moving+res.Pinned != len(res.Affected) {
		t.Fatalf("counts must add up: moving+pinned=%d affected=%d", res.Moving+res.Pinned, len(res.Affected))
	}
}
