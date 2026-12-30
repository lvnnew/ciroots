package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
	"github.com/lvnnew/ciroots/internal/version"
)

// Generates demo snapshot by running the real include resolver over fixture YAML.
func main() {
	out := "internal/snapshot/embed/demo.json"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	root, err := fixturesRoot()
	if err != nil {
		fatal(err)
	}
	snap, err := buildFromFixtures(root)
	if err != nil {
		fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fatal(err)
	}
	if err := snap.Save(out); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s projects=%d files=%d edges=%d (from resolver fixtures)\n",
		out, len(snap.Projects), len(snap.Files), len(snap.Edges))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func fixturesRoot() (string, error) {
	candidates := []string{
		"scripts/gen-demo/fixtures",
		filepath.Join(filepath.Dir(mustAbs(".")), "scripts/gen-demo/fixtures"),
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "fixtures"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("fixtures not found (expected scripts/gen-demo/fixtures)")
}

func mustAbs(p string) string {
	a, _ := filepath.Abs(p)
	return a
}

func buildFromFixtures(root string) (*snapshot.Snapshot, error) {
	writeConsumerFixtures(root)

	store, projects, err := gitlab.DiscoverWalk(root)
	if err != nil {
		return nil, err
	}
	// Enrich with realistic web URLs / ids and a few custom CI paths.
	for i := range projects {
		p := &projects[i]
		p.WebURL = "https://gitlab.example.com/" + p.Path
		p.DefaultBranch = "main"
		p.ID = int64(i + 1)
		if strings.HasSuffix(p.Path, "/chaos-labs") {
			p.Archived = true
		}
	}

	defaults := map[string]string{}
	for _, p := range projects {
		defaults[p.Path] = "main"
	}

	// Wrap store so project includes at tagged refs resolve to the same fixture content
	// while RefKind still classifies semver tags as pinned.
	eng := resolve.NewEngine(&demoFetcher{LocalStore: store}, resolve.Options{
		KnownVars: map[string]string{
			"CI_SERVER_URL":  "https://gitlab.example.com",
			"CI_SERVER_HOST": "gitlab.example.com",
		},
		Concurrency:         4,
		RecordTemplatesOnly: true,
		DefaultBranches:     defaults,
	})

	ctx := context.Background()
	for _, p := range projects {
		_ = eng.ResolveProject(ctx, p)
	}

	snap := eng.Snapshot(projects, "demo", "https://gitlab.example.com", "northwind")
	snap.Meta.CapturedAt = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	snap.Meta.ToolVersion = version.Version
	snap.Warnings = append([]string{"demo snapshot: invented names only (northwind/*); generated via real resolver"}, snap.Warnings...)
	snap.Finalize()
	return snap, nil
}

// demoFetcher falls back to main/HEAD working tree for tagged refs so fixtures need no .git.
type demoFetcher struct {
	*gitlab.LocalStore
}

func (d *demoFetcher) Fetch(ctx context.Context, project, filePath, ref string) ([]byte, string, error) {
	content, sha, err := d.LocalStore.Fetch(ctx, project, filePath, ref)
	if err == nil {
		return content, sha, err
	}
	if ref != "" && ref != "main" && ref != "HEAD" {
		return d.LocalStore.Fetch(ctx, project, filePath, "main")
	}
	return content, sha, err
}

func writeConsumerFixtures(root string) {
	type consumer struct {
		path string
		yaml string
	}
	tpl := "northwind/ci-templates"
	sec := "northwind/security-ci"
	consumers := []consumer{
		{"northwind/payments/payments-api", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: main
  - project: %s
    file: templates/docker-build.yml
    ref: main
  - local: /ci/danger-review.yml
pipeline:
  stage: test
  script: ["echo ok"]
`, tpl, tpl, tpl)},
		{"northwind/payments/billing-worker", fmt.Sprintf(`include:
  - project: %s
    file: /templates/go-test.yml
    ref: main
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: main
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, tpl, tpl, sec)},
		{"northwind/payments/ledger-service", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.2.0
  - project: %s
    file: templates/go-lint.yml
    ref: main
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/payments/fraud-detector", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: main
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/storefront/checkout-web", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: main
`, tpl)},
		{"northwind/storefront/merchant-portal", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: main
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/storefront/admin-console", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/storefront/docs-site", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/catalog/inventory-api", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
  - component: gitlab.example.com/northwind/ci-components/sast@~1.0
`, tpl)},
		{"northwind/catalog/catalog-service", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
  - component: gitlab.example.com/northwind/ci-components/sast@1.2.0
`, tpl)},
		{"northwind/catalog/search-indexer", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/catalog/recommend-engine", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/comms/notify-gateway", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: main
  - project: %s
    file: templates/sast.yml
    ref: main
`, tpl, sec)},
		{"northwind/comms/email-relay", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: main
  - project: %s
    file: templates/sast.yml
    ref: v2.0.0
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, sec, sec)},
		{"northwind/comms/sms-bridge", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: v1.4.0
  - project: %s
    file: templates/sast.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/comms/push-dispatcher", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: v1.4.0
  - project: %s
    file: templates/sast.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/identity/auth-service", `include:
  - local: ./ci/local-rules.yml
  - remote: https://example.com/ci/shared.yml
`},
		{"northwind/identity/session-store", `include:
  - local: ci/local-rules.yml
  - remote: https://example.com/ci/shared.yml
`},
		{"northwind/identity/identity-ui", `include:
  - local: ci/local-rules.yml
`},
		{"northwind/identity/sso-bridge", `include:
  - local: ci/local-rules.yml
`},
		{"northwind/ops/orders-api", fmt.Sprintf(`include:
  - project: %s
    file: templates/rules-gated.yml
    ref: main
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0

child-pipeline:
  stage: test
  trigger:
    include:
      - project: %s
        file: templates/docker-build.yml
        ref: main
`, tpl, tpl, tpl)},
		{"northwind/ops/fulfillment", fmt.Sprintf(`include:
  - project: %s
    file: templates/rules-gated.yml
    ref: main
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl)},
		{"northwind/ops/shipping-tracker", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/ops/returns-desk", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/observability/analytics-etl", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
`, tpl, tpl)},
		{"northwind/observability/metrics-collector", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/observability/log-shipper", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/observability/trace-collector", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, tpl, tpl, sec)},
		{"northwind/clients/mobile-android", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/clients/mobile-ios", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/clients/partner-sdk", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.2.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/clients/cli-tools", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/platform/infra-terraform", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: v1.4.0
  - project: %s
    file: templates/sast.yml
    ref: v2.0.0
`, tpl, sec)},
		{"northwind/platform/helm-charts", fmt.Sprintf(`include:
  - project: %s
    file: templates/deploy-helm.yml
    ref: v1.4.0
  - project: %s
    file: templates/sast.yml
    ref: v2.0.0
  - project: %s
    file: templates/secret-detection.yml
    ref: v2.0.0
`, tpl, sec, sec)},
		{"northwind/platform/runbooks", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/platform/chaos-labs", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/missing-on-purpose.yml
    ref: main
`, tpl, tpl)},
		{"northwind/platform/data-lake", fmt.Sprintf(`include:
  - project: %s
    file: templates/python-test.yml
    ref: v1.4.0
`, tpl)},
		{"northwind/platform/feature-flags", fmt.Sprintf(`include:
  - project: %s
    file: templates/go-test.yml
    ref: v1.4.0
  - project: %s
    file: templates/go-lint.yml
    ref: v1.4.0
  - project: %s
    file: templates/docker-build.yml
    ref: v1.4.0
`, tpl, tpl, tpl)},
		{"northwind/platform/ab-platform", fmt.Sprintf(`include:
  - project: %s
    file: templates/node-build.yml
    ref: v1.4.0
  - template: Jobs/Code-Quality.gitlab-ci.yml
`, tpl)},
	}

	localRules := `.local-hidden:
  script: ["echo hidden"]

local-check:
  extends: [.local-hidden]
  script: ["echo local"]
`
	danger := `danger-review:
  stage: test
  script: ["echo danger"]
`

	for _, c := range consumers {
		dir := filepath.Join(root, filepath.FromSlash(c.path))
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(c.yaml), 0o644)
		if strings.Contains(c.yaml, "ci/local-rules.yml") || strings.Contains(c.yaml, "./ci/local-rules.yml") {
			_ = os.MkdirAll(filepath.Join(dir, "ci"), 0o755)
			_ = os.WriteFile(filepath.Join(dir, "ci", "local-rules.yml"), []byte(localRules), 0o644)
		}
		if strings.Contains(c.yaml, "danger-review.yml") {
			_ = os.MkdirAll(filepath.Join(dir, "ci"), 0o755)
			_ = os.WriteFile(filepath.Join(dir, "ci", "danger-review.yml"), []byte(danger), 0o644)
		}
	}
}
