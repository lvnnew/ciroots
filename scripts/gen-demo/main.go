package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/lvnnew/ciroots/internal/snapshot"
	"github.com/lvnnew/ciroots/internal/version"
)

// Generates a realistic ~40-project demo snapshot with invented names only.
func main() {
	out := "internal/snapshot/embed/demo.json"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fatal(err)
	}
	snap := buildDemo()
	if err := snap.Save(out); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s projects=%d files=%d edges=%d\n", out, len(snap.Projects), len(snap.Files), len(snap.Edges))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func buildDemo() *snapshot.Snapshot {
	const (
		org      = "northwind"
		tplProj  = "northwind/ci-templates"
		secProj  = "northwind/security-ci"
		compHost = "gitlab.example.com/northwind/ci-components"
	)

	projects := []snapshot.Project{
		{ID: 1, Path: tplProj, Name: "ci-templates", DefaultBranch: "main", CIConfigPath: ".gitlab-ci.yml", WebURL: "https://gitlab.example.com/northwind/ci-templates"},
		{ID: 2, Path: secProj, Name: "security-ci", DefaultBranch: "main", CIConfigPath: ".gitlab-ci.yml", WebURL: "https://gitlab.example.com/northwind/security-ci"},
	}

	services := []string{
		"payments-api", "billing-worker", "ledger-service", "fraud-detector",
		"checkout-web", "merchant-portal", "admin-console", "docs-site",
		"inventory-api", "catalog-service", "search-indexer", "recommend-engine",
		"notify-gateway", "email-relay", "sms-bridge", "push-dispatcher",
		"auth-service", "session-store", "identity-ui", "sso-bridge",
		"orders-api", "fulfillment", "shipping-tracker", "returns-desk",
		"analytics-etl", "metrics-collector", "log-shipper", "trace-collector",
		"mobile-android", "mobile-ios", "partner-sdk", "cli-tools",
		"infra-terraform", "helm-charts", "runbooks", "chaos-labs",
		"data-lake", "feature-flags", "ab-platform",
	}
	for i, name := range services {
		group := "northwind/apps"
		switch {
		case i < 4:
			group = "northwind/payments"
		case i < 8:
			group = "northwind/storefront"
		case i < 12:
			group = "northwind/catalog"
		case i < 16:
			group = "northwind/comms"
		case i < 20:
			group = "northwind/identity"
		case i < 24:
			group = "northwind/ops"
		case i < 28:
			group = "northwind/observability"
		case i < 32:
			group = "northwind/clients"
		default:
			group = "northwind/platform"
		}
		path := group + "/" + name
		projects = append(projects, snapshot.Project{
			ID:            int64(10 + i),
			Path:          path,
			Name:          name,
			DefaultBranch: "main",
			CIConfigPath:  ".gitlab-ci.yml",
			WebURL:        "https://gitlab.example.com/" + path,
			Archived:      name == "chaos-labs",
		})
	}

	var files []snapshot.File
	var edges []snapshot.Edge

	// Template repo files
	tplFiles := []struct {
		path string
		jobs []snapshot.Job
	}{
		{".gitlab-ci.yml", []snapshot.Job{{Name: "lint-templates", Stage: "test"}}},
		{"templates/go-test.yml", []snapshot.Job{
			{Name: ".go-cache", Hidden: true, Stage: "build"},
			{Name: ".go-test", Hidden: true, Stage: "test", Extends: []string{".go-cache"}},
			{Name: "go-unit", Stage: "test", Extends: []string{".go-test"}},
		}},
		{"templates/go-lint.yml", []snapshot.Job{
			{Name: ".golangci", Hidden: true, Stage: "test"},
			{Name: "lint", Stage: "test", Extends: []string{".golangci"}},
		}},
		{"templates/node-build.yml", []snapshot.Job{
			{Name: ".node-setup", Hidden: true},
			{Name: "build", Stage: "build", Extends: []string{".node-setup"}},
			{Name: "test", Stage: "test", Extends: []string{".node-setup"}},
		}},
		{"templates/docker-build.yml", []snapshot.Job{
			{Name: ".docker-base", Hidden: true},
			{Name: "docker-build", Stage: "build", Extends: []string{".docker-base"}},
			{Name: "docker-scan", Stage: "test", Extends: []string{".docker-base"}, References: []string{".docker-base/variables"}},
		}},
		{"templates/deploy-helm.yml", []snapshot.Job{
			{Name: ".helm-deploy", Hidden: true, Stage: "deploy"},
			{Name: "deploy-staging", Stage: "deploy", Extends: []string{".helm-deploy"}},
			{Name: "deploy-prod", Stage: "deploy", Extends: []string{".helm-deploy"}},
		}},
		{"templates/python-test.yml", []snapshot.Job{
			{Name: ".pytest", Hidden: true},
			{Name: "pytest", Stage: "test", Extends: []string{".pytest"}},
		}},
		{"templates/unused-legacy.yml", []snapshot.Job{
			{Name: ".legacy-job", Hidden: true},
			{Name: "legacy-check", Stage: "test"},
		}},
		{"templates/rules-gated.yml", []snapshot.Job{
			{Name: "nightly", Stage: "test"},
		}},
	}
	for _, tf := range tplFiles {
		key := snapshot.FileKey(tplProj, "main", tf.path)
		files = append(files, snapshot.File{
			Key: key, ProjectPath: tplProj, Path: tf.path, Ref: "main", RefKind: "branch",
			Jobs: tf.jobs, Stages: []string{"build", "test", "deploy"},
		})
	}
	// also a tagged copy of go-test for version spread
	files = append(files, snapshot.File{
		Key:         snapshot.FileKey(tplProj, "v1.4.0", "templates/go-test.yml"),
		ProjectPath: tplProj, Path: "templates/go-test.yml", Ref: "v1.4.0", RefKind: "tag",
		Jobs: tplFiles[1].jobs,
	})
	files = append(files, snapshot.File{
		Key:         snapshot.FileKey(tplProj, "v1.2.0", "templates/go-test.yml"),
		ProjectPath: tplProj, Path: "templates/go-test.yml", Ref: "v1.2.0", RefKind: "tag",
		Jobs: tplFiles[1].jobs,
	})

	secFiles := []string{"sast.yml", "dependency-scanning.yml", "secret-detection.yml"}
	for _, p := range secFiles {
		path := "templates/" + p
		files = append(files, snapshot.File{
			Key:         snapshot.FileKey(secProj, "main", path),
			ProjectPath: secProj, Path: path, Ref: "main", RefKind: "branch",
			Jobs: []snapshot.Job{{Name: stringsTrimExt(p), Stage: "test", Hidden: false}},
		})
	}
	files = append(files, snapshot.File{
		Key:         snapshot.FileKey(secProj, "v2.0.0", "templates/secret-detection.yml"),
		ProjectPath: secProj, Path: "templates/secret-detection.yml", Ref: "v2.0.0", RefKind: "tag",
		Jobs: []snapshot.Job{{Name: "secret-detection", Stage: "test"}},
	})

	edgeID := 0
	addEdge := func(e snapshot.Edge) {
		edgeID++
		e.ID = fmt.Sprintf("e%d", edgeID)
		edges = append(edges, e)
	}

	// Consumer projects with varied include styles
	for i, p := range projects {
		if p.Path == tplProj || p.Path == secProj {
			continue
		}
		ciKey := snapshot.FileKey(p.Path, "main", ".gitlab-ci.yml")
		jobs := []snapshot.Job{{Name: "pipeline", Stage: "test"}}
		files = append(files, snapshot.File{
			Key: ciKey, ProjectPath: p.Path, Path: ".gitlab-ci.yml", Ref: "main", RefKind: "branch",
			Jobs: jobs, Stages: []string{"build", "test", "deploy"},
		})

		// Pick templates based on index
		kind := i % 7
		switch kind {
		case 0, 1: // go services — mix pinned and moving
			ref, pinned, moving, rk := "main", false, true, "branch"
			if i%3 == 0 {
				ref, pinned, moving, rk = "v1.4.0", true, false, "tag"
			} else if i%5 == 0 {
				ref, pinned, moving, rk = "v1.2.0", true, false, "tag"
			}
			toKey := snapshot.FileKey(tplProj, ref, "templates/go-test.yml")
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: toKey, Kind: "project",
				FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/go-test.yml", ToRef: ref,
				RefKind: rk, Pinned: pinned, Moving: moving,
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/go-lint.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/go-lint.yml", ToRef: "main",
				RefKind: "branch", Moving: true,
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/docker-build.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/docker-build.yml", ToRef: "main",
				RefKind: "branch", Moving: true,
			})
		case 2: // node
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/node-build.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/node-build.yml", ToRef: "main",
				RefKind: "branch", Moving: true,
			})
		case 3: // python + component
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "v1.4.0", "templates/python-test.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/python-test.yml", ToRef: "v1.4.0",
				RefKind: "tag", Pinned: true,
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, Kind: "component", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				Component: compHost + "/sast@~1.0", RefKind: "branch", Moving: true,
			})
		case 4: // deploy + security
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/deploy-helm.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/deploy-helm.yml", ToRef: "main",
				RefKind: "branch", Moving: true,
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(secProj, "main", "templates/sast.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: secProj, ToPath: "templates/sast.yml", ToRef: "main",
				RefKind: "branch", Moving: true,
			})
		case 5: // local include + remote recorded
			localKey := snapshot.FileKey(p.Path, "main", "ci/local-rules.yml")
			files = append(files, snapshot.File{
				Key: localKey, ProjectPath: p.Path, Path: "ci/local-rules.yml", Ref: "main", RefKind: "branch",
				Jobs: []snapshot.Job{{Name: ".local-hidden", Hidden: true}, {Name: "local-check", Extends: []string{".local-hidden"}}},
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: localKey, Kind: "local",
				FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: p.Path, ToPath: "ci/local-rules.yml", ToRef: "main", RefKind: "n/a",
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, Kind: "remote", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				RemoteURL: "https://example.com/ci/shared.yml", RefKind: "n/a",
			})
		default: // broken + rules-gated + trigger
			addEdge(snapshot.Edge{
				FromKey: ciKey, Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/missing.yml", ToRef: "main",
				RefKind: "branch", Moving: true, Broken: true, Error: "404 Not Found",
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/rules-gated.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/rules-gated.yml", ToRef: "main",
				RefKind: "branch", Moving: true, Conditional: true, Rules: "if: $NIGHTLY",
			})
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(tplProj, "main", "templates/docker-build.yml"),
				Kind: "trigger", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: tplProj, ToPath: "templates/docker-build.yml", ToRef: "main",
				RefKind: "branch", Moving: true, ConsumerJob: "child-pipeline",
			})
		}

		// Many also include secret-detection pinned
		if i%4 == 1 {
			addEdge(snapshot.Edge{
				FromKey: ciKey, ToKey: snapshot.FileKey(secProj, "v2.0.0", "templates/secret-detection.yml"),
				Kind: "project", FromProject: p.Path, FromPath: ".gitlab-ci.yml", FromRef: "main",
				ToProject: secProj, ToPath: "templates/secret-detection.yml", ToRef: "v2.0.0",
				RefKind: "tag", Pinned: true,
			})
		}
	}

	// Template repo self-include
	addEdge(snapshot.Edge{
		FromKey: snapshot.FileKey(tplProj, "main", ".gitlab-ci.yml"),
		ToKey:   snapshot.FileKey(tplProj, "main", "templates/go-lint.yml"),
		Kind:    "local", FromProject: tplProj, FromPath: ".gitlab-ci.yml", FromRef: "main",
		ToProject: tplProj, ToPath: "templates/go-lint.yml", ToRef: "main", RefKind: "n/a",
	})

	snap := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Meta: snapshot.Meta{
			Source:      "demo",
			BaseURL:     "https://gitlab.example.com",
			GroupPath:   org,
			CapturedAt:  time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC),
			ToolVersion: version.Version,
		},
		Projects: projects,
		Files:    files,
		Edges:    edges,
		Warnings: []string{"demo snapshot: invented names only (northwind/*)"},
	}
	snap.Finalize()
	return snap
}

func stringsTrimExt(s string) string {
	for _, ext := range []string{".yml", ".yaml"} {
		if len(s) > len(ext) && s[len(s)-len(ext):] == ext {
			return s[:len(s)-len(ext)]
		}
	}
	return s
}
