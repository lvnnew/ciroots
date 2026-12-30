#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"
docker compose up -d
echo "GitLab starting. Poll: curl -s -o /dev/null -w '%{http_code}\\n' http://localhost:8080/-/readiness"
echo "Then: python3 $ROOT/seed.py && make -C ../.. build && python3 $ROOT/verify.py"
