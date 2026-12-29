import {
  createContext,
  useContext,
  useCallback,
  useMemo,
  useState,
  useEffect,
  useRef,
  type ReactNode,
} from "react";
import {
  Search,
  Star,
  X,
  ArrowRight,
  History,
  Trash2,
  CornerDownLeft,
  Layers3,
} from "lucide-react";
import { type Page, type Snapshot, type ModuleList, namespaced } from "./model";
import type {
  CertificateList,
  StorageClaimList,
  ManagedList,
  Favourite,
} from "./api/generated";
import { useData } from "./use-data";
import { pageURL } from "./resource-route";
import { scopeURL } from "./access";
import { useBrand } from "./brand";
import { useProfile } from "./desk-profile";
import { useTab } from "./tab-memory";
import { isSharedLogin } from "./preference-key";
import { InventoryFavourites } from "./inventory-favourites";
import {
  directory,
  identity,
  label,
  matches,
  searchIndex,
  pagesIn,
  split,
  type Destination,
  type Hit,
} from "./navigation";
import { ToolButton } from "./vm-tool-button";
import { type ActiveDirectory, DirectoryReport, VisitedResource } from "./visited-resource";
import "./desk-navigation.css";

type Props = {
  page: Page;
  ns: string;
  groups: Record<string, Destination[]>;
  inventory?: Snapshot;
  workloads?: ModuleList;
  workloadDetail?: ModuleList;
  revision: number;
  readScope: string;
  enabled: boolean;
  actions: Hit[];
  children: ReactNode;
};
const personal = (page: Page) => page === "recent" || page === "favourites";
function safe(url: string) {
  return (
    /^#\/[a-z][a-z0-9/-]*(\?[^#\\]*)?$/.test(url) &&
    url.length <= 2048 &&
    !Array.from(split(url).q.keys()).some((k) =>
      /token|password|credential|ticket|secretvalue|manifest|command|script|payload|privatekey/i.test(
        k,
      ),
    )
  );
}
function isResource(url: string) {
  const { page, q } = split(url);
  return (
    q.has("vm") ||
    q.has("item") ||
    q.has("claim") ||
    q.has("certificate") ||
    (page === "namespaces" && q.has("namespace"))
  );
}
function recentURL(url: string) {
  const { page, q } = split(url);
  const clean = new URLSearchParams();
  for (const key of [
    "namespace",
    "target",
    "uid",
    "vm",
    "item",
    "itemKind",
    "scope",
    "claim",
    "certificate",
  ]) {
    const value = q.get(key);
    if (value) clean.set(key, value);
  }
  return "#/" + page + "?" + clean;
}
function pageTitle(url: string) {
  const { page, q } = split(url);
  return [
    label(page),
    q.get("target") || q.get("scope") || q.get("namespace"),
    q.get("vm") || q.get("item") || q.get("claim") || q.get("certificate"),
  ]
    .filter(Boolean)
    .join(" / ")
    .slice(0, 150);
}
function useDeskNavigation({
  page,
  ns,
  groups,
  inventory,
  workloads,
  workloadDetail,
  revision,
  readScope,
  enabled,
  actions,
}: Props) {
  const { profile, change, accountLinks, shareLinks, privateFavourites } = useProfile();
  const [local, save] = useTab<Favourite[]>("pins", []);
  const [recent, remember] = useTab<string[]>("recent", []);
  const [track, setTrack] = useTab("remember", true);
  const [open, show] = useState(false);
  const [searchSource, selectSource] = useState("");
  function setOpen(next: boolean) {
    if (!next) selectSource("");
    show(next);
  }
  const [message, report] = useState("");
  const trigger = useRef<HTMLButtonElement>(null);
  const favourites = privateFavourites ?? profile?.favourites ?? local;
  const pages = useMemo(() => pagesIn(groups, ns), [groups, ns]);
  const allowed = useMemo(() => new Set(pages.map(p => p.page)), [pages]);
  const [, redraw] = useState(0);
  useEffect(() => {
    const changed = () => redraw((n) => n + 1);
    window.addEventListener("clusterdesk-view-change", changed);
    return () => window.removeEventListener("clusterdesk-view-change", changed);
  }, []);
  const current = location.hash || "#/dashboard";
  const [verified, reportVisit] = useState("");
  const browsing = enabled && (open || personal(page) || page === "settings");
  const saved = page === "recent" ? recent : favourites.map((f) => f.url);
  const needs = new Set(
    browsing ? saved.filter(isResource).map((u) => split(u).page) : [],
  );
  const requested = (p: Page) =>
    enabled && allowed.has(p) && (needs.has(p) || (open && (searchSource === "*" || searchSource === p)));
  const suffix = namespaced(ns);
  const inv = useData<Snapshot>(
    !inventory && ["vms", "disks", "nodes"].some((p) => requested(p as Page))
      ? "/api/v1/inventory" + suffix
      : "",
    revision,
    readScope,
    12000,
  );
  const apps = useData<ModuleList>(
    !workloads && requested("workloads")
      ? "/api/v1/modules/workloads" + suffix
      : "",
    revision,
    readScope,
    12000,
  );
  const [directoryData, reportDirectory] = useState<ActiveDirectory>();
  const claimURL = "/api/v1/storage/claims" + suffix;
  const certURL = "/api/v1/certificates" + suffix;
  // Only borrow a recent, settled list from this exact page and scope.
  const age = Date.now() - (directoryData?.sampled?.getTime() ?? 0);
  const mounted = age >= 0 && age < 30_000 ? directoryData : undefined;
  const claims = page === "storage" && mounted?.url === claimURL ? mounted.claims : undefined;
  const certificates = page === "certificates" && mounted?.url === certURL ? mounted.certificates : undefined;
  const pvc = useData<StorageClaimList>(
    !claims && requested("storage") ? claimURL : "",
    revision,
    readScope,
    12000,
  );
  const cert = useData<CertificateList>(
    !certificates && requested("certificates") ? certURL : "",
    revision,
    readScope,
    12000,
  );
  const namespaces = useData<ManagedList>(
    requested("namespaces") ? scopeURL : "",
    revision,
    readScope,
    12000,
  );
  const claimList = requested("storage") ? claims ?? pvc.data : undefined;
  const certList = requested("certificates") ? certificates ?? cert.data : undefined;
  const providers = [inv, apps, pvc, cert, namespaces];
  const busy = providers.some((p) => p.busy);
  const incomplete = [
    inv.error || (inventory ?? inv.data)?.warnings?.length
      ? "VM, disk or host data"
      : "",
    apps.error || (workloads ?? apps.data)?.warnings?.length ? "workloads" : "",
    pvc.error || (claimList && claimList.state !== "available") ? "claims" : "",
    cert.error || (certList && certList.state !== "available")
      ? "certificates"
      : "",
    namespaces.error ? "namespaces" : "",
  ].filter(Boolean);
  const partial = incomplete.join(", ");
  const timedOut = providers.some(
    (p) => p.error && /timeout|timed out/i.test(p.error),
  );
  const needsDirectory = browsing || isResource(current);
  const snapshot = inventory ?? inv.data;
  // A single-kind read can identify the open resource for favourites and
  // recent visits. Never present it as a complete search result.
  const workloadList = workloads ?? apps.data ?? (browsing ? undefined : workloadDetail);
  const resources = useMemo(() => needsDirectory
    ? directory(ns, allowed, snapshot, workloadList, claimList, certList, namespaces.data)
    : [], [needsDirectory, ns, allowed, snapshot, workloadList, claimList, certList, namespaces.data]);
  const byKey = useMemo(() => new Map(resources.map(h => [identity(h.url), h])), [resources]);
  const resolve = useCallback((url: string): Hit | undefined => {
    const { page, q } = split(url);
    if (!allowed.has(page) || !safe(url)) return;
    if (
      !isResource(url) &&
      current !== url &&
      ns &&
      page !== "namespaces" &&
      q.get("namespace") !== ns
    )
      return;
    if (isResource(url)) {
      const canonical = new URLSearchParams(q);
      // Legacy links may lack an identity. Only upgrade the open route, never
      // silently redirect a stored identity to a replacement with the same name.
      if (page === "vms" && !canonical.has("target"))
        canonical.set("target", q.get("namespace") ?? "");
      const hit = byKey.get(identity("#/" + page + "?" + canonical));
      if (hit) {
        if (page !== "namespaces") {
          if (ns) canonical.set("namespace", ns);
          else canonical.delete("namespace");
        }
        return { ...hit, url: "#/" + page + "?" + canonical };
      }
      return;
    }
    return {
      page,
      name: pageTitle(url),
      meta: q.size ? "Saved view" : "Page",
      url,
    };
  }, [allowed, current, ns, byKey]);
  const here = resolve(current);
  const active = here?.resource
    ? here
    : resources.find((h) => {
        if (
          h.page !== page ||
          !["storage", "certificates", "namespaces"].includes(page)
        )
          return false;
        const q = split(current).q,
          p = split(h.url).q;
        return (
          !q.has("uid") &&
          [
            "scope",
            "claim",
            "certificate",
            ...(page === "namespaces" ? ["namespace"] : []),
          ].every((k) => p.get(k) === q.get(k))
        );
      });
  const confirmed =
    verified && isResource(current) && split(verified).page === page
      ? verified
      : undefined;
  const pinURL = confirmed ?? active?.url ?? here?.url;
  const visitedURL = confirmed ?? active?.url;
  const last =
    visitedURL && safe(visitedURL) ? recentURL(visitedURL) : undefined;
  useEffect(() => {
    if (!enabled || !track || !last || recent[0] === last) return;
    remember(
      [last, ...recent.filter((u) => identity(u) !== identity(last))].slice(
        0,
        20,
      ),
    );
  }, [last, track, enabled]);
  const pins = new Set(favourites.map((f) => identity(f.url)));
  const pinned = (url: string) => pins.has(identity(url));
  function update(urls: string[], on: boolean) {
    const byIdentity = new Map(favourites.map((f) => [identity(f.url), f]));
    for (const url of urls) {
      if (!on) byIdentity.delete(identity(url));
      else if (safe(url) && allowed.has(split(url).page))
        byIdentity.set(identity(url), { url, name: pageTitle(url) });
    }
    const next = [...byIdentity.values()];
    if (next.length > 100) {
      report(
        "You can keep 100 favourites. Remove a favourite before adding more.",
      );
      return;
    }
    report("");
    if (profile || privateFavourites) change({ favourites: next });
    else save(next);
  }
  useEffect(() => {
    if (!enabled) return;
    function key(e: KeyboardEvent) {
      if (
        e.defaultPrevented ||
        e.isComposing ||
        e.altKey ||
        e.shiftKey ||
        !(e.metaKey || e.ctrlKey) ||
        e.key.toLowerCase() !== "k"
      )
        return;
      if (
        document.querySelector("dialog[open]") ||
        trigger.current?.closest("[inert]") ||
        (e.target instanceof Element &&
          e.target.closest(
            "textarea,[contenteditable=true],.xterm,canvas,[role=application]",
          ))
      )
        return;
      e.preventDefault();
      setOpen(true);
    }
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [enabled]);
  useEffect(() => {
    setOpen(false);
    report("");
  }, [page, ns, enabled]);
  const starred = useMemo(() => favourites.flatMap(f => resolve(f.url) ?? []), [favourites, resolve]);
  const visited = useMemo(() => recent.flatMap(url => resolve(url) ?? []), [recent, resolve]);
  const views = useMemo(() => (profile?.views ?? []).flatMap(v => {
    const hit = resolve(v.url);
    return hit ? [{ ...hit, name: v.name, meta: "Saved VM view" }] : [];
  }), [profile?.views, resolve]);
  return {
    reportVisit,
    page,
    ns,
    groups,
    trigger,
    selectSource,
    open,
    setOpen,
    busy,
    partial,
    timedOut,
    message,
    report,
    starred,
    visited,
    track,
    setTrack,
    remember,
    resolve,
    recent,
    favourites,
    shareLinks,
    accountLinks,
    shared: !!profile && isSharedLogin(),
    pinned,
    update,
    pinURL:
      !personal(page) && page !== "settings" && !page.startsWith("module/")
        ? pinURL
        : undefined,
    reportDirectory,
    views,
    actions,
    resources,
    pages,
  };
}
const Context = createContext<ReturnType<typeof useDeskNavigation> | null>(
  null,
);
const useNav = () => useContext(Context)!;
export function DeskNavigation(props: Props) {
  const nav = useDeskNavigation(props);
  return (
    <Context.Provider value={nav}>
      <VisitedResource.Provider value={nav.reportVisit}>
        <InventoryFavourites.Provider
          value={
            props.enabled
              ? { pinned: nav.pinned, change: nav.update }
              : undefined
          }
        >
          <DirectoryReport.Provider value={nav.reportDirectory}>
            {props.children}
          </DirectoryReport.Provider>
          {nav.message && (
            <div className="desk-feedback" role="alert">
              {nav.message}
              <button onClick={() => nav.report("")}>Dismiss</button>
            </div>
          )}
          {props.enabled && nav.open && <Palette />}
        </InventoryFavourites.Provider>
      </VisitedResource.Provider>
    </Context.Provider>
  );
}
export function Pin() {
  const n = useNav(),
    url = n.pinURL;
  if (!url) return null;
  const pinned = n.pinned(url),
    title = pinned ? "Remove from favourites" : "Add to favourites";
  return (
    <ToolButton
      styleName="shell-icon"
      name={title}
      pressed={pinned}
      description={
        n.accountLinks ? "Saved with this login." : "Saved in this tab."
      }
      run={() => n.update([url], !pinned)}
      icon={<Star size={18} fill={pinned ? "currentColor" : "none"} />}
    />
  );
}
const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K";
export function SearchButton() {
  const brand = useBrand();
  const n = useNav();
  return (
    <button
      ref={n.trigger}
      className="desk-find"
      aria-label={"Search " + brand.name}
      title={"Search " + brand.name + " (" + shortcut + ")"}
      aria-keyshortcuts="Control+K Meta+K"
      aria-haspopup="dialog"
      onClick={() => n.setOpen(true)}
    >
      <Search size={17} />
      <span>Search</span>
      <kbd>{shortcut}</kbd>
    </button>
  );
}
function Palette() {
  const brand = useBrand();
  const n = useNav();
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, set] = useState(""),
    [index, highlight] = useState(0);
  const [kind, filter] = useState("");
  // Local navigation and already loaded inventory are searchable immediately.
  // A section selection is explicit. Debounce only cross-section lookups.
  const selectSource = n.selectSource;
  useEffect(() => {
    if (kind || !query.trim()) {
      selectSource(kind);
      return;
    }
    const timer = window.setTimeout(() => selectSource("*"), 180);
    return () => window.clearTimeout(timer);
  }, [query, kind, selectSource]);
  // Keep both the concatenated choices and their normalised keys local to
  // the dialog. Closing it releases the index even on a resource detail page.
  const { starred, visited, views, actions, resources, pages } = n;
  const indexData = useMemo(() => searchIndex([
    ...starred, ...visited, ...views, ...actions, ...resources, ...pages,
  ]), [starred, visited, views, actions, resources, pages]);
  const hits = useMemo(() => matches(indexData, query, kind), [indexData, query, kind]);
  const position = Math.min(index, hits.length - 1);
  useEffect(() => {
    const d = dialog.current!,
      previous = document.activeElement,
      button = n.trigger.current;
    d.showModal();
    d.querySelector("input")?.focus();
    return () => {
      d.close();
      (previous instanceof HTMLElement &&
      previous !== document.body &&
      previous.isConnected
        ? previous
        : button
      )?.focus({ preventScroll: true });
    };
  }, []);
  useEffect(() => {
    document
      .getElementById("desk-option-" + position)
      ?.scrollIntoView({ block: "nearest" });
  }, [position, query]);
  const close = () => n.setOpen(false);
  function go(hit?: Hit) {
    if (!hit) return;
    close();
    if (hit.run) hit.run();
    else location.hash = hit.url;
  }
  return (
    <dialog
      className="desk-palette"
      ref={dialog}
      aria-label={"Search " + brand.name}
      onCancel={close}
      onClick={(e) => {
        if (e.target === dialog.current) close();
      }}
    >
      <div>
        <div className="find-input">
          <Search />
          <input
            role="combobox"
            aria-label="Search resources and pages"
            placeholder="Search by name, namespace or kind"
            autoComplete="off"
            value={query}
            aria-autocomplete="list"
            aria-expanded="true"
            aria-controls="desk-results"
            aria-activedescendant={
              position >= 0 ? "desk-option-" + position : undefined
            }
            onChange={(e) => {
              set(e.target.value);
              highlight(0);
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Enter") {
                e.preventDefault();
                go(hits[position]);
              }
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                highlight(
                  (position + (e.key === "ArrowDown" ? 1 : -1) + hits.length) %
                    Math.max(1, hits.length),
                );
              }
            }}
          />
          <button aria-label="Close search" onClick={close}>
            <X size={18} />
          </button>
        </div>
        <div className="find-options">
          <span>{n.ns || "All namespaces"}</span>
          <select
            aria-label="Search section"
            value={kind}
            onChange={(e) => {
              filter(e.target.value);
              highlight(0);
              dialog.current?.querySelector("input")?.focus();
            }}
          >
            <option value="">All sections</option>
            {Object.entries(n.groups).map(([group, items]) =>
              items.length ? (
                <optgroup label={group} key={group}>
                  {items.map(({ page }) => (
                    <option value={page} key={page}>
                      {label(page)}
                    </option>
                  ))}
                </optgroup>
              ) : null,
            )}
          </select>
        </div>
        <div className="find-scope" role="status">
          {n.busy
            ? "Searching…"
            : hits.length === 60
              ? "First 60 matches. Refine your search."
              : hits.length + " results"}
          {n.partial && " · Incomplete " + n.partial}
          {n.timedOut && " · Request timed out"}
        </div>
        <div role="listbox" aria-label="Results" id="desk-results">
          {hits.map((h, i) => {
            const Icon =
              Object.values(n.groups)
                .flat()
                .find((d) => d.page === h.page)?.icon ?? Layers3;
            return (
              <div
                role="option"
                key={h.url}
                id={"desk-option-" + i}
                aria-selected={position === i}
                onClick={() => go(h)}
              >
                <Icon size={19} />
                <span>
                  {h.name}
                  <small>{h.meta}</small>
                </span>
                {n.pinned(h.url) && <Star size={15} />}
                <ArrowRight size={15} />
              </div>
            );
          })}
        </div>
        {!hits.length && !n.busy && (
          <p className="find-scope">
            No matching pages or resources in this scope. Try another name or
            change namespace.
          </p>
        )}
        <footer>
          <span>↑ ↓ Move</span>
          <span>
            <CornerDownLeft size={13} /> Open
          </span>
          <span>Esc Close</span>
          <span className="find-coverage">Pages and supported inventories</span>
        </footer>
      </div>
    </dialog>
  );
}
export function Library({ recent = false }: { recent?: boolean }) {
  const n = useNav();
  const urls = recent ? n.recent : n.favourites.map((f) => f.url);
  const outside =
    n.ns &&
    urls.some(
      (u) =>
        !n.resolve(u) &&
        split(u).page !== "namespaces" &&
        split(u).q.get("namespace") !== n.ns,
    );
  return (
    <section className="desk-library panel">
      <div className="library-tools">
        {recent ? (
          <>
            <label>
              <input
                type="checkbox"
                checked={n.track}
                onChange={(e) => {
                  n.setTrack(e.target.checked);
                  if (!e.target.checked) n.remember([]);
                }}
              />{" "}
              Remember up to 20 resources in this tab
            </label>
            <button disabled={!urls.length} onClick={() => n.remember([])}>
              Clear recent
            </button>
          </>
        ) : n.shared ? (
          <div>
            <label>
              <input
                type="checkbox"
                checked={n.accountLinks}
                onChange={(e) => n.shareLinks?.(e.target.checked)}
              />{" "}
              Shared with this login
            </label>
            <p>
              Switch between this tab and the account list. When enabled, new
              favourites and VM views, including names and filters, are visible
              to everyone using this login.
            </p>
          </div>
        ) : (
          <span>
            {urls.length} of 100 favourites{!n.accountLinks && " · This tab"}
          </span>
        )}
      </div>
      {outside && (
        <p className="library-note">
          Some entries use another scope.{" "}
          <a href={pageURL(n.page, "")}>Switch to all namespaces</a> to check
          them.
        </p>
      )}
      {n.partial && (
        <p className="library-note" role="status">
          Some inventories could not be checked. Refresh to try again.
        </p>
      )}
      {!urls.length && (
        <div className="library-empty">
          {recent ? <History /> : <Star />}
          <h2>{recent ? "No recent resources" : "No favourites yet"}</h2>
          <p>
            {recent
              ? "Open a resource to return to it here."
              : "Use the star in the top bar to save a page or resource."}
          </p>
        </div>
      )}
      {urls.map((url, index) => {
        const hit = n.resolve(url);
        // Derive labels locally. A shared list can distinguish filters without
        // publishing their contents in the visible or accessible name.
        const filter = hit && !isResource(url) && split(url).q.get("q");
        const view = filter && "Filtered view " + (index + 1) +
          (n.shared && n.accountLinks ? "" : " · " + (filter.length > 60 ? filter.slice(0, 60) + "…" : filter));
        return (
          <div className="library-item" key={url}>
            {hit ? (
              <a href={hit.url}>
                {hit.name}
                <small>{view || hit.meta}</small>
              </a>
            ) : (
              <span>
                {n.busy ? "Checking access…" : "Unavailable in this scope"}
              </span>
            )}
            <button
              aria-label={"Remove " + (hit?.name ?? "unavailable entry") + (view ? " · " + view : "")}
              title="Remove"
              onClick={() =>
                recent
                  ? n.remember(urls.filter((u) => u !== url))
                  : n.update([url], false)
              }
            >
              <Trash2 size={16} />
            </button>
          </div>
        );
      })}
    </section>
  );
}
