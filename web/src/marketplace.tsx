import { applicationName } from "./brand";
import { Download, X, Info, History, Activity as Health } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { createPortal } from "react-dom";
import defaultControllerMark from "./launch-art/cert.svg";
import { canReadInstallations } from "./access";
import { AppIcon } from "./app-icon";
import { MarketShowcase } from "./market-showcase";
import { discover, DiscoverPackages, normalize } from "./market-discovery";
import {
  marketParams,
  marketTab,
  marketURL,
  openPackage,
  closePackage,
  type MarketTab,
} from "./market-navigation";
import type { ExtensionInventory, Identity } from "./api/generated";
import { CatalogCommit } from "./catalog-commit";
import { lazy, Suspense, useState, useEffect } from "react";
import {
  ArrowUpRight,
  Search,
  GitBranch,
  ArrowRight,
} from "lucide-react";
import { Activity } from "./activity";
import { useActivityHistory } from "./activity-history";
import { useData } from "./use-data";
import { Drawer, Pair, Status } from "./components";
import type {
  Catalog,
  Package as PackageInfo,
  PackagePlan,
  PackageInstallRequest,
} from "./api/generated";
import "./marketplace.css";

// An optional, locally cleared asset belongs to this built-in controller only.
const certManagerMark = import.meta.glob<string>("./launch-art/cert-manager.png", {eager:true,query:"?url",import:"default"})["./launch-art/cert-manager.png"] ?? defaultControllerMark;
const ExternalDNSListing = lazy(() =>
  import("./dns-setup").then(({ ExternalDNSListing }) => ({ default: ExternalDNSListing })),
);
const CodePane = lazy(() => import("./market-helm").then(m=>({default:m.CodePane})));
const ExtensionDirectory = lazy(() => import("./extensions"));
const PackageSetup = lazy(() =>
  import("./package-installation").then((m) => ({ default: m.PackageSetup })),
);

const WorkspaceUpdates = lazy(() => import("./workspace-updates"));
const Infrastructure = lazy(() => import("./infrastructure"));
const GuidedCatalog = lazy(() => import("./market-guided"));
const Applications = lazy(() => import("./market-apps"));

function MarketplaceHistory({
  revision,
  namespace,
}: {
  revision: number;
  namespace: string;
}) {
  const result = useActivityHistory("marketplace", revision, namespace);
  if (result.error) return <p role="alert">{result.error}</p>;
  if (!result.items) return <p role="status">Loading Marketplace history…</p>;
  const items = result.items.filter(
    ({ action }) =>
      /^Marketplace (installation|upgrade|rollback|remove) /.test(action) ||
      action.startsWith("POST /api/v1/catalog/cert-manager/git-change/") ||
      action === "POST /api/v1/catalog/cert-manager/installation" ||
      action === "POST /api/v1/extensions/review" ||
      action.endsWith("/management/app-installs/confirm"),
  );
  return (
    <>
      <h2>Marketplace history</h2>
      <p className="hint">
        Controller changes, Git requests and viewer reviews in {applicationName()}.
        Check Git or Helm history for changes made outside the console.
      </p>
      <Activity key={namespace} items={items} namespace={namespace} />
      {result.more}
    </>
  );
}

