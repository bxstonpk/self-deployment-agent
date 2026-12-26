"""What this machine remembers about a project folder (DEC-040), and the
pieces checkout and sync share.

`<project>/.company-deploy/project.json` records which application the
folder is and which build it last matched (its *base*): the build it was
checked out from, synced to, or that its last deploy made. A deploy sends
the base, and the platform refuses it if a co-worker has deployed a newer
version since, so nobody's work is replaced without being brought in first.

The folder never leaves the machine: it is outside every service folder, so
the packer never sees it (and it is excluded by name as well), and it has
its own `.gitignore`.
"""

from __future__ import annotations

import difflib
import hashlib
import io
import json
import os
import tarfile
from datetime import datetime, timezone
from pathlib import Path, PurePosixPath
from typing import Any

from .envelope import ErrorCode, ToolError
from .source_packer import EXCLUDED_DIRS, _is_noise, _is_secret

STATE_DIR = ".company-deploy"
STATE_FILE = "project.json"
CONFLICTS_DIR = "conflicts"

# An archive the platform made from a project folder is small; refuse one
# that unpacks to something absurd.
_MAX_UNPACKED = 500 * 1024 * 1024


def read_state(root: Path) -> dict[str, Any] | None:
    path = root / STATE_DIR / STATE_FILE
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) else None


def write_state(root: Path, application_id: str, base_build_id: str, conflicts: list[str] | None = None) -> None:
    folder = root / STATE_DIR
    folder.mkdir(parents=True, exist_ok=True)
    (folder / ".gitignore").write_text("*\n", encoding="utf-8")
    (folder / STATE_FILE).write_text(json.dumps({
        "application_id": application_id,
        "base_build_id": base_build_id,
        "conflicts": conflicts or [],
        "updated_at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
    }, indent=2), encoding="utf-8")


def conflicts_dir(root: Path) -> Path:
    return root / STATE_DIR / CONFLICTS_DIR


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


def archive_files(data: bytes, expected_sha256: str) -> dict[str, bytes]:
    """The files of a source archive from the platform, by POSIX path, after
    checking its SHA-256 and every entry. Nothing is written."""
    if not expected_sha256 or hashlib.sha256(data).hexdigest() != expected_sha256:
        raise ToolError(
            ErrorCode.INTERNAL_ERROR,
            "the downloaded source doesn't match the SHA-256 the platform reported; nothing was written. Try again.",
        )
    try:
        tar = tarfile.open(fileobj=io.BytesIO(data), mode="r:gz")
    except tarfile.TarError as exc:
        raise ToolError(ErrorCode.INTERNAL_ERROR, f"the source archive can't be read: {exc}") from exc
    files: dict[str, bytes] = {}
    with tar:
        for m in _safe_members(tar):
            if m.isdir():
                continue
            src = tar.extractfile(m)
            if src is None:
                continue
            with src:
                files[PurePosixPath(m.name).as_posix().removeprefix("./")] = src.read()
    return files


def target_path(root: Path, rel: str) -> Path:
    """Where rel (a POSIX path from an archive) goes under root, refusing
    anything that would land outside it."""
    target = root.joinpath(*PurePosixPath(rel).parts)
    resolved_root = root.resolve()
    if resolved_root not in target.resolve().parents:
        raise ToolError(ErrorCode.VALIDATION_ERROR, f"unsafe path {rel}")
    return target


def write_file(root: Path, rel: str, content: bytes) -> None:
    target = target_path(root, rel)
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(content)


def local_files(root: Path, services: list[str]) -> dict[str, bytes]:
    """The files of the service folders as the packer would upload them:
    no dependencies, build output, secrets, noise or links."""
    files: dict[str, bytes] = {}
    for service in services:
        service_root = root / service
        if not service_root.is_dir():
            continue
        for dirpath, dirnames, filenames in os.walk(service_root, followlinks=False):
            dirnames[:] = sorted(d for d in dirnames if d not in EXCLUDED_DIRS)
            for name in sorted(filenames):
                path = Path(dirpath) / name
                if path.is_symlink() or _is_secret(name) or _is_noise(name):
                    continue
                rel = f"{service}/{path.relative_to(service_root).as_posix()}"
                files[rel] = path.read_bytes()
    return files


def _hunks(base: list[str], other: list[str]) -> list[tuple[int, int, list[str]]]:
    sm = difflib.SequenceMatcher(None, base, other, autojunk=False)
    return [(i1, i2, other[j1:j2]) for tag, i1, i2, j1, j2 in sm.get_opcodes() if tag != "equal"]


def merge3(base: bytes, ours: bytes, theirs: bytes) -> bytes | None:
    """A line-level three-way merge: both sides' changes when they touch
    different lines, None when they touch the same or neighbouring lines
    (or the file isn't UTF-8 text). Conservative on purpose: anything it
    can't merge is left for a person (or Claude) to merge."""
    try:
        b, o, t = (x.decode("utf-8").splitlines(keepends=True) for x in (base, ours, theirs))
    except UnicodeDecodeError:
        return None
    ho, ht = _hunks(b, o), _hunks(b, t)
    for a in ho:
        for c in ht:
            if a[0] <= c[1] and c[0] <= a[1] and a != c:
                return None
    out: list[str] = []
    pos = 0
    done: set[tuple[int, int, tuple[str, ...]]] = set()
    for i1, i2, repl in sorted(ho + ht, key=lambda h: (h[0], h[1])):
        key = (i1, i2, tuple(repl))
        if key in done:
            continue  # the same change on both sides
        done.add(key)
        out.extend(b[pos:i1])
        out.extend(repl)
        pos = i2
    out.extend(b[pos:])
    return "".join(out).encode("utf-8")
