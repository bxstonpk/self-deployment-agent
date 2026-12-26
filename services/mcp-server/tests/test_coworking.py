"""Working together (DEC-040): the folder's base, the stale-version refusal,
sync_application's three-way merge, and requests between co-workers."""

import hashlib
import io
import json
import tarfile

import pytest

from mcp_server.envelope import ErrorCode, ToolError
from mcp_server.idempotency import IdempotencyStore
from mcp_server.project_state import merge3, read_state, write_state
from mcp_server.tools import coworking, deployment

from .fakes import FakePlatformClient
from .test_tools_devcopy import _app


def _archive(files: dict[str, str | bytes]) -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tar:
        for name, content in files.items():
            data = content.encode() if isinstance(content, str) else content
            info = tarfile.TarInfo(name)
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
    return buf.getvalue()


class SyncClient:
    """Just what sync_application calls: get_head and checkout."""

    def __init__(self, builds: dict[str, dict], head: str | None, mine: str | None = None, building=None):
        self.archives = {b: _archive(f) for b, f in builds.items()}
        self.head = head
        self.mine = mine
        self.building = building or []
        self.checked_out: list[str] = []

    async def get_head(self, application_id):
        def h(b):
            return {"build_id": b, "by": "somchai@sti-th.com", "at": "2026-12-26T08:00:00Z", "dev_copy": True} if b else None
        return {"application_id": "app-1", "application_name": "leave", "your_role": "technical",
                "head": h(self.head), "mine": h(self.mine), "building": self.building,
                "coworkers": [{"email": "somchai@sti-th.com", "role": "primary"}]}

    async def checkout(self, application_id, build_id=None):
        self.checked_out.append(build_id)
        data = self.archives[build_id]
        return data, {"x-source-sha256": hashlib.sha256(data).hexdigest(), "x-build-id": build_id}


BASE = {
    "api/main.go": "package main\n\nfunc a() {}\n\nfunc b() {}\n\nfunc c() {}\n",
    "api/go.mod": "module leave\n",
    "api/old.go": "package main\n",
    "frontend/src/App.tsx": "export const App = 1\n",
}


def _folder(tmp_path, files, base="b1"):
    for rel, content in files.items():
        p = tmp_path / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)
    if base is not None:
        write_state(tmp_path, "app-1", base)
    return tmp_path


# --- merge3 -----------------------------------------------------------------

def test_merge3_takes_both_sides_when_they_touch_different_lines():
    base = b"one\ntwo\nthree\nfour\nfive\n"
    ours = b"ONE\ntwo\nthree\nfour\nfive\n"
    theirs = b"one\ntwo\nthree\nfour\nFIVE\n"
    assert merge3(base, ours, theirs) == b"ONE\ntwo\nthree\nfour\nFIVE\n"


def test_merge3_refuses_the_same_lines_and_binary():
    base = b"one\ntwo\nthree\n"
    assert merge3(base, b"one\nTWO\nthree\n", b"one\n2\nthree\n") is None
    assert merge3(base, b"one\nTWO\nthree\n", b"one\nTWO\nthree\n") == b"one\nTWO\nthree\n"  # the same change
    assert merge3(b"\xff\x00", b"\xff\x01", b"\xff\x02") is None


# --- sync_application ---------------------------------------------------------

