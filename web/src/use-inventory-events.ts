import { useEffect, useState } from "react";

/** One connection for the visible namespace. Hidden tabs release their cluster watches. */
export function useInventoryEvents(url: string): number {
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!url) return;
    let stream: EventSource | undefined, timer: number | undefined;
    function refresh() {
      if (document.hidden || timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        setRevision((v) => v + 1);
      }, 700);
    }
    function connect() {
      stream?.close();
      if (document.hidden) return;
      stream = new EventSource(url);
      stream.addEventListener("invalidate", refresh);
    }
    function visibility() {
      connect();
      refresh();
    }
    connect();
    const metrics = window.setInterval(refresh, 60_000);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      stream?.close();
      window.clearInterval(metrics);
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [url]);
  return revision;
}
