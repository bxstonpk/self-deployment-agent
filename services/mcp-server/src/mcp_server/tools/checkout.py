"""checkout_application: a co-worker takes an application's source to carry
on its work (DEC-039).

The platform checks who may: only the application's owners, co-owners and
contributors (of it or its dev copy). This tool adds what only the machine
can do: check the archive's SHA-256 against the platform's, and unpack it
without letting any entry land outside the project folder.
"""

from __future__ import annotations

from pathlib import Path
from typing import Any

from ..envelope import ErrorCode, ToolError, success
from ..platform_client import PlatformClient
from ..project_state import _safe_members, archive_files, write_file, write_state  # noqa: F401  (_safe_members: tests)

_ROLES = {"primary": "owner", "secondary": "co-owner", "technical": "contributor"}


async def checkout_application(
    client: PlatformClient, application_id: str, project_path: str, build_id: str | None = None
) -> dict[str, Any]:
    project = Path(project_path).expanduser()
    if not project.is_absolute():
        raise ToolError(ErrorCode.VALIDATION_ERROR, "project_path must be an absolute path")
    if project.exists() and (not project.is_dir() or any(project.iterdir())):
        raise ToolError(
            ErrorCode.VALIDATION_ERROR,
            f"{project} isn't an empty folder: checkout_application never overwrites files. Pick a new folder, "
            "or, to bring a co-worker's newer version into a folder you already work in, use sync_application.",
        )

    data, meta = await client.checkout(application_id, build_id)
    files = archive_files(data, meta.get("x-source-sha256", ""))
    project.mkdir(parents=True, exist_ok=True)
    for rel, content in files.items():
        write_file(project, rel, content)
    app_id = meta.get("x-application-id", application_id)
    built = meta.get("x-build-id", "")
    # Which version this folder is: a deploy names it, so a co-worker's
    # newer version is never replaced without being brought in (DEC-040).
    write_state(project, app_id, built)
    # The platform builds from the services' folders; deployment.yaml is
    # kept with the application. Write it down for whoever reads the folder.
    wrote_yaml = False
    if not (project / "deployment.yaml").exists():
        try:
            draft = (await client.get_application(app_id)).get("deployment_yaml_draft") or ""
        except ToolError:
            draft = ""
        if draft.strip():
            (project / "deployment.yaml").write_text(draft, encoding="utf-8")
            wrote_yaml = True

    deployments = [d for d in meta.get("x-build-deployments", "").split(",") if d]
    has_review = (project / "REVIEW.md").is_file()
    return success({
        "application_id": app_id,
        "application_name": meta.get("x-application-name", ""),
        "project_path": str(project),
        "build_id": built,
        "built_at": meta.get("x-build-started-at", ""),
        "from_dev_copy": meta.get("x-build-dev-copy") == "true",
        "build_deployments": deployments,
        "your_role": _ROLES.get(meta.get("x-ownership-role", ""), meta.get("x-ownership-role", "")),
        "files": len(files),
        "source_sha256": meta.get("x-source-sha256", ""),
        "has_review_document": has_review,
        "has_deployment_yaml": (project / "deployment.yaml").is_file(),
        "deployment_yaml_from_platform": wrote_yaml,
        "not_included": ["git history", ".env and other secret files", "node_modules and build output"],
        "next_steps": (
            ("Read REVIEW.md first: it describes the workflow, the structure and every file. " if has_review else "")
            + "Work in this folder, then deploy_application with this application_id and project_path to dev "
            "(its dev copy) and give the employee the url. Secrets stay on the platform; no .env is needed. "
            "This folder remembers which version it is (.company-deploy/): if a co-worker deploys a newer one, "
            "your deploy is refused until sync_application brings their changes in, so nobody's work is lost. "
            "Call get_requests to see what the others have asked for."
        ),
    })
