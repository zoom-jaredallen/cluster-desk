import { useEffect, useState } from "react";
import type { InstanceTypeList } from "./api/generated";

// Never resolve a portable template against a previous namespace or refresh.
export function useInstanceTypes(namespace: string) {
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<{
    namespace: string;
    revision: number;
    list: InstanceTypeList;
  }>();
  useEffect(() => {
    if (!namespace) return;
    const controller = new AbortController();
    async function load() {
      let list: InstanceTypeList;
      try {
        const response = await fetch(
          "/api/v1/namespaces/" +
            encodeURIComponent(namespace) +
            "/instance-types",
          { cache: "no-store", signal: controller.signal },
        );
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        if (!response.ok) throw Error();
        list = await response.json();
        if (!Array.isArray(list.items) || !Array.isArray(list.warnings))
          throw Error();
      } catch {
        list = {
          items: [],
          warnings: [
            "Instance types are unavailable. Retry or use manual sizing.",
          ],
        };
      }
      if (!controller.signal.aborted) setResult({ namespace, revision, list });
    }
    void load();
    return () => controller.abort();
  }, [namespace, revision]);
  const current =
    result?.namespace === namespace && result.revision === revision
      ? result.list
      : undefined;
  return { list: current, refresh: () => setRevision((v) => v + 1) };
}
