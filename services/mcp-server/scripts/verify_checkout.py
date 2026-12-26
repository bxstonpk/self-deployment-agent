"""End-to-end verification of checkout_application (DEC-039) against a live
stack, through the real MCP server over stdio:

    docker compose up -d --build        # from the repo root
    cd services/mcp-server
    .venv/Scripts/python.exe scripts/verify_checkout.py

platform-api is restarted with a throwaway administrator and approver key
(so their refusal is checked against the real thing), and restarted
without them at the end. Don't run it alongside another script that
restarts platform-api. Checks:

  - the owner builds a Go application (v1) and deploys v2 to its dev copy
  - an employee who isn't on it gets UNAUTHORIZED from checkout_application,
    and nothing is written
  - the owner makes them a contributor; checkout_application then unpacks
    the newest build (the dev copy's v2), files identical to what was built,
    REVIEW.md found, role contributor
  - it refuses a folder that isn't empty, and checks out v1 by build_id
  - the administrator and the approver get 403 not_a_coworker; the owner
    gets the archive (200)
  - once their access is revoked, the contributor is refused again
  - each checkout is in the audit log as source.checkout
"""

from __future__ import annotations

import asyncio
import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

from mcp import ClientSession
from mcp.client.stdio import StdioServerParameters, stdio_client

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "services" / "platform-api" / "scripts"))
from platform_auth import api_key_for, call  # noqa: E402

from mcp_server import approver  # noqa: E402

BASE = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
SUFFIX = uuid.uuid4().hex[:5]
OWNER, MATE, ADMIN, APPROVER = (f"co-{r}-{SUFFIX}@sti-th.com" for r in ("owner", "mate", "admin", "approver"))
_failures: list[str] = []

MAIN_GO = '''package main

import (
	"fmt"
	"net/http"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "%s") })
	http.ListenAndServe(":8080", nil)
}
'''


def _check(cond, msg):
    print(("OK:   " if cond else "FAIL: ") + msg, flush=True)
    if not cond:
        _failures.append(msg)
    return cond


def _restart(extra: dict[str, str]) -> None:
    subprocess.run(["docker", "compose", "up", "-d", "--force-recreate", "platform-api"], cwd=REPO,
                   env={**os.environ, **extra}, capture_output=True, check=True)
    for _ in range(90):
        try:
            urllib.request.urlopen(BASE + "/healthz", timeout=5)
            return
        except Exception:
            time.sleep(1)
    raise SystemExit("platform-api did not come back")


def _files(version: str) -> dict[str, str]:
    return {
        "api/main.go": MAIN_GO % version,
        "api/go.mod": "module checkoutcheck\n\ngo 1.25\n",
        "REVIEW.md": f"# Review\n\nWorkflow: GET / answers {version}.\nFiles: api/main.go, api/go.mod.\n",
    }


def _archive(files: dict[str, str]) -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for name, content in files.items():
            data = content.encode()
            info = tarfile.TarInfo(name)
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
    return buf.getvalue()


