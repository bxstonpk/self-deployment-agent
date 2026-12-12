import { useState, type FormEvent } from "react";
import { raiseConcern, type AdminConcern, type ConcernSeverity, type NewConcern } from "../api/client";
import type { Identity } from "../identity";

// An administrator raising a concern on an application (DEC-034). Analytics
// fills it in from an error route; the application page starts it empty.
// The Platform API checks that the caller is an administrator.
export function RaiseConcernForm({
  identity,
  applicationId,
  applicationName,
  initial,
  onRaised,
  onCancel,
}: {
  identity: Identity;
  applicationId: string;
  applicationName: string;
  initial?: Partial<NewConcern>;
  onRaised: (c: AdminConcern) => void;
  onCancel: () => void;
}) {
  const [severity, setSeverity] = useState<ConcernSeverity>(initial?.severity ?? "advisory");
  const [title, setTitle] = useState(initial?.title ?? "");
  const [detail, setDetail] = useState(initial?.detail ?? "");
  const [environment, setEnvironment] = useState<"" | "dev" | "production">(initial?.environment ?? "");
  const [service, setService] = useState(initial?.service ?? "");
  const [method, setMethod] = useState(initial?.method ?? "");
  const [route, setRoute] = useState(initial?.route ?? "");
  const [evidence, setEvidence] = useState(initial?.evidence ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    raiseConcern(identity, applicationId, { severity, title, detail, environment, service, method, route, evidence })
      .then(onRaised)
      .catch((err) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setBusy(false));
  };

  return (
    <form className="concern-form" onSubmit={submit} aria-label={`Raise a concern on ${applicationName}`}>
      <fieldset className="concern-severity">
        <legend>Severity</legend>
        <label>
          <input type="radio" name="severity" checked={severity === "advisory"} onChange={() => setSeverity("advisory")} />
          Advisory: the owners are told and decide when to fix it
        </label>
        <label>
          <input type="radio" name="severity" checked={severity === "blocking"} onChange={() => setSeverity("blocking")} />
          Blocking: production deployments are refused until it is fixed or you close it (dev never is)
        </label>
      </fieldset>
      <label>
        Title
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
      </label>
      <label>
        What to fix, and why
        <textarea value={detail} onChange={(e) => setDetail(e.target.value)} maxLength={4000} rows={3} />
      </label>
      <div className="concern-where">
        <label>
          Environment
          <select value={environment} onChange={(e) => setEnvironment(e.target.value as "" | "dev" | "production")}>
            <option value="">Any</option>
            <option value="production">production</option>
            <option value="dev">dev</option>
          </select>
        </label>
        <label>
          Service
          <input value={service} onChange={(e) => setService(e.target.value)} placeholder="api" />
        </label>
        <label>
          Method
          <input value={method} onChange={(e) => setMethod(e.target.value)} placeholder="POST" />
        </label>
        <label>
          Route
          <input value={route} onChange={(e) => setRoute(e.target.value)} placeholder="/orders/:id" />
        </label>
      </div>
      <label>
        Evidence
        <textarea value={evidence} onChange={(e) => setEvidence(e.target.value)} maxLength={1000} rows={2} />
      </label>
      <p className="hint">The owners are notified, and their AI reads it the next time it asks.</p>
      <div className="action-row">
        <button type="submit" disabled={busy || title.trim() === ""}>
          Raise concern
        </button>
        <button type="button" disabled={busy} onClick={onCancel}>
          Cancel
        </button>
      </div>
      {error && (
        <div className="error-text" role="alert">
          {error}
        </div>
      )}
    </form>
  );
}
