import { lazy, Suspense, useState } from "react";
import { ArrowUpRight, GitFork, Package, ShieldCheck } from "lucide-react";
import { useData } from "./use-data";
import { Drawer, Pair, Status } from "./components";
import type {
  Catalog,
  Package as PackageInfo,
  PackagePlan,
} from "./api/generated";
import "./marketplace.css";

const ExtensionDirectory = lazy(() => import("./extensions"));

export function Marketplace({
  revision,
  refreshViewers,
  openModule,
  installed,
}: {
  revision: number;
  refreshViewers: () => void;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [viewers, showViewers] = useState(false);
  return (
    <>
      <div
        className="marketplace-views"
        role="group"
        aria-label="Marketplace views"
      >
        <button aria-pressed={!viewers} onClick={() => showViewers(false)}>
          Controller catalog
        </button>
        <button aria-pressed={viewers} onClick={() => showViewers(true)}>
          Resource viewers
        </button>
      </div>
      {viewers ? (
        <Suspense fallback={<p role="status">Loading viewer directory…</p>}>
          <ExtensionDirectory
            revision={revision}
            refresh={refreshViewers}
            openModule={openModule}
            installed={installed}
          />
        </Suspense>
      ) : (
        <ControllerCatalog
          revision={revision}
          openModule={openModule}
          installed={installed}
        />
      )}
    </>
  );
}

const states: Record<string, string> = {
  detected: "APIs detected",
  partial: "Partially detected",
  "not-detected": "APIs absent",
  unknown: "Detection unavailable",
};
function External({ href, label }: { href: string; label: string }) {
  if (!href?.startsWith("https://")) return null;
  return (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {label}
      <ArrowUpRight size={14} />
    </a>
  );
}
function Lifecycle({ pkg }: { pkg: PackageInfo }) {
  const [revision, setRevision] = useState(0);
  const result = useData<PackagePlan>(
    revision ? "/api/v1/catalog/" + encodeURIComponent(pkg.id) + "/plan" : "",
    revision,
  );
  const plan = result.data;
  function download() {
    if (!plan?.manifest || !plan.filename) return;
    const url = URL.createObjectURL(
      new Blob([plan.manifest], { type: "application/yaml" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = plan.filename;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <section aria-label="Package lifecycle">
      <h3>Package lifecycle</h3>
      <button
        disabled={revision > 0 && result.busy}
        onClick={() => setRevision(revision + 1)}
      >
        {revision ? "Refresh lifecycle report" : "Review lifecycle"}
      </button>
      {revision > 0 && result.busy && (
        <p role="status">Checking cluster resources…</p>
      )}
      {result.error && <p role="alert">{result.error}</p>}
      {plan && !result.busy && (
        <>
          <Pair name="State">
            <Status value={plan.state} />
          </Pair>
          <Pair name="Owner">{plan.owner}</Pair>
          {plan.revision && (
            <Pair name="Reconciliation revision">{plan.revision}</Pair>
          )}
          <p>{plan.summary}</p>
          <details>
            <summary>Compatibility and permissions</summary>
            {plan.checks.map((c) => (
              <p key={c.resource}>
                <strong>{c.resource}</strong> · {c.state}
              </p>
            ))}
            <ul>
              {plan.effects.map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ul>
            <p>
              Artifact digest{" "}
              <code style={{ overflowWrap: "anywhere" }}>{plan.digest}</code>
            </p>
            {plan.valuesHash && (
              <p>
                Values digest{" "}
                <code style={{ overflowWrap: "anywhere" }}>
                  {plan.valuesHash}
                </code>
              </p>
            )}
          </details>
          {plan.manifest && (
            <>
              <details>
                <summary>Review manifest</summary>
                <pre style={{ overflowX: "auto" }}>{plan.manifest}</pre>
              </details>
              <button onClick={download}>Download GitOps manifest</button>
            </>
          )}
          <details>
            <summary>Recovery and retention</summary>
            <ul>
              {plan.recovery.map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ul>
          </details>
        </>
      )}
    </section>
  );
}
function ControllerCatalog({
  revision,
  openModule,
  installed,
}: {
  revision: number;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [selection, setSelection] = useState("");
  const [retry, setRetry] = useState(0);
  const result = useData<Catalog>("/api/v1/catalog", revision + retry);
  const entries = result.data?.entries ?? [];
  const chosen = entries.find((p) => p.id === selection);
  if (result.error)
    return (
      <div className="error" role="alert">
        <b>Unable to load the controller catalog</b>
        <p>{result.error}</p>
        <button onClick={() => setRetry((n) => n + 1)}>Retry</button>
      </div>
    );
  if (result.busy && !result.data)
    return (
      <p className="panel empty" role="status">
        Loading controller catalog…
      </p>
    );
  return (
    <>
      <div className="package-grid">
        {entries.map((pkg) => {
          const Symbol =
            pkg.id === "cert-manager"
              ? ShieldCheck
              : pkg.id === "flux"
                ? GitFork
                : Package;
          return (
            <section className="panel package" key={pkg.id}>
              <div className="package-mark">
                <Symbol size={25} />
              </div>
              <div className="package-name">
                <h2>{pkg.name}</h2>
                <small>Catalog release {pkg.version}</small>
              </div>
              <p>{pkg.description}</p>
              <div className="package-foot">
                <span className="package-state">
                  {states[pkg.state] || pkg.state}
                </span>
                <button onClick={() => setSelection(pkg.id)}>
                  View package
                </button>
              </div>
            </section>
          );
        })}
      </div>
      {!entries.length && (
        <p className="empty">The catalog has no package entries.</p>
      )}
      {chosen && (
        <Drawer
          title={chosen.name}
          onClose={() => setSelection("")}
          footer={
            installed.has(chosen.moduleId) ? (
              <button
                className="primary"
                onClick={() => openModule(chosen.moduleId)}
              >
                Open resource module
              </button>
            ) : undefined
          }
        >
          <p>{chosen.description}</p>
          <Pair name="Catalog version">{chosen.version}</Pair>
          {chosen.published && (
            <Pair name="Index published">{chosen.published}</Pair>
          )}
          {chosen.publisher && (
            <Pair name="Publisher">
              {chosen.publisher} · {chosen.license}
            </Pair>
          )}
          {chosen.kubernetes && (
            <Pair name="Kubernetes">{chosen.kubernetes}</Pair>
          )}
          <Pair name="Cluster API detection">
            {states[chosen.state] || chosen.state}
          </Pair>
          <h3>API resources</h3>
          {chosen.checks.map((c) => (
            <Pair key={c.resource} name={c.resource}>
              {c.state}
            </Pair>
          ))}
          <p className="hint">{chosen.ownerGuidance}</p>
          <Lifecycle key={chosen.id} pkg={chosen} />
          <h3>Upstream documentation</h3>
          <div className="console-links">
            <External href={chosen.sourceUrl} label="Project" />
            <External href={chosen.gitopsUrl} label="GitOps" />
            <External href={chosen.standaloneUrl} label="Standalone" />
          </div>
        </Drawer>
      )}
    </>
  );
}
