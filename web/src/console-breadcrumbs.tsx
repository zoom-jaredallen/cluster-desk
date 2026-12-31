import { ChevronRight } from "lucide-react";
import { VMCrumbs } from "./guest-packages";
import { groupURL, libraryURL } from "./group-route";
import { certificateBack } from "./certificate-navigation";
import { diagnosticBack } from "./diagnostics-navigation";
import { snapshotDirectoryLink } from "./storage-navigation";
import { operationsLink, pageURL } from "./resource-route";
import type { Page } from "./model";
import type { useConsoleNavigation } from "./use-console-navigation";

function operationsBack(page: Page) {
  if (page === "diagnostics") return diagnosticBack(location.hash);
  const q = new URLSearchParams(location.hash.split("?")[1]);
  if (page === "gitops") q.delete("name");
  for (const key of [
    "scope",
    "uid",
    "node",
    "pod",
    "workload",
    "kind",
    "tab",
    "policy",
  ])
    q.delete(key);
  return "#/" + page + (q.size ? "?" + q : "");
}
function storageBack(page: Page) {
  if (page === "snapshots") return snapshotDirectoryLink();
  const q = new URLSearchParams(location.hash.split("?")[1]);
  for (const key of ["scope", "claim", "volume", "class", "snapshot", "create"])
    q.delete(key);
  return "#/" + page + (q.size ? "?" + q : "");
}

type Location = Pick<ReturnType<typeof useConsoleNavigation>,
  "route" | "itemPage" | "parentURL" | "isTemplate" | "observePage" | "operations" |
  "storagePage" | "networking" | "detail" | "networkScope" | "networkQuery">;

function parentLink(state: Location, context: string) {
  const { page, namespace, group } = state.route;
  if (state.itemPage) return state.parentURL;
  if (group) return libraryURL(namespace, state.isTemplate ? "Templates" : "Groups");
  if (page === "gitops") return operationsBack(page);
  if (state.observePage) return operationsLink(page, namespace, {});
  if (state.operations) return operationsBack(page);
  if (state.storagePage) return storageBack(page);
  if (state.networking) return state.networking.back();
  if (page === "certificates") return certificateBack();
  return pageURL("namespaces", context);
}

export function ConsoleBreadcrumbs({ state, context, pageName }: {
  state: Location;
  context: string;
  pageName: string;
}) {
  const { route: { page, namespace, group, tab }, detail, networkQuery, networkScope } = state;
  return (
    <>
      {page === "vms" ? (
        <VMCrumbs />
      ) : detail ? (
        <>
          <a
            aria-label={"Back to " + pageName}
            href={parentLink(state, context)}
          >
            {pageName}
          </a>
          <ChevronRight size={14} />
          {page === "limits" &&
            networkQuery.get("policy") &&
            networkScope && (
              <>
                <a
                  href={operationsLink("limits", namespace, {
                    scope: networkScope,
                  })}
                >
                  {networkScope}
                </a>
                <ChevronRight size={14} />
              </>
            )}
          {group ? (
            <a
              className="group-crumb"
              href={groupURL(namespace, group)}
              title={detail}
            >
              {detail}
            </a>
          ) : (
            <span aria-current="page">{detail}</span>
          )}
          {group && (
            <>
              <ChevronRight size={14} />
              <span aria-current="page">
                {tab[0].toUpperCase() + tab.slice(1)}
              </span>
            </>
          )}
        </>
      ) : (
        <span aria-current="page">{pageName}</span>
      )}

    </>
  );
}
