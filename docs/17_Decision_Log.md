# 17 — Decision Log ("Decision Required" Register)

## Document Control

| Field | Value |
|---|---|
| Document ID | DOC-17 |
| Document Name | Decision Log |
| Version | 0.1 (Draft) |
| Status | Draft — Pending Review |
| Date | 2026-08-28 |
| Last Revised | 2026-09-11 — DEC-001/002/003 decided, DEC-004 revised, DEC-005/009 decided, DEC-007 deferred; see each entry |
| Prepared By | Business Analysis / Risk Management (admin@sti-th.com) |
| Project | Company AI Application Deployment Platform |
| Related Documents | 01_BRD.md, 09_SDLC.md, 10_System_Architecture.md, 11_Security_Requirements.md, 12_Data_Requirements.md, 16_Risk_Register.md |

---

## 1. Purpose & Scope

This document lists every point in the documentation baseline where a **real business decision** is required from Management, IT, Security, or another accountable role — decisions this documentation set deliberately did **not** invent, per the project's explicit instruction not to silently assume unresolved business decisions.

Each item is a **question**, not a specification. Where a defensible recommendation exists, it is offered — but the item remains **Open** until a named Decision Owner formally accepts, modifies, or rejects it. Downstream documents (Technical Design, System Architecture implementation, Security controls, Data model) that currently mark a value as `TBD` should trace back to the corresponding `DEC-xxx` here.

Decision IDs (`DEC-001`, `DEC-002`, …) are numbered sequentially and are owned exclusively by this document.

## 2. How to Use This Log

- **Status** starts at `Open` for every item and should be updated to `Decided`, `Deferred`, or `Superseded` once resolved, with the resolution recorded (a future revision of this document, or a linked decision record, should capture the final answer — this baseline captures the *question*, not a fabricated answer).
- **Target Phase** indicates the latest SDLC phase (per 09_SDLC.md) by which the decision must be closed to avoid blocking or being retrofitted at extra cost.
- Items are grouped by domain for readability; grouping does not imply priority — see the summary index below for a flat, sequential view.

## 3. Decision Index

| DEC ID | Group | Topic | Decision Owner | Target Phase | Status |
|---|---|---|---|---|---|
| DEC-001 | Identity & Access | Identity Provider / SSO integration | IT Administrator + Security Administrator | Before Technical Design | **Decided (revised 2026-10-23)** |
| DEC-002 | Identity & Access | RBAC/permission model source of truth | Platform Administrator + Security Administrator | Before Technical Design | **Decided** |
| DEC-003 | Identity & Access | MCP/AI-agent authentication mechanism | Security Administrator + Platform Administrator | Before Technical Design | **Decided (revised 2026-10-23)** |
| DEC-004 | Infrastructure & Hosting | Final infrastructure implementation choice | Platform Administrator + IT Administrator (sign-off: Management) | Before Solution Architecture sign-off | **Decided (revised)** |
| DEC-005 | Infrastructure & Hosting | Container registry & image vulnerability scanning tooling | IT Administrator + Security Administrator | Before Technical Design | **Decided** |
| DEC-006 | Infrastructure & Hosting | Secret management backend | Security Administrator + IT Administrator | Before Technical Design | **Decided (2026-10-23)** |
| DEC-007 | Infrastructure & Hosting | Domain naming, DNS zone ownership, TLS certificate authority | IT Administrator | Before Technical Design | **Deferred** |
| DEC-008 | Infrastructure & Hosting | Environment topology beyond dev/staging/production | Platform Administrator | Before Solution Architecture sign-off | Open |
| DEC-009 | Infrastructure & Hosting | Multi-region / cross-datacenter high availability requirement | IT Administrator + Management / Auditor | Before Solution Architecture sign-off | **Decided** |
| DEC-010 | Compliance & Data | Applicable regulatory/compliance framework(s) and audit-log retention | Management / Auditor + Security Administrator | Before Solution Architecture sign-off | Open |
| DEC-011 | Compliance & Data | Data residency / hosting location constraints | IT Administrator + Management / Auditor | Before Solution Architecture sign-off | Open |
| DEC-012 | Compliance & Data | Data classification policy for platform-hosted apps | Security Administrator + Management / Auditor | Before Production Go-Live | Open |
| DEC-013 | Compliance & Data | Whether public-internet ("external") visibility is permitted in v1 | Security Administrator + Platform Administrator | Before Solution Architecture sign-off | Open |
| DEC-014 | Financial / Quota | Resource quota tiers and numeric limits (small/medium/large) | Platform Administrator + IT Administrator | Before Technical Design | **Decided (2026-10-23)** |
| DEC-015 | Financial / Quota | Budget/cost ceiling for control-plane infra and tooling/licensing | Management / Auditor | Before Solution Architecture sign-off | Open |
| DEC-016 | Financial / Quota | Department/cost-center chargeback or showback model | Management / Auditor | Before Production Go-Live | Open |
| DEC-017 | Process & Governance | Production deployment approval workflow and tooling | Platform Administrator + Security Administrator | Before Technical Design | **Decided (2026-10-23)** |
| DEC-018 | Process & Governance | Notification channels to integrate | IT Administrator + Platform Administrator | Before Development | Open |
| DEC-019 | Process & Governance | Governance process for supported-stack changes | Platform Administrator + IT Administrator | Before Production Go-Live | Open |
| DEC-020 | Process & Governance | Application ownership transfer process on employee departure | Application Owner + Platform Administrator | Before Production Go-Live | Open |
| DEC-021 | Process & Governance | Human-in-the-loop confirmation policy for AI-initiated deployments | Platform Administrator + Security Administrator | Before UX/DX Design | Open |
| DEC-022 | Process & Governance | MVP pilot scope (participating departments/app types) | Platform Administrator + Management / Auditor | Before UAT | Open |
| DEC-023 | Operational | Scale-to-zero idle timeout default and configurability | Platform Administrator | Before Technical Design | Open |
| DEC-024 | Operational | Availability/SLA targets — control plane vs. hosted apps | Platform Administrator + Management / Auditor | Before Production Go-Live | Open |
| DEC-025 | Operational | RPO/RTO targets and backup retention period for DR | IT Administrator + Application Owner | Before Production Go-Live | **Decided (2026-10-23)** (backup schedule and retention; RPO/RTO not set) |
| DEC-026 | Operational | Platform support model / on-call ownership | IT Administrator + Platform Administrator | Before Production Go-Live | Open |
| DEC-027 | Operational | Application log retention period | Platform owner | Before Production Go-Live | **Decided (2026-10-23)** |
| DEC-028 | Operational | Alert thresholds and notification rhythm | Platform owner | Before Production Go-Live | **Decided (2026-10-23)** |
| DEC-029 | Process & Governance | Development governance from the start of an application | Platform owner | Before Production Go-Live | **Decided (2026-10-24)** |
| DEC-030 | Security & Operations | An administrator's suspension of any application | Platform owner | Before Production Go-Live | **Decided (2026-10-26)** |
| DEC-031 | Security & Operations | HTTPS on the platform's address | Platform owner | Before Production Go-Live | **Decided (2026-10-30)** |
| DEC-032 | Process & Governance | RESTful APIs, and state in the address | Platform owner | Before Production Go-Live | **Decided (2026-10-30)** |
| DEC-033 | Process & Governance | Handing promoted applications to IT | Platform owner | Before Production Go-Live | **Decided (2026-11-16)** |
| DEC-034 | Process & Governance | Administrators' concerns to the employee's AI | Platform owner | Before Production Go-Live | **Decided (2026-12-11)** |
| DEC-035 | Operational | How long metrics and requests are kept (NFR-032) | Platform owner | Before Production Go-Live | **Decided (2026-12-12)** |
| DEC-036 | Operational | Scheduled runs: the platform wakes an application and calls its endpoint | Platform owner | Before Production Go-Live | **Decided (2026-12-14)** |
| DEC-037 | Identity & Access | Changing a password, and an administrator's reset of one | Platform owner | Before Production Go-Live | **Decided (2026-12-26)** |
| DEC-038 | Identity & Access | User access control: administrators and approver keys set in the Portal | Platform owner | Before Production Go-Live | **Decided (2026-12-26)** |
| DEC-039 | Identity & Access | Checkout: an application's co-workers pull its source to carry on with it | Platform owner | Before Production Go-Live | **Decided (2026-12-26)** |
| DEC-040 | Development | Working together: no deploy over a co-worker's newer version, sync, requests between co-workers | Platform owner | Before Production Go-Live | **Decided (2026-12-26)** |

---

## 4. Identity & Access

#### DEC-001 — Identity Provider / SSO Integration

