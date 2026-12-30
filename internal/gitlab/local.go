package gitlab

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// LocalStore maps project paths to checkout directories.
type LocalStore struct {
	// Roots maps project path_with_namespace → absolute checkout dir
	Roots map[string]string
	// DefaultRef used when ref is HEAD
	DefaultRef string
}

func NewLocalStore() *LocalStore {
	return &LocalStore{Roots: map[string]string{}, DefaultRef: "HEAD"}
}

// DiscoverWalk finds .git checkouts under root and maps them by folder name or remote path.
func DiscoverWalk(root string) (*LocalStore, []snapshot.Project, error) {
	store := NewLocalStore()
	var projects []snapshot.Project
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == ".git" {
			projDir := filepath.Dir(path)
			rel, _ := filepath.Rel(root, projDir)
			rel = filepath.ToSlash(rel)
			if rel == "." {
				rel = filepath.Base(projDir)
			}
			name := filepath.Base(projDir)
			store.Roots[rel] = projDir
			ciPath := resolve.DefaultCIPath
			if _, err := os.Stat(filepath.Join(projDir, ciPath)); err != nil {
				// still register project
			}
			projects = append(projects, snapshot.Project{
				Path:          rel,
				Name:          name,
				CIConfigPath:  ciPath,
				DefaultBranch: "HEAD",
			})
			return filepath.SkipDir
		}
		// skip heavy dirs
		if d.Name() == "node_modules" || d.Name() == "vendor" {
			return filepath.SkipDir
		}
		return nil
	})
	return store, projects, err
}

func (s *LocalStore) Fetch(_ context.Context, project, filePath, ref string) ([]byte, string, error) {
	dir, ok := s.Roots[project]
	if !ok {
		// try basename match
		for k, v := range s.Roots {
			if strings.HasSuffix(k, "/"+project) || k == project {
				dir = v
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil, "", fmt.Errorf("local project not found: %s", project)
	}
	p := filepath.Join(dir, filepath.FromSlash(filePath))
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, "", err
	}
	_ = ref
	return data, "", nil
}

func (s *LocalStore) RefKind(_ context.Context, _, ref string) (string, string, error) {
	if ref == "" || ref == "HEAD" {
		return "branch", "", nil
	}
	if looksLikeSHA(ref) {
		return "sha", ref, nil
	}
	return "branch", "", nil
}

func (s *LocalStore) ListGlob(_ context.Context, project, ref, pattern string) ([]string, error) {
	dir, ok := s.Roots[project]
	if !ok {
		return nil, fmt.Errorf("local project not found: %s", project)
	}
	_ = ref
	var matches []string
	err := doublestar.GlobWalk(os.DirFS(dir), strings.TrimPrefix(pattern, "/"), func(p string, d os.DirEntry) error {
		if d.IsDir() {
			return nil
		}
		matches = append(matches, filepath.ToSlash(p))
		return nil
	})
	return matches, err
}

var _ resolve.FileFetcher = (*LocalStore)(nil)
