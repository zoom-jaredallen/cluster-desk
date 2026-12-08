import { OpenDeletion } from "./vm-delete";
import { PermissionButton } from "./permission-button";
import {
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Trash2, RefreshCw, X } from "lucide-react";
import type { VM } from "./model";
import type { VMAdministration, VMAdministrationChange } from "./api/generated";
import { administration, changeVM } from "./vm-operations";

type Props = {
  vm: VM;

  notify: (message: string) => void;
};
export function VMAdministrationPanel(props: Props) {
  const { vm } = props;
  const [revision, setRevision] = useState(0);
  function refresh() {
    setReport(undefined);
    setError("");
    setRevision((v) => v + 1);
  }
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
  }, [uid, name, namespace, revision]);
  return (
    <div className="op-panel">
      <h3>VM administration</h3>
      {!report ? (
        error ? (
          <p className="error" role="alert">
            {error} <button onClick={refresh}>Retry</button>
          </p>
        ) : (
          <p role="status">Checking the VM…</p>
        )
      ) : (
        <Review
          key={revision}
          {...props}
          report={report}
          refresh={refresh}
          notify={(message) => {
            refresh();
            props.notify(message);
          }}
        />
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
  refresh,
  notify,
}: Props & { report: VMAdministration; refresh: () => void }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [stage, setStage] = useState<"edit" | "review">("edit");
  const [strategy, setStrategy] = useState(r.runStrategy),
    [priority, setPriority] = useState(r.priorityClassName);
  const [labels, setLabels] = useState<Pair[]>(Object.entries(r.labels || {})),
    [annotations, setAnnotations] = useState<Pair[]>(
      Object.entries(r.annotations || {}),
    );
  const openDelete = useContext(OpenDeletion);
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
        <p>Check the current VM state before trying again.</p>
        <button onClick={refresh}>
          <RefreshCw size={15} /> Reload settings
        </button>
      </div>
    );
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
  return (
    <>
      {vm.fluxOwner ? (
        <p>
          Flux manages this VM through <strong>{vm.fluxOwner}</strong>. Use the
          toolbar for power changes and update other settings in Git.
        </p>
      ) : r.editReason ? (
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
          {changes.length > 0 && (
            <button type="button" onClick={refresh}>
              Discard changes
            </button>
          )}
        </>
      )}
      <div className="deletion">
        <h4>Delete virtual machine</h4>
        <p>
          {vm.fluxOwner
            ? "Review the Git change that removes this VM from Flux."
            : "Review the current VM and attached disks. Unsaved edits will be ignored."}
        </p>
        <button
          disabled={!openDelete}
          onClick={(event) => {
            event.currentTarget.focus({ preventScroll: true });
            openDelete?.();
          }}
        >
          <Trash2 size={15} />
          Review deletion
        </button>
      </div>
    </>
  );
}