| Field | Detail |
|---|---|
| Topic | Identity Provider / SSO integration |
| Question | Which enterprise Identity Provider / SSO system should the platform integrate with for employee, IT, and service authentication — the company's existing corporate IdP (e.g., Azure AD/Entra ID, Okta, Google Workspace, on-prem AD/LDAP), or a new/dedicated instance? |
| Why It Matters | Authentication is the foundation of every other control (RBAC, application ownership, audit trail). Building against the wrong or no IdP delays IAM module design and risks significant rework; it also determines whether SSO/MFA can be inherited from existing corporate identity rather than rebuilt from scratch. |
| Options Considered | (a) Integrate with the company's existing corporate IdP via SAML/OIDC; (b) stand up a dedicated IdP instance for the platform; (c) federate multiple IdPs (corporate AD for employees + a separate issuer for machine/MCP service accounts). |
| Recommendation | (a) — integrate with the existing corporate IdP via OIDC/SAML to avoid duplicating identity and inherit existing MFA/lifecycle management. Pending confirmation of which IdP the company currently operates. |
| Decision Owner | IT Administrator + Security Administrator |
| Status | **Decided (2026-09-11); revised (2026-10-23)** |
| Resolution | **Revised 2026-10-23:** the platform owner asked that every machine authenticate and fetch a key before it deploys, as part of the LAN development standard for Claude Code. The platform now authenticates employees itself — still **no enterprise IdP integration**, for the reasons below. An employee registers with an email, a password (bcrypt) and an **enrollment code** that IT sets in the platform's environment (`PLATFORM_ENROLLMENT_CODE`; registration can also be limited to company email domains). Signing in gives a short-lived Portal session (12h by default). The self-declared header identity survives only as an explicit local-testing mode (`PLATFORM_AUTH_MODE=dev-header`), refused unless `PLATFORM_ENV=dev`. Existing accounts keep their applications: the first registration with an existing email sets its password. Remaining accepted risk: the enrollment code is shared, so anyone who has it and an unregistered company email can create an account; there is no password reset or MFA. **Original resolution (2026-09-11), superseded:** no enterprise IdP integration — the platform is internal-only, self-hosted on a single existing on-prem Linux host, reachable only from the company LAN — not internet-facing, and no cloud. Since network-level access is already the trust boundary, employees self-declared their name/email/department at sign-in (the header-based identity mechanism). Accepted risk at the time: anyone with LAN access could self-declare any email. |
| Target Phase | Before Technical Design |

#### DEC-002 — RBAC/Permission Model Source of Truth

| Field | Detail |
|---|---|
| Topic | RBAC/permission model source of truth |
| Question | Should role/permission assignments (department, application ownership, environment permissions) be sourced from IdP groups/claims, or maintained natively within the platform's own IAM/Application Registry module? |
| Why It Matters | Determines the data model for the User/Department/Role/Permission entities and whether the platform must build its own role-administration UI or can delegate to existing corporate group management. |
| Options Considered | (a) IdP-group-driven (platform maps IdP groups to platform roles); (b) platform-native RBAC with periodic IdP sync for identity only; (c) hybrid — coarse roles from IdP, fine-grained app-level permissions native to the platform. |
| Recommendation | (c) hybrid approach, pending confirmation of the chosen IdP's group/claims capabilities under DEC-001. |
| Decision Owner | Platform Administrator + Security Administrator |
| Status | **Decided (2026-09-11)** |
| Resolution | **No role/permission hierarchy beyond application ownership.** There is no Platform/Security/IT Administrator role anywhere in the data model. Every application owner has full control over their own application (deploy, suspend, archive, delete, manage secrets, grant co-owner access) and no one has elevated visibility or control over another owner's application or the platform as a whole — including production approval, which an application's own owner grants rather than a distinct approver (see DEC-017). Deliberate permanent simplification for a small internal LAN-only deployment, following directly from DEC-001 (no identity provider to source roles from). It also removes Module AA (Administration) and platform-wide administrator views (e.g. FR-093) from scope entirely, not just defers them. |
| Target Phase | Before Technical Design |

#### DEC-003 — MCP/AI-Agent Authentication Mechanism

