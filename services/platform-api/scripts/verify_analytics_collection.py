"""End-to-end verification of the analytics collection, against a live
stack (no restart, no temporary env):

    python services/platform-api/scripts/verify_analytics_collection.py

Deploys a react + go application, uses it through the gateway the way a
browser would, then reads what was stored. Checks:

  - the first request from a browser gets the platform's visitor cookie
    (cp_vid: HttpOnly, Path=/), and a browser that sends it back gets no
    new one
  - every request is stored with that visitor, the client IP, the route
    with ids replaced (/items/:id) and its kind: page, asset, api, health
  - a client that keeps no cookies is a new visitor each time
  - the host's own CPU and memory are stored
  - raw readings are rolled up by minute (sample counts and averages match
    the raw rows) and by hour
  - the purge statements run (inside a transaction that is rolled back:
    nothing is deleted from this stack)

Set GATEWAY_BASE_URL if the gateway isn't on http://localhost:8098.
"""

from __future__ import annotations

import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from platform_auth import api_key_for, call  # noqa: E402
from verify_orphans import BASE_URL, REPO, TEMPLATES, _build, _check, _deploy, _failures  # noqa: E402

GATEWAY = os.environ.get("GATEWAY_BASE_URL", "http://localhost:8098")
BROWSER = {"Sec-Fetch-Dest": "document", "Accept": "text/html,application/xhtml+xml", "User-Agent": "verify"}
FETCH = {"Sec-Fetch-Dest": "empty", "Accept": "application/json", "User-Agent": "verify"}


def _psql(sql: str) -> str:
    return subprocess.run(["docker", "compose", "exec", "-T", "postgres", "sh", "-c",
                           'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA'],
                          cwd=REPO, input=sql, capture_output=True, text=True).stdout.strip()


def _psql_full(sql: str) -> subprocess.CompletedProcess:
    return subprocess.run(["docker", "compose", "exec", "-T", "postgres", "sh", "-c",
                           'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA'],
                          cwd=REPO, input=sql, capture_output=True, text=True)


def _request(path: str, headers: dict, cookie: str | None = None):
    """GET through the gateway; returns (status, body, the cp_vid it set)."""
    h = dict(headers)
    if cookie:
        h["Cookie"] = f"cp_vid={cookie}"
    req = urllib.request.Request(GATEWAY + path, headers=h)
    try:
        resp = urllib.request.urlopen(req, timeout=120)
    except urllib.error.HTTPError as e:
        resp = e
    body = resp.read()
    issued, attrs = None, ""
    for line in resp.headers.get_all("Set-Cookie") or []:
        if line.startswith("cp_vid="):
            issued = line.split(";", 1)[0].split("=", 1)[1]
            attrs = line
    return resp.status, body, issued, attrs


def _wait(pred, timeout, step=2.0):
    deadline = time.time() + timeout
    while time.time() < deadline:
        v = pred()
        if v:
            return v
        time.sleep(step)
    return pred()


