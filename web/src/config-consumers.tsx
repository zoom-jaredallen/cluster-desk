import { useState } from "react";
import { Box, FileText, KeyRound, Network, RefreshCw } from "lucide-react";
import type {
  TimelineReference,
  ConfigMapRevisionReport,
  ConfigConsumer,
  ConfigConsumerReport,
  ConfigReference,
  ConfigRollout,
  ConfigRolloutReviewRequest,
} from "./api/generated";
import { Drawer } from "./components";
import { requestJSON } from "./json-request";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";
import "./application-intelligence.css";

type Props = {
  namespace: string;
  name: string;
  uid: string;
  kind: "Deployment" | "Secret" | "ConfigMap";
  focus?: TimelineReference;
  writable: boolean;
  compact?: boolean;
  onExpand?: () => void;
  network?: () => void;
};
const states = {
  restart: "Review restart",
  updated: "Restart verified",
  manual: "Manual action",
  refresh: "Check reload",
  unknown: "Unverified",
};
function futureState(row: ConfigConsumer) {
  if (row.kind === "CronJob") return "Future Jobs";
  if (row.replicas === 0) return "Future replicas";
  if (row.uses.length && row.uses.every(use => use.source === "imagePull")) return "Future image pulls";
  return "Future Pods";
}
const effects = {
  restart: "Replace Pods",
  manual: "Check manually",
  refresh: "Check application reload",
};
const key = (ref: ConfigReference) => ref.kind + "/" + ref.name;

