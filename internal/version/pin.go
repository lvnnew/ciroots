package version

import (
	"regexp"
	"strings"
)

// gitDescribeSuffix matches "-N-gHEX" (+ optional -dirty) after a semver core.
var gitDescribeSuffix = regexp.MustCompile(`^(\d+\.\d+\.\d+)-\d+-g[0-9a-f]+(?:-dirty)?$`)

// publishedRelease matches a goreleaser release version (optional prerelease like -rc.1),
// but not SNAPSHOT / dirty / git-describe debris.
var publishedRelease = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-(?:alpha|beta|rc)(?:\.\d+)*)?$`)

// NormalizeVersion strips a leading "v" and "+build" metadata.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if i := strings.Index(v, "+"); i >= 0 {
		v = v[:i]
	}
	return v
}

// IsPublishedRelease reports whether v is a pin that matches goreleaser release assets
// (not a snapshot, git-describe, -dev, or bare SHA).
func IsPublishedRelease(v string) bool {
	v = NormalizeVersion(v)
	if v == "" || v == "unknown" {
		return false
	}
	low := strings.ToLower(v)
	if strings.Contains(low, "snapshot") || strings.Contains(low, "dirty") {
		return false
	}
	if gitDescribeSuffix.MatchString(v) {
		return false
	}
	if strings.HasSuffix(v, "-dev") {
		return false
	}
	return publishedRelease.MatchString(v)
}

// PublishedPin returns the download pin for a release binary, or ok=false for
// snapshots / git-describe / -dev / bare SHAs (use runtime latest or --pin-version).
func PublishedPin(v string) (pin string, ok bool) {
	v = NormalizeVersion(v)
	if !IsPublishedRelease(v) {
		return "", false
	}
	return v, true
}

// Pin returns a published pin for the running binary, or "" when the build is not a release.
func Pin() string {
	p, ok := PublishedPin(Version)
	if !ok {
		return ""
	}
	return p
}

// ReleasePin normalizes an explicit --pin-version (always strips leading v).
// Unlike Pin, it accepts user-supplied values even when Version is a snapshot.
func ReleasePin(v string) string {
	v = NormalizeVersion(v)
	if v == "" || v == "unknown" {
		return ""
	}
	if m := gitDescribeSuffix.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	v = strings.TrimSuffix(v, "-dirty")
	v = strings.TrimSuffix(v, "-dev")
	low := strings.ToLower(v)
	if i := strings.Index(low, "-snapshot"); i >= 0 {
		v = v[:i]
	}
	return v
}
