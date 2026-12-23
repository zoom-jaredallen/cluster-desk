import { applicationName } from "./brand";
import {
  GroupEditor,
  Membership,
  RecentApps,
  Section,
  TileMark,
} from "./launch-library";
import { chartNames } from "./market-charts";
import { createPortal } from "react-dom";
import { lazy, Suspense, useState, useEffect, useId, useRef } from "react";
import {
  Check,
  Ellipsis,
  ExternalLink,
  LayoutGrid,
  Link2,
  List,
  Pin,
  FolderPlus,
  Folders,
  ArrowDownAZ,
  History,
  Search,
  Settings2,
  Store,
  Trash2,
} from "lucide-react";
import { PageActions, Drawer } from "./components";
import type { ApplicationOperations, LauncherInventory } from "./api/generated";
import { namespaced } from "./model";
import {
  installationListPath,
  operationStatus,
  operationURL,
} from "./market-intent";
import { useData } from "./use-data";
import { preferenceKey, isSharedLogin } from "./preference-key";
import { useTab } from "./tab-memory";
import {
  launchAddress,
  installationTiles,
  uniqueIndex,
  matchesApp,
  type Tile,
  type Group,
  storedGroups,
  recentLaunches,
  type LinkRecord,
} from "./launch-model";
import "./launcher.css";

const LaunchAccess = lazy(() => import("./launch-access"));

