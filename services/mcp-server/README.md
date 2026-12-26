# Company Deployment MCP Server

Python implementation of Module Y
([`../../docs/02_Functional_Requirements.md`](../../docs/02_Functional_Requirements.md))
per the full contract in
[`../../docs/07_MCP_Requirements.md`](../../docs/07_MCP_Requirements.md) —
the business-capability interface between Claude Code and the Company
Platform API ([`../platform-api/`](../platform-api/)).

Per that document's own Section 2 architecture: this server has **no
business logic of its own**. It authenticates as the single employee
identity its process is bound to, does no independent authorization beyond
that, translates each tool call into the corresponding Platform API HTTP
call(s), and relays the result inside the structured envelope Section 8
defines. Every real allow/deny decision is the Platform API's, re-derived
on every call — this server cannot short-circuit that.

## What's implemented

All 13 tools listed in Section 13 (the doc's prose says "12 business
tools" in a few places — Section 13 itself has subsections 13.1 through
13.13; this is a numbering inconsistency in the source document, not
something this server works around by dropping one):

| Tool | Section | Platform API call(s) | Notes |
|---|---|---|---|
| `get_platform_info` | 13.1 | `GET /supported-stacks` | Synthesizes the rest — see **Known gaps** |
| `get_supported_stacks` | 13.2 | `GET /supported-stacks` | `version_range` always `null` — not tracked by the catalog |
| `get_deployment_requirements` | 13.3 | `GET /applications/{id}` (optional), `GET /supported-stacks` | `deployment_yaml` shape is hand-encoded, not served as data anywhere — see **Known gaps** |
| `create_application` | 13.4 | `GET /departments`, `POST /applications`, `PUT .../deployment-yaml` | Resolves a department **name** to the UUID `POST /applications` needs |
| `validate_application` | 13.5 | `PUT .../deployment-yaml` (optional), `POST .../validate` | A failed validation is `status: success` with `passed: false` findings — not a transport error |
| `deploy_application` | 13.6 | `POST .../build` (if `project_path` or `source_archive_base64` given), `POST .../deploy` | Builds first when given source — see **How deploy_application closes the build gap**. With `project_path`, sends the folder's base build (`X-Base-Build`, DEC-040), records the new build in `.company-deploy/project.json`, refuses a folder with unresolved sync conflicts or of another application, and turns a `409 newer_version` / `coworker_building` into `CONFLICT` telling Claude to `sync_application` |
| `get_application_status` | 13.7 | `GET /applications/{id}`, `GET .../deployments/latest`, `GET .../secrets` | Includes the application's **secret names**, never values — 13.7's "secret references"; see **Why no MCP tool accepts a secret value** |
| `get_deployment_status` | 13.8 | `GET /deployments/{id}` | New Platform API endpoint added in this PR — see below |
| `get_application_logs` | 13.9 | `GET .../logs` | What the application's containers printed, newest first, with the secrets the platform injected already redacted (Module S). `time_range` (`15m`, `1h`, `7d`…) becomes `since`; `next_cursor` pages back. `level` is always `null` — levels aren't parsed — and a `severity` filter is reported in `note` as not applied rather than silently ignored. `NOT_FOUND` for an application the caller doesn't own |
| `get_application_metrics` | 13.10 | `GET .../metrics` | CPU and memory sampled from the container, plus requests, errors and latency counted at the platform's proxy (Module T). `metric_types` selects which series come back, and an unknown one is refused rather than ignored. Carries the platform's own `collecting` flag, so an empty window is never passed off as a quiet application. `NOT_FOUND` for an application the caller doesn't own |
| `rollback_application` | 13.11 | `GET .../deployments` (for `target_version="previous"`), `POST .../rollback` | |
| `restart_application` | 13.12 | `POST .../restart` | |
| `delete_application` | 13.13 | `GET /applications/{id}`, `POST .../archive` (if `running`), `POST .../delete` | Orchestrates two Platform API calls behind one tool — see below |

Plus thirteen tools **beyond** Section 13's original catalog — Modules W
(Audit Log), X (Notification), AB (Reporting) and E's ownership
management all shipped after that catalog was written, so the doc has no
section number for them:

| Tool | Platform API call | Notes |
|---|---|---|
| `query_audit_log` | `GET /audit-log` | Same server-side scoping as the Admin Portal's Audit Log page — entries the caller performed themselves, or that concern an application they own |
| `list_notifications` | `GET /notifications` | The caller's own deployment-status/approval-request inbox — see `platform-api/README.md`'s "How Notifications work" |
| `mark_notification_read` | `POST /notifications/{id}/read` | |
| `get_application_inventory` | `GET /reports/application-inventory` | **The only tool that can enumerate an employee's applications at all** — see below |
| `get_deployment_activity` | `GET /reports/deployment-activity` | Succeeded/failed/rolled-back totals over a range, by environment and department |
| `list_application_owners` | `GET /applications/{id}/owners` | |
| `grant_application_access` | `POST /applications/{id}/owners` | `access_level` is `co_owner` or `contributor`; anything else (including `primary`) is rejected before the platform is called |
| `revoke_application_access` | `DELETE /applications/{id}/owners/{userId}` | |
| `sync_application` | `GET /applications/{id}/head`, then `/checkout?build=` twice | DEC-040. Brings co-workers' newer version into a folder: three-way merge per file of the service folders (taken / kept / merged when different lines; a conflict otherwise, the other version under `.company-deploy/conflicts/`, and deploys from the folder refused until `conflicts_resolved=true`). Line endings don't count. Verified: `scripts/verify_coworking.py` |
| `get_requests` | `GET /requests/waiting` or `GET /applications/{id}/requests` | DEC-040. Requests between co-workers; with no application, what waits for this employee |
| `raise_request` | `POST /applications/{id}/requests` | For one co-worker (`assignee_email`) or anyone |
| `update_request` | `POST /applications/{id}/requests/{requestId}/status` | `in_progress`, `done` / `dismissed` (a note required), `open` |
| `checkout_application` | `GET /applications/{id}/checkout` | DEC-039. Only the application's owners, co-owners and contributors (the platform checks; administrators and approvers are refused too). Unpacks the newest successful build (application or dev copy), or `build_id`'s, into a **new, empty** folder: checks the SHA-256 first, refuses absolute paths, `..`, links and special files and anything over 500 MB before writing a byte. Verified: `scripts/verify_checkout.py` |

