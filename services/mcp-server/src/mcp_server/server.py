"""Company Deployment MCP server (Module Y,
docs/02_Functional_Requirements.md / docs/07_MCP_Requirements.md) — the
thin, policy-aware layer between Claude Code and the Company Platform API.

Per Section 2's architecture: this module does no business logic of its
own. It authenticates with this machine's API key (credentials.py — fetched
through the login/complete_login tools, which an employee approves in the
Admin Portal), does no independent authorization beyond that (every real
allow/deny is re-derived by the Platform API on every call), translates
each of Section 13's tool calls into the corresponding Platform API
call(s), and relays the result inside the structured envelope Section 8
defines. Also registers eight tools beyond Section 13's original
catalog, added as later modules shipped: query_audit_log (Module W),
list_notifications / mark_notification_read (Module X),
get_application_inventory / get_deployment_activity (Module AB), and
list_application_owners / grant_application_access /
revoke_application_access (Module E). Each tool module's own docstring
says why — including, in tools/ownership.py, why FR-016's ownership
*transfer* is deliberately not among them.
"""

from __future__ import annotations

import sys
from typing import Any

from mcp.server.mcpserver import MCPServer

from .audit import AuditEvent
from .config import ConfigError, load_config
from .envelope import ErrorCode, ToolError, error
from .idempotency import IdempotencyStore
from .platform_client import PlatformClient
from .release import ReleaseCheck
from .tools import (
    application,
    audit_log,
    auth,
    checkout,
    coworking,
    concerns,
    deployment,
    discovery,
    governance,
    devcopy,
    lifecycle,
    notifications,
    observability,
    ownership,
    reporting,
    schedules,
)


# Tools an outdated machine may still use: signing in, and whoami, which
# reports the update needed. Everything else waits for the update.
_UNGATED_TOOLS = frozenset({"whoami", "login", "complete_login", "logout"})


async def _run_tool(
    event: AuditEvent,
    call: Any,
    gate: Any = None,
) -> dict[str, Any]:
    try:
        if gate is not None:
            try:
                await gate()
            except BaseException:
                call.close()  # never started; no "never awaited" warning
                raise
        result = await call
    except ToolError as exc:
        event.finish("error", {"code": exc.code.value, "message": exc.message})
        return error(exc.code, exc.message, exc.details)
    except Exception as exc:  # pragma: no cover - defensive catch-all
        event.finish("error", {"code": "INTERNAL_ERROR", "message": str(exc)})
        return error(ErrorCode.INTERNAL_ERROR, f"unexpected server error: {exc}")
    else:
        event.finish(result.get("status", "success"), {"envelope_status": result.get("status")})
        return result


