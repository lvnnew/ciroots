package gitlab

import (
	"context"
	"path"
	"strings"
	"sync"

	"github.com/lvnnew/ciroots/internal/resolve"
)

// Fetcher adapts Client to resolve.FileFetcher with caches.
type Fetcher struct {
	Client *Client

	mu        sync.Mutex
	refCache  map[string]refInfo
	treeCache map[string][]string
	fileCache map[string]fileCache
}

type refInfo struct {
	kind string
	sha  string
}

type fileCache struct {
	content []byte
	sha     string
	err     error
}

func NewFetcher(c *Client) *Fetcher {
	return &Fetcher{
		Client:    c,
		refCache:  map[string]refInfo{},
		treeCache: map[string][]string{},
		fileCache: map[string]fileCache{},
	}
}

func (f *Fetcher) Fetch(ctx context.Context, project, filePath, ref string) ([]byte, string, error) {
	filePath = resolve.NormalizeRepoPath(filePath)
	key := project + "@" + ref + ":" + filePath
	f.mu.Lock()
	if v, ok := f.fileCache[key]; ok {
		f.mu.Unlock()
		return v.content, v.sha, v.err
	}
	f.mu.Unlock()

	content, sha, err := f.Client.FileContent(ctx, project, filePath, ref)
	f.mu.Lock()
	f.fileCache[key] = fileCache{content: content, sha: sha, err: err}
	f.mu.Unlock()
	return content, sha, err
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
	pattern = resolve.NormalizeRepoPath(pattern)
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
