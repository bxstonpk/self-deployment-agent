# LAN Deployment Standard — Claude Code machines deploying to the platform

How the platform is set up on the company LAN, and how every employee's
machine is set up so Claude Code can build and deploy development
applications through it. Unlike documents 01–17, this one describes what
is built and running, not requirements. Each claim names the script that
verified it.

## 1. The shape of it

```
 Employee's machine (Windows / macOS / Linux)            Platform host (Linux + Docker)
 ┌──────────────────────────────────────────┐   LAN    ┌─────────────────────────────────────────────┐
 │ Claude Code                               │          │ gateway :80  (nginx)                         │
 │   ├─ company-deployment skill             │  HTTP    │   /            Admin Portal                  │
 │   └─ Company Deployment MCP server ───────┼─────────▶│   /api/        Platform API ──▶ Postgres     │
 │        reads the machine's API key from   │          │   /<app>/      deployed applications         │
 │        ~/.company-deploy/credentials.json │          │   /downloads/  installer, MCP server, skill  │
 │ company-deploy (sign-in CLI)              │          │ Platform API ──▶ Docker: app containers,     │
 └──────────────────────────────────────────┘          │                  one MySQL per application   │
                                                        └─────────────────────────────────────────────┘
```

- One address for everything: the gateway. In examples below it is
  `http://platform-host:8080`.
- Nothing on an employee's machine talks to Docker, a database or the host
  directly — only to `/api/` through the MCP server, with the machine's
  own key.

## 2. The application standard

Every new application uses this stack. Starter code for each part is in
`company-deployment-skill/templates/`, which the installer puts on every
machine with the skill:

| Part | Standard | Runtime name in `deployment.yaml` |
|---|---|---|
| Frontend | React (Vite) | `react` |
| API | Python, JavaScript, TypeScript or Go | `python`, `nodejs`, `typescript`, `go` |
| Database | MySQL 8.4, one private instance per application | `database: type: mysql` |

Project layout and conventions (the templates already follow them):

```
my-app/
  deployment.yaml   # services: frontend (react) + api (<runtime>, port 8080); database: mysql
  frontend/         # npm run build -> build/, relative asset paths (Vite base: './')
  api/              # listens on $PORT, reads DATABASE_HOST/PORT/NAME/USER/PASSWORD
```

- **Addresses.** Deployed, an application is at `/<app>/` on the
  platform's address: the frontend at `/<app>/`, the API at
  `/<app>/api/`. Share that link; anyone on the LAN can open it. The bare
  `/<app>/` serves the service named `frontend` (or the only service);
  `/<app>/<service>/` reaches any other. The long form,
  `/run/<app>/<service>/`, still works. The Portal's pages and the
  gateway's own paths (`api`, `run`, `downloads`, `assets`,
  `applications`, `device`, `sign-in`, …) are reserved and can't be
  application names. The template frontend works out its API address from
  its own.
- **Credentials.** The platform generates the database password and
  injects it. Nobody writes a credential into source or
  `deployment.yaml`. Other secrets are set by the employee in the Admin
  Portal's **Secrets** section.
- **Images.** Runtime images carry no package manager, and every image
  must pass the CRITICAL-severity scan before it runs.
- **RESTful APIs, state in the address** (`DEC-032`).
  - APIs use resources as nouns and the method for the action. Search,
    filters, sort and paging are query parameters.
  - Pages are paths, never `/#/`; the build refuses hash routing. What a
    page shows is in the address's query, so Back, a refresh or a shared
    link shows the same thing.
  - The template's `index.html` sets `<base>` to the app's root, so a deep
    link such as `/<app>/items/7?q=pen` opens directly.

Verified: `services/platform-api/scripts/verify_lan_stack.py` deploys all
four combinations from the templates and checks each end to end (67
checks, including a real browser).

## 3. Setting up the platform host (IT, once)

**Requirements:**
- a Linux host with Docker Engine and the compose plugin;
- reachable from employees' machines on one TCP port (the gateway);
- outbound access to Docker Hub for base images, and to PyPI for
  machines installing the MCP server (or a mirror of each).

```bash
git clone <this repository> && cd Self-Deployment_Agent
cp .env.example .env
```

