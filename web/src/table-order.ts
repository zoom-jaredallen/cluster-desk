import type { Column, Facet } from "./resource-table";
export type Value = string | number | null | undefined;
export const collator = new Intl.Collator(undefined, {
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

export function orderedRows<T>(
  rows: T[],
  matchesFilters: ((row: T) => boolean) | undefined,
  col: Column<T> | undefined,
  direction: string,
  group: Facet<T> | undefined,
) {
  const matches = matchesFilters
    ? rows.filter((row) => matchesFilters(row))
    : col || group
      ? rows.slice()
      : rows;

  if (col) {
    const key = col.sort ?? col.value;
    const values = new Map<T, Value>();
    for (const row of matches) values.set(row, key(row));
    matches.sort((a, b) =>
      compare(values.get(a), values.get(b), direction === "desc"),
    );
  }
  if (group) {
    const keys = new Map<T, string>();
    for (const row of matches) keys.set(row, group.value(row));
    matches.sort((a, b) => collator.compare(keys.get(a)!, keys.get(b)!));
  }
  return matches;
}

export function statusCounts<T>(rows: T[], value: (row: T) => string) {
  const counts = { "": rows.length, Running: 0, Stopped: 0, Other: 0 };
  for (const row of rows) {
    const status = value(row);
    counts[status === "Running" || status === "Stopped" ? status : "Other"]++;
  }
  return counts;
}
