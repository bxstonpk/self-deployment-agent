import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError } from "../api/types";
import { listAllConcerns, type AdminConcern, type ConcernStatus } from "../api/client";
import { ConcernItem } from "../components/ConcernItem";
import { useIdentity } from "../context/IdentityContext";

type Filter = "active" | ConcernStatus | "all";

const FILTERS: { key: Filter; label: string }[] = [
  { key: "active", label: "Active (open or acknowledged)" },
  { key: "open", label: "Open" },
  { key: "acknowledged", label: "Acknowledged" },
  { key: "fixed", label: "Fixed, waiting for you" },
  { key: "closed", label: "Closed" },
  { key: "all", label: "All" },
];

// The administrators' concerns across every application (DEC-034): what
// is still open, what the owners say is fixed and waits to be closed.
// Raised from Analytics or an application's page.
export function Concerns() {
  const { identity } = useIdentity();
  const [concerns, setConcerns] = useState<AdminConcern[] | null>(null);
  const [filter, setFilter] = useState<Filter>("active");
  const [forbidden, setForbidden] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    if (!identity) return;
    listAllConcerns(identity)
      .then((r) => {
        setConcerns(r.concerns ?? []);
        setError(null);
      })
      .catch((err) => {
        if (err instanceof ApiError && err.status === 403) setForbidden(true);
        else setError(err instanceof Error ? err.message : String(err));
      });
  }, [identity]);

  useEffect(load, [load]);

  const shown = useMemo(() => {
    const all = concerns ?? [];
    if (filter === "all") return all;
    if (filter === "active") return all.filter((c) => c.status === "open" || c.status === "acknowledged");
    return all.filter((c) => c.status === filter);
  }, [concerns, filter]);

  const counts = useMemo(() => {
    const all = concerns ?? [];
    return {
      blocking: all.filter((c) => c.blocks_production).length,
      fixed: all.filter((c) => c.status === "fixed").length,
    };
  }, [concerns]);

  if (!identity) return null;
  if (forbidden) {
    return (
      <div className="page">
        <h1>Concerns</h1>
        <p className="error-banner">Only platform administrators can see every application's concerns.</p>
      </div>
    );
  }

  return (
    <div className="page">
      <div className="page-header">
        <h1>Concerns</h1>
      </div>
      <p className="hint">
        What you asked the application owners to fix. Raise one from Analytics (an error route) or from an application's
        page. A blocking concern stops that application's production deployments until it is fixed or closed.
      </p>
      {concerns && (
        <p>
          {counts.blocking} blocking production · {counts.fixed} marked fixed, waiting to be closed
        </p>
      )}
      <div className="action-row">
        <label>
          Show{" "}
          <select value={filter} onChange={(e) => setFilter(e.target.value as Filter)}>
            {FILTERS.map((f) => (
              <option key={f.key} value={f.key}>
                {f.label}
              </option>
            ))}
          </select>
        </label>
        <button type="button" onClick={load}>
          Refresh
        </button>
      </div>
      {error && <div className="error-banner">{error}</div>}
      {concerns === null ? (
        <p className="hint">Loading…</p>
      ) : shown.length === 0 ? (
        <p className="hint">No concerns here.</p>
      ) : (
        <ul className="concern-list">
          {shown.map((c) => (
            <ConcernItem
              key={c.id}
              concern={c}
              identity={identity}
              isAdmin
              isOwner={false}
              showApplication
              onChanged={(updated) => setConcerns((prev) => (prev ?? []).map((x) => (x.id === updated.id ? updated : x)))}
            />
          ))}
        </ul>
      )}
    </div>
  );
}
