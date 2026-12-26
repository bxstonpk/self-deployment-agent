import { useCallback, useEffect, useState, type FormEvent } from "react";
import { useIdentity } from "../context/IdentityContext";
import {
  getApplicationHead,
  listRequests,
  moveRequest,
  raiseRequest,
  type AppRequest,
  type ApplicationHead,
  type RequestStatus,
} from "../api/client";
import { ApiError } from "../api/types";

// Working together (DEC-040): requests between the people who work on the
// application, and who made its newest version. Shown only to them: the
// platform answers anyone else 403 not_a_coworker.

const STATUS_LABEL: Record<RequestStatus, string> = {
  open: "Open",
  in_progress: "In progress",
  done: "Done",
  dismissed: "Dismissed",
};

const STATUS_BADGE: Record<RequestStatus, string> = {
  open: "badge-warning",
  in_progress: "badge-info",
  done: "badge-success",
  dismissed: "badge-neutral",
};

const ROLE_LABEL: Record<string, string> = { primary: "owner", secondary: "co-owner", technical: "contributor" };

function when(iso: string): string {
  return new Date(iso).toLocaleString();
}

export function RequestsCard({ applicationId }: { applicationId: string }) {
  const { identity } = useIdentity();
  const [head, setHead] = useState<ApplicationHead | null>(null);
  const [requests, setRequests] = useState<AppRequest[]>([]);
  const [showAll, setShowAll] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [raising, setRaising] = useState(false);
  const [busy, setBusy] = useState(false);
  // The request a note is being written for, and what it will become.
  const [noting, setNoting] = useState<{ id: string; status: RequestStatus } | null>(null);
  const [note, setNote] = useState("");
  const [title, setTitle] = useState("");
  const [detail, setDetail] = useState("");
  const [page, setPage] = useState("");
  const [assignee, setAssignee] = useState("");

  const load = useCallback(() => {
    if (!identity) return;
    Promise.all([getApplicationHead(identity, applicationId), listRequests(identity, applicationId, showAll)])
      .then(([h, r]) => {
        setHead(h);
        setRequests(r.requests);
      })
      .catch((err) => {
        if (err instanceof ApiError && err.status === 403) setHidden(true);
        else setError(err instanceof Error ? err.message : String(err));
      });
  }, [identity, applicationId, showAll]);

  useEffect(() => {
    load();
  }, [load]);

  if (hidden || (!head && !error)) return null;

  async function act(fn: () => Promise<unknown>) {
    setBusy(true);
    setError(null);
    try {
      await fn();
      load();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function submitRaise(e: FormEvent) {
    e.preventDefault();
    if (!identity) return;
    const ok = await act(() =>
      raiseRequest(identity, applicationId, { title: title.trim(), detail, page, assignee_email: assignee }),
    );
    if (ok) {
      setRaising(false);
      setTitle("");
      setDetail("");
      setPage("");
      setAssignee("");
    }
  }

  async function submitNote(e: FormEvent) {
    e.preventDefault();
    if (!identity || !noting) return;
    const ok = await act(() => moveRequest(identity, applicationId, noting.id, noting.status, note.trim()));
    if (ok) {
      setNoting(null);
      setNote("");
    }
  }

  const me = identity?.email;
  return (
    <section className="card" aria-label="Requests">
      <h2>Requests</h2>
      {head && (
        <p className="hint">
          {head.head ? (
            <>
              Newest version: {head.head.by}, {when(head.head.at)}
              {head.head.dev_copy ? " (dev copy)" : ""}.{" "}
            </>
          ) : (
            "Nothing deployed yet. "
          )}
          Working on it: {head.coworkers.map((c) => `${c.email} (${ROLE_LABEL[c.role] ?? c.role})`).join(", ")}.
          {head.building.length > 0 && <> Building now: {head.building.map((b) => b.by).join(", ")}.</>}
        </p>
      )}

      {requests.length === 0 ? (
        <p>{showAll ? "No requests yet." : "No open requests."}</p>
      ) : (
        <ul className="request-list">
          {requests.map((r) => (
            <li key={r.id} className="request-item">
              <div>
                <strong>{r.title}</strong> <span className={`badge ${STATUS_BADGE[r.status]}`}>{STATUS_LABEL[r.status]}</span>
              </div>
              <div className="hint">
                From {r.raised_by_email}, {when(r.raised_at)} · for {r.assignee_email || "anyone"}
                {r.page && <> · page {r.page}</>}
              </div>
              {r.detail && <p>{r.detail}</p>}
              {r.resolution_note && (
                <p className="hint">
                  {r.status === "done" ? "Done" : "Dismissed"} by {r.resolved_by_email}: {r.resolution_note}
                </p>
              )}
              {noting?.id === r.id ? (
                <form onSubmit={submitNote} aria-label={`Note for ${r.title}`}>
                  <label>
                    {noting.status === "done" ? "What was done, and where to see it" : noting.status === "dismissed" ? "Why not" : "Why reopen it"}
                    <textarea value={note} onChange={(e) => setNote(e.target.value)} maxLength={1000} rows={2} />
                  </label>
                  <div className="action-row">
                    <button type="submit" disabled={busy || (noting.status !== "open" && note.trim() === "")}>
                      Save
                    </button>
                    <button type="button" disabled={busy} onClick={() => setNoting(null)}>
                      Cancel
                    </button>
                  </div>
                </form>
              ) : (
                <div className="action-row">
                  {r.status === "open" && (
                    <button type="button" disabled={busy} onClick={() => identity && act(() => moveRequest(identity, applicationId, r.id, "in_progress", ""))}>
                      {r.assignee_email && r.assignee_email !== me ? "Take it" : "Start"}
                    </button>
                  )}
                  {(r.status === "open" || r.status === "in_progress") && (
                    <>
                      <button type="button" disabled={busy} onClick={() => setNoting({ id: r.id, status: "done" })}>
                        Mark done…
                      </button>
                      <button type="button" disabled={busy} onClick={() => setNoting({ id: r.id, status: "dismissed" })}>
                        Dismiss…
                      </button>
                    </>
                  )}
                  {(r.status === "done" || r.status === "dismissed") && (
                    <button type="button" disabled={busy} onClick={() => setNoting({ id: r.id, status: "open" })}>
                      Reopen…
                    </button>
                  )}
                </div>
              )}
            </li>
          ))}
        </ul>
      )}

      <div className="action-row">
        <label>
          <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} /> Show done and dismissed
        </label>
        {!raising && (
          <button type="button" onClick={() => setRaising(true)}>
            New request…
          </button>
        )}
      </div>

      {raising && head && (
        <form className="concern-form" onSubmit={submitRaise} aria-label="New request">
          <label>
            What should change
            <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
          </label>
          <label>
            Details
            <textarea value={detail} onChange={(e) => setDetail(e.target.value)} maxLength={4000} rows={3} />
          </label>
          <label>
            Page or address
            <input value={page} onChange={(e) => setPage(e.target.value)} maxLength={500} placeholder={`/${head.application_name}/`} />
          </label>
          <label>
            For
            <select value={assignee} onChange={(e) => setAssignee(e.target.value)}>
              <option value="">Anyone who works on it</option>
              {head.coworkers
                .filter((c) => c.email !== me)
                .map((c) => (
                  <option key={c.email} value={c.email}>
                    {c.email}
                  </option>
                ))}
            </select>
          </label>
          <p className="hint">They are notified, and their AI assistant sees it the next time it asks (get_requests).</p>
          <div className="action-row">
            <button type="submit" disabled={busy || title.trim() === ""}>
              Send request
            </button>
            <button type="button" disabled={busy} onClick={() => setRaising(false)}>
              Cancel
            </button>
          </div>
        </form>
      )}

      {error && (
        <div className="error-banner" role="alert">
          {error}
        </div>
      )}
    </section>
  );
}