Set in `.env`:

| Variable | Value |
|---|---|
| `POSTGRES_PASSWORD` | a strong random value |
| `PLATFORM_SECRET_KEY` | `openssl rand -base64 32` — encrypts every stored secret; back it up, losing it makes every secret unreadable |
| `PLATFORM_ENROLLMENT_CODE` | the code you give employees so they can create an account (8+ characters) |
| `PLATFORM_ALLOWED_EMAIL_DOMAINS` | optional, e.g. `sti-th.com` |
| `GATEWAY_HOST_PORT` | the LAN port, e.g. `8080` |
| `PLATFORM_PUBLIC_BASE_URL` | the gateway as others reach it, e.g. `http://platform-host:8080` (application URLs are built from it) |
| `PLATFORM_PORTAL_URL` | the same address (machines' sign-in links point here) |
| `PLATFORM_AUTH_MODE` | leave as `token` |

```bash
docker compose up -d --build
curl http://platform-host:8080/api/healthz     # {"status":"ok"}
```

**Firewall.** Open only the gateway port to the LAN. Postgres is bound to
loopback. The Platform API's own port only needs to be reachable from the
host itself. Bind it to loopback with `PLATFORM_API_HOST_PORT=127.0.0.1:8090`.
A host firewall such as ufw won't stop it: Docker-published ports bypass it.

**HTTPS** (`DEC-031`). The gateway also serves HTTPS, on
`GATEWAY_HTTPS_PORT` (443 on the company host), with a self-signed
certificate from a company CA. HTTP keeps working alongside it.
1. On the host, from the repository root, make the certificate for every
   address people use:

   ```bash
   deploy/gateway/make-cert.sh 192.168.10.25        # add host names too, if any
   docker compose up -d gateway                     # its log says "platform https: on"
   ```

   It writes `tls/ca.crt`, `tls/server.crt` and `tls/server.key`, which
   are mounted into the gateway, and the CA's private key to
   `tls-ca/ca.key`. That key is never mounted or served. Keep it, with a
   copy offline, to issue the next certificate.
2. Each machine or browser that should trust HTTPS imports the CA once.
   It is at `/downloads/company-platform-ca.crt`; check its SHA-256
   fingerprint against the one the script printed.
   - Windows, current user, no admin rights:
     `certutil -user -addstore Root company-platform-ca.crt`.
   - For the whole company: a Group Policy that adds it to Trusted Root
     Certification Authorities.
   - Chrome and Edge use the Windows store. Firefox needs
     `security.enterprise_roots.enabled`.
3. The server certificate lasts 825 days. Run the script again before
   then, or for a new address. It reuses the CA, so machines need nothing
   new. `--new-ca` replaces the CA, and every machine must then trust the
   new one.

Without a certificate in `tls/`, the gateway serves HTTP only, as before.

**Claude Code machines over HTTPS.**
- The installers fetch the company CA into
  `~/.company-deploy/company-platform-ca.crt`. The MCP server and
  `company-deploy` trust it as well as the public authorities. Nothing else
  on the machine changes.
- An installer fetched over HTTPS points the machine at HTTPS. One fetched
  over HTTP points it at HTTP, unless HTTP is closed (below).
- Windows `curl` (Schannel) insists on a revocation check, which a private
  CA can't answer. Use `--ssl-no-revoke` with it.

**Closing HTTP.** Once HTTPS works:
1. In the host's `.env`, set:

   ```
   GATEWAY_HTTP_MODE=redirect
   PLATFORM_PUBLIC_BASE_URL=https://<address>
   PLATFORM_PORTAL_URL=https://<address>
   ```

   Then run `docker compose up -d`. The gateway logs `platform http: closed`.
2. Every HTTP address then redirects to HTTPS (302, so that it can be
   undone), except:
   - the installers, under `/downloads/`;
   - the company CA.

   A new machine still runs `irm http://<address>/downloads/install.ps1 |
   iex`. The installer fetches the CA, points the machine at HTTPS, and
   downloads over HTTP.
3. **Machines already set up.**
   - A machine on a release with the version check (installed or updated
     since 2026-10-26) is refused with `UPDATE_REQUIRED` at its next tool.
     It updates itself with the command it is given, over HTTP, and moves
     to HTTPS.
   - Its key carries over: a key issued for `http://<address>` is used on
     `https://<address>`, same host and path. Never the other way. So it
     stays signed in.
   - Until it updates, its `whoami` fails, because the old code can't read
     the redirect. Its other tools ask for the update.
   - A machine installed before 2026-10-26 needs the installer run again by
     hand.
4. **Browsers** warn about the certificate until the CA is trusted. See
   step 2 of HTTPS above (Group Policy for the whole company).
5. Verify scripts that go through the gateway need its `https://` address;
   the API's own port (`127.0.0.1:8090`) is unchanged.

`services/mcp-server/scripts/verify_https_only.py` checks all of this
against a gateway with HTTP closed.

**Reboots.** The platform's services, and every application's database,
start again by themselves when the host reboots. Applications' own
containers are replaced by the health sweeper within about a minute.
`services/platform-api/scripts/verify_host_restart.py` checks this on the
host.

**Base images.** Builds use the images already on the host; nothing pulls
newer ones automatically. Refresh them on a schedule (FR-022):

```bash
docker pull node:22-alpine golang:1.25-alpine python:3.12-alpine alpine:3.21 nginx:1.30-alpine mysql:8.4 aquasec/trivy:latest
```

**Seal the encryption key with the host's TPM** (`DEC-006`). After the
first start, follow `deploy/host/README.md`:
1. Seal `PLATFORM_SECRET_KEY` with `tpm-seal-key.sh` and keep the escrow
   copy offline.
2. Enable the unseal-at-boot unit.
3. Remove the key from `.env`.
4. Always start with `-f docker-compose.yml -f
   deploy/host/docker-compose.tpm.yml`.

**Approving deployments.** To require approval for `dev` as well, set
`APPROVAL_REQUIRED_ENVIRONMENTS=dev,production`; the company host does.
Claude learns the rule from `get_platform_info`. Production deployments wait for
the administrator's decision, signed with a private key that never leaves
their machine (`DEC-017`).
1. Once, on the administrator's machine, after the installer: run
   `company-deploy approver keygen`, choose a passphrase, and keep an
   offline copy of the key file.
2. An administrator pastes the line it prints on the Portal's **Users**
   page (**Approver keys → Add approver key**), and can make the same
   account an administrator there. It takes effect at once, with no
   restart (`DEC-038`). Putting the line in the host's `.env` as
   `PLATFORM_APPROVER_KEYS=…` (and the email in `PLATFORM_ADMIN_EMAILS`)
   still works, needs `docker compose up -d platform-api`, and can't be
   removed from the Portal.
3. From then on, `company-deploy approvals` lists what's waiting.
   `company-deploy review <id>` puts everything to read into one folder:
   - the exact source that was built, checked against the SHA-256 you
     sign;
   - the requester's `REVIEW.md` (workflow, structure and every file's
     path, data, what changed);
   - the test report, the scans and the text you'll sign.

   `company-deploy approve <id>` then signs (or `--reject --reason`).

   Or do all of it in the Admin Portal's **Approvals** page: read
   REVIEW.md and every file there, then pick the key file and type its
   passphrase to sign. The key is used in the browser tab only and never
   uploaded.
   A deployment that waits for approval without a `REVIEW.md` is refused
   before anything is built.

