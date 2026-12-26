import type { Identity } from "../identity";
import { identityHeaders, UNAUTHORIZED_EVENT } from "../identity";
import {
  ApiError,
  type ApiKey,
  type ApplicationAlerts,
  type AuthSession,
  type AuthUser,
  type AccountSummary,
  type AccessKey,
  type AccessOverview,
  type BackupOverview,
  type DatabaseBackup,
  type PendingDevice,
  type Application,
  type ApplicationOwner,
  type AuditEntry,
  type AuditQueryParams,
  type Build,
  type Department,
  type DepartmentRaw,
  type Deployment,
  type DeploymentActivityReport,
  type InventoryRow,
  type LogPage,
  type LogQueryParams,
  type MetricsQueryParams,
  type MetricsSnapshot,
  type Notification,
  type OwnershipRole,
  type OwnershipTransfer,
  type RotationResult,
  type ScaleEvent,
  type SecretMetadata,
  type SupportedStack,
  type SupportedStackRaw,
} from "./types";

// Same base URL for the whole session — configured once via Vite env, not
// re-derived per call. See .env.example in this app's own directory.
const BASE_URL = import.meta.env.VITE_PLATFORM_API_BASE_URL ?? "http://localhost:8090";

async function request<T>(
  identity: Identity | null,
  method: string,
  path: string,
  options: { json?: unknown; body?: BodyInit; contentType?: string } = {},
): Promise<T> {
  const headers: Record<string, string> = identity ? { ...identityHeaders(identity) } : {};
  let body: BodyInit | undefined;

  if (options.json !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(options.json);
  } else if (options.body !== undefined) {
    if (options.contentType) headers["Content-Type"] = options.contentType;
    body = options.body;
  }

  let res: Response;
  try {
    res = await fetch(`${BASE_URL}${path}`, { method, headers, body });
  } catch (err) {
    throw new ApiError(0, "NETWORK_ERROR", `could not reach the Platform API: ${String(err)}`);
  }

  if (!res.ok) {
    let code = "internal_error";
    let message = `Platform API returned HTTP ${res.status}`;
    try {
      const parsed = (await res.json()) as { error?: { code?: string; message?: string } };
      if (parsed.error) {
        code = parsed.error.code ?? code;
        message = parsed.error.message ?? message;
      }
    } catch {
      // body wasn't JSON — keep the generic message
    }
    if (res.status === 401 && identity) {
      window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
    }
    throw new ApiError(res.status, code, message);
  }

  if (res.status === 204 || res.headers.get("content-length") === "0") {
    return undefined as T;
  }
  return (await res.json()) as T;
}

// --- Applications -----------------------------------------------------

export function listApplications(identity: Identity): Promise<{ applications: Application[] }> {
  return request(identity, "GET", "/applications");
}

export function getApplication(identity: Identity, id: string): Promise<Application> {
  return request(identity, "GET", `/applications/${id}`);
}

export function registerApplication(
  identity: Identity,
  input: { name: string; description: string; owning_department_id: string },
): Promise<Application> {
  return request(identity, "POST", "/applications", { json: input });
}

export function saveDeploymentYaml(identity: Identity, id: string, deploymentYaml: string): Promise<Application> {
  return request(identity, "PUT", `/applications/${id}/deployment-yaml`, {
    json: { deployment_yaml: deploymentYaml },
  });
}

export function validateApplication(
  identity: Identity,
  id: string,
): Promise<{ application: Application; report: import("./types").ValidationReport }> {
  return request(identity, "POST", `/applications/${id}/validate`);
}

// --- Build --------------------------------------------------------------

// Raw bytes upload — the source archive IS the request body, matching
// services/platform-api's own convention (see its README's "How Build
// works"). A browser file picker is a genuinely better fit for this than
// the MCP path's base64-JSON workaround (services/mcp-server), since a
// human operating this UI already has the file, not a base64 string.
export function triggerBuild(identity: Identity, id: string, archive: File | Blob): Promise<Build> {
  return request(identity, "POST", `/applications/${id}/build`, {
    body: archive,
    contentType: "application/gzip",
  });
}

export function latestBuild(identity: Identity, id: string): Promise<Build> {
  return request(identity, "GET", `/applications/${id}/builds/latest`);
}

// --- Deployment -----------------------------------------------------------

export function deployApplication(
  identity: Identity,
  id: string,
  environment: "dev" | "production",
): Promise<Deployment> {
  return request(identity, "POST", `/applications/${id}/deploy`, { json: { environment } });
}

export function latestDeployment(identity: Identity, id: string): Promise<Deployment> {
  return request(identity, "GET", `/applications/${id}/deployments/latest`);
}

export function deploymentHistory(identity: Identity, id: string): Promise<Deployment[]> {
  return request(identity, "GET", `/applications/${id}/deployments`);
}

export function rollbackApplication(
  identity: Identity,
  id: string,
  targetDeploymentId: string,
): Promise<Deployment> {
  return request(identity, "POST", `/applications/${id}/rollback`, {
    json: { target_deployment_id: targetDeploymentId },
  });
}