def main():
    suffix = uuid.uuid4().hex[:6]
    key = api_key_for(BASE_URL, f"analytics-{suffix}@sti-th.com", "analytics verify")
    name = f"analytics-{suffix}"
    app_id = None
    print(f"=== Analytics collection against {BASE_URL} (gateway {GATEWAY}) ===\n", flush=True)
    try:
        _, deps = call(BASE_URL, "GET", "/departments", token=key)
        dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
        yaml = (TEMPLATES / "deployment.yaml").read_text().replace("<application-name>", name) \
            .replace("<department>", "IT").replace("<python | nodejs | typescript | go>", "go")
        _, app = call(BASE_URL, "POST", "/applications", {"name": name, "description": "analytics verification",
                                                          "owning_department_id": dept, "deployment_yaml_draft": yaml}, token=key)
        app_id = app["id"]
        call(BASE_URL, "PUT", f"/applications/{app_id}/profile", {
            "purpose": "analytics verification", "handles_personal_data": False,
            "frontend": "react", "backend": "go", "database": "mysql"}, token=key)
        call(BASE_URL, "POST", f"/applications/{app_id}/validate", token=key)
        b = _build(app_id, key, "analytics")
        if not _check(str(b.get("status")).lower() == "succeeded", "the build"):
            return 1
        d = _deploy(app_id, key)
        if not _check(d.get("status") == "running", f"the deploy ({d.get('status')})"):
            return 1

        # --- 1. a browser gets the visitor cookie once -------------------
        status, page, visitor, attrs = _request(f"/{name}/", BROWSER)
        _check(status == 200 and visitor and len(visitor) == 22,
               f"the first page view gets a visitor cookie ({status}, {visitor})")
        _check("HttpOnly" in attrs and "Path=/" in attrs and "SameSite=Lax" in attrs, f"its attributes ({attrs})")
        asset = None
        for token in page.decode(errors="replace").split('"'):
            if "assets/" in token and token.endswith(".js"):
                asset = token.split("assets/", 1)[1]
                break
        _check(asset is not None, f"the page names its script ({asset})")
        s1, _, again, _ = _request(f"/{name}/assets/{asset}", FETCH, visitor)
        s2, _, again2, _ = _request(f"/{name}/api/items", FETCH, visitor)
        s3, _, again3, _ = _request(f"/{name}/api/items/123", FETCH, visitor)
        s4, _, _, _ = _request(f"/{name}/api/healthz", FETCH, visitor)
        _check(again is None and again2 is None and again3 is None,
               f"a browser that sends it back gets no new one ({s1}, {s2}, {s3}, {s4})")
        _, _, curl1, _ = _request(f"/{name}/api/items", {"User-Agent": "verify"})
        _, _, curl2, _ = _request(f"/{name}/api/items", {"User-Agent": "verify"})
        _check(curl1 and curl2 and curl1 != curl2 and visitor not in (curl1, curl2),
               "a client that keeps no cookies is given a new id each time")

        # --- 2. what was stored --------------------------------------------
        q = (f"SELECT visitor_id, new_visitor, client_ip <> '', method, route, kind, status, response_bytes > 0 "
             f"FROM request_events WHERE application_id = '{app_id}' ORDER BY at, id;")
        rows = _wait(lambda: (r := [l.split("|") for l in _psql(q).splitlines()]) and len(r) >= 7 and r, 30)
        rows = rows or []
        for r in rows:
            print("      " + " | ".join(r))
        mine = [r for r in rows if r[0] == visitor]
        kinds = {(r[4], r[5]) for r in mine}
        _check(len(mine) == 5, f"the browser's 5 requests are stored under its visitor ({len(mine)})")
        _check(mine and mine[0][1] == "t" and all(r[1] == "f" for r in mine[1:]),
               "only its first request is marked as a new visitor")
        _check(("/", "page") in kinds and ("/items", "api") in kinds and ("/items/:id", "api") in kinds
               and ("/healthz", "health") in kinds and any(k == "asset" for _, k in kinds),
               f"routes and kinds: {sorted(kinds)}")
        _check(all(r[2] == "t" for r in rows), "every request has a client IP")
        others = {r[0] for r in rows if r[0] != visitor}
        _check({curl1, curl2} <= others, "the cookie-less client's requests are stored under their own ids")
        ip = _psql(f"SELECT DISTINCT client_ip FROM request_events WHERE application_id = '{app_id}';")
        print(f"      client IP(s) seen: {ip}")

        # --- 3. host readings ---------------------------------------------
        host = _psql("SELECT count(*) FROM host_samples WHERE sampled_at > now() - interval '2 minutes';")
        _check(host.isdigit() and int(host) > 0, f"the host's readings are stored ({host} in the last 2 minutes)")

        # --- 4. roll-ups ------------------------------------------------------
        print("      waiting for the roll-up (every 5 minutes)...", flush=True)
        rolled = _wait(lambda: _psql(f"SELECT count(*) FROM resource_minutes WHERE application_id = '{app_id}';")
                       not in ("", "0"), 400, step=10)
        _check(rolled, "the application's readings are rolled up by minute")
        mismatch = _psql(f"""
            SELECT count(*) FROM resource_minutes m
            JOIN (SELECT application_id, service, date_trunc('minute', sampled_at) AS minute, count(*) AS n,
                         avg(cpu_percent) AS cpu, max(memory_bytes) AS mem
                  FROM resource_samples WHERE application_id = '{app_id}' GROUP BY 1, 2, 3) r
              USING (application_id, service, minute)
            WHERE m.samples <> r.n OR abs(m.cpu_avg - r.cpu) > 0.0001 OR m.memory_max <> r.mem;""")
        _check(mismatch == "0", f"each minute's count, CPU average and memory peak match the raw rows ({mismatch} differ)")
        hours = _psql("SELECT count(*), coalesce(sum(samples), 0) FROM resource_hours;")
        minutes = _psql("SELECT coalesce(sum(samples), 0) FROM resource_minutes "
                        "WHERE minute < date_trunc('hour', now()) AND minute >= (SELECT min(hour) FROM resource_hours);")
        _check(hours.split("|")[1] == minutes, f"hours add up to the minutes they fold ({hours} vs {minutes})")
        hm = _psql("SELECT count(*) FROM host_minutes;")
        _check(hm.isdigit() and int(hm) > 0, f"host readings are rolled up by minute ({hm})")

        # --- 5. the purge statements --------------------------------------
        purge = _psql_full("""
            BEGIN;
            DELETE FROM resource_samples WHERE id IN (SELECT id FROM resource_samples WHERE sampled_at < now() - interval '1 day' LIMIT 10000);
            DELETE FROM host_samples WHERE sampled_at IN (SELECT sampled_at FROM host_samples WHERE sampled_at < now() - interval '1 day' LIMIT 10000);
            DELETE FROM resource_minutes WHERE (application_id, service, minute) IN (
                SELECT application_id, service, minute FROM resource_minutes WHERE minute < now() - interval '1 day' LIMIT 10000);
            DELETE FROM host_minutes WHERE minute IN (SELECT minute FROM host_minutes WHERE minute < now() - interval '1 day' LIMIT 10000);
            DELETE FROM request_events WHERE id IN (SELECT id FROM request_events WHERE at < now() - interval '1 day' LIMIT 10000);
            ROLLBACK;""")
        _check(purge.returncode == 0, f"the purge statements run, rolled back ({purge.stderr.strip() or 'no error'})")
    finally:
        if app_id:
            call(BASE_URL, "POST", f"/applications/{app_id}/archive", token=key)
            status, _ = call(BASE_URL, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=key)
            print(f"cleanup: application deleted ({status})")

    print()
    if _failures:
        print(f"{len(_failures)} check(s) failed:")
        for f in _failures:
            print("  - " + f)
        return 1
    print("All checks passed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
