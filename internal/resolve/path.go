package resolve

import (
	"net/url"
	"path"
	"regexp"
	"strings"
)

// NormalizeRepoPath cleans a CI file path: strip leading /, collapse ./ and ../,
// and reject empty results. GitLab local/project file paths are repo-root relative.
func NormalizeRepoPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	p = strings.TrimPrefix(p, "/")
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." {
		return ""
	}
	cleaned = strings.TrimPrefix(cleaned, "/")
	return cleaned
}

// EncodeFilePath encodes a repo file path for GitLab's /repository/files/:path API.
// Leading slashes are stripped so PathEscape does not produce a leading %2F (HTTP 400).
func EncodeFilePath(p string) string {
	return url.PathEscape(NormalizeRepoPath(p))
}

// CIConfigRef describes a project's ci_config_path, including cross-project forms.
type CIConfigRef struct {
	LocalPath      string // same-repo path (normal case)
	OtherProject   string // path_with_namespace when file@project
	OtherPath      string
	OtherRef       string // optional; empty → use that project's default branch
	IsCrossProject bool
}

var (
	// file.yml@group/project or file.yml@group/project:ref
	atProjectRe = regexp.MustCompile(`^(.+?)@([A-Za-z0-9_.\-]+(?:/[A-Za-z0-9_.\-]+)+)(?::([^/\s]+))?$`)
)

// ParseCIConfigPath handles:
//   - plain path: .gitlab-ci.yml or ci/pipeline.yml
//   - file@group/project[:ref]
//   - https://host/group/project/-/raw/ref/path
//   - https://host/group/project/-/blob/ref/path
func ParseCIConfigPath(raw string) CIConfigRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return CIConfigRef{LocalPath: DefaultCIPath}
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if ref, ok := parseCIConfigURL(raw); ok {
			return ref
		}
		return CIConfigRef{LocalPath: NormalizeRepoPath(raw)}
	}
	if m := atProjectRe.FindStringSubmatch(raw); m != nil {
		return CIConfigRef{
			IsCrossProject: true,
			OtherPath:      NormalizeRepoPath(m[1]),
			OtherProject:   strings.Trim(m[2], "/"),
			OtherRef:       m[3],
		}
	}
	return CIConfigRef{LocalPath: NormalizeRepoPath(raw)}
}

func parseCIConfigURL(raw string) (CIConfigRef, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" {
		return CIConfigRef{}, false
	}
	// /group/project/-/raw/ref/path... or /-/blob/ref/path...
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	dash := -1
	for i, p := range parts {
		if p == "-" && i+2 < len(parts) && (parts[i+1] == "raw" || parts[i+1] == "blob") {
			dash = i
			break
		}
	}
	if dash < 2 {
		return CIConfigRef{}, false
	}
	project := strings.Join(parts[:dash], "/")
	ref := parts[dash+2]
	fileParts := parts[dash+3:]
	if len(fileParts) == 0 {
		return CIConfigRef{}, false
	}
	return CIConfigRef{
		IsCrossProject: true,
		OtherProject:   project,
		OtherRef:       ref,
		OtherPath:      NormalizeRepoPath(strings.Join(fileParts, "/")),
	}, true
}

// LooksLikeSemverTag reports refs that look like release tags (v1.2.3, 1.2.3, 1.2).
func LooksLikeSemverTag(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false
	}
	r := strings.TrimPrefix(ref, "v")
	r = strings.TrimPrefix(r, "V")
	parts := strings.Split(r, ".")
	if len(parts) < 2 || len(parts) > 4 {
		return false
	}
	for i, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				// allow pre-release only on last segment: 1.2.3-rc1
				if i == len(parts)-1 {
					return true
				}
				return false
			}
		}
	}
	return true
}