export function restartApplication(identity: Identity, id: string): Promise<Deployment> {
  return request(identity, "POST", `/applications/${id}/restart`);
}

// --- Lifecycle: Suspend/Resume/Archive/Delete ------------------------------

export function suspendApplication(identity: Identity, id: string): Promise<Deployment> {
  return request(identity, "POST", `/applications/${id}/suspend`);
}

export function resumeApplication(identity: Identity, id: string): Promise<Deployment> {
  return request(identity, "POST", `/applications/${id}/resume`);
}

export function archiveApplication(identity: Identity, id: string): Promise<Application> {
  return request(identity, "POST", `/applications/${id}/archive`);
}

export function deleteApplication(identity: Identity, id: string): Promise<Application> {
  return request(identity, "POST", `/applications/${id}/delete`, { json: { confirm: true } });
}

// --- Scale events -----------------------------------------------------

export function listScaleEvents(identity: Identity, id: string): Promise<{ scale_events: ScaleEvent[] }> {
  return request(identity, "GET", `/applications/${id}/scale-events`);
}

// --- Ownership (Module E) --------------------------------------------------

export function listOwners(identity: Identity, id: string): Promise<{ owners: ApplicationOwner[] }> {
  return request(identity, "GET", `/applications/${id}/owners`);
}

// Primary-owner-only server-side (platform-api/README.md's "How
// Co-Owner/Contributor Management works") — this app doesn't gate the
// button on that client-side (no way to resolve "is the signed-in
// identity the primary owner" without an extra lookup this app doesn't
// have), so a non-primary owner attempting this sees the real 403 via the
// error banner, same as every other owner-gated action here.
export function grantOwner(identity: Identity, id: string, email: string, ownershipRole: OwnershipRole): Promise<ApplicationOwner> {
  return request(identity, "POST", `/applications/${id}/owners`, {
    json: { email, ownership_role: ownershipRole },
  });
}

export function revokeOwner(identity: Identity, id: string, userId: string): Promise<void> {
  return request(identity, "DELETE", `/applications/${id}/owners/${userId}`);
}

// Primary-owner-only server-side, same "don't hide, let the real error
// surface" convention as grantOwner above.
export function initiateOwnershipTransfer(identity: Identity, id: string, email: string): Promise<OwnershipTransfer> {
  return request(identity, "POST", `/applications/${id}/ownership-transfer`, { json: { email } });
}

// "No transfer currently pending" is the ordinary state of most
// applications most of the time, not an error — the server responds
// `{"transfer": null}` with a real 200 for it, not a 404 (platform-api's
// GetPendingTransfer doc comment covers why: an earlier version of this
// endpoint DID 404, and real browser testing caught that as console noise
// on every single application detail page view, not just an occasional
// mistaken lookup).
export async function getPendingOwnershipTransfer(identity: Identity, id: string): Promise<OwnershipTransfer | null> {
  const data = await request<{ transfer: OwnershipTransfer | null }>(identity, "GET", `/applications/${id}/ownership-transfer`);
  return data.transfer;
}

// Only the nominated user can succeed here server-side — this app doesn't
// hide the button from anyone else viewing the page (no way to resolve
// "am I the nominee" client-side without an extra lookup), same
// convention as every other owner-gated action here.
export function acceptOwnershipTransfer(identity: Identity, transferId: string): Promise<ApplicationOwner> {
  return request(identity, "POST", `/ownership-transfers/${transferId}/accept`);
}

// --- Secrets (Module O) ---------------------------------------------------
//
// Values travel one way only: this app sends one in setSecret and never
// receives one back — the Platform API has no endpoint that returns a value
// (FR-070). Nothing here keeps a copy either: no state beyond the form field
// the value is typed into, which is cleared the moment a save succeeds, and
// never localStorage.

export function listSecrets(identity: Identity, id: string): Promise<{ secrets: SecretMetadata[] }> {
  return request(identity, "GET", `/applications/${id}/secrets`);
}

export function setSecret(identity: Identity, id: string, name: string, value: string): Promise<SecretMetadata> {
  return request(identity, "PUT", `/applications/${id}/secrets/${encodeURIComponent(name)}`, { json: { value } });
}

export function deleteSecret(identity: Identity, id: string, name: string): Promise<void> {
  return request(identity, "DELETE", `/applications/${id}/secrets/${encodeURIComponent(name)}`);
}

// FR-068: platform-generated secrets only (today, the database password).
// The response carries the new version, never the value.
export function rotateSecret(identity: Identity, id: string, name: string): Promise<RotationResult> {
  return request(identity, "POST", `/applications/${id}/secrets/${encodeURIComponent(name)}/rotate`);
}

// --- Departments / Supported Stacks (raw PascalCase — see types.ts) -------

