# Changelog

## [0.1.0] — unreleased

### Added

- `scan` via GitLab API (`--group` / `--project`) or `--local` checkouts → JSON snapshot
- Include resolution: local/globs, project, template, component, remote (record), trigger:include, spec:inputs keys, include:rules flag; cycle/depth guards; known-variable expansion only
- `who-uses`, `what-uses`, `graph` (mermaid/dot)
- `impact` with moving vs pinned distinction, MR markdown, `--example-job`, optional `--lint`
- `audit` with `--fail-on` (unpinned, broken, unused, version-spread)
- `report -o report.html` self-contained dashboard (graph, search, light/dark)
- `demo` with embedded ~40-project northwind dataset
- Compact terminal output, `NO_COLOR`, json/csv/markdown formats
- CI workflow (incl. Windows artifact), GoReleaser config, Dockerfile
