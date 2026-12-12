import { useState } from "react";
import { preferenceKey } from "./preference-key";
export function useTab<T>(name: string, initial: T): [T, (value: T) => void] {
  const key = preferenceKey(name);
  const [value, set] = useState<T>(() => {
    try {
      return JSON.parse(sessionStorage.getItem(key) ?? "null") ?? initial;
    } catch {
      return initial;
    }
  });
  return [
    value,
    (next) => {
      set(next);
      try {
        sessionStorage.setItem(key, JSON.stringify(next));
      } catch {
        /* Private browsing can block storage. */
      }
    },
  ];
}
export function clearTab() {
  try {
    for (const k of Object.keys(sessionStorage))
      if (k.startsWith("clusterdesk.ui.")) sessionStorage.removeItem(k);
  } catch {}
}