export async function listDepartments(identity: Identity): Promise<Department[]> {
  const data = await request<{ departments: DepartmentRaw[] }>(identity, "GET", "/departments");
  return data.departments.map((d) => ({
    id: d.ID,
    name: d.Name,
    cost_center_code: d.CostCenterCode,
    status: d.Status,
  }));
}

export async function listSupportedStacks(identity: Identity): Promise<SupportedStack[]> {
  const data = await request<{ stacks: SupportedStackRaw[] }>(identity, "GET", "/supported-stacks");
  return data.stacks.map((s) => ({ id: s.ID, kind: s.Kind, name: s.Name, status: s.Status }));
}

// --- Logs (Module S) ------------------------------------------------------
//
// Owner-only server-side, and a non-owner gets the same 404 a nonexistent
// application does (FR-087). So a failure here cannot be reported as "not
// allowed" — the Platform API deliberately doesn't say, and neither can
// this page.
export function getLogs(identity: Identity, id: string, params: LogQueryParams = {}): Promise<LogPage> {
  const q = new URLSearchParams();
  if (params.contains) q.set("contains", params.contains);
  if (params.service) q.set("service", params.service);
  if (params.limit) q.set("limit", String(params.limit));
  if (params.cursor) q.set("cursor", params.cursor);
  const s = q.toString();
  return request(identity, "GET", `/applications/${id}/logs${s ? `?${s}` : ""}`);
}

// --- Metrics (Module T) ---------------------------------------------------
//
// Owner-only server-side, with the same 404 for everyone else as logs
// (FR-091's business rule is that metrics access follows FR-089 exactly).
export function getMetrics(identity: Identity, id: string, params: MetricsQueryParams = {}): Promise<MetricsSnapshot> {
  const q = new URLSearchParams();
  if (params.service) q.set("service", params.service);
  if (params.environment) q.set("environment", params.environment);
  if (params.from) q.set("from", params.from);
  if (params.to) q.set("to", params.to);
  const s = q.toString();
  return request(identity, "GET", `/applications/${id}/metrics${s ? `?${s}` : ""}`);
}

// --- Audit Log (Module W) -------------------------------------------------

function auditQueryString(params: AuditQueryParams = {}): string {
  const q = new URLSearchParams();
  if (params.actorUserId) q.set("actor_user_id", params.actorUserId);
  if (params.resourceType) q.set("resource_type", params.resourceType);
  if (params.resourceId) q.set("resource_id", params.resourceId);
  if (params.action) q.set("action", params.action);
  if (params.from) q.set("from", params.from);
  if (params.to) q.set("to", params.to);
  if (params.limit) q.set("limit", String(params.limit));
  const s = q.toString();
  return s ? `?${s}` : "";
}

// GET /audit-log is scoped server-side (AuditService.Query) to entries the
// caller performed themselves or that concern an application they own —
// there is no broader Auditor/Security Administrator role to request more
// than that with yet (see services/platform-api/README.md's "How Audit
// Logging works" section).
export function queryAuditLog(identity: Identity, params?: AuditQueryParams): Promise<{ entries: AuditEntry[] }> {
  return request(identity, "GET", `/audit-log${auditQueryString(params)}`);
}

// Not routed through request<T>() like everything else here: the response
// is a CSV file, not JSON, and needs the identity headers a plain <a href>
// download link can't carry.
export async function exportAuditLogCsv(identity: Identity, params?: AuditQueryParams): Promise<Blob> {
  const res = await fetch(`${BASE_URL}/audit-log/export${auditQueryString(params)}`, {
    headers: identityHeaders(identity),
  });
  if (!res.ok) {
    throw new ApiError(res.status, "export_failed", `audit log export failed with HTTP ${res.status}`);
  }
  return res.blob();
}

export function verifyAuditLogIntegrity(identity: Identity): Promise<{ intact: boolean; broken_at_seq?: number }> {
  return request(identity, "GET", "/audit-log/integrity");
}

// --- Notifications (Module X) ---------------------------------------------

// Always the caller's own inbox — GET /notifications has no "whose"
// parameter, it's scoped server-side to the authenticated caller.
export function listNotifications(identity: Identity, unreadOnly = false): Promise<{ notifications: Notification[] }> {
  return request(identity, "GET", `/notifications${unreadOnly ? "?unread_only=true" : ""}`);
}

export function markNotificationRead(identity: Identity, id: string): Promise<Notification> {
  return request(identity, "POST", `/notifications/${id}/read`);
}

// --- Reporting (Module AB) -------------------------------------------------

// Both reports are scoped server-side to applications the caller owns —
// there's no "whose" parameter, same as the audit log and notifications.
export function applicationInventory(identity: Identity): Promise<{ applications: InventoryRow[] }> {
  return request(identity, "GET", "/reports/application-inventory");
}

export function deploymentActivity(identity: Identity, from?: string, to?: string): Promise<DeploymentActivityReport> {
  const q = new URLSearchParams();
  if (from) q.set("from", from);
  if (to) q.set("to", to);
  const query = q.toString();
  return request(identity, "GET", `/reports/deployment-activity${query ? `?${query}` : ""}`);
}

