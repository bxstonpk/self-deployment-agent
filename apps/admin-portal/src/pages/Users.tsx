import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { useIdentity } from "../context/IdentityContext";
import { listAccounts, resetPassword } from "../api/client";
import { ApiError, type AccountSummary } from "../api/types";

function when(iso?: string): string {
  return iso ? new Date(iso).toLocaleString() : "—";
}

function passwordState(a: AccountSummary): { label: string; className: string } {
  if (!a.has_password) return { label: "never set", className: "badge badge-neutral" };
  if (a.password_must_change) return { label: "temporary", className: "badge badge-warning" };
  return { label: "set", className: "badge badge-success" };
}

// Every account, for platform administrators (DEC-037), and a password
// reset for an employee who forgot theirs. The temporary password is shown
// here once; signed in with it, the account can only set a new one.
export function Users() {
  const { identity } = useIdentity();
  const [accounts, setAccounts] = useState<AccountSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [issued, setIssued] = useState<{ email: string; password: string } | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!identity) return;
    try {
      setAccounts((await listAccounts(identity)).users);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : String(err));
    }
  }, [identity]);

  useEffect(() => {
    void load();
  }, [load]);

  async function onReset(a: AccountSummary) {
    if (!identity) return;
    if (
      !window.confirm(
        `Reset the password of ${a.email}? Their current password stops working and their Portal sign-ins end. ` +
          "Their Claude Code machines keep working.",
      )
    )
      return;
    setBusy(a.id);
    setError(null);
    try {
      const out = await resetPassword(identity, a.id);
      setIssued({ email: a.email, password: out.temporary_password });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : String(err));
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="page">
      <div className="page-header">
        <h1>Users</h1>
      </div>
      <p className="hint">
        Everyone with an account. Administrators come from <code>PLATFORM_ADMIN_EMAILS</code> and approvers from{" "}
        <code>PLATFORM_APPROVER_KEYS</code> in the platform's settings. To change your own password, use{" "}
        <Link to="/account">Your account</Link>.
      </p>
      {error && (
        <div className="error-banner" role="alert">
          {error}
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
                return (
                  <tr key={a.id}>
                    <td>{a.email}</td>
                    <td>{a.full_name}</td>
                    <td>{a.department || "—"}</td>
                    <td>
                      {a.is_admin && <span className="badge badge-info">administrator</span>}{" "}
                      {a.is_approver && <span className="badge badge-info">approver</span>}
                      {!a.is_admin && !a.is_approver && "—"}
                      {a.status !== "active" && <span className="badge badge-neutral">{a.status}</span>}
                    </td>
                    <td>
                      <span className={pw.className}>{pw.label}</span>
                    </td>
                    <td>{when(a.last_login_at)}</td>
                    <td>
                      {!self && (
                        <button onClick={() => void onReset(a)} disabled={busy !== null}>
                          {busy === a.id ? "Resetting…" : "Reset password…"}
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
    </div>
  );
}
