import { useMemo } from "react";
import type { KnownDisk } from "./actions";
import type { Identity } from "./api/generated";
import type { Hit } from "./navigation";
import type { Sheet, useConsoleNavigation } from "./use-console-navigation";
import { canWrite, type ConsoleAccess } from "./console-access";
import { inventoryURL, pageURL } from "./resource-route";
import { type Page, namespaced } from "./model";

type Navigation = ReturnType<typeof useConsoleNavigation>;

// Capture the original hash. A delayed completion must not pull the user
// away from another disk or namespace.
export function completionHandlers(
  { route: { page, namespace }, navigate, parentURL, setNotice, setSheet }: Navigation,
  refreshInventory: () => void,
  refreshModule: () => void,
) {
  const diskRoute = location.hash;
  function diskDone(message: string, disk?: KnownDisk, removed = false) {
    refreshInventory();
    if (location.hash !== diskRoute) {
      if (message) setNotice(message);
      return;
    }
    let q =
      page === "disks"
        ? new URLSearchParams(location.hash.split("?")[1])
        : new URLSearchParams(namespaced(namespace));
    if (!disk) {
      navigate(removed ? inventoryURL("disks", q) : location.hash, message);
      return;
    }
    if (!disk.uid) {
      navigate(
        inventoryURL("disks", q),
        message + " Check the disk identity in inventory.",
      );
      return;
    }
    if (namespace && namespace !== disk.namespace)
      q = new URLSearchParams({ namespace: disk.namespace });
    q.set("item", disk.name);
    q.set("target", disk.namespace);
    q.set("uid", disk.uid);
    navigate("#/disks?" + q, message);
  }
  const workloadDone = (message: string, removed = false) => {
    refreshModule();
    navigate(removed ? parentURL : location.hash, message);
  };
  const vmDone = (message: string) => {
    setSheet(null);
    setNotice(message);
    refreshInventory();
  };
  return { diskDone, vmDone, workloadDone };
}

export function useCreationActions(
  context: string,
  { setSheet, intent }: Navigation,
  identity: Identity | undefined,
  { vmsEnabled, disksEnabled, manageApps }: ConsoleAccess,
) {
  const canCreate = canWrite(identity, context);
  const uploadConfigured = identity?.uploadConfigured;
  return useMemo(() => {
    const actions: Hit[] = [];
    function action(name: string, target: Page, sheet: Sheet) {
      const hash = pageURL(target, context);
      actions.push({
        name,
        page: target,
        meta: "Open form · " + (context || "All namespaces"),
        url: hash + "#" + sheet.type,
        run: () => {
          if (location.hash === hash) setSheet(sheet);
          else {
            intent.current = { hash, sheet };
            location.hash = hash;
          }
        },
      });
    }
    if (canCreate) {
      if (vmsEnabled && disksEnabled)
        action("Create VM", "vms", { type: "create" });
      if (disksEnabled) {
        action("Create blank disk", "disks", { type: "blank" });
        if (uploadConfigured)
          action("Upload image", "disks", { type: "upload" });
      }
      if (manageApps)
        action("Create workload", "workloads", { type: "workload" });
    }
    return actions;
  }, [context, intent, setSheet, canCreate, vmsEnabled, disksEnabled, uploadConfigured, manageApps]);
}
