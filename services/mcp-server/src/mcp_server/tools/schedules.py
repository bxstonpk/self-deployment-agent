"""Scheduled runs (DEC-036).

An application declares in deployment.yaml's `schedules` when the platform
should wake it (with its database) and call one of its own endpoints, for
batch work such as a nightly import. Production runs on the clock; a dev
copy runs only when asked, which is how a schedule is tried before it goes
to production.

    get_schedules   the schedules, when each runs next, the latest runs
    run_schedule    run one now (any environment); returns at once

Every call carries X-Platform-Schedule-Token, which the application compares
with its PLATFORM_SCHEDULE_TOKEN environment variable.
"""

from __future__ import annotations

from typing import Any

from ..envelope import success
from ..platform_client import PlatformClient

_NO_SCHEDULES = (
    "The running deployment declares no schedules. To add one, put a `schedules` entry in deployment.yaml "
    "(see the company-deployment skill's docs/scheduled-runs.md), have the endpoint check "
    "X-Platform-Schedule-Token against PLATFORM_SCHEDULE_TOKEN, and deploy."
)


async def get_schedules(client: PlatformClient, application_id: str) -> dict[str, Any]:
    overview = await client.get_schedules(application_id)
    runs = overview.get("runs") or []
    data: dict[str, Any] = {
        "application_id": application_id,
        "environment": overview.get("environment") or None,
        "on_the_clock": bool(overview.get("on_the_clock")),
        "schedules": overview.get("schedules") or [],
        "runs": runs,
    }
    if not overview.get("deployment_id"):
        data["note"] = "The application has no running deployment, so nothing runs. Deploy it first."
    elif not data["schedules"]:
        data["note"] = _NO_SCHEDULES
    elif not data["on_the_clock"]:
        data["note"] = (
            "This is a dev copy: its schedules run only when asked (run_schedule), never on the clock. "
            "Production runs them on the clock."
        )
    return success(data)


async def run_schedule(client: PlatformClient, application_id: str, name: str) -> dict[str, Any]:
    run = await client.run_schedule(application_id, name)
    return success({
        "run": run,
        "note": (
            "Started. The platform is waking the application and calling the endpoint; it waits up to the "
            "schedule's timeout. Call get_schedules for the outcome (status, HTTP status, the start of the answer)."
        ),
    })
