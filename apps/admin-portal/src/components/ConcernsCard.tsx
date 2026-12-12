import { useCallback, useEffect, useState } from "react";
import { ApiError } from "../api/types";
import { listApplicationConcerns, type AdminConcern } from "../api/client";
import type { Identity } from "../identity";
import { ConcernItem } from "./ConcernItem";
import { RaiseConcernForm } from "./RaiseConcernForm";

// The administrators' concerns on one application (DEC-034), on its page:
// the owners see what to fix and answer; an administrator raises, closes
// and reopens them. A dev copy's page shows its application's concerns.
export function ConcernsCard({
  identity,
  applicationId,
  applicationName,
  isAdmin,
  isOwner,
}: {
  identity: Identity;
  applicationId: string;
  applicationName: string;
  isAdmin: boolean;
  isOwner: boolean;
}) {
  const [concerns, setConcerns] = useState<AdminConcern[] | null>(null);
  const [showAll, setShowAll] = useState(false);
  const [raising, setRaising] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    listApplicationConcerns(identity, applicationId, showAll)
      .then((r) => {
        setConcerns(r.concerns ?? []);
        setError(null);
      })
      .catch((err) => {
        setConcerns([]);
        // Not an owner or administrator: nothing to show, nothing to say.
        if (!(err instanceof ApiError && (err.status === 403 || err.status === 404))) {
          setError(err instanceof Error ? err.message : String(err));
        }
      });
  }, [identity, applicationId, showAll]);

  useEffect(load, [load]);

  if (concerns === null) return null;
  if (!isAdmin && !isOwner && concerns.length === 0 && !error) return null;

  const blocking = concerns.filter((c) => c.blocks_production).length;

  return (
    <section className="card" aria-labelledby="concerns-heading">
      <h2 id="concerns-heading">Administrators' concerns</h2>
      <p className="hint">
        What a platform administrator asks to be fixed. The owners' AI reads these through the MCP; a blocking one stops
        production deployments, never dev.
      </p>
      {blocking > 0 && (
        <div className="error-banner" role="status">
          Production deployments are blocked by {blocking} concern{blocking === 1 ? "" : "s"} until{" "}
          {blocking === 1 ? "it is" : "they are"} fixed or closed.
        </div>
      )}
      <div className="action-row">
        <label className="inline-check">
          <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} />
          Show fixed and closed
        </label>
        {isAdmin && !raising && (
          <button type="button" onClick={() => setRaising(true)}>
            Raise a concern…
          </button>
        )}
      </div>
      {raising && (
        <RaiseConcernForm
          identity={identity}
          applicationId={applicationId}
          applicationName={applicationName}
          onRaised={() => {
            setRaising(false);
            load();
          }}
          onCancel={() => setRaising(false)}
        />
      )}
      {error && (
        <div className="error-text" role="alert">
          {error}
        </div>
      )}
      {concerns.length === 0 ? (
        <p className="hint">{showAll ? "No concerns have been raised." : "No open concerns."}</p>
      ) : (
        <ul className="concern-list">
          {concerns.map((c) => (
            <ConcernItem key={c.id} concern={c} identity={identity} isAdmin={isAdmin} isOwner={isOwner} onChanged={load} />
          ))}
        </ul>
      )}
    </section>
  );
}
