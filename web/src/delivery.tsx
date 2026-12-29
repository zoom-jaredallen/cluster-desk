import { useState } from "react";
import { RefreshCw } from "lucide-react";
import type {
  DeliveryDetail,
  DeliveryInventory,
  DeliveryItem,
  DeliveryKindState,
  DeliveryReference,
} from "./api/generated";
import { PageActions, Pair, Status } from "./components";
import { DeliveryReview } from "./delivery-review";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./delivery.css";

type Props = { namespace: string; revision: number; writable: boolean; canPropose: boolean };
const kinds: DeliveryItem["kind"][] = [
  "Kustomization",
  "HelmRelease",
  "GitRepository",
  "HelmRepository",
  "OCIRepository",
  "HelmChart",
];

const health: Record<DeliveryItem["health"], string> = {
  ready: "Ready",
  failed: "Failed",
  reconciling: "Reconciling",
  suspended: "Suspended",
  terminating: "Terminating",
  stale: "Stale",
  unknown: "Unknown",
};

const availability: Record<DeliveryKindState["state"], string> = {
  available: "Available",
  missing: "Supported API version is not served.",
  denied: "Kubernetes denied access.",
  partial: "Partial results. Narrow the namespace scope or refresh.",
  unavailable: "Kubernetes could not complete the read.",
};

function params() {
  return new URLSearchParams(location.hash.split("?")[1]);
}

function deliveryLink(item?: DeliveryReference) {
  const q = params();
  for (const field of ["scope", "kind", "name", "uid"]) q.delete(field);
  if (item) {
    q.set("scope", item.namespace);
    q.set("kind", item.kind);
    q.set("name", item.name);
    if (item.uid) q.set("uid", item.uid);
  }
  return "#/gitops" + (q.size ? "?" + q : "");
}

function driftLink(item: DeliveryItem) {
  const q = new URLSearchParams({ scope: item.namespace });
  if (item.kind === "HelmRelease") q.set("kind", item.kind);
  q.set("name", item.name);
  q.set("uid", item.uid);
  const global = params().get("namespace");
  if (global) q.set("namespace", global);
  return "#/drift?" + q;
}

function deliveryEndpoint(item: DeliveryReference) {
  return (
    "/api/v1/namespaces/" +
    encodeURIComponent(item.namespace) +
    "/delivery/" +
    encodeURIComponent(item.kind) +
    "/" +
    encodeURIComponent(item.name)
  );
}

function Refresh({ busy, refresh }: { busy: boolean; refresh: () => void }) {
  return (
    <button disabled={busy} onClick={refresh}>
      <RefreshCw size={16} aria-hidden /> Refresh
    </button>
  );
}

function Inventory({ namespace, revision }: Props) {
  const [refreshes, refresh] = useState(0);
  const selected = params().get("deliveryKind") ?? "";
  const [request, setRequest] = useState({
    namespace,
    revision,
    refreshes,
    kind: selected,
  });
  const query = new URLSearchParams();
  if (request.namespace) query.set("namespace", request.namespace);
  if (request.kind) query.set("kind", request.kind);
  const result = useData<DeliveryInventory>(
    "/api/v1/delivery" + (query.size ? "?" + query : ""),
    request.revision + request.refreshes,
  );
  const report = result.data;
  // A bookmark, scope change or refresh should only read the selected kind.
  // Reuse a complete kind from an already loaded all-kind inventory locally.
  const local =
    !request.kind &&
    report?.kinds.some(
      ({ kind, state }) => kind === selected && state === "available",
    );
  if (
    request.namespace !== namespace ||
    request.revision !== revision ||
    request.refreshes !== refreshes ||
    (request.kind !== selected && !local)
  ) {
    setRequest({ namespace, revision, refreshes, kind: selected });
  }
  const rows = useRows<DeliveryItem>({
    name: "GitOps resources",
    rows: report?.items ?? [],
    searchLabel: "Search GitOps resources",
    share: true,
    initialOrder: "name:asc",
    facets: [
      {
        key: "deliveryKind",
        label: "Flux kind",
        all: "All Flux kinds",
        value: (row) => row.kind,
        options: kinds,
      },
      {
        key: "attention",
        label: "Attention",
        all: "All resources",
        value: (row) => (row.health === "ready" ? "ready" : "needs-attention"),
        display: (value) => (value === "ready" ? "Ready" : "Needs attention"),
        options: ["ready", "needs-attention"],
      },
      {
        key: "health",
        label: "Health",
        all: "All health states",
        value: (row) => row.health,
        display: (value) => health[value as DeliveryItem["health"]] ?? value,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Resource",
        value: (row) => row.name,
        render: (row) => <a href={deliveryLink(row)}>{row.name}</a>,
      },
      { key: "namespace", label: "Namespace", value: (row) => row.namespace },
      { key: "kind", label: "Kind", value: (row) => row.kind },
      {
        key: "health",
        label: "Health",
        value: (row) => health[row.health],
        render: (row) => <Status value={health[row.health]} />,
      },
      { key: "reason", label: "Reason", value: (row) => row.reason },
    ],
  });
  const incomplete =
    report?.kinds.filter(({ state }) => state !== "available") ?? [];
  const available = report?.kinds.some(({ state }) => state === "available");
  const noAPI =
    report?.kinds.length === kinds.length &&
    report.kinds.every(({ state }) => state === "missing");
  return (
    <>
      <PageActions>
        <Refresh busy={result.busy} refresh={() => refresh((n) => n + 1)} />
      </PageActions>
      <section
        className="panel delivery-panel"
        aria-label="Flux inventory"
        aria-busy={result.busy}
      >
        {!report && (
          <p className="empty" role={result.error ? "alert" : "status"}>
            {result.error || "Loading Flux resources…"}
          </p>
        )}
        {noAPI && (
          <p className="empty" role="status">
            No supported Flux APIs are served in this cluster.
          </p>
        )}
        {report && incomplete.length > 0 && !noAPI && (
          <details className="delivery-coverage">
            <summary>Incomplete Flux APIs ({incomplete.length})</summary>
            <ul>
              {incomplete.map(({ kind, state }) => (
                <li key={kind}>
                  <strong>{kind}</strong> {availability[state]}
                </li>
              ))}
            </ul>
          </details>
        )}
        {report?.coverage === "managed-namespaces" && (
          <p className="hint">Coverage is limited to managed namespaces.</p>
        )}
        {report && (request.kind || available || report.items.length > 0) && (
          <RowTable
            view={rows}
            rowKey={(row) => [row.namespace, row.kind, row.uid].join("/")}
            empty={
              incomplete.length
                ? "No resources in the available Flux results."
                : "No Flux resources in this scope."
            }
          />
        )}
      </section>
    </>
  );
}

