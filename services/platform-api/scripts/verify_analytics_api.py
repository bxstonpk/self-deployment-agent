"""End-to-end verification of the analytics API (/admin/analytics/*)
against a live stack:

    python services/platform-api/scripts/verify_analytics_api.py

Restarts platform-api twice: once with a fresh administrator in
PLATFORM_ADMIN_EMAILS, and once at the end without it.

It registers an application and writes a known set of requests and
readings for it into an hour of the past (Monday 2026-01-05, 09:00-12:00
Bangkok), where nothing else is. It then checks that every endpoint
counts exactly what the rules in domain/analytics_query.go say:

  - a tab polling one route within 5 minutes is one action
  - POSTs are always actions
  - a visit ends after 30 minutes without use
  - a visit or action that began before the window isn't counted again
  - cookie-less clients and probes count as hits, never as visitors or
    visits
  - 4xx and 5xx are counted apart
  - p95 latency is over page views and API calls only
  - an application's CPU and memory are its services added together
  - the heatmap's hours are local

It also checks that a non-administrator is refused, and that bad filters
are refused with a 400. The seeded rows are deleted at the end.
"""

from __future__ import annotations

import os
import subprocess
import sys
import urllib.parse
import uuid

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from platform_auth import api_key_for, call, session_for  # noqa: E402
from verify_admin_hold import _restart_platform  # noqa: E402
from verify_orphans import BASE_URL, REPO, TEMPLATES, _check, _failures  # noqa: E402

FROM, TO = "2026-01-05T02:00:00Z", "2026-01-05T05:00:00Z"  # 09:00-12:00 Bangkok, a Monday


def _psql(sql: str) -> subprocess.CompletedProcess:
    return subprocess.run(["docker", "compose", "exec", "-T", "postgres", "sh", "-c",
                           'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA'],
                          cwd=REPO, input=sql, capture_output=True, text=True)


def _seed(app_id: str) -> None:
    # (time UTC, visitor, new_visitor, method, route, kind, status, latency ms)
    events = [
        # V1, a browser: a page, its script, then a tab polling /items.
        ("01:58:00", "V1", "t", "GET", "/", "page", 200, 10),  # before the window
        ("02:00:00", "V1", "f", "GET", "/", "page", 200, 10),
        ("02:00:01", "V1", "f", "GET", "/assets/a.js", "asset", 200, 1),
        ("02:00:02", "V1", "f", "GET", "/items", "api", 200, 20),
        ("02:01:00", "V1", "f", "GET", "/items", "api", 200, 20),
        ("02:02:00", "V1", "f", "GET", "/items", "api", 200, 20),
        ("02:03:00", "V1", "f", "GET", "/items", "api", 200, 20),
        ("02:10:00", "V1", "f", "GET", "/items", "api", 200, 20),   # 7 min after the last: an action again
        ("02:10:30", "V1", "f", "POST", "/items", "api", 500, 900),
        ("02:11:00", "V1", "f", "POST", "/items", "api", 201, 30),
        ("03:00:00", "V1", "f", "GET", "/", "page", 200, 10),       # 49 min idle: a new visit
        # V2, a browser arriving in the window.
        ("02:30:00", "V2", "t", "GET", "/", "page", 200, 10),
        ("02:30:05", "V2", "f", "GET", "/items/:id", "api", 404, 5),
        # Clients that keep no cookies, and a probe.
        ("02:40:00", "U1", "t", "GET", "/items", "api", 200, 20),
        ("02:41:00", "U2", "t", "GET", "/items", "api", 200, 20),
        ("02:50:00", "H1", "t", "GET", "/healthz", "health", 200, 1),
    ]
    values = ",\n".join(
        f"('2026-01-05T{t}Z', '{app_id}', 'api', 'dev', '{v}-{app_id[:8]}', {n == 't'}, '192.168.10.254', "
        f"'{m}', '{r}', '{k}', {s}, {lat}, 100)"
        for t, v, n, m, r, k, s, lat in events)
    readings = []
    for minute, svc, cpu, mem in (("02:00", "api", 10, 100), ("02:00", "frontend", 5, 50),
                                  ("02:01", "api", 20, 300), ("02:01", "frontend", 5, 50)):
        readings.append(f"('{app_id}', '{svc}', '2026-01-05T{minute}:00Z', 4, {cpu}, {cpu}, {mem}, {mem}, 1000)")
    sql = f"""
        INSERT INTO request_events (at, application_id, service, environment, visitor_id, new_visitor, client_ip,
                                    method, route, kind, status, latency_ms, response_bytes)
        VALUES {values};
        INSERT INTO resource_minutes (application_id, service, minute, samples, cpu_avg, cpu_max,
                                      memory_avg, memory_max, memory_limit_max)
        VALUES {", ".join(readings)};
    """
    r = _psql(sql)
    if r.returncode != 0:
        raise SystemExit(f"seeding failed: {r.stderr}")