| Field | Detail |
|---|---|
| Topic | MCP/AI-agent authentication mechanism |
| Question | How does Claude Code, acting on behalf of a logged-in employee, authenticate to the Company Deployment MCP / Platform API — a short-lived delegated OAuth token tied to the employee's identity, a personal API key issued per employee, or a broker/service-account pattern? |
| Why It Matters | This is the actual security boundary between "the employee's intent" and "the AI agent's action," directly implementing the architectural principle that the platform must never trust the AI agent as a security boundary. The mechanism chosen determines how strongly actions can be attributed to a specific human for audit and how quickly access can be revoked. |
| Options Considered | (a) Delegated OAuth2 token scoped to the employee's session; (b) long-lived personal API key stored locally by Claude Code; (c) broker service issuing short-lived, just-in-time credentials per MCP call. |
| Recommendation | (a) or (c) — short-lived, employee-attributable, revocable credentials. Long-lived personal API keys (b) are discouraged as higher risk. Final mechanism to be finalized jointly with 11_Security_Requirements.md. |
| Decision Owner | Security Administrator + Platform Administrator |
| Status | **Decided (2026-09-11); revised (2026-10-23)** |
| Resolution | **Revised 2026-10-23, with DEC-001:** each Claude Code machine fetches its own **API key** before it can deploy, through a device authorization (the OAuth 2.0 device grant's shape, RFC 8628). The machine — the MCP server's `login` tool, or `company-deploy login` in a terminal — asks the platform for a short code. The employee opens the Admin Portal, signs in with their own password, checks the code and approves it. The machine then collects a key named after itself. The key is stored only in that machine's `~/.company-deploy/credentials.json`, and no MCP tool ever returns it, so it never enters the agent's transcript. Keys expire (30 days by default; at most 90 for one issued by hand) and are revocable from the Portal's **Access keys** page. Only a SHA-256 of each key is stored. A key can do everything its employee can except manage credentials: listing, issuing or revoking keys and approving devices require a signed-in Portal session, so an agent can never mint itself another key or approve its own request. This is option (b), with the recommendation's "short-lived, employee-attributable, revocable" properties added. **Original resolution (2026-09-11), superseded:** Claude Code sent the same self-declared identity headers as the Portal; no per-call credential. |
| Target Phase | Before Technical Design |

## 5. Infrastructure & Hosting

#### DEC-004 — Final Infrastructure Implementation Choice

| Field | Detail |
|---|---|
| Topic | Final infrastructure implementation choice |
| Question | Which of the four candidate implementations — Docker + Docker Compose, K3s + Kubernetes, K3s + Knative, or a Managed Container Platform — will the platform standardize on for v1? |
| Why It Matters | This choice cascades into virtually every downstream technical decision: the scale-to-zero mechanism, deployment lifecycle automation, staffing/skills needs (see RISK-008), cost model, and disaster-recovery approach. Changing it later is expensive (see RISK-006). |
| Options Considered | Docker + Docker Compose; K3s + Kubernetes; K3s + Knative; Managed Container Platform. A full weighted comparison (scale-to-zero support, operational complexity, cost, security, self-hosting, maintainability, developer experience, AI deployment compatibility, future scalability, IT workload) is provided in 10_System_Architecture.md. |
| Recommendation | Defer to the reasoned recommendation in 10_System_Architecture.md. This entry exists precisely because final sign-off is a Platform Administrator/IT/Management decision, not something the documentation baseline can unilaterally finalize. |
| Decision Owner | Platform Administrator + IT Administrator (final sign-off: Management) |
| Status | **Decided (2026-08-28); revised (2026-09-11)** |
| Resolution | **Superseded.** The 2026-08-28 resolution (Option C — K3s + Knative) assumed a cluster would eventually be stood up for this platform. That is no longer the plan: the platform is internal-only, no cloud, and runs on a **single existing on-prem Linux host** the company already has, reachable only from the company LAN. The actual implementation choice is **Docker + Docker Compose on that single host** — which is also what has actually been built and verified throughout this project (scale-to-zero, continuous health monitoring, and everything else run against a local Docker daemon today; this was never a stand-in for a future Kubernetes migration). The K3s+Knative migration implied by the 2026-08-28 resolution will not happen. This substantially narrows or eliminates DEC-005 (no separate registry needed for one host — see its own resolution), DEC-007 (no public DNS/CA needed for LAN-only access — see its own resolution), and DEC-009 (a single host is inherently single-site — see its own resolution). DEC-006 (secret backend) and DEC-008 (environment topology) remain genuinely open but should be revisited against Docker Compose, not Kubernetes-native tooling. |
| Target Phase | Before Solution Architecture sign-off / before Technical Design |

#### DEC-005 — Container Registry & Image Vulnerability Scanning Tooling

| Field | Detail |
|---|---|
| Topic | Container registry & image vulnerability scanning tooling |
| Question | Which container registry (e.g., internal Harbor, cloud-provider registry, GitHub Container Registry) and image-scanning tool will the platform standardize on to satisfy the mandatory image-security-scanning requirement? |
| Why It Matters | Required before the Build Engine and Deployment Controller can be technically designed; affects cost, self-hosting posture, and how quickly vulnerable images can be blocked from deployment. |
| Options Considered | (a) Self-hosted registry + open-source scanner (e.g., Trivy); (b) managed cloud registry with built-in scanning; (c) an existing company-standard registry, if one already exists. |
| Recommendation | Confirm whether the company already operates a container registry/scanner before evaluating new tooling; reuse existing investment if so. |
| Decision Owner | IT Administrator + Security Administrator |
| Status | **Decided (2026-09-11)** |
| Resolution | **No separate registry.** Following DEC-004's revision to a single Docker host, images are built and run directly from that host's local Docker image store — there is nothing to push to or pull from, and no second host that would need one. **Trivy** (already integrated, `services/platform-api/internal/imagescan`) remains the vulnerability scanner, run against every locally-built image before deploy, exactly as already implemented — that half of this decision was already resolved by existing code, not newly decided here. Revisit only if the platform is ever spread across more than one host. |
| Target Phase | Before Technical Design |

#### DEC-006 — Secret Management Backend

| Field | Detail |
|---|---|
| Topic | Secret management backend |
| Question | What secret-management system will store and broker application secrets, database credentials, and platform service credentials — e.g., HashiCorp Vault, a cloud KMS/Secrets Manager, or Kubernetes-native sealed secrets? |
| Why It Matters | Directly implements the "no production credentials in source code" and "no cross-app secret access" requirements; determines how the Secret Manager module integrates with the Deployment Controller. |
| Options Considered | (a) HashiCorp Vault (self-hosted); (b) cloud-native secrets manager; (c) platform-native secret store scoped to the chosen container platform. |
| Recommendation | No default recommended without knowing whether the company already standardizes on a secrets tool; flag as a joint decision with the Security Administrator once DEC-004 narrows the infrastructure options. |
| Decision Owner | Security Administrator + IT Administrator |
| Status | **Decided (2026-10-23)** |
| Resolution | **The platform's encryption key is bound to the host's TPM.** Three options were proposed on 2026-10-23: a keyring with a key file, OpenBao/Vault, or the TPM. The platform owner chose the TPM.<br>• `PLATFORM_SECRET_KEY` is sealed with the host's TPM 2.0 (`deploy/host/tpm-seal-key.sh`, optionally also bound to PCRs).<br>• It is unsealed into RAM at boot (`company-platform-unseal.service`), and platform-api reads it from that file (`PLATFORM_SECRET_KEY_FILE`) instead of `.env`. It is then neither on disk in the clear nor in the container's environment.<br>• A passphrase-encrypted escrow copy, kept offline, is the recovery path if the TPM or mainboard is lost.<br>• Not provided: key rotation/re-encryption, and protection against root on the running host. See `deploy/host/README.md`. |
| Note (2026-09-11) | DEC-004 revised to a single, LAN-only, physically-controlled host, which likely reduces the urgency here (the current single-static-key encryption already in place — see Module O's README — may be an acceptable permanent posture for this deployment rather than an MVP stopgap). Not decided, only noted: this still needs an explicit answer from Security, the same as before. |
| Target Phase | Before Technical Design |

#### DEC-007 — Domain Naming, DNS Zone Ownership, TLS Certificate Authority

| Field | Detail |
|---|---|
| Topic | Internal domain naming convention, DNS zone ownership, and TLS certificate authority |
| Question | What internal domain/subdomain convention will platform-hosted apps receive (e.g., `app.internal.company.com`), who owns the DNS zone, and will TLS certificates come from a public CA, an internal CA, or a managed certificate service? |
| Why It Matters | Needed to design the Domain Manager module and to deliver on the automatic URL provisioning promised to employees in the TO-BE process. |
| Options Considered | (a) Internal-only DNS zone + internal CA; (b) public DNS subdomain + public CA (e.g., Let's Encrypt) even for internal-visibility apps; (c) split — internal CA for internal-visibility apps, public CA for external-visibility apps. |
| Recommendation | (c), the common enterprise pattern; final DNS zone ownership must be confirmed with IT regardless of which option is chosen. |
| Decision Owner | IT Administrator |
| Status | **Deferred (2026-09-11)** |
| Resolution | Module P (Domain Management) is not needed for v1: the platform is LAN-only, reached through the existing stable proxy address (`{host}:{port}/run/{application}/{service}`, Module L) rather than a per-application DNS-managed domain. No DNS zone, TLS certificate authority, or naming-convention decision is currently needed, and none of Module P's FRs (072–075) are in scope for this deployment. Revisit only if the platform is ever exposed beyond the LAN, or per-application internal hostnames become a real ask. **Revised 2026-10-23** (requested by the platform owner): still no per-application DNS, but the address is shortened to `{host}/{application}/` — the frontend there, any other service at `{host}/{application}/{service}/` — with the gateway on port 80. The `/run/{application}/{service}/` form still works. The Admin Portal's pages and the gateway's own paths are reserved application names. |
| Target Phase | Before Technical Design |

#### DEC-008 — Environment Topology Beyond Dev/Staging/Production

| Field | Detail |
|---|---|
| Topic | Whether additional environments are needed beyond dev/staging/production |
| Question | Does the platform need additional environments (e.g., QA, per-feature ephemeral preview environments, a sandbox/training environment) beyond dev/staging/production, and how do they map to infrastructure (a single Docker host with per-environment isolation vs. fully separate hosts — see DEC-004's revision away from a Kubernetes cluster)? |
| Why It Matters | Affects the Environment Management module's design, cost, and the deployment lifecycle's environment-promotion rules. |
| Options Considered | (a) Dev/staging/production only (minimum viable); (b) add ephemeral per-branch preview environments; (c) add a dedicated sandbox/training environment. |
| Recommendation | (a) for MVP; revisit (b)/(c) in Phase 2 once real adoption data exists. |
| Decision Owner | Platform Administrator |
| Status | Open |
| Target Phase | Before Solution Architecture sign-off |

#### DEC-009 — Multi-Region / Cross-Datacenter High Availability

| Field | Detail |
|---|---|
| Topic | Multi-region / cross-datacenter high availability requirement |
| Question | Must the platform (control plane and/or hosted applications) tolerate the loss of a single data center or region, or is single-site hosting acceptable for v1? |
| Why It Matters | A major cost and complexity driver; directly informs the RPO/RTO targets (DEC-025) and the infrastructure choice (DEC-004). |
| Options Considered | (a) Single-site for v1 with a documented risk acceptance; (b) active/passive DR site; (c) active/active multi-site. |
| Recommendation | (a) for MVP, consistent with the stated objective of minimizing operational complexity, with (b) evaluated for Phase 2 once critical/production-tier applications are identified. |
| Decision Owner | IT Administrator + Management / Auditor |
| Status | **Decided (2026-09-11)** |
| Resolution | **(a) Single-site, no multi-region/cross-datacenter HA.** Following DEC-004's revision, the platform runs on one existing on-prem Linux host — there is no second site to fail over to, and none is planned. Accepted for this internal, LAN-only tool; revisit only if availability requirements change materially. |
| Target Phase | Before Solution Architecture sign-off |

## 6. Compliance & Data

#### DEC-010 — Applicable Regulatory/Compliance Framework(s) and Audit-Log Retention

| Field | Detail |
|---|---|
| Topic | Applicable regulatory/compliance framework(s) and resulting audit-log retention period |
| Question | Does the company operate under any regulatory or compliance obligations relevant to this platform (e.g., SOC 2, ISO 27001, GDPR or local data-protection law, an industry-specific regulation), and if so, what audit-log retention period do they require? |
| Why It Matters | Drives the Audit module's retention/immutability design, the Data Requirements document, and potentially the infrastructure hosting-location decision (DEC-011). Leaving this unresolved risks costly rework (see RISK-025). |
| Options Considered | (a) No formal external framework applies — internal policy only; (b) one or more named frameworks apply; (c) not yet determined pending legal/compliance review. |
| Recommendation | Treat as genuinely unresolved (c) until Legal/Compliance confirms — do not assume a specific framework. Adopt a conservative placeholder minimum retention (e.g., 1 year) only until confirmed. |
| Decision Owner | Management / Auditor + Security Administrator |
| Status | Open |
| Target Phase | Before Solution Architecture sign-off (blocking for Compliance Requirements finalization) |

#### DEC-011 — Data Residency / Hosting Location Constraints

| Field | Detail |
|---|---|
| Topic | Data residency / hosting location constraints |
| Question | Are there constraints on where platform infrastructure and application data may be physically or geographically hosted — on-premises only, a specific country/region, or a specific cloud provider? |
| Why It Matters | Directly constrains the infrastructure evaluation (particularly the Managed Container Platform option) and the cost model; can eliminate candidate infrastructure options outright. |
| Options Considered | (a) On-premises only; (b) any location within a specified country/jurisdiction; (c) no constraint / cloud-agnostic. |
| Recommendation | Confirm with IT/Legal before finalizing DEC-004, since the answer can materially narrow the infrastructure evaluation. |
| Decision Owner | IT Administrator + Management / Auditor |
| Status | Open |
| Target Phase | Before Solution Architecture sign-off |

#### DEC-012 — Data Classification Policy for Platform-Hosted Apps

| Field | Detail |
|---|---|
| Topic | Data classification policy for platform-hosted apps |
| Question | What classes of data (public, internal, confidential, PII, financial, regulated) are employees permitted to store in applications built and deployed through this self-service platform in v1? |
| Why It Matters | A self-service platform lowers the barrier to standing up a database; without an explicit policy, employees may store sensitive data in apps that lack the corresponding controls (encryption, access review, retention). |
| Options Considered | (a) Internal/non-sensitive data only for v1, expand later under governance; (b) allow confidential data with mandatory classification tagging in deployment.yaml; (c) no restriction (not recommended). |
| Recommendation | (a) for MVP — restrict to internal/non-sensitive data until data-classification tagging and corresponding controls exist. |
| Decision Owner | Security Administrator + Management / Auditor |
| Status | Open |
| Target Phase | Before Production Go-Live |

#### DEC-013 — Public-Internet ("External") Visibility Permitted in v1?

| Field | Detail |
|---|---|
| Topic | Whether `domain.visibility: external` is supported in v1 |
| Question | The deployment.yaml contract includes a `domain.visibility` field (e.g., `internal`); should the platform support `visibility: external` (public internet exposure) at all in v1, or should MVP be restricted to internal-only visibility? |
| Why It Matters | Public exposure multiplies the attack surface and the security controls required (WAF, DDoS protection, public TLS, stricter review); deferring it meaningfully narrows MVP scope and risk. |
| Options Considered | (a) Internal-only for v1, external deferred to Phase 2; (b) support external visibility from v1 with mandatory Security Administrator approval; (c) support external visibility only for specific pre-approved app types. |
| Recommendation | (a) — internal-only for MVP, consistent with the objective of minimizing initial risk and operational complexity. |
| Decision Owner | Security Administrator + Platform Administrator |
| Status | Open |
| Target Phase | Before Solution Architecture sign-off (scopes MVP) |

## 7. Financial / Quota

#### DEC-014 — Resource Quota Tiers and Numeric Limits

| Field | Detail |
|---|---|
| Topic | Exact resource quota tiers/numbers per tier (small/medium/large) |
| Question | What are the exact CPU, memory, storage, and replica-count limits for each `resources.tier` value (`small`/`medium`/`large`) referenced in the deployment.yaml contract? |
| Why It Matters | Required for the Resource Manager module and quota-enforcement logic; without exact numbers, validation and capacity planning cannot be implemented, and cost cannot be forecast (see DEC-015). |
| Options Considered | (a) Adopt provisional numbers benchmarked from typical internal-tool workloads; (b) mirror an existing internal infrastructure standard, if one exists; (c) start conservative and revise after MVP usage data. |
| Recommendation | (c) — publish provisional numbers for MVP, explicitly labeled as subject to revision after the pilot generates real usage data. |
| Decision Owner | Platform Administrator + IT Administrator |
| Status | **Decided (2026-10-23)** |
| Resolution | **No resource quotas.** The platform owner decided on 2026-10-23 that applications are not limited by quota. Module M (Resource Manager) is therefore not built, and `validate_application`'s `resource_quota` check reports `passed` with this decision as its reason, rather than `skipped`. `resources.tier` remains an accepted `deployment.yaml` field with no enforcement behind it. What keeps an application from exhausting the single host is human review, not a limit. |
| Target Phase | Before Technical Design |

#### DEC-015 — Budget/Cost Ceiling for Control-Plane Infrastructure and Tooling

| Field | Detail |
|---|---|
| Topic | Budget/cost ceiling for control-plane infra and tooling/licensing |
| Question | What is the approved budget ceiling for always-on control-plane infrastructure (API servers, MCP server, database, monitoring stack) and associated tooling/licensing costs, including Claude Code seats for participating employees? |
| Why It Matters | Directly shapes the infrastructure recommendation (a Managed Container Platform has materially different cost dynamics than self-hosted K3s) and determines whether scale-to-zero for the control plane itself is in scope. |
| Options Considered | (a) A fixed annual ceiling set by Finance before architecture is finalized; (b) cost approved incrementally per phase (MVP budget only, Phase 2 reassessed); (c) no ceiling defined yet. |
| Recommendation | (b) — approve MVP-phase budget now, reassess for Phase 2 once real cost data exists, to avoid over-committing before the infrastructure choice (DEC-004) is validated. |
| Decision Owner | Management / Auditor |
| Status | Open |
| Target Phase | Before Solution Architecture sign-off |

#### DEC-016 — Department/Cost-Center Chargeback or Showback Model

| Field | Detail |
|---|---|
| Topic | Department/cost-center chargeback (if any) |
| Question | Should the cost of hosting a department's applications be charged back to that department's budget (chargeback), merely reported for visibility (showback), or absorbed centrally by IT with no cross-charging? |
| Why It Matters | Affects the Reporting module's design and whether resource-tier selection needs cost-approval workflows tied to a department's budget owner. |
| Options Considered | (a) No chargeback — IT absorbs cost centrally (simplest for MVP); (b) showback only (visibility, no billing); (c) full chargeback by cost center. |
| Recommendation | (a) or (b) for MVP to avoid blocking adoption with a billing dependency; revisit (c) once the platform has adoption data to model costs accurately. |
| Decision Owner | Management / Auditor |
| Status | Open |
| Target Phase | Before Production Go-Live |

## 8. Process & Governance

#### DEC-017 — Production Deployment Approval Workflow and Tooling

| Field | Detail |
|---|---|
| Topic | Production-approval workflow/tooling |
| Question | For applications requiring production approval, who has authority to approve (Application Owner, department manager, Platform Administrator, Security Administrator), and through what interface (chat approval, ticketing system, dedicated Administration Portal)? |
| Why It Matters | This is the primary control preventing RISK-012 (production incidents from inadequate gates). An undefined or overly heavy process either recreates the IT bottleneck the platform is meant to eliminate (RISK-003) or fails to prevent unsafe deploys. |
| Options Considered | (a) Application Owner self-approves with Platform Administrator spot-audits; (b) mandatory two-party approval (Application Owner + Platform/Security Administrator) via the Administration Portal; (c) ticket-based approval integrated with an existing ITSM tool. |
| Recommendation | (b) for production; auto-approval (a-style) remains acceptable for dev, per the stated business rule. Final workflow to be confirmed jointly with IT/Security. |
| Decision Owner | Platform Administrator + Security Administrator |
| Status | **Decided (2026-10-23)** |
| Resolution | **The platform administrator approves, by signing with a private key only they hold.** The platform owner decided this on 2026-10-23 ("I approve code after running the tests; I am the Admin and I hold the private key").<br><br>• A deployment needing approval pauses until a decision signed with an administrator's **Ed25519 private key** arrives. That is production by default (`APPROVAL_REQUIRED_ENVIRONMENTS`; dev keeps deploying on its own, as the BRD allows).<br>• The key is generated and used only on the administrator's machine (`company-deploy approver keygen` / `approve`), encrypted with a passphrase. The platform holds the public key (`PLATFORM_APPROVER_KEYS`).<br>• The signature covers the deployment, its build, every image and the SHA-256 of the test report the requester attached. A signature can't be reused for another deployment or a rebuilt one, and is refused more than 10 minutes from its signing time.<br>• An application's owner can no longer approve their own production deployment. The audit log and the approval record keep the signing key's fingerprint.<br><br>This adds one role to DEC-002's ownership-only model: approver, defined by holding a configured key. With no key configured, the previous owner approval applies. |
| Target Phase | Before Technical Design |

#### DEC-018 — Notification Channels to Integrate

| Field | Detail |
|---|---|
| Topic | Notification channels (email/Slack/Teams/etc.) |
| Question | Which notification channels should the platform integrate for deployment status, health alerts, and approval requests — email, Slack, Microsoft Teams, an internal ticketing system, or a combination? |
| Why It Matters | Needed to scope the Notification module and any third-party integration work/credentials required. |
| Options Considered | (a) Email only for MVP (lowest integration cost); (b) email plus whichever chat tool the company already standardizes on (Slack or Teams); (c) full multi-channel with user-configurable preferences. |
| Recommendation | (b) — reuse the company's existing chat platform if one is already standard, to maximize adoption with minimal new integration work. |
| Decision Owner | IT Administrator + Platform Administrator |
| Status | Open |
| Target Phase | Before Development |

#### DEC-019 — Governance Process for Supported-Stack Changes

| Field | Detail |
|---|---|
| Topic | Governance process for adding/removing supported technologies |
| Question | What is the formal process and approval authority for adding, deprecating, or removing a technology from the supported stack list (e.g., adding Django, deprecating an old Node.js version)? |
| Why It Matters | Directly mitigates RISK-004 (scope creep). Without a defined process, stack growth is ad hoc and undermines the "controlled list" principle central to the platform's value proposition. |
| Options Considered | (a) A standing Platform Governance board (Platform Administrator + IT Administrator + Security Administrator) reviews requests on a fixed cadence; (b) any Platform Administrator can add a stack unilaterally (not recommended); (c) stack changes require full change-advisory-board sign-off. |
| Recommendation | (a) — lightweight standing governance review, balancing agility with control. |
| Decision Owner | Platform Administrator + IT Administrator |
| Status | Open |
| Target Phase | Before Production Go-Live |

#### DEC-020 — Application Ownership Transfer Process on Employee Departure

| Field | Detail |
|---|---|
| Topic | What happens to an application when its owning employee leaves the company |
| Question | What process governs reassignment (or archival/deletion) of an application when its owning employee leaves the company or changes roles — automatic reassignment to a department manager, a mandatory offboarding checklist step, or a grace-period auto-suspend? |
| Why It Matters | Without a defined process, departed employees' applications become orphaned — no one able to approve changes, respond to incidents, or authorize decommissioning (see RISK-011). |
| Options Considered | (a) HR offboarding process triggers automatic ownership reassignment to the employee's manager/department, with a review deadline; (b) application auto-suspends after N days with no reassignment; (c) manual case-by-case handling by the Platform Administrator (not scalable). |
| Recommendation | (a) combined with (b) as a safety net — integrate with the company's existing HR offboarding trigger if technically feasible. |
| Decision Owner | Application Owner (department) + Platform Administrator |
| Status | Open |
| Target Phase | Before Production Go-Live |

#### DEC-021 — Human-in-the-Loop Confirmation Policy for AI-Initiated Deployments

| Field | Detail |
|---|---|
| Topic | Human-in-the-loop confirmation for AI-agent-initiated deployments |
| Question | Does every AI-agent-initiated deployment action (including validated dev-environment deploys) require an explicit, visible employee confirmation step before execution, or can fully validated dev deploys proceed autonomously within policy? |
| Why It Matters | Balances the self-service productivity goal against the principle that the AI agent must never be the security boundary; sets user-experience expectations for the Company Deployment Skill. |
| Options Considered | (a) Explicit confirmation required for every deploy regardless of environment; (b) dev deploys autonomous once validated, production always requires explicit confirmation plus approval; (c) fully autonomous for both (not recommended, given the "never trust the AI agent as a security boundary" principle). |
| Recommendation | (b) — matches the stated business rule that dev may auto-deploy while production requires approval. |
| Decision Owner | Platform Administrator + Security Administrator |
| Status | Open |
| Target Phase | Before UX/DX Design |

#### DEC-022 — MVP Pilot Scope

| Field | Detail |
|---|---|
| Topic | MVP pilot scope (participating departments/app types) |
| Question | Which department(s) and application types will pilot the platform first, and what criteria determine readiness to expand to additional departments? |
| Why It Matters | Mitigates RISK-029 (pilot hiding complex-app gaps) by deliberately choosing pilot participants and exit criteria rather than defaulting to whichever team asks first. |
| Options Considered | (a) A small, deliberately mixed pilot cohort — e.g., the example `overtime` HR app plus one moderately complex app (multi-service, database-backed); (b) open pilot to any interested department (higher variance, faster signal); (c) IT-led internal tools only for the first pilot cohort. |
| Recommendation | (a) — a small, deliberately mixed pilot cohort to surface real gaps early rather than only easy cases. |
| Decision Owner | Platform Administrator + Management / Auditor |
| Status | Open |
| Target Phase | Before UAT |

#### DEC-029 — Development Governance from the Start of an Application

| Field | Detail |
|---|---|
| Topic | Applying the company standard while an application is built, not only when it is deployed |
| Question | An employee building an application with Claude Code should use the company standard and only what is permitted, then hand the result to deployment. How is that enforced, and does starting an application need approval? |
| Options Considered | Starting: (a) register only; (b) the administrator approves every new application before work starts. Where: (a) a separate governance MCP server; (b) the same `company-deployment` MCP server. Scope: governance tools and the skill; running tests on the platform; a preview environment. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-24)** |
| Resolution | **Chosen by the owner:** starting an application is registering it, with no approval; the tools live in the same MCP server (first a separate one was chosen, then changed to the same one); all three parts are to be built. **Built so far, part 1 (implementation choices, not separately decided):** an application is registered with a profile (purpose, users, whether it handles personal data and which, stack), and a build refuses an application without one (`GOVERNANCE_REQUIRE_PROFILE`, on by default). Libraries the company doesn't allow are kept as dependency rules, checked in each service's `package.json`, `go.mod` and `requirements.txt` at build time. An exception (dependency, stack or other) is requested by an owner and decided by a platform administrator (`PLATFORM_ADMIN_EMAILS`); an approved dependency exception lets that library through the build, while stack and other exceptions are a recorded decision the platform doesn't enforce by itself. **Part 2, built (implementation choices):** an application's tests run on the platform in the build sandbox (no Docker socket, memory and CPU limits, a time limit, one run at a time by default: `TEST_RUN_*`), and a deployment can carry that run's report only if the run passed on the same source as the build. **Part 3, changed by the owner (2026-10-24):** first a 24-hour preview; then, because an employee changing an application wants to keep the data they entered, a long-lived **dev copy** per application (its own application, database and address) that dev deployments go to without approval, with production still gated. **Also chosen by the owner:** the first production deployment may take the dev copy's data, after the employee is asked whether it is real; that choice is part of what the approver signs; it happens only for the first production deployment, so real data is never replaced; Claude records test data it adds itself so it is never taken for real. No dependency rules are set by default: which libraries to forbid is the administrators' to decide. |
| Target Phase | Before Production Go-Live |


#### DEC-030 — An Administrator's Suspension of Any Application

| Field | Detail |
|---|---|
| Topic | Whether a platform administrator can stop an application they don't own, and who may start it again |
| Question | FR-047 names a force-suspend by a security administrator as an alternative flow, but only owners could suspend. Should an administrator be able to, and can the owners then resume it themselves? |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-26)** |
| Resolution | A platform administrator (`PLATFORM_ADMIN_EMAILS`) can suspend any running application, with a reason, for a security or technical problem. The owners are told the reason. **Only an administrator can resume it** (the owner's decision: the problem may be a security or technical one the owners can't judge). Until then the owners can't resume, archive or delete it, and its dev copy can't be deployed. The database and its data are kept, as with any suspension. |
| Target Phase | Before Production Go-Live |

#### DEC-031 — HTTPS on the Platform's Address

| Field | Detail |
|---|---|
| Topic | Serving the platform's single address over HTTPS |
| Question | Someone connected the platform to Google Chat, which needs HTTPS. `DEC-007` ruled out per-application DNS and TLS. Should the platform's own address serve HTTPS, and with what certificate? |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-30)** |
| Resolution | **Chosen by the owner:** HTTPS with a certificate the company makes itself (self-signed). **Implementation choices, not separately decided:** a company CA signs the gateway's certificate, so machines trust the CA once and later certificates need nothing new. A self-signed certificate is trusted only where it has been imported, so a service outside the company (Google's servers among them) can't verify it. **Closing HTTP, chosen by the owner (2026-11-02):** HTTP redirects every address to HTTPS (`GATEWAY_HTTP_MODE=redirect`), except the installers and the CA, which a machine needs before it trusts the CA. The MCP server and `company-deploy` trust the company CA, which the installers fetch. A key issued over HTTP carries over to the same address over HTTPS, so machines stay signed in. |
| Target Phase | Before Production Go-Live |

#### DEC-032 — RESTful APIs, and State in the Address

| Field | Detail |
|---|---|
| Topic | How the applications built on the platform expose their APIs and pages |
| Question | Applications were appearing with `/#/` addresses, and searches that were lost on Back or on opening a link. What is the standard? |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-30)** |
| Resolution | **Chosen by the owner:** every application's API is RESTful, and anything a page connects to or searches for goes through parameters in the URL, so going Back or opening the address directly shows the same thing without setting it again. No `/#/` addresses. **Implementation choices, not separately decided:** the build refuses routing on the `#`, both the routers' hash modes (`HashRouter`, `createHashRouter`, `createWebHashHistory`, `createHashHistory`) and the same done by hand (a `hashchange` listener, assigning `location.hash`, a `#/` address in code), like a forbidden library, and `check_project` reports them; an approved exception (kind `other`, subject `hash-routing`) lets them through. Whether an API is RESTful can't be checked reliably from its source, so that part is a published rule (`GET /standards`, the templates' `STANDARD.md`, the skill) that the approver checks in REVIEW.md. The templates show both: path routes with the app's base, `?q=` search, `GET /items/{id}`. |

