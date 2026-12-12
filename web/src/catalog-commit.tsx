import { useState } from "react";
import { GitBranch } from "lucide-react";
import type {
  CatalogGitChange,
  CatalogGitRequest,
  DeliveryDetail,
  GitConnection,
} from "./api/generated";
import { post } from "./git-request";
import { useData } from "./use-data";

function AppliedRevision({ change }: { change: CatalogGitChange }) {
  const [tick, setTick] = useState(0);
  const { data, error, busy } = useData<DeliveryDetail>(
    "/api/v1/namespaces/" +
      encodeURIComponent(change.kustomizationNamespace) +
      "/delivery/Kustomization/" +
      encodeURIComponent(change.kustomizationName),
    tick,
  );
  const revision = data?.applied;
  const applied =
    data?.item.health === "ready" &&
    (revision === change.commit ||
      revision?.endsWith("@sha1:" + change.commit));
  return (
    <>
      <p>
        Committed <code>{change.commit.slice(0, 12)}</code> to {change.branch}.
      </p>
      <strong role="status">
        {busy
          ? "Checking Flux…"
          : error
            ? "Unable to check Flux"
            : applied
              ? "Flux applied this commit"
              : "Waiting for Flux"}
      </strong>
      {error && <p role="alert">{error}</p>}
      {revision && (
        <p>
          Last applied <code>{revision}</code>
        </p>
      )}
      <p className="hint">
        Refresh the lifecycle report to check controller health. If a newer
        revision has already applied, verify the chart pins in Git.
      </p>
      <button type="button" onClick={() => setTick(tick + 1)} disabled={busy}>
        Check Flux
      </button>
    </>
  );
}

export function CatalogCommit({
  action,
}: {
  action: CatalogGitRequest["action"];
}) {
  const git = useData<GitConnection>("/api/v1/git/connection", 0);
  const [change, setChange] = useState<CatalogGitChange>();
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!git.data?.enabled || !git.data.configured) return null;
  async function submit() {
    if (busy || change?.commit) return;
    setBusy(true);
    setError("");
    try {
      const request: CatalogGitRequest = change
        ? { action, review: change.review, confirmName: confirm }
        : { action };
      const next = await post<CatalogGitChange>(
        "/api/v1/catalog/cert-manager/git-change",
        request,
      );
      setChange(next);
    } catch (e) {
      setChange(undefined);
      setError(
        e instanceof Error ? e.message : "Check Git history before retrying.",
      );
    } finally {
      setConfirm("");
      setBusy(false);
    }
  }
  return (
    <section aria-label="Git change" style={{ overflowWrap: "anywhere" }}>
      <h4>Direct commit</h4>
      {error && <p role="alert">{error}</p>}
      {!change ? (
        <button type="button" onClick={submit} disabled={busy}>
          <GitBranch size={16} aria-hidden />
          {busy ? "Checking repository…" : "Review Git change"}
        </button>
      ) : (
        <>
          <strong>
            {change.repository} · {change.branch}
          </strong>
          <p>{change.path}</p>
          {change.commit ? (
            <AppliedRevision change={change} />
          ) : (
            <>
              <p>
                Update the chart and five image pins from commit{" "}
                <code>{change.base.slice(0, 12)}</code>. Flux will reconcile
                this branch automatically.
              </p>
              <details>
                <summary>Compare pinned versions</summary>
                <h5>Current</h5>
                <code style={{ whiteSpace: "pre-wrap" }}>{change.before}</code>
                <h5>Proposed</h5>
                <code style={{ whiteSpace: "pre-wrap" }}>{change.after}</code>
              </details>
              <label>
                Type cert-manager to commit
                <input
                  autoComplete="off"
                  value={confirm}
                  disabled={busy}
                  onChange={(e) => setConfirm(e.target.value)}
                />
              </label>
              <button
                className="primary"
                type="button"
                disabled={busy || confirm !== "cert-manager"}
                onClick={submit}
              >
                {busy ? "Committing…" : "Commit " + action}
              </button>
            </>
          )}
        </>
      )}
    </section>
  );
}
