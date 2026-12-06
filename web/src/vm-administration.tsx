import { useTasks } from "./vm-tasks";
import { PermissionButton } from "./permission-button";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Trash2, X } from "lucide-react";
import type { VM } from "./model";
import type { VMAdministration, VMAdministrationChange } from "./api/generated";
import {
  administration,
  available,
  changeVM,
  deleteVM,
  impact,
  powerVM,
  title,
  type Power,
} from "./vm-operations";

type Props = {
  vm: VM;
  mode: "power" | "manage";
  close: () => void;
  notify: (message: string) => void;
};
export function VMAdministrationPanel(props: Props) {
  const { vm, close } = props;
  const [report, setReport] = useState<VMAdministration>(),
    [error, setError] = useState("");
  const { uid, name, namespace } = vm;
  useEffect(() => {
    const abort = new AbortController();
    administration(vm, abort.signal)
      .then((result) => {
        if (!abort.signal.aborted) setReport(result);
      })
      .catch((e) => {
        if (!abort.signal.aborted) setError(String(e));
      });
    return () => abort.abort();
  }, [uid, name, namespace]);
  return (
    <div className="op-panel">
      <header>
        <h3>
          {props.mode === "power" ? "Power actions" : "VM administration"}
        </h3>
        <button
          className="icon-button"
          aria-label="Close administration"
          onClick={close}
        >
          <X size={17} />
        </button>
      </header>
      {!report ? (
        error ? (
          <p className="error" role="alert">
            {error}
          </p>
        ) : (
          <p role="status">Checking the VM…</p>
        )
      ) : (
        <Review {...props} report={report} />
      )}
    </div>
  );
}

function ReviewHeading({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    ref.current?.focus({ preventScroll: true });
    ref.current?.scrollIntoView({ block: "nearest" });
  }, []);
  return (
    <h4 ref={ref} tabIndex={-1}>
      {children}
    </h4>
  );
}