#### DEC-033 — Handing Promoted Applications to IT

| Field | Detail |
|---|---|
| Topic | What leaves this platform when an application goes to production for real |
| Question | This platform is the company's development server; IT runs the applications in production. When an application is promoted, what does IT receive, when, and how? |
| Decision Owner | Platform owner |
| Status | **Decided (2026-11-16)** |
| Resolution | **Chosen by the owner:** only the applications promoted to production are handed to IT, not every application. Each is handed over as a `.tar`. The platform makes it **by itself when a production deployment goes live** (and an administrator or approver can make it again); **administrators and approvers download it from the Portal** and give it to IT; the application's **settings travel by name only, never their values** (IT asks the owners). **Implementation choices, not separately decided:** the `.tar` holds the images as `docker save` (which keeps how they run; `docker export` of a container keeps only its files and none of its volumes, so it carries no database data), a dump of the database made the way backups are, the build's source with the Dockerfile the platform built each service with, and a `docker-compose.yml`, `.env.example`, proxy configuration and README to run it with Docker anywhere, laid out as on the platform (`/` the frontend, `/<service>/` the others). One package is kept per application, the newest; every download is audited. What IT does with it (Docker, another platform) is IT's choice. |
| Target Phase | Before Production Go-Live |

#### DEC-034 — Administrators' Concerns to the Employee's AI

