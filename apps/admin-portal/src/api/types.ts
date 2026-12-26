// Types mirror services/platform-api's actual JSON response shapes exactly
// (checked against the handler source, not assumed from docs) — including
// its two real inconsistencies, both left in place deliberately rather than
// silently normalized here, so a reader comparing this file to a raw
// network response isn't confused by a mismatch:
//
// 1. Most responses (applications, deployments, builds) use snake_case,
//    hand-written response DTOs with explicit `json` tags.
// 2. GET /departments and GET /supported-stacks return raw Go structs with
//    NO json tags, so Go's default (PascalCase) field names leak through —
//    see DepartmentRaw/SupportedStackRaw below and client.ts's normalizers.

export type LifecycleStatus =
  | "draft"
  | "validated"
  | "build"
  | "deploying"
  | "running"
  | "suspended"
  | "rolled_back"
  | "failed"
  | "archived"
  | "deleted";

export type DeploymentStatus =
  | "scanning"
  | "pending_approval"
  | "deploying"
  | "health_check"
  | "running"
  | "failed"
  | "rejected"
  | "superseded"
  | "suspended"
  | "archived";

export type BuildStatus = "queued" | "in_progress" | "succeeded" | "failed";

export interface Application {
  id: string;
  name: string;
  description: string;
  owning_department_id: string;
  created_by: string;
  lifecycle_status: LifecycleStatus;
  deployment_yaml_draft?: string;
  created_at: string;
  updated_at: string;
  validated_at?: string;
  // An administrator's suspension (DEC-030); only on GET /applications/{id}.
  hold?: { reason: string; held_by_email: string; held_at: string } | null;
}

// --- Ownership (Module E) ---

export type OwnershipRole = "primary" | "secondary" | "technical";

export interface ApplicationOwner {
  user_id: string;
  ownership_role: OwnershipRole;
  status: "active" | "revoked";
  assigned_at: string;
}

export type TransferStatus = "pending" | "accepted" | "expired";

export interface OwnershipTransfer {
  id: string;
  application_id: string;
  from_user_id: string;
  to_user_id: string;
  status: TransferStatus;
  initiated_at: string;
  expires_at: string;
  resolved_at?: string;
}

// --- Secrets (Module O) ---

// Metadata only. platform-api has no endpoint that returns a secret's
// value (FR-070), so there is deliberately no `value` field here for
// anything to ever populate.
export type SecretManagedBy = "employee" | "platform";

export interface SecretMetadata {
  name: string;
  managed_by: SecretManagedBy;
  version: number;
  updated_by: string | null;
  created_at: string;
  updated_at: string;
}

// What rotating a platform-generated secret returns (FR-068): the new
// version and whether running instances were restarted onto it — never the
// value.
export interface RotationResult {
  secret: SecretMetadata;
  restarted: boolean;
  note: string;
}

// One line an application's containers printed (Module S, FR-086/087). A
// value the platform injected is replaced with "[REDACTED:NAME]" before the
// line is stored, so no response here ever carries one. "instance" is the
// container it came from, which the line outlives.
export interface LogEntry {
  timestamp: string;
  service: string;
  stream: "stdout" | "stderr";
  message: string;
  deployment_id?: string;
  instance: string;
}

// next_cursor is set only when a page came back full: pass it back as
// `cursor` for the next, older page.
export interface LogPage {
  entries: LogEntry[];
  next_cursor: string | null;
}

export interface LogQueryParams {
  service?: string;
  contains?: string;
  limit?: number;
  cursor?: string;
}

// What the platform measured about an application (Module T, FR-090/091):
// CPU and memory read from its containers, and requests, errors and latency
// counted at the platform's own address for it. Nothing here is asked of the
// application itself.
export interface ResourcePoint {
  timestamp: string;
  service: string;
  instance: string;
  cpu_percent: number;
  memory_bytes: number;
  memory_limit_bytes: number;
}

