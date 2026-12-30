#!/usr/bin/env python3
"""Exercise ciroots against seeded GitLab and cross-check with CI lint merged_yaml."""
from __future__ import annotations

import json
import os
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent
ENV_FILE = ROOT / ".env.e2e"
REPORT: list[tuple[str, str, str]] = []  # name, status, detail


def load_env() -> dict[str, str]:
    if not ENV_FILE.exists():
        raise SystemExit(f"missing {ENV_FILE}; run seed.py first")
    out: dict[str, str] = {}
    for line in ENV_FILE.read_text().splitlines():
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        out[k] = v
        os.environ.setdefault(k, v)
    return out


def find_ciroots() -> str:
    for cand in (
        os.environ.get("CIROOTS_BIN"),
        str(ROOT.parents[1] / "bin" / "ciroots"),
        "ciroots",
    ):
        if not cand:
            continue
        if cand == "ciroots" or Path(cand).exists():
            return cand
    raise SystemExit("ciroots binary not found; make build && export CIROOTS_BIN=./bin/ciroots")


def note(name: str, ok: bool, detail: str = "") -> None:
    REPORT.append((name, "PASS" if ok else "FAIL", detail))
    mark = "PASS" if ok else "FAIL"
    print(f"[{mark}] {name}" + (f" — {detail}" if detail else ""), flush=True)


def run(cmd: list[str], env: dict | None = None, check: bool = False) -> subprocess.CompletedProcess:
    e = os.environ.copy()
    if env:
        e.update(env)
    return subprocess.run(cmd, capture_output=True, text=True, env=e, check=check)