const views = ["My groups", "All apps", "Pinned"];
type Mode = "access" | "groups" | "options" | "address" | "remove";
const blank: Tile = {
  key: "",
  icon: "link",
  space: "",
  name: "",
  subtitle: "",
  url: "",
};
const newTab = { target: "_blank", rel: "noopener noreferrer" };
function read(key: string) {
  try {
    return localStorage.getItem(preferenceKey(key));
  } catch {
    return null;
  }
}
function initialPins(): string[] | null {
  try {
    const value = JSON.parse(
      (isSharedLogin()
        ? sessionStorage.getItem(preferenceKey("app-pins"))
        : read("app-pins")) ?? "null",
    );
    return Array.isArray(value)
      ? value.filter((k) => typeof k === "string").slice(0, 6)
      : null;
  } catch {
    return null;
  }
}
function initialGroups() {
  try {
    return storedGroups(
      JSON.parse(
        (isSharedLogin()
          ? sessionStorage.getItem(preferenceKey("app-groups"))
          : read("app-groups")) ?? "[]",
      ),
    );
  } catch {
    return [];
  }
}
export default function Launcher({
  namespace,
  apps,
  guided,
  canPublish,
  dnsEnabled,
  revision,
  url,
  searchTarget,
  retry,
}: {
  namespace: string;
  guided?: boolean;
  canPublish: (ns: string) => boolean;
  dnsEnabled: boolean;
  revision: number;
  apps: ReturnType<typeof useData<LauncherInventory>>;
  url: string;
  searchTarget: HTMLElement | null;
  retry: () => void;
}) {
  const [query, search] = useState("");

  const [list, layout] = useState(() => read("apps-layout") === "list");
  const [landing, home] = useState(() => read("landing") === "apps");
  const [pins, setPins] = useState(initialPins);

  const [groups, setGroups] = useState(initialGroups);
  const [editor, edit] = useState<Group>();
  const viewId = useId();
  const [tab, choose] = useState(views[0]);
  const [byTime, sort] = useState(false);
  const [history, remember] = useTab<unknown>("app-recents", []);
  const recent = recentLaunches(history);
  function launch(key: string) {
    remember(recentLaunches([{ key, at: Date.now() }, ...recent]));
  }
  function newGroup(key?: string) {
    show(undefined);
    edit({
      id: crypto.getRandomValues(new Uint32Array(4)).join("-"),
      name: "",
      keys: key ? [key] : [],
    });
  }
  function updateGroups(next: Group[]) {
    setGroups(next);
    persist("app-groups", JSON.stringify(next));
    edit(undefined);
    show(undefined);
    choose("My groups");
    search("");
  }
  const [notice, notify] = useState("");
  const [dialog, show] = useState<{ key: string; mode: Mode }>();
  useEffect(() => {
    edit(undefined);
    show(undefined);
  }, [namespace]);
  const [links, save] = useTab<LinkRecord[]>("launch-links", []);
  const input = useRef<HTMLInputElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const busy = !!url && (apps.busy || apps.url !== url);
  const error = apps.url === url ? apps.error : undefined;
  // A pending refresh may still carry the previous destinations.
  const inventory =
    !busy && !error && url && apps.url === url ? apps.data : undefined;
  const directory =
    "#/marketplace?view=directory" +
    (namespace ? "&namespace=" + encodeURIComponent(namespace) : "");
  const records = Array.isArray(links)
    ? links.filter(
        (a) =>
          typeof a?.key === "string" &&
          typeof a.name === "string" &&
          (!a.namespace || typeof a.namespace === "string") &&
          typeof a.url === "string" &&
          launchAddress(a.url),
      )
    : [];
  // Use one authorized snapshot on current servers. If route verification
  // stalls, show verified installation metadata without any launch links.
  const combined = guided ? inventory?.installations : undefined;
  const [slow, setSlow] = useState<{ url: string; revision: number }>();
  const legacy = apps.url === url && apps.data && !apps.data.installations;
  useEffect(() => {
    if (!guided || !busy || legacy) return;
    const timer = window.setTimeout(() => setSlow({ url, revision }), 200);
    return () => window.clearTimeout(timer);
  }, [guided, busy, legacy, url, revision]);
  const fallback = useData<ApplicationOperations>(
    guided && !combined &&
      (!busy || legacy || (slow?.url === url && slow.revision === revision))
      ? installationListPath(namespace)
      : "",
    revision,
    undefined,
    10000,
  );
  const installations = combined
    ? { data: combined, busy: false, error: undefined }
    : fallback;
  const checking =
    !!guided && !combined &&
    (fallback.busy || fallback.url !== installationListPath(namespace));
  const operations =
    !guided || checking || installations.error
      ? []
      : (installations.data?.items ?? []);
  const manualLinks = uniqueIndex(records, (link) => link.key);
  const tiles = installationTiles(
    checking ? [] : (inventory?.items ?? []),
    operations,
    manualLinks,
    namespace,
    {
      chartNames,
      operationURL,
      operationStatus,
      incomplete: !!(
        busy ||
        error ||
        inventory?.partial ||
        installations.error ||
        installations.data?.partial
      ),
    },
  );
  for (const custom of records.filter((a) => a.key.startsWith("shortcut:"))) {
    if (namespace && custom.namespace !== namespace) continue;
    tiles.push({
      key: custom.key,
      name: custom.name,
      url: custom.url,
      space: custom.namespace || "",
      subtitle: custom.namespace || "",
      icon: "link",
    });
  }
  const preferred = pins ?? [];
  const byKey = uniqueIndex(tiles, (tile) => tile.key);
  const dock = preferred.flatMap((key) => byKey.get(key) ?? []);
  const recentTiles = recent.flatMap((r) => {
    const tile = byKey.get(r.key);
    return tile?.url ? [{ ...r, tile }] : [];
  });
  const times = new Map(recent.map((r) => [r.key, r.at]));
  const compare = (a: Tile, b: Tile) =>
    (byTime ? (times.get(b.key) ?? 0) - (times.get(a.key) ?? 0) : 0) ||
    a.name.localeCompare(b.name) ||
    a.space.localeCompare(b.space);
  tiles.sort(compare);
  const showTabs = !query && groups.length > 0;
  const currentTab = query ? "Results" : !groups.length ? "My groups" : tab;
  const separatePins = currentTab === "My groups";
  const grouped = new Set(groups.flatMap((g) => g.keys));
  const results = tiles.filter(
    (t) =>
      (!separatePins || !preferred.includes(t.key)) &&
      matchesApp([t.name, t.space, t.release || "", t.icon, t.subtitle], query),
  );

  const duplicates = new Set<string>(),
    names = new Set<string>();
  for (const tile of tiles) {
    if (names.has(tile.name)) duplicates.add(tile.name);
    names.add(tile.name);
  }
  const selected = dialog?.key ? byKey.get(dialog.key) : blank;
  function persist(key: string, value: string) {
    try {
      const storage =
        (key === "app-pins" || key === "app-groups") && isSharedLogin()
          ? sessionStorage
          : localStorage;
      storage.setItem(preferenceKey(key), value);
    } catch {
      notify("Your browser blocked saving preferences.");
    }
  }
  function pin(tile: Tile) {
    const current =
      inventory &&
      !inventory.partial &&
      !namespace &&
      !checking &&
      !installations.error &&
      !installations.data?.partial
        ? preferred.filter((k) => byKey.has(k))
        : preferred;
    const keys = current.includes(tile.key)
      ? current.filter((k) => k !== tile.key)
      : [...current, tile.key];
    if (keys.length > 6) {
      notify("You can pin up to six apps. Unpin one to make room.");
      show(undefined);
      return;
    }
    persist("app-pins", JSON.stringify(keys));
    setPins(keys);
    notify("");
    show(undefined);
  }
  function change(t: Tile, record?: LinkRecord) {
    const next = records.filter((r) => r.key !== t.key);
    if (record)
      next.push({ ...record, namespace: t.key ? t.space : namespace });
    if (!record && t.key.startsWith("shortcut:")) {
      if (preferred.includes(t.key)) pin(t);
      remember(recent.filter((r) => r.key !== t.key));
      if (grouped.has(t.key))
        updateGroups(
          groups.map((g) => ({
            ...g,
            keys: g.keys.filter((k) => k !== t.key),
          })),
        );
    }
    if (record && !t.key) choose("All apps");
    save(next);
    search("");
    show(undefined);
    notify(
      record
        ? "Link saved for this tab."
        : t.key.startsWith("shortcut:")
          ? "Shortcut removed."
          : "Custom URL removed.",
    );
  }
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (
        e.key === "/" &&
        !dialog &&
        !e.metaKey &&
        !e.ctrlKey &&
        !document.querySelector("dialog[open]") &&
        !(e.target as HTMLElement).closest(
          "input,textarea,select,[contenteditable]",
        )
      ) {
        e.preventDefault();
        input.current?.focus();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [dialog]);
  function tile(t: Tile) {
    const label = t.name + (t.subtitle ? " · " + t.subtitle : "");
    const content = (
      <>
        <TileMark tile={t} />
        <strong>
          {t.name}
          {t.url && <ExternalLink size={13} aria-hidden />}
        </strong>
        {t.subtitle && (list || duplicates.has(t.name)) && (
          <small>{t.subtitle}</small>
        )}
        {t.action && <small className="launch-action">{t.action}</small>}
      </>
    );
    const action = t.action + " for " + label;
    return (
      <div className="launch-slot" key={t.key}>
        {t.url ? (
          <a
            className="launch-item"
            aria-label={"Open " + label + " in a new tab"}
            href={t.url}
            title={label + " · " + t.url + " · Opens in a new tab"}
            onClick={() => launch(t.key)}
            onAuxClick={(e) => {
              if (e.button === 1) launch(t.key);
            }}
            {...newTab}
          >
            {content}
          </a>
        ) : t.setup ? (
          <button
            className="launch-item"
            aria-label={action}
            onClick={() => show({ key: t.key, mode: "access" })}
          >
            {content}
          </button>
        ) : (
          <a className="launch-item" href={t.manage} aria-label={action}>
            {content}
          </a>
        )}
        <button
          className="launch-menu"
          aria-label={"Options for " + label}
          onClick={() => show({ key: t.key, mode: "options" })}
        >
          <Ellipsis />
        </button>
      </div>
    );
  }
  return (
    <section className="launcher" aria-label="Application launcher">
      <PageActions>
        <button
          aria-label="Add shortcut"
          className="launch-shortcut"
          onClick={() => show({ key: "", mode: "address" })}
        >
          <Link2 size={17} />
          <span>Add shortcut</span>
        </button>
        <a
          className="launch-secondary"
          aria-label="Marketplace"
          href={"#/marketplace" + namespaced(namespace)}
        >
          <Store size={16} />
          <span>Marketplace</span>
        </a>
        <button className="primary launch-new" onClick={() => newGroup()}>
          <FolderPlus size={17} />
          New group
        </button>
      </PageActions>
      {searchTarget &&
        createPortal(
          <label>
            <Search size={17} />
            <input
              ref={input}
              type="search"
              value={query}
              aria-label="Search installed apps"
              aria-keyshortcuts="/"
              placeholder="Search apps"
              onChange={(e) => {
                search(e.target.value);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === "ArrowDown") {
                  const first =
                    grid.current?.querySelector<HTMLElement>(".launch-item");
                  if (
                    e.key === "Enter" &&
                    grid.current?.querySelectorAll(".launch-item").length ===
                      1 &&
                    !busy &&
                    !checking
                  )
                    first?.click();
                  else first?.focus();
                  e.preventDefault();
                }
              }}
            />
          </label>,
          searchTarget,
        )}
      {error && (
        <p role="alert">
          Some apps could not be checked. {error}{" "}
          <button onClick={retry}>Retry</button>
        </p>
      )}
      {inventory?.partial && (
        <p role="status">
          Showing a partial inventory. Choose a namespace in the top bar to
          narrow the request.
        </p>
      )}
      {notice && <p role="status">{notice}</p>}
      {installations.error && (
        <p role="alert">
          Application records could not be checked.{" "}
          <button onClick={retry}>Retry</button>
        </p>
      )}
      {installations.data?.partial && (
        <p role="status">
          Some namespaces could not be checked. Select a namespace to retry.
        </p>
      )}
      {!query && !!recentTiles.length && (
        <RecentApps
          rows={recentTiles}
          launch={launch}
          clear={() =>
            remember(namespace ? recent.filter((r) => !byKey.has(r.key)) : [])
          }
        />
      )}
      {(tiles.length > 0 || groups.length > 0) && (
        <div className="launch-heading launch-bar">
          {showTabs ? (
            <div className="launch-tabs" role="tablist" aria-label="App views">
              {views.map((label, index) => (
                <button
                  key={label}
                  id={viewId + "-tab-" + index}
                  role="tab"
                  aria-controls={viewId}
                  aria-selected={tab === label}
                  tabIndex={tab === label ? 0 : -1}
                  onKeyDown={(event) => {
                    const next = {
                      ArrowRight: index + 1,
                      ArrowLeft: index - 1,
                      Home: 0,
                      End: views.length - 1,
                    }[event.key];
                    if (next === undefined) return;
                    event.preventDefault();
                    const target = (next + views.length) % views.length;
                    choose(views[target]);
                    document.getElementById(viewId + "-tab-" + target)?.focus();
                  }}
                  onClick={() => choose(label)}
                >
                  {label}
                </button>
              ))}
            </div>
          ) : (
            <h2>
              {query ? "Results" : "All apps"}{" "}
              <small aria-live="polite">
                {query ? results.length : tiles.length}
              </small>
            </h2>
          )}
          <div className="launch-tools">
            <button
              aria-label={byTime ? "Sort alphabetically" : "Sort by recent use"}
              title={byTime ? "Sort alphabetically" : "Sort by recent use"}
              onClick={() => sort(!byTime)}
            >
              {byTime ? <History size={18} /> : <ArrowDownAZ size={18} />}
            </button>
            <button
              aria-label={list ? "Grid view" : "List view"}
              title={list ? "Grid view" : "List view"}
              onClick={() => {
                persist("apps-layout", list ? "grid" : "list");
                layout(!list);
              }}
            >
              {list ? <LayoutGrid size={17} /> : <List size={18} />}
            </button>
          </div>
        </div>
      )}
      <div
        ref={grid}
        id={viewId}
        role={showTabs ? "tabpanel" : undefined}
        aria-labelledby={
          showTabs ? viewId + "-tab-" + views.indexOf(tab) : undefined
        }
        tabIndex={showTabs ? 0 : undefined}
        onKeyDown={(e) => {
          const items = Array.from(
            grid.current!.querySelectorAll<HTMLElement>(".launch-item"),
          );
          const i = items.indexOf(e.target as HTMLElement);
          if (i < 0) return;
          if (
            !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)
          )
            return;
          e.preventDefault();
          const step = e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 1;
          if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
            if (i + step < 0) input.current?.focus();
            else items[i + step]?.focus();
            return;
          }
          const { top, left } = items[i].getBoundingClientRect();
          const adjacent =
            step > 0 ? items.slice(i + 1) : items.slice(0, i).reverse();
          const row = adjacent
            .find((item) => item.getBoundingClientRect().top !== top)
            ?.getBoundingClientRect().top;
          if (row === undefined) {
            if (step < 0) input.current?.focus();
            return;
          }
          const distance = (el: HTMLElement) =>
            Math.abs(el.getBoundingClientRect().left - left);
          adjacent
            .filter((item) => item.getBoundingClientRect().top === row)
            .sort((a, b) => distance(a) - distance(b))[0]
            ?.focus();
        }}
      >
        {separatePins && dock.length > 0 && (
          <section className="launch-dock" aria-label="Pinned apps">
            <h3>
              <Pin size={15} />
              Pinned
            </h3>
            <div className={list ? "launch-list" : "launch-grid"}>
              {dock.sort(compare).map(tile)}
            </div>
          </section>
        )}
        {(busy || installations.busy) && <p role="status">Checking apps…</p>}
        {(busy ||
          error ||
          inventory?.partial ||
          installations.error ||
          installations.data?.partial) && (
          <a href={directory}>Installed applications</a>
        )}
        {!error &&
          !busy &&
          !installations.busy &&
          !installations.error &&
          !installations.data?.partial &&
          !inventory?.partial &&
          !results.length &&
          (query || (!tiles.length && !groups.length)) &&
          (query ? (
            <p>
              No matching apps.{" "}
              <button
                onClick={() => {
                  search("");
                }}
              >
                Clear search
              </button>
            </p>
          ) : (
            <p>
              No apps to show. Check{" "}
              <a href={directory}>Installed applications</a> or add a shortcut.
            </p>
          ))}
        {currentTab === "Pinned" ? (
          dock.length ? (
            <div className={list ? "launch-list" : "launch-grid"}>
              {dock.sort(compare).map(tile)}
            </div>
          ) : (
            <p>Choose Pin to top in an app’s options to see it here.</p>
          )
        ) : separatePins && groups.length ? (
          <>
            {groups.map((g) => {
              const members = g.keys
                .flatMap((k) => byKey.get(k) ?? [])
                .sort(compare);
              return (
                <Section
                  key={g.id}
                  name={g.name}
                  count={members.length}
                  edit={() => edit(g)}
                >
                  {members.length ? (
                    <div className={list ? "launch-list" : "launch-grid"}>
                      {members.map(tile)}
                    </div>
                  ) : (
                    <button onClick={() => edit(g)}>Add apps</button>
                  )}
                </Section>
              );
            })}
            {results.some((t) => !grouped.has(t.key)) && (
              <Section name="Ungrouped">
                <div className={list ? "launch-list" : "launch-grid"}>
                  {results.filter((t) => !grouped.has(t.key)).map(tile)}
                </div>
              </Section>
            )}
          </>
        ) : (
          <div className={list ? "launch-list" : "launch-grid"}>
            {results.map(tile)}
          </div>
        )}
      </div>
      {editor && (
        <GroupEditor
          group={editor}
          groups={groups}
          tiles={tiles}
          save={updateGroups}
          close={() => edit(undefined)}
        />
      )}
      <label className="launch-home">
        <input
          type="checkbox"
          aria-label="Make Apps the start page"
          checked={landing}
          title={
            landing
              ? "Restore Dashboard as start page"
              : "Make Apps the start page"
          }
          onChange={() => {
            persist("landing", landing ? "dashboard" : "apps");
            home(!landing);
            notify(
              (landing ? "Dashboard" : "Apps") +
                " will open when you visit " +
                applicationName() +
                ".",
            );
          }}
        />
        Use Apps as my start page
      </label>
      {dialog?.mode === "groups" && selected ? (
        <Membership
          tile={selected}
          groups={groups}
          close={() => show(undefined)}
          save={updateGroups}
          create={() => newGroup(selected.key)}
        />
      ) : (
        dialog &&
        selected && (
          <LaunchDialog
            key={selected.key + ":" + (selected.operation?.id ?? "")}
            tile={selected}
            canPublish={canPublish(selected.space)}
            dnsEnabled={dnsEnabled}
            mode={dialog.mode}
            manual={manualLinks.get(selected.key) ?? undefined}
            close={() => show(undefined)}
            change={change}
            launch={launch}
            manageGroups={() => show({ key: selected.key, mode: "groups" })}
            pin={pin}
            pinned={preferred.includes(selected.key)}
          />
        )
      )}
    </section>
  );
}

