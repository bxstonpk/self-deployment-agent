"""Verifies changing a password and an administrator's reset (DEC-037)
against the running stack.

Restarts platform-api with a fresh administrator in PLATFORM_ADMIN_EMAILS,
registers a fresh employee, and checks:

  - changing one's own password needs the current one, refuses the same one
    and a short one, ends the other Portal sessions, keeps the session used
    and the API key, and the old password stops working
  - only an administrator lists accounts and resets a password, never their
    own, and an unknown account is 404
  - a reset returns a temporary password once, ends every Portal session,
    keeps the API key working, notifies the employee and is audited
  - signed in with it, the session can do nothing but /auth/me, /auth/logout
    and /auth/password (403 password_change_required elsewhere)
  - setting a new password lifts that
  - the temporary password is in neither the database dump nor the logs
  - the Portal's /account and /users pages are served by the gateway

Restarts platform-api with its normal environment afterwards. Leaves the two
test accounts behind (accounts can't be deleted).

    docker compose build platform-api gateway && docker compose up -d
    python services/platform-api/scripts/verify_passwords.py
"""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
import time
import urllib.request
import uuid

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from platform_auth import PASSWORD, api_key_for, call, session_for  # noqa: E402

BASE_URL = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
GATEWAY_URL = os.environ.get("GATEWAY_BASE_URL", "http://localhost:8098")
REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
_failures: list[str] = []


def _check(cond, msg):
    print(("OK:   " if cond else "FAIL: ") + msg, flush=True)
    if not cond:
        _failures.append(msg)
    return cond


def _restart_platform(extra_env):
    env = {**os.environ, **extra_env}
    subprocess.run(["docker", "compose", "up", "-d", "--force-recreate", "platform-api"], cwd=REPO, env=env,
                   capture_output=True, check=True)
    for _ in range(90):
        try:
            urllib.request.urlopen(BASE_URL + "/healthz", timeout=5)
            return
        except Exception:
            time.sleep(1)
    raise SystemExit("platform-api did not come back")


def _code(body):
    return (body.get("error") or {}).get("code")


def _login(email, password):
    return call(BASE_URL, "POST", "/auth/login", {"email": email, "password": password})


def main() -> int:
    tag = uuid.uuid4().hex[:8]
    admin_email = f"pw-admin-{tag}@example.com"
    emp_email = f"pw-employee-{tag}@example.com"
    _restart_platform({"PLATFORM_ADMIN_EMAILS": admin_email})
    try:
        run(admin_email, emp_email)
    finally:
        _restart_platform({})
    if _failures:
        print(f"\n{len(_failures)} check(s) failed")
        return 1
    print("\nall checks passed")
    return 0


