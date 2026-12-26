"""End-to-end verification of working together (DEC-040) against a live
stack: two employees, each with the real MCP server over stdio and their
own project folder, on one Go application's dev copy.

    docker compose up -d --build        # from the repo root
    cd services/mcp-server
    .venv/Scripts/python.exe scripts/verify_coworking.py

Doesn't restart platform-api. Takes a few minutes (five real Go builds).
Checks:

  - the owner deploys v1 from their folder, which records its build
  - the owner adds a contributor, who checks it out and sees the owner's
    request for them (get_requests), takes it, changes the greeting and
    deploys; the owner is notified of the new version; the request is done
  - the owner's folder is now behind: their deploy is refused (CONFLICT,
    naming the contributor), nothing built; sync_application merges the
    contributor's line with the owner's own change to another line; the
    deploy then serves both (through the gateway)
  - both change the same line: the second deploy is refused, the sync
    reports a conflict with the other's version under
    .company-deploy/conflicts/, deploys are refused until it is resolved;
    resolved, the merged greeting is served
  - an upload naming no starting point while someone else made the newest
    version is refused (409 newer_version)
  - someone who doesn't work on it can't read where it stands or raise a
    request
  - the requests are in the audit log
"""

from __future__ import annotations

import asyncio
import io
import json
import os
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from contextlib import AsyncExitStack
from pathlib import Path

from mcp import ClientSession
from mcp.client.stdio import StdioServerParameters, stdio_client

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "services" / "platform-api" / "scripts"))
from platform_auth import api_key_for, call  # noqa: E402

BASE = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
GATEWAY = os.environ.get("GATEWAY_URL", "http://localhost:8098")
SUFFIX = uuid.uuid4().hex[:5]
OWNER, MATE, STRANGER = (f"cw-{r}-{SUFFIX}@sti-th.com" for r in ("owner", "mate", "stranger"))
_failures: list[str] = []

MAIN_GO = '''// leave checker
package main

import (
	"fmt"
	"net/http"
)

const greeting = "v1"

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, greeting) })
	http.ListenAndServe(":8080", nil)
}
'''


def _check(cond, msg):
    print(("OK:   " if cond else "FAIL: ") + msg, flush=True)
    if not cond:
        _failures.append(msg)
    return cond


def _credentials(tmp: Path, email: str, key: str) -> Path:
    path = tmp / f"{email}.json"
    path.write_text(json.dumps({"platform_url": BASE, "api_key": key, "email": email, "key_id": "",
                                "key_name": "coworking verify", "expires_at": ""}))
    return path


async def _session(stack: AsyncExitStack, creds: Path) -> ClientSession:
    params = StdioServerParameters(command=sys.executable, args=["-m", "mcp_server.server"], env={
        **os.environ, "PLATFORM_API_BASE_URL": BASE, "COMPANY_DEPLOY_CREDENTIALS": str(creds)})
    read, write = await stack.enter_async_context(stdio_client(params))
    s = await stack.enter_async_context(ClientSession(read, write))
    await s.initialize()
    return s


async def _tool(s: ClientSession, name: str, args: dict) -> dict:
    return (await s.call_tool(name, args)).structured_content or {}


def _code(result: dict) -> str:
    return (result.get("error") or {}).get("code", "")


def _msg(result: dict) -> str:
    return (result.get("error") or {}).get("message", "")


def _base(folder: Path) -> str:
    try:
        return json.loads((folder / ".company-deploy" / "project.json").read_text())["base_build_id"]
    except (OSError, ValueError, KeyError):
        return ""


def _set_line(folder: Path, old: str, new: str) -> None:
    p = folder / "api" / "main.go"
    text = p.read_text()
    assert old in text, (old, text)
    p.write_text(text.replace(old, new))


