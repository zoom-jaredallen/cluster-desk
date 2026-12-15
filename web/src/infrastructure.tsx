import WorkspaceSettings from "./workspace-settings";
import type { WorkspaceList } from "./api/generated";
import { workspaces } from "./workspace-host";
import ControllerReview from "./controller-review";
import { useState } from "react";
import { RefreshCw, ArrowRight } from "lucide-react";
import { Status } from "./components";
import type { Infrastructure } from "./api/generated";
import { useData } from "./use-data";
import "./infrastructure.css";

const routes: Record<string, string> = {
  "cert-manager": "certificates",
  longhorn: "longhorn",
  kubevirt: "vms",
  cdi: "disks",
  flux: "gitops",
};
export default function InfrastructureView({ revision }: { revision: number }) {
  const [tick, bump] = useState(0);
  const { data, error, busy } = useData<Infrastructure>(
    "/api/v1/infrastructure",
    revision + tick,
  );
  const registry = useData<WorkspaceList>(
    "/api/v1/desk/workspaces",
    revision + tick,
  );
  const [editing, edit] = useState("");
  const packages = data?.items ?? [];
  const [review, setReview] = useState("");
  const selected = registry.data?.items.find((x) => x.id === editing);
  const target = packages.find((p) => p.id === editing);
  if (selected && target && registry.data?.canManage && !registry.error)
    return (
      <WorkspaceSettings
        key={selected.revision}
        entry={selected}
        name={target.name}
        publisher={registry.data.publisher}
        close={() => {
          edit("");
          bump((n) => n + 1);
        }}
      />
    );
  const chosen = packages.find((p) => p.id === review);
  if (chosen && !error && !busy)
    return (
      <ControllerReview
        key={chosen.uid + chosen.id}
        pkg={chosen}
        back={() => setReview("")}
        revision={revision + tick}
        refresh={() => bump((n) => n + 1)}
      />
    );
  if (review && busy) return <p role="status">Refreshing infrastructure…</p>;
  return (
    <section className="infra" aria-label="Infrastructure packages">
      <header>
        <h2>Infrastructure</h2>
        <button disabled={busy} onClick={() => bump((n) => n + 1)}>
          <RefreshCw size={15} aria-hidden />
          Refresh
        </button>
      </header>
      <p className="hint">
        Deployment status in standard namespaces. Opening a workspace keeps the
        existing controller owner.
      </p>
      {registry.error && (
        <p role="alert">Workspace status unavailable. {registry.error}</p>
      )}
      {error ? (
        <p role="alert">{error}</p>
      ) : !data ? (
        <p role="status">Checking deployments…</p>
      ) : (
        <div className="infra-list">
          {packages.map((p) => {
            const entry = registry.data?.items.find((x) => x.id === p.id);
            const available =
              !workspaces[p.id] ||
              (entry && ["bundled", "installed"].includes(entry.state));
            return (
              <article key={p.id}>
                <div>
                  <h3>{p.name}</h3>
                  {entry && (
                    <small>
                      Workspace · {entry.state} {entry.version}
                    </small>
                  )}
                  <small>
                    {p.namespace} / {p.workload}
                  </small>
                </div>
                <Status value={p.state} />
                <div>
                  <strong>{p.owner}</strong>
                  {p.image && <small>{p.image}</small>}
                </div>
                <div className="infra-links">
                  {entry && registry.data?.canManage && (
                    <button
                      aria-label={"Manage " + p.name + " workspace"}
                      onClick={() => edit(p.id)}
                    >
                      Workspace
                    </button>
                  )}
                  {available && p.uid && routes[p.id] && (
                    <a href={"#/" + routes[p.id]} aria-label={"Open " + p.name}>
                      Open <ArrowRight size={15} aria-hidden />
                    </a>
                  )}
                  {["longhorn", "kubevirt", "cdi"].includes(p.id) && (
                    <button onClick={() => setReview(p.id)}>
                      Review lifecycle
                    </button>
                  )}
                  {p.id === "cert-manager" && (
                    <a href="#/marketplace?kind=controller&package=cert-manager">
                      Review lifecycle
                    </a>
                  )}
                </div>
                {p.dependencies.map((id) => (
                  <small className="infra-dependency" key={id}>
                    Disk imports require {id.toUpperCase()} ·{" "}
                    {packages.find((x) => x.id === id)?.state ?? "Unknown"}
                  </small>
                ))}
              </article>
            );
          })}
        </div>
      )}
      <p className="hint">
        A missing deployment can mean a different name or namespace. Confirm the
        installation before adding another controller.
      </p>
    </section>
  );
}
