import { useEffect, useMemo, useState } from "react";
import type { ActivityEntry, ActivityReport } from "./api/generated";
import { validActivity } from "./activity-evidence";
import { useData } from "./use-data";

const incomplete = "Activity is incomplete. Refresh to try again.";

// Validate once per response, including legacy unpaged reads and DNS history.
export function useActivityRead(url: string, revision: number, scope?: string) {
  const read = useData<ActivityReport>(url, revision, scope, 12_000);
  const valid = useMemo(() => validActivity(read.data), [read.data]);
  if (url && !read.error && !valid)
    return { ...read, data: undefined, error: read.busy ? undefined : incomplete };
  return read;
}

// The main table sorts and searches localized display values. When a view
// needs the whole history, replace the preview with one consistent snapshot.
// Never append a fresh snapshot to earlier rows or chase a chain of cursors.
export function useMainActivity(
  enabled: boolean,
  namespace: string,
  revision: number,
  scope: string,
) {
  const [expanded, expand] = useState<string>();
  const identity = JSON.stringify([scope, namespace]);
  const full = enabled && expanded === identity;
  const cancelExpansion = full ? () => expand(undefined) : undefined;
  useEffect(() => {
    if (!full) expand(undefined);
  }, [full]);
  const params = new URLSearchParams();
  if (!full) params.set("limit", "100");
  if (namespace) params.set("namespace", namespace);
  const { read, items, loadMore } = useActivityPages(params, revision, enabled, scope);
  // A continuation on the unpaged request cannot satisfy global controls.
  if (full && read.data?.next)
    return { ...read, data: undefined, error: incomplete, cancelExpansion, loadAll: undefined, loadMore: undefined };
  return {
    ...read,
    data: read.data && items ? { items } : undefined,
    loadMore,
    cancelExpansion,
    loadAll: loadMore ? () => expand(identity) : undefined,
  };
}

export function useActivityHistory(
  category: "certificates" | "marketplace",
  revision: number,
  namespace?: string,
) {
  const params = new URLSearchParams({ category, limit: "100" });
  if (namespace) params.set("namespace", namespace);
  const { read, items, loadMore } = useActivityPages(params, revision, true);
  const more = loadMore && !read.busy ? (
    <button onClick={loadMore}>Load older activity</button>
  ) : null;
  return { items, error: read.error, busy: read.busy, more };
}

// Keep the first request small. Fetch older evidence only on demand, and
// never append pages from a previous filter or manual refresh.
function useActivityPages(
  params: URLSearchParams,
  revision: number,
  enabled: boolean,
  readScope?: string,
) {
  // Invalidate both the accumulated rows and the displayed continuation
  // before a refresh starts. An earlier cursor cannot supersede that read.
  const scope = enabled ? JSON.stringify([readScope, revision, params.toString()]) : "";
  const [prior, setPrior] = useState<{
    scope: string;
    cursors: string[];
    items: ActivityEntry[];
  }>();
  const previous = prior?.scope === scope ? prior : undefined;
  const cursor = previous?.cursors.at(-1);
  if (cursor) params.set("cursor", cursor);
  const url = "/api/v1/activity" + (params.size ? "?" + params : "");
  const read = useActivityRead(enabled ? url : "", revision, scope);
  useEffect(() => {
    if (prior && prior.scope !== scope) setPrior(undefined);
    // Keep the failed URL stable until a deliberate refresh. Dropping its
    // cursor here would issue a first-page read after an access denial.
    else if (prior?.items.length && (read.status === 401 || read.status === 403))
      setPrior({ scope, cursors: prior.cursors.slice(-1), items: [] });
  }, [prior, scope, read.status]);
  const data = read.data;
  const next = data?.next;
  const error = read.error || (next && previous?.cursors.includes(next) ? incomplete : undefined);
  const items = useMemo(() => {
    if (error) return;
    if (!data) return previous?.items;
    return previous ? previous.items.concat(data.items) : data.items;
  }, [data, previous, error]);
  const loadMore = items && next && !error
    ? () => setPrior({ scope, cursors: [...(previous?.cursors ?? []), next], items })
    : undefined;
  return { read: { ...read, error }, items, loadMore };
}
