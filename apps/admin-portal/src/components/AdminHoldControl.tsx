import { useState } from "react";
import { adminResumeApplication, adminSuspendApplication } from "../api/client";
import type { Application } from "../api/types";
import type { Identity } from "../identity";

// An administrator's suspension (DEC-030), on the application's own page:
// any running application, with a reason its owners are told. Only an
// administrator can resume it. The Platform API refuses anyone else; the
// page shows this to administrators only.
export function AdminHoldControl({
  app,
  identity,
  onChanged,
}: {
  app: Application;
  identity: Identity;
  onChanged: () => void;
}) {
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = (action: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    action()
      .then(() => {
        setAsking(false);
        setReason("");
        onChanged();
      })
      .catch((err) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setBusy(false));
  };

  let body;
  if (app.hold) {
    body = (
      <button type="button" disabled={busy} onClick={() => run(() => adminResumeApplication(identity, app.id))}>
        Resume as administrator
      </button>
    );
  } else if (app.lifecycle_status !== "running" && app.lifecycle_status !== "suspended") {
    body = <p className="hint">Only a running or suspended application can be suspended.</p>;
  } else if (!asking) {
    body = (
      <button type="button" onClick={() => setAsking(true)}>
        Suspend as administrator…
      </button>
    );
  } else {
    body = (
      <form
        className="dash-hold-control"
        onSubmit={(e) => {
          e.preventDefault();
          run(() => adminSuspendApplication(identity, app.id, reason));
        }}
      >
        <input
          aria-label={`Why suspend ${app.name}`}
          placeholder="Reason (the owners are told)"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          required
        />
        <button type="submit" disabled={busy || reason.trim() === ""}>
          Suspend
        </button>
        <button type="button" disabled={busy} onClick={() => setAsking(false)}>
          Cancel
        </button>
      </form>
    );
  }

  return (
    <div className="admin-hold-control">
      <h3>Administrator</h3>
      <p className="hint">
        Suspend any application for a security or technical problem. Its owners are told the reason, and only an
        administrator can resume it.
      </p>
      {body}
      {error && <div className="error-text" role="alert">{error}</div>}
    </div>
  );
}