def build_server(client: PlatformClient, idempotency: IdempotencyStore) -> MCPServer:
    mcp = MCPServer(
        name="company-deployment-mcp",
        title="Company Deployment MCP",
        instructions=(
            "Business-capability interface to the Company Platform API. "
            "Every tool call acts as the employee whose API key this machine "
            "holds. Call whoami first: if the machine is not signed in, call "
            "login, have the employee approve the code it returns in the Admin "
            "Portal, then complete_login — nothing else works until then. If "
            "whoami says update_required, or any tool returns UPDATE_REQUIRED, "
            "this machine is older than the platform: run the update command "
            "it gives, have the employee restart Claude Code (claude --continue), "
            "then carry on with their request. Then "
            "call get_platform_info and get_supported_stacks before any "
            "deployment workflow — never assume cached knowledge of what the "
            "platform currently supports. A NEW application starts with the "
            "company standard: get_standards, then start_project (registers it "
            "with its profile), then scaffold_project (the company templates); "
            "check_project while writing it; request_exception before using "
            "anything the standard doesn't allow. The platform is the employee's "
            "server: show an application by deploying it to dev (its dev copy, "
            "own database and address, no approval) and giving them the url, "
            "after every change; never a local file or local dev server. "
            "record_test_data whenever you put data into it yourself."
        ),
    )

    releases = ReleaseCheck(client)

    async def run(event: AuditEvent, call: Any) -> dict[str, Any]:
        gate = None if event.tool_name in _UNGATED_TOOLS else releases.require_current
        return await _run_tool(event, call, gate)

    def audit(tool_name: str, params: dict[str, Any], application_id: str | None) -> AuditEvent:
        cred = client.stored_credential()
        return AuditEvent(
            tool_name=tool_name,
            employee_identity=cred.email if cred else "(not signed in)",
            input_parameters=params,
            target_application_id=application_id,
        )

    # --- sign-in: fetch this machine's key before anything else ---------

    @mcp.tool()
    async def whoami() -> dict[str, Any]:
        """Whether this machine is signed in to the Company Platform, and as whom."""
        return await run(audit("whoami", {}, None), auth.whoami(client, releases))

    @mcp.tool()
    async def login() -> dict[str, Any]:
        """Start signing this machine in. Returns a short code and a URL; the
        employee approves the code in the Admin Portal with their own
        password. Then call complete_login. Never ask for their password."""
        return await run(audit("login", {}, None), auth.login(client))

    @mcp.tool()
    async def complete_login(wait_seconds: float = 60) -> dict[str, Any]:
        """Wait (up to wait_seconds, max 300) for the employee to approve the
        code from login, then store this machine's API key. The key itself is
        never returned."""
        params = {"wait_seconds": wait_seconds}
        return await run(audit("complete_login", params, None), auth.complete_login(client, wait_seconds))

    @mcp.tool()
    async def logout() -> dict[str, Any]:
        """Revoke this machine's API key on the platform and forget it."""
        return await run(audit("logout", {}, None), auth.logout(client))

    # --- 13.1-13.3: discovery ------------------------------------------

    @mcp.tool()
    async def get_platform_info(client_skill_version: str | None = None) -> dict[str, Any]:
        params = {"client_skill_version": client_skill_version}
        return await run(
            audit("get_platform_info", params, None),
            discovery.get_platform_info(client, client_skill_version, releases),
        )

    @mcp.tool()
    async def get_supported_stacks(category: str | None = None) -> dict[str, Any]:
        params = {"category": category}
        return await run(
            audit("get_supported_stacks", params, None),
            discovery.get_supported_stacks(client, category),
        )

    @mcp.tool()
    async def get_deployment_requirements(
        application_id: str | None = None, proposed_shape: dict[str, Any] | None = None
    ) -> dict[str, Any]:
        params = {"application_id": application_id, "proposed_shape": proposed_shape}
        return await run(
            audit("get_deployment_requirements", params, application_id),
            discovery.get_deployment_requirements(client, application_id, proposed_shape),
        )

    # --- development governance: the company standard from the start ----

    @mcp.tool()
    async def get_standards() -> dict[str, Any]:
        """The company development standard: the stacks it allows, its rules,
        and the libraries it doesn't allow. Read it before starting an
        application, and follow it."""
        return await run(audit("get_standards", {}, None), governance.get_standards(client))

    @mcp.tool()
    async def start_project(
        name: str,
        purpose: str,
        handles_personal_data: bool,
        users: str = "",
        data_description: str = "",
        api_runtime: str = "",
        frontend: str = "react",
        database: str = "mysql",
        department: str = "",
        application_id: str = "",
        idempotency_key: str | None = None,
    ) -> dict[str, Any]:
        """Start a new application the company way: registers it, with the
        standard deployment.yaml, and records its profile — what it is for
        (purpose), who uses it (users), whether it handles personal data and
        which (data_description), and its stack (api_runtime: python, nodejs,
        typescript or go). Ask the employee for these; don't guess. Nobody
        approves a start, but a build refuses an application without a
        profile. For an application registered earlier, pass its
        application_id to record just the profile."""
        params = {
            "name": name, "purpose": purpose, "handles_personal_data": handles_personal_data, "users": users,
            "data_description": data_description, "api_runtime": api_runtime, "frontend": frontend,
            "database": database, "department": department, "application_id": application_id,
            "idempotency_key": idempotency_key,
        }
        return await run(
            audit("start_project", params, application_id or None),
            governance.start_project(
                client, idempotency, name, purpose, handles_personal_data, users, data_description,
                api_runtime, frontend, database, department, application_id, idempotency_key,
            ),
        )

    @mcp.tool()
    async def scaffold_project(application_id: str, project_path: str, deploy: bool = True) -> dict[str, Any]:
        """Create the project folder from the company templates for this
        application's stack: frontend/, api/, deployment.yaml, REVIEW.md to
        fill in, STANDARD.md with the conventions. project_path is an
        absolute path to a new or empty folder; nothing is overwritten. Then
        (deploy=True) it deploys it to dev at once and returns the url: give
        it to the employee straight away, it's how they see their
        application (never a local file or a local dev server)."""
        params = {"application_id": application_id, "project_path": project_path, "deploy": deploy}
        return await run(
            audit("scaffold_project", params, application_id),
            governance.scaffold_project(client, application_id, project_path, deploy=deploy, idempotency=idempotency),
        )

    @mcp.tool()
    async def checkout_application(application_id: str, project_path: str, build_id: str | None = None) -> dict[str, Any]:
        """Take an existing application's source to carry on its work: when
        the employee says they will work on an application someone else
        started (they must be its owner, co-owner or contributor; the
        platform refuses anyone else). Unpacks the newest successful build's
        source (or build_id's) into project_path, a new or empty absolute
        folder; nothing is overwritten. The folder records which version it
        is (.company-deploy/). Then read REVIEW.md, get_requests, work there,
        and deploy_application to dev as usual. For a folder that already
        exists, use sync_application instead."""
        params = {"application_id": application_id, "project_path": project_path, "build_id": build_id}
        return await run(
            audit("checkout_application", params, application_id),
            checkout.checkout_application(client, application_id, project_path, build_id),
        )

    @mcp.tool()
    async def sync_application(
        project_path: str, application_id: str | None = None, conflicts_resolved: bool = False,
    ) -> dict[str, Any]:
        """Bring a co-worker's newer version into a folder the employee
        already works in, like a git pull. Call it before starting work on
        an application others also work on, and whenever deploy_application
        answers CONFLICT (a co-worker deployed a newer version; the platform
        refuses to replace their work). Three-way merge per file: their
        changes are taken, the employee's kept, both merged when they touch
        different lines; files changed in the same lines are listed as
        conflicts with the co-worker's version under
        .company-deploy/conflicts/ for you to merge. Then call it again with
        conflicts_resolved=true; deploys are refused until then."""
        params = {"project_path": project_path, "application_id": application_id, "conflicts_resolved": conflicts_resolved}
        return await run(
            audit("sync_application", params, application_id),
            coworking.sync_application(client, project_path, application_id, conflicts_resolved),
        )

    @mcp.tool()
    async def get_requests(application_id: str | None = None, include_finished: bool = False) -> dict[str, Any]:
        """Requests between the people who work on an application ("this
        page doesn't look right"). With no application_id: what waits for
        this employee across every application they work on; call it once
        at the start of a working session and tell them. With one: that
        application's open requests (include_finished for all)."""
        params = {"application_id": application_id, "include_finished": include_finished}
        return await run(
            audit("get_requests", params, application_id),
            coworking.get_requests(client, application_id, include_finished),
        )

    @mcp.tool()
    async def raise_request(
        application_id: str, title: str, detail: str = "", page: str = "", assignee_email: str | None = None,
    ) -> dict[str, Any]:
        """Ask the others who work on an application for a change, when the
        employee wants someone else to do it ("tell Somchai the dashboard
        looks off"). title: one line; detail: what is wrong and what they
        want; page: the page or address it is about; assignee_email: one
        co-worker, or none for anyone. They are notified and their AI sees
        it with get_requests."""
        params = {"application_id": application_id, "title": title, "page": page, "assignee_email": assignee_email}
        return await run(
            audit("raise_request", params, application_id),
            coworking.raise_request(client, application_id, title, detail, page, assignee_email),
        )

    @mcp.tool()
    async def update_request(application_id: str, request_id: str, status: str, note: str | None = None) -> dict[str, Any]:
        """Move a request: "in_progress" when you start on it, "done" once
        the change is deployed (note: what changed and where to see it),
        "dismissed" when it won't be done (note: why, agreed with the
        employee), "open" to reopen one that isn't right. Whoever raised it
        is told."""
        params = {"application_id": application_id, "request_id": request_id, "status": status}
        return await run(
            audit("update_request", params, application_id),
            coworking.update_request(client, application_id, request_id, status, note),
        )

    @mcp.tool()
    async def check_project(application_id: str, project_path: str) -> dict[str, Any]:
        """Check the project against the company standard without building:
        the platform's dependency check (the same one the build runs), the
        profile, REVIEW.md, and exceptions still waiting for a decision. Run
        it while writing the application and before deploy_application."""
        params = {"application_id": application_id, "project_path": project_path}
        return await run(
            audit("check_project", params, application_id),
            governance.check_project(client, application_id, project_path),
        )

    @mcp.tool()
    async def run_tests(application_id: str, project_path: str) -> dict[str, Any]:
        """Run the project's tests on the platform — no toolchain needed on
        this machine. Each service in deployment.yaml is tested in its
        runtime: go vet and go test; Python files compiled, then pytest if
        there are test files; npm's build script, then its test script.
        Returns passed / failed / error, each service's result and the
        platform's report. A passed run's test_run_id can go to
        deploy_application for the same files."""
        params = {"application_id": application_id, "project_path": project_path}
        return await run(
            audit("run_tests", params, application_id),
            governance.run_tests(client, application_id, project_path),
        )

    @mcp.tool()
    async def record_test_data(application_id: str, note: str) -> dict[str, Any]:
        """Record test data YOU (Claude) put into the dev copy's database —
        test rows, sample records, anything not the employee's own — every
        time you do it. note: what and roughly how much. It is kept with the
        dev copy, so it is never taken for real data when the data goes to
        production."""
        params = {"application_id": application_id, "note": note}
        return await run(audit("record_test_data", params, application_id),
                               devcopy.record_test_data(client, application_id, note))

    @mcp.tool()
    async def reset_dev(application_id: str) -> dict[str, Any]:
        """Remove the application's dev copy, its code and ALL its data. Only
        when the employee explicitly asks for exactly that — never to fix a
        problem: a changed deployment.yaml (a service added) doesn't need
        it, the copy takes that and keeps its data. The next dev deployment
        makes a new, empty one."""
        params = {"application_id": application_id}
        return await run(audit("reset_dev", params, application_id), devcopy.reset_dev(client, application_id))

    @mcp.tool()
    async def get_admin_concerns(application_id: str, include_closed: bool = False) -> dict[str, Any]:
        """What the platform administrators have raised about this
        application: problems they saw in Analytics, e.g. many errors on
        one route. Call it ONCE when you start working on an application in
        a session (not before every deploy). A dev copy's id answers for
        its application. advisory: tell the employee and ask whether to fix
        it now or later; never interrupt the current task. blocking:
        production deployments are refused until it is marked fixed; dev is
        never blocked, so fix and try it there. include_closed also lists
        fixed and closed ones."""
        params = {"application_id": application_id, "include_closed": include_closed}
        return await run(
            audit("get_admin_concerns", params, application_id),
            concerns.get_admin_concerns(client, application_id, include_closed),
        )

    @mcp.tool()
    async def acknowledge_admin_concern(application_id: str, concern_id: str) -> dict[str, Any]:
        """Record that the employee has been told about an administrator's
        concern. Call it after telling them; doing it twice is harmless."""
        params = {"application_id": application_id, "concern_id": concern_id}
        return await run(
            audit("acknowledge_admin_concern", params, application_id),
            concerns.acknowledge_admin_concern(client, application_id, concern_id),
        )

    @mcp.tool()
    async def mark_admin_concern_fixed(application_id: str, concern_id: str, note: str) -> dict[str, Any]:
        """Say an administrator's concern is fixed, once the fix is in (on
        dev at least). note: a short line on what changed. It lifts a
        production block; the administrators are told and may reopen it.
        Only the application's owners can do this."""
        params = {"application_id": application_id, "concern_id": concern_id, "note": note}
        return await run(
            audit("mark_admin_concern_fixed", params, application_id),
            concerns.mark_admin_concern_fixed(client, application_id, concern_id, note),
        )

    @mcp.tool()
    async def get_schedules(application_id: str) -> dict[str, Any]:
        """The application's scheduled runs (deployment.yaml's schedules):
        each schedule, when it runs next, and the latest runs with their
        outcome (succeeded, failed, timed_out, skipped) and the start of
        the application's answer. Schedules come from the running
        deployment; production runs them on the clock, a dev copy only on
        request (run_schedule). Pass the dev copy's id for its runs."""
        params = {"application_id": application_id}
        return await run(audit("get_schedules", params, application_id), schedules.get_schedules(client, application_id))

    @mcp.tool()
    async def run_schedule(application_id: str, name: str) -> dict[str, Any]:
        """Run one of the application's schedules now: the platform wakes
        the application and calls the schedule's endpoint, exactly as on
        the clock. This is how a schedule is tried on the dev copy (pass
        its id) before production. Returns at once with the run; call
        get_schedules to see how it ended. Only the application's owners
        can run it; one run of a schedule at a time."""
        params = {"application_id": application_id, "name": name}
        return await run(audit("run_schedule", params, application_id), schedules.run_schedule(client, application_id, name))

    @mcp.tool()
    async def request_exception(application_id: str, kind: str, subject: str, reason: str) -> dict[str, Any]:
        """Ask the platform administrator to allow something outside the
        company standard, before using it. kind: dependency (subject is
        <ecosystem>:<package>, ecosystem npm, go or pypi), stack (e.g. a
        runtime the standard doesn't list) or other. reason: why the
        standard way doesn't work for this application. Don't use it until
        it's approved."""
        params = {"application_id": application_id, "kind": kind, "subject": subject, "reason": reason}
        return await run(
            audit("request_exception", params, application_id),
            governance.request_exception(client, application_id, kind, subject, reason),
        )

    @mcp.tool()
    async def list_exceptions(application_id: str) -> dict[str, Any]:
        """The application's exception requests and the administrator's decisions."""
        params = {"application_id": application_id}
        return await run(
            audit("list_exceptions", params, application_id),
            governance.list_exceptions(client, application_id),
        )

    # --- 13.4-13.5: application registration/validation -----------------

    @mcp.tool()
    async def create_application(
        name: str,
        description: str,
        department: str = "",
        deployment_yaml: str | None = None,
        idempotency_key: str | None = None,
    ) -> dict[str, Any]:
        params = {
            "name": name,
            "description": description,
            "department": department,
            "deployment_yaml": deployment_yaml,
            "idempotency_key": idempotency_key,
        }
        return await run(
            audit("create_application", params, None),
            application.create_application(
                client, idempotency, name, description, department, deployment_yaml, idempotency_key
            ),
        )

    @mcp.tool()
    async def validate_application(
        application_id: str, deployment_yaml: str | None = None
    ) -> dict[str, Any]:
        params = {"application_id": application_id, "deployment_yaml": deployment_yaml}
        return await run(
            audit("validate_application", params, application_id),
            application.validate_application(client, application_id, deployment_yaml),
        )

    # --- 13.6-13.8, 13.11-13.12: deployment lifecycle -------------------

    @mcp.tool()
    async def deploy_application(
        application_id: str,
        target_environment: str,
        version_reference: str | None = None,
        source_archive_base64: str | None = None,
        idempotency_key: str | None = None,
        project_path: str | None = None,
        test_report: str | None = None,
        review_document: str | None = None,
        run_tests: bool | None = None,
        test_run_id: str | None = None,
        dev_data: str | None = None,
    ) -> dict[str, Any]:
        """Build (when source is given) and deploy. To production, the
        platform first runs every service's tests on the source and builds
        only if they pass; the deployment then carries the platform's own
        test report. To dev (the employee's running application to look at,
        redeployed after every change), the tests run only with
        run_tests=True. Pass test_run_id instead to use a
        passed run_tests result for the same files. target_environment "dev"
        deploys to the application's dev copy, "<name>-dev" (its own database
        and address, never waiting for approval). "production" is the
        application itself: its first deployment asks for dev_data, "copy"
        (take the dev copy's data, as the employee says it's real) or "leave"
        — ask the employee, never decide it yourself. Give the source as
        project_path: the absolute path of the project folder on this machine,
        containing one sub-folder per service in deployment.yaml. It is packed
        here — dependencies, build output, .git and local secret files (.env,
        keys) are left out. For a deployment that needs approval (see
        get_platform_info's approval_required_environments), pass test_report:
        the test commands you ran and their results; and have a REVIEW.md in
        the project root (workflow, structure and the path of every file,
        what changed) — it is sent automatically, or pass review_document when
        not deploying from a folder. The approver reads both, with every file,
        before signing."""
        params = {
            "application_id": application_id,
            "target_environment": target_environment,
            "version_reference": version_reference,
            "source_archive_base64": source_archive_base64,
            "idempotency_key": idempotency_key,
            "project_path": project_path,
            "test_report": test_report,
            "review_document_bytes": len(review_document or ""),
            "run_tests": run_tests,
            "test_run_id": test_run_id,
            "dev_data": dev_data,
        }
        return await run(
            audit("deploy_application", params, application_id),
            deployment.deploy_application(
                client,
                idempotency,
                application_id,
                target_environment,
                version_reference,
                source_archive_base64,
                idempotency_key,
                project_path,
                test_report, review_document, run_tests, test_run_id, dev_data,
            ),
        )

    @mcp.tool()
    async def get_application_status(application_id: str) -> dict[str, Any]:
        params = {"application_id": application_id}
        return await run(
            audit("get_application_status", params, application_id),
            deployment.get_application_status(client, application_id),
        )

    @mcp.tool()
    async def get_deployment_status(deployment_id: str) -> dict[str, Any]:
        params = {"deployment_id": deployment_id}
        return await run(
            audit("get_deployment_status", params, None),
            deployment.get_deployment_status(client, deployment_id),
        )

    @mcp.tool()
    async def rollback_application(
        application_id: str,
        target_version: str,
        environment: str | None = None,
        idempotency_key: str | None = None,
    ) -> dict[str, Any]:
        params = {
            "application_id": application_id,
            "target_version": target_version,
            "environment": environment,
            "idempotency_key": idempotency_key,
        }
        return await run(
            audit("rollback_application", params, application_id),
            deployment.rollback_application(
                client, idempotency, application_id, target_version, idempotency_key
            ),
        )

    @mcp.tool()
    async def restart_application(
        application_id: str, environment: str | None = None, idempotency_key: str | None = None
    ) -> dict[str, Any]:
        params = {
            "application_id": application_id,
            "environment": environment,
            "idempotency_key": idempotency_key,
        }
        return await run(
            audit("restart_application", params, application_id),
            deployment.restart_application(client, idempotency, application_id, idempotency_key),
        )

    # --- 13.9-13.10: observability (logs via Module S, metrics via Module T) --

    @mcp.tool()
    async def get_application_logs(
        application_id: str,
        environment: str,
        tail_lines: int | None = None,
        time_range: str | None = None,
        service: str | None = None,
        severity: str | None = None,
        cursor: str | None = None,
    ) -> dict[str, Any]:
        params = {
            "application_id": application_id,
            "environment": environment,
            "tail_lines": tail_lines,
            "time_range": time_range,
            "service": service,
            "severity": severity,
            "cursor": cursor,
        }
        return await run(
            audit("get_application_logs", params, application_id),
            observability.get_application_logs(
                client, application_id, environment, tail_lines, time_range, service, severity, cursor
            ),
        )

    @mcp.tool()
    async def get_application_metrics(
        application_id: str,
        environment: str,
        time_range: str | None = None,
        metric_types: list[str] | None = None,
    ) -> dict[str, Any]:
        params = {
            "application_id": application_id,
            "environment": environment,
            "time_range": time_range,
            "metric_types": metric_types,
        }
        return await run(
            audit("get_application_metrics", params, application_id),
            observability.get_application_metrics(client, application_id, environment, time_range, metric_types),
        )

    # --- 13.13: deletion --------------------------------------------------

    @mcp.tool()
    async def delete_application(
        application_id: str, confirmation: str, idempotency_key: str | None = None
    ) -> dict[str, Any]:
        params = {
            "application_id": application_id,
            "confirmation": confirmation,
            "idempotency_key": idempotency_key,
        }
        return await run(
            audit("delete_application", params, application_id),
            lifecycle.delete_application(
                client, idempotency, application_id, confirmation, idempotency_key
            ),
        )

    # --- Beyond Section 13: query_audit_log, list_notifications,
    # mark_notification_read (Modules W/X shipped after the tool catalog
    # was written — see this module's docstring and tools/audit_log.py /
    # tools/notifications.py) ------------------------------------------

    @mcp.tool()
    async def query_audit_log(
        resource_type: str | None = None,
        resource_id: str | None = None,
        action: str | None = None,
        from_time: str | None = None,
        to_time: str | None = None,
        limit: int | None = None,
    ) -> dict[str, Any]:
        params = {
            "resource_type": resource_type,
            "resource_id": resource_id,
            "action": action,
            "from_time": from_time,
            "to_time": to_time,
            "limit": limit,
        }
        return await run(
            audit("query_audit_log", params, resource_id if resource_type == "application" else None),
            audit_log.query_audit_log(client, resource_type, resource_id, action, from_time, to_time, limit),
        )

    @mcp.tool()
    async def list_notifications(unread_only: bool = False) -> dict[str, Any]:
        params = {"unread_only": unread_only}
        return await run(
            audit("list_notifications", params, None),
            notifications.list_notifications(client, unread_only),
        )

    @mcp.tool()
    async def mark_notification_read(notification_id: str) -> dict[str, Any]:
        params = {"notification_id": notification_id}
        return await run(
            audit("mark_notification_read", params, None),
            notifications.mark_notification_read(client, notification_id),
        )

    # --- Module AB (Reporting) and Module E (ownership management),
    # both shipped after Section 13's catalog — see tools/reporting.py and
    # tools/ownership.py, including why FR-016 transfer is NOT here -----

    @mcp.tool()
    async def get_application_inventory() -> dict[str, Any]:
        return await run(
            audit("get_application_inventory", {}, None),
            reporting.get_application_inventory(client),
        )

    @mcp.tool()
    async def get_deployment_activity(
        from_time: str | None = None, to_time: str | None = None
    ) -> dict[str, Any]:
        params = {"from_time": from_time, "to_time": to_time}
        return await run(
            audit("get_deployment_activity", params, None),
            reporting.get_deployment_activity(client, from_time, to_time),
        )

    @mcp.tool()
    async def list_application_owners(application_id: str) -> dict[str, Any]:
        params = {"application_id": application_id}
        return await run(
            audit("list_application_owners", params, application_id),
            ownership.list_application_owners(client, application_id),
        )

    @mcp.tool()
    async def grant_application_access(
        application_id: str, email: str, access_level: str
    ) -> dict[str, Any]:
        params = {"application_id": application_id, "email": email, "access_level": access_level}
        return await run(
            audit("grant_application_access", params, application_id),
            ownership.grant_application_access(client, application_id, email, access_level),
        )

    @mcp.tool()
    async def revoke_application_access(application_id: str, user_id: str) -> dict[str, Any]:
        params = {"application_id": application_id, "user_id": user_id}
        return await run(
            audit("revoke_application_access", params, application_id),
            ownership.revoke_application_access(client, application_id, user_id),
        )

    return mcp


def main() -> None:
    try:
        config = load_config()
    except ConfigError as exc:
        print(f"company-deployment-mcp: configuration error: {exc}", file=sys.stderr)
        raise SystemExit(1) from exc

    client = PlatformClient(config)
    idempotency = IdempotencyStore(ttl_seconds=config.idempotency_ttl_seconds)
    mcp = build_server(client, idempotency)
    mcp.run(transport="stdio")


if __name__ == "__main__":
    main()
