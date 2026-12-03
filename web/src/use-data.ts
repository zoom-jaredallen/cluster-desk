import { useEffect, useState } from "react";
type Result<T> = {
  url: string;
  data?: T;
  error?: string;
  sampled?: Date;
  busy: boolean;
};
export function useData<T>(url: string, revision: number): Result<T> {
  const [result, setResult] = useState<Result<T>>({ url, busy: true });
  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    setResult((old) =>
      old.url === url
        ? { ...old, error: undefined, busy: true }
        : { url, busy: true },
    );
    async function read() {
      try {
        const response = await fetch(url, {
          credentials: "same-origin",
          headers: { Accept: "application/json" },
          cache: "no-store",
          signal: controller.signal,
        });
        if (!response.ok) {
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
            error: e instanceof Error ? e.message : "Request failed",
          });
      }
    }
    void read();
    return () => controller.abort();
  }, [url, revision]);
  return result.url === url ? result : { url, busy: !!url };
}
