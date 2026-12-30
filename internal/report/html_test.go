package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/lvnnew/ciroots/internal/audit"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

func TestWriteHTML(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version:  snapshot.SchemaVersion,
		Meta:     snapshot.Meta{Source: "test", CapturedAt: time.Now().UTC(), GroupPath: "acme"},
		Projects: []snapshot.Project{{Path: "acme/app"}},
		Files:    []snapshot.File{{Key: "acme/app@main:.gitlab-ci.yml", ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"}},
		Edges:    []snapshot.Edge{{ID: "e1", Kind: "local", FromKey: "acme/app@main:.gitlab-ci.yml", FromProject: "acme/app", ToPath: "x.yml"}},
	}
	data := Build(snap, audit.Run(snap))
	var buf bytes.Buffer
	if err := WriteHTML(&buf, data); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "CIROOTS") || !strings.Contains(out, "const DATA") {
		t.Fatalf("missing payload: %s", out[:min(200, len(out))])
	}
	if strings.Contains(out, "__CIROOTS_DATA__") {
		t.Fatal("placeholder not replaced")
	}
	if strings.Contains(out, "<script src=") {
		t.Fatal("external script not allowed")
	}
	// esc must be defined before hash routing (TDZ fix for #graph).
	idxEsc := strings.Index(out, "const esc")
	idxHash := strings.Index(out, "location.hash")
	if idxEsc < 0 || idxHash < 0 || idxEsc > idxHash {
		t.Fatalf("esc must be declared before location.hash use (esc=%d hash=%d)", idxEsc, idxHash)
	}
}
