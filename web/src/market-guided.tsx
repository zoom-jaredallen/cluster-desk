import { lazy, useEffect, useRef, useState } from "react";
import { ChevronRight } from "lucide-react";
import { CatalogIcon } from "./market-icon";
import type { ReactNode } from "react";
import type {
  ApplicationPage,
  ApplicationSummary,
  ApplicationDetail,
  ApplicationOperation,
  ApplicationOperations,
  Identity,
} from "./api/generated";
import { useData } from "./use-data";
import { marketParams, marketURL } from "./market-navigation";
import {
  canConfigureApplication,
  installationListPath,
  owner,
  operationStatus,
  samePin,
} from "./market-intent";
import { chartOptions } from "./market-versions";
import { Website } from "./market-website";
import "./market-guided.css";

const loadSetup = () => import("./market-setup");
const GuidedSetup = lazy(() => loadSetup().then(m => ({ default: m.GuidedSetup })));
const OperationView = lazy(() => import("./market-operation").then(m => ({ default: m.OperationView })));

type Props = {
  query: string;
  setQuery: (s: string) => void;
  namespace: string;
  revision: number;
  identity?: Identity;
  journal?: boolean;
  hero?: ReactNode;
  footer?: ReactNode;
};
const source = "/api/v1/marketplace/applications";
function detailURL(pin: ApplicationOperation["package"]) {
  return (
    source +
    "/" +
    [pin.publisher, pin.repository, pin.id, "versions", pin.version]
      .map(encodeURIComponent)
      .join("/") +
    "?digest=" +
    encodeURIComponent(pin.digest)
  );
}
function Recovery({
  op,
  close,
  identity,
  revision,
}: {
  op: ApplicationOperation;
  close: () => void;
  identity?: Identity;
  revision: number;
}) {
  const result = useData<ApplicationDetail>(
    detailURL(op.package),
    revision,
    undefined,
    10000,
  );
  const d = result.data;
  if (result.busy) return <p role="status">Verifying the original package…</p>;
  if (
    result.error ||
    !d ||
    !samePin(d.summary, op.package) ||
    !d.guidance?.profiles.some((p) => p.profile === op.profile)
  ) {
    return (
      <div>
        <p role="alert">
          The original package or profile is unavailable. Recovery is disabled.
        </p>
        <button onClick={close}>Return to history</button>
      </div>
    );
  }
  return (
    <GuidedSetup
      detail={d}
      identity={identity}
      revision={revision}
      namespace={op.namespace}
      unavailable={false}
      close={close}
      recovery={op}
      remember={ignoreOperation}
    />
  );
}
function ignoreOperation() {}
function Journal({ namespace, revision, identity }: Props) {
  const [id, select] = useState(marketParams().get("operation") || "");
  const [recovering, recover] = useState(false);
  const [tick, reload] = useState(0);
  function close() {
    select("");
    recover(false);
    reload((t) => t + 1);
    history.replaceState(history.state, "", marketURL({ operation: "" }));
  }
  const result = useData<ApplicationOperations>(
    installationListPath(namespace),
    revision + tick,
    undefined,
    10000,
  );
  const selected = result.data?.items.find(
    (o) => o.id === id && (!namespace || o.namespace === namespace),
  );
  if (selected && recovering)
    return (
      <Recovery
        op={selected}
        close={close}
        identity={identity}
        revision={revision}
      />
    );
  if (selected)
    return (
      <OperationView
        cluster={identity?.clusterName}
        key={selected.id}
        initial={selected}
        close={close}
        journal
        recover={() => recover(true)}
      />
    );
  if (
    id &&
    result.data &&
    !result.busy &&
    !result.error &&
    !result.data.partial
  )
    return (
      <div>
        <p role="alert">
          This operation is unavailable in the current namespace.
        </p>
        <button onClick={close}>Return to history</button>
      </div>
    );
  return (
    <section className="guide-section" aria-label="Application installations">
      <h2>Application installations{namespace && " in " + namespace}</h2>
      {result.data?.partial && (
        <p role="status">
          Some namespaces could not be checked. Select a namespace to retry.
        </p>
      )}
      {result.error ? (
        <p role="alert">
          {result.error}{" "}
          <button onClick={() => reload((t) => t + 1)}>Retry</button>
        </p>
      ) : !result.data ? (
        <p role="status">Checking installations…</p>
      ) : result.data.items.length ? (
        <div className="guide-list">
          {result.data.items.map((op) => (
            <button
              className="guide-row installation-row"
              key={op.id}
              onClick={() => select(op.id)}
            >
              <CatalogIcon digest={op.iconDigest} />
              <span>
                <strong>{op.title || op.name}</strong>
                <small>
                  {op.namespace}
                  {op.title && op.name !== op.package.id && " · " + op.name}
                  <span className="guide-meta"> · {owner(op.delivery)}</span>
                </small>
              </span>
              <span>{operationStatus(op.state)}</span>
              <ChevronRight aria-hidden />
            </button>
          ))}
        </div>
      ) : (
        !result.data.partial && (
          <p>
            {namespace
              ? "No recorded installations in this namespace."
              : "No Marketplace installations recorded for your account."}
          </p>
        )
      )}
    </section>
  );
}