// --- Alerts (FR-092, DEC-028) ----------------------------------------------

export function getAlerts(identity: Identity, applicationId: string): Promise<ApplicationAlerts> {
  return request(identity, "GET", `/applications/${applicationId}/alerts`);
}

// --- Database backups (FR-064, DEC-025) ------------------------------------

export function listBackups(identity: Identity, applicationId: string): Promise<BackupOverview> {
  return request(identity, "GET", `/applications/${applicationId}/backups`);
}

export function takeBackup(identity: Identity, applicationId: string): Promise<{ backup: DatabaseBackup }> {
  return request(identity, "POST", `/applications/${applicationId}/backups`, { json: {} });
}

export function restoreBackup(
  identity: Identity,
  applicationId: string,
  backupId: string,
  confirm: string,
): Promise<{ restored_backup_id: string; pre_restore_backup: DatabaseBackup }> {
  return request(identity, "POST", `/applications/${applicationId}/backups/${backupId}/restore`, {
    json: { confirm },
  });
}

// --- Authentication (DEC-001/DEC-003 revised 2026-10-23) --------------------

export function register(input: {
  email: string;
  password: string;
  full_name?: string;
  department?: string;
  enrollment_code: string;
}): Promise<AuthSession> {
  return request(null, "POST", "/auth/register", { json: input });
}

export function login(email: string, password: string): Promise<AuthSession> {
  return request(null, "POST", "/auth/login", { json: { email, password } });
}

// --- Passwords (DEC-037) ---

// Every other Portal session of the account ends; this one stays.
export function changePassword(
  identity: Identity,
  currentPassword: string,
  newPassword: string,
): Promise<{ changed: boolean; other_sessions_ended: number }> {
  return request(identity, "POST", "/auth/password", {
    json: { current_password: currentPassword, new_password: newPassword },
  });
}

export function listAccounts(identity: Identity): Promise<{ users: AccountSummary[] }> {
  return request(identity, "GET", "/admin/users");
}

// The only answer that carries the temporary password: shown once.
export function resetPassword(
  identity: Identity,
  userId: string,
): Promise<{ user: AuthUser; temporary_password: string }> {
  return request(identity, "POST", `/admin/users/${encodeURIComponent(userId)}/password-reset`);
}

// User access control (DEC-038): administrators and approver keys.
export function getAccess(identity: Identity): Promise<AccessOverview> {
  return request(identity, "GET", "/admin/access");
}

export function grantAdmin(identity: Identity, userId: string): Promise<{ user: AuthUser }> {
  return request(identity, "PUT", `/admin/access/admins/${encodeURIComponent(userId)}`);
}

export function revokeAdmin(identity: Identity, userId: string): Promise<{ user: AuthUser }> {
  return request(identity, "DELETE", `/admin/access/admins/${encodeURIComponent(userId)}`);
}

// key: the line `company-deploy approver keygen` printed (email=ed25519:...).
export function addApproverKey(identity: Identity, key: string, label: string): Promise<{ key: AccessKey }> {
  return request(identity, "POST", "/admin/access/keys", { json: { key, label } });
}

export function revokeApproverKey(identity: Identity, keyId: string): Promise<{ key: AccessKey }> {
  return request(identity, "DELETE", `/admin/access/keys/${encodeURIComponent(keyId)}`);
}

export function logout(identity: Identity): Promise<void> {
  return request(identity, "POST", "/auth/logout");
}

export function listApiKeys(identity: Identity): Promise<{ api_keys: ApiKey[] }> {
  return request(identity, "GET", "/auth/api-keys");
}

// The only response that ever carries a key's value — shown once, then gone.
export function createApiKey(
  identity: Identity,
  name: string,
  expiresInDays: number,
): Promise<{ api_key: string; credential: ApiKey }> {
  return request(identity, "POST", "/auth/api-keys", { json: { name, expires_in_days: expiresInDays } });
}

export function revokeApiKey(identity: Identity, id: string): Promise<{ credential: ApiKey }> {
  return request(identity, "DELETE", `/auth/api-keys/${encodeURIComponent(id)}`);
}

export function getPendingDevice(identity: Identity, userCode: string): Promise<{ device: PendingDevice }> {
  return request(identity, "GET", `/auth/device/${encodeURIComponent(userCode)}`);
}

export function decideDevice(
  identity: Identity,
  userCode: string,
  approve: boolean,
): Promise<{ device: PendingDevice }> {
  return request(identity, "POST", `/auth/device/${encodeURIComponent(userCode)}/${approve ? "approve" : "deny"}`);
}

// --- The signed-in account (GET /auth/me) ---

export interface MeResponse {
  user: { id: string; email: string; full_name: string; department_id: string; password_must_change?: boolean };
  // Whether this account is a platform administrator (PLATFORM_ADMIN_EMAILS):
  // what decides whether the Portal offers the dashboard. The API checks
  // again on every dashboard request.
  is_admin: boolean;
  // Whether this account holds an approver key (PLATFORM_APPROVER_KEYS):
  // what decides whether the Portal offers the Approvals page.
  is_approver?: boolean;
}

