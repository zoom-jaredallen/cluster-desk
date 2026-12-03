import { useId, useState } from "react";
import type { BindingJob, Disk, Node, Placement } from "./api/generated";

// An empty selection leaves VM placement to the scheduler. A named selection
// stays incomplete until the operator reviews the current node and its taints.
export function NodePlacement({
  workload = false,
  nodes,
  architecture,
  hint,
  value,
  onChange,
}: {
  workload?: boolean;
  nodes: Node[];
  architecture?: string;
  hint?: string;
  value: Placement | null | undefined;
  onChange: (selection: Placement | null | undefined) => void;
}) {
  const list = useId();
  const [name, setName] = useState("");
  const [node, setNode] = useState<Placement>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function review() {
    onChange(null);
    setNode(undefined);
    setError("");
    setBusy(true);
    try {
      const response = await fetch(
        (workload
          ? "/api/v1/workload-placement/nodes/"
          : "/api/v1/placement/nodes/") + encodeURIComponent(name.trim()),
        { cache: "no-store" },
      );
      if (response.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      const body = await response.json();
      if (!response.ok) throw Error(body.message || "Node review failed");
      setNode(body);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Node review failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <label className="field">
        {architecture ? "Target node (optional)" : "Target node"}
        <input
          list={list}
          disabled={busy}
          value={name}
          maxLength={253}
          placeholder={
            architecture ? "Automatic placement" : "Enter a node name"
          }
          onChange={(e) => {
            setName(e.target.value);
            setNode(undefined);
            setError("");
            onChange(e.target.value.trim() ? null : undefined);
          }}
        />
        <datalist id={list}>
          {nodes
            .filter((n) => !architecture || n.arch === architecture)
            .map((n) => (
              <option key={n.name} value={n.name}>
                {n.arch}
              </option>
            ))}
        </datalist>
        {architecture && (
          <small>
            {hint ??
              "For local storage, select the node that holds the boot disk."}
          </small>
        )}
      </label>
      {name.trim() && (
        <>
          <button type="button" disabled={busy} onClick={() => void review()}>
            {busy ? "Checking node…" : "Review node"}
          </button>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          {node &&
            !busy &&
            (architecture && node.architecture !== architecture ? (
              <p role="alert">
                This node runs {node.architecture}. Choose a node matching the{" "}
                {workload ? "selected" : "guest"} architecture.
              </p>
            ) : (
              <>
                <p>
                  {node.node} · {node.architecture.toUpperCase()}
                </p>
                {node.tolerations.length ? (
                  <>
                    <p>This placement requires these exact tolerations.</p>
                    <ul>
                      {node.tolerations.map((t) => (
                        <li key={t.key}>
                          <code>
                            {t.key}={t.value} · {t.effect}
                          </code>
                        </li>
                      ))}
                    </ul>
                  </>
                ) : (
                  <p>This node requires no NoSchedule tolerations.</p>
                )}
                <label>
                  <input
                    type="checkbox"
                    checked={value === node}
                    onChange={(e) => onChange(e.target.checked ? node : null)}
                  />
                  Use this node
                  {node.tolerations.length
                    ? " and allow the listed tolerations"
                    : ""}
                </label>
              </>
            ))}
        </>
      )}
    </>
  );
}

export function BindUpload({
  disk,
  nodes,
  refresh,
}: {
  disk: Disk;
  nodes: Node[];
  refresh: () => void;
}) {
  const [placement, setPlacement] = useState<Placement | null>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [job, setJob] = useState<BindingJob>();
  if (
    !disk.uid ||
    (!disk.format && !disk.imageSource) ||
    !["Pending", "WaitForFirstConsumer"].includes(disk.phase)
  )
    return null;
  async function bind() {
    if (!placement || busy) return;
    setBusy(true);
    setError("");
    setJob(undefined);
    try {
      const response = await fetch(
        "/api/v1/namespaces/" +
          encodeURIComponent(disk.namespace) +
          "/uploads/" +
          encodeURIComponent(disk.name) +
          "/bind",
        {
          method: "POST",
          credentials: "same-origin",
          headers: {
            "Content-Type": "application/json",
            "X-ClusterDesk-Request": "1",
          },
          body: JSON.stringify({ expectedDiskUID: disk.uid, placement }),
        },
      );
      const body = await response.json();
      if (!response.ok) throw Error(body.message || "Binding request failed");
      setJob(body);
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Binding request failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <details>
      <summary>Choose a node for local storage</summary>
      <p>
        A temporary Job requests the filesystem or block claim read-only to
        trigger provisioning. Local storage may tie this disk to the chosen
        node.
      </p>
      <fieldset disabled={busy}>
        <NodePlacement
          nodes={nodes}
          value={placement}
          onChange={(selection) => {
            setPlacement(selection);
            setJob(undefined);
            setError("");
          }}
        />
        <button type="button" disabled={!placement} onClick={() => void bind()}>
          Bind pending claim
        </button>
      </fieldset>
      {job && (
        <p role="status">
          Job {job.job} · {job.state}. Wait for CDI to update the disk phase.
        </p>
      )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </details>
  );
}
