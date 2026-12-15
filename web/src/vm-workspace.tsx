import { IconButton } from "./vm-tool-button";
import { withTableDefaults } from "./table-presentation";
import { preferenceKey, isSharedLogin } from "./preference-key";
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
  LayoutDashboard,
  SquareTerminal,
  Cpu,
  Globe,
  History,
  Activity,
  Settings2,
  TriangleAlert,
  Info,
  Bookmark,
  Boxes,
  ChevronDown,
  ChevronRight,
  Folder,
  Maximize2,
  Monitor,
  PanelLeft,
  PanelRight,
  Server,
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

const sectionIcons = {
  Overview: LayoutDashboard,
  Console: SquareTerminal,
  Hardware: Cpu,
  Network: Globe,
  Recovery: History,
  Events: Activity,
  Settings: Settings2,
};
function HostAdvice({ vm, nodes }: { vm: VM; nodes: Snapshot["nodes"] }) {
  const arch = vm.hostArch || vm.guestArch;
  const single =
    arch &&
    nodes.some((n) => n.name === vm.node) &&
    !nodes.some((n) => n.name !== vm.node && n.arch === arch);
  return (
    <div className={"vm-advice" + (single ? " host-warning" : "")}>
      {single ? <TriangleAlert size={20} /> : <Info size={19} />}
      <div>
        {single && <strong>Single visible {arch.toUpperCase()} host</strong>}
        {single
          ? "Plan for an interruption before draining this node."
          : placement(vm, nodes)}
      </div>
    </div>
  );
}
const defaultColumns = ["arch", "node", "guest", "address"];
const group = (v: VM, node: boolean) =>
  node ? v.node || "Unassigned" : v.namespace;
