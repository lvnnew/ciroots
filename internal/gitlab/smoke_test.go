package gitlab_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// Live smoke against gitlab.com (anonymous). Skipped unless CIROOTS_SMOKE=1.
func TestSmokeGitLabCom(t *testing.T) {
	if os.Getenv("CIROOTS_SMOKE") == "" {
		t.Skip("set CIROOTS_SMOKE=1 to hit gitlab.com")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := gitlab.New("https://gitlab.com", os.Getenv("CIROOTS_TOKEN"))
	p, err := c.GetProject(ctx, "gitlab-org/gitlab-runner")
	if err != nil {
		t.Fatal(err)
	}
	ciPath := p.CIConfigPath
	if ciPath == "" {
		ciPath = ".gitlab-ci.yml"
	}
	content, _, err := c.FileContent(ctx, p.PathWithNamespace, ciPath, p.DefaultBranch)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := resolve.ParseCIYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Includes)+len(parsed.Jobs) == 0 {
		t.Fatal("empty parse")
	}
	f := gitlab.NewFetcher(c)
	eng := resolve.NewEngine(f, resolve.Options{
		KnownVars: map[string]string{"CI_SERVER_FQDN": "gitlab.com", "CI_SERVER_HOST": "gitlab.com", "CI_SERVER_URL": "https://gitlab.com"},
	})
	proj := snapshot.Project{ID: p.ID, Path: p.PathWithNamespace, DefaultBranch: p.DefaultBranch, CIConfigPath: ciPath}
	if err := eng.ResolveProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	snap := eng.Snapshot([]snapshot.Project{proj}, "gitlab", "https://gitlab.com", "")
	t.Logf("files=%d edges=%d warnings=%d includes_parsed=%d", len(snap.Files), len(snap.Edges), len(snap.Warnings), len(parsed.Includes))
	if len(snap.Files) < 1 {
		t.Fatal("expected resolved files")
	}
}