async def test_sync_takes_theirs_keeps_mine_and_merges(tmp_path):
    newest = dict(BASE)
    newest["api/main.go"] = BASE["api/main.go"].replace("func c() {}", "func c() { return }")  # theirs
    newest["api/new.go"] = "package main // new\n"                                             # added there
    del newest["api/old.go"]                                                                   # removed there
    newest["frontend/src/App.tsx"] = "export const App = 2\n"                                  # changed there only
    local = dict(BASE)
    local["api/main.go"] = BASE["api/main.go"].replace("func a() {}", "func a() { mine() }")   # mine
    local["api/mine.go"] = "package main // mine\n"                                            # added here
    root = _folder(tmp_path, local)
    (root / "api" / ".env").write_text("SECRET=1\n")  # never compared
    client = SyncClient({"b1": BASE, "b2": newest}, head="b2")

    data = (await coworking.sync_application(client, str(root)))["data"]
    assert data["merged"] == ["api/main.go"] and data["conflicts"] == []
    assert data["taken"] == ["api/new.go", "frontend/src/App.tsx"] and data["removed"] == ["api/old.go"]
    main = (root / "api" / "main.go").read_text()
    assert "mine()" in main and "return" in main
    assert (root / "api" / "mine.go").exists() and not (root / "api" / "old.go").exists()
    assert (root / "frontend" / "src" / "App.tsx").read_text() == "export const App = 2\n"
    assert (root / "api" / ".env").read_text() == "SECRET=1\n"
    assert read_state(root)["base_build_id"] == "b2" and "somchai@sti-th.com" in data["brought_in"]


async def test_sync_leaves_conflicts_for_claude_and_blocks_deploys_until_resolved(tmp_path):
    newest = dict(BASE, **{"api/main.go": BASE["api/main.go"].replace("func b() {}", "func b() { theirs() }")})
    local = dict(BASE, **{"api/main.go": BASE["api/main.go"].replace("func b() {}", "func b() { mine() }")})
    root = _folder(tmp_path, local)
    client = SyncClient({"b1": BASE, "b2": newest}, head="b2")

    data = (await coworking.sync_application(client, str(root)))["data"]
    assert data["conflicts"] == ["api/main.go"] and "conflicts_resolved=true" in data["next_steps"]
    assert "mine()" in (root / "api" / "main.go").read_text()  # left as it was
    incoming = root / ".company-deploy" / "conflicts" / "incoming" / "api" / "main.go"
    assert "theirs()" in incoming.read_text()
    assert (root / ".company-deploy" / "conflicts" / "base" / "api" / "main.go").read_text() == BASE["api/main.go"]

    fake = FakePlatformClient()
    app_id = await _app(fake)
    write_state(root, app_id, "b2", ["api/main.go"])
    with pytest.raises(ToolError) as exc:
        await deployment.deploy_application(fake, IdempotencyStore(60), app_id, "dev", project_path=str(root))
    assert "conflicts" in exc.value.message and not any(c[0] == "deploy_dev" for c in fake.calls)
    with pytest.raises(ToolError):
        await coworking.sync_application(client, str(root))  # a second sync waits for the merge too

    write_state(root, "app-1", "b2", ["api/main.go"])
    done = (await coworking.sync_application(client, str(root), conflicts_resolved=True))["data"]
    assert done["resolved"] == ["api/main.go"] and read_state(root)["conflicts"] == []
    assert not (root / ".company-deploy" / "conflicts").exists()


async def test_sync_up_to_date_and_without_a_recorded_base(tmp_path):
    root = _folder(tmp_path, BASE)
    client = SyncClient({"b1": BASE}, head="b1")
    assert (await coworking.sync_application(client, str(root)))["data"]["up_to_date"] is True
    assert client.checked_out == []

    other = tmp_path / "other"
    other.mkdir()
    _folder(other, BASE, base=None)
    client = SyncClient({"b1": BASE, "b2": dict(BASE, **{"api/go.mod": "module leave2\n"})}, head="b2", mine="b1")
    data = (await coworking.sync_application(client, str(other), application_id="app-1"))["data"]
    assert data["taken"] == ["api/go.mod"] and "base_note" in data

    lone = tmp_path / "lone"
    lone.mkdir()
    with pytest.raises(ToolError) as exc:
        await coworking.sync_application(SyncClient({"b2": BASE}, head="b2"), str(lone), application_id="app-1")
    assert "checkout_application" in exc.value.message


# --- deploy_application and the folder's base ---------------------------------

