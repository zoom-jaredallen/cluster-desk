import { requestJSON } from "./json-request";
import { type ReactNode, useState } from "react";
import type {
  LBChange,
  LBReview,
  LBService,
  LBPort,
  LBTarget,
  LBTargets,
} from "./api/generated";
import { NamespaceField } from "./access";
import { validNamespace } from "./model";
import { Drawer, Warnings } from "./components";
import { useData } from "./use-data";

const fresh = (): LBPort => ({
  name: "http",
  protocol: "TCP",
  port: 80,
  target: "80",
});
export function ServiceEditor({
  namespace,
  initial,
  remove,
  selection,
  publishing,
  web,
  policyNotice,
  close,
  done,
}: {
  namespace: string;
  initial?: LBService;
  remove: boolean;
  selection: string;
  publishing?: {
    target: LBTarget;
    name: string;
    exposure: string;
    port?: LBPort;
  };
  web?: {
    applicationId: string;
    serviceUID: string;
    workload: LBTarget;
    type: "NodePort" | "LoadBalancer";
    port: number;
    target: number;
    name: string;
  };
  policyNotice?: ReactNode;
  close: () => void;
  done: (ns: string, name: string, exposure?: string) => void;
}) {
  const [ns, setNS] = useState(namespace),
    [name, setName] = useState(
      initial?.name || publishing?.name ||
        (web ? web.name.slice(0, 55).replace(/-+$/, "") + "-access" : ""),
    ),
    [key, select] = useState(selection),
    [type, setType] = useState(initial?.type || web?.type || publishing?.exposure || "ClusterIP"),
    [ports, setPorts] = useState(
      initial?.ports || [
        publishing?.port ?? (web
          ? { ...fresh(), port: web.port, target: String(web.target) }
          : fresh()),
      ],
    ),
    [traffic, setTraffic] = useState(initial?.traffic || "Cluster"),
    [affinity, setAffinity] = useState(initial?.affinity || "None"),
    [note, setNote] = useState(initial?.note || ""),
    [labels, setLabels] = useState(
      Object.entries(initial?.labels || {})
        .map(([k, v]) => k.split("/")[1] + "=" + v)
        .join("\n"),
    );
  const [review, setReview] = useState<{ body: LBChange; result: LBReview }>(),
    [typed, confirm] = useState(""),
    [error, fail] = useState(""),
    [busy, wait] = useState(false);
  const root = "/api/v1/namespaces/" + encodeURIComponent(ns);
  const [targetRevision, refreshTargets] = useState(0);
  const targets = useData<LBTargets>(
    !initial && !web && !publishing && ns && validNamespace(ns)
      ? root + "/load-balancer-targets"
      : "",
    targetRevision,
    String(targetRevision),
  );
  const target = publishing?.target ?? web?.workload ?? targets.data?.items.find(
    (t) => t.kind + "/" + t.name === key,
  );
  const action = remove ? "withdrawal" : initial ? "changes" : "publication";
  function edit(i: number, patch: Partial<LBPort>) {
    setPorts(ports.map((p, j) => (i === j ? { ...p, ...patch } : p)));
  }
  async function submit() {
    wait(true);
    fail("");
    try {
      const tags: Record<string, string> = {};
      for (const line of labels.split("\n").filter(Boolean)) {
        const [k, v, ...rest] = line.split("=");
        if (
          !k ||
          v === undefined ||
          rest.length ||
          "user.clusterdesk.local/" + k in tags
        )
          throw Error("Enter one distinct key=value per line.");
        tags["user.clusterdesk.local/" + k] = v;
      }
      const body: LBChange = review
        ? {
            ...review.body,
            confirmName: typed,
            token: review.result.token,
            expires: review.result.expires,
          }
        : {
            name,
            uid: initial?.uid,
            version: initial?.version,
            ...(!remove
              ? {
                  target,
                  applicationId: web?.applicationId,
                  serviceUID: web?.serviceUID,
                  type,
                  ports,
                  traffic: type === "ClusterIP" ? "" : traffic,
                  affinity,
                  labels: tags,
                  note,
                }
              : {}),
          };
      const result = await requestJSON<LBReview>(
        root + "/load-balancers" + (initial ? "/" + encodeURIComponent(name) : ""),
        {
          method: remove ? "DELETE" : initial ? "PATCH" : "POST",
          body,
          failure: (status, message) => {
            if (status === 409 && !initial && !web && !publishing) {
              select("");
              refreshTargets((revision) => revision + 1);
              setReview(undefined);
              confirm("");
            }
            return Error(message || "Service request failed");
          },
        },
      );
      if (review) done(ns, remove ? "" : name, review.body.type);
      else setReview({ body, result });
    } catch (e) {
      fail(e instanceof Error ? e.message : "Service request failed");
    } finally {
      wait(false);
    }
  }
  return (
    <Drawer
      title={
        review
          ? "Review " + action
          : remove
            ? "Withdraw service"
            : initial
              ? "Edit service"
              : "Publish service"
      }
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => {
              if (review) {
                fail("");
                setReview(undefined);
                confirm("");
                fail("");
              } else close();
            }}
          >
            {review ? "Back" : "Cancel"}
          </button>
          <button
            className="primary"
            disabled={
              busy ||
              !name ||
              !ns ||
              (review
                ? typed !== name || !!error
                : !initial && (!target || !!target.reason))
            }
            onClick={submit}
          >
            {review ? "Apply " : "Review "}
            {action}
          </button>
        </>
      }
    >
      <fieldset className="lb-form lb-editor" disabled={busy}>
        {policyNotice}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {review ? (
          <>
            <strong>
              {ns} / {name}
            </strong>
            <Warnings
              items={review.result.warnings}
              summary={
                web
                  ? "May expose this app outside the cluster"
                  : "Review network changes"
              }
            />
            {review.result.previous && (
              <>
                <h3>Current routing</h3>
                <pre>{review.result.previous}</pre>
              </>
            )}
            {review.result.manifest && (
              <>
                <h3>Proposed routing</h3>
                <pre>{review.result.manifest}</pre>
              </>
            )}
            <small>
              Server dry run passed. Preview expires at{" "}
              {new Date(review.result.expires * 1000).toLocaleTimeString()}.
              Automatic allocations are assigned when applied.
            </small>
            <label>
              Confirm Service name
              <input
                value={typed}
                onChange={(e) => confirm(e.target.value)}
                autoComplete="off"
              />
            </label>
          </>
        ) : remove ? (
          <p>
            Withdraw{" "}
            <strong>
              {ns}/{name}
            </strong>{" "}
            and release its addresses. Existing connections may close. The
            backend workloads will keep running.
          </p>
        ) : (
          <>
            {!initial ? (
              <>
                {web || publishing ? (
                  <strong>
                    {ns} / {selection.replace("/", " · ")}
                  </strong>
                ) : (
                  <NamespaceField
                    value={ns}
                    onChange={(v) => {
                      setNS(v);
                      select("");
                    }}
                  />
                )}
                <label>
                  Service name
                  <input
                    placeholder="web"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                </label>
                {!web && !publishing && (
                  <label>
                    Backend target
                    <select
                      value={key}
                      disabled={targets.busy}
                      onChange={(e) => select(e.target.value)}
                    >
                      <option value="">Choose a backend</option>
                      {targets.data?.items.map((t) => (
                        <option
                          key={t.kind + t.name}
                          value={t.kind + "/" + t.name}
                          disabled={!!t.reason}
                        >
                          {t.kind === "VirtualMachinePool"
                            ? "VM pool"
                            : t.kind === "VirtualMachine"
                              ? "VM"
                              : t.kind}{" "}
                          · {t.name}
                          {t.reason ? " · " + t.reason : ""}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {web && (
                  <small>Creates a separate Service. {web.name} stays private.</small>
                )}
                {targets.busy && <p role="status">Loading targets…</p>}
                {targets.error && <p role="alert">{targets.error}</p>}
                <Warnings items={targets.data?.warnings || []} />
                {!web && target && <small>{target.reason || target.summary}</small>}
                {targets.data?.items.length === 0 &&
                  targets.data.warnings.length === 0 && (
                    <p>No supported backend targets in this namespace.</p>
                  )}
              </>
            ) : (
              <strong>
                {ns} / {name}
              </strong>
            )}
            <label>
              Exposure
              <select
                disabled={!!web}
                value={type}
                onChange={(e) => setType(e.target.value)}
              >
                <option value="ClusterIP">Internal · ClusterIP</option>
                <option value="NodePort">Node port · NodePort</option>
                <option value="LoadBalancer">
                  External address · LoadBalancer
                </option>
              </select>
            </label>
            <small>
              {type === "ClusterIP"
                ? "Available through cluster networking."
                : type === "NodePort"
                  ? "Kubernetes assigns a port on eligible node addresses."
                  : web
                    ? "Choose a free Service port for K3s ServiceLB. The app’s target port stays fixed."
                    : "The installed controller assigns addresses. K3s ServiceLB needs available host ports. Allocation can remain pending."}
            </small>
            {ports.map((p, i) => (
              <fieldset key={i}>
                <legend>Port {i + 1}</legend>
                <div className="lb-ports">
                  <label>
                    Name
                    <input
                      disabled={!!web}
                      value={p.name}
                      onChange={(e) => edit(i, { name: e.target.value })}
                    />
                  </label>
                  <label>
                    Protocol
                    <select
                      disabled={!!web}
                      value={p.protocol}
                      onChange={(e) => edit(i, { protocol: e.target.value })}
                    >
                      <option>TCP</option>
                      <option>UDP</option>
                    </select>
                  </label>
                  <label>
                    Service port
                    <input
                      type="number"
                      min={1}
                      max={65535}
                      disabled={!!web && type !== "LoadBalancer"}
                      value={p.port || ""}
                      onChange={(e) =>
                        edit(i, { port: Number(e.target.value) })
                      }
                    />
                  </label>
                  <label>
                    Target port
                    <input
                      type="number"
                      min={1}
                      max={65535}
                      disabled={!!web}
                      value={p.target}
                      onChange={(e) => edit(i, { target: e.target.value })}
                    />
                  </label>
                </div>
                {ports.length > 1 && (
                  <button
                    onClick={() => setPorts(ports.filter((_, j) => j !== i))}
                  >
                    Remove port
                  </button>
                )}
              </fieldset>
            ))}
            <button
              disabled={!!web || ports.length >= 64}
              onClick={() =>
                setPorts([
                  ...ports,
                  { ...fresh(), name: "", port: 0, target: "" },
                ])
              }
            >
              Add port
            </button>
            <label>
              Session affinity
              <select
                value={affinity}
                onChange={(e) => setAffinity(e.target.value)}
              >
                <option>None</option>
                <option>ClientIP</option>
              </select>
            </label>
            {type !== "ClusterIP" && (
              <label>
                External traffic policy
                <select
                  value={traffic}
                  onChange={(e) => setTraffic(e.target.value)}
                >
                  <option>Cluster</option>
                  <option>Local</option>
                </select>
              </label>
            )}
            <details>
              <summary>Labels and notes</summary>
              <label>
                Labels under user.clusterdesk.local
                <textarea
                  placeholder="team=platform"
                  value={labels}
                  onChange={(e) => setLabels(e.target.value)}
                />
              </label>
              <label>
                Service note
                <input
                  maxLength={240}
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                />
              </label>
            </details>
          </>
        )}
      </fieldset>
    </Drawer>
  );
}