| Field | Detail |
|---|---|
| Topic | How an administrator tells an application's owners (and the AI they build with) what to fix |
| Question | An administrator sees a problem in Analytics, such as many errors on one route. How does that reach the employee's AI, and can it hold a release back without slowing everyday development down? |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-11)** |
| Resolution | **Chosen by the owner:** <br>**Pull, not push.** The AI asks with a dedicated MCP tool (`get_admin_concerns`); concerns aren't piggybacked on other tools' answers. <br>**Asked once per working session,** when the AI starts on an application, not before every deploy, so development isn't slowed down. <br>**Two severities:** *advisory* (the AI tells the employee, who decides when to fix it; it never interrupts the task at hand) and *blocking* (production deployments are refused until it is fixed or an administrator closes it). **Dev is never blocked.** <br>**Enforced by the platform, not the AI:** the production deploy itself is refused, with the concerns listed, so nothing depends on the AI remembering to ask. <br>**Implementation choices, not separately decided:** <br>• A concern goes open → acknowledged (the AI told the employee) → fixed (an owner says so, with a note, which lifts a block) → closed (an administrator agrees, or drops it). An administrator can reopen a fixed or closed one. <br>• A concern raised on a dev copy belongs to its application. <br>• An approval decided while a blocking concern is active is refused too; rejecting stays possible. <br>• The owners are notified when one is raised, closed or reopened, and the administrators when one is marked fixed. |
| Target Phase | Before Production Go-Live |