**Backups.** Every application database is backed up automatically
(`DEC-025`): a full every Sunday and a differential every other day, from
01:00 Asia/Bangkok. The previous week's set is deleted once a new full
succeeds. They are sealed with `PLATFORM_SECRET_KEY` and stored in the
`platform-backups` Docker volume. Copy that volume off the host on your
own schedule, and keep a copy of the key somewhere else: without it the
backups can't be opened. Owners restore from the Admin Portal
(**Backups** section).

**Rotating the enrollment code.** Change `PLATFORM_ENROLLMENT_CODE` and
run `docker compose up -d platform-api`. Existing accounts and keys are
unaffected.

## 4. Setting up an employee's machine (each employee, once)

Prerequisites:
- Claude Code installed and signed in;
- Python 3.11+;
- an account on the platform — create one in the Admin Portal with the
  enrollment code, or during step 2 below.

**Windows (PowerShell):**

```powershell
irm http://platform-host:8080/downloads/install.ps1 | iex
```

**macOS / Linux:**

```bash
curl -fsSL http://platform-host:8080/downloads/install.sh | sh
```

The installer:
1. checks it can reach the platform;
2. installs the MCP server and the `company-deploy` command in
   `~/.company-deploy/venv`;
3. installs the skill, with the templates, in
   `~/.claude/skills/company-deployment`;