export function getMe(identity: Identity): Promise<MeResponse> {
  return request(identity, "GET", "/auth/me");
}

// --- The administrators' dashboard (GET /admin/overview) ---

export interface HostStatus {
  available: boolean;
  cpu_count: number;
  cpu_percent: number;
  memory_used_bytes: number;
  memory_total_bytes: number;
  load_1: number;
  load_5: number;
  load_15: number;
  uptime_seconds: number;
  sampled_at: string;
}

export interface HostPoint {
  at: string;
  cpu_percent: number;
  memory_used_bytes: number;
  memory_total_bytes: number;
}

export interface TrafficPoint {
  minute: string;
  requests: number;
  errors: number;
}

export interface AdminApplication {
  id: string;
  name: string;
  status: string;
  department: string;
  owner_email: string;
  environments: string;
  instances: number;
  cpu_percent: number;
  memory_bytes: number;
  requests: number;
  errors: number;
  latency_ms_avg: number;
  url: string;
  // Set while an administrator's suspension is on: only an administrator
  // can resume it.
  hold: AdminHold | null;
}

export interface AdminHold {
  reason: string;
  held_by_email: string;
  held_at: string;
}

export interface AdminOverview {
  generated_at: string;
  host: HostStatus;
  host_history: HostPoint[];
  disk_used_percent: number | null;
  traffic: TrafficPoint[];
  traffic_window_seconds: number;
  applications: AdminApplication[];
}

export function getAdminOverview(identity: Identity): Promise<AdminOverview> {
  return request(identity, "GET", "/admin/overview");
}

// An administrator suspends an application; its owners can't resume it.
export function adminSuspendApplication(identity: Identity, id: string, reason: string): Promise<AdminHold> {
  return request(identity, "POST", `/admin/applications/${id}/suspend`, { json: { reason } });
}

export function adminResumeApplication(identity: Identity, id: string): Promise<Application> {
  return request(identity, "POST", `/admin/applications/${id}/resume`);
}

// --- Departments: adding one, and the summary page ---

// Adds a department, or returns the existing one of that name (any case).
// Any signed-in employee can: an application can belong to whichever
// department it's for, not only to ones someone registered under.
export async function createDepartment(identity: Identity, name: string): Promise<Department> {
  const data = await request<{ department: DepartmentRaw }>(identity, "POST", "/departments", { json: { name } });
  const d = data.department;
  return { id: d.ID, name: d.Name, cost_center_code: d.CostCenterCode, status: d.Status };
}

export interface DepartmentSummary {
  id: string;
  name: string;
  status: string;
  users: number;
  applications: number;
  created_at: string;
}

export function listDepartmentSummaries(identity: Identity): Promise<{ departments: DepartmentSummary[] }> {
  return request(identity, "GET", "/departments/summary");
}

// --- Signed approvals (DEC-017): reviewing and signing in the Portal ---

export interface ApprovalScan {
  passed: boolean;
  critical: number;
  high: number;
}

export interface ApprovalRequest {
  deployment_id: string;
  application_id: string;
  application_name: string;
  environment: string;
  build_id: string;
  images: Record<string, string>;
  requested_by: string;
  requested_at: string;
  status: string;
  decision: string;
  scans: Record<string, ApprovalScan>;
  test_report: string;
  test_report_sha256: string;
  review_document: string;
  review_sha256: string;
  source_sha256: string;
  source_bytes: number;
  signing_template: string;
  // Set when the deployment takes its data from the dev copy.
  dev_data?: string;
}

export function listPendingApprovals(identity: Identity): Promise<{ pending: ApprovalRequest[] }> {
  return request(identity, "GET", "/approvals/pending");
}

export function getApproval(identity: Identity, deploymentId: string): Promise<ApprovalRequest> {
  return request(identity, "GET", `/approvals/${encodeURIComponent(deploymentId)}`);
}

// A binary download (a source archive), with the API's error message.
async function requestBytes(identity: Identity, path: string): Promise<Uint8Array> {
  const res = await fetch(`${BASE_URL}${path}`, { headers: identityHeaders(identity) });
  if (!res.ok) {
    let message = `Platform API returned HTTP ${res.status}`;
    try {
      const parsed = (await res.json()) as { error?: { message?: string } };
      message = parsed.error?.message ?? message;
    } catch {
      // not JSON
    }
    throw new ApiError(res.status, "source_unavailable", message);
  }
  return new Uint8Array(await res.arrayBuffer());
}

// The exact source archive the deployment's build was made from (binary).
export function getApprovalSource(identity: Identity, deploymentId: string): Promise<Uint8Array> {
  return requestBytes(identity, `/approvals/${encodeURIComponent(deploymentId)}/source`);
}

