import { PermissionButton } from "./permission-button";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { ArrowLeft, ChevronRight, Plus, RefreshCw } from "lucide-react";
import { Badge, Drawer, Pair, Status } from "./components";
import { canAdminister, canWrite } from "./access";
import { validNamespace } from "./model";
import { useData } from "./use-data";
import type {
  Identity,
  PoolCreate,
  PoolList,
  PoolSummary,
} from "./api/generated";
import { NodePlacement } from "./placement";
import type { Node, Placement } from "./api/generated";
import "./pools.css";

const PoolPlacementPanel = lazy(() => import("./pool-placement"));

type Props = {
  nodes: Node[];
  session?: Identity;
  namespace: string;
  choices: string[];
  close: () => void;
  refresh: () => void;
};
type Review =
  | { kind: "create"; draft: PoolCreate }
  | { kind: "scale"; pool: PoolSummary; replicas: number }
  | { kind: "pause" | "resume" | "remove"; pool: PoolSummary };
const labels = {
  create: "Create pool",
  scale: "Scale pool",
  pause: "Pause reconciliation",
  resume: "Resume reconciliation",
  remove: "Delete pool",
};

export function PoolsDrawer({
  nodes,
  session,
  namespace,
  choices,
  close,
  refresh,
}: Props) {
  const options = [
    ...new Set([...(session?.writeNamespaces ?? []), ...choices]),
  ];
  const [ns, setNS] = useState(namespace || options[0] || "default");
  const [view, setView] = useState<"list" | "create" | "detail">("list");
  const [selected, select] = useState("");
  const [showPlacement, setShowPlacement] = useState(false);
  const [revision, tick] = useState(0);
  const [draft, edit] = useState<PoolCreate>({
    name: "",
    image: "",
    architecture: "arm64",
    cpu: 1,
    memoryMiB: 512,
    replicas: 0,
  });
  const [count, setCount] = useState("");
  const [review, setReview] = useState<Review>();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const heading = useRef<HTMLHeadingElement>(null);
  const url =
    ns && validNamespace(ns) ? "/api/v1/namespaces/" + ns + "/pools" : "";
  const result = useData<PoolList>(url, revision);
  const pool = result.data?.items.find((p) => p.uid === selected);
  const write =
    canAdminister(session) && canWrite(session, ns) && !!result.data?.available;
  useEffect(() => {
    if (!url || review || view === "create") return;
    const timer = window.setInterval(() => {
      if (!document.hidden) tick((n) => n + 1);
    }, 10000);
    return () => window.clearInterval(timer);
  }, [url, review, view]);
  useEffect(() => {
    heading.current?.focus();
  }, [view, review]);
  function back() {
    setReview(undefined);
    setTyped("");
    setError("");
    setNotice("");
    if (!review) setView("list");
  }
  async function submit() {
    if (!write || !review || busy) return;
    const creating = review.kind === "create";
    if (!creating && typed !== review.pool.name) return;
    const path = creating
      ? url
      : url + "/" + encodeURIComponent(review.pool.name);
    const data = creating
      ? review.draft
      : {
          uid: review.pool.uid,
          resourceVersion: review.pool.resourceVersion,
          confirmName: typed,
          ...(review.kind === "scale"
            ? { replicas: review.replicas }
            : review.kind === "remove"
              ? {}
              : { paused: review.kind === "pause" }),
        };
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const response = await fetch(path, {
        method: creating
          ? "POST"
          : review.kind === "remove"
            ? "DELETE"
            : "PATCH",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(data),
      });
      if (!response.ok) {
        const detail = await response.json().catch(() => ({}));
        throw Error(
          detail.message ||
            "Pool request failed (" +
              response.status +
              "). Check permissions and refresh.",
        );
      }
      setNotice(
        "Request accepted. Check the pool and member counts as KubeVirt reconciles.",
      );
      setView("list");
      refresh();
    } catch (e) {
      setError(
        e instanceof Error
          ? e.message
          : "Refresh the pool before trying again.",
      );
    } finally {
      setBusy(false);
      setReview(undefined);
      setTyped("");
      tick((n) => n + 1);
    }
  }
  const title = review
    ? labels[review.kind]
    : view === "list"
      ? "Pools in this namespace"
      : view === "create"
        ? "New stateless pool"
        : pool?.name || "Pool details";
  const memberNames = pool && (
    <>
      <h3>Member VMs</h3>
      {pool.members.length ? (
        <ul>
          {pool.members.map((name) => (
            <li key={name}>{name}</li>
          ))}
        </ul>
      ) : (
        <p>No members observed.</p>
      )}
    </>
  );
  return (
    <Drawer title="VM pools" onClose={close}>
      <div className="pool-panel">
        {view === "list" ? (
          <label className="field">
            Pool namespace
            <input
              list="pool-namespaces"
              maxLength={63}
              value={ns}
              onChange={(e) => {
                setNS(e.target.value);
                setNotice("");
                setError("");
              }}
            />
            <datalist id="pool-namespaces">
              {options.map((n) => (
                <option key={n} value={n} />
              ))}
            </datalist>
          </label>
        ) : (
          <button className="pool-back" disabled={busy} onClick={back}>
            <ArrowLeft size={15} />
            {review ? "Back to settings" : "All pools"} · {ns}
          </button>
        )}
        <div className="pool-bar">
          <h3 tabIndex={-1} ref={heading}>
            {title}
          </h3>
          {!review && view !== "create" && url && (
            <button
              aria-label="Refresh pools"
              title="Refresh pools"
              onClick={() => tick((n) => n + 1)}
            >
              <RefreshCw size={15} />
            </button>
          )}
        </div>
        {!url && <p>Enter a valid namespace to load its pools.</p>}
        {notice && <p role="status">{notice}</p>}
        {(error || result.error) && (
          <p role="alert" className="error">
            {error || result.error}
          </p>
        )}
        {url && result.busy && !result.data && (
          <p role="status">Loading pools…</p>
        )}
        {result.data && !result.data.available && (
          <p>
            The KubeVirt beta pool API is unavailable here. Individual VMs
            remain available.
          </p>
        )}
        {result.data?.available &&
          (review ? (
            <>
              <ReviewDetails review={review} />
              {session?.dedicatedArm64 &&
                review.kind === "create" &&
                review.draft.architecture === "arm64" && (
                  <p className="notice">
                    Each replica reserves {review.draft.cpu} dedicated host
                    CPU(s) on a CPU Manager node.
                  </p>
                )}
              {review.kind !== "create" && (
                <label className="field">
                  Confirm pool name
                  <input
                    disabled={busy}
                    value={typed}
                    autoComplete="off"
                    onChange={(e) => setTyped(e.target.value)}
                  />
                  <small>
                    Type {review.pool.name} to apply this change in {ns}.
                  </small>
                </label>
              )}
              <PermissionButton
                namespace={ns}
                permission={
                  review.kind === "create"
                    ? "poolCreate"
                    : review.kind === "remove"
                      ? "poolDelete"
                      : "poolChange"
                }
                resourceName={review.kind === "create" ? "" : review.pool.name}
                className="primary"
                disabled={
                  !write ||
                  busy ||
                  (review.kind !== "create" && typed !== review.pool.name)
                }
                onClick={() => void submit()}
              >
                {busy ? "Submitting…" : labels[review.kind]}
              </PermissionButton>
            </>
          ) : view === "list" ? (
            <>
              <p>
                Each pool maintains a desired number of guests. Counts refresh
                every 10 seconds while this drawer is open.
              </p>
              {write ? (
                <PermissionButton
                  namespace={ns}
                  permission="poolCreate"
                  className="primary"
                  onClick={() => {
                    setView("create");
                    setNotice("");
                    setError("");
                  }}
                >
                  <Plus size={15} /> New pool
                </PermissionButton>
              ) : (
                <p>
                  Pool changes require administrator access in this namespace.
                </p>
              )}
              {result.data.items.length === 0 && <p>No VM pools in {ns}.</p>}
              {result.data.items.map((p) => (
                <button
                  className="pool-row"
                  key={p.uid}
                  onClick={() => {
                    select(p.uid);
                    setShowPlacement(false);
                    setCount(String(p.replicas));
                    setView("detail");
                    setNotice("");
                    setError("");
                  }}
                >
                  <span>
                    {p.name}
                    <small>
                      {p.ready} of {p.replicas} ready ·{" "}
                      {p.paused
                        ? "Reconciliation paused"
                        : p.architecture?.toUpperCase() ||
                          "Architecture unspecified"}
                    </small>
                  </span>
                  <ChevronRight size={17} />
                </button>
              ))}
            </>
          ) : view === "create" ? (
            write && (
              <CreatePool
                dedicatedArm64={session?.dedicatedArm64}
                nodes={nodes}
                draft={draft}
                edit={edit}
                review={(placement) =>
                  setReview({ kind: "create", draft: { ...draft, placement } })
                }
              />
            )
          ) : !pool ? (
            <p>
              The selected pool is no longer present. Return to the list to
              select its replacement.
            </p>
          ) : (
            <>
              <div className="pool-links">
                <Status
                  value={
                    pool.paused
                      ? "Paused"
                      : pool.ready === pool.replicas &&
                          pool.current === pool.replicas
                        ? "Ready"
                        : "Waiting"
                  }
                />
                <a
                  href={
                    "#/load-balancers?namespace=" +
                    encodeURIComponent(ns) +
                    "&q=" +
                    encodeURIComponent(pool.name)
                  }
                  onClick={close}
                >
                  View pool services
                </a>
                {write && (
                  <a
                    href={
                      "#/load-balancers?namespace=" +
                      encodeURIComponent(ns) +
                      "&create=1&target=" +
                      encodeURIComponent("VirtualMachinePool/" + pool.name)
                    }
                    onClick={close}
                  >
                    Publish pool service
                  </a>
                )}
              </div>
              <Pair name="Readiness">{pool.readiness || "No guest probe"}</Pair>
              <Pair name="Guest architecture">
                <Badge value={pool.architecture} />
              </Pair>
              <Pair name="Ready / current / desired">
                {pool.ready} / {pool.current} / {pool.replicas}
              </Pair>
              {pool.image && <Pair name="Container disk">{pool.image}</Pair>}
              {pool.conditions.map((c) => (
                <p key={c}>{c}</p>
              ))}
              <button
                type="button"
                aria-expanded={showPlacement}
                aria-controls={showPlacement ? "pool-placement" : undefined}
                onClick={() => setShowPlacement((shown) => !shown)}
              >
                {showPlacement ? "Hide placement" : "Inspect placement"}
              </button>
              {showPlacement ? (
                <Suspense fallback={<p role="status">Loading placement…</p>}>
                  <PoolPlacementPanel
                    key={pool.uid}
                    path={url + "/" + encodeURIComponent(pool.name)}
                    namespace={ns}
                    poolName={pool.name}
                    uid={pool.uid}
                    fallback={memberNames}
                    close={close}
                  />
                </Suspense>
              ) : (
                memberNames
              )}
              {!pool.manageable ? (
                <p>{pool.reason}</p>
              ) : !write ? (
                <p>This pool is read-only for your account.</p>
              ) : (
                <>
                  <h3>Reconciliation</h3>
                  <p>
                    Pausing stops controller updates. Running guests continue.
                  </p>
                  <PermissionButton
                    namespace={ns}
                    permission="poolChange"
                    resourceName={pool.name}
                    onClick={() =>
                      setReview({
                        kind: pool.paused ? "resume" : "pause",
                        pool,
                      })
                    }
                  >
                    {pool.paused ? "Review resume" : "Review pause"}
                  </PermissionButton>
                  {!pool.paused && (
                    <form
                      onSubmit={(e) => {
                        e.preventDefault();
                        setReview({
                          kind: "scale",
                          pool,
                          replicas: Number(count),
                        });
                      }}
                    >
                      <label className="field">
                        Desired replicas
                        <input
                          type="number"
                          min={0}
                          max={16}
                          required
                          value={count}
                          onChange={(e) => setCount(e.target.value)}
                        />
                      </label>
                      <PermissionButton
                        namespace={ns}
                        permission="poolChange"
                        resourceName={pool.name}
                        type="submit"
                        disabled={
                          count === "" || Number(count) === pool.replicas
                        }
                      >
                        Review scale
                      </PermissionButton>
                    </form>
                  )}
                  <h3>Remove pool</h3>
                  {pool.replicas ||
                  pool.current ||
                  pool.ready ||
                  pool.members.length ? (
                    <p>
                      Scale to zero and wait for all members to disappear before
                      removing this pool.
                    </p>
                  ) : (
                    <PermissionButton
                      namespace={ns}
                      permission="poolDelete"
                      resourceName={pool.name}
                      onClick={() => setReview({ kind: "remove", pool })}
                    >
                      Review deletion
                    </PermissionButton>
                  )}
                </>
              )}
            </>
          ))}
      </div>
    </Drawer>
  );
}
function CreatePool({
  dedicatedArm64,
  nodes,
  draft: d,
  edit,
  review,
}: {
  nodes: Node[];
  dedicatedArm64?: boolean;
  draft: PoolCreate;
  edit: (d: PoolCreate) => void;
  review: (placement?: Placement) => void;
}) {
  const [placement, setPlacement] = useState<Placement | null>();
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (placement !== null) review(placement);
      }}
    >
      <p>
        Use a bootable container disk built for the selected architecture. Guest
        writes are temporary. Start with zero replicas to create only the pool.
      </p>
      <label className="field">
        Pool name
        <input
          required
          pattern={"[a-z0-9](?:[a-z0-9\\-]*[a-z0-9])?"}
          maxLength={50}
          value={d.name}
          onChange={(e) => edit({ ...d, name: e.target.value })}
        />
      </label>
      <label className="field">
        Container disk image
        <input
          required
          maxLength={512}
          placeholder="registry.example.org/guests/linux:1.0"
          value={d.image}
          onChange={(e) => edit({ ...d, image: e.target.value })}
        />
        <small>
          Include a registry and tag. Prefer an immutable SHA-256 digest when
          available.
        </small>
      </label>
      <label className="field">
        Guest architecture
        <select
          value={d.architecture}
          onChange={(e) => {
            setPlacement(undefined);
            edit({
              ...d,
              architecture: e.target.value === "amd64" ? "amd64" : "arm64",
            });
          }}
        >
          <option value="arm64">ARM64</option>
          <option value="amd64">AMD64</option>
        </select>
      </label>
      <div className="pool-sizes">
        {(
          [
            ["cpu", "vCPUs per VM", 1, 8],
            ["memoryMiB", "Memory per VM (MiB)", 128, 16384],
            ["replicas", "Initial replicas", 0, 16],
          ] as const
        ).map(([key, label, min, max]) => (
          <label key={key} className="field">
            {label}
            <input
              type="number"
              required
              min={min}
              max={max}
              value={Number.isNaN(d[key]) ? "" : d[key]}
              onChange={(e) => edit({ ...d, [key]: e.target.valueAsNumber })}
            />
          </label>
        ))}
      </div>
      {dedicatedArm64 && d.architecture === "arm64" && (
        <p className="notice">
          Each ARM64 replica requires one free host CPU per vCPU on a CPU
          Manager node.
        </p>
      )}
      <label className="field">
        Guest readiness
        <select
          value={d.readiness?.kind || ""}
          onChange={(e) => {
            const kind = e.target.value;
            edit({
              ...d,
              readiness:
                kind === "HTTP" || kind === "TCP"
                  ? {
                      kind,
                      port: d.readiness?.port || 8080,
                      path: kind === "HTTP" ? "/ready" : "",
                      delay: 30,
                      period: 10,
                      timeout: 2,
                      failures: 3,
                    }
                  : undefined,
            });
          }}
        >
          <option value="">No application check</option>
          <option>TCP</option>
          <option>HTTP</option>
        </select>
      </label>
      {d.readiness && (
        <fieldset className="lb-form">
          <legend>Readiness settings</legend>
          <small>
            A failed check removes the replica from normal Service traffic
            across all ports. It does not restart the guest.
          </small>
          {d.readiness.kind === "HTTP" && (
            <label className="field">
              HTTP path
              <input
                required
                value={d.readiness.path}
                onChange={(e) =>
                  edit({
                    ...d,
                    readiness: { ...d.readiness!, path: e.target.value },
                  })
                }
              />
            </label>
          )}
          {(
            [
              ["port", "Guest port", 1, 65535],
              ["delay", "Initial delay (seconds)", 0, 3600],
              ["period", "Interval (seconds)", 1, 600],
              [
                "timeout",
                "Timeout (seconds)",
                1,
                Math.min(60, d.readiness.period),
              ],
              ["failures", "Failure threshold", 1, 30],
            ] as const
          ).map(([key, title, min, max]) => (
            <label key={key} className="field">
              {title}
              <input
                required
                type="number"
                min={min}
                max={max}
                value={d.readiness![key]}
                onChange={(e) =>
                  edit({
                    ...d,
                    readiness: {
                      ...d.readiness!,
                      [key]: e.target.valueAsNumber,
                    },
                  })
                }
              />
            </label>
          ))}
        </fieldset>
      )}
      <NodePlacement
        key={d.architecture}
        nodes={nodes}
        architecture={d.architecture}
        value={placement}
        onChange={setPlacement}
        hint="Leave blank to let Kubernetes select matching hosts. Selecting a node pins every replica to it. Review placement again after returning from confirmation."
      />
      <button className="primary" type="submit" disabled={placement === null}>
        Review pool
      </button>
    </form>
  );
}
function ReviewDetails({ review: r }: { review: Review }) {
  if (r.kind === "create") {
    const d = r.draft;
    return (
      <>
        <Pair name="Pool">{d.name}</Pair>
        <Pair name="Image">{d.image}</Pair>
        <Pair name="Per guest">
          {d.architecture.toUpperCase()} · {d.cpu} vCPU · {d.memoryMiB} MiB
        </Pair>
        <Pair name="Replicas">{d.replicas}</Pair>
        {d.readiness && (
          <Pair name="Readiness">
            {d.readiness.kind} {d.readiness.port}
            {d.readiness.path} · delay {d.readiness.delay}s · every{" "}
            {d.readiness.period}s · timeout {d.readiness.timeout}s ·{" "}
            {d.readiness.failures} failures
          </Pair>
        )}
        <Pair name="Placement">{d.placement?.node || "Automatic"}</Pair>
        {d.placement?.tolerations.map((t) => (
          <Pair key={t.key} name="Toleration">
            {t.key}={t.value} · {t.effect}
          </Pair>
        ))}
        <p>
          {d.replicas
            ? "KubeVirt will start these guests immediately and replace stopped instances."
            : "No guests will start until you scale the pool."}{" "}
          Each guest uses temporary storage and the default pod network.
        </p>
      </>
    );
  }
  const p = r.pool;
  return (
    <>
      <Pair name="Pool">{p.name}</Pair>
      {r.kind === "scale" ? (
        <>
          <Pair name="Desired replicas">
            {p.replicas} → {r.replicas}
          </Pair>
          <p>
            {r.replicas < p.replicas
              ? "KubeVirt chooses which guests to remove. Their active sessions and local changes will be lost. Save any work before scaling down."
              : "New guests start automatically. Use Inspect placement in pool settings to check hosts and launch blockers."}
          </p>
        </>
      ) : (
        <p>
          {r.kind === "remove"
            ? "Remove this empty pool. Remaining dependents are orphaned."
            : r.kind === "pause"
              ? "Suspend pool reconciliation. Existing guests keep running."
              : "Reapply the desired replica count and template. KubeVirt may create or remove guests and discard local changes."}
        </p>
      )}
      {p.members.length > 0 && (
        <>
          <h3>Current members</h3>
          <ul>
            {p.members.map((m) => (
              <li key={m}>{m}</li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}
