import {
  CalendarClock,
  CirclePause,
  CirclePlay,
  PackageOpen,
  Pause,
  Play,
  Scaling,
  Settings2,
} from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { capacityLink } from "./operation-links";
import { AdvancedContainer } from "./advanced-container";
import { NodePlacement } from "./placement";
import type { Placement } from "./api/generated";
import { submit, WorkloadValidationError } from "./workload-api";
import { useState } from "react";
import { RefreshCw, Trash2 } from "lucide-react";
import { Drawer, Pair } from "./components";
import { NamespaceField } from "./access";
import { useData } from "./use-data";
import type {
  WorkloadReview,
  WorkloadCreate,
  WorkloadChange,
  WorkloadResult,
  ModuleItem,
} from "./api/generated";
import { PodTerminal } from "./pod-terminal";
import "./workloads.css";

const kinds = [
  "Deployment",
  "StatefulSet",
  "DaemonSet",
  "Job",
  "CronJob",
  "Pod",
];
const workIcons: Record<string, React.ReactNode> = {
  configure: <Settings2 />,
  scale: <Scaling />,
  image: <PackageOpen />,
  pause: <Pause />,
  resume: <Play />,
  suspend: <CirclePause />,
  schedule: <CalendarClock />,
  run: <CirclePlay />,
  delete: <Trash2 />,
};
const labels: Record<string, string> = {
  configure: "Configure container",
  scale: "Scale",
  image: "Update image",
  pause: "Pause rollout",
  resume: "Resume",
  suspend: "Suspend",
  schedule: "Edit schedule",
  run: "Run now",
  delete: "Delete",
};
function path(ns: string, kind: string) {
  return (
    "/api/v1/namespaces/" +
    encodeURIComponent(ns) +
    "/workloads/" +
    kind.toLowerCase() +
    "s"
  );
}
type Done = (message: string) => void;
export function CreateWorkload({
  namespace,
  allowed,
  close,
  done,
}: {
  namespace: string;
  allowed?: string[];
  close: () => void;
  done: Done;
}) {
  const [ns, setNS] = useState(namespace || allowed?.[0] || "");
  const [kind, setKind] = useState("Deployment");
  const [name, setName] = useState(""),
    [image, setImage] = useState(""),
    [architecture, setArch] = useState("");
  const [replicas, setReplicas] = useState("1"),
    [schedule, setSchedule] = useState("0 * * * *"),
    [service, setService] = useState("");
  const [cpu, setCPU] = useState(""),
    [memory, setMemory] = useState(""),
    [port, setPort] = useState(""),
    [args, setArgs] = useState("");
  const [advanced, settings] = useState("");
  const [draft, setDraft] = useState<WorkloadCreate>(),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const access = useData<WorkloadReview>(ns ? path(ns, kind) : "", 0);
  const [placement, setPlacement] = useState<Placement | null>();
  const canCreate =
    placement !== null && access.data?.actions?.includes("create");
  const scalable = kind === "Deployment" || kind === "StatefulSet";
  async function create() {
    if (!draft || busy) return;
    setBusy(true);
    setError("");
    try {
      const result = await submit<WorkloadResult>(path(ns, kind), draft);
      done(
        kind +
          " " +
          ns +
          "/" +
          result.name +
          " accepted. Refresh to check its status.",
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title={draft ? "Review " + kind : "Create workload"}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        draft ? (
          <>
            <button
              disabled={busy}
              onClick={() => {
                setDraft(undefined);
                setPlacement(undefined);
                setError("");
              }}
            >
              Back
            </button>
            <button
              className="primary"
              disabled={busy || !canCreate}
              onClick={() => void create()}
            >
              Create {kind}
            </button>
          </>
        ) : (
          <button className="primary" form="work-create" disabled={!canCreate}>
            Review workload
          </button>
        )
      }
    >
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {draft ? (
        <section className="work-form">
          <Pair name="Namespace">{ns}</Pair>
          <Pair name="Name">{name}</Pair>
          {placement && (
            <Pair name="Target node">
              {placement.node} · {placement.tolerations.length} reviewed
              tolerations
            </Pair>
          )}
          <Pair name="Image">{image}</Pair>
          <Pair name="Architecture">
            {architecture || "Any compatible node"}
          </Pair>
          {scalable && <Pair name="Replicas">{replicas}</Pair>}
          {kind === "CronJob" && <Pair name="Schedule">{schedule}</Pair>}
          {kind === "StatefulSet" && <Pair name="Service">{service}</Pair>}
          {port && <Pair name="Container port">{port}</Pair>}
          {cpu && <Pair name="CPU limit">{cpu}m</Pair>}
          {memory && <Pair name="Memory limit">{memory} MiB</Pair>}
          {advanced && <pre className="platform-data">{advanced}</pre>}
          {args && <Pair name="Arguments">{args.split("\n").join(" · ")}</Pair>}
          <p>Automatic service account token mounting disabled.</p>
          {kind === "DaemonSet" && (
            <p role="alert">This schedules a Pod on every eligible node.</p>
          )}
        </section>
      ) : (
        <form
          id="work-create"
          className="work-form"
          onSubmit={(e) => {
            e.preventDefault();
            if (canCreate)
              setDraft({
                ...(advanced ? { advanced } : {}),
                ...(placement ? { placement } : {}),
                name,
                image,
                architecture,
                ...(scalable ? { replicas: Number(replicas) } : {}),
                ...(kind === "StatefulSet" ? { serviceName: service } : {}),
                ...(kind === "CronJob" ? { schedule } : {}),
                ...(cpu ? { cpuMilli: Number(cpu) } : {}),
                ...(memory ? { memoryMiB: Number(memory) } : {}),
                ...(port ? { port: Number(port) } : {}),
                ...(args ? { args: args.split("\n") } : {}),
              });
          }}
        >
          <div className="work-grid">
            <NamespaceField value={ns} onChange={setNS} allowed={allowed} />
            <label>
              Workload type
              <select value={kind} onChange={(e) => setKind(e.target.value)}>
                {kinds.map((k) => (
                  <option key={k}>{k}</option>
                ))}
              </select>
            </label>
          </div>
          {ns && !access.data?.actions?.includes("create") && (
            <p role="status">
              {access.error || access.data?.reason || "Checking create access…"}
            </p>
          )}
          <label>
            Name
            <input
              required
              value={name}
              pattern={String.raw`[a-z0-9]([a-z0-9\-]*[a-z0-9])?`}
              maxLength={kind === "CronJob" ? 52 : 62 - kind.length}
              placeholder="web"
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <label>
            Container image
            <input
              required
              value={image}
              placeholder="docker.io/library/nginx:stable"
              onChange={(e) => setImage(e.target.value)}
            />
          </label>
          <div className="work-grid">
            <label>
              Node architecture
              <select
                value={architecture}
                onChange={(e) => {
                  setArch(e.target.value);
                  setPlacement(undefined);
                }}
              >
                <option value="">Any architecture</option>
                <option value="arm64">ARM64</option>
                <option value="amd64">AMD64</option>
              </select>
            </label>
            {scalable && (
              <label>
                Replicas
                <input
                  type="number"
                  required
                  min={0}
                  max={1000}
                  value={replicas}
                  onChange={(e) => setReplicas(e.target.value)}
                />
              </label>
            )}
          </div>
          <small>
            For mixed clusters, choose a matching architecture or use a
            multi-platform image.
          </small>
          {architecture && (
            <NodePlacement
              workload
              key={architecture}
              nodes={[]}
              architecture={architecture}
              hint="Optionally pin to a named node and review its scheduling taints."
              value={placement}
              onChange={setPlacement}
            />
          )}
          {kind === "StatefulSet" && (
            <label>
              Existing governing Service
              <input
                required
                value={service}
                onChange={(e) => setService(e.target.value)}
              />
              <small>
                Supply a headless Service. This form does not provision
                persistent volumes.
              </small>
            </label>
          )}
          {kind === "CronJob" && (
            <label>
              Cron schedule
              <input
                required
                value={schedule}
                onChange={(e) => setSchedule(e.target.value)}
              />
              <small>
                Five fields in the controller time zone. Overlapping runs are
                disabled.
              </small>
            </label>
          )}
          {scalable && ns && (placement || advanced.trim() ? (
            <small>For pinned nodes or advanced settings, review the placement constraints in Capacity before creating this workload.</small>
          ) : <>
            <a target="_blank" rel="noopener noreferrer" href={"#/capacity?" + new URLSearchParams({
              namespace: ns, preview: "true", architecture, replicas,
              ...(cpu && { cpu: cpu + "m" }), ...(memory && { memory: memory + "Mi" }),
            })}>Estimate placement in a new tab</a>
            <small>The estimate uses CPU and memory limits as requests. Check the namespace defaults.</small>
          </>)}
          <h3>Container settings</h3>
          <div className="work-grid">
            <label>
              CPU limit (m)
              <input
                type="number"
                min={1}
                max={128000}
                placeholder="Optional"
                value={cpu}
                onChange={(e) => setCPU(e.target.value)}
              />
            </label>
            <label>
              Memory limit (MiB)
              <input
                type="number"
                min={1}
                max={1048576}
                placeholder="Optional"
                value={memory}
                onChange={(e) => setMemory(e.target.value)}
              />
            </label>
          </div>
          <label>
            Container port
            <input
              type="number"
              min={1}
              max={65535}
              placeholder="Optional"
              value={port}
              onChange={(e) => setPort(e.target.value)}
            />
            <small>Declares a TCP port. No Service is exposed.</small>
          </label>
          <label>
            Arguments
            <textarea
              rows={3}
              placeholder="Optional, one argument per line"
              value={args}
              onChange={(e) => setArgs(e.target.value)}
            />
            <small>
              Use image defaults by leaving this blank. Keep credentials out of
              arguments.
            </small>
          </label>
          <AdvancedContainer value={advanced} change={settings} />
        </form>
      )}
    </Drawer>
  );
}

export function WorkloadActions({
  local,
  item,
  done,
}: {
  local: boolean;
  item: ModuleItem;
  done: (message: string, removed?: boolean) => void;
}) {
  const [rev, setRev] = useState(0),
    [action, choose] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [value, setValue] = useState(""),
    [container, setContainer] = useState(""),
    [confirm, setConfirm] = useState("");
  const url =
    path(item.namespace, item.kind) + "/" + encodeURIComponent(item.name);
  const review = useData<WorkloadReview>(
    item.uid && kinds.includes(item.kind) ? url : "",
    rev,
  );
  const r = review.data;
  if (!item.uid || !kinds.includes(item.kind))
    return <p className="hint">No changes are available for this resource.</p>;
  if (review.busy) return <p role="status">Checking workload…</p>;
  if (review.error || !r || r.uid !== item.uid)
    return (
      <p role="alert">
        {review.error ||
          "Workload changed. Return to the inventory and select the current workload."}
      </p>
    );
  function select(a: string, review: WorkloadReview) {
    choose(a);
    setError("");
    setConfirm("");
    setContainer(review.containers[0]?.name || "");
    setValue(
      a === "scale"
        ? String(review.replicas)
        : a === "schedule"
          ? review.schedule
          : "",
    );
  }
  async function apply(review: WorkloadReview) {
    if (busy) return;
    setBusy(true);
    setError("");
    const change: WorkloadChange = {
      action,
      uid: review.uid,
      resourceVersion: review.resourceVersion,
      confirmName: item.name,
      ...(action === "configure" ? { container, advanced: value } : {}),
      ...(action === "scale" ? { replicas: Number(value) } : {}),
      ...(action === "image" ? { container, image: value } : {}),
      ...(action === "schedule" ? { schedule: value } : {}),
    };
    try {
      const result = await submit<WorkloadResult>(url + "/actions", change);
      choose("");
      setRev((n) => n + 1);
      done(
        labels[action] +
          " accepted for " +
          item.namespace +
          "/" +
          result.name +
          ". Refresh to check the result.",
        action === "delete",
      );
    } catch (e) {
      setError((e as Error).message);
      if (e instanceof WorkloadValidationError) return;
      choose("");
      setRev((n) => n + 1);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="work-form">
      <div className="work-buttons" role="group" aria-label="Workload actions">
        <h2>Configuration</h2>
        {r.actions.map((a) => (
          <IconButton
            name={labels[a]}
            icon={workIcons[a]}
            key={a}
            className={a === "delete" ? "destructive" : ""}
            onClick={() => select(a, r)}
          />
        ))}
        <IconButton
          name="Refresh review"
          icon={<RefreshCw />}
          onClick={() => {
            setRev((n) => n + 1);
            setError("");
          }}
        />
      </div>
      {r.reason && <p className="hint">{r.reason}</p>}
      <div>
        <Pair name="Architecture">
          {r.architecture || "No architecture selector"}
        </Pair>
        {r.containers.map((c) => (
          <Pair key={c.name} name={c.name}>
            {c.image}
          </Pair>
        ))}
      </div>
      {item.kind === "Pod" &&
        item.status === "Running" &&
        (local ? (
          <p className="hint">
            Interactive terminals require an in-cluster installation. The local
            kubectl proxy blocks Pod exec.
          </p>
        ) : (
          <PodTerminal item={item} containers={r.containers} />
        ))}
      {!action && error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {action && (
        <Drawer
          title={labels[action] + " · " + item.name}
          onClose={() => {
            if (!busy) {
              setError("");
              choose("");
            }
          }}
        >
          <form
            className="work-form"
            onSubmit={(e) => {
              e.preventDefault();
              void apply(r);
            }}
          >
            <p>
              {item.kind} in {item.namespace}
            </p>
            {action === "scale" && (
              <label>
                Desired replicas
                <input
                  required
                  type="number"
                  min={0}
                  max={1000}
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                />
                <small>
                  Currently configured for {r.replicas}. Zero stops all
                  replicas.
                </small>
              </label>
            )}
            {action === "scale" && capacityLink(item, value) && (
              <a href={capacityLink(item, value)} target="_blank" rel="noopener noreferrer">
                Estimate placement in a new tab
              </a>
            )}
            {action === "configure" && (
              <>
                <label>
                  Target container
                  <select
                    value={container}
                    onChange={(e) => setContainer(e.target.value)}
                  >
                    {r.containers.map((c) => (
                      <option key={c.name}>{c.name}</option>
                    ))}
                  </select>
                </label>
                <AdvancedContainer required value={value} change={setValue} />
                <p>
                  Review the complete fields above before applying. Existing
                  values are not loaded into this editor.
                </p>
              </>
            )}
            {action === "image" && (
              <>
                <label>
                  Target container
                  <select
                    value={container}
                    onChange={(e) => setContainer(e.target.value)}
                  >
                    {r.containers.map((c) => (
                      <option key={c.name}>{c.name}</option>
                    ))}
                  </select>
                </label>
                <label>
                  New image
                  <input
                    required
                    value={value}
                    onChange={(e) => setValue(e.target.value)}
                  />
                </label>
              </>
            )}
            {action === "schedule" && (
              <label>
                Cron schedule
                <input
                  required
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                />
              </label>
            )}
            {action === "image" && (
              <small>
                The controller applies its configured update strategy. OnDelete
                requires manual Pod replacement. CronJob changes affect future
                runs.
              </small>
            )}
            {action === "run" && (
              <p>
                Start a separate Job immediately using this schedule’s current
                template.
              </p>
            )}
            {action === "suspend" && (
              <p>
                Suspending a Job stops active Pods. Suspending a CronJob skips
                future starts.
              </p>
            )}
            {action === "delete" && (
              <label>
                Type {item.name} to delete this {item.kind} and its dependents
                <input
                  required
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                />
                <small>
                  Check volume retention before deleting a StatefulSet.
                </small>
              </label>
            )}
            {error && (
              <p className="error" role="alert">
                {error}
              </p>
            )}
            <div className="work-buttons">
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setError("");
                  choose("");
                }}
              >
                Cancel
              </button>
              <button
                className="primary"
                disabled={
                  busy || (action === "delete" && confirm !== item.name)
                }
              >
                Confirm {labels[action].toLowerCase()}
              </button>
            </div>
          </form>
        </Drawer>
      )}
    </section>
  );
}