type Pair = [string, string];
function Metadata({
  title,
  rows,
  setRows,
}: {
  title: string;
  rows: Pair[];
  setRows: (rows: Pair[]) => void;
}) {
  return (
    <div className="metadata">
      <h4>{title}s</h4>
      <small>
        {title === "Label"
          ? "Use plain keys or a domain you manage. Controller labels are preserved."
          : "Use description, notes, owner, environment, purpose or user.clusterdesk.io/ keys. Hidden annotations are preserved. Keep credentials out of metadata."}
      </small>
      {rows.map(([key, value], i) => (
        <div key={i} className="metadata-row">
          <input
            aria-label={title + " key " + (i + 1)}
            placeholder="Key"
            value={key}
            onChange={(e) =>
              setRows(
                rows.map((p, j) => (j === i ? [e.target.value, value] : p)),
              )
            }
          />
          {title === "Annotation" ? (
            <textarea
              aria-label={title + " value " + (i + 1)}
              placeholder="Value"
              value={value}
              onChange={(e) =>
                setRows(
                  rows.map((p, j) => (j === i ? [key, e.target.value] : p)),
                )
              }
            />
          ) : (
            <input
              aria-label={title + " value " + (i + 1)}
              placeholder="Value"
              value={value}
              onChange={(e) =>
                setRows(
                  rows.map((p, j) => (j === i ? [key, e.target.value] : p)),
                )
              }
            />
          )}
          <button
            className="icon-button"
            aria-label={"Remove " + title.toLowerCase() + " " + (i + 1)}
            onClick={() => setRows(rows.filter((_, j) => i !== j))}
          >
            <X size={16} />
          </button>
        </div>
      ))}
      <button onClick={() => setRows([...rows, ["", ""]])}>
        Add {title.toLowerCase()}
      </button>
    </div>
  );
}
const strategies = [
  "Halted",
  "Manual",
  "Always",
  "RerunOnFailure",
  "Once",
] as const;
function invalid(rows: Pair[]) {
  return (
    rows.some(([key]) => !key.trim() || key !== key.trim()) ||
    new Set(rows.map(([key]) => key)).size !== rows.length
  );
}
type Difference = { key: string; before?: string; after?: string };
function differences(
  title: string,
  original: Record<string, string>,
  updated: Record<string, string>,
): Difference[] {
  return [
    ...new Set([...Object.keys(original), ...Object.keys(updated)]),
  ].flatMap((key) => {
    const before = Object.hasOwn(original, key) ? original[key] : undefined,
      after = Object.hasOwn(updated, key) ? updated[key] : undefined;
    return before === after
      ? []
      : [{ key: title + " · " + key, before, after }];
  });
}
function Review({
  vm,
  report: r,
  mode,
  notify,
}: Props & { report: VMAdministration }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [action, setAction] = useState<Power>(),
    [stage, setStage] = useState<"edit" | "review" | "delete">("edit");
  const [strategy, setStrategy] = useState(r.runStrategy),
    [priority, setPriority] = useState(r.priorityClassName);
  const [labels, setLabels] = useState<Pair[]>(Object.entries(r.labels || {})),
    [annotations, setAnnotations] = useState<Pair[]>(
      Object.entries(r.annotations || {}),
    );
  const [cascade, setCascade] = useState(false),
    [ack, setAck] = useState(false),
    [name, setName] = useState("");
  const tasks = useTasks();
  const target = vm.namespace + "/" + vm.name;
  async function submit(fn: () => Promise<unknown>, message: string) {
    if (busy || error) return;
    setBusy(true);
    try {
      await fn();
      notify(message);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Request failed");
    } finally {
      setBusy(false);
    }
  }
  if (error)
    return (
      <div role="alert">
        <ReviewHeading>Check the request</ReviewHeading>
        <p className="error">{error}</p>
        <p>
          Check the current VM state. Close and reopen these controls for a
          fresh review.
        </p>
      </div>
    );
  if (mode === "power") {
    const choices = (["restart", "pause", "resume"] as const).filter((a) =>
      available(vm, a, r),
    );
    return action ? (
      <>
        <ReviewHeading>
          {title(action)} {target}?
        </ReviewHeading>
        <p>{impact[action]}</p>
        <div className="op-buttons">
          <button disabled={busy} onClick={() => setAction(undefined)}>
            Back
          </button>
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission={action}
            className="primary"
            disabled={busy}
            onClick={() =>
              submit(
                () =>
                  tasks.batch
                    ? tasks.batch(action, [
                        {
                          namespace: vm.namespace,
                          name: vm.name,
                          uid: vm.uid,
                          instanceUID: r.instanceUID,
                          instanceVersion: r.instanceVersion,
                          resourceVersion: r.resourceVersion,
                        },
                      ])
                    : tasks.send(
                        { ...vm, instanceUID: r.instanceUID },
                        action,
                        () => powerVM(vm, action, r),
                      ),
                title(action) +
                  (tasks.batch ? " queued for " : " requested for ") +
                  vm.name +
                  ". Check VM status for completion.",
              )
            }
          >
            Confirm {action}
          </PermissionButton>
        </div>
      </>
    ) : choices.length ? (
      <div className="op-buttons">
        {choices.map((a) => (
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission={a}
            key={a}
            onClick={() => setAction(a)}
          >
            {title(a)} VM
          </PermissionButton>
        ))}
      </div>
    ) : (
      <p>No additional actions are available for this instance.</p>
    );
  }
  const patch: VMAdministrationChange = { resourceVersion: r.resourceVersion };
  const changes: Difference[] = [];
  const chosen = strategies.find((s) => s === strategy);
  if (chosen && strategy !== r.runStrategy) {
    patch.runStrategy = chosen;
    changes.push({
      key: "Run strategy",
      before: r.runStrategy,
      after: strategy,
    });
  }
  if (priority !== r.priorityClassName) {
    patch.priorityClassName = priority;
    changes.push({
      key: "Priority class",
      before: r.priorityClassName || "Cluster default",
      after: priority || "Cluster default",
    });
  }
  for (const [field, title, rows] of [
    ["labels", "Label", labels],
    ["annotations", "Annotation", annotations],
  ] as const) {
    const map = Object.fromEntries(rows),
      diff = differences(title, r[field] || {}, map);
    if (diff.length) {
      patch[field] = map;
      changes.push(...diff);
    }
  }
  const bad = invalid(labels) || invalid(annotations);
  if (stage === "review")
    return (
      <>
        <ReviewHeading>Changes to {target}</ReviewHeading>
        <dl className="changes">
          {changes.map((c) => (
            <div key={c.key}>
              <dt>{c.key}</dt>
              <dd>
                {c.before === undefined ? "New" : JSON.stringify(c.before)} →{" "}
                {c.after === undefined ? "Remove" : JSON.stringify(c.after)}
              </dd>
            </div>
          ))}
        </dl>
        {patch.runStrategy &&
          ["Always", "Once", "RerunOnFailure"].includes(patch.runStrategy) && (
            <p className="notice">
              This run strategy may start the VM immediately.
            </p>
          )}
        <div className="op-buttons">
          <button disabled={busy} onClick={() => setStage("edit")}>
            Back
          </button>
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission="adminEdit"
            className="primary"
            disabled={busy}
            onClick={() =>
              submit(
                () => changeVM(vm, patch),
                "Administration settings saved for " + vm.name + ".",
              )
            }
          >
            Apply VM changes
          </PermissionButton>
        </div>
      </>
    );
  if (stage === "delete")
    return (
      <>
        <ReviewHeading>Delete {target}?</ReviewHeading>
        <p>
          This removes the VM definition. Save anything you need and withdraw
          published Services first. Keeping disks can also leave Services and
          configuration revisions behind.
        </p>
        <p>
          <strong>Retained by this request</strong>
          <br />
          {r.retainedDisks.join(", ") || "None"}
        </p>
        <p>
          <strong>VM-owned disks · {cascade ? "delete" : "keep"}</strong>
          <br />
          {r.ownedDisks.join(", ") || "None"}
        </p>
        {r.cascadeReason ? (
          <p>{r.cascadeReason}</p>
        ) : (
          r.ownedDisks.length > 0 && (
            <label className="op-check">
              <input
                type="checkbox"
                checked={cascade}
                disabled={busy}
                onChange={(e) => {
                  setCascade(e.target.checked);
                  setAck(false);
                }}
              />
              Also delete VM-owned disks
            </label>
          )
        )}
        {cascade && (
          <label className="op-check warning">
            <input
              type="checkbox"
              checked={ack}
              disabled={busy}
              onChange={(e) => setAck(e.target.checked)}
            />
            I understand that deleting these disks can permanently erase their
            data.
          </label>
        )}
        <label className="field">
          Confirm VM name
          <input
            autoComplete="off"
            placeholder={vm.name}
            disabled={busy}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <div className="op-buttons">
          <button
            disabled={busy}
            onClick={() => {
              setStage("edit");
              setName("");
              setCascade(false);
              setAck(false);
            }}
          >
            Back
          </button>
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission="vmDelete"
            className="destroy"
            disabled={busy || name !== vm.name || (cascade && !ack)}
            onClick={() =>
              submit(
                () =>
                  deleteVM(vm, {
                    resourceVersion: r.resourceVersion,
                    confirmName: name,
                    deleteOwnedDisks: cascade,
                    ownedDisks: r.ownedDisks,
                    retainedDisks: r.retainedDisks,
                    deleteReview: r.deleteReview,
                  }),
                "Deletion requested for " +
                  target +
                  ". Check activity and inventory for updates.",
              )
            }
          >
            Delete VM
          </PermissionButton>
        </div>
      </>
    );
  return (
    <>
      {r.editReason ? (
        <p>{r.editReason}</p>
      ) : (
        <>
          <label className="field">
            Run strategy
            <select
              aria-label="Run strategy"
              value={strategy}
              onChange={(e) => setStrategy(e.target.value)}
            >
              {!strategies.some((x) => x === r.runStrategy) && (
                <option value={r.runStrategy}>
                  {r.runStrategy || "Current default"}
                </option>
              )}
              {strategies.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </select>
          </label>
          <label className="field">
            Priority class
            <input
              value={priority}
              placeholder="Cluster default"
              onChange={(e) => setPriority(e.target.value)}
            />
          </label>
          <Metadata title="Label" rows={labels} setRows={setLabels} />
          <Metadata
            title="Annotation"
            rows={annotations}
            setRows={setAnnotations}
          />
          {bad && (
            <p role="alert" className="error">
              Each key must be unique and have no surrounding spaces.
            </p>
          )}
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission="adminEdit"
            className="primary"
            disabled={bad || !changes.length}
            onClick={() => setStage("review")}
          >
            Review changes
          </PermissionButton>
        </>
      )}
      <div className="deletion">
        <h4>Delete virtual machine</h4>
        {r.deleteReason ? (
          <p>{r.deleteReason}</p>
        ) : (
          <>
            <p>
              Review disk ownership and choose what to keep. Unsaved edits will
              be ignored.
            </p>
            <PermissionButton
              namespace={vm.namespace}
              resourceName={vm.name}
              permission="vmDelete"
              disabled={!r.deleteReview}
              onClick={() => setStage("delete")}
            >
              <Trash2 size={15} />
              Review deletion
            </PermissionButton>
          </>
        )}
      </div>
    </>
  );
}
