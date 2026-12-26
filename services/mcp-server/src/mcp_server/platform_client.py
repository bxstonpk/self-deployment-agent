"""Thin async HTTP client wrapping every Company Platform API call the MCP
tools need. Per docs/07_MCP_Requirements.md Section 2.3 ("No business logic
in the MCP layer... forwards the request to the Platform API, and relays the
Platform API's authoritative response"), this module does no independent
authorization or validation — every check is the Platform API's, re-derived
server-side on every call. This module's only job is: shape the HTTP call,
authenticate it with this machine's API key (credentials.py), and
translate the Platform API's {"error": {"code": ..., "message": ...}}
responses into the vocabulary the rest of this server uses (a typed
exception with an MCP ErrorCode).
"""

from __future__ import annotations

import urllib.parse
from typing import Any

import httpx

from . import credentials, tls
from .config import Config
from .envelope import ErrorCode, ToolError

NOT_SIGNED_IN = (
    "This machine is not signed in to the Company Platform, or its key has "
    "expired or been revoked. Call the `login` tool, ask the employee to "
    "approve the code it shows in the Admin Portal, then call "
    "`complete_login` (or run `company-deploy login` in a terminal)."
)

# Platform API error `code` strings that specifically mean "the operation is
# well-formed but the target is in the wrong lifecycle state for it" —
# mapped to VALIDATION_ERROR per Section 8's definition ("fails a
# structural/business rule"), NOT to CONFLICT, which Section 8 reserves for
# idempotency-key reuse, duplicate in-flight operations, and name
# collisions specifically.
_WRONG_STATE_CODES = {
    "not_running",
    "not_suspended",
    "not_validated",
    "invalid_lifecycle_transition",
    "no_successful_build",
    "not_pending_approval",
    "invalid_rollback_target",
    "profile_required",
    "test_run_not_usable",
    "database_change_loses_data",
    "dev_data_not_copyable",
    "invalid_concern_transition",
}

# A platform administrator suspended the application (DEC-030): only an
# administrator can resume it, so it's policy, not a state to wait out.
# Likewise a blocking concern of an administrator's (DEC-034): production
# is refused until it is fixed; the message lists the concerns.
_POLICY_CODES = {"admin_hold", "blocked_by_admin_concern"}

# Codes that genuinely are Section 8's narrower CONFLICT definition.
_CONFLICT_CODES = {"build_in_flight", "deployment_in_flight", "name_taken", "in_flight", "schedule_running",
                   "newer_version", "coworker_building"}

_STATUS_TO_CODE = {
    400: ErrorCode.VALIDATION_ERROR,
    401: ErrorCode.UNAUTHORIZED,
    403: ErrorCode.UNAUTHORIZED,  # Section 8: UNAUTHORIZED covers "lacks permission" too.
    404: ErrorCode.NOT_FOUND,
    409: ErrorCode.CONFLICT,
    413: ErrorCode.QUOTA_EXCEEDED,
    422: ErrorCode.INTERNAL_ERROR,  # platform catalog gap (e.g. no_base_image), not caller error
    429: ErrorCode.RATE_LIMITED,
}


def _map_error(status_code: int, body: dict[str, Any] | None) -> ToolError:
    platform_code = ""
    message = f"Platform API returned HTTP {status_code}"
    if body and isinstance(body.get("error"), dict):
        platform_code = str(body["error"].get("code", ""))
        message = str(body["error"].get("message", message))
    if status_code == 401 and platform_code == "unauthorized":
        message = NOT_SIGNED_IN

    if platform_code in _POLICY_CODES:
        mcp_code = ErrorCode.POLICY_VIOLATION
    elif platform_code in _WRONG_STATE_CODES:
        mcp_code = ErrorCode.VALIDATION_ERROR
    elif platform_code in _CONFLICT_CODES:
        mcp_code = ErrorCode.CONFLICT
    else:
        mcp_code = _STATUS_TO_CODE.get(status_code, ErrorCode.INTERNAL_ERROR)

    return ToolError(mcp_code, message, platform_code=platform_code or None)


