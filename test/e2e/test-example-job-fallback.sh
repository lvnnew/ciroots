#!/usr/bin/env bash
# Simulate ciroots-impact fallback when the snapshot artifact is missing.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
BIN="${CIROOTS_BIN:-$ROOT/bin/ciroots}"
ENV_FILE="$(dirname "$0")/.env.e2e"
# shellcheck disable=SC1090
set -a; source "$ENV_FILE"; set +a

WORKDIR="$(mktemp -d)"
trap 'rm -rf "$WORKDIR"' EXIT
cd "$WORKDIR"

# No artifact available → same branch as ExampleJob fallback.
set +e
curl -fsSL --header "JOB-TOKEN: fake" -o snapshot.json \
  "${CIROOTS_URL}/api/v4/projects/0/jobs/artifacts/main/raw/snapshot.json?job=ciroots-snapshot" 2>/dev/null
curl_rc=$?
set -e
if [[ $curl_rc -eq 0 ]]; then
  echo "unexpected: fake artifact download succeeded" >&2
  exit 1
fi
echo "snapshot artifact missing/expired — scanning now" >&2
"$BIN" scan --group "$CIROOTS_E2E_GROUP" --token "$CIROOTS_TOKEN" --url "$CIROOTS_URL" \
  -o snapshot.json --discover-templates=false
test -s snapshot.json
"$BIN" impact -s snapshot.json --project "$CIROOTS_E2E_TEMPLATES" \
  --files templates/docker-build.yml --format json >/dev/null
echo "OK: example-job fallback scan path"
