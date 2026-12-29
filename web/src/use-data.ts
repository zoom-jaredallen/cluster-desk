import { combineRefresh } from "./use-inventory-events";
import { errorMessage } from "./json-request";
import { useEffect, useRef, useState } from "react";
export type Result<T> = {
  url: string;
  data?: T;
  error?: string;
  status?: number;
  sampled?: Date;
  sampledRevision?: number;
  // The section actually read, after merge fallback and queued invalidations.
  sampledSection?: string;
  // A partial update can retain older rows. Only certify a complete read.
  fullReadStarted?: number;
  busy: boolean;
};
type Incremental<T> = {
  scope: string;
  revision: number;
  filter: string;
  parameter: "section" | "kind" | "eventRevision";
  sample?: (previous?: T, next?: T) => void;
  canMerge: (old: T, filter: string) => boolean;
  merge: (old: T, next: T, filter: string) => T | undefined;
};
export function useData<T>(
  url: string,
  revision: number,
  source?: Incremental<T> | string,
  timeoutMs = 0,
  retryGateway = false,
): Result<T> {
  const change = typeof source === "string" ? undefined : source;
  const scope = typeof source === "string" ? source : source?.scope;
  const [result, setResult] = useState<Result<T> & { scope?: string }>({
    url, scope, busy: true,
  });
  const refresh = useRef<((filter: string) => void) | undefined>(undefined);
  const last = useRef({ url: "", revision: -1, event: -1 });
  useEffect(() => {
    if (!url) {
      setResult({ url: "", busy: false });
      return;
    }
    // undefined means idle. An empty filter requests a full read and wins
    // over any queued section or kind, regardless of arrival order.
    let pending: string | undefined;
    let running = false;
    let current: T | undefined;
    const controller = new AbortController();
    async function read(filter = "") {
      if (controller.signal.aborted) return;
      if (running) {
        pending = combineRefresh(pending, filter);
        return;
      }
      running = true;
      // Capture the initiating revision before any newer refresh is queued.
      const sampledRevision = last.current.revision;
      const started = Date.now();
      setResult((old) =>
        old.url === url && old.scope === scope
          ? { ...old, error: undefined, busy: true }
          : { url, scope, busy: true },
      );
      let status: number | undefined;
      try {
        const partial =
          change && current !== undefined && filter && change.canMerge(current, filter);
        const target = partial
          ? `${url}${url.includes("?") ? "&" : "?"}${change.parameter}=${encodeURIComponent(filter)}`
          : url;
        const options: RequestInit = {
          credentials: "same-origin",
          headers: { Accept: "application/json" },
          cache: "no-store",
          signal: timeoutMs
            ? AbortSignal.any([
                controller.signal,
                AbortSignal.timeout(timeoutMs),
              ])
            : controller.signal,
        };
        let response = await fetch(target, options);
        // Only opt-in GETs. Keep the current view mounted while recovering
        // from a transient gateway failure. Never replay a change request.
        if (retryGateway && response.status === 502) {
          await response.body?.cancel().catch(() => {});
          await new Promise((resolve) => setTimeout(resolve, 400));
          options.signal?.throwIfAborted();
          response = await fetch(target, options);
        }
        if (controller.signal.aborted) return;
        status = response.status;
        if (!response.ok) {
          if (partial && [403, 404].includes(response.status)) {
            current = undefined;
            setResult({ url, scope, busy: true });
            pending = "";
            return;
          }
          if (
            response.status === 401 &&
            url !== "/api/v1/session" &&
            !controller.signal.aborted
          )
            window.dispatchEvent(new Event("clusterdesk-session-expired"));
          const detail = await response.json().catch(() => ({}));
          const message = errorMessage(detail);
          throw new Error(
            [response.status + " " + response.statusText, message]
              .filter(Boolean)
              .join(" · "),
          );
        }
        const next = (await response.json()) as T;
        const data =
          partial && current !== undefined
            ? change.merge(current, next, filter)
            : next;
        if (data === undefined) {
          if (!controller.signal.aborted) setResult({ url, scope, busy: true });
          current = undefined;
          pending = "";
          return;
        }
        if (controller.signal.aborted) return;
        change?.sample?.(current, data);
        current = data;
        setResult({
          url, scope, data, busy: false, sampled: new Date(), sampledRevision,
          sampledSection: partial ? filter : undefined,
          fullReadStarted: partial ? undefined : started,
        });
      } catch (e) {
        if (!controller.signal.aborted) change?.sample?.();
        current = undefined;
        if (!controller.signal.aborted)
          setResult({
            url,
            scope,
            busy: false,
            status,
            error: e instanceof Error ? e.message : "Request failed",
          });
      } finally {
        running = false;
        if (pending !== undefined && !controller.signal.aborted) {
          const next = pending;
          pending = undefined;
          void read(next);
        }
      }
    }
    refresh.current = (filter) => void read(filter);
    return () => {
      refresh.current = undefined;
      controller.abort();
    };
  }, [url, scope, change?.merge, change?.sample, change?.parameter, timeoutMs, retryGateway]);
  useEffect(() => {
    const event = change?.revision ?? 0;
    const old = last.current;
    last.current = { url, revision, event };
    refresh.current?.(
      old.url === url && old.revision === revision && old.event !== event
        ? (change?.filter ?? "")
        : "",
    );
  }, [
    url,
    scope,
    revision,
    change?.revision,
    change?.merge,
    change?.sample,
    change?.parameter,
    timeoutMs,
    retryGateway,
  ]);
  return result.url === url && result.scope === scope ? result : { url, busy: !!url };
}
