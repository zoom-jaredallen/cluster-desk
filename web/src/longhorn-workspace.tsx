import { useVisibleRefresh } from "./use-visible-refresh";
import { LonghornTasks } from "./vm-tasks";
import { Actions } from "./longhorn-actions";
import { useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  LayoutDashboard,
  Server,
  Database,
  Clock,
  Archive,
  Activity,
  Layers,
  SlidersHorizontal,
  RefreshCw,
} from "lucide-react";
import type { LonghornVolume } from "./api/generated";
import {
  useCollection,
  Notice,
  when,
  type Collection,
} from "./longhorn-actions";
import {
  Catalog,
  Details,
  link,
  query,
  sections,
  views,
} from "./longhorn-catalog";
import { Dashboard, Placement, group, nodeGroup, healthInventory } from "./longhorn-health";
import { Timeline } from "./longhorn-recovery";
import "./longhorn-workspace.css";
const icons = [
  LayoutDashboard,
  Server,
  Database,
  Clock,
  Archive,
  Activity,
  Layers,
  SlidersHorizontal,
];

export function Workspace({
  viewScope,
  revision,
  legacy,
  detail,
}: {
  revision: number;
  viewScope?: string;
  legacy: ReactNode;
  detail: (name: string, revision: number) => ReactNode;
}) {
  const params = query(),
    name = params.get("volume");
  const section = name
    ? "volumes"
    : (sections.find(([s]) => s === params.get("section"))?.[0] ?? "dashboard");
  const subs = views[section] ?? [];
  const [kind, label] =
    subs.find(([k]) => k === params.get("view")) ??
    subs[0] ??
    sections.find(([s]) => section === s)!;
  useEffect(() => {
    function alignTabs() {
      document
        .querySelectorAll<HTMLElement>(".lh-work nav a[aria-current]")
        .forEach((el) => {
          const nav = el.parentElement!;
          if (nav.scrollWidth > nav.clientWidth)
            nav.scrollLeft =
              el.getBoundingClientRect().left -
              nav.getBoundingClientRect().left +
              nav.scrollLeft -
              (nav.clientWidth - el.offsetWidth) / 2;
        });
    }
    alignTabs();
    window.addEventListener("resize", alignTabs);
    window.scrollTo(0, 0);
    return () => window.removeEventListener("resize", alignTabs);
  }, [section, kind, name]);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const settled = () => setTick((n) => n + 1);
    window.addEventListener("clusterdesk:longhorn-settled", settled);
    return () =>
      window.removeEventListener("clusterdesk:longhorn-settled", settled);
  }, []);
  const rev = revision + tick;
  const refresh = () => setTick((v) => v + 1);
  const dashboard = kind === "dashboard",
    matrix = kind === "placement",
    timeline = kind === "timeline";
  // Each health visit owns a new volume read. Changing scope also cancels
  // an older in-flight request before it can supply this visit's inventory.
  const healthView = dashboard || matrix ? kind : "";
  const [visit, setVisit] = useState({ view: healthView, id: 0 });
  if (visit.view !== healthView)
    setVisit({ view: healthView, id: healthView ? visit.id + 1 : visit.id });
  const volumes = useCollection("volumes", rev, { scope: String(visit.id) });
  const legacyHost = volumes.status === 403 || volumes.status === 404;
  const enabled = !legacyHost &&
    !!(volumes.observed || volumes.status || (healthView && volumes.problem));
  const read = (key: string) => (enabled ? key : "");
  const nodes = useCollection(
    read(dashboard || matrix || kind === "nodes" ? "nodes" : ""),
    rev,
    { inspect: kind === "nodes" ? (params.get("item") ?? undefined) : undefined },
  );
  const inventory = useMemo(
    () => (dashboard || matrix) && enabled ? healthInventory(volumes, nodes) : undefined,
    [
      dashboard, matrix, enabled, volumes.items, volumes.complete,
      volumes.problem, nodes.items, nodes.complete,
    ],
  );
  const replicas = useCollection(
    read(
      dashboard || matrix || kind === "nodes" || kind === "replicas"
        ? "replicas"
        : "",
    ),
    rev,
  );
  const [pulse, poll] = useState(0);
  useVisibleRefresh(
    enabled && (dashboard || kind === "events") ? 30000 : 0,
    () => poll(v => v + 1),
  );
  const events = useCollection(
    read(dashboard || kind === "events" ? "events" : ""),
    rev + pulse,
  );
  const backups = useCollection(
    read(timeline || kind === "backups" ? "backups" : ""),
    rev,
  );
  const snapshots = useCollection(
    read(timeline || kind === "snapshots" ? "snapshots" : ""),
    rev,
  );
  const settings = useCollection(
    read(
      ["nodes", "engineimages", "settings", "supportbundles"].includes(kind)
        ? "settings"
        : "",
    ),
    rev,
  );
  const known: Record<string, Collection> = {
    settings,
    volumes,
    nodes,
    replicas,
    events,
    backups,
    snapshots,
  };
  const {result: taskData, history, refresh: refreshTasks} = useContext(LonghornTasks)!;
  const showTasks = enabled && kind === "tasks";
  useEffect(() => {
    if (!showTasks) return;
    history(true);
    return () => history(false);
  }, [showTasks, history]);
  useEffect(() => {
    if (showTasks) refreshTasks();
  }, [showTasks, refreshTasks, rev]);
  const other = useCollection(
    read(!known[kind] && !dashboard && !matrix && !timeline ? kind : ""),
    rev,
    { shared: showTasks ? taskData : undefined },
  );
  if (legacyHost) return <>{legacy}</>;
  const data = known[kind] ?? other;
  const filter = params.get("group");
  const row = volumes.items.find((v) => v.name === name);
  let catalog = data;
  if (kind === "tasks")
    catalog = {
      ...data,
      items: data.items.map((r) => ({
        ...r,
        fields: { ...r.fields, submitted: r.created },
      })),
    };
  const setting = (name: string) =>
    settings.items.find((v) => v.name === name)?.fields.value;
  if (kind === "recurringjobs" && volumes.complete) {
    const grouped = new Map<string, string[]>();
    for (const v of volumes.items) {
      for (const [key, value] of Object.entries(v.fields)) {
        if (!key.startsWith("recurring-") || value !== "enabled") continue;
        const a = grouped.get(key) ?? [];
        a.push(v.name);
        grouped.set(key, a);
      }
    }
    catalog = {
      ...data,
      items: data.items.map((job) => {
        const matches = new Set([
          ...(grouped.get("recurring-job.longhorn.io/" + job.name) ?? []),
          ...(job.fields.groups ?? "")
            .split(", ")
            .flatMap(
              (g) => grouped.get("recurring-job-group.longhorn.io/" + g) ?? [],
            ),
        ]);
        return {
          ...job,
          fields: {
            ...job.fields,
            assignedVolumes: [...matches].join(", "),
            assignments: String(matches.size),
          },
        };
      }),
    };
  }
  if (
    kind === "engineimages" &&
    settings.complete &&
    setting("default-engine-image")
  ) {
    catalog = {
      ...data,
      items: data.items.map((e) => ({
        ...e,
        fields: {
          ...e.fields,
          default: String(e.fields.image === setting("default-engine-image")),
        },
      })),
    };
  }
  if (kind === "volumes" && filter)
    catalog = {
      ...volumes,
      items: volumes.items.filter((r) =>
        filter === "unprotected"
          ? !(Date.parse(r.fields.lastBackupAt) >= Date.now() - 86400000)
          : group({
              attachment: r.fields.state,
              health: r.fields.robustness,
            } as LonghornVolume) === filter,
      ),
    };
  if (kind === "nodes") {
    const counts = new Map<string, number>();
    for (const r of replicas.items)
      counts.set(r.fields.nodeID, (counts.get(r.fields.nodeID) ?? 0) + 1);
    catalog = {
      ...nodes,
      items: nodes.items
        .filter((n) => !filter || nodeGroup(n) === filter)
        .map((n) => ({
          ...n,
          fields: {
            ...n.fields,
            overProvisioningPercent:
              setting("storage-over-provisioning-percentage") ?? "Unknown",
            minimumAvailablePercent:
              setting("storage-minimal-available-percentage") ?? "Unknown",
            replicaCount: replicas.complete
              ? String(counts.get(n.name) ?? 0)
              : "Unknown",
          },
        })),
    };
  }
  if (kind === "volumeattachments")
    catalog = {
      ...data,
      items: data.items.map((r) => ({
        ...r,
        fields: {
          ...r.fields,
          tickets: String(
            Object.keys(JSON.parse(r.fields.attachmentTickets || "{}")).length,
          ),
        },
      })),
    };
  const healthSample = volumes.complete ? volumes.observed : undefined;
  const observed = healthView ? healthSample : timeline ? backups.observed : data.observed;
  const labelTime = healthView ? "Volume health checked" : kind === "events" ? "Events checked" : "Last checked";
  const timestamps = [
    observed && labelTime + " " + when(observed),
    dashboard && events.observed && "Events checked " + when(events.observed),
  ].filter(Boolean).join(" · ");
  return (
    <div className="lh-work lh-stack">
      <nav className="lh-nav" aria-label="Longhorn">
        {sections.map(([key, text], i) => {
          const Icon = icons[i];
          return (
            <a
              key={key}
              href={"#/longhorn?section=" + key}
              aria-current={section === key ? "page" : undefined}
            >
              <Icon size={16} />
              {text}
            </a>
          );
        })}
        <button
          aria-label="Refresh Longhorn"
          title={observed ? "Last read " + when(observed) : "Refresh"}
          onClick={refresh}
        >
          <RefreshCw size={16} />
        </button>
      </nav>
      {subs.length > 0 && (
        <nav className="lh-tabs" aria-label="Longhorn views">
          {subs.map(([k, t]) => (
            <a
              key={k}
              aria-current={k === kind ? "page" : undefined}
              href={link(k)}
            >
              {t}
            </a>
          ))}
        </nav>
      )}
      {kind !== "volumes" && !inventory && <Notice data={volumes} />}
      {kind === "supportbundles" && (
        <section className="panel lh-row lh-pad">
          <b>
            Longhorn{" "}
            {setting("current-longhorn-version") || "version unavailable"}
          </b>
          <span>
            Latest stable release ·{" "}
            {setting("latest-longhorn-version") || "Unknown"}
          </span>
        </section>
      )}
      {dashboard || matrix ? (
        inventory ? (
          <>
            {dashboard ? (
              <Dashboard
                inventory={inventory}
                nodes={nodes}
                replicas={replicas}
                events={events}
                revision={rev}
              />
            ) : (
              <Placement
                inventory={inventory}
                nodes={nodes}
                replicas={replicas}
                refresh={refresh}
              />
            )}
          </>
        ) : (
          !volumes.problem && <p role="status">Loading storage…</p>
        )
      ) : timeline ? (
        <Timeline {...{ volumes, backups, snapshots, refresh }} />
      ) : name ? (
        <>
          <Notice data={volumes} />
          {volumes.complete && !row ? (
            <p role="status">
              This volume is no longer available.{" "}
              <a href={link("volumes")}>Return to volumes</a>
            </p>
          ) : params.get("identity") && row?.uid !== params.get("identity") ? (
            <p role="alert">
              The selected volume identity could not be verified.{" "}
              <a href={link("volumes")}>Return to volumes</a>
            </p>
          ) : (
            <>
              {row && (
                <section className="panel lh-row lh-pad">
                  <Actions data={volumes} rows={[row]} refresh={refresh} />
                  <a href={link("placement", { claim: row.uid })}>
                    Replica placement
                  </a>
                  <a href={link("timeline", { claim: row.uid })}>
                    Recovery points
                  </a>
                  <a href={link("snapshots", { owner: row.uid })}>
                    Snapshot history
                  </a>
                  <a href={link("volumeattachments", { owner: row.uid })}>
                    Attachment tickets
                  </a>
                  <a href={link("engines", { owner: row.uid })}>
                    Engine progress
                  </a>
                  <a href={link("events", { subject: row.uid })}>
                    Volume events
                  </a>
                </section>
              )}
              {detail(name, rev)}
              {row && (
                <Details
                  data={{ ...volumes, commands: [] }}
                  row={row}
                  refresh={refresh}
                />
              )}
            </>
          )}
        </>
      ) : (
        <Catalog
          viewScope={viewScope}
          key={[kind, filter, params.get("item")].join("/")}
          data={catalog}
          label={label}
          refresh={refresh}
        />
      )}
      {timestamps && <small className="lh-muted">{timestamps}</small>}
    </div>
  );
}
