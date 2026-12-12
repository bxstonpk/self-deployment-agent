"""End-to-end verification of administrators' concerns (DEC-034) against a
live stack: the administrator through the Platform API, the employee's AI
through the real MCP server over stdio (as Claude Code runs it).

    docker compose up -d --build        # from the repo root
    cd services/mcp-server
    .venv/Scripts/python.exe scripts/verify_admin_concerns.py

platform-api is restarted with PLATFORM_ADMIN_EMAILS set to a throwaway
administrator made here, and restarted without it at the end. Don't run it
alongside another script that restarts platform-api. No image is built:
the production gate is checked before a build is needed. Checks:

  - only an administrator raises a concern; the owners are notified
  - get_admin_concerns: the concern, what blocks production, how to use it;
    someone who isn't an owner can't read them
  - a blocking concern refuses a production deployment, listing it; a dev
    deployment isn't refused for it
  - acknowledge (twice is harmless); fixed needs a note, lifts the block,
    and tells the administrator
  - the administrator reopens it (blocked again) and closes it (not listed
    as active any more, still in the full list)
  - each step is in the audit log
"""

from __future__ import annotations

import asyncio
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.request
import uuid
from pathlib import Path

from mcp import ClientSession
from mcp.client.stdio import StdioServerParameters, stdio_client

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "services" / "platform-api" / "scripts"))
from platform_auth import api_key_for, call  # noqa: E402

BASE = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
SUFFIX = uuid.uuid4().hex[:5]
ADMIN = f"conc-admin-{SUFFIX}@sti-th.com"
EMPLOYEE = f"conc-dev-{SUFFIX}@sti-th.com"
OTHER = f"conc-other-{SUFFIX}@sti-th.com"
_failures: list[str] = []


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


async def _tool(session: ClientSession, name: str, args: dict) -> dict:
    result = await session.call_tool(name, args)
    payload = result.structured_content or {}
    shown = json.dumps(payload, ensure_ascii=False, default=str)
    print(f"  {name} -> {shown[:400]}{'…' if len(shown) > 400 else ''}", flush=True)
    return payload


def _concern_notes(token: str) -> list[str]:
    _, body = call(BASE, "GET", "/notifications", token=token)
    return [n["title"] for n in body.get("notifications", []) if n.get("category") == "admin_concern"]


def _deploy(token: str, app_id: str, env: str) -> tuple[int, dict]:
    return call(BASE, "POST", f"/applications/{app_id}/deploy", {"environment": env}, token=token)


