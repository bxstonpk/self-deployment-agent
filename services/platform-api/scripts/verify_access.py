"""Verifies user access control (DEC-038) against the running stack:
administrators and approver keys set through the API the Portal uses, with
no .env change and no restart in between.

Restarts platform-api with a fresh administrator in PLATFORM_ADMIN_EMAILS
and no PLATFORM_APPROVER_KEYS, then checks:

  - only an administrator reads or changes access; never with an API key
  - making IT an administrator takes effect on IT's very next request;
    IT can't remove their own access nor the .env administrator's
  - with no approver key, an owner approves their own production deploy
  - a key made by `company-deploy approver keygen` and pasted in makes
    signed approval required at once: the owner can no longer approve,
    and `company-deploy approve` with that key puts the deployment live
  - duplicates and a line that isn't a key are refused; the last key
    can't be removed; removing a key ends its holder's approver role
  - every change is audited and told to the people concerned
  - after a restart, what was set in the Portal is still there

Cleans up: deletes the application, removes this run's Portal grants from
the database (the API never removes the last key, by design), and restarts
platform-api with its normal environment.

    python services/platform-api/scripts/verify_access.py
"""

from __future__ import annotations

import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.request
import uuid
from pathlib import Path

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from platform_auth import api_key_for, call, session_for  # noqa: E402

BASE_URL = os.environ.get("PLATFORM_API_BASE_URL", "http://localhost:8099")
REPO = Path(__file__).resolve().parents[3]
CLI = REPO / "services" / "mcp-server" / ".venv" / "Scripts" / "company-deploy.exe"
if not CLI.exists():
    CLI = REPO / "services" / "mcp-server" / ".venv" / "bin" / "company-deploy"
_failures: list[str] = []
# Every account this run makes, so cleanup finds them even after a crash.
_created: dict = {"app_id": None, "owner_key": None, "user_ids": []}
REVIEW = "# Review\n\nWorkflow: GET / answers.\nFiles: api/main.go (the handler), api/go.mod.\nChanged: first version.\n"


def _check(cond, msg):
    print(("OK:   " if cond else "FAIL: ") + msg, flush=True)
    if not cond:
        _failures.append(msg)
    return cond


def _restart(extra):
    subprocess.run(["docker", "compose", "up", "-d", "--force-recreate", "platform-api"], cwd=REPO,
                   env={**os.environ, **extra}, capture_output=True, check=True)
    for _ in range(90):
        try:
            urllib.request.urlopen(BASE_URL + "/healthz", timeout=5)
            return
        except Exception:
            time.sleep(1)
    raise SystemExit("platform-api did not come back")


def _psql(sql):
    return subprocess.run(["docker", "compose", "exec", "-T", "postgres", "sh", "-c",
                           'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA'],
                          cwd=REPO, input=sql, capture_output=True, text=True).stdout.strip()


def _cli(args, env):
    r = subprocess.run([str(CLI), *args], capture_output=True, text=True,
                       env={**os.environ, **env, "PYTHONIOENCODING": "utf-8"}, timeout=600)
    return r.returncode, r.stdout + r.stderr


def _code(body):
    return (body.get("error") or {}).get("code")


def _keygen(email, tmp, api_key):
    creds = tmp / f"{email}.json"
    creds.write_text(json.dumps({"platform_url": BASE_URL, "api_key": api_key, "key_id": "", "key_name": "verify",
                                 "email": email, "expires_at": ""}))
    pem = tmp / f"{email}.pem"
    env = {"COMPANY_DEPLOY_CREDENTIALS": str(creds), "COMPANY_DEPLOY_APPROVER_PASSPHRASE": "correct horse battery staple",
           "PLATFORM_API_BASE_URL": BASE_URL}
    code, out = _cli(["approver", "keygen", "--key", str(pem)], env)
    line = next((l.strip().split("=", 1)[1] for l in out.splitlines() if "PLATFORM_APPROVER_KEYS=" in l), "")
    return line, pem, env


