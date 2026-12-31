package impact

import (
	"context"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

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
	if body := NoteBody(res); !strings.HasPrefix(body, NoteMarker+"\n## ciroots impact") {
		t.Fatal(body)
	}
}

func TestExampleJob(t *testing.T) {
	// Default Version is a non-release (-dev); job must resolve releases/latest.
	job := ExampleJob()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(job), &doc); err != nil {
		t.Fatalf("invalid YAML: %v", err)
	}
	for _, key := range []string{".ciroots", "ciroots-snapshot", "ciroots-impact"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("missing %s", key)
		}
	}
	for _, want := range []string{
		"releases/latest",
		"uname -m",
		"sha256sum -c",
		"checksum mismatch",
		"download failed",
		"mkdir -p /usr/local/bin",
		"stage: test",
		"If this project defines a custom stages list",
		"expire_in: 30 days",
		"snapshot artifact missing/expired",
		"raw/snapshot.json?job=ciroots-snapshot",
		"-s snapshot.json",
		`--comment-mr "$CI_MERGE_REQUEST_IID"`,
		"api scope",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("example job lacks %q", want)
		}
	}
	for _, banned := range []string{"go install", "@latest", "CIROOTS_TOKEN: $CIROOTS_TOKEN", "glab", "--lint", "linux_amd64.tar.gz\" | tar", "stage: .pre", "stage: .post", `CIROOTS_VERSION: "0.1.0-dev"`} {
		if strings.Contains(job, banned) {
			t.Errorf("example job must not contain %q", banned)
		}
	}
	// Explicit pin still hardcodes the version.
	pinned := ExampleJobWithPin("0.1.1")
	if !strings.Contains(pinned, `CIROOTS_VERSION: "0.1.1"`) || strings.Contains(pinned, "releases/latest") {
		t.Fatal("pinned job must hardcode version and skip latest redirect")
	}
}

func TestAnalyzeDedupeKeepsRefsAndLocalCounts(t *testing.T) {
	appKey := snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml")
	webKey := snapshot.FileKey("acme/web", "main", ".gitlab-ci.yml")
	libKey := snapshot.FileKey("acme/lib", "v1.0.0", "ci/extra.yml")
	tplMain := snapshot.FileKey("acme/templates", "main", "t.yml")
	tplTag := snapshot.FileKey("acme/templates", "v1.2.0", "t.yml")
	tplLocal := snapshot.FileKey("acme/lib", "v1.0.0", "t.yml")
	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Projects: []snapshot.Project{
			{Path: "acme/templates"}, {Path: "acme/app"}, {Path: "acme/web"}, {Path: "acme/lib"},
		},
		Files: []snapshot.File{
			{Key: tplMain, ProjectPath: "acme/templates", Path: "t.yml", Ref: "main"},
			{Key: tplTag, ProjectPath: "acme/templates", Path: "t.yml", Ref: "v1.2.0"},
			{Key: tplLocal, ProjectPath: "acme/lib", Path: "t.yml", Ref: "v1.0.0"},
			{Key: appKey, ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: webKey, ProjectPath: "acme/web", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: libKey, ProjectPath: "acme/lib", Path: "ci/extra.yml", Ref: "v1.0.0"},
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
			// Local include of t.yml inside a tagged file — neither pinned nor moving.
			{ID: "e4", FromKey: libKey, ToKey: tplLocal, Kind: "local",
				FromProject: "acme/lib", FromPath: "ci/extra.yml",
				ToProject: "acme/lib", ToPath: "t.yml", ToRef: "v1.0.0", RefKind: "n/a"},
		},
	}
	res, err := Analyze(context.Background(), snap, Options{
		Project: "acme/templates", ChangedFiles: []string{"t.yml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// who-uses for acme/templates:t.yml finds project includes; local same-path under acme/lib
	// is a different project — use changed file lookup that matches path only via WhoUses.
	// For this test, also analyze lib project local.
	res2, err := Analyze(context.Background(), snap, Options{
		Project: "acme/lib", ChangedFiles: []string{"t.yml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Combine: 3 from templates project + 1 local from lib
	totalAffected := len(res.Affected) + len(res2.Affected)
	totalMoving := res.Moving + res2.Moving
	totalPinned := res.Pinned + res2.Pinned
	totalLocal := res.Local + res2.Local
	if totalAffected != 4 || totalMoving != 2 || totalPinned != 1 || totalLocal != 1 {
		t.Fatalf("want affected=4 moving=2 pinned=1 local=1; got a=%d m=%d p=%d l=%d res=%+v res2=%+v",
			totalAffected, totalMoving, totalPinned, totalLocal, res, res2)
	}
	if totalMoving+totalPinned+totalLocal != totalAffected {
		t.Fatal("counts must add up")
	}
	if pinLabel(false, false, "n/a", "local") != "local" {
		t.Fatal(pinLabel(false, false, "n/a", "local"))
	}
}