def _raw(method, path, token, data=None, timeout=900):
    req = urllib.request.Request(f"{BASE}{path}", data=data, method=method,
                                 headers={"Authorization": f"Bearer {token}", "Content-Type": "application/gzip"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def _credentials(tmp: Path, email: str, key: str) -> Path:
    path = tmp / f"{email}.json"
    path.write_text(json.dumps({"platform_url": BASE, "api_key": key, "email": email, "key_id": "",
                                "key_name": "checkout verify", "expires_at": ""}))
    return path


async def _checkout(creds: Path, args: dict) -> dict:
    params = StdioServerParameters(command=sys.executable, args=["-m", "mcp_server.server"], env={
        **os.environ, "PLATFORM_API_BASE_URL": BASE, "COMPANY_DEPLOY_CREDENTIALS": str(creds)})
    async with stdio_client(params) as (read, write):
        async with ClientSession(read, write) as s:
            await s.initialize()
            tools = {t.name for t in (await s.list_tools()).tools}
            if "checkout_application" not in tools:
                return {"status": "error", "error": {"code": "NO_TOOL"}}
            return (await s.call_tool("checkout_application", args)).structured_content or {}


def _tree(root: Path) -> dict[str, str]:
    """The checked-out source: not the folder's own record (.company-deploy/,
    DEC-040) nor the deployment.yaml written from the platform's copy."""
    return {p.relative_to(root).as_posix(): p.read_text() for p in root.rglob("*")
            if p.is_file() and ".company-deploy" not in p.parts and p.name != "deployment.yaml"}


def _code(result: dict) -> str:
    return (result.get("error") or {}).get("code", "")


async def main() -> int:
    tmp = Path(tempfile.mkdtemp(prefix="checkout-"))
    key_line = approver.public_key_line(APPROVER, approver.generate(tmp / "approver.pem", b"throwaway-passphrase"))
    _restart({"PLATFORM_ADMIN_EMAILS": ADMIN, "PLATFORM_APPROVER_KEYS": key_line})
    owner = api_key_for(BASE, OWNER, "checkout verify (owner)")
    app_id = None
    try:
        mate = api_key_for(BASE, MATE, "checkout verify (co-worker)")
        admin = api_key_for(BASE, ADMIN, "checkout verify (admin)")
        approver_key = api_key_for(BASE, APPROVER, "checkout verify (approver)")
        mate_creds = _credentials(tmp, MATE, mate)
        print(f"=== checkout against {BASE} ===", flush=True)

        print("\n--- the owner builds v1 and puts v2 on the dev copy ---", flush=True)
        _, deps = call(BASE, "GET", "/departments", token=owner)
        dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
        name = f"co-{SUFFIX}"
        yaml = f"app:\n  name: {name}\n  owner: IT\nservices:\n  api:\n    runtime: go\n    port: 8080\nscaling:\n  min: 1\n"
        status, app = call(BASE, "POST", "/applications", {"name": name, "description": "checkout",
                                                          "owning_department_id": dept, "deployment_yaml_draft": yaml}, token=owner)
        if status != 201:
            raise SystemExit(f"register: {status} {app}")
        app_id = app["id"]
        call(BASE, "PUT", f"/applications/{app_id}/profile", {"purpose": "checkout verification",
                                                               "handles_personal_data": False}, token=owner)
        call(BASE, "POST", f"/applications/{app_id}/validate", token=owner)
        status, body = _raw("POST", f"/applications/{app_id}/build", owner, _archive(_files("v1")))
        if status >= 300:
            raise SystemExit(f"build: {status} {body[:300]!r}")
        _, v1 = call(BASE, "GET", f"/applications/{app_id}/builds/latest", token=owner)
        _, dep = call(BASE, "POST", f"/applications/{app_id}/deploy", {"environment": "dev"}, token=owner)
        _check(dep.get("status") == "running", f"v1 deployed ({dep.get('status')})")
        status, body = _raw("POST", f"/applications/{app_id}/dev", owner, _archive(_files("v2")))
        _check(status == 200, f"v2 deployed to the dev copy ({status})")

        print("\n--- not on the application yet ---", flush=True)
        first = tmp / "mate" / name
        result = await _checkout(mate_creds, {"application_id": app_id, "project_path": str(first)})
        _check(result.get("status") == "error" and _code(result) == "UNAUTHORIZED",
               f"checkout_application refuses an employee who isn't on it ({_code(result)})")
        _check(not first.exists() or not any(first.iterdir()), "and writes nothing")

        print("\n--- made a contributor ---", flush=True)
        status, grant = call(BASE, "POST", f"/applications/{app_id}/owners",
                             {"email": MATE, "ownership_role": "technical"}, token=owner)
        _check(status in (200, 201), f"the owner adds them as a contributor ({status})")
        result = await _checkout(mate_creds, {"application_id": app_id, "project_path": str(first)})
        data = result.get("data") or {}
        _check(result.get("status") == "success", f"checkout_application succeeds ({_code(result) or 'ok'})")
        _check(data.get("application_id") == app_id and data.get("application_name") == name,
               f"names the application, not the dev copy ({data.get('application_name')})")
        _check(data.get("from_dev_copy") is True and data.get("your_role") == "contributor",
               f"newest build is the dev copy's; role contributor ({data.get('from_dev_copy')}, {data.get('your_role')})")
        _check(first.exists() and _tree(first) == _files("v2"), f"the files are exactly v2's ({sorted(_tree(first)) if first.exists() else []})")
        _check(data.get("has_review_document") is True, "REVIEW.md is found")
        state = json.loads((first / ".company-deploy" / "project.json").read_text())
        _check(state.get("application_id") == app_id and state.get("base_build_id") == data.get("build_id"),
               "the folder records which application and build it is")
        _check((first / "deployment.yaml").is_file() and name in (first / "deployment.yaml").read_text(),
               "deployment.yaml is written from the platform's copy")
        again = await _checkout(mate_creds, {"application_id": app_id, "project_path": str(first)})
        _check(again.get("status") == "error", f"a folder that isn't empty is refused ({_code(again)})")
        older = tmp / "mate" / f"{name}-v1"
        result = await _checkout(mate_creds, {"application_id": app_id, "project_path": str(older), "build_id": v1["id"]})
        _check(result.get("status") == "success" and older.exists() and _tree(older) == _files("v1")
               and (result.get("data") or {}).get("from_dev_copy") is False, "build_id checks out v1")

        print("\n--- who else may pull it ---", flush=True)
        for who, token in (("the administrator", admin), ("the approver", approver_key)):
            status, body = _raw("GET", f"/applications/{app_id}/checkout", token, timeout=60)
            code = json.loads(body or b"{}").get("error", {}).get("code") if status != 200 else ""
            _check(status == 403 and code == "not_a_coworker", f"{who} is refused ({status} {code})")
        status, body = _raw("GET", f"/applications/{app_id}/checkout", owner, timeout=60)
        _check(status == 200 and len(body) > 0, f"the owner gets the archive ({status}, {len(body)} bytes)")

        print("\n--- access revoked ---", flush=True)
        status, _ = call(BASE, "DELETE", f"/applications/{app_id}/owners/{grant.get('user_id')}", token=owner)
        _check(status in (200, 204), f"the owner revokes it ({status})")
        result = await _checkout(mate_creds, {"application_id": app_id, "project_path": str(tmp / "mate" / "after")})
        _check(_code(result) == "UNAUTHORIZED", f"the former contributor is refused ({_code(result)})")

        print("\n--- the audit log ---", flush=True)
        _, log = call(BASE, "GET", f"/audit-log?action=source.checkout&resource_id={app_id}", token=owner)
        entries = log.get("entries", [])
        _check(len(entries) == 3, f"three checkouts recorded as source.checkout (2 by the contributor, 1 by the owner): {len(entries)}")
    finally:
        if app_id:
            call(BASE, "POST", f"/applications/{app_id}/suspend", token=owner)
            call(BASE, "POST", f"/applications/{app_id}/archive", token=owner)
            call(BASE, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=owner)
        _restart({})

    print()
    if _failures:
        print(f"{len(_failures)} check(s) failed")
        return 1
    print("all checks passed")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
