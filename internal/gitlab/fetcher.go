package gitlab

import (
	"context"
	"path"
	"strings"
	"sync"

	"github.com/lvnnew/ciroots/internal/resolve"
)

// Fetcher adapts Client to resolve.FileFetcher.
type Fetcher struct {
	Client *Client

	mu        sync.Mutex
	refCache  map[string]refInfo
	treeCache map[string][]string
}

type refInfo struct {
	kind string
	sha  string
}

func NewFetcher(c *Client) *Fetcher {
	return &Fetcher{
		Client:    c,
		refCache:  map[string]refInfo{},
		treeCache: map[string][]string{},
	}
}

func (f *Fetcher) Fetch(ctx context.Context, project, filePath, ref string) ([]byte, string, error) {
	return f.Client.FileContent(ctx, project, filePath, ref)
}

func (f *Fetcher) RefKind(ctx context.Context, project, ref string) (string, string, error) {
	key := project + "@" + ref
	f.mu.Lock()
	if v, ok := f.refCache[key]; ok {
		f.mu.Unlock()
		return v.kind, v.sha, nil
	}
	f.mu.Unlock()
	kind, sha, err := f.Client.GetRefKind(ctx, project, ref)
	if err != nil {
		return "unknown", "", err
	}
	f.mu.Lock()
	f.refCache[key] = refInfo{kind: kind, sha: sha}
	f.mu.Unlock()
	return kind, sha, nil
}

func (f *Fetcher) ListGlob(ctx context.Context, project, ref, pattern string) ([]string, error) {
	// Determine directory prefix before first wildcard.
	dir := pattern
	if i := strings.IndexAny(dir, "*?["); i >= 0 {
		dir = path.Dir(pattern[:i] + "x")
		if dir == "." {
			dir = ""
		}
	} else {
		dir = path.Dir(pattern)
		if dir == "." {
			dir = ""
		}
	}
	cacheKey := project + "@" + ref + ":" + dir
	f.mu.Lock()
	paths, ok := f.treeCache[cacheKey]
	f.mu.Unlock()
	if !ok {
		entries, err := f.Client.ListTree(ctx, project, dir, ref, true)
		if err != nil {
			return nil, err
		}
		paths = nil
		for _, e := range entries {
			if e.Type == "blob" {
				paths = append(paths, e.Path)
			}
		}
		f.mu.Lock()
		f.treeCache[cacheKey] = paths
		f.mu.Unlock()
	}
	return resolve.GlobMatch(pattern, paths), nil
}

var _ resolve.FileFetcher = (*Fetcher)(nil)
