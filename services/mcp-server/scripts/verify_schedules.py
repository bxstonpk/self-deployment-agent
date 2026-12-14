"""End-to-end verification of scheduled runs (DEC-036) against a live stack,
through the real MCP server over stdio, with a real application built from
the Go template and given three job endpoints:

    docker compose up -d --build        # from the repo root
    cd services/mcp-server
    .venv/Scripts/python.exe scripts/verify_schedules.py

platform-api is restarted with a throwaway approver key and a 60-second
scale-to-zero idle time (so the clock run has to wake the application),
and restarted without them at the end. Don't run it alongside another
script that restarts platform-api. Takes about 10 minutes: it waits for a
real 5-minute boundary. Checks:

  - validation names a bad schedule's problems
  - the dev copy: get_schedules says it never runs on the clock; run_schedule
    calls the endpoint with the token, the run succeeds and keeps the
    answer, and the job wrote to the dev copy's database
  - the endpoint refuses a call without the token (through the gateway)
  - a second Run now while the first runs is refused (CONFLICT); a job
    longer than its timeout is timed_out; a 500 is failed, with the answer
  - production, signed: next_run_at at the next 5-minute boundary; the API
    is stopped as idle; at the boundary the platform wakes it (and its
    database), the clock run succeeds once and writes to production's
    database, and the failing schedule's owners get a notification
  - Run now is in the audit log
"""

from __future__ import annotations

import asyncio
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from datetime import datetime, timezone
from pathlib import Path

from mcp import ClientSession
from mcp.client.stdio import StdioServerParameters, stdio_client

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "services" / "platform-api" / "scripts"))
from platform_auth import api_key_for, call  # noqa: E402

from mcp_server import approver  # noqa: E402

BASE = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
GATEWAY = os.environ.get("GATEWAY_URL", "http://localhost:8098")
SUFFIX = uuid.uuid4().hex[:5]
OWNER = f"sched-dev-{SUFFIX}@sti-th.com"
APPROVER = f"sched-approver-{SUFFIX}@sti-th.com"
_failures: list[str] = []

# The jobs, added to the Go template's API. /jobs/import waits for the
# database (it may still be waking), writes a row and answers JSON.
JOBS = r'''
	fromPlatform := func(r *http.Request) bool {
		want := os.Getenv("PLATFORM_SCHEDULE_TOKEN")
		return want != "" && r.Header.Get("X-Platform-Schedule-Token") == want
	}
	mux.HandleFunc("POST /jobs/import", func(w http.ResponseWriter, r *http.Request) {
		if !fromPlatform(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		for i := 0; i < 120 && !ready.Load(); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		title := "scheduled " + r.Header.Get("X-Platform-Schedule") + " " + r.Header.Get("X-Platform-Schedule-Run")
		if _, err := db.ExecContext(r.Context(), "INSERT INTO items (title) VALUES (?)", title); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"imported": 1, "run": r.Header.Get("X-Platform-Schedule-Run")})
	})
	mux.HandleFunc("POST /jobs/slow", func(w http.ResponseWriter, r *http.Request) {
		if !fromPlatform(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		select {
		case <-time.After(3 * time.Minute):
			writeJSON(w, http.StatusOK, map[string]string{"done": "late"})
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("POST /jobs/broken", func(w http.ResponseWriter, r *http.Request) {
		if !fromPlatform(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		http.Error(w, "the HR system did not answer", http.StatusBadGateway)
	})
'''

SCHEDULES = """schedules:
  - name: import
    cron: "*/5 * * * *"
    service: api
    path: /jobs/import
  - name: broken
    cron: "*/5 * * * *"
    service: api
    path: /jobs/broken
  - name: slow
    cron: "0 3 * * *"
    service: api
    path: /jobs/slow
    timeout: 1m
"""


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


def _http(method: str, url: str, tries: int = 30):
    for _ in range(tries):
        req = urllib.request.Request(url, method=method, data=b"" if method == "POST" else None)
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                return r.status, json.loads(r.read() or b"null")
        except urllib.error.HTTPError as e:
            if e.code in (502, 503, 504):
                time.sleep(2)
                continue
            return e.code, None
        except Exception:
            time.sleep(2)
    return 0, None