def main() -> int:
    tag = uuid.uuid4().hex[:6]
    root_email = f"uac-root-{tag}@example.com"
    _restart({"PLATFORM_ADMIN_EMAILS": root_email, "PLATFORM_APPROVER_KEYS": ""})
    try:
        run(tag, root_email)
    finally:
        app_id, owner_key, user_ids = _created["app_id"], _created["owner_key"], _created["user_ids"]
        if app_id and owner_key:
            call(BASE_URL, "POST", f"/applications/{app_id}/suspend", token=owner_key)
            call(BASE_URL, "POST", f"/applications/{app_id}/archive", token=owner_key)
            call(BASE_URL, "POST", f"/applications/{app_id}/delete", {"confirm": True}, token=owner_key)
        if user_ids:
            ids = ",".join(f"'{i}'" for i in user_ids)
            _psql(f"DELETE FROM approver_keys WHERE user_id IN ({ids}); DELETE FROM platform_admins WHERE user_id IN ({ids});")
        _restart({})
    if _failures:
        print(f"\n{len(_failures)} check(s) failed")
        return 1
    print("\nall checks passed")
    return 0


def run(tag, root_email):
    it_email, owner_email, bob_email = (f"uac-it-{tag}@example.com", f"uac-owner-{tag}@example.com",
                                        f"uac-bob-{tag}@example.com")
    root = session_for(BASE_URL, root_email, "UAC Root")
    root_key = api_key_for(BASE_URL, root_email, "uac root")
    it = session_for(BASE_URL, it_email, "UAC IT")
    it_key = api_key_for(BASE_URL, it_email, "uac it")
    bob = session_for(BASE_URL, bob_email, "UAC Bob")
    owner = session_for(BASE_URL, owner_email, "UAC Owner")
    owner_key = api_key_for(BASE_URL, owner_email, "uac owner")
    me = lambda tok: call(BASE_URL, "GET", "/auth/me", token=tok)[1]  # noqa: E731
    ids = {e: me(t)["user"]["id"] for e, t in ((root_email, root), (it_email, it), (bob_email, bob), (owner_email, owner))}
    _created["user_ids"] = list(ids.values())
    _created["owner_key"] = owner_key

    print("-- who may read and change access")
    s, ov = call(BASE_URL, "GET", "/admin/access", token=root)
    _check(s == 200 and [a["source"] for a in ov.get("admins", [])] == ["settings"] and ov.get("keys") == []
           and ov.get("signed_approvals") is False, f"start: one .env administrator, no keys ({s})")
    _check(call(BASE_URL, "GET", "/admin/access", token=bob)[0] == 403, "an employee can't read access")
    s, b = call(BASE_URL, "PUT", f"/admin/access/admins/{ids[bob_email]}", token=bob)
    _check(s == 403, f"an employee can't make anyone an administrator ({s})")
    s, b = call(BASE_URL, "PUT", f"/admin/access/admins/{ids[it_email]}", token=root_key)
    _check(s == 403 and _code(b) == "session_required", f"not with an API key ({s} {_code(b)})")

    print("-- making IT an administrator, no restart")
    _check(me(it).get("is_admin") is False, "IT is not an administrator yet")
    s, _ = call(BASE_URL, "PUT", f"/admin/access/admins/{ids[it_email]}", token=root)
    _check(s == 200, f"root makes IT an administrator ({s})")
    _check(me(it).get("is_admin") is True, "IT's very next request is an administrator's")
    _check(call(BASE_URL, "GET", "/admin/users", token=it)[0] == 200, "IT can use the Users page's API")
    s, b = call(BASE_URL, "PUT", f"/admin/access/admins/{ids[it_email]}", token=root)
    _check(s == 409 and _code(b) == "already_admin", f"granting twice is refused ({s})")
    s, b = call(BASE_URL, "DELETE", f"/admin/access/admins/{ids[it_email]}", token=it)
    _check(s == 400 and _code(b) == "revoke_own_admin", f"IT can't remove their own access ({s})")
    s, b = call(BASE_URL, "DELETE", f"/admin/access/admins/{ids[root_email]}", token=it)
    _check(s == 409 and _code(b) == "set_in_settings", f"nor the .env administrator's ({s})")
    s, b = call(BASE_URL, "PUT", f"/admin/access/admins/{ids[bob_email]}", token=it)
    s2, _ = call(BASE_URL, "DELETE", f"/admin/access/admins/{ids[bob_email]}", token=it)
    _check(s == 200 and s2 == 200 and me(bob).get("is_admin") is False, "IT grants and removes Bob")

    print("-- no key yet: the owner approves")
    _, deps = call(BASE_URL, "GET", "/departments", token=owner_key)
    dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
    name = f"uac-{tag}"
    yaml = f"app:\n  name: {name}\n  owner: IT\nservices:\n  api:\n    runtime: go\n    port: 8080\nscaling:\n  min: 1\n"
    _, app = call(BASE_URL, "POST", "/applications", {"name": name, "description": "access control", "owning_department_id": dept,
                                                      "deployment_yaml_draft": yaml}, token=owner_key)
    app_id = app["id"]
    _created["app_id"] = app_id
    call(BASE_URL, "PUT", f"/applications/{app_id}/profile", {"purpose": "access control verification", "handles_personal_data": False}, token=owner_key)
    call(BASE_URL, "POST", f"/applications/{app_id}/validate", token=owner_key)
    src = b'package main\nimport ("fmt";"net/http")\nfunc main(){http.HandleFunc("/",func(w http.ResponseWriter,r *http.Request){fmt.Fprintln(w,"uac build")});http.ListenAndServe(":8080",nil)}\n'
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for fname, data in (("api/main.go", src), ("api/go.mod", b"module uac\n\ngo 1.25\n")):
            info = tarfile.TarInfo(fname)
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
    req = urllib.request.Request(f"{BASE_URL}/applications/{app_id}/build", data=buf.getvalue(), method="POST",
                                 headers={"Authorization": f"Bearer {owner_key}", "Content-Type": "application/gzip"})
    built = urllib.request.urlopen(req, timeout=900).read().decode()
    print("    build: " + built[:300])
    _, dep = call(BASE_URL, "POST", f"/applications/{app_id}/deploy", {"environment": "production", "test_report": "ok", "review_document": REVIEW}, token=owner_key)
    if not _check(dep.get("status") == "pending_approval", f"a production deploy waits ({dep.get('status')})"):
        print(f"    {dep}")
    s, b = call(BASE_URL, "POST", f"/deployments/{dep.get('id')}/approve", {"decision": "approve"}, token=owner)
    _check(s == 200 and b.get("status") in ("running", "deploying"), f"with no key, the owner approves it ({s} {b.get('status')})")

    print("-- an approver key pasted in")
    tmp = Path(tempfile.mkdtemp(prefix="uac-"))
    it_line, it_pem, it_env = _keygen(it_email, tmp, it_key)
    _check(it_line.startswith(it_email + "=ed25519:"), "company-deploy approver keygen printed IT's public key")
    s, b = call(BASE_URL, "POST", "/admin/access/keys", {"key": "not a key", "label": ""}, token=root)
    _check(s == 400 and _code(b) == "bad_approver_key", f"a line that isn't a key is refused ({s})")
    s, b = call(BASE_URL, "POST", "/admin/access/keys", {"key": it_line, "label": "IT notebook"}, token=bob)
    _check(s == 403, f"an employee can't add a key ({s})")
    s, b = call(BASE_URL, "POST", "/admin/access/keys", {"key": it_line, "label": "IT notebook"}, token=root)
    it_key_id = b.get("key", {}).get("id", "")
    _check(s == 201 and b["key"]["email"] == it_email and b["key"]["fingerprint"].startswith("SHA256:"), f"root adds IT's key ({s})")
    _check(me(it).get("is_approver") is True, "IT is an approver on the very next request")
    _, pol = call(BASE_URL, "GET", "/policy", token=owner_key)
    _check(pol.get("signed_approval") is True and pol.get("approvers") == [it_email], f"/policy says signed, by IT ({pol.get('approvers')})")
    s, b = call(BASE_URL, "POST", "/admin/access/keys", {"key": it_line, "label": ""}, token=root)
    _check(s == 409 and _code(b) == "approver_key_exists", f"the same key twice is refused ({s})")
    s, b = call(BASE_URL, "DELETE", f"/admin/access/keys/{it_key_id}", token=root)
    _check(s == 409 and _code(b) == "last_approver_key", f"the last key can't be removed ({s})")

    print("-- the key signs a production approval")
    _, dep2 = call(BASE_URL, "POST", f"/applications/{app_id}/deploy", {"environment": "production", "test_report": "go test ok", "review_document": REVIEW}, token=owner_key)
    dep2_id = dep2.get("id", "")
    _check(dep2.get("status") == "pending_approval", f"the next production deploy waits ({dep2.get('status')})")
    s, b = call(BASE_URL, "POST", f"/deployments/{dep2_id}/approve", {"decision": "approve"}, token=owner)
    _check(s == 403 and _code(b) == "signed_approval_required", f"the owner can no longer approve it ({s} {_code(b)})")
    _, notes = call(BASE_URL, "GET", "/notifications", token=it)
    _check(any(dep2_id in n.get("detail", "") for n in notes.get("notifications", [])), "IT is told it's waiting")
    code, out = _cli(["approve", dep2_id, "--yes", "--reason", "reviewed", "--key", str(it_pem)], it_env)
    _check(code == 0 and "now running" in out, f"company-deploy approve with IT's key puts it live ({code})")
    if code != 0:
        print("    " + out.strip().replace("\n", "\n    "))
    page = urllib.request.urlopen(f"{BASE_URL}/run/{name}/api/", timeout=60).read().decode()
    _check("uac build" in page, "the approved build answers")

    print("-- a second key, then IT's removed")
    root_line, _, _ = _keygen(root_email, tmp, root_key)
    s, b = call(BASE_URL, "POST", "/admin/access/keys", {"key": root_line, "label": "root"}, token=it)
    _check(s == 201, f"IT (an administrator now) adds root's key ({s})")
    s, b = call(BASE_URL, "DELETE", f"/admin/access/keys/{it_key_id}", token=root)
    _check(s == 200, f"IT's key removed ({s})")
    _check(me(it).get("is_approver") is False, "IT is no longer an approver")
    _, pol = call(BASE_URL, "GET", "/policy", token=owner_key)
    _check(pol.get("approvers") == [root_email], f"/policy: root only ({pol.get('approvers')})")

    print("-- audit and notifications")
    _, audit = call(BASE_URL, "GET", "/audit-log?limit=200", token=root)
    actions = [e.get("action") for e in audit.get("entries", [])]
    for a in ("access.grant_admin", "access.add_approver_key", "access.revoke_approver_key"):
        _check(a in actions, f"root's audit log has {a}")
    _, audit = call(BASE_URL, "GET", "/audit-log?limit=200", token=it)
    _check("access.revoke_admin" in [e.get("action") for e in audit.get("entries", [])], "IT's audit log has access.revoke_admin (Bob)")
    _, notes = call(BASE_URL, "GET", "/notifications", token=it)
    titles = [n.get("title", "") for n in notes.get("notifications", [])]
    _check(any("is now an administrator" in t for t in titles) and any(t == f"Approver key added for {it_email}" for t in titles)
           and any(t == f"Approver key removed for {it_email}" for t in titles), "IT was told of each change to their access")

    print("-- kept across a restart")
    _restart({"PLATFORM_ADMIN_EMAILS": root_email, "PLATFORM_APPROVER_KEYS": ""})
    root2 = session_for(BASE_URL, root_email)
    it2 = session_for(BASE_URL, it_email)
    _, ov = call(BASE_URL, "GET", "/admin/access", token=root2)
    _check(me(it2).get("is_admin") is True and [k["email"] for k in ov.get("keys", [])] == [root_email]
           and ov.get("signed_approvals") is True, "IT is still an administrator and root's key still counts")
    s, _ = call(BASE_URL, "DELETE", f"/admin/access/admins/{ids[it_email]}", token=root2)
    _check(s == 200 and call(BASE_URL, "GET", "/admin/access", token=it2)[0] == 403, "root removes IT; IT is refused at once")


if __name__ == "__main__":
    sys.exit(main())
