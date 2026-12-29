import { useEffect, useMemo, useReducer, useState } from "react";
import { namespaced, totalOrUnknown, type ModuleList, type Page, type Snapshot } from "./model";
import { useData } from "./use-data";
import { useHistory } from "./history-view";
import {
  kinds,
  useInventoryEvents,
  canRefreshSection,
  mergeInventory,
  mergeWorkloads,
} from "./use-inventory-events";

const empty: Snapshot = { vms: [], nodes: [], disks: [], warnings: [] };

// A VM or disk operation invalidates inventory, not the login or extension registry.
export function useConsoleInventory(
  needsInventory: boolean, namespace: string, readScope: string, revision: number,
) {
  const [changes, refreshInventory] = useReducer(n => n + 1, 0);
  const inventoryChange = useInventoryEvents(
    needsInventory ? "/api/v1/events" + namespaced(namespace) : "",
    readScope,
  );
  const inv = useData<Snapshot>(
    needsInventory ? "/api/v1/inventory" + namespaced(namespace) : "",
    revision + changes,
    {
      ...inventoryChange,
      parameter: "section",
      canMerge: canRefreshSection,
      merge: mergeInventory,
    },
  );
  const snapshot = inv.data ?? empty;
  const { nodes, boundStorage } = snapshot;
  const totals = useMemo(() => ({
    cpu: totalOrUnknown(nodes.map(n => n.cpuUsedCores)),
    cores: totalOrUnknown(nodes.map(n => n.cpuCores)),
    memory: totalOrUnknown(nodes.map(n => n.memoryUsedGiB)),
    capacity: totalOrUnknown(nodes.map(n => n.memoryGiB)),
    requested: boundStorage?.length
      ? totalOrUnknown(boundStorage.map(row => row.requestedGiB))
      : boundStorage ? 0 : null,
  }), [nodes, boundStorage]);
  const section = inv.sampledSection;
  const compute = !section || section === "compute" || section === "nodes";
  const storage = !section || section === "disks";
  const keepHistory = needsInventory && inv.status !== 401 && inv.status !== 403;
  const history = useHistory(
    keepHistory ? JSON.stringify([readScope, namespace]) : "",
    inv.data && section !== "vms" ? inv.sampled?.getTime() ?? NaN : NaN,
    [compute ? totals.cpu : undefined, compute ? totals.memory : undefined, storage ? totals.requested : undefined],
  );
  return {
    inv, snapshot, totals, history, refreshInventory,
    inventoryRevision: revision + changes + inventoryChange.revision,
  };
}

export function useModuleInventory({
  page, namespace, readScope, revision, moduleID, watch, pollOnly, itemKind,
}: {
  page: Page;
  namespace: string;
  readScope: string;
  revision: number;
  moduleID: string;
  watch: boolean;
  pollOnly: boolean;
  itemKind: string | null;
}) {
  const [changes, refreshModule] = useReducer(n => n + 1, 0);
  // Retrying a failed continuation must not change its inventory scope.
  const [attempt, retryBatch] = useReducer(n => n + 1, 0);
  const moduleRevision = revision + changes;
  // A detail route can read one kind. List facets and global search still
  // need the complete inventory, even with a visible kind filter.
  const singleKind = page === "workloads" && moduleID === "workloads" && pollOnly &&
    itemKind && kinds.includes(itemKind) ? itemKind : "";
  const workloadChange = useInventoryEvents(
    moduleID === "workloads" && watch
      ? "/api/v1/events?topic=workloads" +
          (namespace ? "&namespace=" + encodeURIComponent(namespace) : "")
      : "",
    JSON.stringify([readScope, singleKind]),
    true,
    pollOnly,
  );
  const [viewerPosition, setViewerPosition] = useState<{
    scope: string;
    tokens: string[];
  }>({ scope: "", tokens: [] });
  const pagedViewer = page.startsWith("module/");
  const viewerScope = JSON.stringify([page, namespace, readScope, moduleRevision]);
  // Leaving a viewer invalidates its cursor even if we later return.
  useEffect(() => {
    if (viewerPosition.tokens.length && viewerPosition.scope !== viewerScope)
      setViewerPosition({ scope: viewerScope, tokens: [] });
  }, [viewerScope, viewerPosition]);
  function moveBatch(tokens: string[]) {
    // Keep the batch-local filters and sort, start at its first local page.
    const [path, query] = location.hash.split("?");
    const params = new URLSearchParams(query);
    if (params.has("page")) {
      params.delete("page");
      window.history.replaceState(
        window.history.state,
        "",
        path + (params.size ? "?" + params : ""),
      );
    }
    setViewerPosition({ scope: viewerScope, tokens });
  }
  const tokens =
    viewerPosition.scope === viewerScope ? viewerPosition.tokens : [];
  const token = tokens[tokens.length - 1] || "";
  const viewerPage = pagedViewer
    ? (namespace ? "&" : "?") +
      "page=viewer" +
      (token ? "&cursor=" + encodeURIComponent(token) : "")
    : "";
  const mod = useData<ModuleList>(
    moduleID
      ? "/api/v1/modules/" +
          encodeURIComponent(moduleID) +
          namespaced(namespace) +
          viewerPage +
          (singleKind ? "?kind=" + singleKind : "")
      : "",
    moduleRevision + attempt,
    page === "workloads"
      ? {
          ...workloadChange,
          parameter: "kind",
          canMerge: (old) => !singleKind && !old.warnings.length,
          merge: mergeWorkloads,
        }
      : readScope,
  );
  return { mod, singleKind, tokens, token, pagedViewer, moveBatch, retryBatch, refreshModule, moduleRevision };
}
