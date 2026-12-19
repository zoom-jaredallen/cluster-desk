import { applicationName } from "./brand";
import { IconButton } from "./vm-tool-button";
import { chartNames } from "./market-charts";
import { createPortal } from "react-dom";
import { useState, useEffect, useRef } from "react";
import {
  Check,
  Ellipsis,
  ExternalLink,
  LayoutGrid,
  Link2,
  List,
  Pin,
  Plus,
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
  launchOwners,
  uniqueIndex,
  releaseKey,
  releasePage,
  matchesApp,
  type Tile,
  type LinkRecord,
} from "./launch-model";
import { CatalogIcon } from "./market-icon";
import { AppIcon } from "./app-icon";
import "./launcher.css";

type Mode = "options" | "address" | "remove";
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
export default function Launcher({
  namespace,
  apps,
  guided,
  revision,
  url,
  searchTarget,
  retry,
}: {
  namespace: string;
  guided?: boolean;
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

  const [notice, notify] = useState("");
  const [dialog, show] = useState<{ key: string; mode: Mode }>();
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
  const installations = useData<ApplicationOperations>(
    guided ? installationListPath(namespace) : "",
    revision,
    undefined,
    10000,
  );
  const operations = installations.error
    ? []
    : (installations.data?.items ?? []);
  const ownerFor = launchOwners(operations);
  const manualLinks = uniqueIndex(records, (link) => link.key);
  const releases = uniqueIndex(inventory?.items ?? [], releaseKey);
  const launched = new Set<string>();
  const tiles: Tile[] = [];

  for (const [key, a] of releases) {
    if (!a?.uid) continue;
    const manual = manualLinks.get(key);
    const url = launchAddress(manual?.url || a.address);
    if (!url || (namespace && namespace !== a.namespace)) continue;
    const operation = ownerFor(a);
    if (operation === null) continue;
    if (operation) launched.add(operation.id);
    const title = chartNames[a.chart] || a.chart;
    tiles.push({
      key,
      name: operation?.title || (a.name === "desk-" + a.chart ? title : a.name),
      iconDigest: operation?.iconDigest,
      release: a.name,
      icon: a.chart,
      space: a.namespace,
      subtitle:
        operation?.title && a.name !== a.chart
          ? a.namespace + " · " + a.name
          : a.namespace,
      url,
      status: a.status,
      manage: operation ? operationURL(operation) : releasePage(a),
    });
  }
  const privateApps = operations.filter(
    (op) =>
      (!namespace || op.namespace === namespace) &&
      op.uid &&
      !launched.has(op.id) &&
      matchesApp([op.title || "", op.name, op.package.id, op.namespace], query),
  );
  for (const custom of records.filter((a) => a.key.startsWith("shortcut:"))) {
    if (namespace && custom.namespace !== namespace) continue;
    tiles.push({
      ...custom,
      space: custom.namespace || "",
      subtitle: custom.namespace || "",
      icon: "link",
    });
  }
  tiles.sort(
    (a, b) => a.name.localeCompare(b.name) || a.space.localeCompare(b.space),
  );
  const preferred = pins ?? [];
  const byKey = uniqueIndex(tiles, (tile) => tile.key);
  const dock = preferred.flatMap((key) => byKey.get(key) ?? []);
  const results = tiles.filter(
    (t) =>
      (!!query || !preferred.includes(t.key)) &&
      matchesApp([t.name, t.space, t.release || "", t.icon, t.subtitle], query),
  );
  const selected = dialog?.key
    ? byKey.get(dialog.key)
    : blank;
  function persist(key: string, value: string) {
    try {
      const storage =
        key === "app-pins" && isSharedLogin() ? sessionStorage : localStorage;
      storage.setItem(preferenceKey(key), value);
    } catch {
      notify("Your browser blocked saving preferences.");
    }
  }
  function pin(tile: Tile) {
    const current =
      inventory && !inventory.partial && !namespace
        ? preferred.filter((k) => byKey.has(k) || releases.has(k))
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
    if (!record && t.icon === "link" && preferred.includes(t.key)) pin(t);
    save(next);
    search("");
    show(undefined);
    notify(
      record
        ? "Link saved for this tab."
        : t.icon === "link"
          ? "Shortcut removed."
          : "Using the cluster address.",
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
    return (
      <div className="launch-slot" key={t.key}>
        <a
          className="launch-item"
          aria-label={"Open " + label + " in a new tab"}
          href={t.url}
          title={label + " · " + t.url + " · Opens in a new tab"}
          {...newTab}
        >
          {t.iconDigest ? (
            <CatalogIcon digest={t.iconDigest} />
          ) : (
            <AppIcon id={t.icon} />
          )}
          <strong>
            {t.name}
            <ExternalLink size={13} aria-hidden />
          </strong>
          {t.subtitle && <small>{t.subtitle}</small>}
        </a>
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
        <IconButton
          name="Add shortcut"
          icon={<Plus />}
          onClick={() => show({ key: "", mode: "address" })}
        />
        <a
          className="launch-secondary"
          href={"#/marketplace" + namespaced(namespace)}
        >
          <Store size={16} />
          Marketplace
        </a>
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
                    (query ? results : tiles).length === 1 &&
                    !busy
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
      {tiles.length > 0 && (
        <div className="launch-heading">
          <h2>
            {query
              ? "Results"
              : privateApps.length
                ? "Ready to open"
                : "All apps"}{" "}
            <small aria-live="polite">
              {query ? results.length : tiles.length}
            </small>
          </h2>
          <button
            className="launch-view"
            aria-label={list ? "Grid view" : "List view"}
            onClick={() => {
              persist("apps-layout", list ? "grid" : "list");
              layout(!list);
            }}
          >
            {list ? (
              <>
                <LayoutGrid size={16} />
                Grid view
              </>
            ) : (
              <>
                <List size={16} />
                List view
              </>
            )}
          </button>
        </div>
      )}
      <div
        ref={grid}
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
        {!query && dock.length > 0 && (
          <section className="launch-dock" aria-label="Pinned apps">
            <h3>
              <Pin size={15} />
              Pinned
            </h3>
            <div className={list ? "launch-list" : "launch-grid"}>
              {dock.map(tile)}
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
          !privateApps.length &&
          (query || !tiles.length) &&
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
        <div className={list ? "launch-list" : "launch-grid"}>
          {results.map(tile)}
        </div>
      </div>
      {!!privateApps.length && (
        <section
          className="launch-installations"
          aria-label="Marketplace installations"
        >
          <h2>Marketplace installations</h2>
          {privateApps.map((op) => (
            <a
              key={op.id}
              href={operationURL(op)}
              aria-label={`Check access for ${op.title || op.name} · ${op.namespace} · ${operationStatus(op.state)}`}
            >
              <CatalogIcon digest={op.iconDigest} />
              <span>
                <strong>{op.title || op.name}</strong>
                <small>
                  {op.namespace}
                  {op.title && op.name !== op.package.id && " · " + op.name}
                </small>
              </span>
              <span>
                {op.state === "endpointsReady"
                  ? "Check access"
                  : operationStatus(op.state)}
              </span>
            </a>
          ))}
        </section>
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
      {dialog && selected && (
        <LaunchDialog
          tile={selected}
          mode={dialog.mode}
          manual={manualLinks.get(selected.key) ?? undefined}
          close={() => show(undefined)}
          change={change}
          pin={pin}
          pinned={preferred.includes(selected.key)}
        />
      )}
    </section>
  );
}

function LaunchDialog({
  tile: t,
  mode,
  manual,
  close,
  change,
  pin,
  pinned,
}: {
  tile: Tile;
  mode: Mode;
  manual?: LinkRecord;
  close: () => void;
  change: (t: Tile, r?: LinkRecord) => void;
  pin: (t: Tile) => void;
  pinned: boolean;
}) {
  const [step, setStep] = useState<Mode | "review">(mode);
  const [name, setName] = useState(t.name);
  const [raw, setRaw] = useState(manual?.url || t.url);
  const [error, fail] = useState("");
  const url = launchAddress(raw.trim());
  const custom = !t.key || t.icon === "link";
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
            <AppIcon id={t.icon} />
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
              <a className="launch-primary" href={t.url} {...newTab}>
                Open {t.name} <ExternalLink size={16} />
              </a>
            )}
            <button onClick={() => pin(t)}>
              <Pin size={16} />
              {pinned ? "Unpin" : "Pin to top"}
            </button>
            {(custom || t.release) && (
              <button onClick={() => setStep("address")}>
                <Link2 size={16} />
                {t.url ? "Edit launch address" : "Set up access"}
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
              <button onClick={() => change(t)}>Use cluster address</button>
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
