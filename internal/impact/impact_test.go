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