function LaunchDialog({
  tile: t,
  canPublish,
  dnsEnabled,
  mode,
  manual,
  close,
  change,
  pin,
  launch,
  manageGroups,
  pinned,
}: {
  tile: Tile;
  canPublish: boolean;
  dnsEnabled: boolean;
  mode: Mode;
  manual?: LinkRecord;
  close: () => void;
  change: (t: Tile, r?: LinkRecord) => void;
  pin: (t: Tile) => void;
  launch: (key: string) => void;
  manageGroups: () => void;
  pinned: boolean;
}) {
  const [step, setStep] = useState<Mode | "review">(mode);
  const [name, setName] = useState(t.name);
  const [raw, setRaw] = useState(manual?.url || t.url);
  const [error, fail] = useState("");
  const url = launchAddress(raw.trim());
  const custom = !t.key || t.key.startsWith("shortcut:");
  const manageAccess = canPublish && t.url && t.operation?.state === "endpointsReady" &&
    t.operation.accessKind === "web";
  if (step === "access" && (t.setup || manageAccess))
    return (
      <Suspense fallback={<p role="status">Checking access…</p>}>
        <LaunchAccess
          tile={t}
          close={close}
          canPublish={canPublish}
          dnsEnabled={dnsEnabled}
          address={() => setStep("address")}
        />
      </Suspense>
    );
  const title =
    step === "options"
      ? "App options"
      : step === "remove"
        ? "Remove shortcut?"
        : step === "review"
          ? "Confirm destination"
          : !t.key
            ? "Add shortcut"
            : t.url
              ? "Edit launch address"
              : "Set up access";
  return (
    <Drawer title={title} onClose={close}>
      <div className="launch-options">
        {t.key && (
          <div className="launch-who">
            <TileMark tile={t} />
            <div>
              <strong>{t.name}</strong>
              <small>
                {t.release ? t.space + " / " + t.release : t.subtitle}
                {t.status ? " · " + t.status : ""}
              </small>
            </div>
          </div>
        )}
        {step === "options" ? (
          <>
            {t.url && (
              <a
                className="launch-primary"
                href={t.url}
                onClick={() => launch(t.key)}
                onAuxClick={(e) => {
                  if (e.button === 1) launch(t.key);
                }}
                {...newTab}
              >
                Open {t.name} <ExternalLink size={16} />
              </a>
            )}
            <button onClick={() => pin(t)}>
              <Pin size={16} />
              {pinned ? "Unpin" : "Pin to top"}
            </button>
            <button onClick={manageGroups}>
              <Folders size={16} />
              Manage groups
            </button>
            {manageAccess && (
              <button onClick={() => setStep("access")}>
                <Settings2 size={16} />
                Manage access
              </button>
            )}
            {(custom || t.setup || t.url) && (
              <button onClick={() => setStep(t.setup ? "access" : "address")}>
                <Link2 size={16} />
                {t.url
                  ? "Edit launch address"
                  : t.operation?.accessKind === "client"
                    ? "Connection details"
                    : "Set up access"}
              </button>
            )}
            {custom && (
              <button onClick={() => setStep("remove")}>
                <Trash2 size={16} />
                Remove shortcut
              </button>
            )}
          </>
        ) : step === "remove" ? (
          <>
            <p>
              Only this shortcut will be removed. The service stays in place.
            </p>
            <button className="danger" onClick={() => change(t)}>
              Remove shortcut
            </button>
          </>
        ) : step === "review" && url ? (
          <>
            <strong>{name.trim()}</strong>
            <p>{url}</p>
            <p>
              This link opens {new URL(url).host} in a new tab.{" "}
              {url.startsWith("http:")
                ? "This address uses unencrypted HTTP."
                : ""}
            </p>
            <button onClick={() => setStep("address")}>Edit</button>
            <button
              className="primary"
              onClick={() =>
                change(t, {
                  key:
                    t.key ||
                    "shortcut:" +
                      crypto.getRandomValues(new Uint32Array(4)).join("-"),
                  operationId: t.operation?.id,
                  name: name.trim(),
                  url,
                })
              }
            >
              <Check size={16} />
              Confirm link
            </button>
          </>
        ) : (
          <>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (!url || !name.trim()) {
                  fail(
                    "Enter a name and a full HTTP or HTTPS address without credentials, query parameters, fragments or cluster-only service names.",
                  );
                  return;
                }
                setStep("review");
              }}
            >
              {custom && (
                <label>
                  Name
                  <input
                    required
                    maxLength={48}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                </label>
              )}
              <label>
                Existing web address
                <input
                  type="url"
                  placeholder="https://app.example.com"
                  required
                  value={raw}
                  onChange={(e) => setRaw(e.target.value)}
                  autoComplete="off"
                />
              </label>
              <p>
                Use an address you trust. This shortcut stays in this tab until
                sign-out. It does not publish a service or change permissions.
              </p>
              {error && <p role="alert">{error}</p>}
              <button className="primary">Review link</button>
            </form>
            {manual && !custom && (
              <button onClick={() => change(t)}>Remove custom URL</button>
            )}
          </>
        )}
        {step !== "review" && t.manage && (
          <a href={t.manage}>
            <Settings2 size={16} /> {"Manage installation"}
          </a>
        )}
        <button onClick={close}>Close</button>
      </div>
    </Drawer>
  );
}
