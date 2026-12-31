#!/usr/bin/env bash
# Prove ExampleJob checksum grep survives .tar.gz.sbom.json lines, then run install+version.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
BIN="${CIROOTS_BIN:-$ROOT/bin/ciroots}"
WORKDIR="$(mktemp -d)"
cleanup() { rm -rf "$WORKDIR"; kill "${SRV_PID:-0}" 2>/dev/null || true; }
trap cleanup EXIT

# Pin explicitly: non-release binaries resolve releases/latest and omit CIROOTS_VERSION.
VER="$("$BIN" impact --example-job --pin-version 0.1.0 | sed -n 's/.*CIROOTS_VERSION: "\([^"]*\)".*/\1/p' | head -1)"
test -n "$VER"
ARCH=amd64
ARCHIVE="ciroots_${VER}_linux_${ARCH}.tar.gz"
SUMS="ciroots_${VER}_checksums.txt"

mkdir -p "$WORKDIR/dist"
cp "$BIN" "$WORKDIR/ciroots"
tar czf "$WORKDIR/dist/$ARCHIVE" -C "$WORKDIR" ciroots
SUM="$(sha256sum "$WORKDIR/dist/$ARCHIVE" | awk '{print $1}')"
# Intentionally include an sbom line that would break substring grep -F " ${ARCHIVE}"
{
  echo "${SUM}  ${ARCHIVE}"
  echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef  ${ARCHIVE}.sbom.json"
} >"$WORKDIR/dist/$SUMS"

echo "Negative check: substring grep matches sbom too"
LINES="$(cd "$WORKDIR/dist" && grep -F " ${ARCHIVE}" "$SUMS" | wc -l | tr -d ' ')"
test "$LINES" = "2"
if (cd "$WORKDIR/dist" && grep -F " ${ARCHIVE}" "$SUMS" | sha256sum -c -) 2>/dev/null; then
  echo "FAIL: substring grep unexpectedly succeeded with sbom line" >&2
  exit 1
fi
echo "OK: substring grep fails with sbom (expected)"

echo "Positive check: exact end-anchor match"
(cd "$WORKDIR/dist" && grep -E "  ${ARCHIVE}$" "$SUMS" | sha256sum -c -)

PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$WORKDIR/dist" >/tmp/ciroots-dist-http.log 2>&1 &
SRV_PID=$!
sleep 0.4
curl -fsSL "http://127.0.0.1:${PORT}/$SUMS" >/dev/null

docker run --rm --add-host=host.docker.internal:host-gateway alpine:3.21 sh -c "
  set -e
  apk add --no-cache curl ca-certificates >/dev/null
  VER='$VER'; ARCH=amd64
  ARCHIVE=\"ciroots_\${VER}_linux_\${ARCH}.tar.gz\"
  SUMS=\"ciroots_\${VER}_checksums.txt\"
  BASE='http://host.docker.internal:${PORT}'
  curl -fsSL \"\${BASE}/\${ARCHIVE}\" -o \"/tmp/\${ARCHIVE}\"
  curl -fsSL \"\${BASE}/\${SUMS}\" -o \"/tmp/\${SUMS}\"
  (cd /tmp && grep -E \"  \${ARCHIVE}\$\" \"\${SUMS}\" | sha256sum -c -)
  tar xz -C /usr/local/bin -f \"/tmp/\${ARCHIVE}\" ciroots
  ciroots version
" || docker run --rm --network host alpine:3.21 sh -c "
  set -e
  apk add --no-cache curl ca-certificates >/dev/null
  VER='$VER'; ARCH=amd64
  ARCHIVE=\"ciroots_\${VER}_linux_\${ARCH}.tar.gz\"
  SUMS=\"ciroots_\${VER}_checksums.txt\"
  BASE='http://127.0.0.1:${PORT}'
  curl -fsSL \"\${BASE}/\${ARCHIVE}\" -o \"/tmp/\${ARCHIVE}\"
  curl -fsSL \"\${BASE}/\${SUMS}\" -o \"/tmp/\${SUMS}\"
  (cd /tmp && grep -E \"  \${ARCHIVE}\$\" \"\${SUMS}\" | sha256sum -c -)
  tar xz -C /usr/local/bin -f \"/tmp/\${ARCHIVE}\" ciroots
  ciroots version
"

echo "OK: example-job checksum+install with sbom line"