And six **development governance** tools (DEC-029): the company standard
from the moment an application is started. Every rule is the Platform
API's; these let a project meet it while it's being written rather than
at the build. See `platform-api/README.md`'s "How development governance
works".

| Tool | Platform API call(s) | Notes |
|---|---|---|
| `get_standards` | `GET /standards` | The allowed stacks (active ones only), the rules, the libraries the company doesn't allow |
| `start_project` | `GET /standards`, `GET /departments`, `POST /applications`, `PUT .../deployment-yaml`, `PUT .../profile` | Registers with the standard `deployment.yaml` and records the profile. Refuses a stack the standard doesn't allow before registering anything. With `application_id`, records only the profile of an existing application. If the profile fails after registering, the error names the `application_id` to retry with |
| `scaffold_project` | `GET /applications/{id}`, then as `deploy_application` to dev | Copies the templates for the saved stack from `COMPANY_DEPLOY_TEMPLATES` or `~/.claude/skills/company-deployment/templates` (where the installer puts them), writes `deployment.yaml`, `REVIEW.md` and `STANDARD.md`. Only into a new or empty folder |
| `check_project` | `POST .../standards-check`, `GET /policy`, `GET .../exceptions` | Packs the project like `deploy_application` and runs the build's dependency check without building; also the profile, `REVIEW.md` (missing, or still the template) and pending exceptions. `passed` is false only on an `error` finding |
| `request_exception` | `POST .../exceptions` | `dependency` (`<ecosystem>:<package>`), `stack` or `other`; an administrator decides |
| `list_exceptions` | `GET .../exceptions` | |
| `run_tests` | `GET /applications/{id}`, `POST .../test-runs` | The platform runs every service's tests on the packed project (DEC-029 part 2); see `platform-api/README.md`'s "How tests run on the platform". Waits up to 900 s, since a run takes as long as its tests |

| `record_test_data` | `POST .../dev/test-data` | DEC-029 part 3: Claude's record of test data it put in the dev copy itself; see `platform-api/README.md`'s "How dev copies work" |
| `reset_dev` | `DELETE .../dev` | Removes the dev copy, its code and data |

Like a PaaS, the platform is where an employee sees their application:
`scaffold_project` deploys the new project to dev straight away
(`deploy=True`) and returns its `url`, and a dev deployment after each
change is fast (`run_tests` defaults to off for dev, on for production;
the build still compiles everything). The results' `tell_the_employee`
says to give the link at once and to mention production once, not push it.

`deploy_application` to `dev` goes to the application's dev copy (`POST .../dev`: its own application, database and address, no approval, so no REVIEW.md needed). To `production`, if there is a dev copy and production has never run, it stops until Claude asks the employee about the dev data and passes `dev_data` (`copy` or `leave`); `copy` becomes `copy_dev_data` on the deploy request.

`deploy_application` with source now runs the tests on the platform first
(`run_tests=True` by default), on exactly the bytes it then builds, and
builds nothing if they don't pass; the deployment carries the platform's
report (`test_run_id`). `test_run_id` can also be given, from an earlier
`run_tests` of the same files; the platform refuses it for a build of
different source. A `test_report` given as well is added after the
platform's report, marked as the requester's.

#### `get_application_inventory` closes a gap older than Module AB

Section 13's entire catalog is single-application: `get_application_status`
takes one `application_id`, `get_deployment_status` one `deployment_id`,
and so on. Nothing in it could answer **"which applications do I have?"** —
an agent had no way to enumerate an employee's applications without being
handed the ids first, which in practice meant asking the employee to go
look them up in the Admin Portal. Module AB's inventory report happens to
be exactly that list, so exposing it makes this the natural first call in
most conversations rather than merely a reporting nicety.

#### Why FR-016 (ownership transfer) is deliberately NOT exposed

Granting or revoking co-owner access is reversible, scoped to a single
application, and is ordinary team-membership housekeeping an employee
would reasonably ask an agent to do for them. **Accepting an ownership
transfer is categorically different**: it makes a specific person
*accountable* for an application — FR-016's own business rule calls it "a
pure accountability change" — and that is a decision a human should take
in their own name through the Admin Portal, not one an agent should take
on their behalf. Initiating a transfer is left out for the same reason: an
agent nominating someone commits that person to a decision they then have
to field. This is the same discipline Section 13.13 applies to deletion
via its explicit-confirmation rule, pointed at accountability instead of
destruction.

