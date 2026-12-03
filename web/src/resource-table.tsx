import { useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Search, X } from "lucide-react";

type Value = string | number | null | undefined;
export type Column<T> = {
  key: string;
  label: string;
  value: (row: T) => Value;
  sort?: (row: T) => Value;
  render?: (row: T) => ReactNode;
};
export type Facet<T> = {
  key: string;
  label: string;
  all: string;
  value: (row: T) => string;
  display?: (s: string) => string;
  options?: string[];
};
type Settings = Record<string, string>;
const collator = new Intl.Collator(undefined, {
  numeric: true,
  sensitivity: "base",
});
const missing = (v: Value) =>
  v == null || v === "" || (typeof v === "number" && !Number.isFinite(v));
function compare(a: Value, b: Value, desc: boolean) {
  if (missing(a) || missing(b)) return Number(missing(a)) - Number(missing(b));
  return (
    (desc ? -1 : 1) *
    (typeof a === "number" && typeof b === "number"
      ? a - b
      : collator.compare(String(a), String(b)))
  );
}
type Options<T> = {
  name: string;
  rows: T[];
  columns: Column<T>[];
  facets?: Facet<T>[];
  extra?: (row: T) => Value[];
  placeholder?: string;
  searchLabel?: string;
  share?: boolean;
  initialSize?: number;
  initialOrder?: string;
  alwaysOrder?: boolean;
};
export function useRows<T>({
  name,
  rows,
  columns,
  facets = [],
  extra,
  placeholder,
  searchLabel,
  share,
  initialSize = 50,
  initialOrder = "",
  alwaysOrder,
}: Options<T>) {
  const keys = ["q", "sort", "size", ...facets.map((f) => f.key)];
  const [settings, setSettings] = useState<Settings>(() => {
    const params = new URLSearchParams(location.hash.split("?")[1]);
    return share
      ? Object.fromEntries(keys.map((k) => [k, params.get(k) || ""]))
      : {};
  });
  const [page, move] = useState(0);
  function change(patch: Settings) {
    setSettings((prev) => ({ ...prev, ...patch }));
    move(0);
    if (share) {
      const [path, query] = location.hash.split("?");
      const params = new URLSearchParams(query);
      for (const [key, value] of Object.entries(patch)) {
        if (value) params.set(key, value);
        else params.delete(key);
      }
      history.replaceState(
        history.state,
        "",
        path + (params.size ? "?" + params : ""),
      );
    }
  }
  const sizes = [10, 25, 50, 100],
    size = sizes.includes(Number(settings.size))
      ? Number(settings.size)
      : initialSize;
  const query = settings.q || "",
    words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const active = !!query || facets.some((f) => settings[f.key]);
  const order = settings.sort || initialOrder;
  const [sort, direction] = order.split(":");
  const col = columns.find(
    (c) => c.key === sort && (direction === "asc" || direction === "desc"),
  );
  const matches = rows.filter((row) => {
    if (facets.some((f) => settings[f.key] && settings[f.key] !== f.value(row)))
      return false;
    if (!words.length) return true;
    const text = [
      ...columns.map((c) => c.value(row)),
      ...facets.map((f) => f.value(row)),
      ...(extra?.(row) ?? []),
    ]
      .join(" ")
      .toLowerCase();
    return words.every((word) => text.includes(word));
  });
  if (col) {
    const key = col.sort ?? col.value;
    matches.sort((a, b) => compare(key(a), key(b), direction === "desc"));
  }
  const last = Math.max(0, Math.ceil(matches.length / size) - 1),
    current = Math.min(page, last),
    start = current * size;
  const shown = matches.slice(start, start + size);
  const tools = (
    <div
      className="toolbar grid-tools"
      role="group"
      aria-label={name + " controls"}
    >
      <label className="search">
        <Search size={16} aria-hidden />
        <input
          aria-label={searchLabel || "Search " + name}
          placeholder={placeholder || "Search " + name + "…"}
          value={query}
          onChange={(e) => change({ q: e.target.value })}
        />
      </label>
      {facets.map((f) => {
        const options = [
          ...new Set(
            [...(f.options ?? rows.map(f.value)), settings[f.key]].filter(
              Boolean,
            ),
          ),
        ].sort(collator.compare);
        return (
          <select
            key={f.key}
            aria-label={f.label}
            value={settings[f.key] || ""}
            onChange={(e) => change({ [f.key]: e.target.value })}
          >
            <option value="">{f.all}</option>
            {options.map((o) => (
              <option key={o} value={o}>
                {f.display?.(o) ?? o}
              </option>
            ))}
          </select>
        );
      })}
      <select
        className={alwaysOrder ? "" : "compact-order"}
        aria-label={"Order " + name}
        value={col ? order : ""}
        onChange={(e) => change({ sort: e.target.value })}
      >
        {!initialOrder && <option value="">Default order</option>}
        {columns.flatMap((c) =>
          ["asc", "desc"].map((dir) => (
            <option key={c.key + dir} value={c.key + ":" + dir}>
              {c.label} · {dir === "asc" ? "ascending" : "descending"}
            </option>
          )),
        )}
      </select>
      {active && (
        <button
          className="clear-filters"
          onClick={() =>
            change(
              Object.fromEntries(
                ["q", ...facets.map((f) => f.key)].map((k) => [k, ""]),
              ),
            )
          }
        >
          <X size={15} aria-hidden />
          Clear filters
        </button>
      )}
    </div>
  );
  const headings = columns.map((c) => {
    const on = c === col,
      desc = on && direction === "desc",
      Icon = on ? (desc ? ArrowDown : ArrowUp) : ArrowUpDown;
    return (
      <th
        scope="col"
        key={c.key}
        aria-sort={on ? (desc ? "descending" : "ascending") : undefined}
      >
        <button
          title={
            "Sort " + c.label + " " + (on && !desc ? "descending" : "ascending")
          }
          onClick={() =>
            change({ sort: c.key + (on && !desc ? ":desc" : ":asc") })
          }
        >
          <span className="sort-prefix">Sort by </span>
          {c.label}
          <Icon size={14} aria-hidden />
        </button>
        <span className="compact-heading">{c.label}</span>
      </th>
    );
  });
  const footer = (
    <footer className="table-foot grid-foot">
      <span role="status">
        {matches.length ? start + 1 : 0}–{start + shown.length} of{" "}
        {matches.length}
        {matches.length !== rows.length
          ? " matching (" + rows.length + " total)"
          : ""}
      </span>
      {rows.length > 10 && (
        <label>
          Rows per page
          <select
            aria-label={"Rows per page for " + name}
            value={size}
            onChange={(e) => change({ size: e.target.value })}
          >
            {sizes.map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
      )}
      {last > 0 && (
        <div className="pager">
          <button disabled={!current} onClick={() => move(current - 1)}>
            Previous
          </button>
          <span>
            Page {current + 1} of {last + 1}
          </span>
          <button disabled={current === last} onClick={() => move(current + 1)}>
            Next
          </button>
        </div>
      )}
    </footer>
  );
  return { name, columns, tools, headings, footer, shown, active };
}
export function RowTable<T>({
  view,
  rowKey,
  empty,
  selection,
  above,
}: {
  view: ReturnType<typeof useRows<T>>;
  rowKey: (row: T) => string;
  empty: string;
  selection?: { head: ReactNode; cell: (row: T) => ReactNode };
  above?: ReactNode;
}) {
  return (
    <div className="resource-grid">
      {view.tools}
      {above}
      <div className="table-wrap">
        <table aria-label={view.name} role="table">
          <thead role="rowgroup">
            <tr role="row">
              {selection && (
                <th scope="col" className="pick-cell">
                  {selection.head}
                  <span className="compact-heading">Select page</span>
                </th>
              )}
              {view.headings}
            </tr>
          </thead>
          <tbody role="rowgroup">
            {view.shown.map((row) => (
              <tr role="row" key={rowKey(row)}>
                {selection && (
                  <td role="cell" className="pick-cell">
                    {selection.cell(row)}
                  </td>
                )}
                {view.columns.map((c, i) => (
                  <td
                    role="cell"
                    key={c.key}
                    className={i === 0 ? "grid-name" : undefined}
                  >
                    {i !== 0 && (
                      <span className="cell-label" aria-hidden>
                        {c.label}
                      </span>
                    )}
                    <div className="cell-content">
                      {c.render ? c.render(row) : (c.value(row) ?? "—")}
                    </div>
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!view.shown.length && (
        <p className="empty">
          {view.active ? "No resources match these filters." : empty}
        </p>
      )}
      {view.footer}
    </div>
  );
}