#### DEC-035 — How Long Metrics and Requests Are Kept (NFR-032)

| Field | Detail |
|---|---|
| Topic | NFR-032's retention durations for the platform's own measurements |
| Question | How long are raw resource readings, per-minute roll-ups and recorded requests kept? Until now every tier was kept for good, because NFR-032 left the durations TBD. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-12)** |
| Resolution | **Chosen by the owner, the values proposed with the analytics work:** <br>• **Raw container and host readings: 14 days** (`METRICS_RAW_RETENTION_DAYS=14`). They feed the application page's Metrics (24 hours at most), alerts and the roll-ups. <br>• **Per-minute roll-ups: 180 days** (`METRICS_MINUTE_RETENTION_DAYS=180`). <br>• **Per-hour roll-ups: kept for good,** as before (a few MB). <br>• **Recorded requests: 90 days** (`REQUEST_EVENT_RETENTION_DAYS=90`), the longest range Analytics offers. They carry the browser's visitor cookie and the paths visited, so they aren't kept for good. Analytics' traffic, visitors and error routes reach back 90 days. <br>**Sizes on the LAN host when decided:** raw readings 382 MB after 7 weeks (about 2.9 GB a year if kept); per-minute 72 MB; requests about 1 MB a day at current use; 36 GB of disk free. <br>Application logs stay at 90 days (DEC-027). The audit log is not affected (DEC-010). |
| Target Phase | Before Production Go-Live |


#### DEC-036 — Scheduled Runs: Waking an Application to Call Its Endpoint

| Field | Detail |
|---|---|
| Topic | Batch work on a schedule, such as an import at midnight from other systems for analysis |
| Question | How does an employee's application run work at set times, when it sleeps between requests (scale-to-zero, DEC-023) and has no scheduler of its own? |
| Options Considered | (a) The platform wakes the application and calls one of its own HTTP endpoints. (b) The platform runs a one-off command in a container of the application's image. (c) A scheduler inside each application. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-14)** |
| Resolution | **Chosen by the owner: (a), declared in `deployment.yaml`, on the clock in production only.** <br>• **Declared** under `schedules:` (at most 10): a name, a five-field cron, a time zone (Asia/Bangkok if left out), the declared service to call, GET or POST (POST if left out), a path, and a timeout from 1 minute to 6 hours (30 minutes if left out). Validation refuses `@every` and a cron that runs more often than every 5 minutes. Each deployment keeps the schedules it was deployed with. <br>• **A run:** the platform starts the service, and its database, if they sleep. It calls the endpoint with `X-Platform-Schedule-Token`, `X-Platform-Schedule` and `X-Platform-Schedule-Run`, and keeps the service awake until the answer or the timeout. Any 2xx is success. The run is recorded with its status (succeeded, failed, timed_out, skipped), the HTTP status, and the first 1,000 characters of a text answer. <br>• **The token:** every application gets its own `PLATFORM_SCHEDULE_TOKEN` environment variable, made by the platform and kept encrypted like the database password. The application must compare the header with it and refuse anyone else. A dev copy's token is its own. <br>• **On the clock: production only.** A dev copy runs a schedule only when an owner asks (Run now: `run_schedule`, or the Portal). Any environment can be run now. <br>• **Each run happens once.** A unique index on (application, schedule, time due) keeps it so across restarts, and one run of a schedule at a time. A run due while the previous one is still going is recorded as skipped. After a pause in platform-api of up to 10 minutes, the latest missed run happens late. Older missed runs, and runs due before the deployment, don't happen at all. Runs cut off by a restart are recorded as failed. At most 3 runs call applications at once. <br>• **When a run on the clock fails or times out,** its owners get a notification. Run now is audited (`schedule.run`). <br>Rejected: (b) needs per-runtime command conventions and a second way to start containers. (c) can't work while the application sleeps. |
| Target Phase | Before Production Go-Live |

#### DEC-037 — Changing a Password, and an Administrator's Reset of One