#### Why no MCP tool accepts a secret value

The agent gets exactly one view of an application's secrets (Module O):
their **names**, in `get_application_status`'s `secrets` field — what
Section 13.7's "secret references" anticipates, and what an agent needs to
tell an employee which ones to set before a deploy. It never gets a value,
and there is deliberately no tool that accepts one.
`docs/11_Security_Requirements.md` SEC-SECRET-3 says a secret value must
never transit "the Company Deployment MCP, the Claude Code agent process,
or any conversational/agent transcript", and limits the agent to declaring
*that* a secret is needed and *which* name to use. A
`set_application_secret` tool would put the value in exactly those places:
the tool call's arguments, the transcript, and this server's own
structured audit stream. `company-deployment-skill/SKILL.md` instead tells
the agent to name the secret and have the employee set its value in the
Admin Portal.

Two details in how the names are relayed. They pass through an explicit
allowlist of fields (`name`, `managed_by`, `version`, `updated_at`), so a
value could not ride along even if the Platform API one day returned one.
And for a caller who can't see them, they come back as `secrets: null`
with a `secrets_note` — never `[]`, which would tell the agent there are
none.

Verified over the real stdio protocol by `scripts/e2e_verify.py`: no
tool's input schema has a parameter that could carry a secret (`secret`,
`password`, `token`, `value`); a secret the employee set on the platform
directly shows up in `get_application_status` by name while its value
appears nowhere in the MCP response; a second MCP session, signed in as
an employee who isn't an owner, gets `secrets: null` with the note; and
once the application is deleted, its status lists no secrets at all.

#### `get_application_logs` and the no-secrets-in-the-transcript rule

Logs are the one place a secret value could still reach an agent's
transcript: an application that prints its own `API_KEY` or
`DATABASE_URL`. Module S closes that where lines are collected, not
here — every value the platform injected into a container is replaced
with `[REDACTED:NAME]` before the line is stored, so neither the Platform
API nor this tool ever has the value to return
(`services/platform-api/scripts/verify_module_s.py` checks it against a
real container that prints its secrets on purpose). Anything else an
application prints comes back as written.

### Two small Platform API additions this PR needed

Building the MCP layer surfaced two real, small gaps in the Business API
that had nothing to do with MCP-specific design — they were just never
needed until something (this server) actually had to call them:

1. **`GET /departments`** — `create_application`'s spec (13.4) takes a
   department *name*, but `POST /applications` needs a department *UUID*,
   and there was no way to resolve one to the other outside direct
   database access. `platform-api/README.md`'s own "Running locally"
   section already flagged this exact gap ("extend this flow with a
   `GET /departments` endpoint in a future state") — this is that future
   state.
2. **`GET /deployments/{deploymentId}`** — `get_deployment_status` (13.8)
   polls by `deployment_id`, not `application_id`, but the Platform API
   only had `GET /applications/{id}/deployments/latest`. Added the
   deployment-id-keyed lookup its `DeploymentService.GetByID` already
   supported internally but never exposed over HTTP.

A third, smaller fix: `deploymentResponse` (Go) never included
`updated_at` at all — found for real when `get_deployment_status` and
`restart_application` both came back with `updated_at`/`restarted_at`
always `null` during manual verification, even though the underlying
`deployments.updated_at` column was being written correctly (e.g. by
Restart, which bumps it without changing `completed_at`). Fixed by adding
the field to the response DTO.

### Administrators' concerns (DEC-034)

`get_admin_concerns(application_id, include_closed=False)`,
`acknowledge_admin_concern(application_id, concern_id)` and
`mark_admin_concern_fixed(application_id, concern_id, note)` call
`/applications/{id}/concerns…` (`tools/concerns.py`).

- **What `get_admin_concerns` returns:** the concerns, a summary (active,
  blocking, unacknowledged), `production_blocked`, and `how_to_use`, which
  tells the AI what to do with each severity. The skill says to call it
  once per session on an application.
- **Error mapping:**
  - `blocked_by_admin_concern`, a production deploy refused for a blocking
    concern, maps to `POLICY_VIOLATION`;
  - `invalid_concern_transition` maps to `VALIDATION_ERROR`.

### Scheduled runs (DEC-036)

`get_schedules(application_id)` and `run_schedule(application_id, name)`
call `GET /applications/{id}/schedules` and
`POST /applications/{id}/schedules/{name}/run` (`tools/schedules.py`).

- **What `get_schedules` returns:**
  - the running deployment's schedules, with `next_run_at` in production;
  - `on_the_clock`;
  - the latest 30 runs.

  When nothing runs on the clock, a `note` says why: no running
  deployment, no schedules declared, or a dev copy (runs only on request).
- **`run_schedule`** returns the run at once, still `running`. The AI
  calls `get_schedules` for the outcome.
- **Error mapping:**
  - `schedule_running` (a run of it is still going) maps to `CONFLICT`;
  - `not_running` (no running deployment) maps to `VALIDATION_ERROR`;
  - `schedule_not_found` maps to `NOT_FOUND`.

## How it works

- **`config.py`** — env-var-only configuration, fail-fast at startup:
  where the Platform API is. Not who the server acts for — that's the
  machine's API key (see **Signing a machine in** below).
- **`credentials.py`, `login_flow.py`, `tools/auth.py`, `cli.py`** — the
  machine's API key, how it's fetched (a device authorization the
  employee approves in the Admin Portal), the `login` / `complete_login`
  / `whoami` / `logout` tools, and the `company-deploy` command line.
- **`platform_client.py`** — the only thing that talks HTTP to the
  Platform API. Sends the machine's API key as `Authorization: Bearer`,
  read from the credentials file on every call; with no key it doesn't
  send the request at all and tells the agent to call `login`. Translates every Platform API
  `{"error": {"code": ..., "message": ...}}` response into a `ToolError`
  carrying one of Section 8's fixed `ErrorCode`s, using the HTTP status as
  the primary signal and a handful of Platform API `code` strings as
  overrides where the status alone isn't precise enough (e.g. a `409` for
  "wrong lifecycle state" maps to `VALIDATION_ERROR`, not `CONFLICT` —
  Section 8 reserves `CONFLICT` specifically for idempotency-key reuse,
  duplicate in-flight operations, and name collisions).
