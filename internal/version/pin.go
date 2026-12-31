package version

import (
	"regexp"
	"strings"
)

// FallbackRelease is used when Version is a bare commit / non-semver (untagged make build).
// Bump alongside CHANGELOG when cutting a release so --example-job stays downloadable.
const FallbackRelease = "0.1.0"

// gitDescribeSuffix matches "-N-gHEX" (+ optional -dirty) after a semver core.
var gitDescribeSuffix = regexp.MustCompile(`^(\d+\.\d+\.\d+)-\d+-g[0-9a-f]+(?:-dirty)?$`)

var semverStart = regexp.MustCompile(`^\d+\.\d+\.\d+`)

// ReleasePin normalizes an embedded version string for download URLs and archive
// names that match goreleaser assets (semver without a leading "v").
//
// Examples:
//
//	v0.1.0-2-g1209080 → 0.1.0
//	0.1.0-dev         → 0.1.0
//	v0.1.1            → 0.1.1
//	0.1.1-rc.1        → 0.1.1-rc.1  (pre-release tags kept)
//	1209080 / dirty SHA → FallbackRelease (use --pin-version to override)
func ReleasePin(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || v == "unknown" {
		return FallbackRelease
	}
	v = strings.TrimPrefix(v, "v")
	if i := strings.Index(v, "+"); i >= 0 {
		v = v[:i]
	}
	if m := gitDescribeSuffix.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	v = strings.TrimSuffix(v, "-dirty")
	v = strings.TrimSuffix(v, "-dev")
	if v == "" || !semverStart.MatchString(v) {
		return FallbackRelease
	}
	return v
}

// Pin is ReleasePin(Version) for the running binary.
func Pin() string { return ReleasePin(Version) }
