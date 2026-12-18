import { useLayoutEffect, useRef, useState } from "react";
import type { LonghornRecord as Entry } from "./api/generated";
import {
  Actions,
  Facts,
  Notice,
  size,
  when,
  type Collection,
} from "./longhorn-actions";
import { link, query } from "./longhorn-catalog";

type Point = {
  row: Entry;
  backup: boolean;
  time: number;
  source: string;
  owner?: Entry;
  ready: boolean;
};
// Keep the exact UTC position. Stack nearby points instead of letting the
// topmost button intercept a neighbour's click. Items run newest first.
function layout(items: Point[], start: number, width: number) {
  const edges: number[] = [];
  const points = [];
  for (const point of items) {
    const fraction = (point.time - start) / 86400000;
    const x = fraction * width;
    let lane = edges.findIndex((edge) => edge - x >= 34);
    if (lane < 0) lane = edges.length;
    if (lane >= 5) return null; // Dense tracks use the named list.
    edges[lane] = x;
    points.push({ point, fraction, lane });
  }
  return { points, lanes: Math.max(1, edges.length) };
}

export function Timeline({
  volumes,
  backups,
  snapshots,
  refresh,
}: {
  volumes: Collection;
  backups: Collection;
  snapshots: Collection;
  refresh: () => void;
}) {
  const [needle, search] = useState(""),
    [kind, filter] = useState(""),
    [date, setDate] = useState(""),
    [end, before] = useState(""),
    [list, toggle] = useState(false);
  const [focus, select] = useState(query().get("claim") || ""),
    [choice, pick] = useState("");
  const axis = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    setWidth(axis.current!.getBoundingClientRect().width);
    const observer = new ResizeObserver(([entry]) =>
      setWidth(entry.contentRect.width),
    );
    observer.observe(axis.current!);
    return () => observer.disconnect();
  }, []);
  const owners = new Map(volumes.items.map((v) => [v.name, v]));
  function point(r: Entry, backup: boolean): Point {
    const f = r.fields,
      name = backup ? f.volumeName : f.volume;
    const volume = owners.get(name);
    // Different feeds can straddle a volume replacement or a target change.
    // Only link the host's verified source to that exact current volume.
    const owner =
      volume &&
      (backup
        ? !!volume.uid &&
          f.sourceVolumeUID === volume.uid &&
          !!f.backupTargetName &&
          f.backupTargetName === volume.fields.backupTargetName
        : f.ownerUID === volume.uid)
        ? volume
        : undefined;
    return {
      row: r,
      backup,
      owner,
      source:
        owner?.uid ||
        JSON.stringify([name, f.volumeCreated, f.backupTargetName, f.ownerUID]),
      time: Date.parse(
        (backup ? f.backupCreatedAt : f.creationTime) || r.created,
      ),
      ready: backup
        ? f.state === "Completed"
        : f.readyToUse === "true" && f.markRemoved !== "true",
    };
  }
  const points = [
    ...backups.items.map((r) => point(r, true)),
    ...snapshots.items.map((r) => point(r, false)),
  ].sort((a, b) => b.time - a.time);
  const latest =
    points.find(
      (p) => Number.isFinite(p.time) && (!focus || focus === p.source),
    ) ?? points.find((p) => Number.isFinite(p.time));
  const day =
    date || new Date(latest?.time ?? Date.now()).toISOString().slice(0, 10);
  const start = Date.parse(day + "T00:00:00Z"),
    stop = end ? Date.parse(day + "T" + end + ":00Z") : start + 86400000;
  const groups = new Map<
    string,
    { name: string; caption: string; owner?: Entry; items: Point[] }
  >();
  for (const v of volumes.items)
    groups.set(v.uid, {
      name: v.name,
      caption: v.fields.namespace || v.fields.robustness,
      owner: v,
      items: [],
    });
  for (const p of points) {
    const f = p.row.fields;
    if (!groups.has(p.source))
      groups.set(p.source, {
        name: f.volumeName || f.volume || p.row.name,
        caption:
          (f.backupTargetName || (p.backup ? "Remote" : "Local")) +
          " · source unverified",
        items: [],
      });
    if (
      (!kind || (p.backup ? "backup" : "snapshot") === kind) &&
      p.time >= start &&
      p.time < stop
    )
      groups.get(p.source)!.items.push(p);
  }
  const rows = [...groups].filter(
    ([, g]) =>
      [g.name, g.caption, g.owner?.fields.claim]
        .join(" ")
        .toLowerCase()
        .includes(needle.toLowerCase()) &&
      (!kind || g.items.length),
  );
  const current =
    rows.find(([key]) => key === focus) ??
    rows.find(([, g]) => g.items.length) ??
    rows[0];
  const group = current?.[1],
    selected = group?.items.find((p) => p.row.uid === choice);
  function selectPoint(id: string, uid = "") {
    setDate(day);
    select(id);
    pick(uid);
  }
  const marker = (p: Point) => (
    <i className={"lh-point " + (p.backup ? "backup" : "snapshot")} />
  );
  const stamp = (p: Point) =>
    when(new Date(p.time).toISOString()).slice(11, 19);
  const entry = (id: string, p: Point) => (
    <button
      className="lh-row lh-link"
      aria-label={
        stamp(p) +
        " UTC · " +
        (p.backup ? "Backup" : "Snapshot") +
        " · " +
        p.row.name +
        (p.ready ? "" : " · Check state")
      }
      key={p.row.uid}
      aria-pressed={choice === p.row.uid}
      onClick={() => selectPoint(id, p.row.uid)}
    >
      {marker(p)}
      <span className="lh-point-name">
        {p.backup ? "Backup" : "Snapshot"} {p.row.name}
        {!p.ready && " · Check state"}
      </span>
      <time>{stamp(p)}</time>
    </button>
  );
  return (
    <div className="lh-stack">
      <Notice data={backups} />
      <Notice data={snapshots} />
      <div className="lh-board">
        <section className="panel">
          <div className="lh-pad lh-stack">
            <div className="lh-row">
              <h3>Recovery points</h3>
              <input
                type="search"
                aria-label="Find volume"
                placeholder="Find volume"
                value={needle}
                onChange={(e) => search(e.target.value)}
              />
              <select
                aria-label="Source"
                value={kind}
                onChange={(e) => {
                  filter(e.target.value);
                  pick("");
                }}
              >
                <option value="">All sources</option>
                <option value="backup">Backups</option>
                <option value="snapshot">Snapshots</option>
              </select>
            </div>
            <div className="lh-row">
              <label>
                Day (UTC){" "}
                <input
                  type="date"
                  value={day}
                  onChange={(e) => {
                    setDate(e.target.value);
                    pick("");
                  }}
                />
              </label>
              <label>
                Before{" "}
                <input
                  type="time"
                  value={end}
                  onChange={(e) => {
                    before(e.target.value);
                    pick("");
                  }}
                />
              </label>
              <button className="lh-mode" onClick={() => toggle(!list)}>
                {list ? "Timeline" : "List"}
              </button>
            </div>
            <div className="lh-legend">
              <span>
                <i className="lh-point backup" /> Backup · remote
              </span>
              <span>
                <i className="lh-point snapshot" /> Snapshot · local
              </span>
              <a href={link("backups")}>All dates ›</a>
            </div>
          </div>
          <div className={"lh-plot " + (list ? "lh-as-list" : "")}>
            <div className="lh-axis">
              <span>Volume</span>
              <div ref={axis}>
                {["00:00", "06:00", "12:00", "18:00", "24:00"].map((t) => (
                  <span key={t}>{t}</span>
                ))}
              </div>
            </div>
            {rows.map(([id, g]) => {
              const track = layout(g.items, start, width);
              return (
                <div
                  className="lh-track"
                  key={id}
                  data-current={id === current[0]}
                >
                  <button className="lh-link" onClick={() => selectPoint(id)}>
                    {g.owner?.fields.claim || g.name}
                    <small>{g.caption}</small>
                  </button>
                  {track && (
                    <div
                      className="lh-line"
                      style={{ height: track.lanes * 38 }}
                    >
                      {track.points.map(({ point: p, fraction, lane }) => (
                        <button
                          key={p.row.uid}
                          style={{
                            left: fraction * 100 + "%",
                            top: lane * 38 + 19,
                          }}
                          aria-label={
                            (p.backup ? "Backup " : "Snapshot ") +
                            p.row.name +
                            " " +
                            stamp(p)
                          }
                          title={p.row.name + " · " + stamp(p)}
                          aria-pressed={choice === p.row.uid}
                          onClick={() => selectPoint(id, p.row.uid)}
                        >
                          {marker(p)}
                        </button>
                      ))}
                    </div>
                  )}
                  <div className="lh-list" data-dense={!track}>
                    {g.items.map((p) => entry(id, p))}
                    {!g.items.length && "No points for this day"}
                  </div>
                </div>
              );
            })}
            {!rows.length && <p className="lh-pad">No matching sources.</p>}
          </div>
        </section>
        <aside
          className="panel lh-pad lh-stack"
          data-active={!!selected}
          aria-live="polite"
        >
          {group && (
            <>
              <header>
                <h3>{group.name}</h3>
                <span className="lh-muted">
                  {group.caption}{" "}
                  {group.owner &&
                    " · " +
                      size(group.owner.fields.size) +
                      " · " +
                      group.owner.fields.robustness}
                </span>
              </header>
              {!group.owner && (
                <p>
                  The original volume could not be verified. These points are
                  listed separately from any current volume with the same name.
                </p>
              )}
              {selected ? (
                <>
                  <h3>
                    {selected.backup ? "Remote backup" : "Local snapshot"}
                  </h3>
                  <Facts
                    fields={{
                      name: selected.row.name,
                      time: stamp(selected) + " UTC",
                      ...selected.row.fields,
                    }}
                  />
                  {selected.ready ? (
                    <Actions
                      key={selected.row.uid}
                      data={selected.backup ? backups : snapshots}
                      rows={[selected.row]}
                      refresh={refresh}
                    />
                  ) : (
                    <p>This point is unavailable for recovery.</p>
                  )}
                  <button onClick={() => pick("")}>
                    Back to recovery points
                  </button>
                </>
              ) : (
                <>
                  <strong>Choose a recovery point</strong>
                  <span>
                    Review the source and timestamp before continuing.
                  </span>
                  {group.items.map((p) => entry(current[0], p))}
                  {!group.items.length && (
                    <p>No matching recovery points for this day.</p>
                  )}
                </>
              )}
              {group.owner && (
                <a
                  href={link("volumes", {
                    volume: group.name,
                    identity: group.owner.uid,
                  })}
                >
                  Inspect volume →
                </a>
              )}
            </>
          )}
        </aside>
      </div>
    </div>
  );
}