- **`envelope.py`** — the exact `{status, data, error, request_id,
  server_time}` shape from Section 8, plus the fixed `ErrorCode` enum and
  the `ToolError` exception every tool implementation raises on failure —
  caught once, centrally, in `server.py`, not scattered per-tool.
- **`idempotency.py`**, **`audit.py`** — both explicitly best-effort
  stand-ins for infrastructure that doesn't exist yet. See **Known gaps**.
- **`tools/`** — one pure, independently-testable async function per tool
  (or logical group), taking a `PlatformClient` explicitly rather than a
  module-level global — this is what lets the unit tests inject a fake
  client with no network involved, the same fake-over-mock pattern
  `platform-api`'s Go tests use.
- **`server.py`** — wires everything into an `MCPServer` (the `mcp` SDK's
  current API — v2.x renamed `FastMCP` to `MCPServer`; this targets that
  current API, not the deprecated name). Every `@mcp.tool()`-decorated
  function has an explicit, typed signature matching each tool's real
  input shape (needed for correct JSON-schema generation and protocol-level
  discovery — see Section 5), and delegates to the pure function in
  `tools/`. A single `_run_tool` helper catches `ToolError`, builds the
  audit event, and converts to the envelope — shared across all 13
  registrations rather than duplicated in each.

### How `create_application` and `delete_application` orchestrate multiple calls

Two tools intentionally call the Platform API more than once, because
Section 13's tool boundary is coarser than the Business API's:

- `create_application` (13.4) takes `deployment_yaml` content in the same
  call that registers the application — the Platform API only supports
  that as two separate calls (`POST /applications` then
  `PUT .../deployment-yaml`), so this tool makes both.
- `delete_application` (13.13) is framed as one action "moving it through
  Archived -> Deleted" — the Platform API keeps Archive and Delete as
  separate, independently-preconditioned lifecycle operations
  (`platform-api`'s Module K). This tool calls `GET /applications/{id}`
  first to check the current state, calls `archive_application` only if
  the application is currently `running` (Delete already accepts
  `suspended` directly — archiving an already-suspended app would be a
  needless extra round trip — and, for an application that never went
  live, `draft`/`validated`/`build`/`failed` too; the Platform API still
  refuses with `CONFLICT` if a previous version is actually serving), then
  calls `delete_application`. It also
  checks the caller's `confirmation` string against the application's
  actual name **before** calling the Platform API at all — Section
  13.13's "explicit confirmation... a single ambiguous instruction must
  never trigger deletion" — as a real check in addition to, not instead
  of, the Platform API's own `confirm: true` boolean.

### How `deploy_application` closes the build gap

Section 13.6 frames deployment as triggering "Build -> Image Scan ->
Deploy -> Health Check -> Traffic Activation" as one pipeline, but this
Platform API kept Build as a separate step requiring a source-archive
upload — and uploading source wasn't (and still isn't) a field in 13.6's
declared input shape, nor one of the 13 tools on its own. Rather than add
a 14th tool (Section 1 is explicit that a capability not expressible as
one of the fixed tool set is out of scope for the MCP, not a gap to fill
with a lower-level tool), `deploy_application` gained an **optional**
`source_archive_base64` parameter: a base64-encoded `tar.gz`, same
top-level-directory-per-service convention `platform-api`'s direct
`POST /applications/{id}/build` endpoint already uses. When given, this
tool calls `trigger_build` first and only proceeds to deploy if it
succeeded; a `source`-category build failure (compiler/dependency error)
comes back as `VALIDATION_ERROR` with the actual build output, a
`platform`-category one as `INTERNAL_ERROR` — mirroring FR-038's
source-vs-platform distinction rather than collapsing both into one
generic failure.

**`project_path` is now the normal way to pass source**
(`source_packer.py`). Base64 meant the agent generating a multi-megabyte
string through its own context on every deploy. The server runs on the
same machine as Claude Code, so it packs the folder itself, in five steps:
1. reads the service names from the application's saved
   `deployment.yaml`;
2. packs only those sub-folders;
3. skips dependencies, build output, `.git` and symlinks;
4. **leaves out local secret files** (`.env`, `.env.*` except
   `.env.example`, keys, certificates) and names them in
   `data.source_note`, so the employee can set them as secrets instead;
5. strips local ownership from the archive and enforces the platform's
   50 MiB limit before uploading.

`source_archive_base64` remains for a caller with no access to the
folder.