export function Marketplace({
  identity,
  searchTarget,
  namespace,
  revision,
  refreshViewers,
  openModule,
  installed,
}: {
  identity?: Identity;
  searchTarget: HTMLElement | null;
  namespace: string;
  revision: number;
  refreshViewers: () => void;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const viewers = marketTab();
  const params = marketParams();
  const query = params.get("search") ?? "";
  const [discovery, resetDiscovery] = useState(0);
  const explicit = params.get("guided") === "1";
  const guided = explicit || !!identity?.applicationCatalog;
  const home = !viewers && !params.has("package") && !explicit && !query.trim();
  const catalog = guided && ((!viewers && !params.has("package")) ||
    (viewers === "applications" && !params.has("release")));
  const dnsSearch = !viewers && !params.has("package") && !!query.trim() &&
    ["externaldns", "external dns", "external-dns", "route 53", "route53", "unifi", "cloudflare", "networking"]
      .some(term => term.includes(query.trim().toLowerCase()));
  const registry = useData<ExtensionInventory>(
    (catalog && !home) || viewers === "infrastructure" || viewers === "history" || viewers === "applications" ? "" : "/api/v1/extensions",
    revision,
  );
  const [, redraw] = useState(0);
  function setQuery(value: string) {
    history.replaceState(history.state, "", marketURL({ search: value }));
    redraw((n) => n + 1);
  }
  function showViewers(view: MarketTab | null) {
    if (!view) resetDiscovery((n) => n + 1);
    const applications = view === "applications";
    location.hash = marketURL({
      view: applications ? "" : view ?? "",
      guided: applications ? "1" : "",
      category: "",
      search: "",
      operation: "",
      chart: "",
      release: "",
      releaseUID: "",
      package: "",
      kind: "",
      digest: "",
    });
  }

  const controllerList = (
    <ControllerCatalog
      registry={registry}
      query={query}
      clear={() => setQuery("")}
      explore={() => showViewers("sources")}
      refresh={refreshViewers}
      revision={revision}
      openModule={openModule}
      installed={installed}
    />
  );

  return (
    <>
      <div
        className="marketplace-views"
        role="group"
        aria-label="Marketplace views"
        hidden={viewers==="applications"&&!!marketParams().get("release")&&!!marketParams().get("releaseUID")}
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
        <button
          aria-label="Marketplace history"
          aria-pressed={viewers === "history"}
          onClick={() => showViewers("history")}
        >
          History
        </button>
        {!viewers && searchTarget && createPortal(
          <label>
            <Search size={16} aria-hidden />
            <input
              type="search"
              aria-label="Search apps"
              placeholder="Search apps or categories"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </label>, searchTarget
        )}
      </div>
      {identity?.dnsAdmin && identity.writable &&
        (viewers === "infrastructure" || viewers === "directory" || dnsSearch) && (
          <Suspense fallback={null}>
            <ExternalDNSListing key={viewers ?? "search"} revision={revision} installedOnly={viewers === "directory"} />
          </Suspense>
        )}
      {canReadInstallations(identity) && (viewers === "directory" || viewers === "history") && <Suspense fallback={null}>
        <GuidedCatalog key={namespace} namespace={namespace} identity={identity} revision={revision} query={query} setQuery={setQuery} journal />
      </Suspense>}
      {catalog && <Suspense fallback={<p role="status">Loading application catalog…</p>}>
        <GuidedCatalog key={JSON.stringify([namespace, discovery, explicit, params.get("category")])}
          namespace={namespace} identity={identity} revision={revision} query={query} setQuery={setQuery}
          hero={home && <MarketShowcase browse={showViewers}/>}
          footer={home && controllerList} />
      </Suspense>}
      {home && !catalog && <>
        <MarketShowcase browse={showViewers}/>
        <p className="hint">No signed applications are available. Check Repositories.</p>
      </>}
      {catalog ? null : viewers === "infrastructure" ? (
        <Suspense fallback={<p role="status">Checking infrastructure…</p>}><Infrastructure revision={revision} /></Suspense>
      ) : viewers === "applications" ? (
        <Suspense fallback={<p role="status">Loading applications…</p>}>
          <Applications key={namespace} namespace={namespace} revision={revision} />
        </Suspense>
      ) : viewers === "history" ? (
        <MarketplaceHistory key={namespace} revision={revision} namespace={namespace} />
      ) : viewers ? (
        <>
          {viewers === "updates" && (
            <Suspense fallback={<p role="status">Loading workspace versions…</p>}>
              <WorkspaceUpdates revision={revision} />
            </Suspense>
          )}
          {(viewers === "directory" || viewers === "updates") && (
            <ControllerCatalog
              key={viewers}
              registry={registry}
              view={viewers}
              revision={revision}
              openModule={openModule}
              installed={installed}
            />
          )}
          <Suspense fallback={<p role="status">Loading viewer directory…</p>}>
            <ExtensionDirectory
              key={viewers}
              mode={viewers}
              focusSources={viewers === "sources"}
              result={registry}
              refresh={refreshViewers}
              openModule={openModule}
              installed={installed}
            />
          </Suspense>
        </>
      ) : (
        controllerList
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
  inspect = false,
  detected = false,
  refreshCatalog,
  open,
}: {
  id: string;
  dependency?: boolean;
  inspect?: boolean;
  detected?: boolean;
  refreshCatalog?: () => void;
  open?: () => void;
}) {
  const [revision, setRevision] = useState(inspect ? 1 : 0);
  // A lifecycle refresh replaces the reviewed plan and unmounts PackageSetup.
  const [sending, setSending] = useState(false);
  const [action, select] = useState<PackageInstallRequest["action"]>();
  function refresh() {
    if (sending) return;
    select(undefined);
    setRevision((n) => n + 1);
  }
  const suffix = action ? "?action=" + action : "";
  const result = useData<PackagePlan>(
    revision
      ? "/api/v1/catalog/" + encodeURIComponent(id) + "/plan" + suffix
      : "",
    revision,
  );
  const plan = result.error ? undefined : result.data;
  const maintenance =
    id === "cert-manager" &&
    !dependency &&
    plan?.state === "installed" &&
    plan.maintenanceAvailable &&
    plan.change &&
    !plan.manifest;
  const stale =
    action &&
    (!maintenance ||
      plan?.installation?.action !== action ||
      (action !== "remove" && action !== plan?.change));
  const retention = plan?.checks.find(
    (c) => c.resource === "Removal preflight",
  );
  function download() {
    if (!plan?.manifest || !plan.filename) return;
    const url = URL.createObjectURL(
      new Blob([plan.manifest], {
        type: plan.change ? "application/json" : "application/yaml",
      }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = plan.filename;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <section
      className="controller-lifecycle"
      aria-label={dependency ? `${id} setup` : "Package lifecycle"}
    >
      <h3>{dependency ? `${id} setup` : "Package lifecycle"}</h3>
      <button
        type="button"
        disabled={sending || (revision > 0 && result.busy)}
        onClick={refresh}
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
      {plan && !result.busy && stale && (
        <p role="alert">
          {plan.installation?.state === "unavailable" && plan.installation.message
            ? plan.installation.message
            : "This review no longer matches your request. Refresh the lifecycle report and check the release owner and dependencies."}
        </p>
      )}
      {plan && !result.busy && !stale && (
        <>
          {!plan.installation && (
            <Pair name="State">
              <Status value={plan.state} />
            </Pair>
          )}
          <Pair name="Owner">{plan.owner}</Pair>
          {plan.revision && (
            <Pair
              name={
                plan.owner.startsWith("Standalone Helm")
                  ? action
                    ? "Reviewed revision"
                    : "Helm revision"
                  : "Reconciliation revision"
              }
            >
              {plan.revision}
            </Pair>
          )}
          <Pair
            name={plan.pinnedVersion ? "Git version pin" : "Installed version"}
          >
            {plan.installedVersion ||
              plan.pinnedVersion ||
              (plan.state === "standalone-review" || plan.state === "review"
                ? "None detected"
                : "Unverified")}
          </Pair>
          {!plan.installation && <p>{plan.summary}</p>}
          {retention && (
            <section aria-label="Removal preflight">
              <h4>Before removing cert-manager</h4>
              <p>{retention.state}</p>
              <details>
                <summary>Review dependencies</summary>
                {plan.checks
                  .filter((c) =>
                    ["Present", "Unknown", "None observed"].includes(c.state),
                  )
                  .map((c) => (
                    <Pair key={c.resource} name={c.resource}>
                      {c.state}
                    </Pair>
                  ))}
                <p>
                  Keep CRDs and issued Secrets. Removing a viewer leaves the
                  controller running.
                </p>
              </details>
            </section>
          )}

          {id === "cert-manager" &&
            detected &&
            open &&
            !plan.installation &&
            !action && (
              <button type="button" onClick={open}>
                Open Certificates
              </button>
            )}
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
                {plan.publicValues && !plan.change && !plan.installation?.action && (
                  <div className="guide">
                    <details>
                      <summary>Signed Helm values</summary>
                      <Suspense fallback={<p role="status">Loading values…</p>}>
                        <CodePane text={plan.publicValues} label="values.yaml" />
                      </Suspense>
                    </details>
                  </div>
                )}
                <ul>
                  {plan.effects.map((effect) => (
                    <li key={effect}>{effect}</li>
                  ))}
                </ul>
              </>
            )}
          {id === "cert-manager" &&
            plan.installation &&
            (!dependency || !plan.installation.action) &&
            (action ||
              plan.installation.state !== "review" ||
              !plan.installation.action) && (
              <Suspense fallback={<p role="status">Loading installer…</p>}>
                <PackageSetup
                  key={plan.installation.review ?? plan.installation.id}
                  initial={plan.installation}
                  sending={sending}
                  setSending={setSending}
                  refreshCatalog={refreshCatalog}
                  open={open}
                  refresh={refresh}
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
                  {applicationName()} release. Prepare the verified chart, provenance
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
          {plan.change &&
            !action &&
            (!plan.installation || plan.installation.state === "ready") && (
              <section aria-label="Controller maintenance">
                <h4>
                  {plan.change === "upgrade"
                    ? "Upgrade to v1.21.3"
                    : "Roll back to v1.21.2"}
                </h4>
                <p>
                  Check CRD compatibility and save the current configuration.
                  Verify the webhook and all three deployments after the change.
                </p>
                {maintenance && (
                  <div className="controller-actions">
                    <button
                      type="button"
                      className="primary"
                      onClick={() => select(plan.change)}
                    >
                      {plan.change === "upgrade"
                        ? "Review upgrade"
                        : "Review rollback"}
                    </button>
                    <button
                      type="button"
                      className="review-removal"
                      onClick={() => select("remove")}
                    >
                      Review controller removal
                    </button>
                  </div>
                )}
                {plan.manifest ? (
                  <p>
                    Append the two patches to the owning Kustomization in Git.
                    Render the overlay before merging. If a test fails, refresh
                    this review and compare the source pins.
                  </p>
                ) : (
                  plan.revision &&
                  /^[1-9][0-9]*$/.test(plan.revision) && (
                    <details>
                      <summary>Standalone administrator commands</summary>
                      <p>
                        Prepare the signed target chart, provenance and keyring
                        in bundle. Choose the intended cluster and run only the
                        reviewed command.
                      </p>
                      <pre
                        style={{
                          whiteSpace: "pre-wrap",
                          overflowWrap: "anywhere",
                        }}
                      >{`python3 internal/catalog/standalone/lifecycle.py ${plan.change} --expected-revision ${plan.revision} --kubeconfig "\${KUBECONFIG:?Select one kubeconfig}" --context "\${CONTEXT:?Select a context}" --chart-dir bundle --keyring bundle/keyring.gpg --approve-cluster-scope`}</pre>
                      <p>
                        To retire the controller instead, review the removal
                        separately. Helm keeps release history and CRDs.
                      </p>
                      <pre
                        style={{
                          whiteSpace: "pre-wrap",
                          overflowWrap: "anywhere",
                        }}
                      >{`python3 internal/catalog/standalone/lifecycle.py remove --expected-revision ${plan.revision} --kubeconfig "\${KUBECONFIG:?Select one kubeconfig}" --context "\${CONTEXT:?Select a context}" --approve-cluster-scope --approve-controller-removal`}</pre>
                    </details>
                  )
                )}
              </section>
            )}
          {plan.manifest && (
            <>
              <details>
                <summary>
                  {plan.change ? "Review GitOps patches" : "Review manifest"}
                </summary>
                <div className="guide">
                  <Suspense fallback={<p role="status">Loading preview…</p>}>
                    <CodePane text={plan.manifest} label={plan.change?"GitOps patches":"GitOps manifest"} />
                  </Suspense>
                </div>
              </details>
              <IconButton
                name={
                  plan.change
                    ? "Download GitOps patches"
                    : "Download GitOps manifest"
                }
                icon={<Download />}
                onClick={download}
              />
              {id === "cert-manager" &&
                !dependency &&
                plan.change &&
                !result.busy && (
                  <CatalogCommit key={revision} action={plan.change} />
                )}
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
  registry,
  view,
  query = "",
  clear,
  explore,
  refresh,
  revision,
  openModule,
  installed,
}: {
  registry: ReturnType<typeof useData<ExtensionInventory>>;
  view?: "directory" | "updates";
  query?: string;
  clear?: () => void;
  explore?: () => void;
  refresh?: () => void;
  revision: number;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const selection =
    marketParams().get("kind") === "controller"
      ? marketParams().get("package")
      : "";

  const inventory = registry.error ? undefined : registry.data;
  const [retry, setRetry] = useState(0);
  const result = useData<Catalog>("/api/v1/catalog", revision + retry);
  const entries = result.error ? [] : (result.data?.entries ?? []);
  const search = normalize(query);
  const groups = discover(
    view ? [] : inventory?.packages ?? [],
    query,
    new Set(entries.map((e) => e.id)),
  );
  const detail = marketParams().get("package");
  useEffect(() => {
    if (
      detail ||
      result.busy ||
      registry.busy ||
      typeof history.state?.marketScroll !== "number"
    )
      return;
    const y = history.state.marketScroll;
    const frame = requestAnimationFrame(() => window.scrollTo(0, y));
    return () => cancelAnimationFrame(frame);
  }, [detail, result.busy, registry.busy]);
  const matches = entries.filter(
    (pkg) =>
      (!view || pkg.state !== "not-detected") &&
      normalize(
        [pkg.id, pkg.name, pkg.description, pkg.moduleId, pkg.publisher].join(
          " ",
        ),
      ).includes(search),
  );
  const sources =
    !view &&
    entries.some((pkg) => pkg.id === "flux") &&
    !registry.busy &&
    !inventory?.packages?.some((p) => p.id === "flux-sources") &&
    "flux sources git oci repositories".includes(search);
  const chosen = entries.find((p) => p.id === selection);
  if (result.error && view)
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
      {result.error && (
        <div className="error" role="alert">
          <b>Unable to load the controller catalog</b>
          <p>{result.error}</p>
          <button onClick={() => setRetry((n) => n + 1)}>Retry</button>
        </div>
      )}
      {inventory?.registryError && (
        <p className="error" role="alert">
          {inventory.registryError}
        </p>
      )}
      {!view && registry.error && (
        <p className="hint" role="status">
          Package inventory unavailable. Controller results are shown
          separately.
        </p>
      )}
      {inventory && refresh && (
        <DiscoverPackages
          key={detail}
          busy={registry.busy}
          inventory={inventory}
          groups={groups}
          installed={installed}
          openModule={openModule}
          refresh={refresh}
        />
      )}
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
                  : explore?.()
              }
            >
              {installed.has("flux-sources")
                ? "Open Flux Sources"
                : "Explore Flux Sources"}{" "}
              <ArrowRight size={16} aria-hidden />
            </button>
          </div>
          <details>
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
      {view ? (
        <>
          <h2 className="app-section-title">
            {view === "updates" ? "Controller versions" : "Cluster controllers"}
          </h2>
          <p className="hint">
            {view === "updates"
              ? "Check the installed release against the catalog before choosing a version."
              : "Check release ownership and readiness before changing a controller."}
          </p>
        </>
      ) : (
        matches.length > 0 && (
          <h2 className="app-section-title">Controller catalog</h2>
        )
      )}
      <div className="app-directory">
        {matches.map((pkg) => {
          return (
            <section className="app-entry" key={pkg.id}>
              <AppIcon id={pkg.id} />
              <div className="package-name">
                <h3>{pkg.name}</h3>
                {!view && <p>{pkg.description}</p>}
                <small>
                  {states[pkg.state] || pkg.state} · Catalog {pkg.version}
                </small>
              </div>
              <div className="market-actions">
                {!selection &&
                  pkg.state === "detected" &&
                  installed.has(pkg.moduleId) && (
                    <IconButton
                      name={
                        pkg.id === "cert-manager"
                          ? "Open Certificates"
                          : "Open " + pkg.name
                      }
                      icon={<ArrowUpRight />}
                      onClick={() => openModule(pkg.moduleId)}
                    />
                  )}
                <IconButton
                  name={
                    view
                      ? (view === "updates"
                          ? "Check versions of "
                          : "Check status of ") + pkg.name
                      : `Review · View package: ${pkg.name}`
                  }
                  icon={
                    view === "updates" ? (
                      <History />
                    ) : view ? (
                      <Health />
                    ) : (
                      <Info />
                    )
                  }
                  onClick={() => openPackage("controller", pkg.id)}
                />
              </div>
            </section>
          );
        })}
      </div>
      {!groups.length &&
        !registry.busy &&
        (!!entries.length || !!query) &&
        !matches.length &&
        !sources && (
          <div className="empty" role="status">
            {view ? (
              "No controllers detected from this catalog."
            ) : (
              <>
                No matching applications.{" "}
                {clear && (
                  <IconButton
                    name="Clear search"
                    icon={<X />}
                    onClick={clear}
                  />
                )}
              </>
            )}
          </div>
        )}
      {!result.error &&
        !query &&
        view &&
        !entries.length &&
        !groups.length &&
        !registry.busy && (
          <p className="empty">The catalog has no package entries.</p>
        )}
      {selection && !chosen && (
        <p role="alert">
          The selected controller is no longer available.{" "}
          <button onClick={closePackage}>Back to catalog</button>
        </p>
      )}
      {chosen && (
        <Drawer
          title={chosen.name}
          onClose={closePackage}
          footer={
            installed.has(chosen.moduleId) && chosen.id !== "cert-manager" ? (
              <button
                className="primary"
                onClick={() => openModule(chosen.moduleId)}
              >
                Open resource module
              </button>
            ) : undefined
          }
        >
          <div className="market-sheet">
            <div>
              {chosen.id === "cert-manager" ? (
                <div className="controller-project">
                  <img src={certManagerMark} alt="" width="52" height="52" />
                  <div>
                    <p>
                      cert-manager issues and renews TLS certificates for
                      Kubernetes and OpenShift. It stores certificates and
                      private keys in Kubernetes Secrets.
                    </p>
                    <a
                      href="https://cert-manager.io/"
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      cert-manager.io
                    </a>
                  </div>
                </div>
              ) : (
                <p>{chosen.description}</p>
              )}
              <Lifecycle
                key={chosen.id}
                inspect
                detected={chosen.state === "detected"}
                refreshCatalog={() => setRetry((n) => n + 1)}
                id={chosen.id}
                open={
                  installed.has(chosen.moduleId)
                    ? () => openModule(chosen.moduleId)
                    : undefined
                }
              />
            </div>
            <div>
              <h3>Package information</h3>
              {inventory?.packages
                ?.filter(
                  (p) =>
                    p.source === "Bundled" &&
                    p.repository === "controllers" &&
                    p.id === chosen.id,
                )
                .map((p) => (
                  <Pair key={p.digest} name="Architecture">
                    {p.architectures.map((a) => a.toUpperCase()).join(", ") ||
                      "Unspecified"}
                  </Pair>
                ))}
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
            </div>
          </div>
        </Drawer>
      )}
    </>
  );
}
