import { useEffect } from "react";
import type { useConsoleSession } from "./use-console-session";
import { clearTab } from "./tab-memory";
import { pageURL } from "./resource-route";
import { preferenceKey, setPreferenceScope } from "./preference-key";

export function useConsolePreferences(
  { clusterID, actor, session, sessionKey, enabled }: ReturnType<typeof useConsoleSession>,
  context: string,
) {
  setPreferenceScope(
    clusterID,
    actor,
    session.data?.mode !== "local" && session.data?.authMethod !== "password",
  );

  useEffect(() => {
    if (!session.data) {
      if (session.status === 401 || session.status === 403) clearTab();
      return;
    }
    try {
      const key = "clusterdesk.ui.active";
      if (sessionStorage.getItem(key) !== sessionKey) {
        clearTab();
        sessionStorage.setItem(key, sessionKey);
      }
    } catch {}
    if (!enabled) {
      clearTab();
      return;
    }
    try {
      const key = preferenceKey("namespace");
      const saved = sessionStorage.getItem(key);
      if (!location.hash && localStorage.getItem(preferenceKey("landing")) === "apps") {
        location.replace(pageURL("apps", saved && /^[a-z0-9-]{1,63}$/.test(saved) ? saved : ""));
        return;
      }
      if (!location.hash && saved && /^[a-z0-9-]{1,63}$/.test(saved)) {
        location.replace(pageURL("dashboard", saved));
        return;
      }
      sessionStorage.setItem(key, context);
    } catch {}
  }, [sessionKey, context, enabled, !!session.data, session.status]);
}