**`test_report`** (`DEC-017`): for a deployment that needs approval
(production), the agent passes the tests it ran and their results. The
approving administrator reads them in `company-deploy approve` before
signing, and their hash is part of the signature. The same CLI gained
`approver keygen`, `approvals` and `approve` (`approver.py`).

This is a different situation from `query_audit_log`/`list_notifications`/
`mark_notification_read` above, worth distinguishing rather than reading
as an inconsistent application of Section 1's "don't add a tool for a gap
in an existing one" principle: `trigger_build` wasn't added as a
standalone tool because a source-upload *parameter* fits inside
`deploy_application`'s existing shape. Modules W/X are different in kind —
they're whole business capabilities (query an audit trail, check pending
notifications) that didn't exist in *any* form when Section 13 was
written, not a missing parameter on an existing tool. Section 1's actual
principle ("expose only high-level business capabilities") argues *for*
giving them their own tools, not against it.

This also required a real Platform API change:
`build_service.go`'s `TriggerBuild` used to only accept a `Validated`
application (the first-ever build). It now accepts `Running`/`Failed`
too — a *rebuild* of new source for an application that's already live —
mirroring how `InitiateDeploy` already allows redeploying while `Running`.
Without that change, this parameter would only ever work for an
application's very first deploy; every subsequent `deploy_application`
call with new source on an already-`running` application would still hit
the same wall. Verified for real (see below): a v1 built-and-deployed via
one `deploy_application` call, then a v2 with different source deployed
via a *second* `deploy_application` call on the same, already-`running`
application — genuinely rebuilding and redeploying, not a workaround.

**A real concurrency/robustness bug found and fixed alongside this
change**, in `platform-api` (see its own README for the full account):
the failure-cleanup write for a failed build used the same
request-scoped context as the build attempt itself, so a client
disconnect/timeout during a genuinely slow (not hung) build could leave
the build stuck `in_progress` and the application stuck at
`lifecycle_status = 'build'` — a status nothing accepts as a valid
starting point, permanently unrecoverable through the API. Confirmed for
real during this server's own manual verification: an early attempt at
the v2-rebuild check above tripped a client-side timeout and produced
exactly that stuck state. Fixed on the `platform-api` side, and this
server's own default `PLATFORM_API_TIMEOUT_SECONDS` was raised from 30s
to 120s to match how long a real `docker build` can legitimately take
under load, rather than disconnecting prematurely on a merely-slow
operation in the first place.

## Known gaps (documented, not hidden)

Several of these mirror gaps already documented in
[`../platform-api/README.md`](../platform-api/README.md) — RBAC, audit
logging, and monitoring don't exist on the Go side either, so nothing here
can paper over them.

- **A per-machine key, not a per-call token** (`DEC-003`, revised
  2026-10-23). Section 3 wants a short-lived, per-call, revocable,
  IdP-backed token. What exists is an API key per machine: revocable,
  expiring (30 days by default), attributable to the employee who
  approved it, but valid for every call until then, and not IdP-backed
  (`DEC-001`). The key sits in a file on the machine, readable by the
  user who owns it; anything running as that user can use it.
- **No real RBAC beyond ownership, permanently** (Section 4, Section 6's
  permission matrix). There is no IT/Platform/Security Administrator or
  Management/Auditor role anywhere in this platform, by decision
  (`DEC-002`, Decided 2026-09-11) — every tool call is authorized exactly
  the way `platform-api`'s console path is: ownership only, via
  `ApplicationOwner` rows. Section 6's matrix rows for elevated roles are
  not enforceable, and none are planned.
- **Idempotency is best-effort and non-durable** (`idempotency.py`). An
  in-process dict with a TTL, scoped to this one server instance's
  lifetime — protects the single most common agentic-retry scenario (a
  network hiccup right after a call already reached the Platform API, from
  the SAME process) but nothing survives a restart or helps across
  multiple server replicas. Section 10 wants the Platform API itself
  storing the key against the operation; the Platform API has no
  idempotency-key concept on any mutating endpoint today.
- **Audit logging is a structured stdout stream, not Module W**
  (`audit.py`). Covers every field Section 7 lists as a minimum, but has
  none of the append-only, tamper-resistant, centrally-queryable
  guarantees a real audit store provides — it's exactly as durable as
  whatever captures this process's stderr.