async def test_deploy_names_the_base_and_records_the_new_build(tmp_path):
    client = FakePlatformClient()
    app_id = await _app(client)
    (tmp_path / "api").mkdir()
    (tmp_path / "api" / "main.go").write_text("package main\n")
    await deployment.deploy_application(client, IdempotencyStore(60), app_id, "dev", project_path=str(tmp_path))
    assert client.upload_bases == [None]  # a new folder names none
    client.next_dev["build"] = {"status": "succeeded", "id": "b-7"}
    await deployment.deploy_application(client, IdempotencyStore(60), app_id, "dev", project_path=str(tmp_path))
    assert read_state(tmp_path)["base_build_id"] == "b-7"
    await deployment.deploy_application(client, IdempotencyStore(60), app_id, "dev", project_path=str(tmp_path))
    assert client.upload_bases[-1] == "b-7"
    assert not (tmp_path / ".company-deploy" / "project.json").read_text() == ""


async def test_deploy_over_a_newer_version_says_to_sync(tmp_path):
    client = FakePlatformClient()
    app_id = await _app(client)
    (tmp_path / "api").mkdir()
    (tmp_path / "api" / "main.go").write_text("package main\n")
    client.upload_error = ToolError(ErrorCode.CONFLICT, "somchai@sti-th.com deployed a newer version of leave",
                                    platform_code="newer_version")
    with pytest.raises(ToolError) as exc:
        await deployment.deploy_application(client, IdempotencyStore(60), app_id, "dev", project_path=str(tmp_path))
    assert exc.value.code == ErrorCode.CONFLICT and "sync_application" in exc.value.message
    assert "somchai" in exc.value.message


async def test_deploy_refuses_a_folder_of_another_application(tmp_path):
    client = FakePlatformClient()
    app_id = await _app(client)
    (tmp_path / "api").mkdir()
    (tmp_path / "api" / "main.go").write_text("package main\n")
    write_state(tmp_path, "someone-else", "b-1")
    with pytest.raises(ToolError) as exc:
        await deployment.deploy_application(client, IdempotencyStore(60), app_id, "dev", project_path=str(tmp_path))
    assert "someone-else" in exc.value.message


def test_the_state_folder_is_never_packed(tmp_path):
    from mcp_server.source_packer import pack_project
    (tmp_path / "api" / ".company-deploy").mkdir(parents=True)
    (tmp_path / "api" / ".company-deploy" / "project.json").write_text(json.dumps({}))
    (tmp_path / "api" / "main.go").write_text("package main\n")
    archive, summary = pack_project(str(tmp_path), ["api"])
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as tar:
        assert tar.getnames() == ["api/main.go"]


# --- requests -------------------------------------------------------------------

class RequestClient:
    def __init__(self):
        self.calls = []

    async def waiting_requests(self):
        self.calls.append(("waiting",))
        return [{"id": "r1", "title": "Dashboard looks off", "raised_by_email": "a@x"}]

    async def list_requests(self, application_id, include_finished):
        self.calls.append(("list", application_id, include_finished))
        return []

    async def raise_request(self, application_id, title, detail, page, assignee_email):
        self.calls.append(("raise", application_id, title, detail, page, assignee_email))
        return {"id": "r2", "assignee_email": assignee_email}

    async def move_request(self, application_id, request_id, status, note):
        self.calls.append(("move", application_id, request_id, status, note))
        return {"id": request_id, "status": status}


async def test_requests_tools():
    c = RequestClient()
    data = (await coworking.get_requests(c))["data"]
    assert data["requests"][0]["id"] == "r1" and "waiting for you" in data["scope"]
    assert (await coworking.get_requests(c, "app-1", True))["data"]["note"] == "Nothing is waiting."
    raised = (await coworking.raise_request(c, "app-1", "Dashboard", page="/leave/", assignee_email="b@x"))["data"]
    assert "b@x is told" in raised["note"] and c.calls[-1] == ("raise", "app-1", "Dashboard", "", "/leave/", "b@x")
    with pytest.raises(ToolError):
        await coworking.update_request(c, "app-1", "r1", "done")  # a note is required
    with pytest.raises(ToolError):
        await coworking.update_request(c, "app-1", "r1", "closed", "x")
    await coworking.update_request(c, "app-1", "r1", "done", "new colours, on dev")
    assert c.calls[-1] == ("move", "app-1", "r1", "done", "new colours, on dev")
