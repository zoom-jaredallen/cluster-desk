import { requestJSON } from "./json-request";
import { useEffect, useRef, useState } from "react";
import type {
  DriftComparison,
  DriftInventory,
  DriftItem,
  DriftField,
} from "./api/generated";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { preferenceKey } from "./preference-key";
import "./drift.css";

const params = () => new URLSearchParams(location.hash.split("?")[1]);
function link(page: string, extra: Record<string, string> = {}) {
  const q = new URLSearchParams(extra),
    ns = params().get("namespace");
  if (ns) q.set("namespace", ns);
  return "#/" + page + (q.size ? "?" + q : "");
}
export function Drift({ revision }: { revision: number }) {
  const q = params(),
    scope = q.get("scope") || "",
    name = q.get("name") || "",
    uid = q.get("uid") || "";
  const inventory =
    !!name &&
    (!q.has("kind") || q.get("kind") === "Kustomization") &&
    !q.has("compare");
  return inventory ? (
    <Inventory
      key={[scope, name, uid, q.get("offset")].join("/")}
      scope={scope}
      name={name}
      uid={uid}
      revision={revision}
    />
  ) : (
    <Compare key={[scope, name, uid, q.get("kind")].join("/")} />
  );
}
function Inventory({
  scope,
  name,
  uid,
  revision,
}: {
  scope: string;
  name: string;
  uid: string;
  revision: number;
}) {
  const offset = params().get("offset") || "0";
  const result = useData<DriftInventory>(
    "/api/v1/drift/inventory?" +
      new URLSearchParams({ namespace: scope, name, uid, offset }),
    revision,
  );
  return (
    <div className="drift">
      <div className="drift-bar">
        <a href={link("gitops", { scope, name, uid, kind: "Kustomization" })}>
          Back to {scope} / {name}
        </a>
        <a href={link("drift")}>Compare a manifest</a>
      </div>
      {result.error ? (
        <p role="alert">{result.error}</p>
      ) : result.data ? (
        <InventoryTable
          key={preferenceKey("drift." + result.data.uid)}
          report={result.data}
          observedAt={result.busy || result.sampledRevision !== revision
            ? undefined
            : result.sampled?.getTime()}
        />
      ) : (
        <p role="status">Checking Flux inventory…</p>
      )}
    </div>
  );
}
type Memory = Record<
  string,
  { uid: string; fingerprint: string; time: number }