- **No real async job/poll pattern** (Section 9). `deploy_application`,
  `rollback_application`, and `restart_application` call synchronous
  Platform API endpoints that already run their entire pipeline within the
  request (see `platform-api/README.md`'s own "no background job/worker
  model" gap) — so the "immediate ack, poll separately" shape Section 9
  wants doesn't reflect reality yet. Every response says so explicitly in
  its `note` field rather than pretending otherwise.
  `get_deployment_status` still works correctly afterward regardless —
  the deployment record is queryable no matter how it got there.
- **`get_platform_info`'s `platform_version`/`policy_version` are not
  real version identifiers** — the Platform API doesn't expose its own
  build/release version anywhere, and there's no Module M policy-versioning
  system. Both fields say so in their own value rather than fabricating a
  plausible-looking version string. `supported_stack_version_ref` and
  `stack_list_version`, by contrast, ARE real: a content hash of the
  current catalog, so drift detection (Section 5) genuinely works.
- **`get_deployment_requirements`'s `deployment_yaml` shape is
  hand-encoded** in `tools/discovery.py`, mirroring
  `internal/service/validation_service.go`'s actual enforcement as of this
  writing — there's no Platform API endpoint that serves this as data. If
  the validation engine's rules change, this description can silently
  drift out of sync until someone updates it here too.
- **Production approval (Section 12) has no independent-approver
  guarantee** — same basis as `platform-api`'s `DecideApproval`: the
  approver isn't required to be a different person than the requester,
  which would need the RBAC that `DEC-002` decides this platform will not
  have.
- **`get_application_status` answers for any signed-in employee, not just
  owners.** Section 13.7 limits it to owners and contributors, but the
  Platform API endpoints it reads (`GET /applications/{id}`,
  `.../deployments/latest`) aren't owner-gated — the same catalog-wide
  visibility the Admin Portal has. Only the secret names are owner-only,
  which is why a non-owner gets `secrets: null` rather than an error. This
  specific endpoint not being owner-gated is a genuine, still-open
  implementation gap — unlike the broader question of RBAC-tiered
  visibility, which `DEC-001`/`DEC-002` already settled (no
  administrator-tier visibility is coming); this is only about whether
  `get_application_status` should use the same ownership check other
  endpoints already have.
- **No transport beyond stdio.** Section 2's "exact transport binding...
  is an implementation decision" is left as stdio only (the most common
  local Claude Code integration) — `mcp.run(transport="stdio")` in
  `server.py`. Remote HTTP/SSE transport, and the hosting-topology
  decision that goes with it, is future work, not designed against here.

## Signing a machine in (DEC-001/DEC-003, revised 2026-10-23)

Every tool except the four sign-in tools is refused until the machine has
an API key. There are two ways to get one, and both write the same file,
`~/.company-deploy/credentials.json` (or `COMPANY_DEPLOY_CREDENTIALS`):

**From Claude Code.**
1. Claude calls `login`, which returns a code such as `BCDF-GHJK` and a
   link to the Admin Portal's `/device` page.
2. The employee opens the link, signs in with **their own** password,
   checks the code matches and approves it.
3. Claude calls `complete_login`, which waits for the approval (up to
   `wait_seconds`) and stores the key.

`whoami` reports who the machine acts as. `logout` revokes the key on the
platform and deletes the file.

**From a terminal.**

```
company-deploy login --url http://platform-host:8090
company-deploy whoami
company-deploy logout
```

The key itself is never shown — not by any tool, not by the CLI, not in
the Portal. No tool takes or returns it, so it never enters an agent's
transcript; `scripts/e2e_verify.py` checks exactly that. The key is
named after the machine (hostname and user), and the employee can revoke
it from the Portal's **Access keys** page at any time. It can't manage
keys or approve devices itself — those need the employee's own Portal
session — so an agent can't extend its own access.

The file is written owner-only (`0600` in a `0700` directory). On Windows
those bits only mark it read-write, and the protection is the user
profile's own ACL. A key issued by one platform address isn't sent to
another: change `PLATFORM_API_BASE_URL` and the machine signs in again.

## HTTPS and the company CA (DEC-031)

The platform's HTTPS certificate is signed by the company's own CA, which
no public trust store knows.
- **Trust.** `tls.py` trusts it as well as the public authorities (certifi)
  for every request to the platform. It is the file
  `~/.company-deploy/company-platform-ca.crt`, or `COMPANY_PLATFORM_CA`.
  The installers put it there.
- **Redirects.** A redirect from the platform isn't followed, because the
  request carries the machine's key. It is reported as "the Platform API
  moved: run the installer again".
- **A key moves to HTTPS.** A key issued for `http://host/api` is sent to
  `https://host/api`: the same host and path, whatever the ports. It is
  never sent the other way. So a machine stays signed in when HTTP is
  closed.
- **Updates come over HTTP.** The installers record where they were
  downloaded from (`COMPANY_DOWNLOADS_URL`). The update command uses that
  address over HTTP, since PowerShell and curl may not trust the company CA.
- **`whoami` asks for an update first,** before calling the platform: an
  outdated machine's address may have moved.

**Verified.** `scripts/verify_https_only.py` was run against the local
gateway with HTTP closed (`GATEWAY_HTTP_MODE=redirect`), on Windows, in
throwaway user profiles. All 21 checks passed:
- **HTTP closed.**
  - Every HTTP address redirected to HTTPS.
  - The CA and the installers were served over HTTP.
  - An installer fetched over HTTP pointed the MCP at HTTPS and downloaded
    over HTTP.
- **A new machine.**
  - The installer, fetched over HTTP, installed the CA.
  - Its MCP server signed in through a real device approval, over real
    stdio and HTTPS, and a tool worked.
- **A machine from before.** It was on an older release, registered with
  the HTTP address and signed in there.
  - `whoami` asked for the update.
  - A tool was refused with `UPDATE_REQUIRED`.
  - The update command, run as given over HTTP, moved it to HTTPS.
  - Restarted, it was still signed in as the same employee, and its tools
    worked.

Found while verifying: the gateway's `__DOWNLOADS_URL__` substitution also
replaced the installers' own check for the unsubstituted marker, so every
installer took its fallback, HTTPS downloads, which Windows didn't trust.
The check now splits the marker.

**Not verified.**
- `install.sh` with HTTP closed (macOS/Linux); only its syntax was checked.
- A machine still running the code from before this change. Its `whoami`
  fails on the redirect, and its tools ask for the update. The test wound
  a current install back to an older release number instead.

