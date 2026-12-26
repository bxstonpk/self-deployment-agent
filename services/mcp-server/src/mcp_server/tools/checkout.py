"""checkout_application: a co-worker takes an application's source to carry
on its work (DEC-039).

The platform checks who may: only the application's owners, co-owners and
contributors (of it or its dev copy). This tool adds what only the machine
can do: check the archive's SHA-256 against the platform's, and unpack it
without letting any entry land outside the project folder.
"""

from __future__ import annotations

import hashlib
import io
import tarfile
from pathlib import Path, PurePosixPath
from typing import Any

from ..envelope import ErrorCode, ToolError, success
from ..platform_client import PlatformClient

_ROLES = {"primary": "owner", "secondary": "co-owner", "technical": "contributor"}
# An archive the platform made from a project folder is small; refuse one
# that unpacks to something absurd.
_MAX_UNPACKED = 500 * 1024 * 1024


def _safe_members(tar: tarfile.TarFile) -> list[tarfile.TarInfo]:
    """Regular files and folders only, each staying inside the folder."""
    members = []
    total = 0
    for m in tar.getmembers():
        name = PurePosixPath(m.name)
        if name.is_absolute() or ".." in name.parts or (name.parts and ":" in name.parts[0]):
            raise ToolError(ErrorCode.VALIDATION_ERROR, f"the archive has an unsafe path ({m.name}); nothing was written")
        if m.isdir():
            members.append(m)
            continue
        if not m.isfile():
            # Links, devices and the like: never in a project the platform packed.
            raise ToolError(ErrorCode.VALIDATION_ERROR, f"the archive has a link or special file ({m.name}); nothing was written")
        total += m.size
        if total > _MAX_UNPACKED:
            raise ToolError(ErrorCode.VALIDATION_ERROR, "the archive unpacks to more than 500 MB; nothing was written")
        members.append(m)
    return members


async def checkout_application(
    client: PlatformClient, application_id: str, project_path: str, build_id: str | None = None
) -> dict[str, Any]:
    project = Path(project_path).expanduser()
    if not project.is_absolute():
        raise ToolError(ErrorCode.VALIDATION_ERROR, "project_path must be an absolute path")
    if project.exists() and (not project.is_dir() or any(project.iterdir())):
        raise ToolError(
            ErrorCode.VALIDATION_ERROR,
            f"{project} isn't an empty folder: checkout_application never overwrites files. Pick a new folder.",
        )

    data, meta = await client.checkout(application_id, build_id)
    expected = meta.get("x-source-sha256", "")
    actual = hashlib.sha256(data).hexdigest()
    if not expected or actual != expected:
        raise ToolError(
            ErrorCode.INTERNAL_ERROR,
            "the downloaded source doesn't match the SHA-256 the platform reported; nothing was written. Try again.",
        )
    try:
        tar = tarfile.open(fileobj=io.BytesIO(data), mode="r:gz")
    except tarfile.TarError as exc:
        raise ToolError(ErrorCode.INTERNAL_ERROR, f"the source archive can't be read: {exc}") from exc
    with tar:
        members = _safe_members(tar)
        project.mkdir(parents=True, exist_ok=True)
        files = 0
        for m in members:
            target = project.joinpath(*PurePosixPath(m.name).parts)
            # Belt and braces: the resolved path must still be inside.
            if project.resolve() not in target.resolve().parents and target.resolve() != project.resolve():
                raise ToolError(ErrorCode.VALIDATION_ERROR, f"unsafe path {m.name}")
            if m.isdir():
                target.mkdir(parents=True, exist_ok=True)
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            src = tar.extractfile(m)
            if src is None:
                continue
            with src, open(target, "wb") as out:
                out.write(src.read())
            files += 1

    deployments = [d for d in meta.get("x-build-deployments", "").split(",") if d]
    has_review = (project / "REVIEW.md").is_file()
    has_yaml = (project / "deployment.yaml").is_file()
    return success({
        "application_id": meta.get("x-application-id", application_id),
        "application_name": meta.get("x-application-name", ""),
        "project_path": str(project),
        "build_id": meta.get("x-build-id", ""),
        "built_at": meta.get("x-build-started-at", ""),
        "from_dev_copy": meta.get("x-build-dev-copy") == "true",
        "build_deployments": deployments,
        "your_role": _ROLES.get(meta.get("x-ownership-role", ""), meta.get("x-ownership-role", "")),
        "files": files,
        "source_sha256": actual,
        "has_review_document": has_review,
        "has_deployment_yaml": has_yaml,
        "not_included": ["git history", ".env and other secret files", "node_modules and build output"],
        "next_steps": (
            ("Read REVIEW.md first: it describes the workflow, the structure and every file. " if has_review else "")
            + "Work in this folder, then deploy_application with this application_id and project_path to dev "
            "(its dev copy) and give the employee the url. Secrets stay on the platform; no .env is needed. "
            "Tell the employee that if someone else deploys in the meantime, the later deploy replaces the earlier "
            "one: agree with the other owners who is changing what."
        ),
    })
