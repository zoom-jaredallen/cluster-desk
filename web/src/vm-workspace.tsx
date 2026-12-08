import { useProfile } from "./desk-profile";
import {
  useLayoutEffect,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import {
  ArrowLeft,
  Bookmark,
  Boxes,
  ChevronDown,
  ChevronRight,
  Columns3,
  Folder,
  Maximize2,
  Monitor,
  Moon,
  PanelLeft,
  PanelRight,
  Server,
  Sun,
  Tag,
} from "lucide-react";
import type { Snapshot, VM } from "./model";
import { Drawer, Status } from "./components";
import { Catalog, type Selection } from "./catalog";
import { FluxMark } from "./git-vm";
import { VMToolbar } from "./vm-toolbar";
import {
  guestURL,
  listURL,
  panes,
  placement,
  query,
  selected,
  type Pane,
} from "./vm-route";
import "./vm-workspace.css";

const columns = [
  "arch",
  "node",
  "guest",
  "application",
  "address",
  "compute",
  "disks",
];
const names = [
  "Host architecture",
  "Host node",
  "Guest architecture",
  "Application",
  "IP addresses",
  "Configured compute",
  "Disk count",
];
const group = (v: VM, node: boolean) =>
  node ? v.node || "Unassigned" : v.namespace;
const app = (v: VM) => v.application || "Ungrouped";
function read<T>(key: string, initial: T): T {
  try {
    return JSON.parse(localStorage.getItem(key) || "null") ?? initial;
  } catch {
    return initial;
  }
}
function save(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}
function browse(changes: Record<string, string>, q = query()) {
  for (const [k, v] of Object.entries({ ...changes, page: "" }))
    if (v) q.set(k, v);
    else q.delete(k);
  return listURL(q);
}
export function VMCrumbs() {
  const path = location.hash;
  useEffect(() => {
    const el = document.querySelector<HTMLElement>(".guest-crumbs");
    if (el) el.scrollLeft = el.scrollWidth;
  }, [path]);
  const q = query(),
    name = q.get("vm"),
    ns = q.get("target") || q.get("namespace"),
    branch = q.get("branch"),
    app = q.get("applicationGroup");
  return (
    <>
      <a href={browse({ branch: "", applicationGroup: "" })}>
        Virtual machines
      </a>
      {branch && (
        <>
          <ChevronRight size={14} />
          <a href={browse({ applicationGroup: "" })}>{branch}</a>
        </>
      )}
      {app && (
        <>
          <ChevronRight size={14} />
          <a href={listURL()}>{app}</a>
        </>
      )}
      {name && (
        <>
          {ns && ns !== branch && (
            <>
              <ChevronRight size={14} />
              <a href={"#/vms?" + new URLSearchParams({ namespace: ns })}>
                {ns}
              </a>
            </>
          )}
          <ChevronRight size={14} />
          <a
            href={guestURL({
              name,
              namespace: ns || "",
              uid: q.get("uid") || "",
            })}
          >
            {name}
          </a>
          <ChevronRight size={14} />
          <span aria-current="page">
            {panes.find((x) => x === q.get("pane")) || "Overview"}
          </span>
        </>
      )}
    </>
  );
}
export function Theme() {
  const { profile, change } = useProfile();
  const [dark, set] = useState(() =>
    profile ? !!profile.dark : read("clusterdesk.vm.dark", false),
  );
  useEffect(() => {
    document.documentElement.classList.toggle("vm-dark", dark);
    return () => document.documentElement.classList.remove("vm-dark");
  }, [dark]);
  return (
    <button
      aria-label={dark ? "Use light theme" : "Use dark theme"}
      title="VM colour theme"
      onClick={() => {
        profile ? change({ dark: !dark }) : save("clusterdesk.vm.dark", !dark);
        set(!dark);
      }}
    >
      {dark ? <Sun size={17} /> : <Moon size={17} />}
    </button>
  );
}
function Tree({ rows, close }: { rows: VM[]; close: () => void }) {
  const q = query(),
    node = q.get("lens") === "node",
    branch = q.get("branch"),
    g = q.get("applicationGroup");
  const [search, set] = useState(""),
    [limit, more] = useState(60),
    [expanded, expand] = useState<string[]>([]);
  const groups = new Map<string, VM[]>();
  for (const v of rows) {
    const k = group(v, node);
    if (
      search &&
      ![v.name, v.namespace, k, app(v)]
        .join(" ")
        .toLowerCase()
        .includes(search.toLowerCase())
    )
      continue;
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k)!.push(v);
  }
  const leaves = (a: VM[]) =>
    a.slice(0, 60).map((v) => (
      <a
        className="vm-leaf"
        key={v.uid || v.namespace + "/" + v.name}
        href={guestURL(v)}
      >
        <Monitor size={14} />
        {v.name}
        {node && <small>{v.namespace}</small>}
      </a>
    ));
  return (
    <aside className="vm-tree" aria-label="VM inventory explorer">
      <div className="vm-line">
        <h2>Inventory</h2>
        <button aria-label="Collapse inventory" onClick={close}>
          <PanelLeft size={16} />
        </button>
      </div>
      <div className="vm-switch">
        {["Namespace", "Node"].map((t) => (
          <a
            key={t}
            aria-current={node === (t === "Node") ? "true" : undefined}
            href={browse({
              lens: t.toLowerCase(),
              branch: "",
              applicationGroup: "",
            })}
          >
            {t}
          </a>
        ))}
      </div>
      <input
        type="search"
        aria-label="Search inventory tree"
        placeholder="Find a group or VM"
        value={search}
        onChange={(e) => {
          set(e.target.value);
          more(60);
        }}
      />
      <a
        href={browse({ branch: "", applicationGroup: "" })}
        aria-current={!branch ? "true" : undefined}
      >
        <Boxes size={16} />
        All in scope <small>{rows.length}</small>
      </a>
      {[...groups.keys()]
        .sort()
        .slice(0, limit)
        .map((k) => {
          const a = groups.get(k)!,
            open = expanded.includes(k) || branch === k || !!search;
          const apps = new Map<string, VM[]>();
          for (const v of a) {
            const label = app(v);
            if (!apps.has(label)) apps.set(label, []);
            apps.get(label)!.push(v);
          }
          return (
            <div key={k}>
              <div className="vm-branch">
                <button
                  aria-label={"Toggle " + k}
                  aria-expanded={open}
                  onClick={() => {
                    if (k === branch)
                      location.hash = browse({
                        branch: "",
                        applicationGroup: "",
                      });
                    set("");
                    expand(
                      open ? expanded.filter((x) => x !== k) : [...expanded, k],
                    );
                  }}
                >
                  {open ? (
                    <ChevronDown size={14} />
                  ) : (
                    <ChevronRight size={14} />
                  )}
                </button>
                <a
                  href={browse({ branch: k, applicationGroup: "" })}
                  aria-current={branch === k && !g ? "true" : undefined}
                >
                  {node ? <Server size={15} /> : <Folder size={15} />}
                  {k}
                  <small>{a.length}</small>
                </a>
              </div>
              {open &&
                (node
                  ? leaves(a)
                  : [...apps]
                      .sort(([a], [b]) => a.localeCompare(b))
                      .slice(0, limit)
                      .map(([label, items]) => (
                        <div key={label}>
                          <a
                            className="vm-app"
                            aria-current={
                              branch === k && label === g ? "true" : undefined
                            }
                            href={browse({
                              branch: k,
                              applicationGroup: label,
                            })}
                          >
                            <Tag size={14} />
                            {label}
                            <small>{items.length}</small>
                          </a>
                          {((branch === k && g === label) || !!search) &&
                            leaves(items)}
                        </div>
                      )))}
              {open && (node ? a.length > 60 : apps.size > limit) && (
                <small>Search to narrow this group or open its table.</small>
              )}
            </div>
          );
        })}
      {groups.size > limit && (
        <button onClick={() => more(limit + 60)}>Show more groups</button>
      )}
      {!groups.size && <p>No matching groups.</p>}
      <p className="hint">
        {node
          ? "Current placement. Unassigned guests have no reported host."
          : "Applications use app.kubernetes.io/name or app. Groups do not change permissions."}
      </p>
    </aside>
  );
}
type View = { name: string; url: string; cols: string[] };
type Props = {
  admin: boolean;
  listKey: string;
  s: Snapshot;
  actor: string;
  pick: (x: Selection) => void;
  canManage: (ns: string) => boolean;
  refresh: () => void;
  panel: (vm: VM, pane: Pane) => ReactNode;
};
export function VMWorkspace({
  admin,
  listKey,
  s,
  actor,
  pick,
  canManage,
  refresh,
  panel,
}: Props) {
  const q = query(),
    node = q.get("lens") === "node",
    branch = q.get("branch"),
    g = q.get("applicationGroup"),
    inspect = q.get("inspect") === "1",
    v = selected(q, s.vms),
    pane = panes.find((x) => x === q.get("pane")) || "Overview";
  const rows = s.vms.filter(
    (x) => (!branch || group(x, node) === branch) && (!g || app(x) === g),
  );
  const { profile, change } = useProfile();
  const [tree, toggle] = useState(() =>
      profile
        ? (profile.tree ?? window.innerWidth > 940)
        : read("clusterdesk.vm.tree", window.innerWidth > 940),
    ),
    [selection, setSelection] = useState<VM[]>([]),
    [drawer, show] = useState(""),
    [term, search] = useState(""),
    [name, setName] = useState(""),
    [error, fail] = useState("");
  const key = "clusterdesk.views." + actor;
  const [views, setViews] = useState<View[]>(() => {
    const a = profile ? profile.views : read<View[]>(key, []);
    return Array.isArray(a)
      ? a.filter(
          (x) =>
            x &&
            typeof x.name === "string" &&
            typeof x.url === "string" &&
            x.url.startsWith("#/vms") &&
            Array.isArray(x.cols),
        )
      : [];
  });
  const [cols, setCols] = useState(() => {
    if (profile)
      return profile.columns.length
        ? profile.columns
        : ["arch", "node", "guest", "address"];
    const a = read<string[]>(key + ".columns", [
      "arch",
      "node",
      "guest",
      "address",
    ]);
    return Array.isArray(a) ? a : columns;
  });
  const [compact, setCompact] = useState(() =>
    profile ? !!profile.dense : read("clusterdesk.vm.dense", false),
  );
  const scroll = useRef(0),
    was = useRef(false),
    previous = useRef("");
  useLayoutEffect(() => {
    const detail = !!q.get("vm");
    if (detail !== was.current) {
      if (detail) scroll.current = window.scrollY;
      window.scrollTo(0, detail ? 0 : scroll.current);
      was.current = detail;
      if (!detail && previous.current)
        document
          .querySelector<HTMLElement>(
            '[data-guest="' + CSS.escape(previous.current) + '"]',
          )
          ?.focus({ preventScroll: true });
    }
    previous.current = v?.uid || "";
    show("");
  }, [location.hash]);
  function setTree(x: boolean) {
    toggle(x);
    profile ? change({ tree: x }) : save("clusterdesk.vm.tree", x);
  }
  function store(a: View[]) {
    if (profile) change({ views: a });
    else if (!save(key, a)) {
      fail("Browser storage unavailable.");
      return;
    }
    setViews(a);
    setName("");
    fail("");
  }
  function choose(a: string[]) {
    setCols(a);
    profile ? change({ columns: a }) : save(key + ".columns", a);
  }
  const filtered = rows.filter((x) =>
    (x.namespace + " " + x.name + " " + x.node)
      .toLowerCase()
      .includes(term.toLowerCase()),
  );
  const list = (
    <>
      <div className="vm-options">
        {!tree && (
          <button onClick={() => setTree(true)}>
            <PanelLeft size={16} />
            Inventory
          </button>
        )}
        <span>
          {rows.length} in view ·{" "}
          {rows.filter((x) => x.status === "Running").length} running
        </span>
        <button onClick={() => show("Saved views")}>
          <Bookmark size={16} />
          Views
        </button>
        <button onClick={() => show("Columns")}>
          <Columns3 size={16} />
          Columns
        </button>
        <button
          disabled={!rows.length}
          onClick={() =>
            (location.hash = guestURL(
              selection.find((x) => rows.some((r) => r.uid === x.uid)) ||
                rows[0],
              "Overview",
              true,
            ))
          }
        >
          <PanelRight size={16} />
          Inspector
        </button>
      </div>
      <Catalog
        key={listKey}
        page="vms"
        s={{ ...s, vms: rows }}
        items={[]}
        select={pick}
        canManage={canManage}
        refresh={refresh}
        fleet={{ admin, selection, setSelection, cols, inventory: s.vms }}
      />
      {drawer && (
        <Drawer title={drawer} onClose={() => show("")}>
          {drawer === "Columns" ? (
            <>
              <label className="vm-check">
                <input
                  type="checkbox"
                  checked={compact}
                  onChange={(e) => {
                    setCompact(e.target.checked);
                    profile
                      ? change({ dense: e.target.checked })
                      : save("clusterdesk.vm.dense", e.target.checked);
                  }}
                />
                Compact rows
              </label>
              <h3>Visible columns</h3>
              {columns.map((k, j) => (
                <label className="vm-check" key={k}>
                  <input
                    type="checkbox"
                    checked={cols.includes(k)}
                    onChange={(e) =>
                      choose(
                        e.target.checked
                          ? [...cols, k]
                          : cols.filter((x) => x !== k),
                      )
                    }
                  />
                  {names[j]}
                </label>
              ))}
            </>
          ) : (
            <>
              <p>
                Save scope, grouping, filters, sort order and columns in this
                browser.
              </p>
              <label>
                View name
                <input
                  maxLength={60}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <button
                className="primary"
                disabled={
                  !name.trim() ||
                  views.some((x) => x.name === name.trim()) ||
                  views.length >= 50
                }
                onClick={() =>
                  store([...views, { name: name.trim(), url: listURL(), cols }])
                }
              >
                Save current view
              </button>
              {error && <p role="alert">{error}</p>}
              {views.map((x) => (
                <div key={x.name} className="vm-line">
                  <a
                    href={x.url}
                    onClick={() => {
                      choose(x.cols);
                      show("");
                    }}
                  >
                    {x.name}
                  </a>
                  <button onClick={() => store(views.filter((y) => y !== x))}>
                    Remove
                  </button>
                </div>
              ))}
            </>
          )}
        </Drawer>
      )}
    </>
  );
  const picker = (
    <aside className="vm-picker">
      <h2>Virtual machines</h2>
      <input
        type="search"
        aria-label="Search inspector"
        placeholder="Name, namespace or host"
        value={term}
        onChange={(e) => search(e.target.value)}
      />
      {filtered.slice(0, 100).map((x) => (
        <a
          key={x.uid || x.name}
          aria-current={x.uid === v?.uid ? "true" : undefined}
          href={guestURL(x, pane, true)}
        >
          <Monitor size={16} />
          <span>
            {x.name}
            <small>
              {x.namespace} · {x.guestArch?.toUpperCase() || "Unknown"} ·{" "}
              {x.status}
            </small>
          </span>
        </a>
      ))}
      {filtered.length > 100 && <small>Showing 100. Narrow the search.</small>}
    </aside>
  );
  return (
    <div className={"vm-shell" + (compact ? " vm-dense" : "")}>
      {inspect
        ? picker
        : tree && <Tree rows={s.vms} close={() => setTree(false)} />}
      <div className="vm-body">
        {!q.get("vm") ? (
          list
        ) : !v ? (
          <section className="panel vm-card">
            <p role="alert">
              The selected VM is no longer available under that identity. Select
              a VM from the current inventory.
            </p>
            <a href={listURL()}>Back to virtual machines</a>
          </section>
        ) : (
          <article key={v.uid} className="vm-detail">
            <div className="vm-line">
              <a href={listURL()}>← Virtual machines</a>
              <a href={guestURL(v, pane, !inspect)}>
                {inspect ? <Maximize2 size={16} /> : <PanelRight size={16} />}
                {inspect ? " Full page" : " Inspector"}
              </a>
            </div>
            <div className="vm-title">
              <h1>{v.name}</h1>
              <FluxMark owner={v.fluxOwner} />
              <Status value={v.status} />
            </div>
            <p>
              {v.namespace} ·{" "}
              {v.guestArch?.toUpperCase() || "Unknown architecture"} ·{" "}
              {v.node || "Unassigned"}
            </p>
            <VMToolbar
              disks={s.disks}
              admin={admin}
              single
              selection={[v]}
              inventory={s.vms}
              canManage={canManage}
              clear={() => setSelection([])}
              refresh={refresh}
            >
              <nav className="vm-tabs" aria-label="VM sections">
                {panes.map((t) => (
                  <a
                    key={t}
                    aria-current={t === pane ? "page" : undefined}
                    href={guestURL(v, t, inspect)}
                  >
                    {t}
                  </a>
                ))}
              </nav>
              {["Overview", "Hardware"].includes(pane) && v.node && (
                <p className="vm-advice">{placement(v, s.nodes)}</p>
              )}
              <div key={pane} className="vm-content">
                {panel(v, pane)}
              </div>
            </VMToolbar>
          </article>
        )}
      </div>
    </div>
  );
}
