#!/usr/bin/env bash
# Extract one "## [X.Y.Z] …" section from CHANGELOG.md for goreleaser --release-notes.
# Usage: changelog-section.sh <version> [CHANGELOG.md] > notes.md
# Prints the section body only (no version heading). Exit 1 if the section is missing.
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

# Literal exact version: "## [0.1.0]" optionally followed by space/em-dash text.
# Next "##" heading ends the section. The heading itself is not printed.
awk -v ver="$version" '
  BEGIN { want = 0; heading = "## [" ver "]" }
  /^##[ \t]/ {
    if (want) { exit }
    if ($0 == heading || index($0, heading " ") == 1 || index($0, heading "\t") == 1) {
      want = 1
      next
    }
  }
  want { print }
' "$file" > "$tmp"

if [[ ! -s "$tmp" ]]; then
  echo "changelog-section: no section for version $version in $file" >&2
  exit 1
fi

body="$(sed '/./,$!d' "$tmp")"
if [[ -z "${body//[[:space:]]/}" ]]; then
  echo "changelog-section: section for $version is empty in $file" >&2
  exit 1
fi

printf '%s\n' "$body"