function FluxReference({ reference }: { reference: DeliveryReference }) {
  const title = (
    <>
      {reference.kind}{" "}
      <span>
        {reference.namespace}/{reference.name}
      </span>
    </>
  );
  return kinds.some((k) => k === reference.kind) ? (
    <a href={deliveryLink(reference)}>{title}</a>
  ) : (
    <span>{title}</span>
  );
}

function Revision({
  label,
  value,
  basis,
}: {
  label: string;
  value?: string;
  basis?: string;
}) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>
        {value ? <code>{value}</code> : "Unknown"}
        {basis && <small>{basis}</small>}
      </dd>
    </div>
  );
}

function Reconciliation({ detail }: { detail: DeliveryDetail }) {
  const label = {
    none: "No active manual request",
    pending: "Pending controller acknowledgement",
    handled: "Handled by Flux",
    unknown: "Request status unknown",
  }[detail.requestState];
  return (
    <section
      className="panel delivery-panel"
      aria-labelledby="delivery-reconcile"
    >
      <h2 id="delivery-reconcile">Manual reconciliation</h2>
      <Pair name="Request status">
        <Status value={label} />
      </Pair>
      {detail.requestedAt && (
        <Pair name="Requested at">
          <time dateTime={detail.requestedAt}>{detail.requestedAt}</time>
        </Pair>
      )}
      {detail.handledAt && (
        <Pair name="Last handled at">
          <time dateTime={detail.handledAt}>{detail.handledAt}</time>
        </Pair>
      )}
      {detail.requestState === "handled" && (
        <p className="hint">
          Flux acknowledged the request. Check resource health and revisions for
          the outcome.
        </p>
      )}
      {detail.reconcileBlock && <p className="hint">{detail.reconcileBlock}</p>}
    </section>
  );
}

