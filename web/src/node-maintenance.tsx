import { useEffect, useRef, useState } from "react";
import type {
  NodeSchedulingChange,
  NodeSchedulingResult,
} from "./api/generated";
import { Drawer, Pair } from "./components";

type Props = {
  node: { name: string; uid: string; unschedulable: boolean };
  refresh: () => void;
};
export function NodeMaintenance(props: Props) {
  const [notice, setNotice] = useState<{ cordoned: boolean; text: string }>();
  return (
    <>
      <SchedulingAction
        {...props}
        key={String(props.node.unschedulable)}
        notify={(text) =>
          setNotice(
            text ? { cordoned: !props.node.unschedulable, text } : undefined,
          )
        }
      />
      {notice && notice.cordoned === props.node.unschedulable && (
        <p role="status">{notice.text}</p>
      )}
    </>
  );
}
function SchedulingAction({
  node,
  refresh,
  notify: setNotice,
}: Props & { notify: (message: string) => void }) {
  const operation = node.unschedulable ? "uncordon" : "cordon";
  const label = node.unschedulable ? "Uncordon node" : "Cordon node";
  const [open, setOpen] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [review, setReview] = useState<NodeSchedulingResult>(),
    [typed, setTyped] = useState("");
  const request = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (review) input.current?.focus();
  }, [review]);
  function close() {
    if (busy && review) return;
    request.current?.abort();
    request.current = null;
    setBusy(false);
    setOpen(false);
    setError("");
    setReview(undefined);
    setTyped("");
  }
  async function submit() {
    if (request.current || (review && typed !== node.name)) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    const intent: NodeSchedulingChange = {
      name: node.name,
      targetUid: node.uid,
      operation,
    };
    if (review)
      intent.confirm = {
        name: typed,
        token: review.token!,
        expires: review.expires!,
      };
    try {
      const response = await fetch("/api/v1/operations/node-scheduling", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(intent),
        signal: controller.signal,
      });
      if (response.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      const result = await response.json();
      if (controller.signal.aborted) return;
      if (!response.ok)
        throw new Error(
          result.message || "Refresh the node and check your permissions.",
        );
      if (result.name !== node.name || result.operation !== operation)
        throw new Error("Unexpected node response. Refresh the node.");
      if (
        !review &&
        result.state === "review" &&
        result.token &&
        result.expires
      ) {
        setReview(result);
        return;
      }
      if (review && result.state === "accepted") {
        setNotice(
          node.unschedulable
            ? "Scheduling enabled. Placement still depends on node readiness and pod requirements."
            : "Node cordoned. Existing pods remain on the node.",
        );
        setOpen(false);
        setReview(undefined);
        setTyped("");
        refresh();
        return;
      }
      throw new Error(
        "The response was incomplete. Refresh before trying again.",
      );
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(
          (err instanceof Error ? err.message : "Request interrupted.") +
            (review ? " Check the live scheduling state before retrying." : ""),
        );
        setReview(undefined);
        setTyped("");
      }
    } finally {
      if (request.current === controller) {
        request.current = null;
        setBusy(false);
      }
    }
  }
  return (
    <>
      <button
        onClick={() => {
          setNotice("");
          setOpen(true);
        }}
      >
        {label}
      </button>

      {open && (
        <Drawer
          title={label}
          onClose={close}
          footer={
            <>
              <button type="button" disabled={busy && !!review} onClick={close}>
                Cancel
              </button>
              <button
                type="submit"
                form="node-scheduling"
                className="primary"
                disabled={busy || (!!review && typed !== node.name)}
              >
                {busy ? "Checking…" : review ? label : "Review change"}
              </button>
            </>
          }
        >
          <form
            id="node-scheduling"
            onSubmit={(e) => {
              e.preventDefault();
              void submit();
            }}
          >
            <Pair name="Node">{node.name}</Pair>
            <Pair name="Scope">All namespaces</Pair>
            <Pair name="Scheduling">
              {node.unschedulable ? "Cordoned → Enabled" : "Enabled → Cordoned"}
            </Pair>
            <p>
              {review?.impact ??
                (node.unschedulable
                  ? "Allow new pods on this node. Check node readiness and confirm maintenance is complete."
                  : "Stop ordinary new placements. Existing pods stay on this node. Check available capacity and disruption budgets before planning any evictions.")}
            </p>
            {review && (
              <>
                <p>
                  Kubernetes accepted the dry run. Confirm by{" "}
                  {new Date(review.expires! * 1000).toLocaleTimeString()}.
                </p>
                <label className="field">
                  Type {node.name} to confirm
                  <input
                    ref={input}
                    value={typed}
                    autoComplete="off"
                    spellCheck={false}
                    disabled={busy}
                    onChange={(e) => setTyped(e.target.value)}
                  />
                </label>
              </>
            )}
            {error && (
              <p role="alert" className="error">
                {error}
              </p>
            )}
          </form>
        </Drawer>
      )}
    </>
  );
}