export interface TrafficPoint {
  minute: string;
  service: string;
  environment: string;
  requests: number;
  errors: number;
  error_rate: number;
  latency_ms_mean: number;
  latency_ms_max: number;
}

export interface MetricsSummary {
  requests: number;
  errors: number;
  error_rate: number;
  latency_ms_mean: number;
  latency_ms_max: number;
  cpu_percent_latest: number;
  memory_bytes_latest: number;
}

export interface ServiceInstances {
  service: string;
  instances: number;
  scaled_to_zero: boolean;
}

export interface MetricsSnapshot {
  from: string;
  to: string;
  // Whether the platform's own sampling is keeping up, so an empty window
  // is never mistaken for a quiet application.
  collection: { collecting: boolean; last_sample_at: string | null; note: string };
  instances: ServiceInstances[];
  last_scale_event: { service: string; direction: string; reason: string; occurred_at: string } | null;
  resource: ResourcePoint[];
  traffic: TrafficPoint[];
  summary: MetricsSummary;
}

export interface MetricsQueryParams {
  service?: string;
  environment?: string;
  from?: string;
  to?: string;
}

export interface RunningContainer {
  container_id: string;
  host_port: number;
  url: string;
}

export interface ScanReport {
  image_ref: string;
  passed: boolean;
  critical_count: number;
  high_count: number;
  top_findings?: { severity: string; vulnerability_id: string; package: string; title: string }[];
}

