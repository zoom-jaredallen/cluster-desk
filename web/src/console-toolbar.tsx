import { useEffect, useState, type Ref } from "react";
import {
  ChevronDown,
  ChevronRight,
  Ellipsis,
  LayoutDashboard,
  LockKeyhole,
  PanelLeft,
  RefreshCw,
} from "lucide-react";
import type { Identity } from "./api/generated";
import { DeskMark } from "./desk-mark";
import { ConsoleBreadcrumbs } from "./console-breadcrumbs";
import { Pin, SearchButton } from "./desk-navigation";
import { ToolButton } from "./vm-tool-button";
import { Appearance } from "./appearance";
import { pageURL } from "./resource-route";
import { marketTab } from "./market-navigation";
import type { useConsoleNavigation } from "./use-console-navigation";

type Props = {
  state: ReturnType<typeof useConsoleNavigation>;
  identity?: Identity;
  enabled: boolean;
  passwordLogin: boolean;
  brandName: string;
  compactNav: boolean;
  collapseNav: (value: boolean) => void;
  context: string;
  pageName: string;
  clusterName: string;
  store: boolean;
  setAppSearch: Ref<HTMLDivElement>;
  deliveryEnabled: boolean;
  busy: boolean;
  refresh: () => void;
};

export function ConsoleToolbar({
  state: navigationState,
  identity,
  enabled,
  passwordLogin,
  brandName,
  compactNav,
  collapseNav,
  context,
  pageName,
  clusterName,
  store,
  setAppSearch,
  deliveryEnabled,
  busy,
  refresh,
}: Props) {
  const { route, openNav, menu, setMenu, detail, networking, operations } = navigationState;
  const { page } = route;
  const [fullPath, expandPath] = useState(false);
  useEffect(() => expandPath(false), [route.navKey]);
  const localSearch = page === "apps" || (page === "marketplace" && !marketTab());

  return (
    <>
      {passwordLogin ? (
        <header className="topbar sign-in-bar">
          <span className="sign-in-brand">
            <DeskMark />
            <span className="desk-name" title={brandName}>
              {brandName}
            </span>
          </span>
          <span className="sign-in-host">
            <LockKeyhole size={14} aria-hidden="true" />
            <span>{location.host}</span>
          </span>
        </header>
      ) : (
        <header className="topbar">
          <button
            ref={openNav}
            aria-controls="main-sidebar"
            aria-expanded={menu}
            className="mobile-menu icon-button"
            aria-label="Open navigation"
            onClick={() => setMenu(true)}
          >
            <PanelLeft />
          </button>
          <ToolButton
            styleName="compact-toggle"
            name={compactNav ? "Expand main navigation" : "Collapse main navigation"}
            description="Switch between labelled sections and the icon rail."
            icon={<PanelLeft size={18} />}
            pressed={compactNav}
            run={() => {
              collapseNav(!compactNav);
              try {
                localStorage.setItem("clusterdesk.collapsed", compactNav ? "0" : "1");
              } catch {}
            }}
          />
          <nav
            className={
              "breadcrumbs" +
              (page === "vms" ? " guest-crumbs" : "") +
              (fullPath ? " full-path" : "") +
              (detail ? " has-detail" : "")
            }
            aria-label="Breadcrumb"
          >
            {detail && (
              <button
                className="path-toggle"
                aria-label={fullPath ? "Collapse path" : "Show full path"}
                aria-expanded={fullPath}
                onClick={() => expandPath(!fullPath)}
              >
                <Ellipsis size={18} />
              </button>
            )}
            {page !== "dashboard" && (
              <>
                <a href={pageURL("dashboard", context)} aria-label="Cluster dashboard">
                  <LayoutDashboard size={16} />
                  <span className="crumb-cluster" title={clusterName}>
                    {clusterName}
                  </span>
                </a>
                <ChevronRight size={14} />
              </>
            )}
            <ConsoleBreadcrumbs state={navigationState} context={context} pageName={pageName} />
          </nav>
          {enabled && (
            <>
              {localSearch ? <div className="app-search-slot" ref={setAppSearch} /> : <SearchButton />}
              {!store && <Pin />}
            </>
          )}
          {enabled && (
            <Appearance
              showPicker={!store || (!identity?.preferences && !!identity?.appearanceRevision)}
              quickPalette={!identity?.preferences}
            />
          )}
          {enabled && <ScopeButton state={navigationState} context={context} />}
          {(networking ?? operations)?.refresh !== "screen" &&
            page !== "monitoring" &&
            !(page === "gitops" && deliveryEnabled) && (
              <ToolButton
                styleName="refresh"
                name="Refresh"
                description="Read the latest state from the cluster."
                icon={<RefreshCw size={17} />}
                blocked={busy ? "Refresh in progress." : ""}
                run={refresh}
              />
            )}
        </header>
      )}
    </>
  );
}

function ScopeButton({ state, context }: Pick<Props, "state" | "context">) {
  const { page } = state.route;
  const globalPage =
    page === "nodes" ||
    page === "settings" ||
    page === "namespaces" ||
    (page === "marketplace" && marketTab() !== "applications");
  const label = context || "All namespaces";
  return (
    <button
      className="scope"
      aria-label={label}
      title={(globalPage ? "Cluster-wide page. Namespace for other pages · " : "Namespace · ") + label}
      onClick={() => state.setSheet({ type: "scope" })}
    >
      {context.length > 8 ? (
        <span className="scope-name">
          <span>{context.slice(0, -6)}</span>
          <span>{context.slice(-6)}</span>
        </span>
      ) : (
        <span>{label}</span>
      )}
      <ChevronDown size={14} />
    </button>
  );
}