export default function GuidedCatalog(props: Props) {
  return props.journal ? (
    <div className="guide">
      <Journal {...props} />
    </div>
  ) : (
    <Discover {...props} />
  );
}

function Discover({
  query,
  setQuery,
  revision,
  identity,
  namespace,
  hero,
  footer,
}: Props) {
  const [selected, choose] = useState<ApplicationSummary>();
  const [pin, selectChart] = useState<ApplicationDetail["versions"][number]>();
  const [architecture, filter] = useState("");
  const [category, categorize] = useState(marketParams().get("category") || "");
  const [pages, page] = useState<string[]>([""]);
  const [retry, refresh] = useState(0);
  const [term, search] = useState(query);
  const [last, remember] = useState<ApplicationOperation>();
  const position = useRef<{ y: number; key: string } | undefined>(undefined);
  const list = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const timer = setTimeout(() => {
      if (query !== term) {
        search(query);
        page([""]);
      }
    }, 180);
    return () => clearTimeout(timer);
  }, [query, term]);
  const params = new URLSearchParams({ q: term, limit: "25", signed: "true" });
  if (architecture) params.set("architecture", architecture);
  if (category) params.set("category", category);
  const cursor = pages.at(-1);
  if (cursor) params.set("cursor", cursor);
  const catalog = useData<ApplicationPage>(
    source + "?" + params,
    revision + retry,
    undefined,
    10000,
  );
  const detail = useData<ApplicationDetail>(
    selected ? detailURL(selected) : "",
    revision + retry,
    undefined,
    10000,
  );
  const options = detail.data
    ? chartOptions(detail.data.chartChoices ?? [], detail.data.versions)
    : [];
  const match = pin
    ? options.find((c) => c.digest === pin.digest && c.version === pin.version)
    : options[0];
  const requested =
    selected && match && match.digest !== selected.digest
      ? { ...selected, digest: match.digest, version: match.version }
      : selected;
  const alternate = useData<ApplicationDetail>(
    requested && requested !== selected ? detailURL(requested) : "",
    revision + retry,
    undefined,
    10000,
  );
  const data = catalog.data;
  const stale = term !== query || catalog.busy || !!catalog.error;
  const items = data?.items ?? [];
  const categories = Array.from(
    new Set(
      [
        ...(data?.categories ?? []),
        ...items.flatMap((i) => [...i.categories, ...(i.tags ?? [])]),
        category,
      ].filter(Boolean),
    ),
  ).sort();
  function reset() {
    setQuery("");
    filter("");
    categorize("");
    page([""]);
  }
  function back() {
    selectChart(undefined);
    choose(undefined);
  }
  useEffect(() => {
    if (selected || !position.current || stale) return;
    const saved = position.current;
    const frame = requestAnimationFrame(() => {
      const row = Array.from(
        list.current?.querySelectorAll<HTMLButtonElement>("button[data-id]") ??
          [],
      ).find((el) => el.dataset.id === saved.key);
      window.scrollTo(0, saved.y);
      (row ?? field.current)?.focus({ preventScroll: true });
      position.current = undefined;
    });
    return () => cancelAnimationFrame(frame);
  }, [selected, stale]);
  useEffect(() => {
    if (selected) return;
    function key(e: KeyboardEvent) {
      if (
        e.key === "/" &&
        !e.altKey &&
        !e.metaKey &&
        !e.ctrlKey &&
        !(
          e.target instanceof HTMLInputElement ||
          e.target instanceof HTMLTextAreaElement ||
          e.target instanceof HTMLSelectElement
        )
      ) {
        e.preventDefault();
        (
          document.querySelector<HTMLInputElement>(".app-search-slot input") ??
          field.current
        )?.focus();
      }
    }
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [selected]);
  const key = (item: ApplicationSummary) =>
    [item.publisher, item.repository, item.digest].join("/");
  if (selected && requested)
    return <div className="guide">{details(selected, requested)}</div>;
  function details(
    selected: ApplicationSummary,
    requested: ApplicationSummary,
  ) {
    const d = requested === selected ? detail.data : alternate.data;
    const error =
      detail.error ||
      alternate.error ||
      (pin && !match && detail.data
        ? "The chart choice changed. Reopen this application."
        : "") ||
      (detail.data && !samePin(detail.data.summary, selected)
        ? "The source package changed."
        : "") ||
      catalog.error ||
      (!stale && !items.some((i) => key(i) === key(selected))
        ? "The selected app is no longer in these results. Return and select an app again."
        : "");
    if (
      error ||
      (d &&
        (!samePin(d.summary, requested) ||
          (match &&
            (d.guidance?.chartVersion !== match.chartVersion ||
              d.guidance.chartDigest !== match.chartDigest))))
    )
      return (
        <div className="guide-panel">
          <p role="alert">
            {error || "The package changed. Refresh the catalog."}
          </p>
          <button onClick={back}>Return to results</button>
        </div>
      );
    if (!d)
      return (
        <div>
          <p role="status">Checking the selected package…</p>
          <button onClick={back}>Return to results</button>
        </div>
      );
    return (
      <GuidedSetup
        key={key(requested)}
        selectChart={selectChart}
        detail={d}
        identity={identity}
        namespace={namespace}
        revision={revision}
        unavailable={
          stale || detail.busy || alternate.busy || !!data?.warnings.length
        }
        close={back}
        remember={remember}
      />
    );
  }
  return (
    <>
      {hero}
      <div className="guide market-directory">
        <section className="guide-discover" aria-label="Application catalog">
          <div className="guide-bar">
            <h2>{hero ? "Apps for your cluster" : "Applications"}</h2>
            <div className="guide-filters">
              <label>
                <select
                  aria-label="Category"
                  value={category}
                  onChange={(e) => {
                    categorize(e.target.value);
                    page([""]);
                  }}
                >
                  <option value="">All categories</option>
                  {categories.map((c) => (
                    <option key={c}>{c}</option>
                  ))}
                </select>
              </label>
              <label>
                <select
                  aria-label="Architecture"
                  value={architecture}
                  onChange={(e) => {
                    filter(e.target.value);
                    page([""]);
                  }}
                >
                  <option value="">All architectures</option>
                  <option value="arm64">ARM64</option>
                  <option value="amd64">AMD64</option>
                </select>
              </label>
              {(query || category || architecture) && (
                <button onClick={reset}>Clear filters</button>
              )}
            </div>
          </div>
          {data?.warnings.map((w, i) => (
            <p key={i} className="guide-note" role="alert">
              {w} <button onClick={() => refresh((n) => n + 1)}>Retry</button>
            </p>
          ))}
          {catalog.error ? (
            <div className="guide-note" role="alert">
              {catalog.error}{" "}
              <button
                onClick={() => {
                  if (catalog.status === 409) page([""]);
                  refresh((n) => n + 1);
                }}
              >
                Refresh catalog
              </button>
            </div>
          ) : stale ? (
            <p role="status">Searching the catalog…</p>
          ) : !items.length ? (
            <p role="status">
              {query || category || architecture
                ? "No matching applications. Change your search or clear filters."
                : "No signed applications are available. Check Repositories."}
            </p>
          ) : (
            <div ref={list} className="market-shelf">
              {items.map((item, index) => {
                const open = () => {
                  position.current = { key: key(item), y: window.scrollY };
                  // Start the chunk alongside the detail read. React handles load errors on render.
                  void loadSetup().catch(() => {});
                  choose(item);
                };
                const tags = [
                  ...new Set([...item.categories, ...(item.tags ?? [])]),
                ];
                const canInstall = canConfigureApplication(identity);
                return (
                  <article className="market-offer" key={key(item)}>
                    <button
                      type="button"
                      className="market-title"
                      data-id={key(item)}
                      aria-label={"View " + item.title}
                      aria-describedby={"offer-" + index}
                      onClick={open}
                    >
                      <CatalogIcon digest={item.iconDigest} />
                      <strong>
                        {item.blocked
                          ? item.title.replace(/ \(pending\)$/i, "")
                          : item.title}
                      </strong>
                    </button>
                    {item.blocked ? (
                      <small className="market-pending">Pending</small>
                    ) : (
                      <button
                        type="button"
                        className="market-install"
                        aria-label={
                          (canInstall ? "Install " : "Details for ") +
                          item.title
                        }
                        onClick={open}
                      >
                        {canInstall ? "Install" : "Details"}
                      </button>
                    )}
                    <div className="market-copy">
                      <p id={"offer-" + index}>
                        {item.description ||
                          item.publisher + " / " + item.repository}
                      </p>
                      <div className="market-links">
                        <Website url={item.website} />
                        <small>{tags.join(" · ")}</small>
                      </div>
                      {item.blocked && <small>{item.blocked}</small>}
                      {last && samePin(last.package, item) && (
                        <small>
                          {last.namespace} · {operationStatus(last.state)}
                        </small>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
          {(!hero || pages.length > 1 || data?.nextCursor) && (
            <div className="guide-bar">
              <p role="status">
                Page {pages.length} · {items.length}{" "}
                {items.length === 1 ? "app" : "apps"}
                {data?.verifiedAt
                  ? " · Verified " + new Date(data.verifiedAt).toLocaleString()
                  : ""}
              </p>
              {(pages.length > 1 || data?.nextCursor) && (
                <div className="guide-actions">
                  <button
                    disabled={stale || pages.length < 2}
                    onClick={() => page((p) => p.slice(0, -1))}
                  >
                    Previous
                  </button>
                  <button
                    disabled={stale || !data?.nextCursor}
                    onClick={() => page((p) => [...p, data!.nextCursor!])}
                  >
                    Next
                  </button>
                </div>
              )}
            </div>
          )}
        </section>
      </div>
      {footer}
    </>
  );
}