// One build of an application or of its dev copy, and its kept source.
export interface SourceBuild {
  build_id: string;
  application_id: string;
  application_name: string;
  dev_copy: boolean;
  status: string;
  started_at: string;
  completed_at?: string;
  triggered_by: string;
  kept: boolean;
  source_bytes: number;
  deployments: { id: string; environment: string; status: string }[];
}

// Every build of the application and its dev copy, newest first.
export function listSources(identity: Identity, applicationId: string): Promise<{ builds: SourceBuild[] }> {
  return request(identity, "GET", `/applications/${encodeURIComponent(applicationId)}/sources`);
}

// One build's source archive, exactly as uploaded (binary).
export function getBuildSource(identity: Identity, applicationId: string, buildId: string): Promise<Uint8Array> {
  return requestBytes(
    identity,
    `/applications/${encodeURIComponent(applicationId)}/sources/${encodeURIComponent(buildId)}`,
  );
}

// --- IT handoff (DEC-033) ---
// Every application promoted to production here is packed as one .tar for
// IT. Administrators and approvers only.

export interface HandoffPackage {
  id: string;
  deployment_id: string;
  trigger: "promotion" | "manual";
  status: "building" | "ready" | "failed" | "replaced";
  requested_by?: string;
  error?: string;
  file_name?: string;
  size_bytes?: number;
  sha256?: string;
  created_at: string;
  completed_at?: string;
}

export interface HandoffEntry {
  application_id: string;
  application_name: string;
  // The package to download, if one is ready.
  ready: HandoffPackage | null;
  // The newest attempt when it isn't the ready one: being made, or failed.
  latest: HandoffPackage | null;
}

export function listHandoffs(identity: Identity): Promise<{ handoffs: HandoffEntry[] }> {
  return request(identity, "GET", "/handoffs");
}

// Make the application's package again, of what runs in production now.
export function rebuildHandoff(identity: Identity, applicationId: string): Promise<{ handoff: HandoffPackage }> {
  return request(identity, "POST", `/applications/${encodeURIComponent(applicationId)}/handoffs`);
}

// The package's .tar. Not a plain link: the download needs the identity
// headers. Audited by the platform.
export async function downloadHandoff(identity: Identity, packageId: string): Promise<Blob> {
  const res = await fetch(`${BASE_URL}/handoffs/${encodeURIComponent(packageId)}/file`, {
    headers: identityHeaders(identity),
  });
  if (!res.ok) {
    let message = `Platform API returned HTTP ${res.status}`;
    try {
      const parsed = (await res.json()) as { error?: { message?: string } };
      message = parsed.error?.message ?? message;
    } catch {
      // not JSON
    }
    throw new ApiError(res.status, "handoff_unavailable", message);
  }
  return res.blob();
}

export function decideApproval(
  identity: Identity,
  deploymentId: string,
  body: { decision: "approve" | "reject"; reason: string; signed_at: string; signature: string },
): Promise<{ deployment: { status: string }; signer_fingerprint: string }> {
  return request(identity, "POST", `/approvals/${encodeURIComponent(deploymentId)}/decision`, { json: body });
}

// --- Development governance: the company standard and its exceptions ---

export interface DependencyRule {
  id: string;
  ecosystem: "npm" | "go" | "pypi";
  package: string;
  reason: string;
  created_by: string;
  created_at: string;
}

export interface Standards {
  rules: string[];
  stacks: { kind: string; name: string; status: string }[];
  dependency_rules: DependencyRule[];
  profile_required_to_build: boolean;
  exception_kinds: string[];
}

export interface StandardException {
  id: string;
  application_id: string;
  application_name: string;
  kind: "dependency" | "stack" | "other";
  subject: string;
  reason: string;
  status: "pending" | "approved" | "rejected";
  requested_by: string;
  requested_at: string;
  decided_by: string;
  decision_reason: string;
  decided_at: string | null;
}

export function getStandards(identity: Identity): Promise<Standards> {
  return request(identity, "GET", "/standards");
}

export function addDependencyRule(
  identity: Identity,
  rule: { ecosystem: string; package: string; reason: string },
): Promise<{ dependency_rule: DependencyRule }> {
  return request(identity, "POST", "/standards/dependency-rules", { json: rule });
}

export function removeDependencyRule(identity: Identity, id: string): Promise<{ removed: boolean }> {
  return request(identity, "DELETE", `/standards/dependency-rules/${encodeURIComponent(id)}`);
}

export function listStandardExceptions(
  identity: Identity,
  status: "pending" | "approved" | "rejected" = "pending",
): Promise<{ exceptions: StandardException[] }> {
  return request(identity, "GET", `/standards/exceptions?status=${status}`);
}

export function decideStandardException(
  identity: Identity,
  id: string,
  decision: "approve" | "reject",
  reason: string,
): Promise<{ exception: StandardException }> {
  return request(identity, "POST", `/standards/exceptions/${encodeURIComponent(id)}/decision`, {
    json: { decision, reason },
  });
}

