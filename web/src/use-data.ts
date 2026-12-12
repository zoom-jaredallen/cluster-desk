import { useEffect, useRef, useState } from "react";
type Result<T> = {
  url: string;
  data?: T;
  error?: string;
  status?: number;
  sampled?: Date;
  busy: boolean;
};
export function useData<T>(url: string, revision: number, timeoutMs=0): Result<T> {
  const [result, setResult] = useState<Result<T>>({ url, busy: true });
  const refresh = useRef<(() => void) | undefined>(undefined);
  useEffect(() => {
    if (!url) {
      setResult({ url: "", busy: false });
      return;
    }
    let pending = false;
    let running = false;
    const controller = new AbortController();
    async function read() {
      if (running) {
        pending = true;
        return;
      }
      running = true;
      setResult((old) =>
        old.url === url
          ? { ...old, error: undefined, busy: true }
          : { url, busy: true },
      );
      let status: number | undefined;
      try {
        const response = await fetch(url, {
          credentials: "same-origin",
          headers: { Accept: "application/json" },
          cache: "no-store",
          signal: timeoutMs ? AbortSignal.any([controller.signal,AbortSignal.timeout(timeoutMs)]) : controller.signal,
        });
        status = response.status;
        if (!response.ok) {
          if (
            response.status === 401 &&
            url !== "/api/v1/session" &&
            !controller.signal.aborted
          )
            window.dispatchEvent(new Event("clusterdesk-session-expired"));
          const detail = await response.json().catch(() => ({}));
          const message =
            detail.message ||
            detail.error?.message ||
            (typeof detail.error === "string" ? detail.error : "");
          throw new Error(
            [response.status + " " + response.statusText, message]
              .filter(Boolean)
              .join(" · "),
          );
        }
        const data = (await response.json()) as T;
        if (!controller.signal.aborted)
          setResult({ url, data, busy: false, sampled: new Date() });
      } catch (e) {
        if (!controller.signal.aborted)
          setResult({
            url,
            busy: false,
            status,
            error: e instanceof Error ? e.message : "Request failed",
          });
      } finally {
        running = false;
        if (pending && !controller.signal.aborted) {
          pending = false;
          void read();
        }
      }
    }
    refresh.current = () => void read();
    return () => {
      refresh.current = undefined;
      controller.abort();
    };
  }, [url,timeoutMs]);
  useEffect(() => {
    refresh.current?.();
  }, [url, revision,timeoutMs]);
  return result.url === url ? result : { url, busy: !!url };
}
