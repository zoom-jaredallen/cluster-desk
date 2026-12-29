import { capacityLink, traceLink } from "./operation-links";
import { ListRestart, RefreshCw, RotateCw, Undo2 } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { observationLink } from "./diagnostics-navigation";
import { useEffect, useRef, useState } from "react";
import type {
  RolloutChangeResult,
  RolloutDetail,
  RolloutDirectory,
  RolloutPod,
  RolloutRevision,
  RolloutWorkload,
} from "./api/generated";
import { PageActions, Pair, ResourceContext, Status } from "./components";
import { RowTable, useRows } from "./resource-table";
import { RolloutReview } from "./rollouts-review";
import { useSelectedUID } from "./use-selected-uid";
import { useData } from "./use-data";
import "./rollouts.css";

type Props = { namespace: string; revision: number; writable: boolean };
type Selection = Pick<RolloutWorkload, "namespace" | "kind" | "name" | "uid">;
type Review = { workload: RolloutWorkload } & (
  | { operation: "restart" }
  | { operation: "rollback"; revision: RolloutRevision }
);
const root = "/api/v1/operations/rollouts";
const kinds = ["Deployment", "StatefulSet", "DaemonSet"] as const;
const sections = [
  { tab: "", label: "Overview" },
  { tab: "history", label: "Revision history" },
  { tab: "pods", label: "Problem Pods" },
];

function routeQuery() {
  return new URLSearchParams(location.hash.split("?")[1]);
}

function rolloutLink(selection?: Selection, tab = "") {
  const q = routeQuery();
  for (const key of ["scope", "kind", "workload", "tab", "uid"]) q.delete(key);
  if (selection) {
    q.set("scope", selection.namespace);
    q.set("kind", selection.kind);
    q.set("workload", selection.name);
    if (selection.uid) q.set("uid", selection.uid);
    if (tab) q.set("tab", tab);
  }
  return "#/rollouts" + (q.size ? "?" + q : "");
}

function diagnosticLink(namespace: string, pod: string, uid: string) {
  const q = new URLSearchParams({ view: "pods", scope: namespace, pod, uid });
  const global = routeQuery().get("namespace");
  if (global) q.set("namespace", global);
  return "#/diagnostics?" + q;
}

const readMessages: Record<RolloutDirectory["state"], string> = {
  available: "",
  partial:
    "Partial results. Try a narrower scope.",
  denied: "Access denied. Choose a permitted namespace or ask for read access.",
  missing: "This API is unavailable. Check that the cluster provides this resource.",
  unavailable: "Kubernetes could not complete this read. Refresh to retry.",
};

function ReadNotice({
  label,
  state,
}: {
  label: string;
  state: RolloutDirectory["state"];
}) {
  if (state === "available") return null;
  return (
    <p className="rollout-notice" role="status">
      {label}. {readMessages[state]}
    </p>
  );
}

function readError(status?: number) {
  if (status === 403) return readMessages.denied;
  if (status === 404) return "Resource unavailable. Check the namespace and refresh the list.";
  if (status === 401) return "Session expired. Sign in again.";
  return readMessages.unavailable;
}

function Refresh({ busy, sampled, onClick }: {
  busy: boolean;
  sampled?: Date;
  onClick: () => void;
}) {
  const read = busy ? "Refreshing…" : sampled ? "Read " + sampled.toLocaleTimeString() : "";
  return (
    <>
      <IconButton
        name="Refresh"
        icon={<RefreshCw />}
        disabled={busy}
        description={read}
        onClick={onClick}
      />
      <span className="rollout-read" aria-live="polite">{read}</span>
    </>
  );
}

