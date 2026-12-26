import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { useIdentity } from "../context/IdentityContext";
import { changePassword } from "../api/client";
import { ApiError } from "../api/types";

// The signed-in employee's own account: changing the password (DEC-037).
// After an administrator's reset this is the only page shown, until a new
// password is set (the Platform API refuses everything else meanwhile).
export function Account() {
  const { identity, signIn } = useIdentity();
  const navigate = useNavigate();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const forced = identity?.mustChangePassword === true;

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!identity) return;
    setError(null);
    setDone(null);
    if (next !== confirm) {
      setError("The new password and its confirmation don't match.");
      return;
    }
    if (next.length < 10 || next.length > 72) {
      setError("The new password must be 10 to 72 characters.");
      return;
    }
    setBusy(true);
    try {
      const out = await changePassword(identity, current, next);
      setCurrent("");
      setNext("");
      setConfirm("");
      if (forced) {
        signIn({ ...identity, mustChangePassword: false });
        navigate("/applications", { replace: true });
        return;
      }
      setDone(
        out.other_sessions_ended > 0
          ? `Password changed. ${out.other_sessions_ended} other sign-in(s) were signed out.`
          : "Password changed.",
      );
    } catch (err) {
      setError(err instanceof ApiError ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="page page-narrow">
      <h1>{forced ? "Set a new password" : "Your account"}</h1>
      {identity && !forced && (
        <p className="hint">
          Signed in as <strong>{identity.email}</strong>
          {identity.name ? ` (${identity.name})` : ""}.
        </p>
      )}
      {forced && (
        <div className="info-banner" role="status">
          An administrator reset your password. Enter the temporary password they gave you, then choose a new one.
          Nothing else works until you do.
        </div>
      )}
      {error && (
        <div className="error-banner" role="alert">
          {error}
        </div>
      )}
      {done && (
        <div className="info-banner" role="status">
          {done}
        </div>
      )}
      <h2>Change password</h2>
      <form onSubmit={onSubmit}>
        <label>
          {forced ? "Temporary password" : "Current password"}
          <input
            type="password"
            required
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
          />
        </label>
        <label>
          New password
          <input
            type="password"
            required
            minLength={10}
            maxLength={72}
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
          />
        </label>
        <label>
          New password again
          <input
            type="password"
            required
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </label>
        <p className="hint">
          10 to 72 characters. Your other Portal sign-ins are signed out; your Claude Code machines keep their keys.
        </p>
        <button type="submit" className="button-primary" disabled={busy}>
          {busy ? "Saving…" : "Change password"}
        </button>
      </form>
    </div>
  );
}
