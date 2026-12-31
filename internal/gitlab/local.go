package gitlab

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// LocalStore maps project paths to checkout directories.
type LocalStore struct {
	Roots      map[string]string
	DefaultRef string
}

func NewLocalStore() *LocalStore {
	return &LocalStore{Roots: map[string]string{}, DefaultRef: "HEAD"}
}

// DiscoverWalk finds project checkouts under root.
// Prefers directories with .git; also registers dirs that contain a CI config without .git.
func DiscoverWalk(root string) (*LocalStore, []snapshot.Project, error) {
	store := NewLocalStore()
	var projects []snapshot.Project
	seen := map[string]struct{}{}

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if name == "node_modules" || name == "vendor" || name == ".git" {
			if name == ".git" {
				projDir := filepath.Dir(path)
				rel := relProject(root, projDir)
				if _, ok := seen[rel]; ok {
					return filepath.SkipDir
				}
				seen[rel] = struct{}{}
				store.Roots[rel] = projDir
				ciPath := detectCIPath(projDir)
				projects = append(projects, snapshot.Project{
					Path: rel, Name: filepath.Base(projDir),
					CIConfigPath: ciPath, DefaultBranch: gitDefaultBranch(projDir),
				})
				return filepath.SkipDir
			}
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return store, projects, err
	}

	// Second pass: dirs with CI but no .git (not already registered)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == "node_modules" || d.Name() == "vendor" || d.Name() == ".git" {
			return filepath.SkipDir
		}
		ciPath := detectCIPath(path)
		if ciPath == "" {
			return nil
		}
		// Only register if this dir itself has the CI file (not a parent of a checkout)
		if _, err := os.Stat(filepath.Join(path, filepath.FromSlash(ciPath))); err != nil {
			return nil
		}
		rel := relProject(root, path)
		if _, ok := seen[rel]; ok {
			return nil
		}
		// Skip if any registered root is under this path or vice versa
		for existing := range seen {
			if strings.HasPrefix(existing, rel+"/") || strings.HasPrefix(rel, existing+"/") {
				return nil
			}
		}
		seen[rel] = struct{}{}
		store.Roots[rel] = path
		projects = append(projects, snapshot.Project{
			Path: rel, Name: filepath.Base(path),
			CIConfigPath: ciPath, DefaultBranch: "HEAD",
		})
		return nil
	})
	return store, projects, nil
}

func relProject(root, projDir string) string {
	rel, _ := filepath.Rel(root, projDir)
	rel = filepath.ToSlash(rel)
	if rel == "." {
		rel = filepath.Base(projDir)
	}
	return rel
}

func detectCIPath(dir string) string {
	candidates := []string{
		resolve.DefaultCIPath,
		".gitlab-ci.yaml",
		"ci/.gitlab-ci.yml",
		".gitlab/ci.yml",
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c))); err == nil {
			return c
		}
	}
	// Still return default so API/local git projects without CI become NoCI at resolve time.
	return resolve.DefaultCIPath
}

// DetectCIPath is exported for tests / tooling.
func DetectCIPath(dir string) string { return detectCIPath(dir) }

func gitDefaultBranch(dir string) string {
	out, err := gitOutput(dir, "symbolic-ref", "--short", "HEAD")
	if err == nil && out != "" {
		return out
	}
	out, err = gitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err == nil && out != "" && out != "HEAD" {
		return out
	}
	return "HEAD"
}

func (s *LocalStore) resolveDir(project string) (string, bool) {
	if dir, ok := s.Roots[project]; ok {
		return dir, true
	}
	for k, v := range s.Roots {
		if strings.HasSuffix(k, "/"+project) || k == project {
			return v, true
		}
	}
	return "", false
}

// ProjectDir returns the local checkout directory for a project path.
func (s *LocalStore) ProjectDir(project string) (string, bool) {
	return s.resolveDir(project)
}

func (s *LocalStore) Fetch(_ context.Context, project, filePath, ref string) ([]byte, string, error) {
	filePath = resolve.NormalizeRepoPath(filePath)
	// Offline: never fetch gitlab.com templates
	if project == "gitlab-org/gitlab" && strings.Contains(filePath, "lib/gitlab/ci/templates/") {
		return nil, "", resolve.ErrExternal("CI template not available in local mode")
	}
	dir, ok := s.resolveDir(project)
	if !ok {
		return nil, "", resolve.ErrNotFound(fmt.Sprintf("local project not found: %s", project))
	}

	if ref != "" && ref != "HEAD" && ref != s.DefaultRef && hasGit(dir) {
		data, err := gitShow(dir, ref, filePath)
		if err == nil {
			return data, "", nil
		}
		// fall through to working tree
	}

	p := filepath.Join(dir, filepath.FromSlash(filePath))
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", resolve.ErrNotFound(fmt.Sprintf("%s:%s: %v", project, filePath, err))
		}
		return nil, "", err
	}
	return data, "", nil
}

func (s *LocalStore) RefKind(_ context.Context, project, ref string) (string, string, error) {
	if ref == "" || ref == "HEAD" {
		return "branch", "", nil
	}
	if looksLikeSHA(ref) {
		return "sha", ref, nil
	}
	dir, ok := s.resolveDir(project)
	if ok && hasGit(dir) {
		if err := exec.Command("git", "-C", dir, "show-ref", "--verify", "--quiet", "refs/tags/"+ref).Run(); err == nil {
			sha, _ := gitOutput(dir, "rev-list", "-n", "1", ref)
			return "tag", sha, nil
		}
		if err := exec.Command("git", "-C", dir, "show-ref", "--verify", "--quiet", "refs/heads/"+ref).Run(); err == nil {
			sha, _ := gitOutput(dir, "rev-parse", ref)
			return "branch", sha, nil
		}
	}
	if resolve.LooksLikeSemverTag(ref) {
		return "tag", "", nil
	}
	return "branch", "", nil
}

func (s *LocalStore) ListGlob(_ context.Context, project, ref, pattern string) ([]string, error) {
	dir, ok := s.resolveDir(project)
	if !ok {
		return nil, resolve.ErrNotFound(fmt.Sprintf("local project not found: %s", project))
	}
	_ = ref
	pattern = resolve.NormalizeRepoPath(pattern)
	var matches []string
	err := doublestar.GlobWalk(os.DirFS(dir), pattern, func(p string, d os.DirEntry) error {
		if d.IsDir() {
			return nil
		}
		matches = append(matches, filepath.ToSlash(p))
		return nil
	})
	return matches, err
}

func hasGit(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && st != nil
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

func gitShow(dir, ref, filePath string) ([]byte, error) {
	cmd := exec.Command("git", "-C", dir, "show", ref+":"+filePath)
	var buf bytes.Buffer
	var errBuf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", ref, filePath, err)
	}
	return buf.Bytes(), nil
}

var _ resolve.FileFetcher = (*LocalStore)(nil)