function RolloutDirectoryView({ namespace, revision, returnTo }: Props & {
  returnTo: { current: string | null };
}) {
  const [refreshed, setRefreshed] = useState(0);
  const result = useData<RolloutDirectory>(
    root + (namespace ? "?" + new URLSearchParams({ namespace }) : ""),
    revision + refreshed,
  );
  const report = result.data;
  const rows = useRows<RolloutWorkload>({
    name: "Rollouts",
    rows: report?.items ?? [],
    searchLabel: "Search rollouts",
    placeholder: "Search rollouts",
    initialOrder: "name:asc",
    share: true,
    sharePage: true,
    collapseFacets: "drawer",
    fitRevision: result.sampled?.getTime(),
    facets: [
      {
        key: "rolloutKind",
        label: "Kind",
        all: "All kinds",
        value: (workload) => workload.kind,
        options: [...kinds],
      },
      {
        key: "health",
        label: "Health",
        all: "All health states",
        value: (workload) => workload.health,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Workload",
        value: (workload) => workload.name,
        render: (workload) => (
          <a
            href={rolloutLink(workload)}
            data-rollout={workload.uid}
            onClick={(e) => {
              if (!e.metaKey && !e.ctrlKey && !e.shiftKey)
                returnTo.current = workload.uid;
            }}
          >
            {workload.name}
          </a>
        ),
      },
      {
        key: "health",
        label: "Health",
        value: (workload) => workload.health,
        render: (workload) => <Status value={workload.health} />,
      },
      {
        key: "namespace",
        label: "Namespace",
        value: (workload) => workload.namespace,
      },
      { key: "kind", label: "Kind", value: (workload) => workload.kind },
      {
        key: "ready",
        label: "Ready / desired",
        sort: (workload) => workload.ready,
        value: (workload) => workload.ready + " / " + workload.desired,
        render: (workload) => (
          <>
            {workload.ready} / {workload.desired}
            {workload.desired > 0 && (
              <progress aria-hidden="true" value={workload.ready} max={workload.desired} />
            )}
          </>
        ),
      },
    ],
  });
  useEffect(() => {
    if (!returnTo.current || !report) return;
    const frame = requestAnimationFrame(() => {
      const link = document.querySelector<HTMLAnchorElement>(
        '[data-rollout="' + CSS.escape(returnTo.current ?? "") + '"]',
      );
      returnTo.current = null;
      link?.focus({ preventScroll: true });
      link?.scrollIntoView({ block: "nearest" });
    });
    return () => cancelAnimationFrame(frame);
  }, [report, returnTo]);
  const failed = rows.facetShortcut("health", "Failed");
  const incomplete =
    report?.sources.filter((source) => source.state !== "available") ?? [];
  const partial = report?.state !== "available" || incomplete.length > 0;
  return (
    <>
      <PageActions>
        {report && (failed.count > 0 || failed.pressed) && (
          <button
            className="rollout-failures"
            aria-pressed={failed.pressed}
            onClick={failed.toggle}
          >
            {failed.count}{partial && failed.count > 0 ? "+" : ""} failed
          </button>
        )}
        <Refresh
          busy={result.busy}
          sampled={result.sampled}
          onClick={() => setRefreshed((n) => n + 1)}
        />
      </PageActions>
      <section
        className="panel rollout-panel rollout-directory"
        aria-label="Rollouts"
        aria-busy={result.busy}
      >
        {!report && (
          <p className="empty" role={result.error ? "alert" : "status"}>
            {result.error ? readError(result.status) : "Loading rollouts…"}
          </p>
        )}
        {report && (
          <ReadNotice label="Rollout inventory" state={report.state} />
        )}
        {incomplete.length > 0 && (
          <details className="rollout-sources">
            <summary>Incomplete sources ({incomplete.length})</summary>
            <ul>
              {incomplete.map(({ namespace, kind, state }) => (
                <li key={namespace + "/" + kind}>
                  {namespace ? namespace + " / " : ""}
                  {kind}. {readMessages[state]}
                </li>
              ))}
            </ul>
          </details>
        )}
        {report &&
          (report.state === "available" || report.items.length > 0) && (
            <RowTable
              view={rows}
              rowKey={(workload) => workload.uid}
              empty="No rollouts in this scope."
            />
          )}
      </section>
    </>
  );
}

function RevisionHistory({
  detail,
  writable,
  review,
}: {
  detail: RolloutDetail;
  writable: boolean;
  review: (revision: RolloutRevision) => void;
}) {
  const { workload } = detail;
  const canRollback = writable && detail.rollback;
  const rows = useRows<RolloutRevision>({
    name: "Revision history",
    rows: detail.revisions,
    searchLabel: "Search revisions",
    initialSize: 10,
    columns: [
      {
        key: "revision",
        label: "Revision",
        value: (item) => item.revision,
        render: (item) => (
          <>
            {item.revision}
            {item.current && (
              <small>
                {workload.kind === "StatefulSet"
                  ? "Update revision"
                  : "Current revision"}
              </small>
            )}
          </>
        ),
      },
      {
        key: "source",
        label:
          workload.kind === "Deployment" ? "ReplicaSet" : "ControllerRevision",
        value: (item) => item.name,
      },
      ...(workload.kind === "Deployment"
        ? [
            {
              key: "ready",
              label: "Ready replicas",
              value: (item: RolloutRevision) => item.ready,
            },
          ]
        : []),
      ...(canRollback
        ? [
            {
              key: "action",
              label: "Action",
              value: (item: RolloutRevision) =>
                item.rollback ? "Review rollback" : null,
              render: (item: RolloutRevision) =>
                item.rollback && (
                  <IconButton
                    icon={<Undo2 />}
                    onClick={() => review(item)}
                    name={"Review rollback to revision " + item.revision}
                  />
                ),
            },
          ]
        : []),
    ],
  });
  return (
    <section className="panel rollout-panel" aria-labelledby="rollout-history">
      <h3 id="rollout-history">Revision history</h3>
      <ReadNotice label="Revision history" state={detail.historyState} />
      {detail.historyState === "available" &&
        workload.kind === "Deployment" &&
        !detail.rollback &&
        !detail.actionsReason && (
          <p className="hint">
            No retained earlier revision is eligible for rollback.
          </p>
        )}
      {(detail.historyState === "available" || detail.revisions.length > 0) && (
        <RowTable
          view={rows}
          rowKey={(item) => item.uid}
          empty="No retained revisions."
        />
      )}
    </section>
  );
}

