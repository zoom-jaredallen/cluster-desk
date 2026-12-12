import { lazy, Suspense, useState } from "react";
import {
  ArrowUpRight,
  GitFork,
  Package,
  ShieldCheck,
  Search,
  GitBranch,
  ArrowRight,
} from "lucide-react";
import { useData } from "./use-data";
import { Drawer, Pair, Status } from "./components";
import type {
  Catalog,
  Package as PackageInfo,
  PackagePlan,
} from "./api/generated";
import "./marketplace.css";

const ExtensionDirectory = lazy(() => import("./extensions"));
const PackageSetup = lazy(() =>
  import("./package-installation").then((m) => ({ default: m.PackageSetup })),
);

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
  const [viewers, showViewers] = useState<
    "directory" | "sources" | "updates" | "repositories" | null
  >(null);
  const [query, setQuery] = useState("");
  return (
    <>
      <div
        className="marketplace-views"
        role="group"
        aria-label="Marketplace views"
      >
        <button aria-pressed={!viewers} onClick={() => showViewers(null)}>
          Discover
        </button>
        <button
          aria-pressed={viewers === "directory" || viewers === "sources"}
          aria-label="Installed resource viewers"
          onClick={() => showViewers("directory")}
        >
          Installed
        </button>
        <button
          aria-pressed={viewers === "updates"}
          onClick={() => showViewers("updates")}
        >
          Updates
        </button>
        <button
          aria-pressed={viewers === "repositories"}
          onClick={() => showViewers("repositories")}
        >
          Repositories
        </button>
        {!viewers && (
          <label className="app-search">
            <Search size={16} aria-hidden />
            <input
              type="search"
              aria-label="Search apps"
              placeholder="Search apps"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </label>
        )}
      </div>
      {viewers ? (
        <Suspense fallback={<p role="status">Loading viewer directory…</p>}>
          <ExtensionDirectory
            key={viewers}
            mode={viewers}
            focusSources={viewers === "sources"}
            revision={revision}
            refresh={refreshViewers}
            openModule={openModule}
            installed={installed}
          />
        </Suspense>
      ) : (
        <ControllerCatalog
          query={query}
          clear={() => setQuery("")}
          explore={() => showViewers("sources")}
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
export function Lifecycle({
  id,
  dependency = false,
  open,
}: {
  id: string;
  dependency?: boolean;
  open?: () => void;
}) {
  const [revision, setRevision] = useState(0);
  const result = useData<PackagePlan>(
    revision ? "/api/v1/catalog/" + encodeURIComponent(id) + "/plan" : "",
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
    <section aria-label={dependency ? `${id} setup` : "Package lifecycle"}>
      <h3>{dependency ? `${id} setup` : "Package lifecycle"}</h3>
      <button
        type="button"
        disabled={revision > 0 && result.busy}
        onClick={() => setRevision(revision + 1)}
      >
        {dependency
          ? revision
            ? "Check again"
            : `Check ${id} setup`
          : revision
            ? "Refresh lifecycle report"
            : "Review lifecycle"}
      </button>
      {revision > 0 && result.busy && (
        <p role="status">Checking cluster resources…</p>
      )}
      {result.error && <p role="alert">{result.error}</p>}
      {plan && !result.busy && (
        <>
          {!plan.installation && (
            <Pair name="State">
              <Status value={plan.state} />
            </Pair>
          )}
          <Pair name="Owner">{plan.owner}</Pair>
          {plan.revision && (
            <Pair name="Reconciliation revision">{plan.revision}</Pair>
          )}
          {!plan.installation && <p>{plan.summary}</p>}
          {plan.state === "review" && plan.manifest && (
            <p>
              Include this controller manifest in the reviewed Git change. Check
              the release and its APIs after Flux applies it.
            </p>
          )}
          {id === "cert-manager" &&
            ["review", "standalone-review"].includes(plan.state) && (
              <>
                <h4>Cluster changes · {plan.version}</h4>
                <ul>
                  {plan.effects.map((effect) => (
                    <li key={effect}>{effect}</li>
                  ))}
                </ul>
              </>
            )}
          {id === "cert-manager" && plan.installation && (
            <Suspense fallback={<p role="status">Loading installer…</p>}>
              <PackageSetup
                initial={plan.installation}
                open={open}
                refresh={() => setRevision((n) => n + 1)}
              />
            </Suspense>
          )}
          {id === "cert-manager" &&
            !plan.installation &&
            plan.state === "standalone-review" && (
              <details className="setup-instructions">
                <summary>Set up cert-manager with Helm</summary>
                <p>
                  Use the standalone administrator tool from the matching
                  Cluster Desk release. Prepare the verified chart, provenance
                  and keyring in bundle. Select the intended kubeconfig and
                  context explicitly.
                </p>
                <p>
                  This command checks for an existing controller first. On an
                  empty cluster it can create the cert-manager namespace, six
                  resource definitions, controller roles and admission webhooks.
                  Removing the viewer keeps these resources.
                </p>
                <pre>{`python3 internal/catalog/standalone/lifecycle.py ensure \\
  --kubeconfig "\${KUBECONFIG:?Select one kubeconfig}" \\
  --context "\${CONTEXT:?Select a context}" \\
  --chart-dir bundle --keyring bundle/keyring.gpg \\
  --approve-cluster-scope`}</pre>
                <p>
                  After setup, refresh the report and verify API access before
                  enabling the app.
                </p>
              </details>
            )}
          <details>
            <summary>Compatibility and permissions</summary>
            {plan.checks.map((c) => (
              <p key={c.resource}>
                <strong>{c.resource}</strong> · {c.state}
              </p>
            ))}
            {!(
              id === "cert-manager" &&
              ["review", "standalone-review"].includes(plan.state)
            ) && (
              <ul>
                {plan.effects.map((s) => (
                  <li key={s}>{s}</li>
                ))}
              </ul>
            )}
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
  query,
  clear,
  explore,
  revision,
  openModule,
  installed,
}: {
  query: string;
  clear: () => void;
  explore: () => void;
  revision: number;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [selection, setSelection] = useState("");
  const [retry, setRetry] = useState(0);
  const result = useData<Catalog>("/api/v1/catalog", revision + retry);
  const entries = result.data?.entries ?? [];
  const search = query.trim().toLowerCase();
  const matches = entries.filter((pkg) =>
    [pkg.name, pkg.description, pkg.moduleId, pkg.publisher]
      .join(" ")
      .toLowerCase()
      .includes(search),
  );
  const sources =
    entries.some((pkg) => pkg.id === "flux") &&
    "flux sources git oci repositories".includes(search);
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
      {sources && (
        <section className="sources-preview" aria-label="Flux Sources">
          <div>
            <div className="sources-identity">
              <GitBranch aria-hidden /> Flux Sources
            </div>
            <h2>See what’s in sync.</h2>
            <p>
              Check which Git and OCI repositories are ready and how often Flux
              checks for changes.
            </p>
            <button
              className="primary"
              onClick={() =>
                installed.has("flux-sources")
                  ? openModule("flux-sources")
                  : explore()
              }
            >
              {installed.has("flux-sources")
                ? "Open Flux Sources"
                : "Explore Flux Sources"}{" "}
              <ArrowRight size={16} aria-hidden />
            </button>
          </div>
          <details open={window.matchMedia("(min-width: 900px)").matches}>
            <summary>Preview sample repositories</summary>
            <table aria-label="Sample repositories">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Ready</th>
                  <th>Interval</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <td>cluster-config</td>
                  <td>Yes</td>
                  <td>5 min</td>
                </tr>
                <tr>
                  <td>app-images</td>
                  <td>No</td>
                  <td>1 min</td>
                </tr>
              </tbody>
            </table>
          </details>
        </section>
      )}
      {matches.length > 0 && (
        <h2 className="app-section-title">Controller catalog</h2>
      )}
      <div className="app-directory">
        {matches.map((pkg) => {
          const Symbol =
            pkg.id === "cert-manager"
              ? ShieldCheck
              : pkg.id === "flux"
                ? GitFork
                : Package;
          return (
            <section className="app-entry" key={pkg.id}>
              <div className={"app-logo " + pkg.id}>
                <Symbol size={25} aria-hidden />
              </div>
              <div className="package-name">
                <h3>{pkg.name}</h3>
                <p>{pkg.description}</p>
                <small>
                  {states[pkg.state] || pkg.state} · {pkg.version}
                </small>
              </div>
              <button
                aria-label={`Review · View package: ${pkg.name}`}
                onClick={() => setSelection(pkg.id)}
              >
                Review
              </button>
            </section>
          );
        })}
      </div>
      {!!entries.length && !matches.length && !sources && (
        <div className="empty" role="status">
          No matching applications.{" "}
          <button onClick={clear}>Clear search</button>
        </div>
      )}
      {!entries.length && (
        <p className="empty">The catalog has no package entries.</p>
      )}
      {chosen && (
        <Drawer
          title={chosen.name}
          onClose={() => setSelection("")}
          footer={
            installed.has(chosen.moduleId) &&
            (chosen.id !== "cert-manager" || chosen.state === "detected") ? (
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
          <Lifecycle
            key={chosen.id}
            id={chosen.id}
            open={
              installed.has(chosen.moduleId)
                ? () => openModule(chosen.moduleId)
                : undefined
            }
          />
          <h3>Package information</h3>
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
