import { useEffect, useState } from "react";
import type { ConsoleUpdate } from "./api/generated";
import { deskRequest, DeskResponseError } from "./desk-profile";
import { preferenceKey } from "./preference-key";
import { remindLater } from "./update-notice";

const phases: Record<string, string> = {
  queued: "Checking the Helm release",
  backup: "Backing up settings",
  updating: "Updating Cluster Desk",
  verifying: "Verifying startup",
  rollback: "Restoring the previous version",
  complete: "Upgrade verified",
  blocked: "Upgrade stopped before installation",
  restored: "Previous version restored",
  recovery: "Manual recovery required",
};
const finished = ["complete", "blocked", "restored", "recovery"];
const messages: Record<string, string> = {
  disabled: "Update checks are disabled for this installation.",
  current: "Cluster Desk is up to date.",
  unavailable:
    "No current release information. Check the connection and signing key.",
  unverified: "No verified update path for this build.",
};

export function ConsoleUpdates() {
  const key = preferenceKey("console-operation");
  const [operation, setOperation] = useState(
    () => sessionStorage.getItem(key) || "",
  );
  const [data, setData] = useState<ConsoleUpdate>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [paused, setPaused] = useState("");
  const [missing, setMissing] = useState(false);
  const [retry, setRetry] = useState(0);
  const [confirmation, setConfirmation] = useState("");
  useEffect(() => {
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const started = Date.now();
    const poll = async () => {
      try {
        const next = await deskRequest<ConsoleUpdate>(
          operation
            ? "updates/operations/" + encodeURIComponent(operation)
            : "updates",
          "GET",
          undefined,
          {},
          abort.signal,
        );
        if (abort.signal.aborted) return;
        if (
          !operation &&
          next.operationId &&
          next.operationId !== sessionStorage.getItem(key + "-seen")
        ) {
          setOperation(next.operationId);
        }
        setData(next);
        setError("");
        if (!operation || finished.includes(next.phase || "")) return;
      } catch (cause) {
        if (abort.signal.aborted) return;
        if (operation && cause instanceof DeskResponseError && cause.status === 404) {
          // The updater retains only its latest operation. Don't loop if
          // the summary still names the missing operation.
          sessionStorage.setItem(key + "-seen", operation);
          sessionStorage.removeItem(key);
          setMissing(true);
          setData(undefined);
          setOperation("");
          return;
        }
        setError(
          operation
            ? "Waiting for Cluster Desk to reconnect. You may need to sign in again."
            : "Could not check update settings.",
        );
        if (!operation) return;
      }
      if (Date.now() - started > 600000) {
        setError(
          "Check the independent updater before retrying. No new upgrade has been submitted.",
        );
        return;
      }
      timer = setTimeout(poll, 4000);
    };
    void poll();
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  }, [operation, retry]);

  async function send(action: "check" | "review" | "apply") {
    setBusy(true);
    setMissing(false);
    setError("");
    try {
      const payload =
        action === "review"
          ? { target: data?.target }
          : action === "apply"
            ? { reviewId: data?.reviewId, idempotencyKey: confirmation }
            : undefined;
      const next = await deskRequest<ConsoleUpdate>(
        "updates/" + action,
        "POST",
        payload,
      );
      if (action === "review") setConfirmation(crypto.randomUUID());
      if (action === "apply" && next.operationId) {
        sessionStorage.setItem(key, next.operationId);
        setOperation(next.operationId);
        setData({ ...next, revision: data?.revision, phase: "queued" });
      } else setData(next);
    } catch (e) {
      if (action === "apply" && e instanceof DeskResponseError && e.status === 409) {
        setConfirmation("");
        setData(undefined);
      }
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  function reset() {
    if (operation) sessionStorage.setItem(key + "-seen", operation);
    sessionStorage.removeItem(key);
    setData(undefined);
    setOperation("");
    setRetry((x) => x + 1);
  }
  const reviewing = !!data?.reviewId,
    phase = data?.phase || "";
  const proposal = data?.state === "proposal";
  const active = !!operation && !finished.includes(phase);
  return (
    <section className="console-update" aria-busy={busy}>
      <div className="ds-heading">
        <h2 aria-live="polite">
          {phases[phase] ||
            (reviewing
              ? proposal
                ? "Review Git changes"
                : "Review upgrade"
              : "Cluster Desk updates")}
        </h2>
        {data && !operation && !reviewing && data.state !== "disabled" && (
          <button disabled={busy} onClick={() => send("check")}>
            Check now
          </button>
        )}
      </div>
      {missing && <p role="status">The previous operation is no longer available. Showing the latest update status.</p>}
      {error && (
        <p role="alert">
          {error}{" "}
          <button onClick={() => setRetry((x) => x + 1)}>Refresh status</button>
          {operation && <button onClick={reset}>Return to updates</button>}
        </p>
      )}
      {!data && !error && <p role="status">Reading update status…</p>}
      {data && (
        <>
          {data.summary && !operation && <p>{data.summary}</p>}
          <div className="ds-sheet">
            <div className="ds-line">
              <span>Installed</span>
              <b>{data.current}</b>
            </div>
            {data.target && (
              <div className="ds-line">
                <span>{operation ? "Target" : "Available"}</span>
                <div>
                  <b>{data.target}</b> ·{" "}
                  <a
                    target="_blank"
                    rel="noreferrer"
                    href={
                      "https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v" +
                      encodeURIComponent(data.target)
                    }
                  >
                    Release notes
                  </a>
                </div>
              </div>
            )}
            <div className="ds-line">
              <span>Channel</span>
              <span>
                {data.channel.charAt(0).toUpperCase() + data.channel.slice(1)}
              </span>
            </div>
            {data.lastCheck && (
              <div className="ds-line">
                <span>Last verified</span>
                <time>{new Date(data.lastCheck).toLocaleString()}</time>
              </div>
            )}
            {data.revision && (
              <div className="ds-line">
                <span>Original release</span>
                <span>
                  {data.namespace} / {data.release} · Revision {data.revision}
                </span>
              </div>
            )}
            {reviewing && !proposal && (
              <div className="ds-line">
                <span>Encrypted backup</span>
                <span>Required before restart</span>
              </div>
            )}
          </div>
          {!operation && (
            <p role="status">{data.reason || messages[data.state]}</p>
          )}
          {!operation &&
            ["disabled", "guided", "unverified"].includes(data.state) && (
              <p>
                <a
                  href="https://github.com/zoom-jaredallen/cluster-desk/blob/main/docs/console-updates.md"
                  target="_blank"
                  rel="noreferrer"
                >
                  View update setup and recovery instructions
                </a>
              </p>
            )}
          {data.owner === "flux" && data.commit && !operation && (
            <div className="ds-sheet">
              <div className="ds-line">
                <span>Chart commit</span>
                <code>{data.commit}</code>
              </div>
              <div className="ds-line">
                <span>Image digest</span>
                <code>{data.digest}</code>
              </div>
            </div>
          )}
          {data.repository && (
            <p>
              {data.repository} · {data.base}
            </p>
          )}
          {data.pullUrl && (
            <p>
              <a href={data.pullUrl} target="_blank" rel="noreferrer">
                Open draft pull request
              </a>
            </p>
          )}
          {reviewing && !proposal && (
            <p>
              The console will disconnect briefly. Close terminal sessions
              before upgrading. You may need to sign in again.
            </p>
          )}
          {((reviewing && !proposal) || active || phase === "recovery") &&
            data.release && (
              <p>
                If the console stays offline, inspect the updater before making
                changes.
                <br />
                <code>
                  kubectl -n {data.namespace} get configmap {data.release}
                  -updates-status -o yaml
                </code>
              </p>
            )}
          {phase === "blocked" && (
            <p>
              Check the release, backup key and updater status before trying
              again.
            </p>
          )}
          {phase === "restored" && (
            <p>
              The new version failed verification. Your original release is
              running.
            </p>
          )}
          {phase === "complete" && (
            <p>Running {data.current}. Reload to use the updated interface.</p>
          )}
          <div className="ds-inline">
            {reviewing && (
              <button disabled={busy} onClick={reset}>
                Cancel
              </button>
            )}
            {!operation &&
              !reviewing &&
              data.target &&
              !data.pullUrl &&
              paused !== data.target && (
                <button
                  onClick={() => {
                    remindLater(data.target!);
                    setPaused(data.target!);
                  }}
                >
                  Remind me in 7 days
                </button>
              )}
            {!operation && (data.state === "available" || proposal) && (
              <button
                className="primary"
                disabled={busy}
                onClick={() => send(reviewing ? "apply" : "review")}
              >
                {reviewing
                  ? proposal
                    ? "Create draft pull request"
                    : "Upgrade to " + data.target
                  : "Review update"}
              </button>
            )}
            {operation && !active && (
              <button
                onClick={() => {
                  reset();
                  if (phase === "complete") location.reload();
                }}
              >
                Done
              </button>
            )}
          </div>
        </>
      )}
    </section>
  );
}