const app = (v: VM) => v.application || "Ungrouped";
function read<T>(key: string, initial: T, tab = false): T {
  try {
    return (
      JSON.parse(
        (tab ? sessionStorage : localStorage).getItem(key) || "null",
      ) ?? initial
    );
  } catch {
    return initial;
  }
}
function save(key: string, value: unknown, tab = false) {
  try {
    (tab ? sessionStorage : localStorage).setItem(key, JSON.stringify(value));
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
        ? (profile.tree ?? false)
        : read(preferenceKey("tree"), read("clusterdesk.vm.tree", false)),
    ),
    [selection, setSelection] = useState<VM[]>([]),
    [drawer, show] = useState(""),
    [term, search] = useState(""),
    [name, setName] = useState(""),
    [error, fail] = useState("");
  const legacyKey = "clusterdesk.views." + actor;
  const key = preferenceKey("views");
  const [views, setViews] = useState<View[]>(() => {
    const a = profile
      ? profile.views
      : read<View[]>(
          key,
          isSharedLogin() ? [] : read<View[]>(legacyKey, []),
          isSharedLogin(),
        );
    return Array.isArray(a)
      ? a.filter(
          (x) =>
            x &&
            typeof x.name === "string" &&
            typeof x.url === "string" &&
            /^#\/vms(?:\?|$)/.test(x.url) &&
            Array.isArray(x.cols),
        )
      : [];
  });
  const [cols, setCols] = useState(() => {
    if (profile)
      return profile.columns.length ? profile.columns : defaultColumns;
    const a = read<string[]>(
      key + ".columns",
      read(legacyKey + ".columns", defaultColumns),
    );
    return Array.isArray(a) ? a : defaultColumns;
  });
  const [compact, setCompact] = useState(() =>
    profile
      ? !!profile.dense
      : read(preferenceKey("dense"), read("clusterdesk.vm.dense", false)),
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
    profile ? change({ tree: x }) : save(preferenceKey("tree"), x);
  }
  function store(a: View[]) {
    if (profile) change({ views: a });
    else if (!save(key, a, isSharedLogin())) {
      fail("Browser storage unavailable.");
      return;
    }
    setViews(a);
    setName("");
    fail("");
  }
  function choose(visible: string[], dense = compact) {
    // An empty profile column array means the legacy defaults.
    const columns = visible.length ? visible : ["name", "status"];
    setCols(columns);
    setCompact(dense);
    if (profile) change({ columns, dense });
    else {
      save(key + ".columns", columns);
      save(preferenceKey("dense"), dense);
    }
  }
  const filtered = rows.filter((x) =>
    (x.namespace + " " + x.name + " " + x.node)
      .toLowerCase()
      .includes(term.toLowerCase()),
  );
  const running = rows.filter((x) => x.status === "Running");
  const arm = running.filter(
    (x) => x.hostArch?.toLowerCase() === "arm64",
  ).length;
  const amd = running.filter(
    (x) => x.hostArch?.toLowerCase() === "amd64",
  ).length;
  const other = running.length - arm - amd;
  const widthKey = preferenceKey(inspect ? "pickerWidth" : "explorerWidth");
  const [widths, resize] = useState<Record<string, number>>({});
  const stored =
    widths[widthKey] ?? read<number>(widthKey, inspect ? 300 : 248, true);
  const width = Number.isFinite(stored)
    ? Math.max(210, Math.min(480, stored))
    : 248;
  function setWidth(value: number) {
    const next = Math.max(210, Math.min(480, Math.round(value)));
    resize({ ...widths, [widthKey]: next });
    save(widthKey, next, true);
  }
  const preview =
    selection.length === 1
      ? rows.find((row) => row.uid === selection[0].uid)
      : undefined;
  const list = (
    <>
      <div className="vm-options">
        <span aria-label="Running VM placement">
          Running by host · ARM64 {arm} · AMD64 {amd}
          {other > 0 ? " · Unknown " + other : ""}
        </span>
        {!tree && (
          <IconButton
            name="Explorer"
            icon={<PanelLeft />}
            onClick={() => setTree(true)}
          />
        )}
        <IconButton
          name="Saved views"
          icon={<Bookmark />}
          onClick={() => show("Saved views")}
        />
        <IconButton
          name="Inspector"
          icon={<PanelRight />}
          disabled={!rows.length}
          onClick={() =>
            (location.hash = guestURL(
              selection.find((x) => rows.some((r) => r.uid === x.uid)) ||
                rows[0],
              "Overview",
              true,
            ))
          }
        />
      </div>
      <Catalog
        key={listKey}
        page="vms"
        s={{ ...s, vms: rows }}
        items={[]}
        select={pick}
        canManage={canManage}
        refresh={refresh}
        fleet={{
          admin,
          selection,
          setSelection,
          presentation: {
            visible: cols,
            dense: compact,
            update: choose,
            defaults: defaultColumns,
          },
          inventory: s.vms,
        }}
      />
      {drawer && (
        <Drawer title={drawer} onClose={() => show("")}>
          <p>
            Save scope, grouping, filters, order and columns
            {isSharedLogin()
              ? " in this tab"
              : profile
                ? " with your login"
                : " on this device"}
            .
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
              store([
                ...views,
                {
                  name: name.trim(),
                  url: listURL(withTableDefaults("virtual machines", query())),
                  cols,
                },
              ])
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
    <div
      className={"vm-shell" + (compact ? " vm-dense" : "")}
      style={{ "--pane": width + "px" } as React.CSSProperties}
    >
      {inspect
        ? picker
        : tree && <Tree rows={s.vms} close={() => setTree(false)} />}
      {(inspect || tree) && (
        <div
          className="panel-width"
          role="separator"
          tabIndex={0}
          aria-orientation="vertical"
          aria-valuemin={210}
          aria-valuemax={480}
          aria-label={inspect ? "Inspector list width" : "Explorer width"}
          aria-valuenow={width}
          aria-valuetext={width + " pixels"}
          onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
          onPointerMove={(e) => {
            if (e.currentTarget.hasPointerCapture(e.pointerId)) {
              setWidth(
                e.clientX -
                  e.currentTarget.parentElement!.getBoundingClientRect().left -
                  10,
              );
            }
          }}
          onKeyDown={(e) => {
            const target = {
              ArrowLeft: width - 10,
              ArrowRight: width + 10,
              Home: 210,
              End: 480,
            }[e.key];
            if (target !== undefined) {
              e.preventDefault();
              setWidth(target);
            }
          }}
        />
      )}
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
            <header className="guest-heading">
              <Monitor className="guest-symbol" aria-hidden="true" />
              <div>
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
              </div>
            </header>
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
              <div className="guest-sections">
                <nav className="vm-tabs" aria-label="VM sections">
                  {panes.map((t) => {
                    const Icon = sectionIcons[t];
                    return (
                      <a
                        key={t}
                        aria-current={t === pane ? "page" : undefined}
                        href={guestURL(v, t, inspect)}
                      >
                        <Icon size={17} aria-hidden="true" />
                        {t}
                      </a>
                    );
                  })}
                </nav>
                <div className="guest-pane">
                  {["Overview", "Hardware"].includes(pane) && v.node && (
                    <HostAdvice vm={v} nodes={s.nodes} />
                  )}
                  <div key={pane} className="vm-content">
                    {panel(v, pane)}
                  </div>
                </div>
              </div>
            </VMToolbar>
          </article>
        )}
      </div>
      {!q.get("vm") && preview && (
        <aside
          className="vm-card selection-preview"
          aria-label="Selected virtual machine"
        >
          <h2>
            <a href={guestURL(preview)}>{preview.name}</a>
          </h2>
          <Status value={preview.status} />
          <dl>
            <dt>Namespace</dt>
            <dd>{preview.namespace}</dd>
            <dt>Guest</dt>
            <dd>{preview.guestArch?.toUpperCase() || "Unknown"}</dd>
            <dt>Host</dt>
            <dd>{preview.node || "Unassigned"}</dd>
            <dt>vCPUs</dt>
            <dd>{preview.vcpus ?? "Unknown"}</dd>
            <dt>Memory</dt>
            <dd>{preview.guestMemory || "Unknown"}</dd>
            <dt>Disks</dt>
            <dd>{preview.diskNames?.join(", ") || "None listed"}</dd>
          </dl>
          <a href={guestURL(preview, "Overview", true)}>Open inspector</a>
        </aside>
      )}
    </div>
  );
}
