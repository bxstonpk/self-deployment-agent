"""In-memory fake standing in for PlatformClient in unit tests — mirrors
services/platform-api's own fakeXRepo pattern (in-memory maps, no network),
just on the Python/MCP side of the boundary.
"""

from __future__ import annotations

import uuid
from typing import Any

from mcp_server.envelope import ErrorCode, ToolError


class FakePlatformClient:
    def __init__(self) -> None:
        # Working together (DEC-040): the base each upload named, and an
        # error to answer uploads with (a co-worker's newer version).
        self.upload_bases: list[str | None] = []
        self.upload_error: Exception | None = None
        self.departments: list[dict[str, Any]] = [
            {"id": "dept-eng", "name": "Engineering", "cost_center_code": "ENG-01", "status": "active"},
        ]
        self.policy: dict[str, Any] | None = {
            "approval_required_environments": ["production"], "signed_approval": False, "approvers": [],
        }
        self.own_department_id = "dept-eng"  # the signed-in employee's, for whoami
        self.applications: dict[str, dict[str, Any]] = {}
        self.deployments: dict[str, dict[str, Any]] = {}
        self.stacks: list[dict[str, Any]] = [
            {"id": "stack-go", "category": "backend", "runtime": "go", "status": "active"},
            {"id": "stack-react", "category": "frontend", "runtime": "react", "status": "active"},
        ]
        self.calls: list[tuple[str, tuple[Any, ...]]] = []
        self._clock = 0
        # Overridable per-test: what trigger_build returns next. Defaults
        # to a successful build.
        self.next_build_result: dict[str, Any] = {"status": "succeeded", "image_refs": {"api": "platform-build/x:1"}}
        self.audit_entries: list[dict[str, Any]] = []
        self.notifications: list[dict[str, Any]] = []
        self.inventory: list[dict[str, Any]] = []
        self.activity: dict[str, Any] = {
            "from": "2026-01-01T00:00:00Z",
            "to": "2026-01-31T00:00:00Z",
            "total": {"succeeded": 0, "failed": 0, "rolled_back": 0},
            "by_environment": {},
            "by_department": {},
        }
        self.owners: dict[str, list[dict[str, Any]]] = {}
        self.active_alerts: dict[str, list[dict[str, Any]]] = {}
        # Per-application secret metadata, and the applications whose secret
        # list this fake caller may not see (the Platform API's 403).
        self.secrets: dict[str, list[dict[str, Any]]] = {}
        self.secrets_forbidden: set[str] = set()
        self.logs: dict[str, list[dict[str, Any]]] = {}
        self.last_log_params: dict[str, Any] | None = None
        self.metrics: dict[str, Any] = {
            "from": "2026-01-02T09:00:00Z",
            "to": "2026-01-02T10:00:00Z",
            "collection": {"collecting": True, "last_sample_at": "2026-01-02T09:59:45Z", "note": ""},
            "instances": [{"service": "api", "instances": 1, "scaled_to_zero": False}],
            "last_scale_event": {"service": "api", "direction": "scaled_up", "reason": "cold_start",
                                 "occurred_at": "2026-01-02T09:30:00Z"},
            "resource": [{"timestamp": "2026-01-02T09:59:45Z", "service": "api", "instance": "abc123def456",
                          "cpu_percent": 12.5, "memory_bytes": 52428800, "memory_limit_bytes": 536870912}],
            "traffic": [{"minute": "2026-01-02T09:59:00Z", "service": "api", "environment": "dev", "requests": 10,
                         "errors": 1, "error_rate": 0.1, "latency_ms_mean": 12.0, "latency_ms_max": 40.0}],
            "summary": {"requests": 10, "errors": 1, "error_rate": 0.1, "latency_ms_mean": 12.0,
                        "latency_ms_max": 40.0, "cpu_percent_latest": 12.5, "memory_bytes_latest": 52428800},
        }
        self.last_metric_params: dict[str, Any] | None = None
        # Development governance.
        self.standards: dict[str, Any] = {
            "rules": ["Start every application with start_project."],
            "stacks": [
                {"kind": "frontend", "name": "react", "status": "active"},
                {"kind": "backend", "name": "go", "status": "active"},
                {"kind": "backend", "name": "python", "status": "active"},
                {"kind": "backend", "name": "php", "status": "blocked"},
                {"kind": "database", "name": "mysql", "status": "active"},
            ],
            "dependency_rules": [{"id": "r1", "ecosystem": "npm", "package": "left-pad", "reason": "unmaintained"}],
            "profile_required_to_build": True,
            "exception_kinds": ["dependency", "stack", "other"],
        }
        self.profiles: dict[str, dict[str, Any]] = {}
        self.exceptions: list[dict[str, Any]] = []
        self.next_standards_check: dict[str, Any] = {
            "passed": True, "has_profile": True, "profile_required": True, "dependencies_found": 3,
            "violations": [], "allowed_by_exception": [],
        }
        self.profile_error: ToolError | None = None
        # Dev copies: what deploy_dev returns next, and the live copy.
        self.next_dev: dict[str, Any] = {
            "dev_copy": {"application_id": "dev-1", "name": "leave-dev", "copy_of": "leave",
                         "url": "http://platform.local/leave-dev/", "test_data": False, "test_data_note": ""},
            "created": True,
            "build": {"status": "succeeded"},
            "deployment": {"id": "d-dev", "status": "running", "environment": "dev"},
        }
        self.dev_copy: dict[str, Any] | None = None
        # Tests run by the platform: what run_tests returns next.
        self.next_test_run: dict[str, Any] = {
            "id": "run-1", "status": "passed", "report": "Tests run by the platform\nresult: passed\n",
            "services": [{"service": "api", "runtime": "go", "status": "passed"}],
        }

    def _record(self, name: str, *args: Any) -> None:
        self.calls.append((name, args))

    def _tick(self) -> str:
        # Monotonically increasing timestamp — deployment_history's
        # newest-first ordering depends on distinct created_at values, and
        # a fixed literal (as most other fakes use) would tie every
        # deployment created within one test, same class of flakiness
        # fixed on the Go side in fakeDeploymentRepo.Create.
        self._clock += 1
        return f"2026-01-01T00:{self._clock:02d}:00Z"

    async def list_departments(self) -> list[dict[str, Any]]:
        self._record("list_departments")
        return self.departments

    async def create_department(self, name: str) -> dict[str, Any]:
        self._record("create_department", name)
        for d in self.departments:
            if d["name"].lower() == name.lower():
                return d
        d = {"id": f"dept-{len(self.departments) + 1}", "name": name, "cost_center_code": "", "status": "active"}
        self.departments.append(d)
        return d

    async def get_standards(self) -> dict[str, Any]:
        self._record("get_standards")
        return self.standards

    async def put_profile(self, application_id: str, profile: dict[str, Any]) -> dict[str, Any]:
        self._record("put_profile", application_id, profile)
        if self.profile_error:
            raise self.profile_error
        if application_id not in self.applications:
            raise ToolError(ErrorCode.NOT_FOUND, "not found")
        self.profiles[application_id] = {"application_id": application_id, **profile}
        return self.profiles[application_id]

    async def get_profile(self, application_id: str) -> dict[str, Any] | None:
        return self.profiles.get(application_id)

    async def request_exception(self, application_id: str, kind: str, subject: str, reason: str) -> dict[str, Any]:
        self._record("request_exception", application_id, kind, subject, reason)
        e = {"id": f"exc-{len(self.exceptions) + 1}", "application_id": application_id, "kind": kind,
             "subject": subject, "reason": reason, "status": "pending"}
        self.exceptions.append(e)
        return {"exception": e, "created": True}

    async def list_concerns(self, application_id: str, include_closed: bool) -> list[dict[str, Any]]:
        self._record("list_concerns", application_id, include_closed)
        return [c for c in getattr(self, "concerns", [])
                if include_closed or c.get("status") in ("open", "acknowledged")]

    async def acknowledge_concern(self, application_id: str, concern_id: str) -> dict[str, Any]:
        self._record("acknowledge_concern", application_id, concern_id)
        for c in getattr(self, "concerns", []):
            if c["id"] == concern_id:
                if c["status"] == "open":
                    c["status"] = "acknowledged"
                return dict(c)
        raise ToolError(ErrorCode.NOT_FOUND, "application or concern not found", platform_code="not_found")

    async def mark_concern_fixed(self, application_id: str, concern_id: str, note: str) -> dict[str, Any]:
        self._record("mark_concern_fixed", application_id, concern_id, note)
        for c in getattr(self, "concerns", []):
            if c["id"] == concern_id:
                c.update(status="fixed", fix_note=note, blocks_production=False)
                return dict(c)
        raise ToolError(ErrorCode.NOT_FOUND, "application or concern not found", platform_code="not_found")

    async def get_schedules(self, application_id: str) -> dict[str, Any]:
        self._record("get_schedules", application_id)
        overview = getattr(self, "schedule_overviews", {}).get(application_id)
        if overview is None:
            raise ToolError(ErrorCode.NOT_FOUND, "application not found", platform_code="not_found")
        return overview

    async def run_schedule(self, application_id: str, name: str) -> dict[str, Any]:
        self._record("run_schedule", application_id, name)
        overview = getattr(self, "schedule_overviews", {}).get(application_id) or {}
        if name not in [s["name"] for s in overview.get("schedules", [])]:
            raise ToolError(ErrorCode.NOT_FOUND, "no such schedule", platform_code="schedule_not_found")
        run = {"id": "run-1", "application_id": application_id, "schedule_name": name, "trigger": "manual",
               "status": "running", "environment": overview.get("environment")}
        overview.setdefault("runs", []).insert(0, run)
        return run

    async def list_exceptions(self, application_id: str) -> list[dict[str, Any]]:
        self._record("list_exceptions", application_id)
        return [e for e in self.exceptions if e["application_id"] == application_id]

    async def check_standards(self, application_id: str, source_archive: bytes) -> dict[str, Any]:
        self._record("check_standards", application_id, source_archive)
        return self.next_standards_check

    async def deploy_dev(self, application_id: str, source_archive: bytes, base_build_id: str | None = None) -> dict[str, Any]:
        self._record("deploy_dev", application_id, source_archive)
        self.upload_bases.append(base_build_id)
        if self.upload_error is not None:
            raise self.upload_error
        self.dev_copy = dict(self.next_dev["dev_copy"])
        return dict(self.next_dev)

    async def get_dev_copy(self, application_id: str) -> dict[str, Any] | None:
        self._record("get_dev_copy", application_id)
        return self.dev_copy

    async def reset_dev(self, application_id: str) -> dict[str, Any]:
        self._record("reset_dev", application_id)
        self.dev_copy = None
        return {"removed": "leave-dev"}

    async def record_test_data(self, application_id: str, note: str) -> dict[str, Any]:
        self._record("record_test_data", application_id, note)
        if self.dev_copy is not None:
            self.dev_copy = {**self.dev_copy, "test_data": True, "test_data_note": note}
        return self.dev_copy or {}

    async def run_tests(self, application_id: str, source_archive: bytes) -> dict[str, Any]:
        self._record("run_tests", application_id, source_archive)
        return dict(self.next_test_run)

    async def whoami(self) -> dict[str, Any]:
        self._record("whoami")
        return {"user": {"id": "user-1", "email": "dev@example.com", "department_id": self.own_department_id}}

    async def register_application(self, name, description, owning_department_id) -> dict[str, Any]:
        self._record("register_application", name, description, owning_department_id)
        for app in self.applications.values():
            if app["name"] == name:
                raise ToolError(ErrorCode.CONFLICT, "application name already registered")
        app_id = f"app-{uuid.uuid4().hex[:8]}"
        app = {
            "id": app_id,
            "name": name,
            "description": description,
            "owning_department_id": owning_department_id,
            "lifecycle_status": "draft",
            "deployment_yaml_draft": None,
            "created_at": "2026-01-01T00:00:00Z",
        }
        self.applications[app_id] = app
        return dict(app)

    async def get_application(self, application_id: str) -> dict[str, Any]:
        self._record("get_application", application_id)
        app = self.applications.get(application_id)
        if not app:
            raise ToolError(ErrorCode.NOT_FOUND, "application not found")
        return dict(app)

    async def get_alerts(self, application_id: str) -> dict[str, Any]:
        self._record("get_alerts", application_id)
        return {"active": list(self.active_alerts.get(application_id, [])), "recent": []}

    async def trigger_build(self, application_id: str, source_archive: bytes, base_build_id: str | None = None) -> dict[str, Any]:
        self._record("trigger_build", application_id, source_archive)
        self.upload_bases.append(base_build_id)
        if self.upload_error is not None:
            raise self.upload_error
        return dict(self.next_build_result)

    async def save_deployment_yaml(self, application_id: str, deployment_yaml: str) -> dict[str, Any]:
        self._record("save_deployment_yaml", application_id, deployment_yaml)
        app = self.applications[application_id]
        app["deployment_yaml_draft"] = deployment_yaml
        app["lifecycle_status"] = "draft"
        return dict(app)

    async def validate_application(self, application_id: str) -> dict[str, Any]:
        self._record("validate_application", application_id)
        app = self.applications[application_id]
        app["lifecycle_status"] = "validated"
        return {
            "application": dict(app),
            "report": {"valid": True, "checks": [{"name": "schema", "status": "passed"}]},
        }

    async def get_policy(self) -> dict[str, Any] | None:
        self._record("get_policy")
        return self.policy

    async def get_supported_stacks(self) -> list[dict[str, Any]]:
        self._record("get_supported_stacks")
        return self.stacks

    async def deploy_application(
        self, application_id: str, environment: str, test_report: str | None = None, review_document: str | None = None,
        test_run_id: str | None = None, copy_dev_data: bool = False,
    ) -> dict[str, Any]:
        self._record("deploy_application", application_id, environment)
        self.last_copy_dev_data = copy_dev_data
        self.last_test_report = test_report
        self.last_test_run_id = test_run_id
        self.last_review_document = review_document
        app = self.applications[application_id]
        dep_id = f"dep-{uuid.uuid4().hex[:8]}"
        status = "pending_approval" if environment == "production" else "running"
        timestamp = self._tick()
        deployment = {
            "id": dep_id,
            "application_id": application_id,
            "status": status,
            "environment": environment,
            "containers": {"api": {"url": "http://localhost:9999"}} if status == "running" else {},
            "created_at": timestamp,
            "updated_at": timestamp,
        }
        self.deployments[dep_id] = deployment
        app["lifecycle_status"] = "running" if status == "running" else app["lifecycle_status"]
        app["_latest_deployment_id"] = dep_id
        return dict(deployment)

    async def latest_deployment(self, application_id: str) -> dict[str, Any]:
        self._record("latest_deployment", application_id)
        app = self.applications.get(application_id) or {}
        dep_id = app.get("_latest_deployment_id")
        if not dep_id:
            raise ToolError(ErrorCode.NOT_FOUND, "no deployment yet")
        return dict(self.deployments[dep_id])

    async def deployment_history(self, application_id: str) -> list[dict[str, Any]]:
        self._record("deployment_history", application_id)
        history = [d for d in self.deployments.values() if d["application_id"] == application_id]
        return sorted(history, key=lambda d: d["created_at"], reverse=True)

    async def get_deployment(self, deployment_id: str) -> dict[str, Any]:
        self._record("get_deployment", deployment_id)
        dep = self.deployments.get(deployment_id)
        if not dep:
            raise ToolError(ErrorCode.NOT_FOUND, "deployment not found")
        return dict(dep)

    async def rollback_application(self, application_id: str, target_deployment_id: str) -> dict[str, Any]:
        self._record("rollback_application", application_id, target_deployment_id)
        target = self.deployments.get(target_deployment_id)
        if not target or target["status"] not in ("running", "superseded"):
            raise ToolError(
                ErrorCode.CONFLICT, "invalid rollback target", platform_code="invalid_rollback_target"
            )
        for d in self.deployments.values():
            if d["application_id"] == application_id and d["status"] == "running":
                d["status"] = "superseded"
        new_id = f"dep-{uuid.uuid4().hex[:8]}"
        timestamp = self._tick()
        deployment = {**target, "id": new_id, "status": "running", "created_at": timestamp, "updated_at": timestamp}
        self.deployments[new_id] = deployment
        self.applications[application_id]["_latest_deployment_id"] = new_id
        return dict(deployment)

    async def restart_application(self, application_id: str) -> dict[str, Any]:
        self._record("restart_application", application_id)
        dep = await self.latest_deployment(application_id)
        dep["updated_at"] = "2026-01-01T01:00:00Z"
        return dep

    async def archive_application(self, application_id: str) -> dict[str, Any]:
        self._record("archive_application", application_id)
        app = self.applications[application_id]
        app["lifecycle_status"] = "archived"
        return dict(app)

    async def delete_application(self, application_id: str) -> dict[str, Any]:
        self._record("delete_application", application_id)
        app = self.applications[application_id]
        app["lifecycle_status"] = "deleted"
        return dict(app)

    async def query_audit_log(self, params: dict[str, Any]) -> list[dict[str, Any]]:
        self._record("query_audit_log", params)
        entries = self.audit_entries
        if params.get("resource_type"):
            entries = [e for e in entries if e["resource_type"] == params["resource_type"]]
        if params.get("resource_id"):
            entries = [e for e in entries if e["resource_id"] == params["resource_id"]]
        if params.get("action"):
            entries = [e for e in entries if e["action"] == params["action"]]
        return list(entries)

    async def list_notifications(self, unread_only: bool) -> list[dict[str, Any]]:
        self._record("list_notifications", unread_only)
        if unread_only:
            return [n for n in self.notifications if n.get("read_at") is None]
        return list(self.notifications)

    async def application_inventory(self) -> list[dict[str, Any]]:
        self._record("application_inventory")
        return list(self.inventory)

    async def deployment_activity(self, from_time: str | None, to_time: str | None) -> dict[str, Any]:
        self._record("deployment_activity", from_time, to_time)
        return dict(self.activity)

    async def list_owners(self, application_id: str) -> list[dict[str, Any]]:
        self._record("list_owners", application_id)
        return list(self.owners.get(application_id, []))

    async def get_metrics(self, application_id: str, params: dict[str, Any]) -> dict[str, Any]:
        self._record("get_metrics", application_id)
        if application_id not in self.applications:
            raise ToolError(ErrorCode.NOT_FOUND, "application not found")
        self.last_metric_params = dict(params)
        return self.metrics

    async def get_logs(self, application_id: str, params: dict[str, Any]) -> dict[str, Any]:
        self._record("get_logs", application_id)
        if application_id not in self.applications:
            raise ToolError(ErrorCode.NOT_FOUND, "application not found")
        self.last_log_params = dict(params)
        limit = params.get("limit") or 200
        page = list(self.logs.get(application_id, []))[:limit]
        return {"entries": page, "next_cursor": f"cursor-after-{len(page)}" if len(page) == limit else None}

    async def list_secrets(self, application_id: str) -> list[dict[str, Any]]:
        self._record("list_secrets", application_id)
        if application_id in self.secrets_forbidden:
            raise ToolError(ErrorCode.UNAUTHORIZED, "requester is not authorized to perform this action")
        return [dict(s) for s in self.secrets.get(application_id, [])]

    async def grant_owner(self, application_id: str, email: str, ownership_role: str) -> dict[str, Any]:
        self._record("grant_owner", application_id, email, ownership_role)
        owner = {"user_id": f"user-{email}", "ownership_role": ownership_role, "status": "active"}
        self.owners.setdefault(application_id, []).append(owner)
        return owner

    async def revoke_owner(self, application_id: str, user_id: str) -> dict[str, Any]:
        self._record("revoke_owner", application_id, user_id)
        remaining = [o for o in self.owners.get(application_id, []) if o["user_id"] != user_id]
        if len(remaining) == len(self.owners.get(application_id, [])):
            raise ToolError(ErrorCode.NOT_FOUND, "no active co-owner/contributor grant found")
        self.owners[application_id] = remaining
        return {}

    async def mark_notification_read(self, notification_id: str) -> dict[str, Any]:
        self._record("mark_notification_read", notification_id)
        for n in self.notifications:
            if n["id"] == notification_id:
                n["read_at"] = "2026-01-01T01:00:00Z"
                return dict(n)
        raise ToolError(ErrorCode.NOT_FOUND, "notification not found")
