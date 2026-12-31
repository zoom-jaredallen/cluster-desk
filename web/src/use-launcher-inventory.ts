import { useState, useEffect } from "react";
import type { LauncherInventory } from "./api/generated";
import type { useConsoleSession } from "./use-console-session";
import { canReadInstallations, type ConsoleAccess } from "./console-access";
import { type Page, type Snapshot, namespaced } from "./model";
import { useData } from "./use-data";

export function useLauncherInventory(
  { session, enabled, readScope, sessionKey }: ReturnType<typeof useConsoleSession>,
  page: Page,
  namespace: string,
  revision: number,
  { operationsEnabled, manageApps }: ConsoleAccess,
  inventory?: Snapshot,
) {
  const launcherURL =
    enabled && page === "apps" && operationsEnabled &&
    (session.data?.mode !== "managed" || manageApps)
      ? "/api/v1/launcher" + namespaced(namespace) +
        (canReadInstallations(session.data)
          ? (namespace ? "&" : "?") + "includeInstallations=true"
          : "")
      : "";
  const launcher = useData<LauncherInventory>(launcherURL, revision, readScope);
  // Keep the display name when navigating away from the launcher. Never use
  // a changing node label to identify the account or its saved preferences.
  const [nodeHint, setNodeHint] = useState({ key: "", name: "" });
  const checkedNodes = launcherURL && launcher.url === launcherURL && !launcher.error
    ? launcher.data
    : undefined;
  useEffect(() => {
    if (checkedNodes) setNodeHint({ key: sessionKey, name: checkedNodes.nodeName ?? "" });
  }, [checkedNodes, sessionKey]);
  const clusterName =
    session.data?.clusterName ||
    (nodeHint.key === sessionKey && nodeHint.name) ||
    (inventory?.nodes?.length === 1 && inventory.nodes[0].name) ||
    (/^(localhost|[0-9.]+|\[.*\])$/.test(location.hostname)
      ? "K3s cluster"
      : location.hostname);
  return { launcher, launcherURL, clusterName };
}
