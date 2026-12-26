"""Working together on an application (DEC-040).

    sync_application  bring a co-worker's newer version into a folder you work in
    get_requests      what the people who work on an application asked of each other
    raise_request     ask the others (or one of them) for a change
    update_request    take, finish, dismiss or reopen a request

sync_application is a three-way merge, file by file, between the version
the folder started from (its base, .company-deploy/project.json), the
folder as it is, and the newest version on the platform:

  - changed only on the platform: taken (added, updated or removed);
  - changed only here: kept;
  - changed on both sides in different lines of a text file: merged;
  - changed on both sides in the same lines (or a binary file): a conflict.
    The local file is left as it is; the platform's version and the base
    are written under .company-deploy/conflicts/ for Claude to merge, and
    deploys are refused until sync_application(conflicts_resolved=true).

Only the service folders are compared, as the packer uploads them: never
.env, secrets, dependencies or build output, nor anything outside them.
"""

from __future__ import annotations

import shutil
from pathlib import Path
from typing import Any

from ..envelope import ErrorCode, ToolError, success
from ..platform_client import PlatformClient
from ..project_state import (
    archive_files, conflicts_dir, local_files, merge3, read_state, target_path, write_file, write_state,
)

_ROLES = {"primary": "owner", "secondary": "co-owner", "technical": "contributor"}


def _norm(content: bytes | None) -> bytes | None:
    """Line endings don't count as a change: an editor on Windows may write
    CRLF where the platform's copy has LF."""
    return content.replace(b"\r\n", b"\n") if content is not None and b"\r\n" in content else content


def _root(project_path: str) -> Path:
    root = Path(project_path).expanduser()
    if not root.is_absolute():
        raise ToolError(ErrorCode.VALIDATION_ERROR, "project_path must be an absolute path")
    if not root.is_dir():
        raise ToolError(ErrorCode.VALIDATION_ERROR, f"{root} is not a folder")
    return root


def _who(h: dict[str, Any] | None) -> str:
    if not h:
        return ""
    where = " (dev copy)" if h.get("dev_copy") else ""
    return f"{h.get('by')}, {h.get('at')}{where}, build {str(h.get('build_id', ''))[:8]}"


async def _files_of(client: PlatformClient, application_id: str, build_id: str) -> dict[str, bytes]:
    data, meta = await client.checkout(application_id, build_id)
    return archive_files(data, meta.get("x-source-sha256", ""))