function ProblemPods({ detail }: { detail: RolloutDetail }) {
  const namespace = detail.workload.namespace;
  const rows = useRows<RolloutPod>({
    name: "Problem Pods",
    rows: detail.pods,
    searchLabel: "Search problem Pods",
    initialSize: 10,
    columns: [
      {
        key: "name",
        label: "Pod",
        value: (pod) => pod.name,
        render: (pod) => (
          <a href={diagnosticLink(namespace, pod.name, pod.uid)}>{pod.name}</a>
        ),
      },
      {
        key: "phase",
        label: "Phase",
        value: (pod) => pod.phase,
        render: (pod) => <Status value={pod.phase} />,
      },
      { key: "signal", label: "Signal", value: (pod) => pod.signal },
      {
        key: "inspect",
        label: "Inspect",
        value: () => "Logs · History",
        render: (pod) => (
          <>
            <a
              aria-label={"Logs for " + pod.name}
              href={observationLink("logs", {
                scope: namespace,
                pod: pod.name,
                uid: pod.uid,
              })}
            >
              Logs
            </a>{" "}
            ·{" "}
            <a
              aria-label={"History for " + pod.name}
              href={observationLink("monitoring", {
                scope: namespace,
                pod: pod.name,
                uid: pod.uid,
              })}
            >
              History
            </a>
          </>
        ),
      },
      { key: "restarts", label: "Restarts", value: (pod) => pod.restarts },
    ],
  });
  return (
    <section className="panel rollout-panel" aria-labelledby="rollout-pods">
      <h3 id="rollout-pods">Problem Pods</h3>
      <ReadNotice label="Owned Pod inventory" state={detail.podState} />
      {(detail.podState === "available" || detail.pods.length > 0) && (
        <RowTable
          view={rows}
          rowKey={(pod) => pod.uid}
          empty="No problem Pods in the verified inventory."
        />
      )}
    </section>
  );
}

