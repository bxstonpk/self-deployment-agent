"""Verification that a build whose images image retention removed can't be
rolled back to, against a live stack:

    python services/platform-api/scripts/verify_image_retention.py

Image retention removes only builds finished more than a day ago, so this
script doesn't wait for it: it deploys two versions, then records the first
build's images as removed (the column the sweep sets, written through the
compose Postgres) and removes its images the way the sweep does. Checks:

  - the rollback to the first version is refused (409
    invalid_rollback_target, naming image retention) before anything starts
  - the live version keeps running and answering
  - the second build's images are untouched

The sweep's own choices (what it keeps, what it removes, that it leaves the
rest of Docker alone) were verified against the local stack's real data,
see the README.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import urllib.request
import uuid
from pathlib import Path

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from platform_auth import api_key_for, call  # noqa: E402
from verify_orphans import BASE_URL, REPO, TEMPLATES, _build, _check, _deploy, _failures, _get  # noqa: E402


def _psql(sql: str) -> str:
    return subprocess.run(["docker", "compose", "exec", "-T", "postgres", "sh", "-c",
                           'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA'],
                          cwd=REPO, input=sql, capture_output=True, text=True).stdout.strip()


def _images() -> set[str]:
    out = subprocess.run(["docker", "images", "--format", "{{.Repository}}:{{.Tag}}"], capture_output=True, text=True).stdout
    return set(out.split())


def main():
    suffix = uuid.uuid4().hex[:6]
    key = api_key_for(BASE_URL, f"retention-{suffix}@sti-th.com", "retention verify")
    name = f"retention-{suffix}"
    app_id = None
    print(f"=== Rollback to a build whose images were removed, against {BASE_URL} ===\n", flush=True)
    try:
        _, deps = call(BASE_URL, "GET", "/departments", token=key)
        dept = deps["departments"][0].get("ID") or deps["departments"][0]["id"]
        yaml = (TEMPLATES / "deployment.yaml").read_text().replace("<application-name>", name) \
            .replace("<department>", "IT").replace("<python | nodejs | typescript | go>", "go")
        _, app = call(BASE_URL, "POST", "/applications", {"name": name, "description": "retention verification",
                                                          "owning_department_id": dept, "deployment_yaml_draft": yaml}, token=key)
        app_id = app["id"]
        call(BASE_URL, "PUT", f"/applications/{app_id}/profile", {
            "purpose": "retention verification", "handles_personal_data": False,
            "frontend": "react", "backend": "go", "database": "mysql"}, token=key)
        call(BASE_URL, "POST", f"/applications/{app_id}/validate", token=key)

        b1 = _build(app_id, key, "v1")
        first = _deploy(app_id, key)
        b2 = _build(app_id, key, "v2")
        second = _deploy(app_id, key)
        if not _check(first.get("status") == "running" and second.get("status") == "running", "two versions went live"):
            return 1

        # What the sweep does to a build no one can roll back to any more.
        for ref in b1["image_refs"].values():
            subprocess.run(["docker", "rmi", ref], capture_output=True)
        _psql(f"UPDATE builds SET images_removed_at = now() WHERE id = '{b1['id']}';")
        _check(not (set(b1["image_refs"].values()) & _images()), "the first build's images are removed")

        status, body = call(BASE_URL, "POST", f"/applications/{app_id}/rollback", {"target_deployment_id": first["id"]}, token=key)
        err = body.get("error", {})
        _check(status == 409 and err.get("code") == "invalid_rollback_target" and "image retention" in err.get("message", ""),
               f"the rollback to it is refused ({status} {err.get('code')}: {err.get('message')})")
        _, live = call(BASE_URL, "GET", f"/applications/{app_id}/deployments/latest", token=key)
        _check(live.get("id") == second["id"] and live.get("status") == "running",
               f"the live version is still the latest and running ({live.get('status')})")
        status, _ = _get(f"{BASE_URL}/run/{name}/api/")
        _check(status == 200, f"and answering ({status})")
        _check(set(b2["image_refs"].values()) <= _images(), "the second build's images are untouched")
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
