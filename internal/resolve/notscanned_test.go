package resolve

import (
	"context"
	"errors"
	"testing"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

type abortFetcher struct {
	err error
}

func (a *abortFetcher) Fetch(context.Context, string, string, string) ([]byte, string, error) {
	return nil, "", a.err
}
func (a *abortFetcher) ListGlob(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}
func (a *abortFetcher) RefKind(context.Context, string, string) (string, string, error) {
	return "branch", "", nil
}

func TestTimeoutMarksNotScannedNotBroken(t *testing.T) {
	eng := NewEngine(&abortFetcher{err: context.DeadlineExceeded}, Options{})
	err := eng.ResolveProject(context.Background(), snapshot.Project{
		Path: "acme/app", DefaultBranch: "main",
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
	snap := eng.Snapshot(nil, "test", "", "")
	if len(snap.Files) != 1 {
		t.Fatalf("%+v", snap.Files)
	}
	f := snap.Files[0]
	if !f.NotScanned || f.Broken {
		t.Fatalf("want not_scanned, got %+v", f)
	}
}

func TestRateLimitMarksNotScanned(t *testing.T) {
	eng := NewEngine(&abortFetcher{err: errors.New("GitLab rate limited (Retry-After 1h0m0s)")}, Options{})
	err := eng.ResolveProject(context.Background(), snapshot.Project{Path: "acme/app", DefaultBranch: "main"})
	if err == nil {
		t.Fatal("expected error")
	}
	snap := eng.Snapshot(nil, "test", "", "")
	if !snap.Files[0].NotScanned || snap.Files[0].Broken {
		t.Fatalf("%+v", snap.Files[0])
	}
}