async def _tool(session: ClientSession, name: str, args: dict) -> dict:
    payload = (await session.call_tool(name, args)).structured_content or {}
    shown = json.dumps(payload, ensure_ascii=False, default=str)
    print(f"  {name} -> {shown[:300]}{'…' if len(shown) > 300 else ''}", flush=True)
    return payload


async def _run_of(s: ClientSession, app_id: str, run_id: str, seconds: int = 150) -> dict:
    """The run, once it has finished."""
    for _ in range(seconds // 3):
        data = (await s.call_tool("get_schedules", {"application_id": app_id})).structured_content["data"]
        run = next((r for r in data["runs"] if r["id"] == run_id), {})
        if run.get("status") not in (None, "running"):
            print(f"  run {run_id} -> {json.dumps(run, ensure_ascii=False)[:300]}", flush=True)
            return run
        await asyncio.sleep(3)
    return {}


def _api_asleep(app_id: str, token: str) -> bool:
    """Whether the platform has the application's API scaled to zero."""
    _, m = call(BASE, "GET", f"/applications/{app_id}/metrics", token=token)
    return any(i.get("service") == "api" and i.get("scaled_to_zero") for i in (m or {}).get("instances") or [])


async def main() -> None:
    tmp = Path(tempfile.mkdtemp(prefix="schedules-"))
    key_path, passphrase = tmp / "approver.pem", b"throwaway-passphrase"
    key_line = approver.public_key_line(APPROVER, approver.generate(key_path, passphrase))
    _restart({"PLATFORM_APPROVER_KEYS": key_line, "SCALE_TO_ZERO_IDLE_SECONDS": "60", "SCALE_SWEEP_INTERVAL_SECONDS": "10"})
    owner = api_key_for(BASE, OWNER, "schedules verify")
    approver_key = api_key_for(BASE, APPROVER, "schedules verify (approver)")
    creds = tmp / "credentials.json"
    creds.write_text(json.dumps({"platform_url": BASE, "api_key": owner, "email": OWNER, "key_id": "",
                                 "key_name": "schedules", "expires_at": ""}))
    params = StdioServerParameters(command=sys.executable, args=["-m", "mcp_server.server"], env={
        **os.environ, "PLATFORM_API_BASE_URL": BASE, "COMPANY_DEPLOY_CREDENTIALS": str(creds),
        "COMPANY_DEPLOY_TEMPLATES": str(REPO / "company-deployment-skill" / "templates"),
    })
    name = f"sch-{SUFFIX}"
    app_id = None
    try:
        async with stdio_client(params) as (read, write):
            async with ClientSession(read, write) as s:
                await s.initialize()
                tools = {t.name for t in (await s.list_tools()).tools}
                _check({"get_schedules", "run_schedule"} <= tools, "the schedule tools are in the MCP server")
                started = await _tool(s, "start_project", {"name": name, "purpose": "scheduled runs verification",
                                                           "handles_personal_data": False, "api_runtime": "go"})
                app_id = started["data"]["application_id"]
                project = tmp / name
                await _tool(s, "scaffold_project", {"application_id": app_id, "project_path": str(project)})
                main_go = project / "api" / "main.go"
                src = main_go.read_text(encoding="utf-8")
                anchor = '\tlog.Fatal(http.ListenAndServe(":"+port, mux))'
                if not _check(anchor in src, "the Go template's ListenAndServe line is where the jobs go"):
                    return
                main_go.write_text(src.replace(anchor, JOBS + anchor), encoding="utf-8")

                _, app = call(BASE, "GET", f"/applications/{app_id}", token=owner)
                bad = app["deployment_yaml_draft"] + SCHEDULES.replace('"*/5 * * * *"\n    service: api\n    path: /jobs/broken',
                                                                       '"* * * * *"\n    service: worker\n    path: /jobs/broken')
                v = await _tool(s, "validate_application", {"application_id": app_id, "deployment_yaml": bad})
                shown = json.dumps(v, ensure_ascii=False)
                _check(v["data"]["validation_result"]["passed"] is False and 'service \\"worker\\"' in shown
                       and "at most every 5 minutes" in shown, "validation names a bad schedule's problems")
                v = await _tool(s, "validate_application", {"application_id": app_id,
                                                            "deployment_yaml": app["deployment_yaml_draft"] + SCHEDULES})
                _check(v["data"]["validation_result"]["passed"] is True, "three schedules pass validation")

                dev = await _tool(s, "deploy_application", {"application_id": app_id, "target_environment": "dev",
                                                           "project_path": str(project), "run_tests": False})
                dev_id = dev["data"]["dev_copy"]["application_id"]
                g = await _tool(s, "get_schedules", {"application_id": dev_id})
                _check(g["status"] == "success" and g["data"]["on_the_clock"] is False and len(g["data"]["schedules"]) == 3
                       and all("next_run_at" not in x for x in g["data"]["schedules"]) and "only when asked" in g["data"]["note"],
                       "the dev copy has the three schedules, never on the clock")

                status, _ = _http("POST", f"{GATEWAY}/{name}-dev/api/jobs/import")
                _check(status == 403, f"the endpoint refuses a call without the token ({status})")

                r = await _tool(s, "run_schedule", {"application_id": dev_id, "name": "import"})
                run = await _run_of(s, dev_id, r["data"]["run"]["id"])
                _, items = _http("GET", f"{GATEWAY}/{name}-dev/api/items")
                _check(run.get("status") == "succeeded" and run.get("http_status") == 200
                       and run["id"] in run.get("response_excerpt", "") and run.get("trigger") == "manual"
                       and run.get("requested_by_email") == OWNER,
                       "Run now on dev: succeeded with the answer kept, and who asked")
                _check(any(run["id"] in i["title"] for i in items or []),
                       "the job wrote to the dev copy's database, with the run's id from the header")

                r1 = await _tool(s, "run_schedule", {"application_id": dev_id, "name": "slow"})
                r2 = await _tool(s, "run_schedule", {"application_id": dev_id, "name": "slow"})
                _check(r2["status"] == "error" and r2["error"]["code"] == "CONFLICT",
                       "a second Run now while the first runs is refused (CONFLICT)")
                t0 = time.time()
                slow = await _run_of(s, dev_id, r1["data"]["run"]["id"], seconds=180)
                _check(slow.get("status") == "timed_out" and 55 < time.time() - t0 < 120 and "timeout" in slow.get("error", ""),
                       f"a job longer than its 1m timeout is timed_out ({time.time() - t0:.0f}s)")

                r = await _tool(s, "run_schedule", {"application_id": dev_id, "name": "broken"})
                broken = await _run_of(s, dev_id, r["data"]["run"]["id"])
                _check(broken.get("status") == "failed" and broken.get("http_status") == 502
                       and "HR system" in broken.get("response_excerpt", ""), "a 502 is failed, with the answer kept")
                missing = await _tool(s, "run_schedule", {"application_id": dev_id, "name": "weekly"})
                _check(missing["status"] == "error" and missing["error"]["code"] == "NOT_FOUND", "an unknown schedule is NOT_FOUND")

                prod = await _tool(s, "deploy_application", {"application_id": app_id, "target_environment": "production",
                                                            "project_path": str(project), "run_tests": False,
                                                            "dev_data": "leave"})
                dep_id = (prod.get("data") or {}).get("deployment_id")
                _, req = call(BASE, "GET", f"/approvals/{dep_id}", token=approver_key)
                key = approver.load(key_path, passphrase)
                signed_at, signature = approver.sign(key, req["signing_template"], "approve", "")
                status, decided = call(BASE, "POST", f"/approvals/{dep_id}/decision", {
                    "decision": "approve", "reason": "", "signed_at": signed_at, "signature": signature}, token=approver_key)
                _check(status == 200 and decided["deployment"]["status"] == "running", f"production approved and live ({status})")

                g = await _tool(s, "get_schedules", {"application_id": app_id})
                nxt = {x["name"]: x.get("next_run_at") for x in g["data"]["schedules"]}
                due = datetime.fromisoformat(nxt["import"].replace("Z", "+00:00"))
                _check(g["data"]["on_the_clock"] is True and due.minute % 5 == 0 and due > datetime.now(timezone.utc),
                       f"production is on the clock: import next at {nxt['import']}")

                # Wait for the API to be stopped as idle, then for the clock.
                for _ in range(60):
                    if _api_asleep(app_id, owner):
                        break
                    await asyncio.sleep(5)
                asleep_before = _api_asleep(app_id, owner)
                print(f"  production api stopped as idle: {asleep_before}", flush=True)
                # The next boundary from now: an earlier one may have passed
                # while the API was still awake.
                g = await _tool(s, "get_schedules", {"application_id": app_id})
                due = datetime.fromisoformat(next(x["next_run_at"] for x in g["data"]["schedules"]
                                                  if x["name"] == "import").replace("Z", "+00:00"))
                wait = (due - datetime.now(timezone.utc)).total_seconds() + 90
                print(f"  waiting {wait:.0f}s for the clock run at {due.isoformat()}…", flush=True)
                await asyncio.sleep(max(wait, 0))

                def at_due(r):
                    return (r["trigger"] == "scheduled" and bool(r.get("scheduled_for"))
                            and datetime.fromisoformat(r["scheduled_for"].replace("Z", "+00:00")) == due)

                runs = []
                for _ in range(40):
                    runs = (await s.call_tool("get_schedules", {"application_id": app_id})).structured_content["data"]["runs"]
                    if len([r for r in runs if at_due(r) and r["status"] != "running"]) >= 2:
                        break
                    await asyncio.sleep(3)
                clock = [r for r in runs if at_due(r)]
                print(f"  clock runs at {due.isoformat()}: {json.dumps(clock, ensure_ascii=False)[:700]}", flush=True)
                imp = [r for r in clock if r["schedule_name"] == "import"]
                brk = [r for r in clock if r["schedule_name"] == "broken"]
                _check(len(imp) == 1 and imp[0]["status"] == "succeeded",
                       "at the boundary the clock ran import once, and it succeeded")
                _check(asleep_before, "…the API had been stopped as idle, so the run woke it (with its database)")
                _, prod_items = _http("GET", f"{GATEWAY}/{name}/api/items")
                _check(any(imp and imp[0]["id"] in i["title"] for i in prod_items or []),
                       "the clock run wrote to production's database")
                _check(len(brk) == 1 and brk[0]["status"] == "failed" and brk[0].get("http_status") == 502,
                       "the failing schedule's clock run is failed (502)")
                _, notes = call(BASE, "GET", "/notifications", token=owner)
                titles = {n["title"] for n in notes.get("notifications", []) if n.get("category") == "schedule"}
                _check(titles == {'Scheduled run "broken" failed'},
                       f"the owner is notified of the failing schedule only ({titles})")
                _, runs_all = call(BASE, "GET", f"/applications/{app_id}/schedules", token=owner)
                _check(not [r for r in runs_all["runs"] if r["trigger"] == "scheduled" and r["schedule_name"] == "slow"],
                       "slow (03:00) didn't run")

                _, audit = call(BASE, "GET", f"/audit-log?resource_id={dev_id}&limit=50", token=owner)
                actions = [e.get("action") for e in (audit.get("entries") or [])]
                _check(actions.count("schedule.run") >= 3, f"Run now is audited ({actions.count('schedule.run')} on the dev copy)")
    finally:
        if app_id:
            call(BASE, "POST", f"/applications/{app_id}/archive", {}, token=owner)
            status, _ = call(BASE, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=owner)
            print(f"cleanup: delete -> {status}")
        _restart({})

    print()
    if _failures:
        print(f"{len(_failures)} check(s) FAILED:")
        for f in _failures:
            print("  -", f)
        raise SystemExit(1)
    print("All scheduled run checks passed.")


if __name__ == "__main__":
    asyncio.run(main())