export function Consumers({ namespace, name, uid, kind, compact, onExpand, network, writable, focus }: Props) {
  const [choice, choose] = useState("");
  const [rev, refresh] = useState(0);
  const root = "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/operations/";
  const url = root + "config-consumers?";
  const discovery = useData<ConfigConsumerReport>(
    kind === "Deployment" ? url + new URLSearchParams({ kind, name, uid }) : "",
    rev,
    undefined,
    15000,
  );
  const refs = discovery.error ? [] : discovery.data?.references || [];
  const linked = focus && ["ConfigMap", "Secret"].includes(focus.kind);
  const selected = choice
    ? refs.find((r) => key(r) === choice)
    : linked
      ? refs.find((r) => r.uid === focus.uid && r.kind === focus.kind)
      : refs[0];
  const query =
    kind !== "Deployment"
      ? { kind, name, uid }
      : selected
        ? { kind: selected.kind, name: selected.name, uid: selected.uid || "" }
        : undefined;
  const detail = useData<ConfigConsumerReport>(
    query ? url + new URLSearchParams(query) : "",
    rev,
    undefined,
    15000,
  );
  const data = detail.data,
    ref = data?.reference;
  const busy = discovery.busy || detail.busy;
  const error = discovery.error || detail.error;
  const valid =
    ref && query && ref.kind === query.kind && ref.name === query.name && (!query.uid || query.uid === ref.uid);
  return (
    <section className="panel deployment-panel ai-consumers">
      <div className="deployment-line">
        <h2>{compact ? "Restart progress" : "Configuration impact"}</h2>
        {onExpand && compact ? (
          <button className="deployment-link" onClick={onExpand}>
            All consumers
          </button>
        ) : (
          <IconButton
            name="Refresh consumers"
            icon={<RefreshCw />}
            disabled={busy}
            onClick={() => refresh((n) => n + 1)}
          />
        )}
      </div>
      {(refs.length > 1 || (refs.length > 0 && !selected)) && (
        <select
          aria-label="Configuration reference"
          value={selected ? key(selected) : ""}
          onChange={(e) => choose(e.target.value)}
        >
          {!selected && <option value="">Choose a current reference</option>}
          {refs.map((r) => (
            <option key={key(r)} value={key(r)}>
              {r.kind} · {r.name} · {r.state}
            </option>
          ))}
        </select>
      )}
      {busy && <p role="status">Checking references…</p>}
      {error && <p role="alert">{error}</p>}
      {!busy && !error && !query && (
        <p>
          {linked || choice
            ? "The referenced object changed or is no longer in this template."
            : "No configuration references found in this Deployment template."}
        </p>
      )}
      {discovery.data?.warnings.map((w, i) => (
        <p key={i}>{w}</p>
      ))}
      {!busy &&
        !error &&
        data &&
        (!valid ? (
          <p role="alert">Configuration identity changed. Refresh consumers.</p>
        ) : (
          <>
            <div className="deployment-line ai-reference">
              <strong>
                {ref.kind === "Secret" ? <KeyRound size={16} /> : <FileText size={16} />}
                {ref.name}
              </strong>
              <span>
                {ref.kind} · {ref.resourceVersion ? "v" + ref.resourceVersion : ref.state}
              </span>
            </div>
            {ref.changedAt && <small>Changed in Cluster Desk · {new Date(ref.changedAt).toLocaleString()}</small>}
            {!ref.changedAt && !compact && (
              <small>Last edit time unknown. Pod start times alone cannot prove which revision was loaded.</small>
            )}
            {ref.owner?.startsWith("ExternalSecret/") ? (
              <p>
                Managed by{" "}
                <a
                  href={
                    "#/custom-resources?" +
                    new URLSearchParams({
                      namespace,
                      crScope: namespace,
                      crType: "externalsecrets.external-secrets.io",
                      crVersion: ref.ownerVersion || "v1",
                      crUID: ref.ownerUID || "",
                      crName: ref.owner.split("/")[1],
                    })
                  }
                >
                  {ref.owner}
                </a>
              </p>
            ) : ref.owner === "External" ? (
              <p>Externally managed. Review changes through the owner.</p>
            ) : null}
            {!compact && ref.kind === "ConfigMap" && ref.uid && (
              <History root={root} name={ref.name} uid={ref.uid} />
            )}
            {data.coverage === "partial" && (
              <p className="deployment-warning">Partial visibility. Other workloads may use this configuration.</p>
            )}
            {data.warnings.map((w, i) => (
              <p key={i}>{w}</p>
            ))}
            {!data.consumers.length && (
              <p>
                {data.coverage === "complete" && ref.state === "present"
                  ? "Possibly unused. No references found in the scanned workloads."
                  : "No visible consumers. Usage is unknown."}
              </p>
            )}
            <Restart
              key={key(ref) + "/" + ref.uid + "/" + ref.resourceVersion}
              {...{ root, refData: ref, data, compact, network, writable, uid }}
            />
          </>
        ))}
    </section>
  );
}
function Restart({
  root,
  refData: ref,
  data,
  compact,
  network,
  writable,
  uid,
}: {
  root: string;
  refData: ConfigReference;
  data: ConfigConsumerReport;
  compact?: boolean;
  network?: () => void;
  writable: boolean;
  uid: string;
}) {
  const [selected, select] = useState<string[]>([]);
  const [record, set] = useState<ConfigRollout>();
  const [confirmation, type] = useState("");
  const [error, fail] = useState("");
  const [pending, wait] = useState(false);
  const [lookup, find] = useState("");
  const [unknown, lost] = useState(false);
  const [reviewId, token] = useState("");
  const canRestart = (row: ConfigConsumer) =>
    writable && ref.state === "present" && row.eligible && row.kind === "Deployment";
  const eligible = data.consumers.filter(canRestart);
  const targets = eligible
    .filter((c) => selected.includes(c.uid))
    .map(({ name, uid, resourceVersion }) => ({ name, uid, resourceVersion }));
  const rows = compact
    ? [...data.consumers].sort((a, b) => Number(b.uid === uid) - Number(a.uid === uid)).slice(0, 3)
    : data.consumers;
  const reviewing = record?.state === "review" && !!reviewId;
  const historical = record && record.reference.resourceVersion !== ref.resourceVersion;
  const unresolved = unknown || record?.steps.some((step) => step.state === "unknown");
  const blocked = record?.steps.some((step) => step.state === "blocked");
  const remaining =
    record?.steps.flatMap((step) =>
      step.state === "pending"
        ? eligible
            .filter((c) => c.uid === step.target.uid && c.name === step.target.name && c.resourceVersion === step.target.resourceVersion)
            .map(({ name, uid, resourceVersion }) => ({ name, uid, resourceVersion }))
        : [],
    ) || [];
  async function exchange(action: "review" | "apply" | "read", selection = targets) {
    if (pending) return;
    wait(true);
    fail("");
    try {
      const body =
        action === "review"
          ? ({
              reference: ref,
              targets: selection,
              requestId: crypto.randomUUID().replaceAll("-", ""),
            } satisfies ConfigRolloutReviewRequest)
          : action === "apply"
            ? { reviewId, requestId: record!.requestId, confirm: confirmation }
            : undefined;
      const requestId = body?.requestId || record?.requestId || lookup;
      if (action === "review" && !record) find(requestId);
      const response = await requestJSON<ConfigRollout>(
        root + "config-rollouts/" + (action === "read" ? encodeURIComponent(requestId) : action),
        {
          method: body ? "POST" : "GET",
          body,
          failure: (_status, message) => new Error(message || "Could not verify the restart. Check the receipt."),
        },
      );
      if (
        !ref.uid || !ref.resourceVersion || ref.state !== "present" ||
        response.reference.uid !== ref.uid ||
        response.reference.name !== ref.name ||
        response.reference.kind !== ref.kind ||
        !response.reference.resourceVersion ||
        (action !== "read" && response.reference.resourceVersion !== ref.resourceVersion) ||
        response.requestId !== requestId
      )
        throw new Error("Receipt is for a different request or configuration revision.");
      if (action === "review") {
        token(response.reviewId || "");
        type("");
        find(response.requestId);
      } else if (action === "read" && !record) {
        token("");
        type("");
      }
      set(response);
      lost(false);
    } catch (e) {
      if (action === "apply") lost(true);
      fail(e instanceof Error ? e.message : "Restart status unknown. Read the receipt before retrying.");
    } finally {
      wait(false);
    }
  }
  return (
    <>
      {rows.map((row) => (
        <div className="ai-consumer" key={row.uid}>
          <div className="deployment-line">
            {canRestart(row) && !record ? (
              <label>
                <input
                  type="checkbox"
                  aria-label={"Restart " + row.name}
                  checked={selected.includes(row.uid)}
                  disabled={pending}
                  onChange={(e) =>
                    select(e.target.checked ? [...selected, row.uid] : selected.filter((v) => v !== row.uid))
                  }
                />
                {row.name}
              </label>
            ) : (
              <strong>{row.name}</strong>
            )}
            <b className={row.state === "updated" ? "ai-ok" : row.state === "restart" ? "ai-attention" : ""}>
              {row.state === "future" ? futureState(row) : states[row.state]}
            </b>
          </div>
          <small className="ai-pods">
            {row.replicas != null && (
              <>
                {Array.from({ length: Math.min(row.replicas, 6) }, (_, i) => (
                  <Box
                    key={i}
                    aria-hidden
                    size={17}
                    className={row.readyReplicas == null ? "" : i < row.readyReplicas ? "ai-ok" : "ai-attention"}
                  />
                ))}
                {row.readyReplicas ?? "Unknown"} of {row.replicas} ready ·{" "}
              </>
            )}
            {row.kind}
          </small>
          {row.startedAt && <small>Latest Pod start · {new Date(row.startedAt).toLocaleString()}</small>}
          {!compact &&
            row.uses.map((use, i) => (
              <small key={i}>
                {[use.container, use.source, use.optional ? "Optional" : "Required",
                  use.effect === "future"
                    ? use.source === "imagePull" ? "Future image pulls" : futureState(row)
                    : effects[use.effect]]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            ))}
          {row.reason && <small>{row.reason}</small>}
        </div>
      ))}
      {compact && rows.length < data.consumers.length && (
        <small>{data.consumers.length - rows.length} more consumers in Configuration</small>
      )}
      {network && (
        <button className="deployment-link" onClick={network}>
          <Network size={15} />
          Inspect request path
        </button>
      )}
      {eligible.length > 0 && !record && (
        <div className="ai-footer">
          <span>
            {targets.length} selected{targets.length > 8 && " · Select up to eight"}
          </span>
          <button
            className="primary"
            disabled={pending || !targets.length || targets.length > 8}
            onClick={() => void exchange("review")}
          >
            Review restart
          </button>
        </div>
      )}
      {!compact && !record && writable && (
        <details>
          <summary>Find a restart receipt</summary>
          <label>
            Request ID
            <input value={lookup} onChange={(e) => find(e.target.value.trim())} />
          </label>
          <button disabled={pending || !/^[a-f0-9]{32}$/.test(lookup)} onClick={() => void exchange("read")}>
            Read receipt
          </button>
        </details>
      )}
      {record && reviewing && !unknown && (
        <Drawer title="Review rolling restart" dismissible={!pending} onClose={() => set(undefined)}>
          <p>
            {ref.kind} {ref.name} · revision {ref.resourceVersion}
          </p>
          <p>Kubernetes will replace Pods in these Deployments. Capacity may drop during the rollout.</p>
          <ul>
            {record.steps.map((s) => (
              <li key={s.target.uid}>
                {s.target.name} · {s.state} {s.message}
              </li>
            ))}
          </ul>
          <p>
            Request ID <code>{record.requestId}</code>
          </p>
          <label>
            Type <strong>{record.confirm}</strong> to confirm the {record.steps.length === 1 ? "Deployment" : "namespace"}
            <input value={confirmation} onChange={(e) => type(e.target.value)} />
          </label>
          <div className="work-buttons">
            <button disabled={pending} onClick={() => set(undefined)}>
              Cancel restart
            </button>
            <button
              className="primary"
              disabled={pending || !reviewId || !record.confirm || confirmation !== record.confirm}
              onClick={() => void exchange("apply")}
            >
              Restart selected
            </button>
          </div>
        </Drawer>
      )}
      {record && (!reviewing || unknown) && (
        <section className="ai-receipt">
          <h3>
            {unknown
              ? "Outcome unknown"
              : record.state === "verified"
                ? "All selected restarts verified"
                : "Restart · " + record.state}
          </h3>
          <small>
            Request ID · <code>{record.requestId}</code>
          </small>
          {historical && (
            <p>Read-only receipt for revision {record.reference.resourceVersion}. The current revision {ref.resourceVersion} requires a new review.</p>
          )}
          {!historical && unresolved && <p>Read the receipt to resolve uncertain restart outcomes before continuing.</p>}
          {record.steps.map((s) => (
            <p key={s.target.uid}>
              {s.target.name} · {s.state} {s.message}
            </p>
          ))}
          <div className="work-buttons">
            <button disabled={pending} onClick={() => void exchange("read")}>
              Read receipt
            </button>
            {record.state === "partial" &&
              !historical &&
              !unresolved &&
              remaining.length > 0 &&
              (!blocked && reviewId && confirmation ? (
                <button disabled={pending} onClick={() => void exchange("apply")}>
                  Retry remaining
                </button>
              ) : (
                <button disabled={pending} onClick={() => void exchange("review", remaining)}>
                  Review remaining
                </button>
              ))}
            {record.state === "partial" && !historical && !unresolved && remaining.length === 0 && (
              <p>Refresh consumers before reviewing changes to any unresolved Deployment.</p>
            )}
            <button
              disabled={pending}
              onClick={() => {
                set(undefined);
                select([]);
                lost(false);
                token("");
              }}
            >
              Close receipt
            </button>
          </div>
        </section>
      )}
      {error && (
        <p role="alert">
          {error}
          {lookup && !record && (
            <>
              {" "}
              · Request ID <code>{lookup}</code>
            </>
          )}
        </p>
      )}
    </>
  );
}

function History({ root, name, uid }: { root: string; name: string; uid: string }) {
  const [open, show] = useState(false);
  const result = useData<ConfigMapRevisionReport>(
    open ? root + "config-revisions?" + new URLSearchParams({ name, uid }) : "",
    0,
    undefined,
    15000,
  );
  return (
    <details onToggle={(e) => show(e.currentTarget.open)}>
      <summary>Compare retained ConfigMap changes</summary>
      {result.busy && <p>Reading revisions…</p>}
      {(result.error || result.data?.uid !== uid || !result.data?.revisions.length) && !result.busy && (
        <p>
          No verified history available. Retention requires an explicitly approved, non-sensitive ConfigMap and
          access to its history.
        </p>
      )}
      {!result.error &&
        result.data?.uid === uid &&
        result.data.revisions.map((r) => (
          <section key={r.after}>
            <h3>
              {r.before} → {r.after} · {new Date(r.at).toLocaleString()}
            </h3>
            {r.changes.map((change) => (
              <div key={change.key} className="ai-diff">
                <strong>{change.key}</strong>
                <small>Before</small>
                <pre>{change.before ?? "Absent"}</pre>
                <small>After</small>
                <pre>{change.after ?? "Absent"}</pre>
              </div>
            ))}
          </section>
        ))}
    </details>
  );
}