>;
const statuses: Record<string, string> = {
  owned: "Owner matches",
  "owner-changed": "Owner mismatch",
  missing: "Missing",
  terminating: "Terminating",
  denied: "Access denied",
  unsupported: "Not inspected",
  "out-of-scope": "Outside scope",
  unavailable: "Unavailable",
};
const id = (r: DriftItem) => [r.kind, r.namespace, r.name].join("/");
function inventoryLink(r: DriftInventory, offset: number) {
  return link("drift", {
    scope: r.namespace,
    name: r.name,
    uid: r.uid,
    offset: String(offset),
  });
}
function InventoryTable({ report: r, observedAt }: { report: DriftInventory; observedAt?: number }) {
  const key = preferenceKey("drift." + r.uid);
  const [saved, setSaved] = useState<Memory>(() => {
    try {
      return JSON.parse(sessionStorage.getItem(key) || "{}") || {};
    } catch {
      return {};
    }
  });
  const [notice, say] = useState("");
  function remember(clear: boolean) {
    const copy: Memory = clear ? {} : { ...saved };
    if (!clear) {
      if (observedAt === undefined) return;
      for (const row of r.items)
        if (row.uid && row.fingerprint)
          copy[id(row)] = {
            uid: row.uid,
            fingerprint: row.fingerprint,
            time: observedAt,
          };
    }
    try {
      if (clear) sessionStorage.removeItem(key);
      else sessionStorage.setItem(key, JSON.stringify(copy));
      setSaved(copy);
      say(
        clear
          ? "Comparison points cleared."
          : "Saved fingerprints for inspected settings in this tab.",
      );
    } catch {
      say("This browser could not store comparison points.");
    }
  }
  function since(row: DriftItem) {
    const old = saved[id(row)];
    if (!row.uid || !old) return "No comparison";
    if (old.uid !== row.uid) return "Replaced";
    if (!row.fingerprint) return "Not inspected";
    return old.fingerprint === row.fingerprint
      ? "No change observed"
      : "Settings changed";
  }
  const state = (row: DriftItem) => statuses[row.state] || "Unknown";
  const view = useRows<DriftItem>({
    name: "inventory page",
    rows: r.items,
    columns: [
      {
        key: "name",
        label: "Resource",
        value: (x) => x.name,
        render: (x) => (
          <>
            <strong>{x.name || "Unavailable"}</strong>
            <small>{x.kind}</small>
          </>
        ),
      },
      {
        key: "namespace",
        label: "Namespace",
        value: (x) => x.namespace || "—",
      },
      { key: "state", label: "Inventory", value: state },
      {
        key: "change",
        label: "Since saved",
        value: since,
        render: (x) => (
          <>
            {since(x)}
            {saved[id(x)] && (
              <small>{new Date(saved[id(x)].time).toLocaleString()}</small>
            )}
          </>
        ),
      },
      {
        key: "compare",
        label: "Desired state",
        value: (x) => (x.uid ? "Compare" : ""),
        render: (x) =>
          x.uid ? (
            <a
              aria-label={"Compare " + x.name}
              href={link("drift", {
                scope: x.namespace,
                name: x.name,
                kind: x.kind,
                uid: x.uid,
                compare: "1",
                owner: r.name,
                ownerScope: r.namespace,
                ownerUid: r.uid,
                offset: String(r.offset),
              })}
            >
              Compare
            </a>
          ) : (
            "—"
          ),
      },
    ],
    facets: [
      { key: "state", label: "Inventory", all: "All states", value: state },
      { key: "change", label: "Changes", all: "All comparisons", value: since },
    ],
    extra: (x) => [x.kind],
  });
  const end = r.offset + r.items.length;
  return (
    <section className="panel drift-section">
      <div className="drift-bar">
        <h2>Flux inventory</h2>
        <span>{r.total} recorded resources</span>
      </div>
      <p>
        Last applied revision <code>{r.revision || "Unavailable"}</code>
      </p>
      <p>
        Ownership checks use Flux labels. Remember selected settings in this tab
        to detect later changes. Compare a rendered manifest to check what you
        intended to deploy.
      </p>
      <div className="drift-bar">
        <button
          disabled={observedAt === undefined || !r.items.some((x) => x.fingerprint)}
          onClick={() => remember(false)}
        >
          Remember this page
        </button>
        {Object.keys(saved).length > 0 && (
          <button onClick={() => remember(true)}>
            Clear saved comparisons
          </button>
        )}
      </div>
      {observedAt === undefined
        ? <p role="status">Refreshing inventory… Showing the previous observation.</p>
        : notice && <p role="status">{notice}</p>}
      <RowTable
        view={view}
        rowKey={(x) => id(x) + r.items.indexOf(x)}
        empty="Flux recorded no resources on this page."
      />
      {(r.offset > 0 || end < r.total) && (
        <nav aria-label="Flux inventory pages" className="drift-bar">
          {r.offset > 0 && (
            <a href={inventoryLink(r, Math.max(0, r.offset - 32))}>
              Previous inventory page
            </a>
          )}
          {r.items.length > 0 && (
            <span>
              Filtering entries {r.offset + 1}–{end} of {r.total}
            </span>
          )}
          {r.items.length > 0 && end < r.total && (
            <a href={inventoryLink(r, end)}>Next inventory page</a>
          )}
        </nav>
      )}
    </section>
  );
}
function Comparison({ report: r }: { report: DriftComparison }) {
  const state = (f: DriftField) =>
    ({ matched: "Matches", different: "Different", absent: "Missing" })[
      f.state
    ] || "Unknown";
  const view = useRows<DriftField>({
    name: "compared fields",
    rows: r.fields,
    columns: [
      { key: "path", label: "Setting", value: (f) => f.path },
      { key: "desired", label: "Desired", value: (f) => f.desired },
      { key: "live", label: "Live", value: (f) => f.live },
      { key: "state", label: "Result", value: state },
    ],
    facets: [
      { key: "state", label: "Result", all: "All results", value: state },
    ],
  });
  return (
    <section className="panel drift-section">
      <h2>
        {r.different} different · {r.matched} matching
      </h2>
      <p>
        {r.kind} · {r.namespace} / {r.name} · resource version{" "}
        {r.resourceVersion}
      </p>
      {r.skipped && (
        <p className="notice">
          Some supplied spec fields are outside the comparison. Review those
          separately.
        </p>
      )}
      <RowTable
        view={view}
        rowKey={(x) => x.path}
        empty="No comparable settings."
      />
      <p>
        Check the source revision, admission defaults and any autoscalers before
        changing Git. A difference alone does not identify its cause.
      </p>
    </section>
  );
}
function Compare() {
  const q = params(),
    name = q.get("name") || "",
    namespace = q.get("scope") || "",
    kind = q.get("kind") || "",
    uid = q.get("uid") || "";
  const [text, setText] = useState(""),
    [error, setError] = useState(""),
    [result, setResult] = useState<DriftComparison>(),
    [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  function edit(value: string) {
    request.current?.abort();
    request.current = null;
    setBusy(false);
    setText(value);
    setError("");
    setResult(undefined);
  }
  async function compare() {
    if (request.current || !text.trim()) return;
    const ac = new AbortController();
    request.current = ac;
    setBusy(true);
    setResult(undefined);
    setError("");
    try {
      const data = await requestJSON<DriftComparison>("/api/v1/drift/compare", {
        method: "POST", body: { manifest: text, namespace, kind, name, uid }, signal: ac.signal,
        failure: (_, message) => Error(message || "Comparison failed."),
      });
      if (!ac.signal.aborted) setResult(data);
    } catch (e) {
      if (!ac.signal.aborted)
        setError(
          e instanceof Error ? e.message : "Could not compare settings.",
        );
    } finally {
      if (request.current === ac) {
        request.current = null;
        setBusy(false);
      }
    }
  }
  return (
    <div className="drift">
      <div className="drift-bar">
        {q.has("owner") ? (
          <a
            href={link("drift", {
              scope: q.get("ownerScope")!,
              name: q.get("owner")!,
              uid: q.get("ownerUid")!,
              offset: q.get("offset") || "0",
            })}
          >
            Back to inventory
          </a>
        ) : (
          <a
            href={link(
              "gitops",
              name ? { scope: namespace, name, kind, uid } : {},
            )}
          >
            Back to GitOps
          </a>
        )}
        {name && <a href={link("drift")}>Compare another resource</a>}
      </div>
      <section className="panel drift-section">
        <h2>
          {name
            ? kind + " · " + namespace + " / " + name
            : "Compare desired settings"}
        </h2>
        <p>
          Paste one rendered YAML or JSON resource with its namespace. Cluster
          Desk sends it to the server for a read-only comparison. Remove
          credentials and private values first.
        </p>
        <details>
          <summary>Which settings are compared?</summary>
          <p>
            Only supplied settings are checked. These include workload replicas,
            images and resource limits, Service type and traffic policy, claim
            size, and Flux sources, intervals and release versions. Metadata,
            Secrets, Helm values and omitted fields are outside this comparison.
          </p>
        </details>
        <label className="field">
          Rendered manifest
          <textarea
            rows={9}
            autoComplete="off"
            spellCheck={false}
            value={text}
            onChange={(e) => edit(e.target.value)}
            placeholder={
              "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  namespace: lab\n  name: web\nspec:\n  replicas: 2"
            }
          />
        </label>
        <div className="drift-actions">
          <button
            className="primary"
            disabled={busy || !text.trim()}
            onClick={() => void compare()}
          >
            {busy ? "Comparing…" : "Compare with live"}
          </button>
          <button disabled={!text && !busy} onClick={() => edit("")}>
            {busy ? "Cancel and clear" : "Clear"}
          </button>
        </div>
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
      </section>
      {result && <Comparison report={result} />}
    </div>
  );
}
