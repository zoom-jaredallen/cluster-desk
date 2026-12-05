import { useState, type ReactNode } from "react";
import { RefreshCw } from "lucide-react";
import { Badge, Pair, Status } from "./components";
import { displayCapacity } from "./model";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import type {
  PoolPlacement,
  PoolPlacementMember,
  PoolPlacementNode,
} from "./api/generated";
import "./pool-placement.css";

const sourceUnavailable = {
  denied: "access denied",
  missing: "API unavailable",
  unavailable: "could not be read",
  partial: "partial results",
} as const;

const readiness = {
  ready: "Ready",
  "not-ready": "Not ready",
  unknown: "Unknown",
} as const;

const nodeState = {
  excluded: "Excluded",
  unknown: "Unknown",
  "no-observed-blocker": "No observed blocker",
} as const;

const resourceLabels: Record<string, string> = {
  cpu: "CPU",
  memory: "Memory",
  pods: "Pod slots",
  "ephemeral-storage": "Ephemeral storage",
};

function resourceQuantity(name: string, raw: string) {
  if (name === "cpu") return raw.endsWith("m") ? raw : raw + " cores";
  if (
    name === "memory" ||
    name === "ephemeral-storage" ||
    name.startsWith("hugepages-")
  ) {
    return displayCapacity(raw);
  }
  return raw;
}

