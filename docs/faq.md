# FAQ

### Is ciroots affiliated with GitLab?

No. Apache-2.0 community tool. Works with gitlab.com and self-managed via the public REST API.

### Do I need a token?

For `scan` and `impact --base/--head`: `read_api`. For `impact --comment-mr`: `api`. For offline commands on a snapshot or `demo`: none. Anonymous read of public projects may work without a token but is rate-limited.

### Are secrets stored in the snapshot?

No. `variables:` values are ignored during parse. Only structural data (includes, jobs, extends, reference targets, input keys) is kept.

### What include types are supported?

`local` (incl. globs), `project`+`file`+`ref`, `template`, `component` (recorded), `remote` (recorded, not fetched by default), `trigger:include`, `spec:inputs` (keys + defaults; `$[[ inputs.x | expand_vars|… ]]` in paths), multi-document `spec:` / `---` files (max 2 docs like GitLab; 3+ → `invalid_config`), `include:rules` marked conditional. Cycles and depth limits are detected. `!reference` and YAML anchors are tolerated.

### Are components expanded?

No. A `component:` include is recorded as an edge with its name, version and pin state (visible in `what-uses`, `graph`, `audit`, HTML), but its content is not fetched. Jobs inside it are unknown, and `who-uses` / `impact` on the component's source files do not list these consumers.

### Why is a consumer missing?

Scan only sees projects you can read. Archived projects are skipped unless `--archived`. Unresolved `$variables` in include paths are recorded but not guessed — pass `--var` / `--vars-file` or `--expand-project-vars` for project CI variables. YAML `variables:` in the same file are never expanded (GitLab does not either). Commands warn when unresolved includes may hide consumers.

### What does scan exit code 3 mean?

A **partial** snapshot was written (`timeout`, `interrupted`, or `rate_limited`). `SIGINT`/`SIGTERM` cancel the scan context so a partial JSON is still written when listing already finished. Incomplete files are `not_scanned`, not HIGH broken includes. Set `CIROOTS_TOKEN` if anonymous gitlab.com rate-limits you; use `--timeout` to bound long group scans.

### Custom CA / self-signed GitLab?

`ciroots scan --ca-cert /path/to/ca.pem` or `CIROOTS_CA_CERT`.