async def main() -> None:
    _restart({"PLATFORM_ADMIN_EMAILS": ADMIN})
    admin = api_key_for(BASE, ADMIN, "concerns verify (admin)")
    owner = api_key_for(BASE, EMPLOYEE, "concerns verify")
    other = api_key_for(BASE, OTHER, "concerns verify (other)")
    creds = Path(tempfile.mkdtemp()) / "credentials.json"
    creds.write_text(json.dumps({"platform_url": BASE, "api_key": owner, "email": EMPLOYEE, "key_id": "",
                                 "key_name": "concerns", "expires_at": ""}))
    params = StdioServerParameters(command=sys.executable, args=["-m", "mcp_server.server"], env={
        **os.environ, "PLATFORM_API_BASE_URL": BASE, "COMPANY_DEPLOY_CREDENTIALS": str(creds),
        "COMPANY_DEPLOY_TEMPLATES": str(REPO / "company-deployment-skill" / "templates"),
    })
    name = f"conc-{SUFFIX}"
    apps: list[str] = []
    try:
        async with stdio_client(params) as (read, write):
            async with ClientSession(read, write) as s:
                await s.initialize()
                tools = {t.name for t in (await s.list_tools()).tools}
                _check({"get_admin_concerns", "acknowledge_admin_concern", "mark_admin_concern_fixed"} <= tools,
                       "the three concern tools are in the MCP server")

                started = await _tool(s, "start_project", {
                    "name": name, "purpose": "concerns verification", "handles_personal_data": False,
                    "api_runtime": "go"})
                app_id = started.get("data", {}).get("application_id")
                if not _check(started["status"] == "success" and app_id, "start_project registers the application"):
                    return
                apps.append(app_id)

                none = await _tool(s, "get_admin_concerns", {"application_id": app_id})
                _check(none["status"] == "success" and none["data"]["concerns"] == []
                       and none["data"]["how_to_use"].startswith("No concerns"), "none yet, said plainly")

                # --- the administrator raises one ------------------------------
                concern = {"severity": "blocking", "title": "คำสั่งซื้อล้มเหลว (orders fail)",
                           "detail": "500s on the orders route since this morning", "environment": "production",
                           "service": "api", "method": "post", "route": "/orders/:id", "evidence": "37 x 500 in 24 hours"}
                st, _ = call(BASE, "POST", f"/admin/applications/{app_id}/concerns", concern, token=owner)
                _check(st == 403, f"the owner can't raise one (HTTP {st})")
                st, raised = call(BASE, "POST", f"/admin/applications/{app_id}/concerns", concern, token=admin)
                cid = raised.get("id", "")
                _check(st == 201 and raised.get("status") == "open" and raised.get("blocks_production") is True
                       and raised.get("where") == "POST /api/orders/:id (production)" and raised["title"].startswith("คำสั่งซื้อ"),
                       f"the administrator raises a blocking one, Thai intact (HTTP {st})")
                _check(any("raised a concern" in t for t in _concern_notes(owner)), "the owner is notified")

                got = await _tool(s, "get_admin_concerns", {"application_id": app_id})
                d = got.get("data", {})
                _check(got["status"] == "success" and [c["id"] for c in d.get("concerns", [])] == [cid]
                       and d["production_blocked"] is True and d["summary"] == {"active": 1, "blocking": 1, "unacknowledged": 1}
                       and "Blocking" in d["how_to_use"], "get_admin_concerns: the concern, blocked production, how to use it")
                st, _ = call(BASE, "GET", f"/applications/{app_id}/concerns", token=other)
                _check(st == 403, f"someone who isn't an owner can't read them (HTTP {st})")

                # --- the gate ----------------------------------------------------
                st, body = _deploy(owner, app_id, "production")
                err = body.get("error", {})
                _check(st == 409 and err.get("code") == "blocked_by_admin_concern" and cid in err.get("message", "")
                       and "dev is not blocked" in err.get("message", ""),
                       f"production is refused, listing the concern (HTTP {st} {err.get('code')})")
                st, body = _deploy(owner, app_id, "dev")
                _check(body.get("error", {}).get("code") != "blocked_by_admin_concern",
                       f"dev isn't refused for it (HTTP {st} {body.get('error', {}).get('code')}: nothing built yet)")

                # --- the owners' AI acknowledges and fixes ----------------------
                for i in (1, 2):
                    ack = await _tool(s, "acknowledge_admin_concern", {"application_id": app_id, "concern_id": cid})
                    _check(ack["status"] == "success" and ack["data"]["concern"]["status"] == "acknowledged",
                           f"acknowledged (call {i})")
                st, _ = call(BASE, "POST", f"/applications/{app_id}/concerns/{cid}/acknowledge", token=admin)
                _check(st == 403, f"an administrator who isn't an owner can't acknowledge for them (HTTP {st})")
                st, body = _deploy(owner, app_id, "production")
                _check(body.get("error", {}).get("code") == "blocked_by_admin_concern", "acknowledged still blocks")

                empty = await _tool(s, "mark_admin_concern_fixed", {"application_id": app_id, "concern_id": cid, "note": " "})
                _check(empty["status"] == "error" and empty["error"]["code"] == "VALIDATION_ERROR", "fixed needs a note")
                fixed = await _tool(s, "mark_admin_concern_fixed", {"application_id": app_id, "concern_id": cid,
                                                                     "note": "retry on deadlock, verified on dev"})
                _check(fixed["status"] == "success" and fixed["data"]["concern"]["status"] == "fixed"
                       and fixed["data"]["concern"]["blocks_production"] is False, "marked fixed: no longer blocks")
                st, body = _deploy(owner, app_id, "production")
                _check(body.get("error", {}).get("code") != "blocked_by_admin_concern",
                       f"production isn't refused for it any more (HTTP {st} {body.get('error', {}).get('code')})")
                _check(any("marked fixed" in t for t in _concern_notes(admin)), "the administrator is notified")

                # --- the administrator reopens, then closes ---------------------
                st, body = call(BASE, "POST", f"/admin/concerns/{cid}/reopen", {"note": "still failing"}, token=admin)
                _check(st == 200 and body.get("status") == "open", f"reopened (HTTP {st})")
                st, body = _deploy(owner, app_id, "production")
                _check(body.get("error", {}).get("code") == "blocked_by_admin_concern", "reopened blocks production again")
                st, body = call(BASE, "POST", f"/admin/concerns/{cid}/close", {"note": "false alarm"}, token=admin)
                _check(st == 200 and body.get("status") == "closed", f"closed (HTTP {st})")
                st, body = call(BASE, "POST", f"/admin/concerns/{cid}/reopen", {}, token=owner)
                _check(st == 403, f"the owner can't reopen (HTTP {st})")

                active = await _tool(s, "get_admin_concerns", {"application_id": app_id})
                full = await _tool(s, "get_admin_concerns", {"application_id": app_id, "include_closed": True})
                _check(active["data"]["concerns"] == [] and [c["status"] for c in full["data"]["concerns"]] == ["closed"],
                       "closed: not active, still in the full list")
                st, body = call(BASE, "GET", "/admin/concerns?status=closed", token=admin)
                _check(st == 200 and any(c["id"] == cid for c in body.get("concerns", [])), "in the administrators' list")

                # Recorded against the application, so its owners see every
                # step, the administrator's included.
                _, audit = call(BASE, "GET", f"/audit-log?resource_type=application&resource_id={app_id}", token=owner)
                steps = [e for e in audit.get("entries", []) if e["action"].startswith("concern.") and cid in e.get("detail", "")]
                actions = sorted({e["action"] for e in steps})
                _check({"concern.raise", "concern.acknowledge", "concern.fixed", "concern.reopen", "concern.close"} <= set(actions),
                       f"each step is in the application's audit trail, for its owner ({actions})")
    finally:
        for app_id in apps:
            status, _ = call(BASE, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=owner)
            print(f"cleanup: delete {app_id} -> {status}")
        _restart({})

    print()
    if _failures:
        print(f"{len(_failures)} check(s) FAILED:")
        for f in _failures:
            print("  -", f)
        raise SystemExit(1)
    print("All concern checks passed.")


if __name__ == "__main__":
    asyncio.run(main())