export default function PoolPlacementPanel({
  path,
  namespace,
  poolName,
  uid,
  fallback,
  close,
}: {
  path: string;
  namespace: string;
  poolName: string;
  uid: string;
  fallback: ReactNode;
  close: () => void;
}) {
  const [revision, refresh] = useState(0);
  const observation = useData<PoolPlacement>(
    path + "/placement?" + new URLSearchParams({ uid }),
    revision,
  );
  const data = observation.data;
  const valid =
    data?.uid === uid && data.name === poolName && data.namespace === namespace;
  const error =
    observation.status === 409 || (data && !valid)
      ? "The selected pool changed. Return to All pools to select it again."
      : observation.status === 403 || observation.status === 401
        ? "Placement access is denied for this pool."
        : observation.status === 404
          ? "The selected pool or pool API is unavailable. Refresh the pool list."
          : "Placement could not be read. Refresh placement to try again.";
  return (
    <section
      id="pool-placement"
      className="pool-placement"
      aria-label="Pool placement"
    >
      <div className="pool-placement-heading">
        <h3>Placement</h3>
        <button
          type="button"
          onClick={() => refresh((n) => n + 1)}
          aria-label="Refresh placement"
          title="Refresh placement"
        >
          <RefreshCw size={15} aria-hidden />
        </button>
      </div>
      {observation.busy && (
        <p role="status">
          {data ? "Refreshing placement…" : "Checking placement…"}
        </p>
      )}
      {valid ? (
        <PlacementReport data={data} close={close} />
      ) : (
        <>
          {(observation.error || data) && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          {fallback}
        </>
      )}
    </section>
  );
}

function PlacementReport({
  data,
  close,
}: {
  data: PoolPlacement;
  close: () => void;
}) {
  const coverage = [
    ["Member VMs", data.memberState],
    ["Member instances", data.instanceState],
    ["Launcher Pods", data.launcherState],
    ["Nodes", data.nodeState],
    ["Bound Pod requests", data.usageState],
  ] as const;
  const incomplete = coverage.filter(
    ([, state]) => state !== "available" && state !== "not-needed",
  );
  const completeMembers =
    data.memberState === "available" &&
    (data.instanceState === "available" || data.members.length === 0);
  const sampled = new Date(data.observedAt);
  return (
    <>
      {Number.isFinite(sampled.getTime()) && (
        <p className="hint">
          Observed{" "}
          <time dateTime={data.observedAt}>{sampled.toLocaleString()}</time>
        </p>
      )}
      {data.issues.length > 0 && (
        <ul className="pool-placement-issues">
          {data.issues.map((issue) => (
            <li key={issue}>{issue}</li>
          ))}
        </ul>
      )}
      {incomplete.length > 0 && (
        <div className="notice">
          {incomplete.map(
            ([label, state]) =>
              state in sourceUnavailable && (
                <div key={label}>
                  {label}:{" "}
                  {sourceUnavailable[state as keyof typeof sourceUnavailable]}.
                </div>
              ),
          )}
          {data.usageState !== "available" && (
            <div>
              Node headroom is unknown without a complete request inventory.
            </div>
          )}
        </div>
      )}
      <Members
        rows={data.members}
        namespace={data.namespace}
        complete={data.memberState === "available"}
        close={close}
      />
      <h3>Node headroom</h3>
      <p>
        Headroom subtracts bound Pod requests from allocatable capacity.
        KubeVirt and Kubernetes evaluate the final launcher Pod when it starts.
      </p>
      <details className="pool-placement-template">
        <summary>Pool template and limits of the estimate</summary>
        <Pair name="Architecture">
          <Badge value={data.template.architecture ?? ""} />
        </Pair>
        {data.template.vcpus != null && (
          <Pair name="vCPUs">{data.template.vcpus}</Pair>
        )}
        {data.template.guestMemory && (
          <Pair name="Guest memory">
            {displayCapacity(data.template.guestMemory)}
          </Pair>
        )}
        {data.template.requests.length > 0 && (
          <Pair name="CPU placement">
            {data.template.dedicatedCPU
              ? "Dedicated · CPU Manager required"
              : "Shared by template"}
          </Pair>
        )}
        {data.template.requests.length > 0 && (
          <dl>
            {data.template.requests.map(({ name, quantity, source }) => (
              <div key={name}>
                <dt>
                  {resourceLabels[name] ?? name}
                  {source === "template" ? " request" : " minimum"}
                </dt>
                <dd>{resourceQuantity(name, quantity)}</dd>
              </div>
            ))}
          </dl>
        )}
        <ul>
          {data.template.unknowns.map((unknown) => (
            <li key={unknown}>{unknown}</li>
          ))}
        </ul>
      </details>
      <Nodes
        rows={data.nodes}
        complete={data.nodeState === "available"}
        distributionKnown={completeMembers}
      />
    </>
  );
}

function Members({
  rows,
  namespace,
  complete,
  close,
}: {
  rows: PoolPlacementMember[];
  namespace: string;
  complete: boolean;
  close: () => void;
}) {
  const view = useRows({
    name: "Pool members",
    rows,
    initialSize: 10,
    columns: [
      {
        key: "guest",
        label: "Guest",
        value: (row) => row.name,
        render: (row) => (
          <>
            <a
              href={
                "#/vms?" +
                new URLSearchParams({ namespace, vm: row.name, uid: row.uid })
              }
              onClick={close}
            >
              {row.name}
            </a>
            {row.issues.map((issue) => (
              <small className="pool-placement-signal" key={issue}>
                {issue}
              </small>
            ))}
          </>
        ),
      },
      {
        key: "readiness",
        label: "Readiness",
        value: (row) => readiness[row.readiness],
        render: (row) => (
          <>
            <Status value={readiness[row.readiness]} />
            <small className="pool-placement-signal">{row.phase}</small>
          </>
        ),
      },
      {
        key: "host",
        label: "Host",
        value: (row) =>
          row.node ?? (row.instanceUID ? "Unassigned" : "Unknown"),
      },
    ],
  });
  return (
    <>
      <h3>Member readiness</h3>
      <RowTable
        view={view}
        rowKey={(row) => row.uid}
        empty={
          complete
            ? "No owned VMs observed."
            : "Member list could not be established."
        }
      />
    </>
  );
}

function Nodes({
  rows,
  complete,
  distributionKnown,
}: {
  rows: PoolPlacementNode[];
  complete: boolean;
  distributionKnown: boolean;
}) {
  const view = useRows({
    name: "Pool nodes",
    rows,
    initialSize: 10,
    columns: [
      {
        key: "host",
        label: "Host",
        value: (row) => row.name,
        render: (row) => (
          <>
            <strong>{row.name}</strong>
            <small className="pool-placement-signal">
              {row.architecture?.toUpperCase() || "Unknown architecture"}
            </small>
            <small className="pool-placement-signal">
              {distributionKnown || row.members > 0
                ? row.ready + " ready / " + row.members + " assigned"
                : "Guest counts unknown"}
              {!distributionKnown && row.members > 0 && " observed"}
            </small>
          </>
        ),
      },
      {
        key: "placement",
        label: "Placement",
        value: (row) => nodeState[row.state],
        render: (row) => (
          <>
            <Status value={nodeState[row.state]} />
            {row.issues.length > 0 && (
              <ul className="pool-placement-issues">
                {row.issues.map((issue) => (
                  <li key={issue}>{issue}</li>
                ))}
              </ul>
            )}
            {row.resources.length > 0 && (
              <details className="pool-placement-resources">
                <summary aria-label={"Resource headroom for " + row.name}>
                  Resource headroom
                </summary>
                <dl>
                  {row.resources.map(({ name, headroom, allocatable }) => (
                    <div key={name}>
                      <dt>{resourceLabels[name] ?? name}</dt>
                      <dd>
                        {headroom == null
                          ? "Unknown"
                          : resourceQuantity(name, headroom)}{" "}
                        / {resourceQuantity(name, allocatable)}
                      </dd>
                    </div>
                  ))}
                </dl>
                <small>Headroom / allocatable</small>
              </details>
            )}
          </>
        ),
      },
    ],
  });
  return (
    <RowTable
      view={view}
      rowKey={(row) => row.uid}
      empty={
        complete ? "No nodes observed." : "Node list could not be established."
      }
    />
  );
}
