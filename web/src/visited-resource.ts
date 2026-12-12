import { createContext, useContext, useEffect } from "react";

// Detail pages already have an authorised response. Report just its identity
// instead of fetching an entire directory to record a visit.
export const VisitedResource = createContext<(url: string) => void>(() => {});
export function useVisitedResource(uid?: string) {
  const report = useContext(VisitedResource);
  const route = location.hash;
  const [path, query] = route.split("?");
  const q = new URLSearchParams(query);
  const mismatch = !!q.get("uid") && !!uid && q.get("uid") !== uid;
  useEffect(() => {
    if (!uid || mismatch) return;
    const clean = new URLSearchParams();
    const params = new URLSearchParams(query);
    for (const key of [
      "namespace",
      "scope",
      "claim",
      "certificate",
      "view",
      "tab",
    ]) {
      const value = params.get(key);
      if (value) clean.set(key, value);
    }
    clean.set("uid", uid);
    report(path + "?" + clean);
    return () => report("");
  }, [report, uid, mismatch, path, query]);
  return mismatch;
}
