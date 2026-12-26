"""checkout_application (DEC-039): a co-worker takes an application's source."""

from __future__ import annotations

import hashlib
import io
import tarfile
from typing import Any

import httpx
import pytest

from mcp_server.config import Config
from mcp_server.envelope import ErrorCode, ToolError
from mcp_server.platform_client import PlatformClient
from mcp_server.tools.checkout import checkout_application


def _archive(entries: list[tuple[str, bytes | None, str]]) -> bytes:
    """entries: (name, data, kind) with kind file, dir, symlink."""
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for name, data, kind in entries:
            info = tarfile.TarInfo(name)
            if kind == "dir":
                info.type = tarfile.DIRTYPE
                tar.addfile(info)
            elif kind == "symlink":
                info.type = tarfile.SYMTYPE
                info.linkname = "/etc/passwd"
                tar.addfile(info)
            else:
                info.size = len(data or b"")
                tar.addfile(info, io.BytesIO(data or b""))
    return buf.getvalue()


PROJECT = _archive([
    ("api", None, "dir"),
    ("api/main.go", b"package main\n", "file"),
    ("deployment.yaml", b"app:\n  name: leave\n", "file"),
    ("REVIEW.md", b"# Review\n", "file"),
    ("frontend/src/App.tsx", b"export {}\n", "file"),
])


class FakeCheckoutClient:
    def __init__(self, data: bytes, sha: str | None = None, error: ToolError | None = None):
        self.data, self.sha, self.error = data, sha, error
        self.calls: list[tuple[str, str | None]] = []

    async def checkout(self, application_id: str, build_id: str | None = None) -> tuple[bytes, dict[str, str]]:
        self.calls.append((application_id, build_id))
        if self.error:
            raise self.error
        return self.data, {
            "x-source-sha256": self.sha if self.sha is not None else hashlib.sha256(self.data).hexdigest(),
            "x-build-id": "b-1", "x-build-started-at": "2026-12-26T00:00:00Z", "x-build-dev-copy": "false",
            "x-application-id": "app-leave", "x-application-name": "leave", "x-ownership-role": "technical",
            "x-build-deployments": "production:running,dev:superseded",
        }


async def test_unpacks_the_project_into_an_empty_folder(tmp_path):
    client = FakeCheckoutClient(PROJECT)
    target = tmp_path / "leave"
    out = await checkout_application(client, "app-leave", str(target))
    data = out["data"]
    assert (target / "api" / "main.go").read_bytes() == b"package main\n"
    assert (target / "frontend" / "src" / "App.tsx").is_file()
    assert data["files"] == 4 and data["your_role"] == "contributor" and data["application_name"] == "leave"
    assert data["has_review_document"] and data["has_deployment_yaml"]
    assert data["build_deployments"] == ["production:running", "dev:superseded"]
    assert "REVIEW.md" in data["next_steps"]


async def test_passes_the_chosen_build(tmp_path):
    client = FakeCheckoutClient(PROJECT)
    await checkout_application(client, "app-leave", str(tmp_path / "x"), "b-7")
    assert client.calls == [("app-leave", "b-7")]


async def test_never_overwrites(tmp_path):
    (tmp_path / "keep.txt").write_text("mine")
    client = FakeCheckoutClient(PROJECT)
    with pytest.raises(ToolError) as e:
        await checkout_application(client, "app-leave", str(tmp_path))
    assert e.value.code == ErrorCode.VALIDATION_ERROR and client.calls == []
    with pytest.raises(ToolError):
        await checkout_application(client, "app-leave", "relative/path")


async def test_a_wrong_sha256_writes_nothing(tmp_path):
    client = FakeCheckoutClient(PROJECT, sha="0" * 64)
    target = tmp_path / "leave"
    with pytest.raises(ToolError, match="SHA-256"):
        await checkout_application(client, "app-leave", str(target))
    assert not target.exists()


@pytest.mark.parametrize("entries", [
    [("../outside.txt", b"x", "file")],
    [("/etc/evil", b"x", "file")],
    [("ok.txt", b"x", "file"), ("api/../../escape.txt", b"x", "file")],
    [("link", None, "symlink")],
])
async def test_unsafe_archives_write_nothing(tmp_path, entries):
    client = FakeCheckoutClient(_archive(entries))
    target = tmp_path / "leave"
    with pytest.raises(ToolError):
        await checkout_application(client, "app-leave", str(target))
    assert not target.exists()
    assert not (tmp_path / "outside.txt").exists() and not (tmp_path / "escape.txt").exists()


async def test_the_platforms_refusal_reaches_the_agent(tmp_path):
    refused = ToolError(ErrorCode.UNAUTHORIZED, "only the application's owners, co-owners and contributors can check out its source",
                        platform_code="not_a_coworker")
    client = FakeCheckoutClient(PROJECT, error=refused)
    with pytest.raises(ToolError) as e:
        await checkout_application(client, "app-leave", str(tmp_path / "leave"))
    assert e.value.platform_code == "not_a_coworker"
    assert not (tmp_path / "leave").exists()


async def test_client_maps_403_and_reads_the_headers(tmp_path, monkeypatch):
    def handler(request: httpx.Request) -> httpx.Response:
        if request.url.params.get("build") == "nope":
            return httpx.Response(403, json={"error": {"code": "not_a_coworker", "message": "only co-workers"}})
        return httpx.Response(200, content=PROJECT, headers={"X-Source-SHA256": "abc", "X-Build-ID": "b-1"})

    http = httpx.AsyncClient(base_url="http://platform.test", transport=httpx.MockTransport(handler))
    client = PlatformClient(Config(platform_api_base_url="http://platform.test", platform_api_timeout_seconds=10, idempotency_ttl_seconds=60), http_client=http)
    monkeypatch.setattr(client, "_headers", lambda: {"Authorization": "Bearer cpk_x"})
    data, meta = await client.checkout("app-1")
    assert data == PROJECT and meta["x-source-sha256"] == "abc" and meta["x-build-id"] == "b-1"
    with pytest.raises(ToolError) as e:
        await client.checkout("app-1", "nope")
    assert e.value.code == ErrorCode.UNAUTHORIZED and e.value.platform_code == "not_a_coworker"