4. registers the MCP server with Claude Code (user scope);
5. starts the sign-in. It prints a code and a link. Open the link, sign in
   with your own password, check the code matches and click
   **Approve**. The machine stores its own API key, which is never shown.

Running it again upgrades in place and keeps the machine signed in.

Machines don't stay behind. Each gateway build publishes one release of the
MCP server and skill at `/downloads/version.json`. A machine whose server or
skill is older is refused with `UPDATE_REQUIRED` before any work. Claude
runs the update command it is given (this installer, without signing in
again), asks the employee to restart Claude Code (`claude --continue`), and
carries on. Machines installed before this check existed need the installer
run once by hand. Details are in `services/mcp-server/README.md`, "Keeping a
machine up to date".

Verified:
- **Windows:** `install.ps1` was run for real in a throwaway user profile:
  installed, signed in, and `claude mcp list` reports the server
  connected. A re-run kept the same key.
- **Linux:** `install.sh` was run in a clean Linux container reaching the
  gateway as another LAN machine would. The credentials file is `600` in
  a `700` directory.
- **macOS:** not run on a Mac; the script uses only POSIX `sh`, `curl` and
  Python.

## 5. Deploying with Claude Code

Open the project in Claude Code and ask it to deploy, e.g. *"deploy this
to the dev environment as leave-tracker"*. The skill makes Claude:

1. **`whoami`** — if the machine isn't signed in, **`login`**, ask you to
   approve the code, then **`complete_login`**;
2. for a **new** application, follow the company standard from the start
   (DEC-029): **`get_standards`**; ask you what it's for, who uses it,
   whether it handles personal data, and which API language; then
   **`start_project`** (registers it with that profile and the standard
   `deployment.yaml`; nobody approves a start) and **`scaffold_project`**
   (the templates, `REVIEW.md` to fill in), which also deploys it to dev
   straight away and gives you the link: the platform is where you see
   your application, like a PaaS, never a local file. While writing it,
   **`check_project`** runs the platform's own dependency check. A library
   or stack outside the standard needs **`request_exception`**, decided by
   an administrator in the Portal's **Standards** page;
3. **deploy to dev**: it goes to the application's dev copy (`/<app>-dev/`), its own
   application and database, without approval; its data stays between deployments, and
   Claude records any test data it adds itself (`record_test_data`). Claude then asks:
   production, or keep changing? The first production deployment asks whether the dev
   data is real and should go with it (the approver signs that choice). While writing it,
   **`run_tests`**: the platform runs the tests (Go,
   Python, Node), so the machine needs no toolchain. `deploy_application`
   runs them again on what it builds, builds only if they pass, and
   attaches the platform's report for the approver;
4. **`validate_application`** against the live catalog (an existing
   application without a profile gets one through `start_project` first:
   a build refuses it otherwise);
5. **`deploy_application`** with **`project_path`** — the MCP server packs
   the service folders itself, leaving out `node_modules`, build output,
   `.git` and local secret files (`.env`, keys), and reports any it left
   out;
6. report the URLs (`/<app>/`, `/<app>/api/`).

**Verified with a real Claude Code session.** It was run headless with
only the MCP server and skill available. Given a project made of the React
and Go templates, it:
- wrote `deployment.yaml`;
- registered, validated and deployed the project to dev;
- reported the URLs.

The API answered through the gateway connected to its MySQL, and the
frontend was served. See section 8.

### Production goes to IT (DEC-033)