function HelmObservation({
  helm,
}: {
  helm: NonNullable<DeliveryDetail["helm"]>;
}) {
  const driftMode = {
    enabled: "Enabled",
    warn: "Warn",
    disabled: "Disabled",
    unknown: "Unknown",
  };
  const rows = useRows({
    name: "Helm history",
    rows: helm.history,
    initialSize: 10,
    columns: [
      { key: "version", label: "Revision", value: (row) => row.version },
      {
        key: "chart",
        label: "Chart version",
        value: (row) => row.chartVersion,
      },
      { key: "status", label: "Status", value: (row) => row.status },
      { key: "action", label: "Action", value: (row) => row.action },
      {
        key: "lastDeployed",
        label: "Last deployed",
        value: (row) => row.lastDeployed,
      },
    ],
  });
  const retries = (count?: number) =>
    count === undefined
      ? "Controller default"
      : count < 0
        ? "Unlimited"
        : count;
  const remediation = (enabled?: boolean) =>
    enabled === undefined
      ? "Controller default"
      : enabled
        ? "Enabled"
        : "Disabled";
  return (
    <>
      <section className="panel delivery-panel" aria-labelledby="delivery-helm">
        <h2 id="delivery-helm">Helm policy and failures</h2>
        <div className="delivery-grid">
          <div>
            <h3>Install</h3>
            <Pair name="Strategy">
              {helm.installStrategy || "Controller default"}
            </Pair>
            <Pair name="Failures">{helm.installFailures ?? "Unknown"}</Pair>
            <Pair name="Remediation retries">
              {retries(helm.installRetries)}
            </Pair>
            <Pair name="Remediate last failure">
              {remediation(helm.remediateLastInstall)}
            </Pair>
          </div>
          <div>
            <h3>Upgrade</h3>
            <Pair name="Strategy">
              {helm.upgradeStrategy || "Controller default"}
            </Pair>
            <Pair name="Failures">{helm.upgradeFailures ?? "Unknown"}</Pair>
            <Pair name="Remediation retries">
              {retries(helm.upgradeRetries)}
            </Pair>
            <Pair name="Remediation action">
              {helm.upgradeRemediation || "Controller default"}
            </Pair>
            <Pair name="Remediate last failure">
              {remediation(helm.remediateLastUpgrade)}
            </Pair>
          </div>
        </div>
        <Pair name="Reconciliation failures">{helm.failures ?? "Unknown"}</Pair>
        <Pair name="Configured drift detection">
          {helm.driftMode ? driftMode[helm.driftMode] : "Unknown"}
        </Pair>
        <p className="hint">
          This is the configured Helm drift policy. Inspect live drift
          separately.
        </p>
      </section>
      <section className="panel delivery-panel" aria-label="Helm history">
        <h2>Helm history</h2>
        {helm.historyTruncated && (
          <p role="status">Showing up to 20 controller-reported entries.</p>
        )}
        <RowTable
          view={rows}
          rowKey={(row) => String(row.version)}
          empty="No release entries reported by Flux."
        />
      </section>
    </>
  );
}

function Overview({ detail, canPropose }: { detail: DeliveryDetail; canPropose: boolean }) {
  const { item } = detail;
  const isDeployment =
    item.kind === "Kustomization" || item.kind === "HelmRelease";
  const workloadNamespace = detail.targetNamespace || item.namespace;
  const workloadQuery = new URLSearchParams({ namespace: workloadNamespace });
  return (
    <section
      className="panel delivery-panel"
      aria-labelledby="delivery-resource"
    >
      <header className="delivery-heading">
        <div>
          <h2 id="delivery-resource">{item.name}</h2>
          <p>
            {item.namespace} / {item.kind}
          </p>
        </div>
        <Status value={health[item.health]} />
      </header>
      {item.reason && <Pair name="Controller reason">{item.reason}</Pair>}
      {item.guidance && <p>{item.guidance}</p>}
      <Pair name="Generation">{item.generation}</Pair>
      <Pair name="Observed generation">
        {item.observedGeneration ?? "Unknown"}
      </Pair>
      {item.observedGeneration !== undefined &&
        item.observedGeneration !== item.generation && (
          <p className="hint">
            The controller reports a different observed generation. Use recent
            conditions and revisions with care.
          </p>
        )}
      <h3>Revisions</h3>
      <dl className="delivery-revisions">
        <Revision
          label="Desired"
          value={detail.desired}
          basis={detail.desiredBasis}
        />
        {isDeployment ? (
          <>
            <Revision
              label="Attempted"
              value={detail.attempted}
              basis="Last revision reported attempted by Flux"
            />
            <Revision
              label="Applied"
              value={detail.applied}
              basis={detail.appliedBasis}
            />
          </>
        ) : (
          <Revision
            label="Artifact"
            value={detail.artifact}
            basis="Last artifact revision reported by the source controller"
          />
        )}
      </dl>
      {isDeployment && (
        <p className="hint">
          Controller-reported revisions describe delivery. Check live drift to
          compare resources and configuration.
        </p>
      )}
      {(detail.source || detail.chart || detail.dependencies.length > 0) && (
        <>
          <h3>Sources and dependencies</h3>
          {detail.source && (
            <Pair name="Source">
              <FluxReference reference={detail.source} />
              {detail.sourceState && detail.sourceState !== "available" && (
                <small className="delivery-source-state">
                  {availability[detail.sourceState]}
                </small>
              )}
            </Pair>
          )}
          {detail.chart && (
            <Pair name="Generated chart">
              <FluxReference reference={detail.chart} />
            </Pair>
          )}
          {!!detail.dependencies.length && (
            <ul className="delivery-dependencies" aria-label="Dependencies">
              {detail.dependencies.map((dep, index) => (
                <li key={dep.namespace + dep.name + index}>
                  <FluxReference reference={dep} />
                </li>
              ))}
            </ul>
          )}
          {detail.dependenciesTruncated && (
            <p role="status">Showing up to 20 dependency references.</p>
          )}
        </>
      )}
      {isDeployment && detail.remote && (
        <p role="status">
          This resource deploys to a remote cluster. Inspect workloads, logs and
          drift at the destination. Manual reconciliation here is disabled.
        </p>
      )}
      {isDeployment && !detail.remote && (
        <nav className="delivery-related" aria-label="Related workspaces">
          <a href={driftLink(item)}>Inspect drift</a>
          {canPropose && item.kind === "Kustomization" && (
            <a href={"#/workloads?" + new URLSearchParams({ namespace: workloadNamespace, kind: "Deployment" })}>
              Select a Deployment for a Git proposal
            </a>
          )}
          <a href={"#/rollouts?" + workloadQuery}>Rollout recovery</a>
          <a href={"#/logs?" + workloadQuery}>Workload logs</a>
          <span className="hint">
            Workload views are scoped to {workloadNamespace}.
          </span>
        </nav>
      )}
    </section>
  );
}

