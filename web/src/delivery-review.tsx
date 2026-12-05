import { useEffect, useRef, useState } from "react";
import type {
  DeliveryConfirm,
  DeliveryItem,
  DeliveryReconcile,
  DeliveryReconcileResult,
} from "./api/generated";
import { Drawer, Pair } from "./components";

export function DeliveryReview({
  item,
  endpoint,
  close,
  accepted,
}: {
  item: DeliveryItem;
  endpoint: string;
  close: () => void;
  accepted: (requestedAt: string) => void;
}) {
  const [review, setReview] = useState<DeliveryConfirm>();
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController>(null);
  const confirmation = useRef<HTMLInputElement>(null);

  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);

  async function submit() {
    if (busy || (review && typed !== item.name)) return;
    if (review && review.expires <= Date.now() / 1000) {
      setReview(undefined);
      setTyped("");
      setError("The admission review expired. Run a new admission review.");
      return;
    }
    const controller = new AbortController();
    const draft: DeliveryReconcile = {
      uid: item.uid,
      resourceVersion: item.resourceVersion,
    };
    if (review) draft.confirm = { ...review, name: typed };
    request.current = controller;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(endpoint + "/reconcile", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(draft),
        signal: controller.signal,
      });
      if (!response.ok) {
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        const detail = await response.json().catch(() => ({}));
        throw new Error(
          detail.message || "Kubernetes could not confirm this request.",
        );
      }
      const result: DeliveryReconcileResult = await response.json();
      if (controller.signal.aborted) return;
      if (
        response.status === 202 &&
        result.state === "accepted" &&
        result.requestedAt
      ) {
        accepted(result.requestedAt);
        return;
      }
      if (
        response.status === 200 &&
        result.state === "review" &&
        result.token &&
        result.expires &&
        result.requestedAt
      ) {
        setReview({
          name: item.name,
          token: result.token,
          expires: result.expires,
          requestedAt: result.requestedAt,
        });
        return;
      }
      throw new Error(
        "The reconcile response was incomplete. Refresh the Flux resource before retrying.",
      );
    } catch (cause) {
      if (controller.signal.aborted) return;
      setReview(undefined);
      setTyped("");
      setError(
        cause instanceof Error && cause.name !== "TypeError"
          ? cause.message
          : "The reconcile request did not finish. Refresh the Flux resource before retrying.",
      );
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return (
    <Drawer
      title="Review reconcile"
      onClose={close}
      footer={
        <>
          <button onClick={close}>Cancel</button>
          <button
            className="primary"
            disabled={busy || (review !== undefined && typed !== item.name)}
            onClick={() => void submit()}
          >
            {busy
              ? "Checking…"
              : review
                ? "Request reconciliation"
                : "Run admission review"}
          </button>
        </>
      }
    >
      <div className="delivery-review" aria-busy={busy}>
        <Pair name="Resource">
          {item.kind} {item.namespace}/{item.name}
        </Pair>
        <Pair name="UID">
          <code>{item.uid}</code>
        </Pair>
        <Pair name="Resource version">
          <code>{item.resourceVersion}</code>
        </Pair>
        <p>
          This sets the Flux reconcile request annotation. Flux may fetch new
          content or apply the current configuration, which can change the
          workloads it manages.
        </p>
        <p className="hint">
          The request uses normal controller policy, including configured Helm
          remediation.
        </p>
        {review && (
          <>
            <p role="status">
              Admission dry run passed. This review expires in two minutes.
            </p>
            <Pair name="Requested at">
              <code>{review.requestedAt}</code>
            </Pair>
            <label>
              Type {item.name} to confirm
              <input
                ref={confirmation}
                value={typed}
                onChange={(event) => setTyped(event.target.value)}
                autoComplete="off"
              />
            </label>
          </>
        )}
        {error && (
          <div role="alert">
            <p>{error}</p>
          </div>
        )}
      </div>
    </Drawer>
  );
}