## Keeping a machine up to date

The platform owner asked (2026-10-26) that a machine check its MCP server and
skill against the platform before any work, and that Claude update an older
machine first and then carry on.

**How it works.**
- **One release for both.** The gateway image computes it when it is built:
  the first 12 hex digits of a SHA-256 over `mcp-server/src`,
  `mcp-server/pyproject.toml` and `company-deployment-skill/` (paths and
  contents, line endings normalised). It is written into the wheel
  (`mcp_server/_release.py`), the skill (`VERSION`) and
  `/downloads/version.json` (`{"client_version": ...}`, served `no-store`).
  Any change to the server or the skill, docs and templates included, is a
  new release.
- **The check** (`release.py`). Before every tool except `whoami`, `login`,
  `complete_login` and `logout`, the server compares its own release and the
  installed skill's (`~/.claude/skills/company-deployment/VERSION`) with the
  platform's. If either differs, the tool is not run and the answer is
  `UPDATE_REQUIRED`. Its message gives the one command that updates the
  machine: the installer, with `-SkipLogin` / `--skip-login`, so the sign-in
  is kept. A current answer is trusted for five minutes; a refusal asks
  again on every call.
- **`whoami`** reports `client_release`, `skill_release`, `latest_release`
  and `update_required`. If an update is needed, its `next_step` is the
  update. `get_platform_info` reports the same fields.
- **After the update**, the running server is still the old code. It sees
  the new release on disk and asks only for a restart of Claude Code
  (`claude --continue` keeps the conversation). The skill and the server's
  instructions tell Claude to run the command, ask for the restart, then
  carry on with what the employee asked for.
- **Not checked:**
  - a source checkout (no `_release.py`: an editable install, the verify
    scripts);
  - an API reached directly rather than through the gateway's `/api`;
  - a platform that publishes no `version.json`, or can't be reached. The
    platform calls that follow report the problem.

**Known gaps.**
- A machine installed before this change has no check. Each one needs the
  installer run once by hand.
- The update needs a restart of Claude Code. The server can't reload
  itself.
- Any difference refuses, even a change that only touched the skill's docs.
  There is no notion of a compatible older release.
- While a machine is outdated, read-only tools are refused too.

**Verified.** `scripts/verify_client_update.py` was run against the local
gateway (rebuilt with this change) on Windows. In a throwaway user profile:
- `install.ps1` installed a server and skill that carry the gateway's release.
- Both were wound back to an older release.
- Over real stdio, `whoami` reported the update and `get_supported_stacks`
  was refused with `UPDATE_REQUIRED`.
- The command from that message, run exactly as given while the old server
  was still running, updated both. The pip reinstall under a running
  server worked on Windows.
- The still-running server then asked only for a restart.
- A restarted server was current and let tools through (`UNAUTHORIZED`, as
  the throwaway machine is not signed in).
- The installer registered the server in the throwaway profile only. The
  real `~/.claude.json` was unchanged.

`install.sh` with `--skip-login` was not run for this change; macOS/Linux
are covered only by the unit tests (`tests/test_release.py`).

## Running locally

```
cd services/mcp-server
python -m venv .venv
source .venv/Scripts/activate   # or .venv/bin/activate on Linux/macOS
pip install -e ".[dev]"
cp .env.example .env            # then edit PLATFORM_API_BASE_URL
```

