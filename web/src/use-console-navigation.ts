import { useEffect, useRef, useState, type RefObject } from "react";
import { routeFor } from "./group-route";
import { lbLocation } from "./load-balancer-route";
import { inventoryURL, resourceURL } from "./resource-route";
import { pages, namespaced, type Page, type Disk } from "./model";
import type { KnownDisk } from "./actions";
import type { Selection } from "./catalog";

type Row = { hash: string; id: string; scroll: number };
export type Sheet =
  | { type: "workload" }
  | { type: "archivedDeployments" }
  | { type: "access" }
  | { type: "scope" }
  | { type: "pools" }
  | { type: "create"; source?: Disk }
  | { type: "blank" }
  | { type: "import" }
  | { type: "upload"; resume?: KnownDisk }
  | { type: "attach"; disk: Disk };

export function useConsoleNavigation(brandName: string) {
  const intent = useRef<{ hash: string; sheet: Sheet } | null>(null);
  const [route, setRoute] = useState(() => ({
      ...routeFor(location.hash),
      navKey: location.hash,
    })),
    [sheet, setSheet] = useState<Sheet | null>(null),
    [menu, setMenu] = useState(false);
  const [notice, setNotice] = useState("");
  const nextNotice = useRef<{ hash: string; message: string } | null>(null);
  const returnRow = useRef<Row | null>(
    null,
  );
  const openNav = useRef<HTMLButtonElement>(null),
    closeNav = useRef<HTMLButtonElement>(null);
  const { page, namespace, group, tab } = route;
  const [isTemplate, setTemplate] = useState(false);
  const [groupTitle, setGroupTitle] = useState("");
  const dirty = useRef<boolean | "saved" | "busy">(false);
  const networkQuery = new URLSearchParams(location.hash.split("?")[1]);
  const networkScope = networkQuery.get("scope") || namespace;
  const operationsPage =
    page === "clusters" || page === "stacks" || page === "deploy" || page === "capacity" || page === "alerts" || page === "application-trace" ||
    page === "custom-resources" || page === "diagnostics" || page === "limits" || page === "rollouts";
  const operationsDetail =
    page === "diagnostics"
      ? networkQuery.get("node") || networkQuery.get("pod")
      : page === "rollouts"
        ? networkQuery.get("workload")
        : networkQuery.get("policy") || networkQuery.get("scope");
  const storagePage =
    page === "storage" || page === "snapshots" || page === "longhorn";
  const storageDetail =
    page === "storage"
      ? (networkQuery.get("scope") && networkQuery.get("claim")) ||
        networkQuery.get("volume") ||
        networkQuery.get("class")
      : page === "snapshots"
        ? networkQuery.get("snapshot")
        : networkQuery.get("volume");
  const observePage =
    page === "logs" ||
    page === "monitoring" ||
    page === "drift" ||
    page === "gitops";
  const itemPage =
    (page === "nodes" ||
      page === "disks" ||
      page === "workloads" ||
      page.startsWith("module/") ||
      page === "certificates" ||
      page === "gitops") &&
    networkQuery.has("item");
  const parentURL = inventoryURL(page, networkQuery);
  const detail = itemPage
    ? networkQuery.get("item") || "Resource"
    : page === "vms"
      ? networkQuery.get("vm") || ""
      : observePage
        ? networkQuery.get("name") ||
          networkQuery.get("pod") ||
          networkQuery.get("node") ||
          networkQuery.get("scope") ||
          ""
        : operationsPage
          ? operationsDetail || ""
          : storagePage
            ? storageDetail || ""
            : page === "ingresses"
              ? networkQuery.get("ingress") || ""
              : page === "certificates"
                ? networkQuery.get("certificate") ||
                  networkQuery.get("request") ||
                  networkQuery.get("issuer") ||
                  (networkQuery.get("create") === "advanced"
                    ? "Request certificate"
                    : networkQuery.get("create") === "csr"
                      ? "Submit signing request"
                      : "")
                : page === "load-balancers"
                  ? lbLocation().name
                  : group
                    ? groupTitle || (group === "new" ? "Create group" : "Group")
                    : page === "namespaces"
                      ? namespace
                      : page === "dns"
                        ? networkQuery.get("record") || ""
                        : "";
  useEffect(() => {
    let previous = location.hash;
    const change = (event: HashChangeEvent) => {
      // Multiple tab clicks can queue events before React renders the next route.
      if (new URL(event.newURL).hash !== location.hash) return;
      const old = routeFor(previous),
        next = routeFor(location.hash);
      if (old.group !== next.group || old.namespace !== next.namespace ||
          (old.page === "stacks" && next.page !== old.page) ||
          (old.page === "deploy" && previous !== location.hash)) {
        if (
          dirty.current === "busy" ||
          (dirty.current === true &&
            !window.confirm(old.page === "deploy" ? "Discard unsaved deployment changes?" :
              old.page === "stacks" ? "Discard unsaved stack changes?" : "Discard unsaved security group changes?"))
        ) {
          // A stack tab can render immediately, before the shell consumes its
          // queued hash event. Restore that tab only within the accepted scope.
          const preceding = new URL(event.oldURL).hash;
          const from = routeFor(preceding);
          if (old.page === "stacks" && from.page === "stacks" && from.namespace === old.namespace)
            previous = preceding;
          window.history.replaceState(window.history.state, "", previous);
          return;
        }
        dirty.current = false;
        setGroupTitle("");
        setTemplate(false);
      }
      previous = location.hash;
      setRoute({ ...next, navKey: previous });
      setSheet(
        intent.current?.hash === location.hash ? intent.current.sheet : null,
      );
      intent.current = null;
      setMenu(false);
      setNotice(
        nextNotice.current?.hash === location.hash
          ? nextNotice.current.message
          : "",
      );
      nextNotice.current = null;
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    document.title =
      (detail ? detail + " · " : "") +
      (pages[page] ?? page.slice(7)) +
      " · " + brandName;
  }, [page, detail, brandName]);
  useEffect(() => {
    if (!menu) return;
    const narrow = window.matchMedia("(max-width: 760px)");
    const dismiss = () => setMenu(false);
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss();
    };
    closeNav.current?.focus();
    narrow.addEventListener("change", dismiss);
    window.addEventListener("keydown", close);
    return () => {
      narrow.removeEventListener("change", dismiss);
      window.removeEventListener("keydown", close);
      if (narrow.matches) openNav.current?.focus();
    };
  }, [menu]);
  // The catalogue updates filters with replaceState. Read the live hash at selection time.
  function navigate(hash: string, message = "") {
    setSheet(null);
    if (hash === location.hash) {
      setNotice(message);
      return;
    }
    nextNotice.current = { hash, message };
    location.hash = hash;
  }
  const go = (p: Page, ns = namespace) => {
    setMenu(false);
    setSheet(null);
    location.hash = "/" + p + namespaced(ns);
  };
  const pick = (selection: Selection, message = "") => {
    const destination = selection.type === "module" ? page : selection.type;
    const q =
      destination === page
        ? new URLSearchParams(location.hash.split("?")[1])
        : new URLSearchParams(namespaced(namespace));
    const id = (document.activeElement as HTMLElement | null)?.dataset
      ?.resourceId;
    if (id)
      returnRow.current = { hash: location.hash, id, scroll: window.scrollY };
    navigate(resourceURL(destination, selection, q), message);
  };
  return {
    route, sheet, setSheet, menu, setMenu, notice, setNotice,
    openNav, closeNav, isTemplate, setTemplate, setGroupTitle, dirty,
    networkQuery, networkScope, operationsPage, storagePage, storageDetail,
    observePage, itemPage, parentURL, detail, navigate, go, pick, intent, returnRow,
  };
}

export function useReturnFocus(returnRow: RefObject<Row | null>, navKey: string, data: unknown) {
  useEffect(() => {
    const row = returnRow.current;
    if (!row || row.hash !== location.hash || !data) return;
    returnRow.current = null;
    const match = Array.from(
      document.querySelectorAll<HTMLElement>("[data-resource-id]"),
    ).find((b) => b.dataset.resourceId === row.id);
    if (match) {
      match.focus({ preventScroll: true });
      window.scrollTo(0, row.scroll);
    }
  }, [returnRow, navKey, data]);
}