def run(admin_email, emp_email):
    admin = session_for(BASE_URL, admin_email, "Password Admin")
    first = session_for(BASE_URL, emp_email, "Password Employee", "Sales")
    key = api_key_for(BASE_URL, emp_email, "password check")  # signs in once more too
    _, second = _login(emp_email, PASSWORD)
    second = second["token"]

    print("-- changing one's own password")
    new_pw = "employee-new-password-1"
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": "wrong-password-x", "new_password": new_pw}, first)
    _check(s == 400 and _code(b) == "wrong_current_password", f"wrong current password refused ({s} {_code(b)})")
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": PASSWORD, "new_password": PASSWORD}, first)
    _check(s == 400 and _code(b) == "same_password", f"same password refused ({s} {_code(b)})")
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": PASSWORD, "new_password": "short"}, first)
    _check(s == 400, f"short password refused ({s} {_code(b)})")
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": PASSWORD, "new_password": new_pw}, key)
    _check(s in (401, 403), f"an API key can't change the password ({s} {_code(b)})")
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": PASSWORD, "new_password": new_pw}, first)
    _check(s == 200 and b.get("changed") is True, f"password changed ({s})")
    _check(b.get("other_sessions_ended", 0) >= 2, f"other sessions ended: {b.get('other_sessions_ended')}")
    _check(call(BASE_URL, "GET", "/auth/me", token=first)[0] == 200, "the session used still works")
    _check(call(BASE_URL, "GET", "/auth/me", token=second)[0] == 401, "another session was signed out")
    _check(call(BASE_URL, "GET", "/auth/me", token=key)[0] == 200, "the API key still works")
    _check(_login(emp_email, PASSWORD)[0] == 401, "the old password no longer signs in")
    _check(_login(emp_email, new_pw)[0] == 200, "the new password signs in")

    print("-- who may list and reset")
    s, _ = call(BASE_URL, "GET", "/admin/users", token=first)
    _check(s == 403, f"an employee can't list accounts ({s})")
    s, b = call(BASE_URL, "GET", "/admin/users", token=admin)
    users = {u["email"]: u for u in b.get("users", [])}
    _check(s == 200 and admin_email in users and emp_email in users, f"administrator lists accounts ({s}, {len(users)})")
    emp = users.get(emp_email, {})
    _check(users.get(admin_email, {}).get("is_admin") is True and emp.get("is_admin") is False,
           "the list marks who is an administrator")
    _check(emp.get("has_password") is True and emp.get("password_must_change") is False, "password state shown")
    emp_id = emp.get("id", "")
    s, b = call(BASE_URL, "POST", f"/admin/users/{users[admin_email]['id']}/password-reset", token=admin)
    _check(s == 400 and _code(b) == "reset_own_password", f"own reset refused ({s} {_code(b)})")
    s, b = call(BASE_URL, "POST", f"/admin/users/{uuid.uuid4()}/password-reset", token=admin)
    _check(s == 404, f"unknown account is 404 ({s})")
    s, b = call(BASE_URL, "POST", f"/admin/users/{emp_id}/password-reset", token=first)
    _check(s == 403, f"an employee can't reset ({s})")
    admin_key = api_key_for(BASE_URL, admin_email, "admin password check")
    s, b = call(BASE_URL, "POST", f"/admin/users/{emp_id}/password-reset", token=admin_key)
    _check(s in (401, 403), f"an administrator's API key can't reset ({s})")

    print("-- the reset")
    _, third = _login(emp_email, new_pw)
    third = third["token"]
    s, b = call(BASE_URL, "POST", f"/admin/users/{emp_id}/password-reset", token=admin)
    temp = b.get("temporary_password", "")
    _check(s == 200 and re.fullmatch(r"[A-Za-z2-9]{4}(-[A-Za-z2-9]{4}){3}", temp or "") is not None,
           f"temporary password returned ({s}, shape ok)")
    _check(b.get("user", {}).get("password_must_change") is True, "the account must change its password")
    _check(call(BASE_URL, "GET", "/auth/me", token=first)[0] == 401
           and call(BASE_URL, "GET", "/auth/me", token=third)[0] == 401, "every Portal session ended")
    _check(call(BASE_URL, "GET", "/applications", token=key)[0] == 200, "the API key keeps working")
    _check(_login(emp_email, new_pw)[0] == 401, "the previous password no longer signs in")

    s, b = call(BASE_URL, "GET", "/notifications", token=key)
    _check("Your password was reset" in json.dumps(b), "the employee was notified")
    s, b = call(BASE_URL, "GET", f"/audit-log?action=auth.reset_password&resource_id={emp_id}", token=admin)
    entries = b.get("entries", [])
    _check(s == 200 and len(entries) == 1, f"the reset is audited ({s}, {len(entries)})")
    _check(temp not in json.dumps(entries), "the audit entry doesn't carry the temporary password")

    print("-- signed in with the temporary password")
    s, b = _login(emp_email, temp)
    _check(s == 200 and b.get("user", {}).get("password_must_change") is True, f"signs in, flagged ({s})")
    tsess = b.get("token", "")
    _check(call(BASE_URL, "GET", "/auth/me", token=tsess)[0] == 200, "/auth/me allowed")
    s, b = call(BASE_URL, "GET", "/applications", token=tsess)
    _check(s == 403 and _code(b) == "password_change_required", f"everything else refused ({s} {_code(b)})")
    s, b = call(BASE_URL, "GET", "/auth/api-keys", token=tsess)
    _check(s == 403 and _code(b) == "password_change_required", f"key management refused too ({s} {_code(b)})")
    final_pw = "employee-final-password-2"
    s, b = call(BASE_URL, "POST", "/auth/password", {"current_password": temp, "new_password": final_pw}, tsess)
    _check(s == 200, f"new password set with the temporary one ({s})")
    _check(call(BASE_URL, "GET", "/applications", token=tsess)[0] == 200, "the same session now works")
    s, b = call(BASE_URL, "GET", "/auth/me", token=tsess)
    _check(b.get("user", {}).get("password_must_change") is False, "/auth/me no longer flags it")
    _check(_login(emp_email, temp)[0] == 401, "the temporary password no longer signs in")

    print("-- the temporary password isn't kept")
    dump = subprocess.run(
        ["docker", "compose", "exec", "-T", "postgres", "sh", "-c", 'pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"'],
        cwd=REPO, capture_output=True, text=True, encoding="utf-8", errors="replace")
    _check(dump.returncode == 0 and len(dump.stdout) > 1000, "database dumped")
    _check(temp not in dump.stdout and final_pw not in dump.stdout, "no plaintext password in the database")
    logs = subprocess.run(["docker", "compose", "logs", "platform-api"], cwd=REPO, capture_output=True, text=True,
                          encoding="utf-8", errors="replace")
    _check(temp not in logs.stdout + logs.stderr, "no temporary password in platform-api's logs")

    print("-- the Portal's pages")
    for page in ("account", "users"):
        try:
            with urllib.request.urlopen(f"{GATEWAY_URL}/{page}", timeout=10) as resp:
                html = resp.read().decode("utf-8", "replace")
                _check(resp.status == 200 and '<div id="root">' in html, f"gateway serves the Portal at /{page}")
        except Exception as e:  # noqa: BLE001
            _check(False, f"gateway /{page}: {e}")


if __name__ == "__main__":
    sys.exit(main())