function RolloutDetailView({
  selection,
  revision,
  writable,
  tab,
}: {
  selection: Selection;
  revision: number;
  writable: boolean;
  tab: string;
}) {
  const [refreshed, setRefreshed] = useState(0);
  const [review, setReview] = useState<Review>();
  const [accepted, setAccepted] = useState<RolloutChangeResult>();
  const path = [selection.namespace, selection.kind, selection.name]
    .map(encodeURIComponent)
    .join("/");
  const result = useData<RolloutDetail>(
    root + "/" + path,
    revision + refreshed,
  );
  const detail = result.data;
  const uid = useSelectedUID(selection.uid, detail?.workload.uid);
  if (detail && (!uid || detail.workload.uid !== uid)) {
    return (
      <p className="panel rollout-notice" role="alert">
        This workload was replaced. <a href={rolloutLink()}>Return to Rollouts</a> and select the current workload.
      </p>
    );
  }
  const refresh = () => setRefreshed((n) => n + 1);
  const canReview = writable && !result.busy;
  const canRestart = canReview && detail?.restart;
  const firstProblem = detail?.pods[0];

  return (
    <>
      <PageActions>
        <Refresh busy={result.busy} sampled={result.sampled} onClick={refresh} />
        {canRestart && (
          <IconButton
            name="Review restart"
            icon={<RotateCw />}
            className="primary"
            onClick={() =>
              setReview({ operation: "restart", workload: detail.workload })
            }
          />
        )}
      </PageActions>
      <ResourceContext
        icon={<ListRestart size={16} />}
        kind={selection.kind}
        namespace={selection.namespace}
        status={detail?.workload.health}
      />
      <div className="rollout-navigation">
        <nav className="rollout-tabs" aria-label="Rollout views">
          {sections.map((section) => (
            <a
              key={section.tab}
              href={rolloutLink(selection, section.tab)}
              aria-current={section.tab === tab ? "page" : undefined}
            >
              {section.label}
            </a>
          ))}
        </nav>
      </div>
      {accepted && (
        <p className="panel rollout-notice" role="status">
          Kubernetes accepted the {accepted.operation}
          {accepted.revision ? " to revision " + accepted.revision : ""}.{" "}
          {result.busy ? "Reading the latest state…" : detail && tab && (
            <a href={rolloutLink(selection)}>Check progress on Overview</a>
          )}
        </p>
      )}
      {!detail ? (
        <p className="panel empty" role={result.error ? "alert" : "status"}>
          {result.error ? readError(result.status) : "Loading rollout details…"}
        </p>
      ) : (
        <>
          {detail.actionsReason && (
            <p className="rollout-notice" role="status">
              {detail.actionsReason}
            </p>
          )}
          {tab === "history" && (
            <RevisionHistory
              detail={detail}
              writable={canReview}
              review={(revision) =>
                setReview({
                  operation: "rollback",
                  workload: detail.workload,
                  revision,
                })
              }
            />
          )}
          {tab === "pods" && <ProblemPods detail={detail} />}
          {tab === "" && (
            <section
              className="panel rollout-panel"
              aria-labelledby="rollout-progress"
              aria-busy={result.busy}
            >
              <h2 id="rollout-progress">Replica progress</h2>
              <nav className="resource-links" aria-label="Rollout diagnostics">
                <a href={traceLink(detail.workload)}>Trace application</a>
                {capacityLink(detail.workload) && (
                  <a href={capacityLink(detail.workload, String(detail.workload.desired), detail.workload.kind === "Deployment" ? "auto" : "0")}>
                    Estimate placement
                  </a>
                )}
              </nav>
              {detail.condition && (
                <p className="rollout-notice" role="status">
                  {detail.condition}
                </p>
              )}
              {detail.workload.generation >
                detail.workload.observedGeneration && (
                <p className="rollout-notice" role="status">
                  The controller has yet to observe this workload generation.
                </p>
              )}
              <div className="rollout-progress">
                {(["Ready", "Updated", "Available"] as const).map((label) => {
                  const { ready, updated, available, desired } = detail.workload;
                  const count = { Ready: ready, Updated: updated, Available: available }[label];
                  return (
                    <div key={label}>
                      <span>{label}</span>
                      <strong>{count} <span>of {desired} desired</span></strong>
                      {desired > 0 && <progress aria-hidden="true" value={count} max={desired} />}
                    </div>
                  );
                })}
              </div>
              <ReadNotice label="Owned Pod inventory" state={detail.podState} />
              {firstProblem && (
                <div className="rollout-problem">
                  <strong>{firstProblem.signal || firstProblem.phase}</strong>
                  <a href={diagnosticLink(selection.namespace, firstProblem.name, firstProblem.uid)}>
                    {firstProblem.name}
                  </a>
                  {detail.pods.length > 1 && (
                    <a href={rolloutLink(selection, "pods")}>
                      View {detail.pods.length} reported problem Pods
                    </a>
                  )}
                </div>
              )}
              <Pair name="Update strategy">{detail.workload.strategy}</Pair>
              <Pair name="Generation">
                {detail.workload.observedGeneration} observed /{" "}
                {detail.workload.generation} desired
              </Pair>
            </section>
          )}
          {review && writable && (
            <RolloutReview
              workload={review.workload}
              operation={review.operation}
              revision={
                review.operation === "rollback" ? review.revision : undefined
              }
              close={(stale) => {
                setReview(undefined);
                if (stale) refresh();
              }}
              accepted={(change) => {
                setAccepted(change);
                setReview(undefined);
                refresh();
              }}
            />
          )}
        </>
      )}
    </>
  );
}

export function Rollouts(props: Props) {
  const params = routeQuery();
  const name = params.get("workload");
  const returnTo = useRef<string | null>(null);
  // Initialise the new inventory from its scoped URL before results arrive.
  if (name === null)
    return (
      <RolloutDirectoryView
        key={props.namespace}
        {...props}
        returnTo={returnTo}
      />
    );
  const namespace = params.get("scope") || props.namespace;
  const kind = kinds.find((value) => value === params.get("kind"));
  if (!kind || !namespace || !name) {
    return (
      <section className="panel empty" role="alert">
        Choose a Deployment, StatefulSet or DaemonSet.{" "}
        <a href={rolloutLink()}>All rollouts</a>
      </section>
    );
  }
  const tab = params.get("tab");
  const uid = params.get("uid") || "";
  return (
    <RolloutDetailView
      key={JSON.stringify([namespace, kind, name, uid])}
      selection={{ namespace, kind, name, uid }}
      revision={props.revision}
      writable={props.writable}
      tab={tab === "history" || tab === "pods" ? tab : ""}
    />
  );
}
