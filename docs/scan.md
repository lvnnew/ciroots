# scan

Fetch CI configs across a group (or project list) and write an offline JSON snapshot. All other commands read the snapshot — no API needed after scan.

## Live example

```bash
export CIROOTS_TOKEN=glpat-…   # scope: read_api
export CIROOTS_URL=https://gitlab.com

ciroots scan --group northwind -o snapshot.json -v
# wrote snapshot.json  projects=41 files=68 edges=97 …

ciroots scan --project northwind/ci-templates --project northwind/payments/payments-api -o snap.json
ciroots scan --local ./checkouts -o snap.json
```

## Flags

| Flag | Meaning |
|------|---------|
| `--group` | Group path; includes subgroups; paginated |
| `--project` | Repeatable `path_with_namespace` |
| `--local` | Directory of git checkouts (offline) |
| `--url` / `CIROOTS_URL` | GitLab base URL (self-managed or gitlab.com) |
| `--token` / `CIROOTS_TOKEN` | Personal/project/group access token |
| `--archived` | Include archived projects |
| `--concurrency` | Bounded parallel fetches (default 8) |
| `--fetch-remote` | Also download `remote:` includes (off by default) |
| `--timeout` | Overall deadline (e.g. `10m`); see [Timeout](#timeout) |
| `--var KEY=VALUE` | Known CI variable for include-path expansion (repeatable; values are never stored in the snapshot) |
| `--vars-file` | File of `KEY=VALUE` lines for the same purpose |
| `--expand-project-vars` | Opt-in: fetch **only** referenced project/group CI variables (never lists or stores others) |
| `--discover-templates` | Walk template repos for unreferenced YAML (default on; `--discover-templates=false` to disable) |
| `--template-project` | Explicit template project path to walk (repeatable) |
| `--ca-cert` / `CIROOTS_CA_CERT` | PEM CA bundle for TLS to self-signed GitLab |
| `-o` | Output path (default `snapshot.json`) |

Respects custom `ci_config_path` and rate-limit headers.

**Include path expansion:** predefined GitLab CI variables (`CI_SERVER_*`, `CI_PROJECT_*`, `CI_DEFAULT_BRANCH`, …), `$[[ inputs.x ]]` with GitLab input functions (`expand_vars`, `truncate`, `posix_escape`/`posix_quote`, `slugify`; unknown functions warn), optional `--var`/`--vars-file`, and opt-in `--expand-project-vars`. `expand_vars` resolves variables from the **including (consumer) project**, not the template project. Same file included with different effective inputs (or from different consumers) is expanded separately. Same-file YAML `variables:` are **not** expanded — GitLab does not use them for include paths either. Unresolved `$vars` leave an edge with `unresolved` names; `who-uses` / `impact` / the HTML report warn that they may hide consumers.

### Rate limits (HTTP 429)

Progress prints a single notice with the `Retry-After` wait. If that wait exceeds ~1 minute (or the remaining `--timeout`), scan stops instead of hanging:

- **While listing projects** — fails with a message to set `CIROOTS_TOKEN` for a higher quota
- **While fetching files** — writes a **partial** snapshot (`meta.partial_reason: rate_limited`)

### Timeout

A partial snapshot is written only after project listing succeeds:

- **While listing projects** — exit `1`, no snapshot: `scan timed out while listing projects (increase --timeout or narrow --group/--project)`
- **While fetching files** — writes a **partial** snapshot (`meta.partial_reason: timeout`), exit `3`

### Partial snapshots & exit codes

| Exit | Meaning |
|------|---------|
| `0` | Complete snapshot written |
| `1` | Hard failure: no snapshot written (includes rate limit or timeout while listing) |
| `2` | `--fail-on` threshold hit (audit) |
| `3` | Partial snapshot written (`timeout` / `interrupted` / `rate_limited`) |

Files cut off by timeout/interrupt/rate limit are marked `not_scanned` (not `broken`) and are excluded from HIGH broken-include findings. Audit / who-uses / impact / HTML show a partial banner.

**Privacy:** variable *values* and secrets from CI YAML are never stored — only structure (jobs, includes, extends, `!reference` targets, input *keys*).