// --- Dev copies: an application's copy to try changes on (DEC-029 part 3) ---

export interface DevCopy {
  application_id: string;
  name: string;
  copy_of: string;
  copy_of_id: string;
  url: string;
  created_at: string;
  test_data: boolean;
  test_data_note: string;
}

// The application's dev copy, or null when it has none.
export async function getDevCopy(identity: Identity, applicationId: string): Promise<DevCopy | null> {
  try {
    return (await request<{ dev_copy: DevCopy }>(identity, "GET", `/applications/${encodeURIComponent(applicationId)}/dev`))
      .dev_copy;
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
}

export function resetDevCopy(identity: Identity, applicationId: string): Promise<{ removed: string }> {
  return request(identity, "DELETE", `/applications/${encodeURIComponent(applicationId)}/dev`);
}

// --- Analytics: the administrators' history view (/admin/analytics/*) ---

export interface AnalyticsFilters {
  from?: string; // RFC3339
  to?: string;
  step?: string; // 1m 5m 15m 1h 3h 6h 24h
  application?: string;
  environment?: "dev" | "production" | "";
  tz?: string;
}

export interface AnalyticsWindow {
  from: string;
  to: string;
  step_seconds: number;
  application_id?: string;
  environment?: string;
  time_zone: string;
}

export interface AnalyticsTrafficPoint {
  at: string;
  hits: number;
  actions: number;
  page_views: number;
  visits: number;
  visitors: number;
  client_errors: number;
  server_errors: number;
  latency_ms_avg: number;
  latency_ms_p95: number;
  response_bytes: number;
  unidentified_requests: number;
}

export interface AnalyticsTraffic {
  window: AnalyticsWindow;
  counting: { action_repeat_window_seconds: number; visit_gap_seconds: number };
  totals: Omit<AnalyticsTrafficPoint, "at" | "response_bytes">;
  points: AnalyticsTrafficPoint[];
}

export interface AnalyticsResourcePoint {
  at: string;
  cpu_percent_avg: number;
  cpu_percent_max: number;
  memory_bytes_avg: number;
  memory_bytes_max: number;
  memory_bytes_total: number;
}

export interface AnalyticsResources {
  window: AnalyticsWindow;
  tier: "minute" | "hour";
  host: AnalyticsResourcePoint[];
  application?: AnalyticsResourcePoint[];
}

export interface AnalyticsAppUsage {
  application_id: string;
  name: string;
  environment: string;
  hits: number;
  actions: number;
  visits: number;
  visitors: number;
  server_errors: number;
  last_used_at: string;
}

export interface AnalyticsVisitorUsage {
  visitor_id: string;
  application_id: string;
  name: string;
  environment: string;
  actions: number;
  visits: number;
  first_at: string;
  last_at: string;
}

export interface AnalyticsFlow {
  window: AnalyticsWindow;
  applications: AnalyticsAppUsage[];
  links: AnalyticsVisitorUsage[];
}

export interface AnalyticsErrorRoute {
  application_id: string;
  name: string;
  environment: string;
  service: string;
  method: string;
  route: string;
  hits: number;
  client_errors: number;
  server_errors: number;
  last_error_at: string;
  last_status: number;
}

export interface AnalyticsErrors {
  window: AnalyticsWindow;
  routes: AnalyticsErrorRoute[];
}

export type HeatmapMetric = "hits" | "actions" | "visits";

export interface AnalyticsHeatmap {
  window: AnalyticsWindow;
  metric: HeatmapMetric;
  cells: { weekday: number; hour: number; count: number }[];
}

function analyticsPath(endpoint: string, f: AnalyticsFilters, extra: Record<string, string> = {}): string {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries({ ...f, ...extra })) {
    if (v) params.set(k, v);
  }
  const q = params.toString();
  return `/admin/analytics/${endpoint}${q ? `?${q}` : ""}`;
}

export function getAnalyticsTraffic(identity: Identity, f: AnalyticsFilters): Promise<AnalyticsTraffic> {
  return request(identity, "GET", analyticsPath("traffic", f));
}

export function getAnalyticsResources(identity: Identity, f: AnalyticsFilters): Promise<AnalyticsResources> {
  return request(identity, "GET", analyticsPath("resources", f));
}

export function getAnalyticsFlow(identity: Identity, f: AnalyticsFilters): Promise<AnalyticsFlow> {
  return request(identity, "GET", analyticsPath("flow", f));
}

export function getAnalyticsErrors(identity: Identity, f: AnalyticsFilters): Promise<AnalyticsErrors> {
  return request(identity, "GET", analyticsPath("errors", f));
}

export function getAnalyticsHeatmap(identity: Identity, f: AnalyticsFilters, metric: HeatmapMetric): Promise<AnalyticsHeatmap> {
  return request(identity, "GET", analyticsPath("heatmap", f, { metric }));
}