| Field | Detail |
|---|---|
| Topic | An employee changing their own password; an employee who forgot theirs |
| Question | How does an employee change their password, and how do they get back in after forgetting it, with no email service and no identity provider (DEC-001)? |
| Options Considered | (a) Self-service change with the current password, plus an administrator's reset to a temporary password that must be changed at the next sign-in. (b) Self-service change, and IT clears `users.password_hash` in the database so the employee registers again with the enrollment code (the only way before). (c) A reset link by email. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-26)** |
| Resolution | **Chosen by the owner: (a), both parts.** <br>• **Changing one's own password** (`POST /auth/password`, the Portal's **Your account** page) needs a Portal session and the current password. A wrong current password counts toward the sign-in lockout (5 in 15 minutes) and is audited. The new password follows the registration rule (10 to 72 characters) and must differ from the current one. The employee's other Portal sessions end; the session used, and every API key (the Claude Code machines), keep working. <br>• **An administrator's reset** (`POST /admin/users/{id}/password-reset`, the Portal's **Users** page) is for administrators in `PLATFORM_ADMIN_EMAILS` only, from a Portal session, never on their own account. The platform makes a 16-character temporary password, returns it once (never stored in plaintext, never logged), and marks the account `password_must_change`. All the account's Portal sessions end and its lockout is cleared; its API keys keep working. The reset is audited (`auth.reset_password`, resource `user`) and the employee is notified (category `account`). <br>• **Until the temporary password is changed,** a session of that account is refused everything (`403 password_change_required`) except `/auth/me`, `/auth/logout` and `/auth/password`, and the Portal shows only the form to set a new one. API keys aren't held back: the reset is about the Portal password, and an employee's machines were signed in by the employee. <br>• **Users page:** administrators see every account (email, name, department, administrator and approver, status, password state, last sign-in). Nobody else can list accounts. <br>Rejected: (b) needs database access for a routine request and loses the audit trail. (c) needs an email service the platform doesn't have. |
| Target Phase | Before Production Go-Live |

#### DEC-038 — User Access Control: Administrators and Approver Keys Set in the Portal

| Field | Detail |
|---|---|
| Topic | Making someone an administrator or an approver without editing `.env` and restarting platform-api |
| Question | Can administrators and approver keys be managed from the Portal, and what keeps that from weakening signed approvals (DEC-017)? |
| Options Considered | (a) Keep `.env` only (`PLATFORM_ADMIN_EMAILS`, `PLATFORM_APPROVER_KEYS`). (b) Move everything to the Portal and drop the settings. (c) The settings stay as a fixed base; administrators add to it in the Portal. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-26)** |
| Resolution | **Asked for by the owner; (c).** Amends DEC-002 and DEC-017. <br>• **Administrators:** an administrator makes any account an administrator on the Portal's **Users** page (`PUT /admin/access/admins/{id}`) and removes one made there (`DELETE`). Not their own access, so at least one administrator always remains. Those in `PLATFORM_ADMIN_EMAILS` are always administrators and can't be removed in the Portal. <br>• **Approver keys:** an administrator pastes the line `company-deploy approver keygen` printed (`email=ed25519:<base64>`) (`POST /admin/access/keys`). The email must be an account's, and a key already in use, under any email, is refused. Only the public key is stored (table `approver_keys`); the private key never leaves the approver's machine, as before. A removed key stays as a row, marked revoked, so past approvals' fingerprints still name their owner. Keys in `PLATFORM_APPROVER_KEYS` can't be removed in the Portal. <br>• **Never the last key:** with no key at all, owners approve their own production deployments (DEC-017's fallback). So the Portal refuses to remove the last key (`409 last_approver_key`). Adding the first key makes signed approval required at once. <br>• **At once, no restart:** platform-api keeps the Portal's grants in memory, read at start and after every change, and checks them on every request. <br>• **Who and how:** administrators only, from a Portal session (an API key gets `403 session_required`). Every change is audited (`access.grant_admin`, `access.revoke_admin`, `access.add_approver_key`, `access.revoke_approver_key`) and told to every administrator and approver and to the account concerned, so a change nobody expected is seen. <br>• **The risk accepted:** before, adding an approver needed someone with access to the host. Now a stolen administrator session can add a key and approve production with it. That is mitigated by the notifications, the audit trail and session-only access, not prevented. There is no setting to turn the Portal's part off; that is an open item if a host needs the old guarantee back. <br>Rejected: (a) is what the owner asked to replace. (b) loses the fixed base that keeps the platform from being locked out. |
| Target Phase | Before Production Go-Live |

#### DEC-039 — Checkout: an Application's Co-workers Pull Its Source

| Field | Detail |
|---|---|
| Topic | Someone added to an application (`grant_application_access`) telling Claude Code "I'll work on this app" and getting its files |
| Question | Who may pull an application's source onto their machine, and which source? |
| Options Considered | (a) Same readers as source history: owners, administrators and approvers. (b) Only the application's own co-workers: active owners, co-owners and contributors. (c) Anyone signed in. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-26)** |
| Resolution | **Asked for by the owner; (b).** <br>• `GET /applications/{id}/checkout[?build=]` serves the source archive of the newest successful build of the application **or its dev copy** (or the build named), with its SHA-256 and which build it is in headers. MCP tool `checkout_application` unpacks it into a new, empty folder after checking the hash and refusing unsafe paths and links; the skill says when to use it. <br>• **Who:** an active owner, co-owner or contributor of the application or its dev copy, checked by the platform on every call. Anyone else gets `403 not_a_coworker`, including administrators and approvers: they read sources to review them (source history, DEC-017), which is not taking a copy to work on. A revoked co-worker is refused at once. <br>• **Audit:** every checkout is recorded (`source.checkout`, on the application, with the build). <br>• **What it is not:** no git history, no `.env` or secrets (the upload never had them). *(Amended by DEC-040: a deploy over a co-worker's newer version is now refused, and sync_application merges; co-workers are counted on the application only, not on its dev copy alone.)* <br>• It changes the MCP server and skill, so every employee updates their client once. <br>Rejected: (a) gives administrators and approvers a working copy nobody asked for. (c) defeats ownership. |
| Target Phase | Before Production Go-Live |

#### DEC-040 — Working Together on an Application

| Field | Detail |
|---|---|
| Topic | Several employees (owners, co-owners, contributors), each with Claude Code in their own folder, changing one application without losing each other's work, and asking each other for changes |
| Question | What stops one co-worker's deploy from silently replacing another's, how does a folder catch up, and how does "this page doesn't look right" reach the right person? |
| Options Considered | (a) Keep "the later deploy replaces the earlier" (DEC-039) and leave coordination to people. (b) A git server per application. (c) The platform refuses a deploy that would replace a newer version; the MCP merges three-way on the employee's machine; requests are kept per application. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-12-26)** |
| Resolution | **Asked for by the owner; (c), in one PR.** Amends DEC-039. <br>• **A folder's version:** `<project>/.company-deploy/project.json` (never uploaded, its own `.gitignore`) records the application and the build the folder last matched: checked out, synced, or made by its last deploy. <br>• **No deploy over a newer version:** a build upload (`POST /applications/{id}/build` and `/dev`) names that build in `X-Base-Build`. The platform refuses (`409 newer_version`) when the newest successful build of the application or its dev copy is a different one, (`409 coworker_building`) while someone else's build is running, and (`409 newer_version`) an upload that names none while someone else made the newest. One person working alone is never refused. A base that isn't one of the application's successful builds is `400 unknown_base`. The race between two uploads in the same instant is not closed (a short window: the check runs before the build starts). <br>• **Sync:** the MCP's `sync_application` downloads the base and the newest builds (co-workers only, SHA-256 checked) and merges each file of the service folders: changed only there taken, only here kept, both in different lines merged, both in the same or neighbouring lines (or binary) a conflict. A conflict leaves the local file alone, writes the other version under `.company-deploy/conflicts/`, and deploys from the folder are refused until `sync_application(conflicts_resolved=true)`. Line endings don't count as a change. <br>• **Told:** after a co-worker's build succeeds, everyone else who works on the application is notified (category `coworking`). <br>• **Requests:** table `app_requests` (migration 0038). Anyone who works on the application raises one (title, detail, page, for one co-worker or anyone), takes it, marks it done (note required) or dismissed (note required), or reopens it. Each step is audited (`request.*`) and notified to those concerned. MCP `get_requests` (with no application: what waits for the caller everywhere), `raise_request`, `update_request`; the Portal's application page has a **Requests** card. Administrators and approvers aren't co-workers here either: they have concerns (DEC-034). <br>• **Co-workers are the application's owners:** someone added to an application now joins its dev copy, with the same role, the first time they deploy to it (before, only whoever made the copy could build on it: verification found a contributor refused). Revoking someone from the application revokes them on its dev copy too, and only the application's own owners count as co-workers for checkout, sync and requests. <br>• It changes the MCP server and skill: every employee updates once. <br>Rejected: (a) loses work silently, which is what the owner asked to stop. (b) is a new service to run and teach, and the platform already keeps every build's source. |
| Target Phase | Before Production Go-Live |
---

## 9. Operational

#### DEC-023 — Scale-to-Zero Idle Timeout Default and Configurability

| Field | Detail |
|---|---|
| Topic | Exact scale-to-zero idle timeout default and whether it's configurable per app or platform-wide |
| Question | What is the default idle-timeout period before a stateless workload scales to zero, and can individual applications override the platform default via deployment.yaml, or is it fixed platform-wide? |
| Why It Matters | Directly affects cold-start user experience (see RISK-018) and infrastructure cost savings; too short a timeout causes constant cold starts, too long undermines the cost benefit that motivates scale-to-zero in the first place. |
| Options Considered | (a) Fixed platform-wide default (e.g., 15 minutes) with no per-app override; (b) platform-wide default with a per-app override within a bounded range; (c) fully per-app configurable with no platform default. |
| Recommendation | (b) — a sensible default with a bounded override range gives flexibility without letting every app opt out and defeat the purpose. |
| Decision Owner | Platform Administrator |
| Status | Open |
| Target Phase | Before Technical Design |

#### DEC-024 — Availability/SLA Targets: Control Plane vs. Hosted Apps

| Field | Detail |
|---|---|
| Topic | Exact availability/SLA targets for the platform control plane vs. individual hosted apps |
| Question | What are the target availability/SLA percentages for (a) the platform control plane (MCP, Platform API, Deployment Controller) and (b) individual hosted applications, and do they differ by resource tier or environment? |
| Why It Matters | Needed for the Non-Functional Requirements document and to size redundancy/HA investment appropriately (ties to DEC-009 and RISK-016, the control-plane single-point-of-failure risk). |
| Options Considered | (a) A single company-wide target for both control plane and apps (simplest); (b) tiered targets — higher for the control plane than for individual dev/small-tier apps; (c) no formal SLA for MVP, targets set after baseline monitoring data exists. |
| Recommendation | (c) for MVP — publish monitoring dashboards first, commit to formal SLA targets once baseline data exists, to avoid committing to unrealistic numbers. |
| Decision Owner | Platform Administrator + Management / Auditor |
| Status | Open |
| Target Phase | Before Production Go-Live |

#### DEC-025 — RPO/RTO Targets and Backup Retention for Disaster Recovery

| Field | Detail |
|---|---|
| Topic | RPO/RTO targets for backup/disaster recovery, and backup retention period |
| Question | What Recovery Point Objective and Recovery Time Objective apply to platform-hosted application databases and to the platform's own control-plane state, and how long are backups retained? |
| Why It Matters | Drives the Backup and Recovery Requirements and the Database Manager module's backup automation design; also affects the multi-region decision (DEC-009). |
| Options Considered | (a) Uniform RPO/RTO and retention for all apps regardless of tier; (b) tiered targets by `resources.tier` or by a criticality flag; (c) no formal target for MVP — best-effort daily backup only. |
| Recommendation | (c) for MVP with a documented best-effort daily backup and 30-day retention as a provisional placeholder, moving to (b) once application criticality classification exists. |
| Decision Owner | IT Administrator + Application Owner |
| Status | **Decided (2026-10-23)** — schedule and retention; no RPO/RTO figure was set |
| Resolution | Decided by the platform owner on 2026-10-23. Each application's database gets:<br>• a **full backup every Sunday**;<br>• a **differential backup Monday to Saturday** (what changed since that Sunday's full);<br>• once the next Sunday's full has succeeded, the previous week's backups are **deleted**;<br>• the option to opt out entirely (`database: backup: none` in `deployment.yaml`).<br><br>Implementation (`services/platform-api`, "How Database Backups work"):<br>• logical dumps (`mysqldump` / `pg_dump`); a differential is a line-level delta of the day's dump against Sunday's;<br>• from 01:00 Asia/Bangkok by default;<br>• compressed, sealed with the platform's secret key, and kept in the `platform-backups` volume on the platform host;<br>• owners can also back up on request and restore any backup from the Admin Portal; a restore first backs up what it replaces.<br><br>What this gives is, in effect, an RPO of up to one day; no RTO was set. Backups sit on the same host as the databases, so IT must copy the volume off the host for protection against losing the host. |
| Target Phase | Before Production Go-Live |

#### DEC-026 — Platform Support Model / On-Call Ownership

| Field | Detail |
|---|---|
| Topic | Platform support model and on-call ownership |
| Question | Who provides support for the platform itself (not individual hosted apps) outside business hours, and what are the committed response times for a control-plane outage? |
| Why It Matters | A platform that automates deployment still needs an accountable operator when the automation itself breaks; without this, RISK-016 (control-plane single point of failure) has no defined incident-response path. |
| Options Considered | (a) Business-hours-only support for MVP, with documented risk acceptance for after-hours outages; (b) formal on-call rotation within the Platform Administrator team; (c) outsourced/managed support (most relevant if a Managed Container Platform is chosen in DEC-004). |
| Recommendation | (a) for MVP given team size and cost constraints, with (b) revisited once the platform hosts production-tier applications. |
| Decision Owner | IT Administrator + Platform Administrator |
| Status | Open |
| Target Phase | Before Production Go-Live |

#### DEC-027 — Application Log Retention

| Field | Detail |
|---|---|
| Topic | How long application logs (Module S) are kept before purge |
| Question | FR-088 requires logs to be retained for a period and then purged, and leaves the period TBD. What is it? |
| Why It Matters | Without a period nothing is purged and the platform database grows without bound; too short loses evidence for troubleshooting. |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-23)** |
| Resolution | **90 days.** platform-api deletes application log lines older than 90 days, hourly (`LOG_RETENTION_DAYS=90`; 0 would keep them forever). This covers what applications print (Module S) only. The audit log is immutable by design (FR-106) and its retention remains DEC-010. Metric retention (NFR-032) was decided later: DEC-035. |
| Target Phase | Before Production Go-Live |

