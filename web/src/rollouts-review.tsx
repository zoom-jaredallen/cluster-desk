import { ExchangeUnavailable, requestJSONWithStatus } from "./json-request";
import { useEffect, useRef, useState } from "react";
import type {
  RolloutChange,
  RolloutChangeResult,
  RolloutRevision,
  RolloutWorkload,
  StorageConfirm,
} from "./api/generated";
import { Drawer, Pair } from "./components";

class RolloutConflict extends Error {}

type Review = { result: RolloutChangeResult; confirm: StorageConfirm };

export function RolloutReview({
  workload,
  operation,
  revision,
  close,
  accepted,
}: {
  workload: RolloutWorkload;
  operation: RolloutChange["operation"];
  revision?: RolloutRevision;
  close: (refresh: boolean) => void;
  accepted: (result: RolloutChangeResult) => void;
}) {
  const [review, setReview] = useState<Review>();
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController>(null);
  const confirmation = useRef<HTMLInputElement>(null);
  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);

  const title = operation === "rollback" ? "Review rollback" : "Review restart";
  const ns = encodeURIComponent(workload.namespace);
  const name = encodeURIComponent(workload.name);
  const endpoint =
    "/api/v1/namespaces/" +
    ns +
    "/operations/rollouts/" +
    workload.kind +
    "/" +
    name;
  const applying = busy && !!review;
  const dismiss = () => close(stale);
  const canConfirm = !review || typed === workload.name;

  async function submit() {
    if (busy || !canConfirm) return;
    if (stale) return dismiss();
    if (review && review.confirm.expires <= Date.now() / 1000) {
      setReview(undefined);
      setTyped("");
      setError("The admission review expired. Run a new admission review.");
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    const draft: RolloutChange = {
      operation,
      targetUid: workload.uid,
      targetGeneration: workload.generation,
    };
    if (revision) {
      draft.revisionName = revision.name;
      draft.revisionUid = revision.uid;
      draft.revisionVersion = revision.resourceVersion;
    }
    if (review) draft.confirm = { ...review.confirm, name: typed };
    try {
      const { status, data: result } = await requestJSONWithStatus<RolloutChangeResult>(endpoint, {
        method: "POST", body: draft, signal: controller.signal,
        failure: (status, message) => status === 409
          ? new RolloutConflict(message || "The rollout changed. Refresh and select the action again.")
          : Error(message || "Kubernetes could not confirm this rollout change."),
      });
      if (controller.signal.aborted) return;
      if (status === 202 && result.state === "accepted") {
        accepted(result);
      } else if (
        status === 200 &&
        result.state === "review" &&
        result.token &&
        result.expires
      ) {
        setReview({
          result,
          confirm: {
            name: workload.name,
            token: result.token,
            expires: result.expires,
          },
        });
      } else {
        throw new Error(
          "The rollout response was incomplete. Inspect the live workload before trying again.",
        );
      }
    } catch (cause) {
      if (controller.signal.aborted) return;
      if (review) setReview(undefined);
      setStale(cause instanceof RolloutConflict);
      setTyped("");
      setError(
        cause instanceof Error && !(cause instanceof ExchangeUnavailable)
          ? cause.message
          : review
            ? "Outcome unknown. Refresh the workload and check its generation and Pods before retrying."
            : "Admission review interrupted. Run a new review to continue.",
      );
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return (
    <Drawer
      title={title}
      onClose={dismiss}
      dismissible={!applying}
      footer={
        <>
          <button disabled={applying} onClick={dismiss}>Cancel</button>
          <button
            className="primary"
            type="submit"
            form="rollout-review-form"
            disabled={busy || !canConfirm}
          >
            {busy
              ? review
                ? "Applying…"
                : "Checking admission…"
              : review
                ? "Confirm " + operation
                : stale ? "Refresh workload" : "Run admission review"}
          </button>
        </>
      }
    >
      <form
        id="rollout-review-form"
        className="rollout-review"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <Pair name={workload.kind}>
          {workload.namespace} / {workload.name}
        </Pair>
        <Pair name="Update strategy">{workload.strategy}</Pair>
        {revision && (
          <Pair name="Selected revision">
            {revision.revision} · {revision.name}
          </Pair>
        )}
        {applying && <p role="status">Waiting for Kubernetes to confirm the request…</p>}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {review ? (
          <>
            <ul>
              {review.result.impact.map((impact) => (
                <li key={impact}>{impact}</li>
              ))}
            </ul>
            <label className="field">
              Type {workload.name} to confirm
              <input
                ref={confirmation}
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
            </label>
          </>
        ) : (
          <p>
            {operation === "rollback"
              ? "Restore the selected Pod template. Kubernetes will check admission before you can confirm."
              : "Request replacement Pods using the current template. Kubernetes will check admission before you can confirm."}
          </p>
        )}
      </form>
    </Drawer>
  );
}
