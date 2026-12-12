import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import {
  acknowledgeConcern,
  closeConcern,
  markConcernFixed,
  reopenConcern,
  type AdminConcern,
} from "../api/client";
import type { Identity } from "../identity";

const STATUS_BADGE: Record<AdminConcern["status"], string> = {
  open: "badge-danger",
  acknowledged: "badge-warning",
  fixed: "badge-info",
  closed: "badge-neutral",
};

type Asking = null | "fixed" | "close" | "reopen";

// One administrator's concern (DEC-034) and what the person looking at it
// may do: the owners acknowledge it and mark it fixed, an administrator
// closes or reopens it. Only a hint: the Platform API checks every move.
export function ConcernItem({
  concern: c,
  identity,
  isAdmin,
  isOwner,
  showApplication = false,
  onChanged,
}: {
  concern: AdminConcern;
  identity: Identity;
  isAdmin: boolean;
  isOwner: boolean;
  showApplication?: boolean;
  onChanged: (c: AdminConcern) => void;
}) {
  const [asking, setAsking] = useState<Asking>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const active = c.status === "open" || c.status === "acknowledged";

  const run = (action: () => Promise<AdminConcern>) => {
    setBusy(true);
    setError(null);
    action()
      .then((updated) => {
        setAsking(null);
        setNote("");
        onChanged(updated);
      })
      .catch((err) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setBusy(false));
  };

  const submitNote = (e: FormEvent) => {
    e.preventDefault();
    if (asking === "fixed") run(() => markConcernFixed(identity, c.application_id, c.id, note));
    else if (asking === "close") run(() => closeConcern(identity, c.id, note));
    else if (asking === "reopen") run(() => reopenConcern(identity, c.id, note));
  };

  const noteLabel =
    asking === "fixed" ? "What was fixed (required)" : asking === "close" ? "Why close it (optional)" : "Why reopen it (optional)";
  const submitLabel = asking === "fixed" ? "Mark fixed" : asking === "close" ? "Close" : "Reopen";

  return (
    <li className={`concern-item${c.blocks_production ? " concern-blocking" : ""}`}>
      <div className="concern-head">
        <span className={`badge ${c.severity === "blocking" ? "badge-danger" : "badge-info"}`}>{c.severity}</span>
        <span className={`badge ${STATUS_BADGE[c.status]}`}>{c.status}</span>
        {showApplication && (
          <Link to={`/applications/${c.application_id}`} className="concern-app">
            {c.application_name}
          </Link>
        )}
        <strong className="concern-title">{c.title}</strong>
      </div>
      {c.blocks_production && <p className="error-text">Blocks production deployments until it is fixed or closed.</p>}
      {c.where && (
        <p>
          <code>{c.where}</code>
        </p>
      )}
      {c.detail && <p className="concern-detail">{c.detail}</p>}
      {c.evidence && <p className="hint">Evidence: {c.evidence}</p>}
      <ul className="concern-trail hint">
        <li>
          Raised by {c.raised_by_email}, {new Date(c.raised_at).toLocaleString()}
        </li>
        {c.acknowledged_at && (
          <li>
            Acknowledged by {c.acknowledged_by_email}, {new Date(c.acknowledged_at).toLocaleString()}
          </li>
        )}
        {c.fixed_at && (
          <li>
            Fixed by {c.fixed_by_email}, {new Date(c.fixed_at).toLocaleString()}: {c.fix_note}
          </li>
        )}
        {c.closed_at && (
          <li>
            Closed by {c.closed_by_email}, {new Date(c.closed_at).toLocaleString()}
            {c.close_note ? `: ${c.close_note}` : ""}
          </li>
        )}
        {!c.closed_at && c.close_note && <li>Reopened: {c.close_note}</li>}
      </ul>
      {asking ? (
        <form className="concern-note" onSubmit={submitNote}>
          <input
            aria-label={noteLabel}
            placeholder={noteLabel}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            maxLength={1000}
            required={asking === "fixed"}
          />
          <button type="submit" disabled={busy || (asking === "fixed" && note.trim() === "")}>
            {submitLabel}
          </button>
          <button type="button" disabled={busy} onClick={() => setAsking(null)}>
            Cancel
          </button>
        </form>
      ) : (
        <div className="action-row">
          {isOwner && c.status === "open" && (
            <button type="button" disabled={busy} onClick={() => run(() => acknowledgeConcern(identity, c.application_id, c.id))}>
              Acknowledge
            </button>
          )}
          {isOwner && active && (
            <button type="button" onClick={() => setAsking("fixed")}>
              Mark fixed…
            </button>
          )}
          {isAdmin && c.status !== "closed" && (
            <button type="button" onClick={() => setAsking("close")}>
              Close…
            </button>
          )}
          {isAdmin && !active && (
            <button type="button" onClick={() => setAsking("reopen")}>
              Reopen…
            </button>
          )}
        </div>
      )}
      {error && (
        <div className="error-text" role="alert">
          {error}
        </div>
      )}
    </li>
  );
}