This platform is the development server; IT runs the applications for
real. When a production deployment goes live, the platform packs it for
IT as one `.tar`, by itself. Administrators and approvers download it from
the Portal's **IT handoff** page (every download is audited) and give it
to IT. Only promoted applications are packed.

The package runs anywhere with Docker, from itself alone:
`sha256sum -c SHA256SUMS`, `docker load -i images/images.tar`, fill in
`.env` from `.env.example`, `docker compose up -d`. It holds the images
(`docker save`), the production database as a dump (imported on the first
start), the build's source with the Dockerfiles the platform used, a proxy
that lays the application out as here (`/` and `/api/`), and a README with
the owners, the settings, and the addresses of other systems found in the
source. The settings' values (passwords, webhooks) are **not** in it: IT
asks the owners. Don't hand over `docker export` of the containers: it
keeps neither how they run nor the database's data, which is in a volume.

## 6. Security, in one place

- **Who can get an account:** anyone with the enrollment code and an email
  in an allowed domain. Passwords are bcrypt. Five wrong passwords lock
  an email out for 15 minutes.
- **Who a machine acts as:** the employee who approved its code, until its
  key expires (30 days) or is revoked in **Access keys**.
- **What a key can't do:** a key can't list, issue or revoke keys, or
  approve another machine. Those need the employee's own signed-in
  session, so Claude can't extend its own access.
- **What the platform stores:** hashes of keys and sessions, never the
  tokens. `verify_auth.py` checks a full database dump.
- **What a deployment can reach:** its own MySQL, on a private network no
  other application can reach.
- **HTTPS:** a self-signed company CA (`DEC-031`). It is trusted only where
  someone has imported it. Services outside the LAN can't verify it, and
  can't reach the platform anyway.