async def sync_application(
    client: PlatformClient, project_path: str, application_id: str | None = None, conflicts_resolved: bool = False,
) -> dict[str, Any]:
    root = _root(project_path)
    state = read_state(root) or {}
    pending = list(state.get("conflicts") or [])

    if conflicts_resolved:
        if not pending:
            return success({"project_path": str(root), "conflicts": [], "note": "There were no conflicts to resolve."})
        shutil.rmtree(conflicts_dir(root), ignore_errors=True)
        write_state(root, state["application_id"], state["base_build_id"])
        return success({
            "project_path": str(root),
            "resolved": pending,
            "note": "Recorded as merged. Deploy again (deploy_application to dev) and give the employee the url.",
        })
    if pending:
        raise ToolError(ErrorCode.VALIDATION_ERROR, (
            "this folder still has conflicts from the last sync: " + ", ".join(pending) + ". Merge each one first "
            "(the co-worker's version is under .company-deploy/conflicts/incoming/, the version both started from "
            "under .company-deploy/conflicts/base/), then call sync_application(project_path, conflicts_resolved=true)."
        ))

    recorded = state.get("application_id")
    if application_id and recorded and application_id != recorded:
        raise ToolError(ErrorCode.VALIDATION_ERROR,
                        f"this folder is application {recorded} (its .company-deploy/project.json), not {application_id}")
    app_id = application_id or recorded
    if not app_id:
        raise ToolError(ErrorCode.VALIDATION_ERROR, (
            "this folder doesn't say which application it is (no .company-deploy/project.json): pass application_id"
        ))

    info = await client.get_head(app_id)
    app_id = info.get("application_id") or app_id
    head = info.get("head")
    building = info.get("building") or []
    base_id = state.get("base_build_id") or ""
    assumed = False
    if not head:
        if not state:
            write_state(root, app_id, "")
        return success({"project_path": str(root), "application_id": app_id, "up_to_date": True,
                        "note": "Nothing has been deployed yet: there is nothing to bring in."})
    if not base_id:
        mine = info.get("mine")
        if not mine:
            raise ToolError(ErrorCode.VALIDATION_ERROR, (
                "this folder doesn't record which version it started from, and you have never deployed this "
                "application, so there is no common starting point to merge from. Check the newest version out into "
                "a new folder (checkout_application) and carry your changes across by hand. Nothing was changed."
            ))
        base_id, assumed = mine["build_id"], True

    common = {
        "project_path": str(root),
        "application_id": app_id,
        "application_name": info.get("application_name"),
        "your_role": _ROLES.get(info.get("your_role", ""), info.get("your_role", "")),
        "coworkers": info.get("coworkers") or [],
    }
    if building:
        common["still_building"] = [_who(b) for b in building]
        common["building_note"] = (
            "A co-worker's build is still running: once it finishes, sync again before deploying, or the platform "
            "refuses the deploy."
        )
    if head["build_id"] == base_id:
        write_state(root, app_id, base_id)
        return success({**common, "up_to_date": True, "newest": _who(head),
                        "note": "This folder already has the newest version: nothing to bring in."})

    base = await _files_of(client, app_id, base_id)
    newest = await _files_of(client, app_id, head["build_id"])
    services = sorted({p.split("/", 1)[0] for p in (*base, *newest) if "/" in p})
    local = local_files(root, services)

    taken: list[str] = []
    removed: list[str] = []
    merged: list[str] = []
    conflicts: list[str] = []
    for rel in sorted(set(base) | set(newest) | set(local)):
        raw_local = local.get(rel)
        b, n, l = _norm(base.get(rel)), _norm(newest.get(rel)), _norm(raw_local)
        if n == b or l == n:
            continue  # nothing new from the platform, or already the same
        if l == b:
            if n is None:
                target_path(root, rel).unlink(missing_ok=True)
                removed.append(rel)
            else:
                write_file(root, rel, newest[rel])
                taken.append(rel)
            continue
        if b is not None and n is not None and l is not None:
            out = merge3(b, l, n)
            if out is not None:
                if raw_local is not None and b"\r\n" in raw_local:
                    out = out.replace(b"\n", b"\r\n")  # keep the local file's line endings
                write_file(root, rel, out)
                merged.append(rel)
                continue
        conflicts.append(rel)
        if n is not None:
            write_file(conflicts_dir(root) / "incoming", rel, newest[rel])
        if b is not None:
            write_file(conflicts_dir(root) / "base", rel, base[rel])

    write_state(root, app_id, head["build_id"], conflicts)
    data = {
        **common,
        "up_to_date": False,
        "brought_in": _who(head),
        "base_was": base_id,
        "taken": taken,
        "removed": removed,
        "merged": merged,
        "conflicts": conflicts,
    }
    if assumed:
        data["base_note"] = (
            "This folder didn't record which version it started from; your own last deploy was taken as that point."
        )
    if conflicts:
        data["next_steps"] = (
            "Some files were changed in the same places here and by the co-worker. Each local file is left as it "
            "was; their version is .company-deploy/conflicts/incoming/<path> and the version you both started from "
            ".company-deploy/conflicts/base/<path>. Merge each so BOTH changes survive (ask the employee when the "
            "two changes really contradict each other), then call sync_application(project_path, "
            "conflicts_resolved=true). Deploys from this folder are refused until then."
        )
    else:
        data["next_steps"] = (
            "Their changes are in this folder now, alongside yours. Tell the employee what came in and from whom, "
            "check it still works together, then deploy (to dev) as usual."
        )
    return success(data)


async def get_requests(
    client: PlatformClient, application_id: str | None = None, include_finished: bool = False,
) -> dict[str, Any]:
    if application_id:
        requests = await client.list_requests(application_id, include_finished)
        scope = "this application's " + ("requests" if include_finished else "open and in-progress requests")
    else:
        requests = await client.waiting_requests()
        scope = ("requests waiting for you, across every application you work on: assigned to you, or to anyone "
                 "and raised by someone else")
    return success({
        "requests": requests,
        "scope": scope,
        "note": (
            "Tell the employee about these once, briefly (who asked, what, which page), and ask which to do. When "
            "one is taken, update_request(status=\"in_progress\"); when it is deployed, update_request(status="
            "\"done\", note=what was changed and where to see it)." if requests else "Nothing is waiting."
        ),
    })


async def raise_request(
    client: PlatformClient, application_id: str, title: str, detail: str = "", page: str = "",
    assignee_email: str | None = None,
) -> dict[str, Any]:
    req = await client.raise_request(application_id, title, detail, page, assignee_email or "")
    who = req.get("assignee_email") or "everyone who works on the application"
    return success({
        "request": req,
        "note": f"Raised; {who} is told, and their AI assistant sees it with get_requests.",
    })


_STATUSES = {"in_progress", "done", "dismissed", "open"}


async def update_request(
    client: PlatformClient, application_id: str, request_id: str, status: str, note: str | None = None,
) -> dict[str, Any]:
    if status not in _STATUSES:
        raise ToolError(ErrorCode.VALIDATION_ERROR,
                        'status is "in_progress" (taking it), "done", "dismissed" or "open" (reopening it)')
    if status in ("done", "dismissed") and not (note or "").strip():
        raise ToolError(ErrorCode.VALIDATION_ERROR,
                        "say what was done (done) or why not (dismissed): note is required")
    req = await client.move_request(application_id, request_id, status, note or "")
    return success({"request": req, "note": "Updated; the people concerned are told."})
