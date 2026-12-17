import { IconButton } from "./vm-tool-button";
import { useState } from "react";
import { createPortal } from "react-dom";
import { ArrowDown, ArrowUp, Columns3 } from "lucide-react";
import { Drawer } from "./components";
import { readLocation } from "./model";
import { preferenceKey } from "./preference-key";
import type { Column, Facet } from "./resource-table";

export type ControlledPresentation = {
  visible: string[];
  dense: boolean;
  update: (visible: string[], dense: boolean) => void;
  defaults: string[];
};
type Layout = {
  sort?: string;
  size?: string;
  groupBy?: string;
  dense?: boolean;
  order?: string[];
  hidden?: string[];
  widths?: Record<string, number>;
};
const widths = [0, 120, 180, 240, 320, 440];
function readLayout(key: string): Layout {
  try {
    const raw = JSON.parse(localStorage.getItem(key) || "{}");
    const keys = (v: unknown) =>
      Array.isArray(v)
        ? v.filter((x) => typeof x === "string").slice(0, 100)
        : [];
    return {
      sort: typeof raw.sort === "string" ? raw.sort : "",
      size: typeof raw.size === "string" ? raw.size : "",
      groupBy: typeof raw.groupBy === "string" ? raw.groupBy : "",
      dense: raw.dense === true,
      order: keys(raw.order),
      hidden: Array.isArray(raw.hidden) ? keys(raw.hidden) : undefined,
      widths: Object.fromEntries(
        Object.entries(raw.widths || {}).filter(
          ([, v]) => widths.includes(Number(v)) && typeof v === "number",
        ),
      ) as Record<string, number>,
    };
  } catch {
    return {};
  }
}
const layoutKey = (name: string) =>
  preferenceKey("table.v1." + readLocation(location.hash).page + "." + name);
// A named view should reopen with the same sort and groups even after device defaults change.
export function withTableDefaults(name: string, query: URLSearchParams) {
  const layout = readLayout(layoutKey(name));
  for (const key of ["sort", "size", "groupBy"] as const) {
    if (!query.has(key)) query.set(key, layout[key] || "");
  }
  return query;
}
// Never persist search text, selected IDs or facet values as device preferences.
export function usePresentation<T>(
  name: string,
  columns: Column<T>[],
  controlled?: ControlledPresentation,
) {
  const key = layoutKey(name);
  const [state, set] = useState(() => ({ key, layout: readLayout(key) }));
  if (state.key !== key) set({ key, layout: readLayout(key) });
  const [failed, fail] = useState(false);
  const { layout } = state;
  function save(next: Layout) {
    set({ key, layout: next });
    try {
      localStorage.setItem(key, JSON.stringify(next));
      fail(false);
    } catch {
      fail(true);
    }
  }
  const locked = (c: Column<T>) =>
    c === columns[0] ||
    /^(name|status|state|phase|actions?|health|namespace)$/i.test(c.key) ||
    /^(status|phase|state|health|actions?)$/i.test(c.label);
  const visible = (c: Column<T>) =>
    locked(c) ||
    (controlled
      ? controlled.visible.includes(c.key)
      : !(layout.hidden?.includes(c.key) ?? c.initiallyHidden));
  const dense = controlled?.dense ?? !!layout.dense;
  const order = new Map((layout.order || []).map((k, i) => [k, i]));
  const rank = (c: Column<T>) =>
    c === columns[0] ? -1 : (order.get(c.key) ?? Infinity);
  const ordered = [...columns].sort((a, b) => rank(a) - rank(b));
  function update(hidden: string[], compact: boolean) {
    if (controlled)
      controlled.update(
        columns
          .filter((c) => !locked(c) && !hidden.includes(c.key))
          .map((c) => c.key),
        compact,
      );
    else save({ ...layout, hidden, dense: compact });
  }
  return {
    layout,
    save,
    failed,
    ordered,
    visible,
    locked,
    dense,
    update,
    reset: () => {
      save({});
      if (controlled) controlled.update(controlled.defaults, false);
    },
  };
}
export function TableSettings<T>({
  name,
  presentation: p,
  groups,
  groupBy,
  changeGroup,
  reset,
}: {
  name: string;
  presentation: ReturnType<typeof usePresentation<T>>;
  groups: Facet<T>[];
  groupBy: string;
  changeGroup: (value: string) => void;
  reset: () => void;
}) {
  const [open, setOpen] = useState(false);
  const hidden = p.ordered.filter((c) => !p.visible(c)).map((c) => c.key);
  function move(i: number, delta: number) {
    const order = p.ordered.map((c) => c.key);
    [order[i], order[i + delta]] = [order[i + delta], order[i]];
    p.save({ ...p.layout, order });
  }
  return (
    <>
      <IconButton
        name={"Table settings for " + name}
        icon={<Columns3 />}

        className="table-settings"
        aria-haspopup="dialog"

        onClick={() => setOpen(true)}
      />
      {open &&
        createPortal(
          <Drawer
            title="Table settings"
            onClose={() => setOpen(false)}
            footer={
              <>
                <button type="button" onClick={reset}>
                  Reset view
                </button>
                <button
                  type="button"
                  className="primary"
                  onClick={() => setOpen(false)}
                >
                  Done
                </button>
              </>
            }
          >
            <div className="table-layout">
              <label className="table-check">
                <input
                  type="checkbox"
                  checked={p.dense}
                  onChange={(e) => p.update(hidden, e.target.checked)}
                />
                Compact rows
              </label>
              {!!groups.length && (
                <label>
                  Group rows by
                  <select
                    value={groupBy}
                    onChange={(e) => changeGroup(e.target.value)}
                  >
                    <option value="">No grouping</option>
                    {groups.map((g) => (
                      <option key={g.key} value={g.key}>
                        {g.label
                          .replace(/^Filter /i, "")
                          .replace(/ filter$/i, "")
                          .replace(/^./, (c) => c.toUpperCase())}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <h3>Columns</h3>
              <p className="hint">
                Choose visible fields, minimum widths and their order. Identity
                and status stay visible.
              </p>
              {p.ordered.map((c, i) => (
                <div className="table-field" key={c.key}>
                  <label className="table-check">
                    <input
                      type="checkbox"
                      aria-label={"Show " + c.label}
                      checked={p.visible(c)}
                      disabled={p.locked(c)}
                      onChange={(e) =>
                        p.update(
                          e.target.checked
                            ? hidden.filter((k) => k !== c.key)
                            : [...hidden, c.key],
                          p.dense,
                        )
                      }
                    />
                    {c.label}
                  </label>
                  <select
                    aria-label={c.label + " width"}
                    disabled={!p.visible(c)}
                    value={p.layout.widths?.[c.key] || 0}
                    onChange={(e) =>
                      p.save({
                        ...p.layout,
                        widths: {
                          ...p.layout.widths,
                          [c.key]: Number(e.target.value),
                        },
                      })
                    }
                  >
                    {widths.map((w) => (
                      <option key={w} value={w}>
                        {w ? w + " px" : "Auto"}
                      </option>
                    ))}
                  </select>
                  <div>
                    <button
                      type="button"
                      aria-label={"Move " + c.label + " earlier"}
                      title="Move earlier"
                      disabled={i <= 1}
                      onClick={() => move(i, -1)}
                    >
                      <ArrowUp size={16} />
                    </button>
                    <button
                      type="button"
                      aria-label={"Move " + c.label + " later"}
                      title="Move later"
                      disabled={!i || i === p.ordered.length - 1}
                      onClick={() => move(i, 1)}
                    >
                      <ArrowDown size={16} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </Drawer>,
          document.body,
        )}
    </>
  );
}
