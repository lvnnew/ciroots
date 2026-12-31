#!/usr/bin/env python3
"""Exercise ciroots against seeded GitLab and cross-check with CI lint merged_yaml."""
from __future__ import annotations

import base64
import json
import os
import signal
import subprocess
import sys
import time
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


def run(cmd: list[str], env: dict | None = None) -> subprocess.CompletedProcess:
    e = os.environ.copy()
    if env:
        e.update(env)
    return subprocess.run(cmd, capture_output=True, text=True, env=e)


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
    tpl_id = env.get("CIROOTS_E2E_TEMPLATES_ID", "")
    snap = ROOT / "snapshot.json"
    snap_group = ROOT / "snapshot-group-token.json"

    r = run([bin, "version"])
    note("version", r.returncode == 0, r.stdout.strip().splitlines()[0] if r.stdout else r.stderr)

    r = run([bin, "scan", "--group", group, "--url", url, "--token", read_token, "-o", str(snap), "-v"])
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
        "scan includes consumers",
        sum(1 for p in projects if p.startswith("acme/apps/svc-")) >= 13,
        str(sorted(p for p in projects if "svc-" in p)),
    )

    orphan = [f for f in files if f.get("path") == "templates/unused-legacy.yml"]
    note("discover-templates registers unused-legacy.yml", len(orphan) >= 1, str(orphan[:1])[:120])

    broken_edges = [
        e
        for e in edges
        if e.get("from_project") == "acme/apps/svc-broken"
        and e.get("broken")
        and "does-not-exist" in str(e.get("to_path") or "")
    ]
    note("broken include marks consumer edge", len(broken_edges) >= 1, json.dumps(broken_edges[:1])[:180])

    input_edges = [
        e
        for e in edges
        if str(e.get("from") or "").endswith("templates/input-wrapper.yml")
        and e.get("to_path") == "templates/nested-child.yml"
        and not e.get("unresolved")
    ]
    note("$[[ inputs ]] include path resolved", len(input_edges) >= 1, json.dumps(input_edges[:1])[:180])

    # Multi-doc spec: --- body must expand $[[ inputs.which ]] (GitLab lint form).
    spec_edges = [
        e
        for e in edges
        if str(e.get("from") or "").endswith("templates/inputs-entry.yml")
        and e.get("to_path") == "templates/go-test.yml"
        and not e.get("unresolved")
        and not e.get("broken")
    ]
    note("multi-doc spec $[[ inputs ]] → go-test", len(spec_edges) >= 1, json.dumps(spec_edges[:1])[:180])

    dual_other = [
        e
        for e in edges
        if str(e.get("from") or "").endswith("templates/param-include.yml")
        and e.get("to_path") == "templates/other.yml"
        and not e.get("broken")
    ]
    dual_go = [
        e
        for e in edges
        if str(e.get("from") or "").endswith("templates/param-include.yml")
        and e.get("to_path") == "templates/go-test.yml"
        and not e.get("broken")
    ]
    note(
        "inputs cache: defaults + override both resolve",
        len(dual_other) >= 1 and len(dual_go) >= 1,
        f"other={len(dual_other)} go={len(dual_go)}",
    )

    # Full-group scan without --expand-project-vars cannot see LEAF_NAME; checked below.

    invalid_files = [
        f
        for f in files
        if f.get("path") == "templates/too-many-docs.yml" and f.get("invalid_config")
    ]
    invalid_outbound = [
        e
        for e in edges
        if str(e.get("from") or "").endswith("templates/too-many-docs.yml")
    ]
    note(
        "3+ YAML docs → invalid_config, no outbound edges",
        len(invalid_files) >= 1 and len(invalid_outbound) == 0,
        f"files={len(invalid_files)} outbound={len(invalid_outbound)}",
    )

    # Cross-check GitLab lint includes for svc-spec.
    code, file_body = api(
        api_token,
        "GET",
        f"/projects/{enc('acme/apps/svc-spec')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
    )
    if code == 200 and isinstance(file_body, dict):
        content = base64.b64decode(file_body["content"]).decode()
        valid, merged, errors = lint_merged(api_token, "acme/apps/svc-spec", content, "main")
        note("lint svc-spec valid", valid, str(errors)[:120])
        note(
            "lint merged contains go-test effect",
            valid and "go test" in merged.lower(),
            "merged_len=%d" % len(merged),
        )
    else:
        note("lint svc-spec valid", False, f"fetch CI HTTP {code}")
        note("lint merged contains go-test effect", False, "skipped")

    noci_files = [f for f in files if f.get("project") == "acme/apps/no-ci"]
    note(
        "no-ci project recorded",
        "acme/apps/no-ci" in projects
        and any(f.get("no_ci") is True for f in noci_files),
        f"noci_files={len(noci_files)} no_ci={any(f.get('no_ci') for f in noci_files)}",
    )

    pay_edges = [e for e in edges if e.get("from_project") == "acme/apps/svc-payments"]
    note("ci_config_path payments has edges", len(pay_edges) > 0, json.dumps(pay_edges[:2])[:200])

    kinds = {e.get("kind") for e in edges}
    note("has project edges", "project" in kinds, str(sorted(kinds)))
    note("has component edge (recorded)", "component" in kinds, str(sorted(kinds)))
    note("has trigger edge", "trigger" in kinds, str(sorted(kinds)))
    note("has local edges", "local" in kinds, str(sorted(kinds)))

    r = run([bin, "scan", "--group", group, "--url", url, "--token", group_token, "-o", str(snap_group)])
    note("scan (group access token)", r.returncode == 0)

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

    r = run([bin, "who-uses", f"{templates}:templates/docker-build.yml", "-s", str(snap)])
    note("who-uses docker-build", r.returncode == 0 and "svc-" in r.stdout, r.stdout[:180].replace("\n", " "))

    r = run([bin, "what-uses", "acme/apps/svc-api", "-s", str(snap)])
    note("what-uses svc-api", r.returncode == 0 and "go-test" in r.stdout, r.stdout[:180].replace("\n", " "))

    r = run([bin, "graph", "-s", str(snap), "--format", "mermaid"])
    out_l = r.stdout.lower()
    note("graph mermaid", r.returncode == 0 and ("flowchart" in out_l or "graph" in out_l))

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
    note(
        "impact --base/--head",
        r.returncode == 0 and ("ciroots impact" in r.stdout.lower() or "affected" in r.stdout.lower()),
    )

    r = run([bin, "impact", "--example-job"])
    # Non-release builds (make/go/snapshot) resolve releases/latest; never pin SNAPSHOT/git-describe.
    latest_ok = "releases/latest" in r.stdout and "SNAPSHOT" not in r.stdout
    pinned_hard = 'CIROOTS_VERSION: "' in r.stdout and "releases/latest" not in r.stdout
    note(
        "impact --example-job",
        r.returncode == 0
        and "go install" not in r.stdout
        and "uname -m" in r.stdout
        and "sha256sum" in r.stdout
        and 'grep -E "  ${ARCHIVE}$"' in r.stdout
        and "stage: test" in r.stdout
        and "stage: .pre" not in r.stdout
        and "stage: .post" not in r.stdout
        and 'CIROOTS_VERSION: "v' not in r.stdout
        and (latest_ok or pinned_hard),
        "latest-or-release-pin+exact-checksum",
    )
    r = run([bin, "impact", "--example-job", "--pin-version", "v0.1.0"])
    note(
        "impact --example-job --pin-version strips v",
        r.returncode == 0
        and 'CIROOTS_VERSION: "0.1.0"' in r.stdout
        and "releases/latest" not in r.stdout,
        r.stdout[r.stdout.find("CIROOTS_VERSION") : r.stdout.find("CIROOTS_VERSION") + 40] if "CIROOTS_VERSION" in r.stdout else r.stderr[:80],
    )

    r = run([bin, "audit", "-s", str(snap), "--format", "json"])
    note("audit", r.returncode in (0, 2))
    if r.returncode in (0, 2) and r.stdout.strip().startswith(("{", "[")):
        aud = json.loads(r.stdout)
        findings = aud.get("findings") if isinstance(aud, dict) else aud
        if not isinstance(findings, list):
            findings = []
        dup = False
        for f in findings:
            if "component" not in json.dumps(f).lower():
                continue
            proj = str(f.get("project") or "")
            ref = str(f.get("ref") or "")
            if "@" in proj and ref and ref in proj:
                dup = True
        note("component findings no version dup", not dup)
        unused = [f for f in findings if f.get("rule") == "unused-template-file"]
        note("unused-template-file fires", len(unused) >= 1, json.dumps(unused[:1])[:160])
        invalid_findings = [f for f in findings if f.get("rule") == "invalid-config"]
        note(
            "invalid-config audit finding",
            any(str(f.get("file") or "").endswith("too-many-docs.yml") for f in invalid_findings),
            json.dumps(invalid_findings[:1])[:160],
        )
        broken_consumer = [
            f
            for f in findings
            if f.get("rule") == "broken-include" and f.get("project") == "acme/apps/svc-broken"
        ]
        note("broken-include attributed to consumer", len(broken_consumer) >= 1, json.dumps(broken_consumer[:1])[:160])

    # Project CI variables require --expand-project-vars
    snap_vars = ROOT / "snapshot-expand-vars.json"
    r = run(
        [
            bin,
            "scan",
            "--project",
            "acme/apps/svc-vars",
            "--project",
            "acme/apps/svc-expand",
            "--project",
            templates,
            "--url",
            url,
            "--token",
            read_token,
            "--expand-project-vars",
            "-o",
            str(snap_vars),
        ],
    )
    note("scan --expand-project-vars", r.returncode == 0)
    if r.returncode == 0:
        vdata = json.loads(snap_vars.read_text())
        vedges = [
            e
            for e in vdata.get("edges", [])
            if e.get("from_project") == "acme/apps/svc-vars"
            and e.get("to_path") == "templates/go-test.yml"
            and not e.get("unresolved")
        ]
        note("project CI vars expand include", len(vedges) >= 1, json.dumps(vedges[:1])[:180])
        expand_edges = [
            e
            for e in vdata.get("edges", [])
            if str(e.get("from") or "").endswith("templates/expand-entry.yml")
            and e.get("to_path") == "templates/go-test.yml"
            and not e.get("unresolved")
            and not e.get("broken")
        ]
        literal_left = [
            e
            for e in vdata.get("edges", [])
            if str(e.get("from") or "").endswith("templates/expand-entry.yml")
            and "$LEAF_NAME" in str(e.get("to_path") or "")
        ]
        note(
            "expand_vars uses consumer project CI vars",
            len(expand_edges) >= 1 and len(literal_left) == 0,
            json.dumps(expand_edges[:1])[:180],
        )
        # Cross-check GitLab lint for the same consumer.
        code, file_body = api(
            api_token,
            "GET",
            f"/projects/{enc('acme/apps/svc-expand')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
        )
        if code == 200 and isinstance(file_body, dict):
            content = base64.b64decode(file_body["content"]).decode()
            valid, merged, errors = lint_merged(api_token, "acme/apps/svc-expand", content, "main")
            note("lint svc-expand expand_vars valid", valid, str(errors)[:120])
            note(
                "lint svc-expand merges go-test via LEAF_NAME",
                valid and "go test" in merged.lower(),
                "merged_len=%d" % len(merged),
            )
        else:
            note("lint svc-expand expand_vars valid", False, f"fetch CI HTTP {code}")
            note("lint svc-expand merges go-test via LEAF_NAME", False, "skipped")
    else:
        note("project CI vars expand include", False, "scan failed")
        note("expand_vars uses consumer project CI vars", False, "scan failed")
        note("lint svc-expand expand_vars valid", False, "scan failed")
        note("lint svc-expand merges go-test via LEAF_NAME", False, "scan failed")

    # SIGINT → partial snapshot (exit 3). Use concurrency 1 so the window is wide enough.
    partial = ROOT / "snapshot-partial.json"
    if partial.exists():
        partial.unlink()
    proc = subprocess.Popen(
        [
            bin,
            "scan",
            "--group",
            group,
            "--url",
            url,
            "--token",
            read_token,
            "-o",
            str(partial),
            "-v",
            "--concurrency",
            "1",
            "--discover-templates=false",
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
        bufsize=1,
    )
    # Interrupt as soon as project fetching starts (after listing).
    err_buf: list[str] = []
    sent = False
    deadline = time.time() + 45

    def _reader() -> None:
        assert proc.stderr is not None
        for line in proc.stderr:
            err_buf.append(line)
            if (not sent) and ("scanning " in line or "] " in line and "/" in line):
                break

    t = __import__("threading").Thread(target=_reader, daemon=True)
    t.start()
    while time.time() < deadline and proc.poll() is None and not sent:
        joined = "".join(err_buf)
        if "scanning " in joined or ("[" in joined and "/" in joined and "]" in joined):
            time.sleep(0.05)
            proc.send_signal(signal.SIGINT)
            sent = True
            break
        time.sleep(0.05)
    if not sent and proc.poll() is None:
        proc.send_signal(signal.SIGINT)
        sent = True
    try:
        out, err2 = proc.communicate(timeout=90)
    except subprocess.TimeoutExpired:
        proc.kill()
        out, err2 = proc.communicate()
    err = "".join(err_buf) + (err2 or "")
    note(
        "SIGINT writes partial snapshot",
        proc.returncode == 3 and partial.exists(),
        f"exit={proc.returncode} sent={sent} exists={partial.exists()} err={err[-220:]}",
    )
    if partial.exists():
        pdata = json.loads(partial.read_text())
        note(
            "partial meta.interrupted",
            pdata.get("meta", {}).get("partial") is True
            and "interrupt" in str(pdata.get("meta", {}).get("partial_reason") or "").lower(),
            json.dumps(pdata.get("meta", {}))[:160],
        )
    else:
        note("partial meta.interrupted", False, "no partial file")

    html = ROOT / "report.html"
    r = run([bin, "report", "-s", str(snap), "-o", str(html)])
    note("report html", r.returncode == 0 and html.stat().st_size > 1000)

    code, _ = api(api_token, "GET", f"/projects/{enc('acme/apps/svc-api')}")
    note("api get svc-api", code == 200)
    code, file_body = api(
        api_token,
        "GET",
        f"/projects/{enc('acme/apps/svc-api')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
    )
    if code == 200 and isinstance(file_body, dict):
        content = base64.b64decode(file_body["content"]).decode()
        valid, merged, errors = lint_merged(api_token, "acme/apps/svc-api", content, "main")
        note("lint svc-api valid", valid, str(errors)[:120])
        # Strict: merged YAML must include the included template body (go test script).
        note(
            "merged_yaml contains go-test include effect",
            valid and "go test" in merged.lower(),
            "merged_len=%d" % len(merged),
        )
        api_edges = [e for e in edges if e.get("from_project") == "acme/apps/svc-api"]
        expected_files = {"templates/go-test.yml", "templates/docker-build.yml"}
        got = {e.get("to_path") for e in api_edges if e.get("to_path")}
        note("ciroots edges match svc-api includes", expected_files <= got, f"got={got}")
    else:
        note("fetch svc-api CI", False, f"{code}")

    code, _ = api(
        read_token,
        "POST",
        f"/projects/{enc('acme/apps/svc-api')}/ci/lint",
        {"content": "job:\n  script: [echo]\n", "dry_run": True},
    )
    note("read_api cannot ci/lint (needs api scope)", code in (401, 403), f"HTTP {code}")
    code, body = api(
        api_token,
        "POST",
        f"/projects/{enc('acme/apps/svc-api')}/ci/lint",
        {"content": "job:\n  script: [echo]\n", "dry_run": True},
    )
    note(
        "api scope can ci/lint",
        code == 200 and isinstance(body, dict) and body.get("valid") is True,
        f"HTTP {code}",
    )

    mr_iid = env.get("CIROOTS_E2E_MR_IID", "")
    if mr_iid:
        code, file_body = api(
            api_token,
            "GET",
            f"/projects/{enc('acme/apps/svc-web')}/repository/files/{enc('.gitlab-ci.yml')}?ref=main",
        )
        if code == 200 and isinstance(file_body, dict):
            content = base64.b64decode(file_body["content"]).decode()
            valid_main, _, _ = lint_merged(api_token, "acme/apps/svc-web", content, "main")
            rewritten = content.replace("ref: main", "ref: break-docker-build")
            valid_mr, _, errs_mr = lint_merged(api_token, "acme/apps/svc-web", rewritten, "main")
            note("consumer lint on main still valid (MR invisible)", valid_main)
            note(
                "rewritten include ref surfaces MR break",
                valid_main and (not valid_mr),
                str(errs_mr)[:160],
            )

        # --comment-mr create then update (own note only)
        note_project = tpl_id or templates
        r1 = run(
            [
                bin,
                "impact",
                "--project",
                templates,
                "--files",
                "templates/docker-build.yml",
                "-s",
                str(snap),
                "--url",
                url,
                "--token",
                api_token,
                "--comment-mr",
                str(mr_iid),
                "--mr-project",
                str(note_project),
                "--format",
                "markdown",
            ],
        )
        created = r1.returncode == 0 and "created impact note" in r1.stderr
        updated_first = r1.returncode == 0 and "updated impact note" in r1.stderr
        note(
            "comment-mr create-or-update",
            r1.returncode == 0 and (created or updated_first),
            r1.stderr.strip()[:120],
        )
        r2 = run(
            [
                bin,
                "impact",
                "--project",
                templates,
                "--files",
                "templates/docker-build.yml",
                "-s",
                str(snap),
                "--url",
                url,
                "--token",
                api_token,
                "--comment-mr",
                str(mr_iid),
                "--mr-project",
                str(note_project),
                "--format",
                "markdown",
            ],
        )
        note(
            "comment-mr updates own note",
            r2.returncode == 0 and "updated impact note" in r2.stderr,
            r2.stderr.strip()[:120],
        )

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