- **Authorization:** owners act on their own applications (`DEC-002`).
  Platform administrators (`PLATFORM_ADMIN_EMAILS`, plus those made on the
  Portal's Users page, `DEC-038`) see the Dashboard,
  manage the dependency rules and decide exceptions. They can also suspend
  any running application with a reason (`DEC-030`), and then only an
  administrator can resume it. Approvers (a key in
  `PLATFORM_APPROVER_KEYS` or added on the Users page) sign deployments.

## 7. Known gaps

- No SSO, MFA, or password reset (IT clears `users.password_hash`; the
  employee registers again with the code).
- Application containers also publish a random host port. An application
  is reachable on the host's address directly as well as through
  `/run/...`, bypassing the platform's request metrics. Applications have
  no platform authentication either way.
- One host, no high availability. Database backups (a full every Sunday,
  differentials Monday to Saturday, the previous week's deleted once a new
  full succeeds) are kept in the `platform-backups` volume on that same
  host. Copy the volume, and separately `PLATFORM_SECRET_KEY`, off the host.
- Resource quotas (Module M) are not enforced. To save memory, MySQL runs
  with a small configuration (`performance_schema` off, a 64 MB buffer
  pool), and a database sleeps (stopped, its data kept) while its
  application's API is scaled to zero, waking on the next request. That
  request is slower, by the time the database takes to start.
- An application whose first build or deployment fails, so that it never
  ran, is removed and its name freed; its owner is told to deploy again
  under the same name.
- Deploys run synchronously: the call returns when the deploy finishes.
- Machines need PyPI (or a mirror) to install the MCP server's
  dependencies. The gateway serves the MCP server itself, not its
  dependencies.

## 8. Verification index

| What | How |
|---|---|
| The four stacks build, deploy and run, incl. a real browser, isolation and password rotation | `services/platform-api/scripts/verify_lan_stack.py` |
| Authentication end to end, incl. the database holding no secret | `services/platform-api/scripts/verify_auth.py` |
| The MCP server over real stdio: sign-in, deploy, rebuild, rollback, secrets, logs, metrics, delete | `services/mcp-server/scripts/e2e_verify.py` |
| Development governance over real stdio: start, scaffold, a blocked library, an exception decided, the real build, no profile | `services/mcp-server/scripts/verify_governance.py` |
| Tests run by the platform over real stdio: pass, fail, busy, tested deploy, the approver's report, source mismatch | `services/mcp-server/scripts/verify_test_runs.py` |
| Dev copies over real stdio: own database and address, no approval, data kept, Claude's test data, data into the first production as signed, reset, archive | `services/mcp-server/scripts/verify_dev_copies.py` |
| Administrators' concerns (DEC-034) over real stdio: raised by an administrator only, read by the owners' AI, production refused while one is blocking (dev not), acknowledged, fixed with a note, reopened, closed, audited | `services/mcp-server/scripts/verify_admin_concerns.py` (restarts platform-api) |
| Scheduled runs (DEC-036) over real stdio: a bad schedule refused by validation; on the dev copy, Run now with the token, the job writing to its database, a second run refused, a timeout, a failure; in production, signed, the clock waking the stopped API at a real 5-minute boundary, once, and the owner notified of the failing schedule | `services/mcp-server/scripts/verify_schedules.py` (restarts platform-api; ~10 minutes) |
| IT handoff: promoted to production with a signed approval, packed by itself, made again with new data, downloaded, then run from the package alone with `docker load` + `docker compose up` | `services/platform-api/scripts/verify_handoff.py` |
| No container outlives its deployment: a woken API is stopped when the next version goes live, the database then sleeps, the orphan sweep removes a stray container within a minute; a build a restart interrupted is closed as failed and the next build goes through | `services/platform-api/scripts/verify_orphans.py` |
| Image retention: a rollback to a build whose images were removed is refused up front, the live version untouched | `services/platform-api/scripts/verify_image_retention.py` |
| Analytics collection: the cp_vid visitor cookie, every request stored with visitor, route and kind, host readings, minute/hour roll-ups matching the raw rows | `services/platform-api/scripts/verify_analytics_collection.py` |
| Analytics API: hits, actions, visits and visitors counted exactly by the rules on a seeded hour; resources, flow, errors, heatmap; admin-only | `services/platform-api/scripts/verify_analytics_api.py` (restarts platform-api) |
| Gateway routes, installers on Windows and Linux, a real Claude Code deploy | described in sections 4–5; run by hand for PR "LAN onboarding" |

## 9. สรุปภาษาไทย (Quick start)

**ฝ่าย IT (ทำครั้งเดียวบนเครื่อง server ของแพลตฟอร์ม):**
1. ตั้งค่า `.env` ตามตารางในหัวข้อ 3:
   - `PLATFORM_SECRET_KEY`
   - `PLATFORM_ENROLLMENT_CODE`
   - `PLATFORM_PUBLIC_BASE_URL` และ `PLATFORM_PORTAL_URL` = `http://<ชื่อเครื่อง>:8080`
2. รัน `docker compose up -d --build`
3. เปิด firewall เฉพาะพอร์ต gateway
4. แจ้งรหัสลงทะเบียน (enrollment code) ให้พนักงาน

**พนักงาน (ทำครั้งเดียวต่อเครื่อง):**
1. ติดตั้ง Claude Code และ Python 3.11 ขึ้นไป
2. รันคำสั่งติดตั้ง:
   - Windows: `irm http://<ชื่อเครื่อง>:8080/downloads/install.ps1 | iex`
   - macOS/Linux: `curl -fsSL http://<ชื่อเครื่อง>:8080/downloads/install.sh | sh`
3. ตัวติดตั้งจะแสดงรหัสและลิงก์ ให้เปิดลิงก์ เข้าสู่ระบบด้วยบัญชีของตัวเอง (หรือสมัครด้วย enrollment code) ตรวจว่ารหัสตรงกัน แล้วกด **Approve**
4. เครื่องจะได้ API key ของตัวเองเก็บไว้ในเครื่อง โดยไม่แสดงให้ใครเห็น

**เริ่มแอปใหม่:** บอก Claude Code ว่าอยากสร้างแอปอะไร Claude จะอ่านมาตรฐาน (`get_standards`) แล้วถามว่าแอปทำอะไร ใครใช้ เก็บข้อมูลส่วนบุคคลหรือไม่ และใช้ภาษาอะไร จากนั้นลงทะเบียนแอปพร้อมข้อมูลเหล่านี้ (`start_project`) ซึ่งไม่ต้องรออนุมัติ แล้วสร้างโปรเจกต์จาก templates (`scaffold_project`) ซึ่งจะ deploy ขึ้น dev ให้ทันทีและส่งลิงก์มาให้เปิดดูได้เลย (เหมือนมี server ของตัวเอง ไม่ต้องเปิดไฟล์ในเครื่อง) แก้อะไรก็ deploy dev ใหม่ ได้ลิงก์เดิม ระหว่างเขียนโค้ดจะใช้ `check_project` ตรวจกับกฎของบริษัท และใช้ `run_tests` ให้แพลตฟอร์มรันเทสให้ (เครื่องพนักงานไม่ต้องติดตั้ง Go, Node หรือ Python) ตอน deploy แพลตฟอร์มจะรันเทสอีกครั้งกับโค้ดที่จะ build จริง ถ้าเทสไม่ผ่านจะไม่ build และผู้อนุมัติจะเห็นรายงานเทสที่แพลตฟอร์มรันเอง ระหว่างพัฒนา การ deploy ไป dev จะขึ้นที่สำเนา dev ของแอป (`/<ชื่อแอป>-dev/`) ซึ่งมีฐานข้อมูลของตัวเอง ไม่ต้องรออนุมัติ และข้อมูลที่กรอกไว้ยังอยู่ทุกครั้งที่แก้แล้ว deploy ใหม่ ข้อมูลทดสอบที่ Claude ใส่เองจะถูกบันทึกไว้ ตอนขึ้น production ครั้งแรก Claude จะถามว่าข้อมูลใน dev เป็นข้อมูลจริงไหม ถ้าจริงจะย้ายไปด้วย (ผู้อนุมัติเห็นและเซ็นเรื่องนี้ด้วย) หลังจากนั้นข้อมูล production เป็นของ production เองและจะไม่ถูกทับ ถ้าต้องใช้ library หรือเทคโนโลยีนอกมาตรฐาน ต้องขอ exception (`request_exception`) แล้วรอผู้ดูแลระบบอนุมัติในหน้า **Standards** ของ Portal ก่อน ถ้า build เจอ library ที่บริษัทไม่อนุญาตโดยยังไม่ได้รับอนุมัติ build จะไม่ผ่าน

**การ deploy:** เปิดโปรเจกต์ใน Claude Code แล้วสั่ง เช่น "deploy แอปนี้ขึ้น dev ชื่อ leave-tracker"

มาตรฐานของแอป:
- **Frontend:** React
- **Backend (เลือกหนึ่ง):** Python, JavaScript, TypeScript หรือ Go
- **ฐานข้อมูล:** MySQL
- **โครงโปรเจกต์:** ใช้ templates ที่ติดมากับ skill

**ส่งต่อให้ IT (DEC-033):** แพลตฟอร์มนี้เป็น server สำหรับพัฒนา ส่วน IT เป็นผู้ขึ้นระบบจริง แอปไหนที่ production deploy ขึ้นรันสำเร็จ แพลตฟอร์มจะทำชุดส่งมอบเป็นไฟล์ `.tar` ให้เองโดยอัตโนมัติ (แอปที่ไม่ได้ promote จะไม่ถูกส่ง) ผู้ดูแลระบบหรือผู้อนุมัติดาวน์โหลดได้ที่หน้า **IT handoff** ใน Portal (ทุกการดาวน์โหลดถูกบันทึกใน audit log) แล้วส่งให้ IT ในไฟล์มี image ของแอป ข้อมูลฐานข้อมูล source พร้อม Dockerfile และ README บอกวิธีรัน IT รันได้ด้วย `docker load -i images/images.tar` แล้ว `docker compose up -d` หลังกรอก `.env` ค่า secret (รหัสผ่าน, webhook) ไม่อยู่ในไฟล์ มีแค่ชื่อ IT ต้องขอค่าจากเจ้าของแอป อย่าส่งไฟล์จาก `docker export` เพราะไม่มีข้อมูลฐานข้อมูลและไม่มีคำสั่งรันของแอป

ถ้าเครื่องหาย หรือเลิกใช้เครื่องนั้น ให้เข้า Admin Portal ที่หน้า **Access keys** แล้วกด **Revoke** key ของเครื่องนั้น