// --- Administrators' concerns (DEC-034) ------------------------------------
// An administrator raises a concern on an application; its owners (or their
// AI, through the MCP's get_admin_concerns) acknowledge it and mark it fixed;
// the administrator closes or reopens it. A blocking one that is still open
// or acknowledged makes the Platform API refuse production deployments.

export type ConcernSeverity = "advisory" | "blocking";
export type ConcernStatus = "open" | "acknowledged" | "fixed" | "closed";

export interface AdminConcern {
  id: string;
  application_id: string;
  application_name: string;
  severity: ConcernSeverity;
  status: ConcernStatus;
  blocks_production: boolean;
  title: string;
  detail: string;
  where: string;
  environment: "" | "dev" | "production";
  service: string;
  method: string;
  route: string;
  evidence: string;
  raised_by_email: string;
  raised_at: string;
  acknowledged_by_email?: string;
  acknowledged_at?: string;
  fixed_by_email?: string;
  fixed_at?: string;
  fix_note?: string;
  closed_by_email?: string;
  closed_at?: string;
  close_note?: string;
  updated_at: string;
}

export interface NewConcern {
  severity: ConcernSeverity;
  title: string;
  detail?: string;
  environment?: "" | "dev" | "production";
  service?: string;
  method?: string;
  route?: string;
  evidence?: string;
}

export function listApplicationConcerns(
  identity: Identity,
  applicationId: string,
  all = false,
): Promise<{ concerns: AdminConcern[] }> {
  return request(identity, "GET", `/applications/${applicationId}/concerns${all ? "?all=true" : ""}`);
}

export function acknowledgeConcern(identity: Identity, applicationId: string, concernId: string): Promise<AdminConcern> {
  return request(identity, "POST", `/applications/${applicationId}/concerns/${concernId}/acknowledge`);
}

export function markConcernFixed(
  identity: Identity,
  applicationId: string,
  concernId: string,
  note: string,
): Promise<AdminConcern> {
  return request(identity, "POST", `/applications/${applicationId}/concerns/${concernId}/fixed`, { json: { note } });
}

export function raiseConcern(identity: Identity, applicationId: string, input: NewConcern): Promise<AdminConcern> {
  return request(identity, "POST", `/admin/applications/${applicationId}/concerns`, { json: input });
}

export function listAllConcerns(identity: Identity, status: "" | ConcernStatus = ""): Promise<{ concerns: AdminConcern[] }> {
  return request(identity, "GET", `/admin/concerns${status ? `?status=${status}` : ""}`);
}

export function closeConcern(identity: Identity, concernId: string, note: string): Promise<AdminConcern> {
  return request(identity, "POST", `/admin/concerns/${concernId}/close`, { json: { note } });
}

export function reopenConcern(identity: Identity, concernId: string, note: string): Promise<AdminConcern> {
  return request(identity, "POST", `/admin/concerns/${concernId}/reopen`, { json: { note } });
}

// --- Working together (DEC-040) ---------------------------------------------
// The people who work on an application (its owners, co-owners and
// contributors) pass requests to each other; the head says who made the
// newest version. Anyone else gets 403 not_a_coworker.

export interface HeadBuild {
  build_id: string;
  application_name: string;
  dev_copy: boolean;
  by: string;
  at: string;
}

export interface Coworker {
  email: string;
  role: "primary" | "secondary" | "technical";
}

export interface ApplicationHead {
  application_id: string;
  application_name: string;
  your_role: string;
  head: HeadBuild | null;
  mine: HeadBuild | null;
  building: HeadBuild[];
  coworkers: Coworker[];
}

export type RequestStatus = "open" | "in_progress" | "done" | "dismissed";

export interface AppRequest {
  id: string;
  application_id: string;
  application_name: string;
  status: RequestStatus;
  title: string;
  detail: string;
  page: string;
  raised_by_email: string;
  raised_at: string;
  assignee_email: string;
  started_by_email?: string;
  started_at?: string;
  resolved_by_email?: string;
  resolved_at?: string;
  resolution_note?: string;
  updated_at: string;
}

export interface NewAppRequest {
  title: string;
  detail: string;
  page: string;
  assignee_email: string;
}

export function getApplicationHead(identity: Identity, applicationId: string): Promise<ApplicationHead> {
  return request(identity, "GET", `/applications/${applicationId}/head`);
}

export function listRequests(identity: Identity, applicationId: string, all = false): Promise<{ requests: AppRequest[] }> {
  return request(identity, "GET", `/applications/${applicationId}/requests${all ? "?all=true" : ""}`);
}

export function raiseRequest(identity: Identity, applicationId: string, input: NewAppRequest): Promise<AppRequest> {
  return request(identity, "POST", `/applications/${applicationId}/requests`, { json: input });
}

export function moveRequest(
  identity: Identity,
  applicationId: string,
  requestId: string,
  status: RequestStatus,
  note: string,
): Promise<AppRequest> {
  return request(identity, "POST", `/applications/${applicationId}/requests/${requestId}/status`, { json: { status, note } });
}
