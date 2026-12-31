import { ChevronLeft, ChevronRight, FilterX } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { createPortal } from "react-dom";
import { Drawer } from "./components";
import { Check, ChevronDown, Inbox, ListFilter } from "lucide-react";
import {
  TableSettings,
  usePresentation,
  type ControlledPresentation,
} from "./table-presentation";
import { Fragment, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Search } from "lucide-react";

import { collator, orderedRows, statusCounts, type Value } from "./table-order";
export type Column<T> = {
  initiallyHidden?: boolean;
  searchable?: boolean;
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
// Measure a page once per layout, never while scrolling or paging between
// differently sized rows. Wrapped rows can scroll inside the same budget.
function usePageFit(enabled: boolean, layoutKey: string, start: number) {
  const footer = useRef<HTMLElement>(null);
  const [capacity, setCapacity] = useState(0);
  useLayoutEffect(() => {
    const foot = footer.current;
    const body = foot?.previousElementSibling;
    if (
      !enabled || !foot || !(body instanceof HTMLElement) ||
      !body.matches(".table-wrap, .activity-list")
    ) return;
    const tray = document.querySelector(".vm-tray");
    body.classList.add("paged-rows");
    const panel = foot.parentElement!;
    const fit = () => {
      const item = body.querySelector("tbody tr:not(.table-group), :scope > li");
      if (!item) return;
      const top = body.getBoundingClientRect().top + window.scrollY;
      const bottom = (tray?.getBoundingClientRect().height ?? 0) + foot.offsetHeight;
      // Short viewports and partial results can leave less than one tall card.
      const minimum = innerHeight <= 680 ? 76 : 160;
      const available = Math.max(minimum, Math.floor(innerHeight - top - bottom - 12));
      const head = body.querySelector("thead")?.getBoundingClientRect().height ?? 0;
      const height = item.getBoundingClientRect().height;
      if (!height) return;
      // Keep the same page boundaries throughout this layout.
      body.style.maxHeight = available + "px";
      setCapacity(Math.max(1, Math.min(100, Math.floor((available - head - 2) / height))));
    };
    fit();
    const observer = new ResizeObserver(fit);
    for (const child of panel.children) {
      if (child !== body) observer.observe(child);
    }
    // Notices and disclosures before the table can move the first row.
    for (const sibling of panel.parentElement?.children ?? []) {
      if (sibling === panel) break;
      observer.observe(sibling);
    }
    if (tray) observer.observe(tray);
    document.querySelectorAll(".pagehead, .topbar").forEach(el => observer.observe(el));
    window.addEventListener("resize", fit);
    return () => {
      window.removeEventListener("resize", fit);
      observer.disconnect();
      body.classList.remove("paged-rows");
      body.style.removeProperty("max-height");
    };
  }, [enabled, layoutKey]);
  useLayoutEffect(() => {
    const body = footer.current?.previousElementSibling;
    if (body?.matches(".table-wrap, .activity-list")) body.scrollTop = 0;
  }, [start]);
  return { footer, capacity };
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
  sharePage?: boolean;
  queryPrefix?: string;
  initialSize?: number;
  initialOrder?: string;
  alwaysOrder?: boolean;
  collapseFacets?: boolean | "phone" | "drawer";
  fitRevision?: number;
  presentation?: ControlledPresentation;
  groups?: Facet<T>[];
  quickStatus?: boolean;
  // Opt in only for immutable snapshots with pure, stable value selectors.
  stableSelectors?: boolean;
  // Fetch one more batch only when the operator crosses the loaded rows.
  loadMore?: () => void;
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
  sharePage,
  queryPrefix,
  initialSize,
  initialOrder = "",
  alwaysOrder,
  collapseFacets: collapsible = false,
  fitRevision,
  presentation: controlled,
  groups = facets,
  quickStatus = false,
  stableSelectors = false,
  loadMore,
}: Options<T>) {
  const [expanded, setExpanded] = useState(false);
  const breakpoint = collapsible === "drawer" ? "(max-width: 900px)" : "(max-width: 610px)";
  const [phone, setPhone] = useState(
    () => typeof collapsible === "string" && matchMedia(breakpoint).matches,
  );
  useEffect(() => {
    if (typeof collapsible !== "string") return;
    const media = matchMedia(breakpoint);
    const sync = () => {
      setPhone(media.matches);
      if (!media.matches) setExpanded(false);
    };
    sync();
    media.addEventListener("change", sync);
    return () => media.removeEventListener("change", sync);
  }, [breakpoint, collapsible]);
  const drawer = collapsible === "drawer" && phone;
  const collapseFacets =
    typeof collapsible === "string" ? phone && facets.length > 0 : collapsible;
  const presentation = usePresentation(name, columns, controlled);
  const keys = ["q", "sort", "size", "groupBy", ...facets.map((f) => f.key)];
  const queryKey = (key: string) =>
    queryPrefix ? queryPrefix + "-" + key : key;
  function readSettings(): Settings {
    const params = new URLSearchParams(location.hash.split("?")[1]);
    const defaults: Settings = {
      sort: presentation.layout.sort || "",
      size: presentation.layout.size || "",
      groupBy: presentation.layout.groupBy || "",
    };
    return Object.fromEntries(
      keys.map((k) => [
        k,
        (share ? params.get(queryKey(k)) : null) ?? defaults[k] ?? "",
      ]),
    );
  }
  function readPage() {
    const params = new URLSearchParams(location.hash.split("?")[1]);
    const initial = Number(params.get(queryKey("page")));
    return share && sharePage && Number.isSafeInteger(initial) && initial > 0
      ? initial - 1
      : 0;
  }
  const [settings, setSettings] = useState(readSettings);
  const [page, setPage] = useState(readPage);
  // A bookmark can change the table query without changing the mounted route.
  // Keep the listener installed across shell renders during the same event.
  const restoreBookmark = useEffectEvent(() => {
    setSettings(readSettings());
    setPage(readPage());
  });
  useEffect(() => {
    if (!share) return;
    const restore = () => restoreBookmark();
    window.addEventListener("hashchange", restore);
    return () => window.removeEventListener("hashchange", restore);
  }, [share]);
  function shareSettings(patch: Settings) {
    if (share) {
      const [path, query] = location.hash.split("?");
      const params = new URLSearchParams(query);
      for (const [key, value] of Object.entries(patch)) {
        if (value) params.set(queryKey(key), value);
        else params.delete(queryKey(key));
      }
      history.replaceState(
        history.state,
        "",
        path + (params.size ? "?" + params : ""),
      );
      window.dispatchEvent(new Event("clusterdesk-view-change"));
    }
  }
  function change(patch: Settings, persist = true) {
    if (persist && ["size", "sort", "groupBy"].some((k) => k in patch)) {
      const next = { ...presentation.layout };
      for (const key of ["size", "sort", "groupBy"] as const)
        if (key in patch) next[key] = patch[key];
      presentation.save(next);
    }
    setSettings((prev) => ({ ...prev, ...patch }));
    setPage(0);
    shareSettings(sharePage ? { ...patch, page: "" } : patch);
  }
  function move(next: number) {
    setPage(next);
    if (sharePage) shareSettings({ page: next ? String(next + 1) : "" });
  }
  const query = settings.q || "",
    words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const active = !!query || facets.some((f) => settings[f.key]);
  const order = settings.sort || initialOrder;
  const [sort, direction] = order.split(":");
  const col = columns.find(
    (c) => c.key === sort && (direction === "asc" || direction === "desc"),
  );
  // Keep one snapshot, never a history of search queries. Build text lazily
  // so opening a table or using a facet alone does no formatting work.
  const searchText = useMemo(
    () => stableSelectors ? new Map<T, string>() : undefined,
    [stableSelectors, rows, columns, facets, extra],
  );
  function rowText(row: T) {
    const cached = searchText?.get(row);
    if (cached !== undefined) return cached;
    const text = [
      ...columns.map((c) => c.searchable === false ? "" : c.value(row)),
      ...facets.map((f) => f.value(row)),
      ...(extra?.(row) ?? []),
    ].join(" ").toLowerCase();
    searchText?.set(row, text);
    return text;
  }
  function matchesFilters(row: T, except?: string) {
    const excluded = facets.some((f) => {
      if (f.key === except) return false;
      const value = settings[f.key];
      if (!value) return false;
      if (quickStatus && f.key === "status" && value === "Other")
        return ["Running", "Stopped"].includes(f.value(row));
      return value !== f.value(row);
    });
    if (excluded) return false;
    if (!words.length) return true;
    const text = rowText(row);
    return words.every((word) => text.includes(word));
  }
  const group = groups.find((g) => g.key === settings.groupBy);
  const ordered = useMemo(
    () => stableSelectors ? orderedRows(rows, undefined, col, direction, group) : rows,
    [stableSelectors, rows, col, direction, group],
  );
  const matches = stableSelectors
    ? active ? ordered.filter((row) => matchesFilters(row)) : ordered
    : orderedRows(rows, active ? matchesFilters : undefined, col, direction, group);
  const sizes = [10, 25, 50, 100];
  const fixed = sizes.includes(Number(settings.size))
    ? Number(settings.size)
    : settings.size === "auto"
      ? undefined
      : initialSize;
  const [fit, setFit] = useState(10);
  const size = fixed ?? (rows.length > 10 ? fit : 10);
  const last = Math.max(0, Math.ceil(matches.length / size) - 1),
    current = Math.min(page, last),
    start = current * size;
  const hasMore = !!loadMore;
  const globalView = active || order !== initialOrder || !!group;
  const needsAll = hasMore && globalView;
  const shown = matches.slice(start, start + size);
  const { footer: footerRef, capacity } = usePageFit(
    matches.length > 0 && rows.length > 10,
    JSON.stringify([presentation.dense, settings.groupBy, expanded, phone, fixed, name, fitRevision]),
    start,
  );
  const measured = useRef(false);
  useLayoutEffect(() => {
    if (fixed || !capacity) return;
    // Resolve a shared page number at the first measured size. On resize,
    // keep the first previously visible result on the new page.
    if (measured.current && fit !== capacity && current > 0)
      move(Math.floor(start / capacity));
    measured.current = true;
    setFit(capacity);
  }, [capacity, fixed]);
  const status = quickStatus
    ? facets.find((f) => f.key === "status")
    : undefined;
  const totals = status && statusCounts(rows, status.value);
  const quick = totals && (
    <div role="group" aria-label="VM status" className="inventory-status">
      {(["", "Running", "Stopped", "Other"] as const).map((value) => {
        const count = totals[value];
        return (
          <button
            type="button"
            key={value}
            aria-pressed={(settings.status || "") === value}
            onClick={() => change({ status: value })}
          >
            {value || "All"} <span>{count}</span>
          </button>
        );
      })}
    </div>
  );
  const orderControl = (
    <select
      className={
        drawer || alwaysOrder
          ? ""
          : "compact-order" +
            (collapseFacets && !expanded ? " collapsed-order" : "")
      }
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
  );
  const filters = (
    <>
      {(!collapseFacets || expanded) &&
        facets.map((f) => {
          const options = [
            ...new Set(
              [...(f.options ?? rows.map(f.value)), settings[f.key]].filter(
                Boolean,
              ),
            ),
          ].sort(collator.compare);
          if (options.length > 20)
            return (
              <SearchFilter
                key={f.key}
                label={f.label}
                all={f.all}
                options={options}
                display={f.display}
                value={settings[f.key] || ""}
                select={(v) => change({ [f.key]: v })}
              />
            );
          const select = (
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
          return drawer ? (
            <label key={f.key} className="field">{f.label}{select}</label>
          ) : select;
        })}
      {drawer ? <label className="field">Sort by{orderControl}</label> : orderControl}
      {active && (
        <IconButton
          name="Clear filters"
          icon={<FilterX />}
          className="clear-filters"
          onClick={() =>
            change(
              Object.fromEntries(
                ["q", ...facets.map((f) => f.key)].map((k) => [k, ""]),
              ),
            )
          }
        />
      )}
    </>
  );
  const activeFacets = facets.filter(f=>settings[f.key]).length;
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
      {collapseFacets && (
        <IconButton
          className="table-filters"
          name={activeFacets ? "Filters (" + activeFacets + ")" : "Filters"}
          icon={<><ListFilter/>{activeFacets > 0 && <b aria-hidden="true">{activeFacets}</b>}</>}
          aria-haspopup={drawer ? "dialog" : undefined}
          aria-expanded={expanded}
          onClick={() => setExpanded((v) => !v)}
        />
      )}
      {drawer && expanded
        ? createPortal(
            <Drawer
              title={"Filter " + name}
              onClose={() => setExpanded(false)}
              footer={
                <button className="primary" onClick={() => setExpanded(false)}>
                  Done
                </button>
              }
            >
              <div className="phone-filters">{filters}</div>
            </Drawer>,
            document.body,
          )
        : !drawer && filters}
    </div>
  );
  function heading(c: Column<T>) {
    const on = c === col,
      desc = on && direction === "desc",
      Icon = on ? (desc ? ArrowDown : ArrowUp) : ArrowUpDown;
    return (
      <th
        scope="col"
        key={c.key}
        style={{ minWidth: presentation.layout.widths?.[c.key] || undefined }}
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
  }

  const footer = (
    <footer ref={footerRef} className="table-foot grid-foot">
      <span role="status">
        {matches.length ? start + 1 : 0}–{start + shown.length} of{" "}
        {matches.length}{hasMore && "+"}
        {matches.length !== rows.length
          ? " matching (" + rows.length + " total)"
          : ""}
      </span>
      {(rows.length > 10 || last > 0) && (
        <label>
          <span>Rows per page</span>
          <select
            aria-label={"Rows per page for " + name}
            value={fixed ?? "auto"}
            onChange={(e) => change({ size: e.target.value })}
          >
            <option value="auto">Fit to screen</option>
            {sizes.map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
      )}
      {(last > 0 || hasMore) && (
        <div className="pager">
          <IconButton
            name="Previous"
            icon={<ChevronLeft />}
            disabled={!current}
            onClick={() => move(current - 1)}
          />
          <span>
            Page {current + 1}{!hasMore && " of " + (last + 1)}
          </span>
          <IconButton
            name="Next"
            icon={<ChevronRight />}
            disabled={current === last && !hasMore}
            onClick={() => {
              if ((current + 2) * size > rows.length) loadMore?.();
              move(current + 1);
            }}
          />
        </div>
      )}
    </footer>
  );
  const visible = presentation.ordered.filter(presentation.visible);
  const settingsControl = (
    <TableSettings
      name={name}
      presentation={presentation}
      groups={groups}
      groupBy={group?.key || ""}
      changeGroup={(groupBy) => change({ groupBy })}
      reset={() => {
        presentation.reset();
        change(Object.fromEntries(keys.map((k) => [k, ""])), false);
      }}
    />
  );
  return {
    name,
    tools,
    footer,
    shown,
    missingPage: page > last ? page + 1 : undefined,
    needsAll,
    globalView,
    active,
    facetShortcut(key: string, value: string) {
      const facet = facets.find((f) => f.key === key);
      const pressed = settings[key] === value;
      return {
        pressed,
        count: facet
          ? rows.reduce((count, row) =>
              facet.value(row) === value && (!active || matchesFilters(row, key))
                ? count + 1 : count, 0)
          : 0,
        toggle: () => change({ [key]: pressed ? "" : value }),
      };
    },
    quick,
    group,
    visible,
    visibleHeadings: visible.map(heading),
    dense: presentation.dense,
    tableTools: (
      <div className="table-controls">
        {presentation.failed && (
          <span role="alert">
            Browser storage is unavailable. Local changes last until you leave
            this table.
          </span>
        )}
        {tools}
        {settingsControl}
        {col && !visible.includes(col) && (
          <button type="button" onClick={() => change({ sort: "" })}>
            Sorted by {col.label} · Clear
          </button>
        )}
      </div>
    ),
  };
}
export function RowTable<T>({
  view,
  rowKey,
  empty,
  selection,
  activateRow,
  above,
  rowActions,
}: {
  view: ReturnType<typeof useRows<T>>;
  rowKey: (row: T) => string;
  empty: ReactNode;
  selection?: { head: ReactNode; cell: (row: T) => ReactNode };
  activateRow?: (row: T) => void;
  above?: ReactNode;
  rowActions?: (row: T) => ReactNode;
}) {
  if (!view.shown.length && !view.active)
    return (
      <div className="resource-grid">
        {above}
        <div className="empty inventory-empty" role="status">
          <Inbox size={25} aria-hidden />
          <span>{empty}</span>
        </div>
      </div>
    );
  return (
    <div className={"resource-grid" + (view.dense ? " table-dense" : "")}>
      {view.quick}
      {view.tableTools}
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
              {view.visibleHeadings}
              {rowActions && (
                <th scope="col">
                  <span className="sort-prefix">Row actions</span>
                </th>
              )}
            </tr>
          </thead>
          <tbody role="rowgroup">
            {view.shown.map((row, index) => (
              <Fragment key={rowKey(row)}>
                {view.group &&
                  (index === 0 ||
                    view.group.value(row) !==
                      view.group.value(view.shown[index - 1])) && (
                    <tr className="table-group">
                      <td
                        colSpan={
                          view.visible.length +
                          Number(!!selection) +
                          Number(!!rowActions)
                        }
                      >
                        {view.group.display?.(view.group.value(row)) ||
                          view.group.value(row) ||
                          "Unassigned"}
                      </td>
                    </tr>
                  )}
                <tr
                  role="row"
                  onClick={
                    activateRow
                      ? (event) => {
                          if (
                            !(event.target instanceof Element) ||
                            event.target.closest(
                              "button,input,select,textarea,a,label,dialog",
                            ) ||
                            window.getSelection()?.toString()
                          )
                            return;
                          activateRow(row);
                        }
                      : undefined
                  }
                >
                  {selection && (
                    <td role="cell" className="pick-cell">
                      {selection.cell(row)}
                    </td>
                  )}
                  {view.visible.map((c, i) => (
                    <td
                      role="cell"
                      key={c.key}
                      data-column={c.key}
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
                  {rowActions && (
                    <td className="table-actions">{rowActions(row)}</td>
                  )}
                </tr>
              </Fragment>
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

// Keep small facets native. Large inventories need search without mounting hundreds of options.
function SearchFilter({
  label,
  all,
  value,
  options,
  display = (v) => v,
  select,
}: {
  label: string;
  all: string;
  value: string;
  options: string[];
  display?: (v: string) => string;
  select: (v: string) => void;
}) {
  const [open, setOpen] = useState(false),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(0);
  const term = open ? query.trim().toLowerCase() : "";
  const matches = term
    ? options.filter((v) => display(v).toLowerCase().includes(term))
    : options;
  const size = 10,
    index = Math.min(page, Math.max(0, Math.ceil(matches.length / size) - 1));
  function choose(v: string) {
    select(v);
    setOpen(false);
  }
  const current = value ? display(value) : all;
  return (
    <>
      <button
        className="facet-trigger"
        aria-haspopup="dialog"
        aria-label={label + ", " + current}
        onClick={() => {
          setQuery("");
          setPage(0);
          setOpen(true);
        }}
      >
        <span>{current}</span>
        <ChevronDown size={15} />
      </button>
      {open &&
        createPortal(
          <Drawer title={label} onClose={() => setOpen(false)}>
            <div className="ns-picker">
              <input
                type="search"
                aria-label={"Search " + label.toLowerCase()}
                placeholder="Search options…"
                value={query}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setPage(0);
                }}
                onKeyDown={(e) => {
                  if (
                    e.key === "Enter" &&
                    !e.nativeEvent.isComposing &&
                    matches.length === 1
                  ) {
                    // Focus returns to the trigger before the browser activates Enter.
                    e.preventDefault();
                    choose(matches[0]);
                  }
                }}
              />
              <div className="ns-options">
                {["", ...matches.slice(index * size, (index + 1) * size)].map(
                  (v) => (
                    <button
                      key={v}
                      className="ns-option"
                      aria-pressed={value === v}
                      onClick={() => choose(v)}
                    >
                      <span>{v ? display(v) : all}</span>
                      {value === v && <Check size={16} />}
                    </button>
                  ),
                )}
              </div>
              <div className="ns-paging">
                <span role="status">
                  {matches.length
                    ? index * size +
                      1 +
                      "–" +
                      Math.min(matches.length, (index + 1) * size) +
                      " of " +
                      matches.length
                    : "No matching options"}
                </span>
                {matches.length > size && (
                  <>
                    <button
                      disabled={!index}
                      onClick={() => setPage(index - 1)}
                    >
                      Previous
                    </button>
                    <button
                      disabled={(index + 1) * size >= matches.length}
                      onClick={() => setPage(index + 1)}
                    >
                      Next
                    </button>
                  </>
                )}
              </div>
            </div>
          </Drawer>,
          document.body,
        )}
    </>
  );
}