def api(token: str, method: str, path: str, body: dict | None = None) -> tuple[int, object]:
    url = os.environ["CIROOTS_URL"].rstrip("/") + "/api/v4" + path
    data = None
    headers = {"PRIVATE-TOKEN": token, "Accept": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw = resp.read().decode()
            return resp.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as e:
        raw = e.read().decode()
        try:
            return e.code, json.loads(raw) if raw else {}
        except json.JSONDecodeError:
            return e.code, {"body": raw}


def enc(s: str) -> str:
    return urllib.parse.quote(s, safe="")


def lint_merged(token: str, project: str, content: str, ref: str = "main") -> tuple[bool, str, list]:
    code, body = api(
        token,
        "POST",
        f"/projects/{enc(project)}/ci/lint",
        {"content": content, "ref": ref, "dry_run": True, "include_merged_yaml": True},
    )
    if code >= 400:
        return False, "", [f"HTTP {code}: {body}"]
    assert isinstance(body, dict)
    return bool(body.get("valid")), str(body.get("merged_yaml") or ""), list(body.get("errors") or [])


def main() -> int:
    env = load_env()
    bin = find_ciroots()
    url = env["CIROOTS_URL"]
    read_token = env["CIROOTS_TOKEN"]
    api_token = env["CIROOTS_TOKEN_API"]
    group_token = env["CIROOTS_GROUP_TOKEN"]
    group = env["CIROOTS_E2E_GROUP"]
    templates = env["CIROOTS_E2E_TEMPLATES"]
    snap = ROOT / "snapshot.json"
    snap_group = ROOT / "snapshot-group-token.json"

    # --- version ---
    r = run([bin, "version"])
    note("version", r.returncode == 0, r.stdout.strip().splitlines()[0] if r.stdout else r.stderr)

    # --- scan with read_api PAT ---
    r = run(
        [bin, "scan", "--group", group, "--url", url, "--token", read_token, "-o", str(snap), "-v"],
    )
    note("scan (read_api PAT)", r.returncode == 0, r.stderr[-200:] if r.returncode else f"wrote {snap}")
    if r.returncode != 0:
        print(r.stdout, r.stderr)
        return 1

    data = json.loads(snap.read_text())
    projects = {p["path"] for p in data.get("projects", [])}
    edges = data.get("edges", [])
    files = data.get("files", [])

    note("scan sees templates project", templates in projects, templates)
    note("scan skips archived by default", "acme/apps/legacy-svc" not in projects)
    note(
        "scan includes ~10 consumers",
        sum(1 for p in projects if p.startswith("acme/apps/svc-")) >= 9,
        str(sorted(p for p in projects if "svc-" in p)),
    )

    # no_ci project should be present with no_ci / broken empty
    noci_files = [f for f in files if f.get("project_path") == "acme/apps/no-ci" or f.get("project") == "acme/apps/no-ci"]
    # ProjectPath field name
    noci = [f for f in files if "no-ci" in json.dumps(f)]
    note("no-ci project recorded", any("no-ci" in p for p in projects), f"noci_files={len(noci)}")

    # ci_config_path edge for payments
    pay_edges = [
        e
        for e in edges
        if e.get("from_project") == "acme/apps/svc-payments"
        or "payments" in str(e.get("from_project", ""))
    ]
    note("ci_config_path payments has edges", len(pay_edges) > 0, json.dumps(pay_edges[:2])[:200])

    # nested / glob / component / trigger kinds
    kinds = {e.get("kind") for e in edges}
    note("has project edges", "project" in kinds, str(sorted(kinds)))
    note("has component edge (recorded)", "component" in kinds, str(sorted(kinds)))
    note("has trigger edge", "trigger" in kinds or any(e.get("kind") == "trigger" for e in edges), str(sorted(kinds)))
    note(
        "has local edges",
        any(e.get("kind") == "local" for e in edges),
        str(sorted(kinds)),
    )

    # --- scan with group token ---
    r = run(
        [
            bin,
            "scan",
            "--group",
            group,
            "--url",
            url,
            "--token",
            group_token,
            "-o",
            str(snap_group),
        ],
    )
    note("scan (group access token)", r.returncode == 0)

    # --- archived scan ---
    r = run(
        [
            bin,
            "scan",
            "--group",
            group,
            "--archived",
            "--url",
            url,
            "--token",
            read_token,
            "-o",
            str(ROOT / "snapshot-archived.json"),
        ],
    )
    arch = json.loads((ROOT / "snapshot-archived.json").read_text()) if r.returncode == 0 else {}
    arch_paths = {p["path"] for p in arch.get("projects", [])}
    note("scan --archived includes legacy-svc", r.returncode == 0 and "acme/apps/legacy-svc" in arch_paths)

    # --- who-uses / what-uses / graph ---
    r = run([bin, "who-uses", f"{templates}:templates/docker-build.yml", "-s", str(snap)])
    note("who-uses docker-build", r.returncode == 0 and "svc-" in r.stdout, r.stdout[:180].replace("\n", " "))

    r = run([bin, "what-uses", "acme/apps/svc-api", "-s", str(snap)])
    note("what-uses svc-api", r.returncode == 0 and "go-test" in r.stdout, r.stdout[:180].replace("\n", " "))

    r = run([bin, "graph", "-s", str(snap), "--format", "mermaid"])
    note("graph mermaid", r.returncode == 0 and "flowchart" in r.stdout.lower() or "graph" in r.stdout.lower())

    # --- impact ---
    r = run(
        [
            bin,
            "impact",
            "--project",
            templates,
            "--files",
            "templates/docker-build.yml",
            "-s",
            str(snap),
            "--format",
            "json",
        ],
    )
    note("impact --files", r.returncode == 0)
    if r.returncode == 0:
        imp = json.loads(r.stdout)
        note("impact finds consumers", len(imp.get("affected", [])) >= 1, str(len(imp.get("affected", []))))

    r = run(
        [
            bin,
            "impact",
            "--project",
            templates,
            "--base",
            "v1.0.0",
            "--head",
            "main",
            "-s",
            str(snap),
            "--url",
            url,
            "--token",
            read_token,
            "--format",
            "markdown",
        ],
    )
    note("impact --base/--head", r.returncode == 0 and "ciroots impact" in r.stdout.lower() or "affected" in r.stdout.lower())

    r = run([bin, "impact", "--example-job"])
    note(
        "impact --example-job",
        r.returncode == 0
        and "go install" not in r.stdout
        and ("curl" in r.stdout or "ghcr.io" in r.stdout or "releases/download" in r.stdout),
        "pinned binary / no @latest",
    )

    # --- audit / report / demo ---
    r = run([bin, "audit", "-s", str(snap), "--format", "json"])
    note("audit", r.returncode in (0, 2))  # 2 = fail-on may not be set
    if r.returncode in (0, 2) and r.stdout.strip().startswith("{"):
        aud = json.loads(r.stdout)
        findings = aud.get("findings") or aud.get("Findings") or []
        if isinstance(aud, list):
            findings = aud
        # component findings should not duplicate @version in project+ref awkwardly
        comp_findings = [f for f in findings if "component" in json.dumps(f).lower()]
        dup = False
        for f in comp_findings:
            proj = str(f.get("project") or "")
            ref = str(f.get("ref") or "")
            msg = str(f.get("message") or "")
            if "@" in proj and ref and ref in proj:
                dup = True
            if msg.count("@") >= 2 and ref and ref in msg:
                # name@ver on ver → suspicious duplication
                if f"{ref}" in proj:
                    dup = True
        note("component findings no version dup", not dup, f"comp_findings={len(comp_findings)}")

    html = ROOT / "report.html"
    r = run([bin, "report", "-s", str(snap), "-o", str(html)])
    note("report html", r.returncode == 0 and html.stat().st_size > 1000)

    # --- merged_yaml cross-check for a consumer ---
    # Fetch consumer CI and ask GitLab lint for merged_yaml; ensure includes ciroots saw appear in merged content
    code, proj = api(api_token, "GET", f"/projects/{enc('acme/apps/svc-api')}")
    note("api get svc-api", code == 200)
    code, file_body = api(
        api_token,
        "GET",
        f"/projects/{enc('acme/apps/svc-api')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
    )
    if code == 200 and isinstance(file_body, dict):
        import base64

        content = base64.b64decode(file_body["content"]).decode()
        valid, merged, errors = lint_merged(api_token, "acme/apps/svc-api", content, "main")
        note("lint svc-api valid", valid, str(errors)[:120])
        # merged should mention jobs from includes
        note(
            "merged_yaml contains go-test include effect",
            "go test" in merged.lower() or ".go-test" in merged or "extends" in content,
            "merged_len=%d" % len(merged),
        )
        # Compare edge targets for svc-api with include paths in content
        api_edges = [e for e in edges if e.get("from_project") == "acme/apps/svc-api"]
        expected_files = {"templates/go-test.yml", "templates/docker-build.yml"}
        got = {e.get("to_path") for e in api_edges if e.get("to_path")}
        note("ciroots edges match svc-api includes", expected_files <= got, f"got={got}")
    else:
        note("fetch svc-api CI", False, f"{code}")

    # Scope check: read_api cannot POST ci/lint (expects 401/403)
    code, body = api(
        read_token,
        "POST",
        f"/projects/{enc('acme/apps/svc-api')}/ci/lint",
        {"content": "job:\n  script: [echo]\n", "dry_run": True},
    )
    note(
        "read_api cannot ci/lint (needs api scope)",
        code in (401, 403),
        f"HTTP {code}",
    )
    code, body = api(
        api_token,
        "POST",
        f"/projects/{enc('acme/apps/svc-api')}/ci/lint",
        {"content": "job:\n  script: [echo]\n", "dry_run": True},
    )
    note("api scope can ci/lint", code == 200 and isinstance(body, dict) and body.get("valid") is True, f"HTTP {code}")

    # --- MR impact: linting consumer default config does NOT see MR break ---
    mr_iid = env.get("CIROOTS_E2E_MR_IID", "")
    if mr_iid:
        # Consumer still lints valid against main templates
        code, file_body = api(
            api_token,
            "GET",
            f"/projects/{enc('acme/apps/svc-web')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
        )
        if code == 200 and isinstance(file_body, dict):
            import base64

            content = base64.b64decode(file_body["content"]).decode()
            valid_main, _, _ = lint_merged(api_token, "acme/apps/svc-web", content, "main")
            # Rewrite include ref main -> break-docker-build for docker-build only (naive)
            rewritten = content.replace("ref: main", "ref: break-docker-build")
            valid_mr, _, errs_mr = lint_merged(api_token, "acme/apps/svc-web", rewritten, "main")
            note("consumer lint on main still valid (MR invisible)", valid_main)
            note(
                "rewritten include ref surfaces MR break",
                valid_main and (not valid_mr),
                str(errs_mr)[:160],
            )

    # listing timeout message (short timeout against group — may or may not hit listing)
    r = run(
        [
            bin,
            "scan",
            "--group",
            group,
            "--url",
            url,
            "--token",
            read_token,
            "--timeout",
            "1ns",
            "-o",
            str(ROOT / "snap-timeout.json"),
        ],
    )
    combined = (r.stdout + r.stderr).lower()
    note(
        "listing/timeout clear message or partial",
        r.returncode in (1, 3)
        and (
            "timed out" in combined
            or "timeout" in combined
            or "deadline" in combined
            or "partial" in combined
        ),
        f"exit={r.returncode} msg={combined[:160]}",
    )

    print("\n=== Summary ===")
    fails = 0
    for name, status, detail in REPORT:
        if status != "PASS":
            fails += 1
        print(f"{status:4}  {name}" + (f"  ({detail})" if detail else ""))
    print(f"\n{len(REPORT) - fails}/{len(REPORT)} passed")
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