function Detail({
  selection,
  revision,
  writable,
  canPropose,
}: Props & { selection: DeliveryReference }) {
  const [refreshes, refresh] = useState(0);
  const [review, setReview] = useState<DeliveryItem>();
  const [accepted, setAccepted] = useState("");
  const [unconfirmed, setUnconfirmed] = useState("");
  const uid = selection.uid
    ? "?" + new URLSearchParams({ uid: selection.uid })
    : "";
  const endpoint = deliveryEndpoint(selection);
  const result = useData<DeliveryDetail>(endpoint + uid, revision + refreshes);
  const detail = result.data;
  const unknown = unconfirmed && detail?.requestedAt !== unconfirmed && detail?.handledAt !== unconfirmed;
  const mayReview = writable && detail?.reconcileAllowed;
  const refreshDetail = () => refresh((n) => n + 1);

  return (
    <>
      <PageActions>
        <Refresh busy={result.busy} refresh={refreshDetail} />
        {mayReview && detail && (
          <button
            className="primary"
            disabled={result.busy}
            onClick={() => setReview(detail.item)}
          >
            Review reconcile
          </button>
        )}
      </PageActions>
      {unknown && (
        <p className="panel" role="alert">
          Reconcile outcome unknown for {unconfirmed}. Closing the review may
          leave the request running. Refresh and check Flux before retrying.
        </p>
      )}
      {accepted && (
        <p className="panel" role="status">
          Kubernetes accepted the reconcile request at{" "}
          <time dateTime={accepted}>{accepted}</time>. Refresh to check whether
          Flux handled it.
        </p>
      )}
      {!detail ? (
        <p className="panel empty" role={result.error ? "alert" : "status"}>
          {result.error || "Loading Flux resource…"}
        </p>
      ) : (
        <div className="delivery-detail" aria-busy={result.busy}>
          <Overview detail={detail} canPropose={canPropose} />
          <Reconciliation detail={unknown ? { ...detail, requestState: "unknown" } : detail} />
          {detail.helm && <HelmObservation helm={detail.helm} />}
          {review && writable && (
            <DeliveryReview
              item={review}
              endpoint={endpoint}
              close={(at) => {
                setReview(undefined);
                if (at) {
                  setUnconfirmed(at);
                  setAccepted("");
                  refreshDetail();
                }
              }}
              accepted={(at) => {
                setUnconfirmed("");
                setAccepted(at);
                setReview(undefined);
                refreshDetail();
              }}
            />
          )}
        </div>
      )}
    </>
  );
}

export function Delivery(props: Props) {
  const q = params();
  const namespace = q.get("scope");
  const kind = q.get("kind");
  const name = q.get("name");
  const uid = q.get("uid") ?? undefined;
  if (namespace && kind && name && kinds.some((k) => k === kind)) {
    return (
      <Detail
        key={[props.namespace, namespace, kind, name, uid].join("/")}
        {...props}
        selection={{ namespace, kind, name, uid }}
      />
    );
  }
  if (namespace || kind || name || uid) {
    return (
      <p className="panel" role="alert">
        Select a namespace, supported Flux kind and resource name.{" "}
        <a href={deliveryLink()}>All GitOps resources</a>
      </p>
    );
  }
  const filter = q.get("deliveryKind");
  if (
    q.getAll("deliveryKind").length > 1 ||
    (filter !== null && !kinds.some((k) => k === filter))
  ) {
    q.delete("deliveryKind");
    return (
      <p className="panel" role="alert">
        Select a supported Flux kind.{" "}
        <a href={"#/gitops" + (q.size ? "?" + q : "")}>All GitOps resources</a>
      </p>
    );
  }
  return <Inventory {...props} />;
}