---

#### DEC-028 — Alert Thresholds and Notification Rhythm

| Field | Detail |
|---|---|
| Topic | When FR-092 raises an alert, and how often it tells people |
| Question | FR-092 requires alerts on metric thresholds and defers the numbers, which no other requirement sets. What are they, and how often should an ongoing problem be announced? |
| Options Considered | Three threshold sets were proposed on 2026-10-23: A (strict), B (balanced) and C (lenient). |
| Decision Owner | Platform owner |
| Status | **Decided (2026-10-23)** |
| Resolution | **Rhythm** (chosen explicitly): announce once when an alert starts, once more when it becomes critical, at most once an hour while it continues, and once when it clears. **Thresholds:** set B, the proposed default; the owner chose the rhythm and did not pick another set:<br>• 5xx rate over 5 minutes, judged from 20 requests: warning 5%, critical 20%;<br>• mean latency over 5 minutes: warning 1 s, critical 3 s;<br>• CPU sustained over 10 minutes: warning 85%, critical 95%;<br>• memory over 5 minutes, as a share of the limit (the host's RAM, since there are no quotas): warning 80%, critical 95%;<br>• the host's data disk: warning 85%, critical 95%.<br><br>Each is overridable (`ALERT_*`). Application alerts go to the application's owners; platform alerts go to `PLATFORM_ADMIN_EMAILS`. Delivery is the in-app inbox only, since no external channel has been chosen (DEC-018 remains open). |
| Target Phase | Before Production Go-Live |

---

## 10. Summary: Decisions That Block Each Major Phase Gate

| Target Phase | Blocking Decisions |
|---|---|
| Before UX/DX Design | DEC-021 |
| Before Solution Architecture sign-off | DEC-004, DEC-008, DEC-009, DEC-010, DEC-011, DEC-013, DEC-015 |
| Before Technical Design | DEC-001, DEC-002, DEC-003, DEC-005, DEC-006, DEC-007, DEC-014, DEC-017, DEC-023 |
| Before Development | DEC-018 |
| Before UAT | DEC-022 |
| Before Production Go-Live | DEC-012, DEC-016, DEC-019, DEC-020, DEC-024, DEC-025, DEC-026 |

This log should be treated as a **standing agenda** for Management/IT/Security review meetings during Discovery and Requirements Analysis. No item should still be `Open` when its Target Phase's gate review occurs; an item still open at its gate should either block the gate or be explicitly risk-accepted by its Decision Owner with the acceptance recorded in this document.

**As of 2026-09-11**, DEC-001, DEC-002, DEC-003, DEC-004 (revised), DEC-005, and DEC-009 are Decided, and DEC-007 is Deferred (not needed for v1) — see each entry above. The remaining items listed as blocking "Before Technical Design"/"Before Solution Architecture sign-off" above (DEC-006, DEC-008, DEC-010, DEC-011, DEC-013, DEC-015) are still genuinely Open.

---

## 11. Confirmed Technology Stack (Resolved 2026-08-28; revised 2026-09-11)

Originally following the resolution of **DEC-004** (Option C — K3s + Knative, self-hosted), the implementation-language decisions below were confirmed. **DEC-004 was revised 2026-09-11** (see §5) to a single existing on-prem Linux host running Docker + Docker Compose, not a Kubernetes cluster — the rows below marked *(revised)* reflect that change; the language choices (Go/Python/TypeScript) are unaffected and stand as originally confirmed. These remain Technical Design–phase decisions (`09_SDLC.md`), recorded here for traceability rather than as new `DEC-xxx` entries since they follow directly from DEC-004 and do not require further Management/IT sign-off.

| Component | Technology | Rationale |
|---|---|---|
| Company Deployment Skill | Markdown | Instruction set read directly by Claude Code — not executable code (`08_Company_Deployment_Skill.md`) |
| Company Deployment MCP (MOD-16) | Python | Fast to build; strong fit for AI/tool-orchestration workloads and the MCP ecosystem's reference tooling |
| Platform API (MOD-17) | Go | Infrastructure-facing control-plane service; concurrency and reliability under many simultaneous deployment requests |
| Deployment Controller (MOD-06) *(revised)* | Go, implemented as part of Platform API | Not a separate Kubernetes-controller-pattern service as originally envisioned — deploys, health-checks, and scales containers directly via the Docker Engine API (`internal/runtimeengine`), called in-process from the same Go binary as the rest of the control plane. Simpler than a standalone controller and appropriate for a single-host deployment. |
| Frontend Admin Portal (MOD-18) | React + TypeScript | Matches the platform's own supported frontend stack; existing team proficiency |
| Database | PostgreSQL | Already the platform's designated supported database (`12_Data_Requirements.md`) — reused for the platform's own control-plane data, not only hosted applications |
| Container format | Docker | Standard image format |
| Orchestration *(revised)* | Docker Compose, on a single existing on-prem host | Not K3s — see DEC-004's 2026-09-11 revision: no cluster is being stood up for this platform. |
| Scale-to-zero *(revised)* | Platform-native (Go), implemented directly in the Platform API | Not Knative — see DEC-004's revision. Idle detection, cold-start-on-request through a stable proxy address, and continuous health monitoring/remediation are all implemented directly against the Docker Engine API (Modules L and R) rather than delegated to a Kubernetes-native serverless layer. Satisfies `NFR-004`/`NFR-008` (`03_Non_Functional_Requirements.md`) the same as the original plan intended, by a different mechanism. |

**Explicitly confirmed constraints this stack must satisfy** (per direct instruction):
- **Self-hosted on Docker, not a public cloud–managed platform and not a Kubernetes cluster.** *(Revised 2026-09-11.)* Stricter than both 10_System_Architecture.md's primary recommendation (Option D, Managed Container Platform) and the original DEC-004 resolution (Option C, K3s+Knative) — the platform runs on Docker Compose, on a single existing on-prem host, per DEC-004's revision. `10_System_Architecture.md` §5 should be read with this override in mind.
- **Backend replaceable without impacting the frontend.** The Platform API (Go) and MCP Server (Python) may change implementation independently of the React/TS Admin Portal, as long as the versioned Business API contract (`13_API_Requirements.md`) is preserved. Formalized as `NFR-051` in `03_Non_Functional_Requirements.md` §3.13.

Because the Platform API sits behind the same Business API contract consumed by an MCP Server (Python) and a Frontend Admin Portal (React/TS), the Business API's language-agnostic contract (REST+JSON, per the recommendation in `13_API_Requirements.md`) becomes load-bearing across three different language runtimes — its versioning discipline (already required by `13_API_Requirements.md` §7) is now a harder constraint, not just good practice.

New decisions identified during later phases should be appended as `DEC-027`, `DEC-028`, … — existing IDs must never be renumbered or reused.
