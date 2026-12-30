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
| `-o` | Output path (default `snapshot.json`) |

Respects custom `ci_config_path`, rate-limit headers, and retries on 429/5xx.

**Privacy:** variable *values* and secrets from CI YAML are never stored — only structure (jobs, includes, extends, `!reference` targets, input *keys*).
