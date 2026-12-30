# Changelog

## [0.1.0] — unreleased

First release.

- `scan`: GitLab API (`--group` / `--project`) or local checkouts (`--local`) into an offline JSON snapshot; CI variable values are not stored
- Includes: `local` (with globs), `project`, `template`, `trigger:include`, custom `ci_config_path`; `component` and `remote` are recorded, not expanded; built-in GitLab templates stay out of broken/pin counts on self-managed instances
- `who-uses`, `what-uses`, `graph` (Mermaid / DOT)
- `impact`: consumer projects affected by changed template files or a ref range, split into moving / pinned / local; `--comment-mr` keeps one MR note up to date; `--example-job` prints a snapshot + MR pipeline
- `audit`: unpinned, broken and unused includes, version spread, missing access or CI config; `--fail-on` for CI gates
- `report`: self-contained HTML dashboard with include graph and search
- `demo`: embedded ~40-project dataset
- Partial snapshots (exit code `3`) when a timeout, interrupt or rate limit stops file fetching
- Output as table, JSON, CSV or Markdown; `NO_COLOR` support
- Binaries for Linux, macOS and Windows; Docker image `ghcr.io/lvnnew/ciroots`
