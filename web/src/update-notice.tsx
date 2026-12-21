import { useEffect, useState } from "react";
import type { ConsoleUpdate } from "./api/generated";
import { deskRequest } from "./desk-profile";
import { preferenceKey } from "./preference-key";

const changed = "clusterdesk-update-notice";
export function remindLater(target: string) {
  localStorage.setItem(
    preferenceKey("update-" + target),
    String(Date.now() + 7 * 86400000),
  );
  window.dispatchEvent(new Event(changed));
}

export function useUpdateNotice(profile?: string) {
  const [target, setTarget] = useState("");
  useEffect(() => {
    setTarget("");
    if (!profile) return;
    const abort = new AbortController();
    const refresh = () => {
      if (document.hidden) return;
      deskRequest<ConsoleUpdate>("updates", "GET", undefined, {}, abort.signal)
        .then((data) => {
          const v = data.target;
          setTarget(
            v &&
              !Number.isNaN(Date.parse(data.lastCheck || "")) &&
              Number(localStorage.getItem(preferenceKey("update-" + v))) <=
                Date.now()
              ? v
              : "",
          );
        })
        .catch(() => setTarget(""));
    };
    refresh();
    const initial = setTimeout(refresh, 35000);
    const interval = setInterval(refresh, 3600000);
    window.addEventListener(changed, refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      abort.abort();
      clearTimeout(initial);
      clearInterval(interval);
      window.removeEventListener(changed, refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [profile]);
  return profile ? target : "";
}
