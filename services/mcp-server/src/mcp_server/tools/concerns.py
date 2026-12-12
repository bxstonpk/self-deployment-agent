"""An administrator's concerns about an application (DEC-034).

A platform administrator who sees a problem in Analytics (many errors on
one route, say) raises a concern about the application. The employee's AI
pulls them: it calls get_admin_concerns ONCE when it starts working on an
application in a session, not before every deploy, so development isn't
slowed down. They are never piggybacked on other tools' answers.

    get_admin_concerns         what the administrators have raised (active ones)
    acknowledge_admin_concern  the employee has been told
    mark_admin_concern_fixed   an owner says it is fixed, and how

Severity decides what the AI does with one:
  advisory  tell the employee and ask whether to fix it now or later; never
            interrupt the task at hand.
  blocking  production deployments are refused by the platform itself
            until it is marked fixed (or an administrator closes it). Dev
            deployments and dev copies are never blocked, so the fix can be
            built and tried there first.
"""

from __future__ import annotations

from typing import Any

from ..envelope import success
from ..platform_client import PlatformClient

_HOW_TO_USE = (
    "Tell the employee about each concern. Advisory: ask whether to fix it now or later, and don't interrupt the "
    "current task. Blocking: production deployments are refused until it is fixed; dev isn't blocked, so fix and "
    "try it on dev first. Acknowledge each one once the employee has been told (acknowledge_admin_concern). After a "
    "fix is in, call mark_admin_concern_fixed with a short note saying what changed; the administrators are told "
    "and can reopen it. Ask again only when you start work on another application."
)


async def get_admin_concerns(client: PlatformClient, application_id: str, include_closed: bool = False) -> dict[str, Any]:
    concerns = await client.list_concerns(application_id, include_closed)
    active = [c for c in concerns if c.get("status") in ("open", "acknowledged")]
    blocking = [c for c in active if c.get("blocks_production")]
    return success({
        "application_id": application_id,
        "concerns": concerns,
        "summary": {
            "active": len(active),
            "blocking": len(blocking),
            "unacknowledged": sum(1 for c in active if c.get("status") == "open"),
        },
        "production_blocked": bool(blocking),
        "how_to_use": _HOW_TO_USE if concerns else "No concerns from the administrators. Nothing to do.",
    })


async def acknowledge_admin_concern(client: PlatformClient, application_id: str, concern_id: str) -> dict[str, Any]:
    concern = await client.acknowledge_concern(application_id, concern_id)
    return success({"concern": concern})


async def mark_admin_concern_fixed(client: PlatformClient, application_id: str, concern_id: str, note: str) -> dict[str, Any]:
    concern = await client.mark_concern_fixed(application_id, concern_id, note)
    return success({
        "concern": concern,
        "note": (
            "Marked fixed: it no longer blocks production. The platform administrators are told and may close it, "
            "or reopen it if the problem is still there."
        ),
    })
