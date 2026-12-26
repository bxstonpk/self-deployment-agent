import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useIdentity } from "../context/IdentityContext";
import {
  addApproverKey,
  getAccess,
  grantAdmin,
  listAccounts,
  resetPassword,
  revokeAdmin,
  revokeApproverKey,
} from "../api/client";
import { ApiError, type AccessOverview, type AccountSummary } from "../api/types";

function when(iso?: string): string {
  return iso ? new Date(iso).toLocaleString() : "—";
}

function passwordState(a: AccountSummary): { label: string; className: string } {
  if (!a.has_password) return { label: "never set", className: "badge badge-neutral" };
  if (a.password_must_change) return { label: "temporary", className: "badge badge-warning" };
  return { label: "set", className: "badge badge-success" };
}

function message(err: unknown): string {
  return err instanceof ApiError ? err.message : String(err);
}

// Every account, for platform administrators: password resets (DEC-037),
// and who is an administrator or holds an approver key (DEC-038), set here
// without editing .env or restarting. What the settings (.env) set is shown
// but can only be changed there.
export function Users() {
  const { identity } = useIdentity();
  const [accounts, setAccounts] = useState<AccountSummary[] | null>(null);
  const [access, setAccess] = useState<AccessOverview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [issued, setIssued] = useState<{ email: string; password: string } | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [keyLine, setKeyLine] = useState("");
  const [keyLabel, setKeyLabel] = useState("");

  const load = useCallback(async () => {
    if (!identity) return;
    try {
      const [users, acc] = await Promise.all([listAccounts(identity), getAccess(identity)]);
      setAccounts(users.users);
      setAccess(acc);
    } catch (err) {
      setError(message(err));
    }
  }, [identity]);

  useEffect(() => {
    void load();
  }, [load]);

  // Runs one change, then reads everything again.
  async function act(key: string, run: () => Promise<string | void>) {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      const done = await run();
      if (done) setNotice(done);
      await load();
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(null);
    }
  }

  function onReset(a: AccountSummary) {
    if (!identity) return;
    if (
      !window.confirm(
        `Reset the password of ${a.email}? Their current password stops working and their Portal sign-ins end. ` +
          "Their Claude Code machines keep working.",
      )
    )
      return;
    void act(`reset:${a.id}`, async () => {
      const out = await resetPassword(identity, a.id);
      setIssued({ email: a.email, password: out.temporary_password });
    });
  }

  function onGrant(a: AccountSummary) {
    if (!identity) return;
    if (!window.confirm(`Make ${a.email} a platform administrator? They can then do everything you can here.`)) return;
    void act(`admin:${a.id}`, async () => {
      await grantAdmin(identity, a.id);
      return `${a.email} is now an administrator.`;
    });
  }

  function onRevoke(a: AccountSummary) {
    if (!identity) return;
    if (!window.confirm(`Remove ${a.email}'s administrator access?`)) return;
    void act(`admin:${a.id}`, async () => {
      await revokeAdmin(identity, a.id);
      return `${a.email} is no longer an administrator.`;
    });
  }

  function onAddKey(e: FormEvent) {
    e.preventDefault();
    if (!identity) return;
    void act("key:add", async () => {
      const out = await addApproverKey(identity, keyLine.trim(), keyLabel.trim());
      setKeyLine("");
      setKeyLabel("");
      return `Approver key added for ${out.key.email} (${out.key.fingerprint}).`;
    });
  }

  function onRemoveKey(id: string, email: string, fingerprint: string) {
    if (!identity) return;
    if (!window.confirm(`Remove the approver key ${fingerprint} of ${email}? It can no longer sign approvals.`)) return;
    void act(`key:${id}`, async () => {
      await revokeApproverKey(identity, id);
      return `Approver key of ${email} removed.`;
    });
  }

  const adminSource = (email: string) =>
    access?.admins.find((x) => x.email.toLowerCase() === email.toLowerCase())?.source;
  const settingsKeys = access?.keys.filter((k) => k.source === "settings").length ?? 0;
  const totalKeys = access?.keys.length ?? 0;

  return (
    <div className="page">
      <div className="page-header">
        <h1>Users</h1>
      </div>
      <p className="hint">
        Everyone with an account, who is an administrator, and who can sign production approvals. Changes here take
        effect at once. Entries marked <span className="badge badge-neutral">.env</span> come from the platform's
        settings and can only be changed there. To change your own password, use <Link to="/account">Your account</Link>.
      </p>
      {error && (
        <div className="error-banner" role="alert">
          {error}
        </div>
      )}
      {notice && (
        <div className="info-banner" role="status">
          {notice}
        </div>
      )}
      {issued && (
        <div className="info-banner" role="status">
          <p>
            Temporary password for <strong>{issued.email}</strong>. Give it to them in person or by phone. It is not
            shown again:
          </p>
          <code data-testid="temporary-password">{issued.password}</code>
          <p>They sign in with it and must choose a new password before anything else works.</p>
          <p>
            <button onClick={() => setIssued(null)}>Done</button>
          </p>
        </div>
      )}
      {accounts === null ? (
        <p>Loading…</p>
      ) : (
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>Email</th>
                <th>Name</th>
                <th>Department</th>
                <th>Role</th>
                <th>Password</th>
                <th>Last sign-in</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {accounts.map((a) => {
                const pw = passwordState(a);
                const self = identity?.email.toLowerCase() === a.email.toLowerCase();
                const source = adminSource(a.email);
                return (
                  <tr key={a.id}>
                    <td>{a.email}</td>
                    <td>{a.full_name}</td>
                    <td>{a.department || "—"}</td>
                    <td>
                      {a.is_admin && <span className="badge badge-info">administrator</span>}{" "}
                      {source === "settings" && <span className="badge badge-neutral">.env</span>}{" "}
                      {a.is_approver && <span className="badge badge-info">approver</span>}
                      {!a.is_admin && !a.is_approver && "—"}
                      {a.status !== "active" && <span className="badge badge-neutral">{a.status}</span>}
                    </td>
                    <td>
                      <span className={pw.className}>{pw.label}</span>
                    </td>
                    <td>{when(a.last_login_at)}</td>
                    <td className="row-actions">
                      {!a.is_admin && (
                        <button onClick={() => onGrant(a)} disabled={busy !== null}>
                          Make administrator
                        </button>
                      )}
                      {a.is_admin && source === "portal" && !self && (
                        <button onClick={() => onRevoke(a)} disabled={busy !== null}>
                          Remove administrator
                        </button>
                      )}
                      {!self && (
                        <button onClick={() => onReset(a)} disabled={busy !== null}>
                          {busy === `reset:${a.id}` ? "Resetting…" : "Reset password…"}
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <h2>Approver keys</h2>
      <p className="hint">
        {access?.signed_approvals
          ? "Production deployments go ahead only on a decision signed with one of these keys. "
          : "No approver key yet: an application's own owner approves its production deployments. Adding a key makes signed approval required at once. "}
        The private half stays on the approver's machine; the platform keeps only the public key.
      </p>
      {access && access.keys.length > 0 && (
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>Approver</th>
                <th>Fingerprint</th>
                <th>Label</th>
                <th>Added</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {access.keys.map((k) => (
                <tr key={k.id ?? `${k.source}:${k.fingerprint}`}>
                  <td>{k.email}</td>
                  <td>
                    <code>{k.fingerprint}</code>
                  </td>
                  <td>{k.label || "—"}</td>
                  <td>
                    {k.source === "settings" ? (
                      <span className="badge badge-neutral">.env</span>
                    ) : (
                      `${when(k.added_at)} by ${k.added_by}`
                    )}
                  </td>
                  <td>
                    {k.source === "portal" && k.id && (
                      <button
                        onClick={() => onRemoveKey(k.id!, k.email, k.fingerprint)}
                        disabled={busy !== null || totalKeys <= 1}
                        title={totalKeys <= 1 ? "The last key can't be removed" : undefined}
                      >
                        Remove
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {access && settingsKeys === 0 && totalKeys === 1 && (
        <p className="hint">The last key can't be removed: add another first.</p>
      )}
      <form className="stack-form" onSubmit={onAddKey}>
        <label>
          Public key
          <textarea
            required
            rows={2}
            spellCheck={false}
            placeholder="name@company.com=ed25519:AAAA…"
            value={keyLine}
            onChange={(e) => setKeyLine(e.target.value)}
          />
        </label>
        <p className="hint">
          On the approver's own machine, run <code>company-deploy approver keygen</code> and paste the line it prints.
          The email in it must be an account here.
        </p>
        <label>
          Label (optional)
          <input value={keyLabel} maxLength={100} placeholder="e.g. IT notebook" onChange={(e) => setKeyLabel(e.target.value)} />
        </label>
        <button type="submit" className="button-primary" disabled={busy !== null || keyLine.trim() === ""}>
          {busy === "key:add" ? "Adding…" : "Add approver key"}
        </button>
      </form>
    </div>
  );
}