def _served(name: str, want: str, seconds: int = 90) -> str:
    """What the dev copy answers through the gateway, waiting for want."""
    got = ""
    for _ in range(seconds // 3):
        try:
            with urllib.request.urlopen(f"{GATEWAY}/{name}-dev/api/", timeout=10) as resp:
                got = resp.read().decode().strip()
        except (urllib.error.URLError, OSError) as exc:
            got = str(exc)
        if got == want:
            return got
        time.sleep(3)
    return got


def _archive() -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for fname, content in (("api/main.go", MAIN_GO), ("api/go.mod", "module leavecheck\n\ngo 1.25\n")):
            data = content.encode()
            info = tarfile.TarInfo(fname)
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
    return buf.getvalue()


async def main() -> int:
    tmp = Path(tempfile.mkdtemp(prefix="coworking-"))
    owner = api_key_for(BASE, OWNER, "coworking verify (owner)")
    mate = api_key_for(BASE, MATE, "coworking verify (contributor)")
    stranger = api_key_for(BASE, STRANGER, "coworking verify (stranger)")
    print(f"=== working together against {BASE} ===", flush=True)
    name = f"cw-{SUFFIX}"
    app_id = None
    try:
        _, deps = call(BASE, "GET", "/departments", token=owner)
        dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
        yaml = f"app:\n  name: {name}\n  owner: IT\nservices:\n  api:\n    runtime: go\n    port: 8080\nscaling:\n  min: 1\n"
        status, app = call(BASE, "POST", "/applications", {"name": name, "description": "coworking",
                                                          "owning_department_id": dept, "deployment_yaml_draft": yaml}, token=owner)
        if status != 201:
            raise SystemExit(f"register: {status} {app}")
        app_id = app["id"]
        call(BASE, "PUT", f"/applications/{app_id}/profile", {"purpose": "coworking verification",
                                                               "handles_personal_data": False}, token=owner)
        call(BASE, "POST", f"/applications/{app_id}/validate", token=owner)
        mine = tmp / "owner" / name
        (mine / "api").mkdir(parents=True)
        (mine / "api" / "main.go").write_text(MAIN_GO)
        (mine / "api" / "go.mod").write_text("module leavecheck\n\ngo 1.25\n")
        theirs = tmp / "mate" / name

        async with AsyncExitStack() as stack:
            o = await _session(stack, _credentials(tmp, OWNER, owner))
            m = await _session(stack, _credentials(tmp, MATE, mate))
            tools = {t.name for t in (await o.list_tools()).tools}
            _check({"sync_application", "get_requests", "raise_request", "update_request"} <= tools,
                   "the co-working tools are in the MCP server")

            print("\n--- the owner deploys v1 ---", flush=True)
            r = await _tool(o, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(mine)})
            _check(r.get("status") == "success", f"v1 deployed to dev ({_code(r) or 'ok'} {_msg(r)[:200]})")
            v1 = _base(mine)
            _check(bool(v1), f"the owner's folder records its build ({v1[:8]})")

            print("\n--- a contributor joins, takes the owner's request, deploys ---", flush=True)
            status, _ = call(BASE, "POST", f"/applications/{app_id}/owners", {"email": MATE, "ownership_role": "technical"}, token=owner)
            _check(status == 201, f"the owner adds a contributor ({status})")
            r = await _tool(o, "raise_request", {"application_id": app_id, "title": "Change the greeting",
                                                 "detail": "Say v2", "page": f"/{name}-dev/", "assignee_email": MATE})
            req_id = ((r.get("data") or {}).get("request") or {}).get("id")
            _check(bool(req_id), f"the owner raises a request for the contributor ({_code(r) or 'ok'})")
            r = await _tool(m, "checkout_application", {"application_id": app_id, "project_path": str(theirs)})
            _check(r.get("status") == "success" and _base(theirs) == v1, "the contributor checks out v1; the folder records it")
            waiting = ((await _tool(m, "get_requests", {})).get("data") or {}).get("requests", [])
            _check([q.get("id") for q in waiting] == [req_id], f"get_requests shows the contributor the request ({len(waiting)})")
            _, notes = call(BASE, "GET", "/notifications", token=mate)
            _check(any(n.get("category") == "coworking" for n in notes.get("notifications", [])), "and they were notified")
            r = await _tool(m, "update_request", {"application_id": app_id, "request_id": req_id, "status": "in_progress"})
            _check(((r.get("data") or {}).get("request") or {}).get("status") == "in_progress", "they take it")
            _set_line(theirs, 'const greeting = "v1"', 'const greeting = "v2 by mate"')
            r = await _tool(m, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(theirs)})
            _check(r.get("status") == "success", f"the contributor deploys ({_code(r) or 'ok'} {_msg(r)[:200]})")
            v2 = _base(theirs)
            _check(v2 and v2 != v1, "their folder now records the new build")
            r = await _tool(m, "update_request", {"application_id": app_id, "request_id": req_id, "status": "done",
                                                  "note": "greeting changed, on dev"})
            _check(((r.get("data") or {}).get("request") or {}).get("status") == "done", "and mark it done")
            _, notes = call(BASE, "GET", "/notifications", token=owner)
            titles = [n.get("title", "") for n in notes.get("notifications", []) if n.get("category") == "coworking"]
            _check(any(MATE in t and "new version" in t for t in titles), "the owner is told of the new version")
            _check(any("request done" in t for t in titles), "and that the request is done")

            print("\n--- the owner's folder is behind ---", flush=True)
            _set_line(mine, "// leave checker", "// leave checker, owner's note")
            r = await _tool(o, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(mine)})
            _check(_code(r) == "CONFLICT" and MATE in _msg(r) and "sync_application" in _msg(r),
                   f"the owner's deploy is refused, naming the contributor ({_code(r)})")
            _, latest = call(BASE, "GET", f"/applications/{app_id}/sources", token=owner)
            _check(latest.get("builds", [{}])[0].get("build_id") == v2, "nothing was built")
            r = await _tool(o, "sync_application", {"project_path": str(mine)})
            d = r.get("data") or {}
            _check(d.get("merged") == ["api/main.go"] and d.get("conflicts") == [], f"sync merges the two changes ({d.get('merged')}, {d.get('conflicts')})")
            text = (mine / "api" / "main.go").read_text()
            _check("owner's note" in text and "v2 by mate" in text, "the file has both")
            r = await _tool(o, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(mine)})
            _check(r.get("status") == "success", f"the owner deploys the merged version ({_code(r) or 'ok'})")
            _check(_served(name, "v2 by mate") == "v2 by mate", "the dev copy serves the contributor's greeting")
            _check(_base(mine) != v2, "the owner's folder records its new build")

            print("\n--- both change the same line ---", flush=True)
            _set_line(theirs, 'const greeting = "v2 by mate"', 'const greeting = "v3 from mate"')
            _set_line(mine, 'const greeting = "v2 by mate"', 'const greeting = "v3 from owner"')
            r = await _tool(o, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(mine)})
            _check(r.get("status") == "success", f"the owner deploys first ({_code(r) or 'ok'})")
            r = await _tool(m, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(theirs)})
            _check(_code(r) == "CONFLICT" and OWNER in _msg(r), f"the contributor's deploy is refused ({_code(r)})")
            r = await _tool(m, "sync_application", {"project_path": str(theirs)})
            d = r.get("data") or {}
            _check(d.get("conflicts") == ["api/main.go"], f"sync reports the conflict ({d.get('conflicts')})")
            incoming = theirs / ".company-deploy" / "conflicts" / "incoming" / "api" / "main.go"
            _check(incoming.is_file() and "v3 from owner" in incoming.read_text()
                   and "v3 from mate" in (theirs / "api" / "main.go").read_text(),
                   "their own file is untouched; the owner's version is under conflicts/incoming")
            r = await _tool(m, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(theirs)})
            _check(_code(r) == "VALIDATION_ERROR" and "conflicts" in _msg(r), "deploys are refused until it is resolved")
            _set_line(theirs, 'const greeting = "v3 from mate"', 'const greeting = "v3 from owner and mate"')
            r = await _tool(m, "sync_application", {"project_path": str(theirs), "conflicts_resolved": True})
            _check((r.get("data") or {}).get("resolved") == ["api/main.go"], "marked resolved")
            r = await _tool(m, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                      "project_path": str(theirs)})
            _check(r.get("status") == "success", f"then the contributor deploys ({_code(r) or 'ok'} {_msg(r)[:200]})")
            _check(_served(name, "v3 from owner and mate") == "v3 from owner and mate", "the merged greeting is served")

            print("\n--- an upload that names no starting point ---", flush=True)
            req = urllib.request.Request(f"{BASE}/applications/{app_id}/dev", data=_archive(), method="POST",
                                         headers={"Authorization": f"Bearer {owner}", "Content-Type": "application/gzip"})
            try:
                with urllib.request.urlopen(req, timeout=120) as resp:
                    status, body = resp.status, resp.read()
            except urllib.error.HTTPError as e:
                status, body = e.code, e.read()
            code = json.loads(body or b"{}").get("error", {}).get("code")
            _check(status == 409 and code == "newer_version", f"refused while the contributor made the newest ({status} {code})")

            print("\n--- someone who doesn't work on it ---", flush=True)
            s, _ = call(BASE, "GET", f"/applications/{app_id}/head", token=stranger)
            _check(s == 403, f"can't read where it stands ({s})")
            s, _ = call(BASE, "POST", f"/applications/{app_id}/requests", {"title": "hi"}, token=stranger)
            _check(s == 403, f"nor raise a request ({s})")
            s, _ = call(BASE, "GET", f"/applications/{app_id}/requests", token=stranger)
            _check(s == 403, f"nor read them ({s})")

            print("\n--- the audit log ---", flush=True)
            actions = []
            for action in ("request.raise", "request.start", "request.done"):
                _, log = call(BASE, "GET", f"/audit-log?action={action}&resource_id={app_id}", token=owner)
                actions += [e["action"] for e in log.get("entries", [])]
            _check(actions == ["request.raise", "request.start", "request.done"], f"raise, start and done recorded ({actions})")
    finally:
        if app_id:
            call(BASE, "POST", f"/applications/{app_id}/suspend", token=owner)
            call(BASE, "POST", f"/applications/{app_id}/archive", token=owner)
            call(BASE, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=owner)

    print()
    if _failures:
        print(f"{len(_failures)} check(s) failed")
        return 1
    print("all checks passed")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