def _upload_headers(base_build_id: str | None) -> dict[str, str]:
    headers = {"Content-Type": "application/gzip"}
    if base_build_id:
        headers["X-Base-Build"] = base_build_id
    return headers


class PlatformClient:
    """One instance per MCP server process. Every request carries this
    machine's API key, read from the credentials file on each call — so a
    `login` completed mid-session, or `company-deploy login` run in another
    terminal, takes effect without restarting the server. With no key, a
    request is not even attempted."""

    def __init__(self, config: Config, http_client: httpx.AsyncClient | None = None):
        self._base_url = config.platform_api_base_url
        self._credentials_path = config.credentials_path
        # Trusts the company CA as well as the public ones (tls.py): the
        # platform's HTTPS certificate is the company's own (DEC-031).
        self._client = http_client or httpx.AsyncClient(
            base_url=self._base_url, timeout=config.platform_api_timeout_seconds, verify=tls.ssl_context()
        )

    async def aclose(self) -> None:
        await self._client.aclose()

    @property
    def base_url(self) -> str:
        return self._base_url

    def stored_credential(self) -> credentials.StoredCredential | None:
        return credentials.for_platform(self._base_url, self._credentials_path)

    def _headers(self) -> dict[str, str]:
        cred = self.stored_credential()
        if cred is None:
            raise ToolError(ErrorCode.UNAUTHORIZED, NOT_SIGNED_IN, platform_code="not_signed_in")
        return {"Authorization": f"Bearer {cred.api_key}"}

    async def _request(
        self, method: str, path: str, extra_headers: dict[str, str] | None = None,
        authenticated: bool = True, **kwargs: Any
    ) -> dict[str, Any]:
        headers = self._headers() if authenticated else {}
        if extra_headers:
            headers.update(extra_headers)
        try:
            resp = await self._client.request(method, path, headers=headers, **kwargs)
        except httpx.RequestError as exc:
            if "CERTIFICATE_VERIFY_FAILED" in str(exc):
                raise ToolError(ErrorCode.INTERNAL_ERROR, (
                    f"this machine doesn't trust the platform's HTTPS certificate ({exc}). Run the platform's "
                    f"installer again: it installs the company CA ({tls.ca_path()})."
                )) from exc
            raise ToolError(
                ErrorCode.INTERNAL_ERROR, f"could not reach the Platform API: {exc}"
            ) from exc

        # The platform moved (its HTTP address now redirects to HTTPS). A
        # redirect is never followed: the request carries this machine's key.
        if 300 <= resp.status_code < 400:
            raise ToolError(ErrorCode.INTERNAL_ERROR, (
                f"the Platform API moved to {resp.headers.get('location', 'another address')}. Run the platform's "
                "installer again to point this machine at it (it keeps the sign-in)."
            ))

        if resp.status_code >= 400:
            body: dict[str, Any] | None
            try:
                body = resp.json()
            except ValueError:
                body = None
            raise _map_error(resp.status_code, body)

        if not resp.content:
            return {}
        return resp.json()

    # --- Alerts (FR-092) ---------------------------------------------------

    async def get_alerts(self, application_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/applications/{application_id}/alerts")

    # --- Authentication (device authorization) ---------------------------

    async def start_device_authorization(self, client_name: str) -> dict[str, Any]:
        return await self._request("POST", "/auth/device", authenticated=False, json={"client_name": client_name})

    async def poll_device_authorization(self, device_code: str) -> dict[str, Any]:
        return await self._request(
            "POST", "/auth/device/token", authenticated=False, json={"device_code": device_code}
        )

    async def whoami(self) -> dict[str, Any]:
        return await self._request("GET", "/auth/me")

    # --- Client release (release.py) -------------------------------------

    async def get_client_release(self, version_url: str) -> str | None:
        """The current MCP server and skill release the gateway publishes, or
        None if it publishes none or can't be reached."""
        try:
            resp = await self._client.get(version_url)
            if resp.status_code != 200:
                return None
            release = resp.json().get("client_version")
        except (httpx.HTTPError, ValueError, AttributeError):
            return None
        return release if isinstance(release, str) and release else None

    async def revoke_own_key(self) -> None:
        await self._request("POST", "/auth/logout")

    # --- Policy ----------------------------------------------------------

    async def get_policy(self) -> dict[str, Any] | None:
        """The platform's deployment rules (GET /policy), or None from a
        platform too old to have the endpoint."""
        try:
            return await self._request("GET", "/policy")
        except ToolError as exc:
            if exc.code == ErrorCode.NOT_FOUND:
                return None
            raise

    # --- Development governance ------------------------------------------

    async def get_standards(self) -> dict[str, Any]:
        return await self._request("GET", "/standards")

    async def put_profile(self, application_id: str, profile: dict[str, Any]) -> dict[str, Any]:
        return (await self._request("PUT", f"/applications/{application_id}/profile", json=profile)).get("profile", {})

    async def get_profile(self, application_id: str) -> dict[str, Any] | None:
        return (await self._request("GET", f"/applications/{application_id}/profile")).get("profile")

    async def request_exception(self, application_id: str, kind: str, subject: str, reason: str) -> dict[str, Any]:
        return await self._request(
            "POST", f"/applications/{application_id}/exceptions", json={"kind": kind, "subject": subject, "reason": reason}
        )

    # --- Administrators' concerns (DEC-034) ---------------------------------

    async def list_concerns(self, application_id: str, include_closed: bool) -> list[dict[str, Any]]:
        params = {"all": "true"} if include_closed else None
        data = await self._request("GET", f"/applications/{application_id}/concerns", params=params)
        return data.get("concerns", [])

    async def acknowledge_concern(self, application_id: str, concern_id: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/concerns/{concern_id}/acknowledge")

    async def mark_concern_fixed(self, application_id: str, concern_id: str, note: str) -> dict[str, Any]:
        return await self._request(
            "POST", f"/applications/{application_id}/concerns/{concern_id}/fixed", json={"note": note}
        )

    # --- Scheduled runs (DEC-036) -------------------------------------------

    async def get_schedules(self, application_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/applications/{application_id}/schedules")

    async def run_schedule(self, application_id: str, name: str) -> dict[str, Any]:
        return await self._request(
            "POST", f"/applications/{application_id}/schedules/{urllib.parse.quote(name, safe='')}/run"
        )

    async def list_exceptions(self, application_id: str) -> list[dict[str, Any]]:
        return (await self._request("GET", f"/applications/{application_id}/exceptions")).get("exceptions", [])

    async def check_standards(self, application_id: str, source_archive: bytes) -> dict[str, Any]:
        """The build's dependency check, run on the source without building."""
        return await self._request(
            "POST", f"/applications/{application_id}/standards-check",
            extra_headers={"Content-Type": "application/gzip"}, content=source_archive,
        )

    # --- Tests run by the platform ------------------------------------------

    async def run_tests(self, application_id: str, source_archive: bytes) -> dict[str, Any]:
        """Runs every service's tests on the platform. Takes as long as the
        tests do (the platform stops a run at its own limit), so this call
        waits longer than the client's usual timeout."""
        return (await self._request(
            "POST", f"/applications/{application_id}/test-runs",
            extra_headers={"Content-Type": "application/gzip"}, content=source_archive, timeout=900,
        )).get("test_run", {})

    async def get_test_run(self, application_id: str, test_run_id: str) -> dict[str, Any]:
        return (await self._request("GET", f"/applications/{application_id}/test-runs/{test_run_id}")).get("test_run", {})

    # --- Dev copies (DEC-029 part 3) ----------------------------------------

    async def deploy_dev(self, application_id: str, source_archive: bytes, base_build_id: str | None = None) -> dict[str, Any]:
        """Deploys to the application's dev copy, making it the first time:
        as long as a build and a deploy take together. base_build_id is the
        build the folder started from (DEC-040): the platform refuses the
        upload if a co-worker deployed a newer one since."""
        return await self._request(
            "POST", f"/applications/{application_id}/dev",
            extra_headers=_upload_headers(base_build_id), content=source_archive, timeout=900,
        )

    async def get_dev_copy(self, application_id: str) -> dict[str, Any] | None:
        """The application's dev copy, or None if it has none."""
        try:
            return (await self._request("GET", f"/applications/{application_id}/dev")).get("dev_copy")
        except ToolError as exc:
            if exc.code == ErrorCode.NOT_FOUND:
                return None
            raise

    async def reset_dev(self, application_id: str) -> dict[str, Any]:
        return await self._request("DELETE", f"/applications/{application_id}/dev")

    async def record_test_data(self, application_id: str, note: str) -> dict[str, Any]:
        return (await self._request(
            "POST", f"/applications/{application_id}/dev/test-data", json={"note": note},
        )).get("dev_copy", {})

    # --- Departments -----------------------------------------------------

    async def list_departments(self) -> list[dict[str, Any]]:
        # domain.Department (Go) has no json tags, so the wire format is
        # PascalCase ("ID", "Name", ...) — Go's default. Normalized to
        # snake_case here so the MCP-facing contract doesn't leak that
        # implementation detail to Claude Code.
        data = await self._request("GET", "/departments")
        return [
            {
                "id": d.get("ID"),
                "name": d.get("Name"),
                "cost_center_code": d.get("CostCenterCode"),
                "status": d.get("Status"),
            }
            for d in data.get("departments", [])
        ]

    async def create_department(self, name: str) -> dict[str, Any]:
        # Returns the existing department of that name (any case) rather
        # than a duplicate; same PascalCase normalization as above.
        data = await self._request("POST", "/departments", json={"name": name})
        d = data.get("department", {})
        return {"id": d.get("ID"), "name": d.get("Name"), "status": d.get("Status")}

    # --- Applications ------------------------------------------------------

    async def register_application(
        self, name: str, description: str, owning_department_id: str
    ) -> dict[str, Any]:
        return await self._request(
            "POST",
            "/applications",
            json={
                "name": name,
                "description": description,
                "owning_department_id": owning_department_id,
            },
        )

    async def get_application(self, application_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/applications/{application_id}")

    async def save_deployment_yaml(self, application_id: str, deployment_yaml: str) -> dict[str, Any]:
        return await self._request(
            "PUT",
            f"/applications/{application_id}/deployment-yaml",
            json={"deployment_yaml": deployment_yaml},
        )

    async def trigger_build(self, application_id: str, source_archive: bytes, base_build_id: str | None = None) -> dict[str, Any]:
        """Not one of Section 13's tools on its own — deploy_application
        calls this internally when given source code, closing the gap
        documented in tools/deployment.py's module doc. Callable now for a
        Validated application (first build) OR a Running/Failed one (a
        rebuild) — see build_service.go's TriggerBuild doc comment for why
        that precondition was widened as part of this same fix."""
        return await self._request(
            "POST",
            f"/applications/{application_id}/build",
            extra_headers=_upload_headers(base_build_id),
            content=source_archive,
        )

    # --- Working together (DEC-040) ----------------------------------------

    async def get_head(self, application_id: str) -> dict[str, Any]:
        """Where the application's versions stand: the newest, the caller's
        own newest, others' builds still running, and who works on it."""
        return await self._request("GET", f"/applications/{application_id}/head")

    async def list_requests(self, application_id: str, include_finished: bool = False) -> list[dict[str, Any]]:
        params = {"all": "true"} if include_finished else None
        return (await self._request("GET", f"/applications/{application_id}/requests", params=params)).get("requests", [])

    async def waiting_requests(self) -> list[dict[str, Any]]:
        return (await self._request("GET", "/requests/waiting")).get("requests", [])

    async def raise_request(self, application_id: str, title: str, detail: str, page: str, assignee_email: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/requests", json={
            "title": title, "detail": detail, "page": page, "assignee_email": assignee_email})

    async def move_request(self, application_id: str, request_id: str, status: str, note: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/requests/{request_id}/status",
                                   json={"status": status, "note": note})

    async def validate_application(self, application_id: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/validate")

    async def get_supported_stacks(self) -> list[dict[str, Any]]:
        # Same PascalCase-from-Go note as list_departments above —
        # domain.SupportedStack has no json tags either.
        data = await self._request("GET", "/supported-stacks")
        return [
            {
                "id": s.get("ID"),
                "category": s.get("Kind"),
                "runtime": s.get("Name"),
                "status": s.get("Status"),
            }
            for s in data.get("stacks", [])
        ]

    # --- Deployments -------------------------------------------------------

    async def deploy_application(
        self, application_id: str, environment: str, test_report: str | None = None, review_document: str | None = None,
        test_run_id: str | None = None, copy_dev_data: bool = False,
    ) -> dict[str, Any]:
        body: dict[str, Any] = {"environment": environment}
        if copy_dev_data:
            body["copy_dev_data"] = True
        if test_report:
            body["test_report"] = test_report
        if test_run_id:
            body["test_run_id"] = test_run_id
        if review_document:
            body["review_document"] = review_document
        return await self._request("POST", f"/applications/{application_id}/deploy", json=body)

    # --- Signed approvals (DEC-017) -----------------------------------------

    async def pending_approvals(self) -> list[dict[str, Any]]:
        return (await self._request("GET", "/approvals/pending")).get("pending", [])

    async def approval_request(self, deployment_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/approvals/{deployment_id}")

    async def approval_source(self, deployment_id: str) -> bytes:
        """The exact source archive the deployment's build was made from."""
        try:
            resp = await self._client.request("GET", f"/approvals/{deployment_id}/source", headers=self._headers())
        except httpx.RequestError as exc:
            raise ToolError(ErrorCode.INTERNAL_ERROR, f"could not reach the Platform API: {exc}") from exc
        if resp.status_code >= 400:
            try:
                body = resp.json()
            except ValueError:
                body = None
            raise _map_error(resp.status_code, body)
        return resp.content

    # --- Checkout: a co-worker takes the source (DEC-039) -------------------

    async def checkout(self, application_id: str, build_id: str | None = None) -> tuple[bytes, dict[str, str]]:
        """A build's kept source and what it is (the X-* headers). The
        platform lets only the application's owners, co-owners and
        contributors check it out."""
        params = {"build": build_id} if build_id else None
        try:
            resp = await self._client.request(
                "GET", f"/applications/{application_id}/checkout", headers=self._headers(), params=params
            )
        except httpx.RequestError as exc:
            raise ToolError(ErrorCode.INTERNAL_ERROR, f"could not reach the Platform API: {exc}") from exc
        if resp.status_code >= 400:
            try:
                body = resp.json()
            except ValueError:
                body = None
            raise _map_error(resp.status_code, body)
        headers = {k.lower(): v for k, v in resp.headers.items() if k.lower().startswith("x-")}
        return resp.content, headers

    async def decide_approval(self, deployment_id: str, decision: str, reason: str, signed_at: str, signature: str) -> dict[str, Any]:
        return await self._request("POST", f"/approvals/{deployment_id}/decision", json={
            "decision": decision, "reason": reason, "signed_at": signed_at, "signature": signature,
        })

    async def latest_deployment(self, application_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/applications/{application_id}/deployments/latest")

    async def deployment_history(self, application_id: str) -> list[dict[str, Any]]:
        data = await self._request("GET", f"/applications/{application_id}/deployments")
        return data if isinstance(data, list) else data.get("deployments", [])

    async def get_deployment(self, deployment_id: str) -> dict[str, Any]:
        return await self._request("GET", f"/deployments/{deployment_id}")

    async def rollback_application(self, application_id: str, target_deployment_id: str) -> dict[str, Any]:
        return await self._request(
            "POST",
            f"/applications/{application_id}/rollback",
            json={"target_deployment_id": target_deployment_id},
        )

    async def restart_application(self, application_id: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/restart")

    # --- Lifecycle: Archive/Delete ------------------------------------------

    async def archive_application(self, application_id: str) -> dict[str, Any]:
        return await self._request("POST", f"/applications/{application_id}/archive")

    async def delete_application(self, application_id: str) -> dict[str, Any]:
        return await self._request(
            "POST", f"/applications/{application_id}/delete", json={"confirm": True}
        )

    # --- Audit Log (Module W) / Notifications (Module X) --------------------
    # Not part of docs/07_MCP_Requirements.md Section 13's original tool
    # catalog — both modules shipped after that catalog was written. Added
    # so Claude Code has the same read access to its own action history and
    # pending events that a human gets through the Admin Portal, consistent
    # with the MCP server's stated purpose (Section 1) even though neither
    # tool is enumerated in Section 13 itself. See tools/audit_log.py and
    # tools/notifications.py's module docs.

    async def query_audit_log(self, params: dict[str, Any]) -> list[dict[str, Any]]:
        data = await self._request("GET", "/audit-log", params={k: v for k, v in params.items() if v is not None})
        return data.get("entries", [])

    async def list_notifications(self, unread_only: bool) -> list[dict[str, Any]]:
        data = await self._request("GET", "/notifications", params={"unread_only": "true"} if unread_only else None)
        return data.get("notifications", [])

    async def mark_notification_read(self, notification_id: str) -> dict[str, Any]:
        return await self._request("POST", f"/notifications/{notification_id}/read")

    # --- Reporting (Module AB) / Ownership (Module E) ----------------------
    # Also outside Section 13's original catalog — both modules shipped
    # after it was written. See tools/reporting.py and tools/ownership.py.

    async def application_inventory(self) -> list[dict[str, Any]]:
        data = await self._request("GET", "/reports/application-inventory")
        return data.get("applications", [])

    async def deployment_activity(self, from_time: str | None, to_time: str | None) -> dict[str, Any]:
        params = {k: v for k, v in {"from": from_time, "to": to_time}.items() if v is not None}
        return await self._request("GET", "/reports/deployment-activity", params=params or None)

    async def list_owners(self, application_id: str) -> list[dict[str, Any]]:
        data = await self._request("GET", f"/applications/{application_id}/owners")
        return data.get("owners", [])

    async def list_secrets(self, application_id: str) -> list[dict[str, Any]]:
        # Names and metadata only: the Platform API has no endpoint that
        # returns a secret's value, so nothing on this path could relay one.
        # There is deliberately no method here that sends one either
        # (SEC-SECRET-3) — see README.md's "Why no MCP tool accepts a
        # secret value".
        data = await self._request("GET", f"/applications/{application_id}/secrets")
        return data.get("secrets", [])

    async def get_metrics(self, application_id: str, params: dict[str, Any]) -> dict[str, Any]:
        # Module T: resource samples, per-minute traffic, and a "collection"
        # block saying whether sampling is keeping up.
        return await self._request(
            "GET", f"/applications/{application_id}/metrics", params={k: v for k, v in params.items() if v is not None}
        )

    async def get_logs(self, application_id: str, params: dict[str, Any]) -> dict[str, Any]:
        # Module S: {"entries": [...], "next_cursor": ...}, newest first,
        # already redacted at collection time.
        return await self._request(
            "GET", f"/applications/{application_id}/logs", params={k: v for k, v in params.items() if v is not None}
        )

    async def grant_owner(self, application_id: str, email: str, ownership_role: str) -> dict[str, Any]:
        return await self._request(
            "POST",
            f"/applications/{application_id}/owners",
            json={"email": email, "ownership_role": ownership_role},
        )

    async def revoke_owner(self, application_id: str, user_id: str) -> dict[str, Any]:
        return await self._request("DELETE", f"/applications/{application_id}/owners/{user_id}")