export interface Deployment {
  id: string;
  application_id: string;
  build_id: string;
  environment: "dev" | "production";
  status: DeploymentStatus;
  scan_passed?: boolean;
  scan_critical_count?: number;
  scan_high_count?: number;
  scan_reports?: Record<string, ScanReport>;
  rejection_reason?: string;
  failure_reason?: string;
  containers?: Record<string, RunningContainer>;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface Build {
  id: string;
  application_id: string;
  status: BuildStatus;
  error_category?: "source" | "platform";
  error_detail?: string;
  image_refs?: Record<string, string>;
  started_at: string;
  completed_at?: string;
}

export interface ValidationCheck {
  name: string;
  status: "passed" | "failed" | "skipped";
  details?: string[];
}

export interface ValidationReport {
  valid: boolean;
  checks: ValidationCheck[];
}

export interface ScaleEvent {
  service_name: string;
  direction: "cold_start" | "scale_to_zero" | string;
  trigger_reason: string;
  occurred_at: string;
}

// --- Raw shapes for the two endpoints with no json tags (see module doc) ---

export interface DepartmentRaw {
  ID: string;
  Name: string;
  CostCenterCode: string;
  Status: string;
  CreatedAt: string;
}

export interface Department {
  id: string;
  name: string;
  cost_center_code: string;
  status: string;
}

export interface SupportedStackRaw {
  ID: string;
  Kind: "frontend" | "backend" | "database" | "cache";
  Name: string;
  Status: string;
}

export interface SupportedStack {
  id: string;
  kind: SupportedStackRaw["Kind"];
  name: string;
  status: string;
}

// --- Audit Log (Module W) ---

export type AuditOutcome = "success" | "failure";

export interface AuditEntry {
  id: string;
  seq: number;
  occurred_at: string;
  actor_user_id: string;
  action: string;
  resource_type: string;
  resource_id: string;
  outcome: AuditOutcome;
  detail: string;
  entry_hash: string;
}

export interface AuditQueryParams {
  actorUserId?: string;
  resourceType?: string;
  resourceId?: string;
  action?: string;
  from?: string; // RFC3339
  to?: string; // RFC3339
  limit?: number;
}

// --- Notifications (Module X) ---

export type NotificationCategory = "deployment_status" | "approval_request";

export interface Notification {
  id: string;
  category: NotificationCategory;
  title: string;
  detail: string;
  resource_type: string;
  resource_id: string;
  read_at: string | null;
  created_at: string;
}

// --- Reporting (Module AB) ---

export interface InventoryRow {
  application_id: string;
  name: string;
  department_id: string;
  department_name: string;
  lifecycle_status: LifecycleStatus;
  owner_user_ids: string[];
  runtimes: string[];
  environment: string;
}

export interface OutcomeCounts {
  succeeded: number;
  failed: number;
  rolled_back: number;
}

export interface DeploymentActivityReport {
  from: string;
  to: string;
  // Present only when the requested range starts before any data this
  // platform actually holds (FR-128's exception flow).
  available_from?: string;
  total: OutcomeCounts;
  by_environment: Record<string, OutcomeCounts>;
  by_department: Record<string, OutcomeCounts>;
}

// --- API error envelope ---

// --- Alerts (FR-092, DEC-028) ----------------------------------------------

export interface ActiveAlert {
  service: string;
  rule: "error_rate" | "latency" | "cpu" | "memory" | "host_disk";
  level: "warning" | "critical";
  value: number;
  message: string;
  started_at: string;
}

export interface AlertEvent {
  service: string;
  rule: string;
  level: string;
  kind: "fired" | "escalated" | "reminded" | "resolved";
  value: number;
  message: string;
  at: string;
}

export interface ApplicationAlerts {
  active: ActiveAlert[];
  recent: AlertEvent[];
  thresholds: Record<string, unknown>;
}

// --- Database backups (FR-064, DEC-025) ------------------------------------

export interface DatabaseBackup {
  id: string;
  kind: "full" | "differential";
  base_backup_id?: string;
  trigger: "scheduled" | "manual" | "pre_restore";
  status: "succeeded" | "failed";
  error?: string;
  stored_bytes: number;
  dump_bytes: number;
  taken_at: string;
}

export interface BackupOverview {
  policy: "weekly" | "none";
  schedule: { full_weekday: string; hour: number; timezone: string; retention: string };
  backups: DatabaseBackup[];
}

// --- Authentication -------------------------------------------------------

export interface AuthUser {
  id: string;
  email: string;
  full_name: string;
  department_id: string;
  // Signed in with a temporary password an administrator made (DEC-037):
  // nothing works until a new one is set.
  password_must_change?: boolean;
}

// User access control (GET /admin/access, DEC-038). "settings" comes from
// the platform's .env and can't be changed in the Portal.
export type AccessSource = "settings" | "portal";

export interface AccessAdmin {
  user_id?: string;
  email: string;
  full_name?: string;
  source: AccessSource;
  granted_by?: string;
  granted_at?: string;
}

export interface AccessKey {
  id?: string;
  user_id?: string;
  email: string;
  fingerprint: string;
  label?: string;
  source: AccessSource;
  added_by?: string;
  added_at?: string;
}

export interface AccessOverview {
  admins: AccessAdmin[];
  keys: AccessKey[];
  signed_approvals: boolean;
}

// One account as administrators see it (GET /admin/users, DEC-037).
export interface AccountSummary {
  id: string;
  email: string;
  full_name: string;
  department: string;
  status: string;
  has_password: boolean;
  password_must_change: boolean;
  password_set_at?: string;
  created_at: string;
  last_login_at?: string;
  is_admin: boolean;
  is_approver: boolean;
}

export interface AuthSession {
  token: string;
  expires_at: string;
  user: AuthUser;
}

export interface ApiKey {
  id: string;
  kind: "api_key" | "session";
  name: string;
  prefix: string;
  created_at: string;
  expires_at: string;
  last_used_at: string | null;
  revoked_at: string | null;
  active: boolean;
}

export interface PendingDevice {
  user_code: string;
  client_name: string;
  status: "pending" | "approved" | "denied" | "consumed";
  created_at: string;
  expires_at: string;
}

export interface ApiErrorBody {
  error: { code: string; message: string };
}

export class ApiError extends Error {
  code: string;
  status: number;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}
