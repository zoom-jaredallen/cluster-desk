import { useState } from "react";
import { RefreshCw } from "lucide-react";
import type { ModuleCapabilities, ResourceCapability } from "./api/generated";
import { Drawer } from "./components";
import { useData } from "./use-data";
import "./module-access.css";

const labels: Record<ResourceCapability["state"], string> = {
  allowed: "Can list",
  denied: "Access denied",
  missing: "API missing",
  incompatible: "Incompatible",
  unknown: "Unverified",
};
export function ModuleAccess({
  module,
  namespace: initial,
  managed,
  close,
}: {
  managed?: string[];
  module: string;
  namespace: string;
  close: () => void;
}) {
  const [namespace, scope] = useState(initial || managed?.[0] || "");
  const [revision, refresh] = useState(0);
  const query = new URLSearchParams();
  if (namespace) query.set("namespace", namespace);
  if (revision) query.set("refresh", "1");
  const result = useData<ModuleCapabilities>(
    "/api/v1/modules/" + encodeURIComponent(module) + "/capabilities?" + query,
    revision,
  );
  const data = result.data;
  return (
    <Drawer
      title="API access"
      onClose={close}
      footer={
        <button disabled={result.busy} onClick={() => refresh((n) => n + 1)}>
          <RefreshCw size={15} />
          Check again
        </button>
      }
    >
      {managed && !initial && (
        <label className="field">
          Check namespace
          <select value={namespace} onChange={(e) => scope(e.target.value)}>
            {managed.map((ns) => (
              <option key={ns}>{ns}</option>
            ))}
            <option value="">Cluster-wide list</option>
          </select>
          <small>
            Inventory combines separate reads in managed namespaces.
          </small>
        </label>
      )}
      <p className="access-scope">{namespace || "All namespaces"}</p>
      <p>
        These checks show which resources you can list here. Changes and console
        access have separate permissions.
      </p>
      {result.busy ? (
        <p role="status">Checking Kubernetes APIs…</p>
      ) : result.error ? (
        <p role="alert">{result.error}</p>
      ) : data?.module === module &&
        data.namespace === namespace &&
        Array.isArray(data.resources) ? (
        <ul className="access-list" aria-label="Resource access">
          {data.resources.map((row) => (
            <li key={[row.group, row.version, row.resource].join("/")}>
              <div>
                <strong>{row.kind}</strong>
                <span data-state={row.state}>
                  {labels[row.state] || "Unverified"}
                </span>
              </div>
              <code>
                {row.group || "core"}/{row.version}/{row.resource}
              </code>
              {row.reason && <p>{row.reason}</p>}
            </li>
          ))}
        </ul>
      ) : (
        <p role="alert">No matching access report was returned.</p>
      )}
    </Drawer>
  );
}