def _unseed(app_id: str) -> None:
    _psql(f"DELETE FROM request_events WHERE application_id = '{app_id}';"
          f"DELETE FROM resource_minutes WHERE application_id = '{app_id}';")


def _get(path: str, token: str, **params):
    return call(BASE_URL, "GET", path + "?" + urllib.parse.urlencode(params), token=token)


def main():
    suffix = uuid.uuid4().hex[:6]
    admin_email, owner_email = f"analytics-admin-{suffix}@sti-th.com", f"analytics-owner-{suffix}@sti-th.com"
    key = api_key_for(BASE_URL, owner_email, "verify_analytics_api.py")
    admin = session_for(BASE_URL, admin_email)
    _restart_platform({"PLATFORM_ADMIN_EMAILS": admin_email})
    admin = session_for(BASE_URL, admin_email)
    app_id = None
    print(f"=== Analytics API against {BASE_URL} ===\n", flush=True)
    try:
        _, deps = call(BASE_URL, "GET", "/departments", token=key)
        dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
        name = f"analytics-api-{suffix}"
        yaml = (TEMPLATES / "deployment.yaml").read_text().replace("<application-name>", name) \
            .replace("<department>", "IT").replace("<python | nodejs | typescript | go>", "go")
        _, app = call(BASE_URL, "POST", "/applications", {"name": name, "description": "analytics api verification",
                                                          "owning_department_id": dept, "deployment_yaml_draft": yaml}, token=key)
        app_id = app["id"]
        _seed(app_id)
        f = {"from": FROM, "to": TO, "application": app_id}

        # --- who may ask, and what is refused -----------------------------
        status, _ = _get("/admin/analytics/traffic", key, **f)
        _check(status == 403, f"the application's own owner, not an administrator, is refused ({status})")
        for params, code in (({**f, "from": TO, "to": FROM}, "invalid_window"), ({**f, "step": "7m"}, "invalid_step"),
                             ({**f, "tz": "Mars/Olympus"}, "invalid_time_zone"),
                             ({**f, "environment": "staging"}, "invalid_environment")):
            status, body = _get("/admin/analytics/traffic", admin, **params)
            _check(status == 400 and body.get("error", {}).get("code", body.get("code")) == code
                   or (status == 400 and code in str(body)), f"{code} is refused with a 400 ({status})")

        # --- traffic --------------------------------------------------------
        status, t = _get("/admin/analytics/traffic", admin, **f, step="1h")
        _check(status == 200, f"traffic answers ({status})")
        tot = t.get("totals", {})
        # V1: 10 in the window, 5 actions (its 09:00 page repeats the 08:58
        # one), 1 visit (its first began before the window). V2: 2, 2, 1.
        # U1, U2: 2 hits, 2 actions, unidentified. H1: a probe.
        want = {"hits": 15, "actions": 9, "page_views": 3, "visits": 2, "visitors": 2,
                "client_errors": 1, "server_errors": 1, "unidentified_requests": 3}
        for k, v in want.items():
            _check(tot.get(k) == v, f"totals.{k} = {tot.get(k)}, expected {v}")
        pts = {p["at"]: p for p in t.get("points", [])}
        print("      points: " + ", ".join(f"{k[11:16]} hits {p['hits']} actions {p['actions']} visits {p['visits']}"
                                         for k, p in sorted(pts.items())))
        p2, p3 = pts.get("2026-01-05T02:00:00Z", {}), pts.get("2026-01-05T03:00:00Z", {})
        _check(p2.get("hits") == 14 and p2.get("actions") == 8 and p2.get("visits") == 1 and p2.get("visitors") == 2,
               "09:00 local: 14 hits, 8 actions, 1 visit (V2's; V1's began before the window), 2 visitors")
        _check(p3.get("hits") == 1 and p3.get("actions") == 1 and p3.get("visits") == 1,
               "10:00 local: V1 back after 49 idle minutes is a new visit")
        _check(len(pts) == 2, f"an empty hour is no bucket, not a zero ({len(pts)} buckets)")
        _check(tot.get("latency_ms_p95", 0) > 30 and tot.get("latency_ms_avg", 0) < 200,
               f"latency over page views and API calls (avg {tot.get('latency_ms_avg'):.1f}, p95 {tot.get('latency_ms_p95'):.1f})")
        _check(t.get("window", {}).get("step_seconds") == 3600 and t.get("window", {}).get("time_zone"),
               f"the answer says the window it used ({t.get('window')})")

        # --- resources ------------------------------------------------------
        status, res = _get("/admin/analytics/resources", admin, **{**f, "to": "2026-01-05T02:10:00Z"}, step="5m")
        a = (res.get("application") or [{}])[0]
        _check(status == 200 and res.get("tier") == "minute", f"resources answer from the minute tier ({status}, {res.get('tier')})")
        _check(abs(a.get("cpu_percent_avg", 0) - 20) < 1e-6 and a.get("cpu_percent_max") == 25
               and a.get("memory_bytes_avg") == 250 and a.get("memory_bytes_max") == 350 and a.get("memory_bytes_total") == 2000,
               f"services added per minute, then averaged: {a}")
        status, res_h = _get("/admin/analytics/resources", admin, **f, step="1h")
        _check(status == 200 and res_h.get("tier") == "hour", f"an hourly step reads the hour tier ({res_h.get('tier')})")

        # --- flow -----------------------------------------------------------
        status, fl = _get("/admin/analytics/flow", admin, **f)
        apps = fl.get("applications", [])
        _check(status == 200 and len(apps) == 1 and apps[0]["hits"] == 15 and apps[0]["actions"] == 9
               and apps[0]["visits"] == 2 and apps[0]["visitors"] == 2 and apps[0]["server_errors"] == 1,
               f"the application's use: {apps}")
        links = {l["visitor_id"].split("-")[0]: (l["actions"], l["visits"]) for l in fl.get("links", [])}
        _check(links == {"V1": (5, 1), "V2": (2, 1)}, f"visitor -> application, browsers only: {links}")

        # --- errors ---------------------------------------------------------
        status, er = _get("/admin/analytics/errors", admin, **f)
        routes = [(r["method"], r["route"], r["client_errors"], r["server_errors"], r["last_status"]) for r in er.get("routes", [])]
        _check(status == 200 and routes == [("POST", "/items", 0, 1, 500), ("GET", "/items/:id", 1, 0, 404)],
               f"failing routes, server errors first: {routes}")

        # --- heatmap --------------------------------------------------------
        status, hm = _get("/admin/analytics/heatmap", admin, **f, tz="Asia/Bangkok", metric="actions")
        cells = {(c["weekday"], c["hour"]): c["count"] for c in hm.get("cells", [])}
        _check(status == 200 and cells == {(1, 9): 8, (1, 10): 1}, f"actions by local weekday and hour: {cells}")
        status, hm = _get("/admin/analytics/heatmap", admin, **f, tz="UTC", metric="hits")
        cells = {(c["weekday"], c["hour"]): c["count"] for c in hm.get("cells", [])}
        _check(cells == {(1, 2): 14, (1, 3): 1}, f"hits by UTC weekday and hour: {cells}")

        # --- every endpoint, unfiltered, over this stack's real traffic ---
        for ep in ("traffic", "resources", "flow", "errors", "heatmap"):
            status, body = _get(f"/admin/analytics/{ep}", admin)
            _check(status == 200, f"{ep} with no filters, the last 24 hours of real traffic ({status})")
        status, body = _get("/admin/analytics/traffic", admin, **{"from": "2025-11-12T00:00:00Z", "to": "2026-12-12T00:00:00Z"})
        _check(status == 200 and body.get("window", {}).get("step_seconds") == 86400,
               f"a 395-day window answers by the day ({status}, {body.get('window', {}).get('step_seconds')})")
    finally:
        if app_id:
            _unseed(app_id)
            call(BASE_URL, "POST", f"/applications/{app_id}/archive", token=key)
            status, _ = call(BASE_URL, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=key)
            print(f"cleanup: seeded rows removed, application deleted ({status})")
        _restart_platform({})

    print()
    if _failures:
        print(f"{len(_failures)} check(s) failed:")
        for msg in _failures:
            print("  - " + msg)
        return 1
    print("All checks passed.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
