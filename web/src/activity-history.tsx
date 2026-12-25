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

// Keep the first request small. Fetch older evidence only on demand, and
// never append pages from a previous filter or manual refresh.
export function useActivityHistory(
  category: "certificates" | "marketplace",
  revision: number,
  namespace?: string,
) {
  const params = new URLSearchParams({ category, limit: "100" });
  if (namespace) params.set("namespace", namespace);
  const scope = revision + "/" + params;
  const [prior, setPrior] = useState<{
    scope: string;
    cursors: string[];
    items: ActivityEntry[];
  }>();
  const previous = prior?.scope === scope ? prior : undefined;
  const cursor = previous?.cursors.at(-1);
  if (cursor) params.set("cursor", cursor);
  const read = useActivityRead("/api/v1/activity?" + params, revision, scope);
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
  const more = items && next && !error && !read.busy ? (
    <button onClick={() => setPrior({ scope, cursors: [...(previous?.cursors ?? []), next], items })}>
      Load older activity
    </button>
  ) : null;
  return { items, error, busy: read.busy, more };
}
