import { useState } from "react";
import type { ActivityEntry, ActivityReport } from "./api/generated";
import { useData } from "./use-data";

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
    cursor: string;
    items: ActivityEntry[];
  }>();
  const previous = prior?.scope === scope ? prior : undefined;
  if (previous) params.set("cursor", previous.cursor);
  const read = useData<ActivityReport>("/api/v1/activity?" + params, revision, scope);
  const data = read.data;
  const next = data?.next;
  const invalidItems = !Array.isArray(data?.items) || data.items.some(
    (item) => !item || typeof item.action !== "string" || typeof item.requestId !== "string",
  );
  const invalidCursor = next !== undefined &&
    (typeof next !== "string" || !next || next === previous?.cursor);
  const error = read.error ||
    (!read.busy && (invalidItems || invalidCursor)
      ? "Activity is incomplete. Refresh to try again."
      : undefined);
  const items = error ? undefined : !data ? previous?.items
    : previous ? previous.items.concat(data.items) : data.items;
  const more = items && next && !error && !read.busy ? (
    <button onClick={() => setPrior({ scope, cursor: next, items })}>
      Load older activity
    </button>
  ) : null;
  return { items, error, busy: read.busy, more };
}