Start the Platform API first (from the repo root — see
[`../platform-api/README.md`](../platform-api/README.md)'s "Running
locally"):

```
cp .env.example .env   # repo root
docker compose up --build
```

Then, with `services/mcp-server/.env` sourced into the environment:

```
python -m mcp_server.server
```

This is what a real MCP client (Claude Code, or `scripts/e2e_verify.py`
below) spawns as a subprocess over stdio — running it directly like this
will just sit waiting for stdio protocol frames, which is expected.

## Running tests

```
cd services/mcp-server
pip install -e ".[dev]"
pytest
```

All unit tests (`tests/test_*.py`) use `tests/fakes.py`'s
`FakePlatformClient` — an in-memory fake mirroring `platform-api`'s own
`fakeXRepo` pattern, no network or Docker involved. `test_platform_client.py`
specifically tests the HTTP-error-to-`ErrorCode` mapping logic using
`httpx.MockTransport`, also without a real server.

### Real end-to-end verification

`scripts/verify_client_update.py` covers the client release check; results
in "Keeping a machine up to date" above. Set `PLATFORM_GATEWAY_URL` to the
gateway (not the API's own port).

`scripts/verify_dev_copies.py` covers dev copies and their data; results in
`platform-api/README.md`'s "How dev copies work".

`scripts/verify_test_runs.py` covers `run_tests` and the tested deploy the
same way; results in `platform-api/README.md`'s "How tests run on the
platform".

`scripts/verify_admin_concerns.py` covers `get_admin_concerns`,
`acknowledge_admin_concern` and `mark_admin_concern_fixed` (DEC-034) the
same way. What it checks and the results are in `platform-api/README.md`'s
"How an administrator's concerns work".

`scripts/verify_schedules.py` covers `get_schedules` and `run_schedule`
(DEC-036) the same way, with a real application built from the Go
template, and waits for a real run on the clock. What it checks and the
results are in `platform-api/README.md`'s "How scheduled runs work".

`scripts/verify_governance.py` covers the governance tools the same way,
through real stdio against a real stack; what it checks and the results
are in `platform-api/README.md`'s "How development governance works".

`scripts/e2e_verify.py` is **not** part of the pytest suite — it spawns
the actual server as a subprocess (exactly how Claude Code would) and
drives it through a full workflow via a real `mcp` protocol client
session, against a REAL running Platform API:

```
# from repo root: docker compose up -d --build (with .env present)
cd services/mcp-server
python scripts/e2e_verify.py
```

It registers its application under a fresh name each run
(`mcptest<random>`): a deleted application keeps its name, so the
original fixed `mcptest` made the script single-use against any one
database — found when re-running it for Module O.

This is what was actually run to verify this server for real, not just
unit-tested against fakes. What it covers, in order, all through the real
MCP stdio protocol (not calling Python functions directly):

1. Confirms all 34 tools (13 from Section 13, the eight later-module
   tools for Modules W/X/AB/E, the four sign-in tools, the six
   governance tools, `run_tests`, `record_test_data` and `reset_dev`) are discovered via protocol-level `list_tools()`. Then signs in for real: a fresh
   machine is refused every platform tool, `login` returns a code, the
   employee approves it with their own session, `complete_login` stores
   the key, and the key appears nowhere in anything the agent saw.
2. `get_platform_info`, `get_supported_stacks`, `get_deployment_requirements`
   — real reads against the real catalog.
3. (Removed 2026-10-24: it checked that an unknown department was
   refused, which stopped being true when departments became open-ended;
   an unknown one is created now, covered by the unit tests.)
4. (Since dev copies, a dev deployment goes to `<name>-dev`, and the checks
   from there on are of that copy; the original is deleted at the end.)
   `create_application` (real), then `get_standards` and `start_project`
   with the new `application_id` (a build needs a profile), then
   `validate_application` (real, `passed: true`) for a real Go "hello
   world" service.
5. `deploy_application` with `source_archive_base64` set to a real Go
   "hello world" service — builds **and** deploys v1 in one MCP call,
   confirmed `running`, confirmed `get_application_status` reports a live
   URL whose actual HTTP response is v1's text (not just a status field),
   confirmed `get_deployment_status` reports `COMPLETED` with a real
   `updated_at` (previously always `null` — see **How
   `deploy_application` closes the build gap**).
6. `restart_application` — confirmed `COMPLETED` with a real
   `restarted_at` (same previously-`null` bug, same fix).
7. `get_application_logs` — confirmed it returns the line the deployed
   application actually printed on startup, collected from its container
   by Module S. `get_application_metrics` — confirmed it returns Module
   T's real series for that application, including the requests this run
   itself made through the proxy, and confirmed an unsupported
   `metric_types` value is refused rather than silently ignored.
8. `deploy_application` again, different source, **same already-`running`
   application** — a genuine rebuild-and-redeploy of v2, confirmed the
   live URL's actual HTTP response changed to v2's text. This is the
   closed gap exercised directly, not a workaround around it.
9. `deploy_application` a third time with deliberately broken Go source —
   confirmed rejected as `VALIDATION_ERROR` carrying the real compiler
   error, confirmed the application stayed `running` and traffic kept
   serving v2's response throughout (a failed rebuild attempt never
   touches the still-live previous version).
10. `rollback_application` with `target_version="previous"` — confirmed
    it resolved to v1's actual deployment id (not a guess), confirmed the
    live URL's response flipped back to v1's text.
11. `delete_application` with the wrong confirmation string — confirmed
    rejected with `VALIDATION_ERROR` and neither `archive` nor `delete`
    called on the Platform API. Then with the correct confirmation —
    confirmed it archived-then-deleted (verified call order), confirmed
    the application's final state is `deleted`.

Between steps 5 and 6, `query_audit_log` and `list_notifications` /
`mark_notification_read` are also exercised for real: confirmed the
application-scoped audit query shows the real `application.register`/
`application.validate` entries, confirmed a *separate*, deployment-scoped
query shows `deployment.deploy` — found via this exact run that
`deploy_service.go`'s audit entries are recorded under
`resource_type=deployment`, not `application`, which an earlier draft of
this script got wrong (fixed here, not a Platform API bug) — confirmed
`list_notifications(unread_only=true)` shows a real `deployment_status`
notification for v1's deploy, confirmed `mark_notification_read` sets a
real `read_at`, and confirmed the notification then drops out of the
unread list.

Between steps 6 and 7 it also exercises Module AB and Module E's tools
against that same live application: confirmed `get_application_inventory`
listed it with the real stack (`["go"]`) and environment (`dev`) read off
the live record, confirmed the inventory's own `count` matched its rows,
confirmed `get_deployment_activity` counted this run's real deploy and
broke it down by the real environment, confirmed
`list_application_owners` reported the real active primary owner, and
confirmed both of `grant_application_access`'s rejections for real — an
`access_level` of `primary` refused before the platform is even called,
and a genuinely unknown employee refused by the Platform API itself.

Every one of the 25 tools was exercised for real in this run (the four
sign-in tools since DEC-003's revision) — not just
the ones that were easy to make pass. The first full run of this exact
script (back when it covered 13) is also what surfaced the
context-cancellation bug described above: it failed partway through step 8
with a stuck build, which is what led to finding and fixing the root cause
rather than just retrying past it.
