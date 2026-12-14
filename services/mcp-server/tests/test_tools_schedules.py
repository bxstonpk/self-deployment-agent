"""get_schedules and run_schedule (DEC-036): the platform wakes the
application on a schedule and calls its endpoint; a dev copy's runs only
on request."""

import pytest

from mcp_server.envelope import ErrorCode, ToolError
from mcp_server.platform_client import _map_error
from mcp_server.tools import schedules

from .fakes import FakePlatformClient

_NIGHTLY = {"name": "nightly", "cron": "0 0 * * *", "timezone": "Asia/Bangkok", "service": "api", "method": "POST",
            "path": "/jobs/nightly", "timeout_seconds": 1800}


def _client() -> FakePlatformClient:
    client = FakePlatformClient()
    client.schedule_overviews = {
        "app-1": {"environment": "production", "deployment_id": "dep-1", "on_the_clock": True,
                  "schedules": [dict(_NIGHTLY, next_run_at="2026-12-14T17:00:00Z")], "runs": []},
        "app-1-dev": {"environment": "dev", "deployment_id": "dep-2", "on_the_clock": False,
                      "schedules": [_NIGHTLY], "runs": []},
        "app-2": {"environment": "production", "deployment_id": "dep-3", "on_the_clock": True,
                  "schedules": [], "runs": []},
        "app-3": {"environment": "", "on_the_clock": False, "schedules": [], "runs": []},
    }
    return client


async def test_production_schedules_say_when_they_run_next():
    data = (await schedules.get_schedules(_client(), "app-1"))["data"]
    assert data["on_the_clock"] is True and data["environment"] == "production"
    assert data["schedules"][0]["next_run_at"] == "2026-12-14T17:00:00Z"
    assert "note" not in data


async def test_each_case_without_runs_on_the_clock_is_explained():
    client = _client()
    dev = (await schedules.get_schedules(client, "app-1-dev"))["data"]
    assert dev["on_the_clock"] is False and "only when asked" in dev["note"]
    none = (await schedules.get_schedules(client, "app-2"))["data"]
    assert "PLATFORM_SCHEDULE_TOKEN" in none["note"] and "deployment.yaml" in none["note"]
    idle = (await schedules.get_schedules(client, "app-3"))["data"]
    assert "no running deployment" in idle["note"]


async def test_run_now_starts_a_run_and_says_how_to_follow_it():
    client = _client()
    data = (await schedules.run_schedule(client, "app-1-dev", "nightly"))["data"]
    assert data["run"]["status"] == "running" and data["run"]["trigger"] == "manual"
    assert "get_schedules" in data["note"]
    assert client.calls[-1] == ("run_schedule", ("app-1-dev", "nightly"))


async def test_an_unknown_schedule_is_not_found():
    with pytest.raises(ToolError) as e:
        await schedules.run_schedule(_client(), "app-1", "weekly")
    assert e.value.code == ErrorCode.NOT_FOUND


def test_platform_errors_map_to_what_the_ai_can_act_on():
    running = _map_error(409, {"error": {"code": "schedule_running", "message": "already running"}})
    assert running.code == ErrorCode.CONFLICT
    not_running = _map_error(409, {"error": {"code": "not_running", "message": "no running deployment"}})
    assert not_running.code == ErrorCode.VALIDATION_ERROR
    unknown = _map_error(404, {"error": {"code": "schedule_not_found", "message": "no such schedule"}})
    assert unknown.code == ErrorCode.NOT_FOUND
