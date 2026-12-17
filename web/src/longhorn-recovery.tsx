import { useState } from "react";
import type { LonghornRecord as Entry } from "./api/generated";
import {
  Actions,
  Facts,
  Notice,
  size,
  when,
  type Collection,
} from "./longhorn-actions";
import { link, query, volumeLink } from "./longhorn-catalog";

type Point = {
  row: Entry;
  backup: boolean;
  time: number;
  source: string;
  owner?: Entry;
  ready: boolean;
};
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
  const owners = new Map(volumes.items.map((v) => [v.name, v]));
  function point(r: Entry, backup: boolean): Point {
    const f = r.fields,
      name = backup ? f.volumeName : f.volume;
    const volume = owners.get(name);
    // Backup resources can outlive a same-named volume. Only join matching
    // creation timestamps, never a name or a claim alone.
    const owner =
      volume &&
      (backup
        ? Date.parse(f.volumeCreated) === Date.parse(volume.created)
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
      key={p.row.uid}
      aria-pressed={choice === p.row.uid}
      onClick={() => selectPoint(id, p.row.uid)}
    >
      {marker(p)}
      {p.backup ? "Backup" : "Snapshot"} {!p.ready && "· Check state"}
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
              <div>
                {["00:00", "06:00", "12:00", "18:00", "24:00"].map((t) => (
                  <span key={t}>{t}</span>
                ))}
              </div>
            </div>
            {rows.map(([id, g]) => (
              <div
                className="lh-track"
                key={id}
                data-current={id === current[0]}
              >
                <button className="lh-link" onClick={() => selectPoint(id)}>
                  {g.owner?.fields.claim || g.name}
                  <small>{g.caption}</small>
                </button>
                <div className="lh-line">
                  {g.items.map((p) => (
                    <button
                      key={p.row.uid}
                      style={{ left: (p.time - start) / 864000 + "%" }}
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
                <div className="lh-list">
                  {g.items.map((p) => entry(id, p))}
                  {!g.items.length && "No points for this day"}
                </div>
              </div>
            ))}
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
                <a href={volumeLink(group.name)}>Inspect volume →</a>
              )}
            </>
          )}
        </aside>
      </div>
    </div>
  );
}
