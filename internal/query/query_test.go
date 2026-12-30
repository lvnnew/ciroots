package query

import (
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

func sampleSnap() *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Projects: []snapshot.Project{
			{Path: "acme/templates"},
			{Path: "acme/app"},
			{Path: "acme/web"},
		},
		Files: []snapshot.File{
			{Key: snapshot.FileKey("acme/templates", "main", "t.yml"), ProjectPath: "acme/templates", Path: "t.yml", Ref: "main",
				Jobs: []snapshot.Job{{Name: ".base", Hidden: true}, {Name: "test", Extends: []string{".base"}}}},
			{Key: snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"), ProjectPath: "acme/app", Path: ".gitlab-ci.yml", Ref: "main"},
			{Key: snapshot.FileKey("acme/web", "main", ".gitlab-ci.yml"), ProjectPath: "acme/web", Path: ".gitlab-ci.yml", Ref: "main"},
		},
		Edges: []snapshot.Edge{
			{ID: "e1", FromKey: snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml"), ToKey: snapshot.FileKey("acme/templates", "main", "t.yml"),
				Kind: "project", FromProject: "acme/app", FromPath: ".gitlab-ci.yml", ToProject: "acme/templates", ToPath: "t.yml", ToRef: "main", Moving: true, RefKind: "branch"},
			{ID: "e2", FromKey: snapshot.FileKey("acme/web", "main", ".gitlab-ci.yml"), ToKey: snapshot.FileKey("acme/templates", "main", "t.yml"),
				Kind: "project", FromProject: "acme/web", FromPath: ".gitlab-ci.yml", ToProject: "acme/templates", ToPath: "t.yml", ToRef: "v1", Pinned: true, RefKind: "tag"},
		},
	}
}

func TestWhoUses(t *testing.T) {
	usages, err := WhoUses(sampleSnap(), "acme/templates:t.yml")
	if err != nil {
		t.Fatal(err)
	}
	if len(usages) < 2 {
		t.Fatalf("got %d %+v", len(usages), usages)
	}
}

func TestWhoUsesChainConsumerToTarget(t *testing.T) {
	usages, err := WhoUses(sampleSnap(), "acme/templates:t.yml")
	if err != nil {
		t.Fatal(err)
	}
	from := snapshot.FileKey("acme/app", "main", ".gitlab-ci.yml")
	to := snapshot.FileKey("acme/templates", "main", "t.yml")
	var found bool
	for _, u := range usages {
		if u.ConsumerProject != "acme/app" {
			continue
		}
		found = true
		if len(u.Chain) < 2 {
			t.Fatalf("chain too short: %+v", u.Chain)
		}
		if u.Chain[0] != from {
			t.Fatalf("chain should start at consumer, got %v", u.Chain)
		}
		if u.Chain[len(u.Chain)-1] != to {
			t.Fatalf("chain should end at target, got %v", u.Chain)
		}
	}
	if !found {
		t.Fatal("missing acme/app usage")
	}
}

func TestWhatUses(t *testing.T) {
	res, err := WhatUses(sampleSnap(), "acme/app")
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestParseTarget(t *testing.T) {
	p, f, j := ParseTarget("acme/t:templates/go.yml.build")
	if p != "acme/t" || f != "templates/go.yml" || j != "build" {
		t.Fatalf("%q %q %q", p, f, j)
	}
}

func TestGraphMermaid(t *testing.T) {
	s := GraphMermaid(sampleSnap(), "templates")
	if !contains(s, "flowchart") {
		t.Fatal(s)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || stringIndex(s, sub) >= 0)
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
