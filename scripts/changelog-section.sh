#!/usr/bin/env bash
# Extract one "## [X.Y.Z]" (or "## X.Y.Z") section from CHANGELOG.md for goreleaser --release-notes.
# Usage: changelog-section.sh <version> [CHANGELOG.md] > notes.md
# Exit 1 if the section is missing.
set -euo pipefail

version="${1:?version required (e.g. 0.1.0)}"
file="${2:-CHANGELOG.md}"
version="${version#v}"

if [[ ! -f "$file" ]]; then
  echo "changelog-section: missing $file" >&2
  exit 1
fi

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

# Match ## [0.1.0] … or ## 0.1.0 … through the next ## heading or EOF.
awk -v ver="$version" '
  BEGIN { want = 0 }
  /^##[ \t]/ {
    if (want) { exit }
    if ($0 ~ ("\\[?" ver "\\]?([ \\t]|$)") || $0 ~ ("\\[" ver "\\]")) {
      want = 1
      print
      next
    }
  }
  want { print }
' "$file" > "$tmp"

if [[ ! -s "$tmp" ]]; then
  echo "changelog-section: no section for version $version in $file" >&2
  exit 1
fi

# Drop a lone heading with no body.
body="$(tail -n +2 "$tmp" | sed '/./,$!d')"
if [[ -z "${body//[[:space:]]/}" ]]; then
  echo "changelog-section: section for $version is empty in $file" >&2
  exit 1
fi

cat "$tmp"
