import { useEffect, useState } from "react";
import type { DNSRecords } from "./api/generated";

export async function request<T>(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(
    path === "marketplace"
      ? "/api/v1/marketplace/external-dns"
      : "/api/v1/dns/" + path,
    {
      method: body ? "POST" : "GET",
      cache: "no-store",
      signal,
      headers: body
        ? { "Content-Type": "application/json", "X-ClusterDesk-Request": "1" }
        : { Accept: "application/json" },
      body: body ? JSON.stringify(body) : undefined,
    },
  );
  if (response.status === 401)
    window.dispatchEvent(new Event("clusterdesk-session-expired"));
  if (!response.ok) {
    const error = await response.json().catch(() => ({}));
    const reason =
      response.status === 403
        ? "Access denied. Check DNS permissions."
        : error.message || error.error?.message
          ? ""
          : "DNS request failed.";
    throw Error(
      [reason, error.message || error.error?.message].filter(Boolean).join(" "),
    );
  }
  return response.json();
}

// Load one destination at a time. Local search and sorting span all returned pages.
export function useRecords(
  destination: string,
  namespace: string,
  revision: number,
) {
  const key = new URLSearchParams({
    destination,
    ...(namespace ? { namespace } : {}),
  }).toString();
  type Result = DNSRecords & { key: string; busy: boolean; error?: string };
  const [result, set] = useState<Result>();
  useEffect(() => {
    if (!destination) {
      set(undefined);
      return;
    }
    const abort = new AbortController();
    set((old) => ({
      key,
      busy: true,
      items: old?.key === key ? old.items : [],
      warnings: [],
    }));
    void readInventory(key, abort.signal).then((page) => {
      if (!abort.signal.aborted) set({ key, ...page, busy: false });
    });
    return () => abort.abort();
  }, [key, destination, revision]);
  return result?.key === key ? result : undefined;
}

export async function readInventory(key: string, signal?: AbortSignal) {
  const seen = new Set<string>(),
    warnings = new Set<string>();
  const items: DNSRecords["items"] = [];
  let cursor = "",
    error = "";
  try {
    do {
      if (seen.has(cursor) || seen.size >= 100)
        throw Error(
          "Inventory stopped at the page limit or a repeated cursor. Narrow the namespace and refresh.",
        );
      seen.add(cursor);
      const q = new URLSearchParams(key);
      if (cursor) q.set("cursor", cursor);
      const page = await request<DNSRecords>("records?" + q, undefined, signal);
      items.push(...(page.items ?? []));
      page.warnings?.forEach((w) => warnings.add(w));
      cursor = page.next ?? "";
    } while (cursor && !signal?.aborted);
  } catch (e) {
    error = String(e instanceof Error ? e.message : e);
  }
  return { items, warnings: [...warnings], error };
}
