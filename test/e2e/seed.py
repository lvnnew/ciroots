#!/usr/bin/env python3
"""Seed local GitLab CE with invented private groups/projects for ciroots e2e."""
from __future__ import annotations

import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent
FIX = ROOT / "fixtures"
URL = os.environ.get("CIROOTS_E2E_URL", "http://localhost:8080").rstrip("/")
OUT_ENV = ROOT / ".env.e2e"
BREAK_NAME = "docker-build.BREAK.yml"


def find_container() -> str:
    if os.environ.get("CIROOTS_E2E_CONTAINER"):
        return os.environ["CIROOTS_E2E_CONTAINER"]
    for name in ("gitlab", "ciroots-gitlab"):
        r = subprocess.run(
            ["sudo", "docker", "inspect", name],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        if r.returncode == 0:
            return name
    raise SystemExit("no GitLab container found (set CIROOTS_E2E_CONTAINER)")


def wait_gitlab() -> None:
    print(f"waiting for GitLab at {URL} …", flush=True)
    # Prefer /-/health; some Omnibus+port-map setups 404 readiness on the published URL
    # while /users/sign_in already serves 200.
    candidates = ("/-/health", "/-/readiness", "/users/sign_in", "/api/v4/version")
    for _ in range(120):
        for path in candidates:
            try:
                with urllib.request.urlopen(f"{URL}{path}", timeout=5) as resp:
                    if resp.status in (200, 401, 302):
                        # Prefer a cheap API check; fall back to rails only if needed later.
                        try:
                            with urllib.request.urlopen(f"{URL}/api/v4/version", timeout=5) as v:
                                if v.status == 200:
                                    print("GitLab ready", flush=True)
                                    return
                        except Exception:
                            print("GitLab ready", flush=True)
                            return
            except Exception:
                continue
        time.sleep(10)
    raise SystemExit("GitLab not ready")


def rails(code: str) -> str:
    c = find_container()
    for _ in range(60):
        r = subprocess.run(
            ["sudo", "docker", "exec", c, "gitlab-rails", "runner", "puts User.count"],
            capture_output=True,
            text=True,
        )
        if r.returncode == 0:
            break
        time.sleep(10)
    r = subprocess.run(
        ["sudo", "docker", "exec", c, "gitlab-rails", "runner", code],
        capture_output=True,
        text=True,
    )
    if r.returncode != 0:
        raise SystemExit(f"rails runner failed: {r.stderr or r.stdout}")
    lines = [ln.strip() for ln in r.stdout.splitlines() if ln.strip()]
    return lines[-1] if lines else ""


def mint_token(scopes: list[str], name: str) -> str:
    scope_lit = "[" + ", ".join(f'"{s}"' for s in scopes) + "]"
    return rails(
        f"""
u = User.find_by_username('root')
t = u.personal_access_tokens.create!(
  name: '{name}-' + Time.now.to_i.to_s,
  scopes: {scope_lit},
  expires_at: 30.days.from_now
)
puts t.token
"""
    )


class API:
    def __init__(self, token: str):
        self.token = token

    def call(self, method: str, path: str, body: dict | None = None) -> tuple[int, object]:
        data = None
        headers = {"PRIVATE-TOKEN": self.token, "Accept": "application/json"}
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(
            f"{URL}/api/v4{path}", data=data, headers=headers, method=method
        )
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                raw = resp.read().decode()
                return resp.status, json.loads(raw) if raw else {}
        except urllib.error.HTTPError as e:
            raw = e.read().decode()
            try:
                parsed = json.loads(raw) if raw else {}
            except json.JSONDecodeError:
                parsed = {"body": raw}
            return e.code, parsed

    def get(self, path: str) -> object:
        code, body = self.call("GET", path)
        if code >= 400:
            raise SystemExit(f"GET {path} -> {code}: {body}")
        return body

    def enc(self, s: str) -> str:
        return urllib.parse.quote(s, safe="")


def ensure_group(api: API, path: str, name: str, parent_id: int | None = None, full: str = "") -> int:
    body: dict = {"name": name, "path": path, "visibility": "private"}
    if parent_id is not None:
        body["parent_id"] = parent_id
    code, resp = api.call("POST", "/groups", body)
    if code == 201:
        return int(resp["id"])  # type: ignore[index]
    full = full or path
    g = api.get(f"/groups/{api.enc(full)}")
    return int(g["id"])  # type: ignore[index]


def ensure_project(api: API, path: str, name: str, namespace_id: int, pwn: str) -> int:
    code, resp = api.call(
        "POST",
        "/projects",
        {
            "name": name,
            "path": path,
            "namespace_id": namespace_id,
            "visibility": "private",
            "initialize_with_readme": False,
        },
    )
    if code == 201:
        return int(resp["id"])  # type: ignore[index]
    p = api.get(f"/projects/{api.enc(pwn)}")
    return int(p["id"])  # type: ignore[index]


def bootstrap_main(api: API, project_id: int) -> None:
    code, _ = api.call(
        "POST",
        f"/projects/{project_id}/repository/files/README.md",
        {"branch": "main", "content": "seed\n", "commit_message": "init"},
    )
    if code not in (201, 400):
        # 400 usually means file exists
        pass


def unprotect_branch(api: API, project_id: int, branch: str) -> None:
    api.call("DELETE", f"/projects/{project_id}/protected_branches/{api.enc(branch)}")
    code, body = api.call("GET", f"/projects/{project_id}/protected_branches")
    if code == 200 and isinstance(body, list):
        for pb in body:
            name = pb.get("name") if isinstance(pb, dict) else None
            if name:
                api.call("DELETE", f"/projects/{project_id}/protected_branches/{api.enc(name)}")


def relax_default_branch_protection() -> None:
    """Once per seed: allow maintainers to push to default branches."""
    rails(
        """
s = ApplicationSetting.current
begin
  s.update!(default_branch_protection: 0)
rescue StandardError
end
if s.respond_to?(:default_branch_protection_defaults=)
  s.default_branch_protection_defaults = {
    allowed_to_push: [{ access_level: 30 }],
    allowed_to_merge: [{ access_level: 30 }],
    allow_force_push: true
  }
  s.save!
end
puts 'ok'
"""
    )


def commit_dir(api: API, project_id: int, branch: str, start: Path) -> None:
    actions = []
    for f in sorted(start.rglob("*")):
        if not f.is_file():
            continue
        if BREAK_NAME in f.name:
            continue
        rel = str(f.relative_to(start)).replace("\\", "/")
        actions.append(
            {"action": "create", "file_path": rel, "content": f.read_text(encoding="utf-8")}
        )
    if not actions:
        return
    code, resp = api.call(
        "POST",
        f"/projects/{project_id}/repository/commits",
        {"branch": branch, "commit_message": "seed initial", "actions": actions},
    )
    if code == 201:
        return
    # Re-seed: try all-update, then create-only for files that do not exist yet.
    unprotect_branch(api, project_id, branch)
    for a in actions:
        a["action"] = "update"
    code, resp = api.call(
        "POST",
        f"/projects/{project_id}/repository/commits",
        {"branch": branch, "commit_message": "seed update", "actions": actions},
    )
    if code == 201:
        return
    # Create missing files (new fixtures) one-by-one; ignore "already exists".
    for a in actions:
        a_create = {**a, "action": "create"}
        code_i, resp_i = api.call(
            "POST",
            f"/projects/{project_id}/repository/commits",
            {"branch": branch, "commit_message": f"seed add {a['file_path']}", "actions": [a_create]},
        )
        if code_i == 201:
            continue
        msg = str(resp_i).lower()
        if code_i == 400 and ("already" in msg or "exists" in msg):
            a_upd = {**a, "action": "update"}
            code_u, resp_u = api.call(
                "POST",
                f"/projects/{project_id}/repository/commits",
                {"branch": branch, "commit_message": f"seed upd {a['file_path']}", "actions": [a_upd]},
            )
            if code_u == 201:
                continue
            # Content unchanged is fine.
            if code_u == 400:
                continue
            raise SystemExit(f"commit failed project={project_id} file={a['file_path']} {code_u}: {resp_u}")
        if code_i == 400:
            continue
        raise SystemExit(f"commit failed project={project_id} file={a['file_path']} {code_i}: {resp_i}")


def tag(api: API, project_id: int, name: str) -> None:
    api.call(
        "POST",
        f"/projects/{project_id}/repository/tags",
        {"tag_name": name, "ref": "main"},
    )


def main() -> None:
    wait_gitlab()
    print("relaxing default branch protection…", flush=True)
    relax_default_branch_protection()
    print("minting tokens…", flush=True)
    api_token = mint_token(["api", "read_api", "read_repository", "write_repository"], "ciroots-e2e-api")
    read_token = mint_token(["read_api"], "ciroots-e2e-read")
    api = API(api_token)

    print("creating groups…", flush=True)
    acme = ensure_group(api, "acme", "Acme", full="acme")
    platform = ensure_group(api, "platform", "Platform", parent_id=acme, full="acme/platform")
    apps = ensure_group(api, "apps", "Apps", parent_id=acme, full="acme/apps")

    print("creating projects…", flush=True)
    tpl = ensure_project(api, "ci-templates", "ci-templates", platform, "acme/platform/ci-templates")
    host = ensure_project(api, "ci-config-host", "ci-config-host", apps, "acme/apps/ci-config-host")
    noci = ensure_project(api, "no-ci", "no-ci", apps, "acme/apps/no-ci")
    arch = ensure_project(api, "legacy-svc", "legacy-svc", apps, "acme/apps/legacy-svc")

    consumers = {}
    for svc in (
        "svc-api",
        "svc-web",
        "svc-worker",
        "svc-batch",
        "svc-mobile",
        "svc-docs",
        "svc-payments",
        "svc-ops",
        "svc-tools",
        "svc-gateway",
        "svc-inputs",
        "svc-broken",
        "svc-vars",
        "svc-spec",
        "svc-dual-inputs",
        "svc-invalid",
        "svc-expand",
    ):
        consumers[svc] = ensure_project(api, svc, svc, apps, f"acme/apps/{svc}")

    print("seeding trees…", flush=True)
    # Archived projects reject pushes — unarchive temporarily for re-seed.
    api.call("POST", f"/projects/{arch}/unarchive")
    for pid, directory in (
        (tpl, FIX / "ci-templates"),
        (host, FIX / "ci-config-host"),
        (noci, FIX / "no-ci"),
        (arch, FIX / "archived"),
    ):
        bootstrap_main(api, pid)
        commit_dir(api, pid, "main", directory)

    for svc, pid in consumers.items():
        bootstrap_main(api, pid)
        commit_dir(api, pid, "main", FIX / "consumers" / svc)

    print("tags/branches…", flush=True)
    tag(api, tpl, "v1.0.0")
    api.call(
        "POST",
        f"/projects/{tpl}/repository/branches",
        {"branch": "develop", "ref": "main"},
    )

    print("ci_config_path for payments…", flush=True)
    code, resp = api.call(
        "PUT",
        f"/projects/{consumers['svc-payments']}",
        {"ci_config_path": "configs/payments.yml@acme/apps/ci-config-host:main"},
    )
    if code >= 400:
        raise SystemExit(f"ci_config_path failed {code}: {resp}")

    print("project CI variables for svc-vars…", flush=True)
    for key, value in (
        ("PROJ_TPL", "acme/platform/ci-templates"),
        ("PROJ_FILE", "templates/go-test.yml"),
        ("PROJ_REF", "main"),
    ):
        code, resp = api.call(
            "POST",
            f"/projects/{consumers['svc-vars']}/variables",
            {"key": key, "value": value, "protected": False, "masked": False},
        )
        if code == 400 and isinstance(resp, dict) and "has already been taken" in str(resp).lower():
            api.call(
                "PUT",
                f"/projects/{consumers['svc-vars']}/variables/{key}",
                {"value": value},
            )
        elif code >= 400 and code != 201:
            # 201 created; some GitLab versions return 200 on update path only
            if code != 200:
                print(f"warn: set variable {key}: HTTP {code} {resp}", flush=True)

    print("project CI variable LEAF_NAME for svc-expand…", flush=True)
    code, resp = api.call(
        "POST",
        f"/projects/{consumers['svc-expand']}/variables",
        {"key": "LEAF_NAME", "value": "go-test", "protected": False, "masked": False},
    )
    if code == 400 and isinstance(resp, dict) and "has already been taken" in str(resp).lower():
        api.call(
            "PUT",
            f"/projects/{consumers['svc-expand']}/variables/LEAF_NAME",
            {"value": "go-test"},
        )
    elif code >= 400 and code != 201:
        if code != 200:
            raise SystemExit(f"LEAF_NAME var failed {code}: {resp}")

    print("archive legacy-svc…", flush=True)
    api.call("POST", f"/projects/{arch}/archive")

    print("breaking MR…", flush=True)
    broken = (FIX / "ci-templates/templates" / BREAK_NAME).read_text(encoding="utf-8")
    code, resp = api.call(
        "POST",
        f"/projects/{tpl}/repository/commits",
        {
            "branch": "break-docker-build",
            "start_branch": "main",
            "commit_message": "break docker-build template",
            "actions": [
                {
                    "action": "update",
                    "file_path": "templates/docker-build.yml",
                    "content": broken,
                }
            ],
        },
    )
    if code not in (201, 400):
        # branch may already exist — try update on branch
        api.call(
            "POST",
            f"/projects/{tpl}/repository/commits",
            {
                "branch": "break-docker-build",
                "commit_message": "break docker-build template",
                "actions": [
                    {
                        "action": "update",
                        "file_path": "templates/docker-build.yml",
                        "content": broken,
                    }
                ],
            },
        )
    code, mr = api.call(
        "POST",
        f"/projects/{tpl}/merge_requests",
        {
            "source_branch": "break-docker-build",
            "target_branch": "main",
            "title": "Break docker-build template",
        },
    )
    mr_iid = mr.get("iid", "") if isinstance(mr, dict) else ""
    if code == 409 or (isinstance(mr, dict) and not mr_iid):
        mrs = api.get(f"/projects/{tpl}/merge_requests?source_branch=break-docker-build")
        if isinstance(mrs, list) and mrs:
            mr_iid = mrs[0]["iid"]

    print("group access token…", flush=True)
    # GitLab caps PAT/group-token expiry (often ≤ 365 days from today).
    exp = time.strftime("%Y-%m-%d", time.gmtime(time.time() + 60 * 60 * 24 * 180))
    code, gtok = api.call(
        "POST",
        f"/groups/{acme}/access_tokens",
        {
            "name": f"ciroots-e2e-group-{int(time.time())}",
            "scopes": ["api", "read_api"],
            "access_level": 40,
            "expires_at": exp,
        },
    )
    if code == 201 and isinstance(gtok, dict) and gtok.get("token"):
        group_token = gtok["token"]
    else:
        print(f"group token API {code}: {gtok}; falling back to rails…", flush=True)
        group_token = rails(
            f"""
g = Group.find({acme})
# Resource access tokens for groups (GitLab 15+)
bot = Users::ResourceAccessTokens::CreateService.new(
  User.find_by_username('root'), g,
  {{ name: 'ciroots-e2e-group', scopes: %w[api read_api], access_level: Gitlab::Access::MAINTAINER, expires_at: {180}.days.from_now }}
).execute
raise bot.message unless bot.success?
puts bot.payload[:access_token].token
"""
        )

    OUT_ENV.write_text(
        f"""CIROOTS_E2E_URL={URL}
CIROOTS_URL={URL}
CIROOTS_TOKEN={read_token}
CIROOTS_TOKEN_API={api_token}
CIROOTS_GROUP_TOKEN={group_token}
CIROOTS_E2E_GROUP=acme
CIROOTS_E2E_TEMPLATES=acme/platform/ci-templates
CIROOTS_E2E_MR_IID={mr_iid}
CIROOTS_E2E_TEMPLATES_ID={tpl}
""",
        encoding="utf-8",
    )
    OUT_ENV.chmod(0o600)
    print(f"wrote {OUT_ENV}", flush=True)
    print("seed complete", flush=True)


if __name__ == "__main__":
    main()
