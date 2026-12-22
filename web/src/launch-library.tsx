import { useState, type ReactNode } from "react";
import {
  ChevronDown,
  ChevronRight,
  Ellipsis,
  FolderPlus,
  Trash2,
} from "lucide-react";
import { Drawer } from "./components";
import { CatalogIcon } from "./market-icon";
import { AppIcon } from "./app-icon";
import { type Tile, type Group, type Recent } from "./launch-model";

export function TileMark({ tile }: { tile: Tile }) {
  return tile.iconDigest ? (
    <CatalogIcon digest={tile.iconDigest} />
  ) : (
    <AppIcon id={tile.icon} />
  );
}

export function Section({
  name,
  count,
  edit,
  children,
}: {
  name: string;
  count?: number;
  edit?: () => void;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(true);
  return (
    <section className="launch-group" aria-label={name}>
      <div className="launch-heading">
        <h3>
          <button aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? <ChevronDown size={17} /> : <ChevronRight size={17} />}
            <span>{name}</span>
          </button>
          {count !== undefined && <small>{count}</small>}
        </h3>
        {edit && (
          <button aria-label={"Edit " + name} onClick={edit}>
            <Ellipsis size={18} />
          </button>
        )}
      </div>
      {open && children}
    </section>
  );
}

export function GroupEditor({
  group,
  groups,
  tiles,
  save,
  close,
}: {
  group: Group;
  groups: Group[];
  tiles: Tile[];
  save: (next: Group[]) => void;
  close: () => void;
}) {
  const [name, rename] = useState(group.name);
  const [members, choose] = useState(new Set(group.keys));
  const [remove, confirm] = useState(false);
  const [error, fail] = useState("");
  const existing = groups.some((g) => g.id === group.id);
  const title = existing ? "Edit group" : "New group";
  const actions = (
    <>
      <button onClick={close}>Cancel</button>
      {remove ? (
        <button
          className="danger"
          onClick={() => save(groups.filter((g) => g.id !== group.id))}
        >
          Confirm deletion
        </button>
      ) : (
        <button form="app-group" className="primary">
          {existing ? "Save changes" : "Create group"}
        </button>
      )}
    </>
  );
  return (
    <Drawer
      title={remove ? "Delete group?" : title}
      onClose={close}
      footer={actions}
    >
      {remove ? (
        <p className="launch-remove">
          Remove “{group.name}” from your groups? Apps and installations will
          stay in place.
        </p>
      ) : (
        <form
          id="app-group"
          onSubmit={(e) => {
            e.preventDefault();
            const value = name.trim();
            if (
              !value ||
              groups.some(
                (g) =>
                  g.id !== group.id &&
                  g.name.toLowerCase() === value.toLowerCase(),
              )
            ) {
              fail("Enter a unique group name.");
              return;
            }
            // The selection includes hidden members, even on partial and namespace-scoped reads.
            const next = { id: group.id, name: value, keys: [...members] };
            save(
              existing
                ? groups.map((g) => (g.id === group.id ? next : g))
                : [next, ...groups],
            );
          }}
        >
          <label>
            Group name
            <input
              required
              maxLength={48}
              placeholder="e.g. Monitoring"
              value={name}
              onChange={(e) => {
                rename(e.target.value);
                fail("");
              }}
            />
          </label>
          {error && <p role="alert">{error}</p>}
          <div className="launch-heading">
            <strong>Apps</strong>
            <small>
              {tiles.filter((t) => members.has(t.key)).length} selected
            </small>
          </div>
          {tiles.map((t) => (
            <label className="launch-choice" key={t.key}>
              <TileMark tile={t} />
              <span>
                {t.name}
                <small>{t.subtitle}</small>
              </span>
              <input
                type="checkbox"
                checked={members.has(t.key)}
                onChange={(e) => {
                  const next = new Set(members);
                  if (e.target.checked) next.add(t.key);
                  else next.delete(t.key);
                  choose(next);
                }}
              />
            </label>
          ))}
          {!tiles.length && <p>Add apps when a web address is available.</p>}
          {existing && (
            <button type="button" onClick={() => confirm(true)}>
              <Trash2 size={15} />
              Delete group
            </button>
          )}
        </form>
      )}
    </Drawer>
  );
}

export function Membership({
  tile,
  groups,
  save,
  create,
  close,
}: {
  tile: Tile;
  groups: Group[];
  save: (next: Group[]) => void;
  create: () => void;
  close: () => void;
}) {
  const [selected, set] = useState(
    groups.filter((g) => g.keys.includes(tile.key)).map((g) => g.id),
  );
  return (
    <Drawer
      title={"Groups for " + tile.name}
      onClose={close}
      footer={
        <>
          <button onClick={close}>Cancel</button>
          <button
            className="primary"
            disabled={!groups.length}
            onClick={() =>
              save(
                groups.map((g) => {
                  if (selected.includes(g.id) === g.keys.includes(tile.key))
                    return g;
                  return {
                    ...g,
                    keys: selected.includes(g.id)
                      ? [...g.keys, tile.key]
                      : g.keys.filter((k) => k !== tile.key),
                  };
                }),
              )
            }
          >
            Save changes
          </button>
        </>
      }
    >
      {groups.map((g) => (
        <label className="launch-choice" key={g.id}>
          <span>{g.name}</span>
          <input
            type="checkbox"
            checked={selected.includes(g.id)}
            onChange={(e) =>
              set(
                e.target.checked
                  ? [...selected, g.id]
                  : selected.filter((id) => id !== g.id),
              )
            }
          />
        </label>
      ))}
      <button className="launch-new" onClick={create}>
        <FolderPlus size={16} />
        New group
      </button>
    </Drawer>
  );
}

function elapsed(at: number) {
  const minutes = Math.floor((Date.now() - at) / 60000);
  if (minutes < 1) return "Just now";
  if (minutes < 60) return minutes + " min ago";
  if (minutes < 1440) return Math.floor(minutes / 60) + " hr ago";
  return new Date(at).toLocaleDateString();
}
export function RecentApps({
  rows,
  launch,
  clear,
}: {
  rows: (Recent & { tile: Tile })[];
  launch: (key: string) => void;
  clear: () => void;
}) {
  const [open, setOpen] = useState(true);
  const [all, setAll] = useState(false);
  function links(limit: number) {
    return rows.slice(0, limit).map(({ tile: t, at }) => (
      <a
        key={t.key}
        href={t.url}
        target="_blank"
        rel="noopener noreferrer"
        title={[t.name, t.subtitle, t.url].filter(Boolean).join(" · ")}
        aria-label={"Reopen " + t.name + " · " + t.subtitle + " in a new tab"}
        onClick={() => launch(t.key)}
        onAuxClick={(e) => {
          if (e.button === 1) launch(t.key);
        }}
      >
        <TileMark tile={t} />
        <span>
          <strong>{t.name}</strong>
          <small>{elapsed(at)}</small>
        </span>
      </a>
    ));
  }
  return (
    <section className="launch-recent" aria-label="Recently used">
      <div className="launch-heading">
        <h2>
          <button aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? <ChevronDown size={17} /> : <ChevronRight size={17} />}
            Recently used
          </button>
        </h2>
        <button onClick={() => setAll(true)}>View all</button>
      </div>
      {open && <div className="launch-strip">{links(6)}</div>}
      {all && (
        <Drawer
          title="Recently used"
          onClose={() => setAll(false)}
          footer={
            <button
              onClick={() => {
                setAll(false);
                clear();
              }}
            >
              Clear recent apps
            </button>
          }
        >
          <div className="launch-history">{links(rows.length)}</div>
        </Drawer>
      )}
    </section>
  );
}
