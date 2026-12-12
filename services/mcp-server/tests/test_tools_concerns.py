"""get_admin_concerns and friends (DEC-034): the AI pulls an
administrator's concerns once per session, tells the employee, and marks
them fixed when the fix is in."""

import pytest

from mcp_server.envelope import ErrorCode, ToolError
from mcp_server.tools import concerns

from .fakes import FakePlatformClient


def _concern(cid: str, severity: str, status: str = "open") -> dict:
    return {
        "id": cid, "application_id": "app-1", "application_name": "leave", "severity": severity, "status": status,
        "blocks_production": severity == "blocking" and status in ("open", "acknowledged"),
        "title": f"{severity} thing", "where": "POST /api/orders/:id (production)",
    }


async def test_lists_active_concerns_with_what_blocks_production_and_how_to_use_them():
    client = FakePlatformClient()
    client.concerns = [_concern("c1", "blocking"), _concern("c2", "advisory", "acknowledged"), _concern("c3", "advisory", "closed")]

    data = (await concerns.get_admin_concerns(client, "app-1"))["data"]

    assert [c["id"] for c in data["concerns"]] == ["c1", "c2"]  # closed ones only when asked
    assert data["summary"] == {"active": 2, "blocking": 1, "unacknowledged": 1}
    assert data["production_blocked"] is True
    assert "Advisory" in data["how_to_use"] and "dev isn't blocked" in data["how_to_use"]
    assert client.calls[-1] == ("list_concerns", ("app-1", False))

    everything = (await concerns.get_admin_concerns(client, "app-1", include_closed=True))["data"]
    assert len(everything["concerns"]) == 3


async def test_says_plainly_when_there_is_nothing():
    client = FakePlatformClient()
    data = (await concerns.get_admin_concerns(client, "app-1"))["data"]
    assert data["concerns"] == [] and data["production_blocked"] is False
    assert data["how_to_use"].startswith("No concerns")


async def test_acknowledge_then_mark_fixed_with_a_note():
    client = FakePlatformClient()
    client.concerns = [_concern("c1", "blocking")]

    ack = (await concerns.acknowledge_admin_concern(client, "app-1", "c1"))["data"]
    assert ack["concern"]["status"] == "acknowledged"

    fixed = (await concerns.mark_admin_concern_fixed(client, "app-1", "c1", "retry on deadlock"))["data"]
    assert fixed["concern"]["status"] == "fixed" and fixed["concern"]["blocks_production"] is False
    assert "no longer blocks production" in fixed["note"]
    assert client.calls[-1] == ("mark_concern_fixed", ("app-1", "c1", "retry on deadlock"))


async def test_an_unknown_concern_is_not_found():
    client = FakePlatformClient()
    with pytest.raises(ToolError) as exc:
        await concerns.acknowledge_admin_concern(client, "app-1", "nope")
    assert exc.value.code == ErrorCode.NOT_FOUND
