import { useMemo } from "react";
import {
 Activity as Pulse, Bell, Box, Boxes, Camera, ChartLine, ChartNoAxesCombined,
 Database, FileSearch, FileSliders, FolderTree, Gauge, GitCompare, GitFork, HardDrive,
 History, KeyRound, Layers3, LayoutDashboard, LayoutGrid, ListRestart, LockKeyhole,
 Monitor, Package, Server, Settings, Shield, ShieldCheck, Store, Waypoints,
} from "lucide-react";
import { groups, type Destination } from "./navigation";
import { networkingRoutes } from "./networking-routes";

type Access = {
 enabled: boolean;
 known: ReadonlySet<string>;
 vmsEnabled: boolean;
 disksEnabled: boolean;
 preferences?: boolean;
 manageApps?: boolean;
 operationsEnabled: boolean;
 showGuestAdministration: boolean;
 deliveryEnabled: boolean;
 storageEnabled: boolean;
 proxyViewer: boolean;
 routingEnabled: boolean;
 dnsEnabled: boolean;
};

// Keep the same destinations across session rechecks so the search index
// survives refresh. Section order and shortcut labels belong to navigation.
export function useDestinations({
  enabled, known, vmsEnabled, disksEnabled, preferences, manageApps, operationsEnabled,
  showGuestAdministration, deliveryEnabled, storageEnabled, proxyViewer, routingEnabled, dnsEnabled,
}: Access) {
  return useMemo(() => {
    const items: Destination[] = [];
    function add(page: Destination["page"], icon: Destination["icon"]) {
      items.push({ page, icon });
    }

    add("dashboard", LayoutDashboard);
    add("apps", LayoutGrid);
    add("nodes", Server);
    add("activity", History);
    add("marketplace", Store);
    if (preferences) add("settings", Settings);
    if (manageApps) {
      add("namespaces", FolderTree);
      add("helmreleases", Package);
      add("configmaps", FileSliders);
      add("secrets", LockKeyhole);
      if (!proxyViewer) add("deploy", FileSliders);
    }
    if (known.has("workloads")) add("workloads", Boxes);
    if (known.has("gitops")) add("gitops", GitFork);
    if (deliveryEnabled) add("drift", GitCompare);
    if (operationsEnabled) {
      add("clusters", Server);
      add("capacity", ChartNoAxesCombined);
      add("alerts", Bell);
      add("monitoring", ChartLine);
      add("logs", FileSearch);
      add("diagnostics", Pulse);
      add("custom-resources", Box);
      add("limits", Gauge);
      add("stacks", Layers3);
      add("rollouts", ListRestart);
    }
    if (vmsEnabled) add("vms", Monitor);
    if (disksEnabled) add("disks", HardDrive);
    if (showGuestAdministration) {
      add("ssh-keys", KeyRound);
      add("security-groups", Shield);
    }
    if (storageEnabled) {
      add("storage", Database);
      add("snapshots", Camera);
      add("longhorn", ChartNoAxesCombined);
    }
    if (vmsEnabled && !proxyViewer) add("virtual-networks", Waypoints);
    const network = { routing: routingEnabled, dns: dnsEnabled };
    for (const route of networkingRoutes) {
      if (network[route.access]) add(route.page, route.icon);
    }
    if (known.has("certificates")) add("certificates", ShieldCheck);
    for (const id of [...known].sort()) {
      if (!["workloads", "certificates", "gitops"].includes(id) && /^[a-z][a-z0-9-]{0,62}$/.test(id))
        add(`module/${id}`, Layers3);
    }
    return groups(items, enabled);
  }, [
    enabled, known, vmsEnabled, disksEnabled, preferences, manageApps, operationsEnabled,
    showGuestAdministration, deliveryEnabled, storageEnabled, proxyViewer, routingEnabled, dnsEnabled,
  ]);
}
