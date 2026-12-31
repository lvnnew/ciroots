# Changelog

## [0.1.1] — 2026-12-31

Bugfix after independent QA of v0.1.0.

- **Example job:** checksum verification matches the exact archive name (`grep -E "…$"`) so `.tar.gz.sbom.json` lines no longer fail the job; `CIROOTS_VERSION` is derived from the running `ciroots` binary
- **Signals:** `SIGINT`/`SIGTERM` cancel the root context so mid-scan interrupts write a partial snapshot (exit `3`) as documented
- **Variables:** expand applicable predefined CI variables per project; `--var` / `--vars-file` for a user map; opt-in `--expand-project-vars` fetches only referenced project/group CI variables (never lists or stores others). YAML `variables:` are still not expanded (GitLab does not either for include paths). `impact`, `who-uses`, HTML report and MR notes warn when `N` unresolved includes may hide consumers
- **Broken includes:** missing cross-project includes mark the **edge** broken and attribute `broken-include` to the **consumer**
- **unused-template-file:** walk template repositories (`--discover-templates`, default on; `--template-project`) so unreferenced CI YAML is visible without scanning noise from compose/charts
- **include-limit:** warn during scan and audit when a project's expanded include graph exceeds GitLab's **150** nested includes
- **TLS:** `--ca-cert` / `CIROOTS_CA_CERT` for a custom CA bundle
- **Release notes:** remove `changelog.disable` from `.goreleaser.yaml` (it blanked GitHub release bodies)
- **Inputs:** expand `$[[ inputs.x ]]` in include paths using the include's `inputs:` map (defaults from `spec:` + caller overrides); parse multi-document `spec:` / `---` CI YAML like GitLab
- **Example job pin:** release builds (goreleaser ldflags) pin their own version; snapshots / git-describe / `-dev` resolve GitHub `releases/latest` at job runtime (checksum verified). No hardcoded fallback release. Override with `--pin-version`; Makefile strips `v` from `git describe`
- **Inputs cache:** re-expand includes per file + effective inputs (defaults + overrides) so the same file included twice with different inputs keeps both results
- **Input functions:** `$[[ inputs.x | expand_vars|truncate|posix_escape|slugify ]]` (and `posix_quote` alias); warn on unknown functions. `expand_vars` uses the **including consumer** project's CI variables (`--expand-project-vars` / `--var`), matching GitLab — not the template project's
- **Multi-doc limit:** CI YAML with 3+ documents is `invalid_config` (GitLab CE rejects them); no outbound include edges; audit rule `invalid-config`

## [0.1.0] — 2026-12-31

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
