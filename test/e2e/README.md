# ciroots e2e (self-managed GitLab CE)

Optional local end-to-end suite. **Not run in PR CI** (heavy: ~GitLab CE VM + seed).

## Quick start

```bash
# 1. Start GitLab CE (low-memory Omnibus)
docker compose -f test/e2e/docker-compose.yml up -d
# or: ./test/e2e/run-gitlab.sh

# 2. Wait until http://localhost:8080/-/readiness returns 200 (often 5–15 min)

# 3. Seed invented private groups/projects
python3 test/e2e/seed.py
# writes test/e2e/.env.e2e (tokens; gitignored)

# 4. Build ciroots and verify
make build
python3 test/e2e/verify.py
```

Tested image: `gitlab/gitlab-ce:18.6.8-ce.0`.

## What seed creates

| Item | Path / note |
|------|-------------|
| Groups | `acme`, `acme/platform`, `acme/apps` (private) |
| Templates | `acme/platform/ci-templates` with tags `v1.0.0`, branch `develop`, nested includes, globs, component, `spec:inputs` |
| Consumers | ~10 under `acme/apps/svc-*` (pinned/moving, local globs, `extends`, `!reference`, component, `trigger:include`, empty glob) |
| Custom CI path | `acme/apps/svc-payments` → `configs/payments.yml@acme/apps/ci-config-host:main` |
| No CI | `acme/apps/no-ci` |
| Archived | `acme/apps/legacy-svc` |
| Breaking MR | on templates: invalid `docker-build.yml` |
| Tokens | root PAT `read_api`, root PAT `api`, group access token |

## verify.py checks

- `scan` / `who-uses` / `what-uses` / `graph` / `impact` / `audit` / `report` / `version` / `--example-job`
- PAT `read_api` and group access token
- Cross-check consumer includes vs GitLab `POST /ci/lint` `merged_yaml`
- Confirms `read_api` cannot call `/ci/lint` (`api` scope required)
- Confirms linting the consumer’s current config does **not** reflect a template MR break unless include refs are rewritten

## Env

| Variable | Meaning |
|----------|---------|
| `CIROOTS_E2E_URL` | GitLab URL (default `http://localhost:8080`) |
| `CIROOTS_E2E_CONTAINER` | Docker name (`gitlab` / `ciroots-gitlab`) |
| `CIROOTS_BIN` | Path to `ciroots` binary |
