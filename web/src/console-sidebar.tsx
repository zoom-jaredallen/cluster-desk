import { Boxes as ClusterIcon, LockKeyhole, X } from "lucide-react";
import { DeskMark } from "./desk-mark";
import { label, type Destination } from "./navigation";
import type { Identity } from "./api/generated";
import type { Page } from "./model";
import { pageURL } from "./resource-route";
import { clearTab } from "./tab-memory";
import type { useConsoleNavigation } from "./use-console-navigation";

type Props = {
  brandName: string;
  clusterName: string;
  enabled: boolean;
  passwordLogin: boolean;
  identity?: Identity;
  writable: boolean;
  navigation: Record<string, Destination[]>;
  state: Pick<ReturnType<typeof useConsoleNavigation>, "menu" | "setMenu" | "closeNav" | "setNotice">;
  page: Page;
  context: string;
  updateVersion: string;
};

export function ConsoleSidebar({
  brandName, clusterName, enabled, passwordLogin, identity, writable,
  navigation, state, page, context, updateVersion,
}: Props) {
  const { menu, setMenu, closeNav, setNotice } = state;
  return (
    <>
      {menu && (
        <button
          className="scrim"
          aria-hidden="true"
          tabIndex={-1}
          onClick={() => setMenu(false)}
        />
      )}
      <aside id="main-sidebar" className={"sidebar " + (menu ? "open" : "")}>
        <div className="brand">
          <DeskMark />
          <span className="desk-name" title={brandName}>{brandName}</span>
          <button
            ref={closeNav}
            className="menu-close"
            aria-label="Close navigation"
            onClick={() => setMenu(false)}
          >
            <X />
          </button>
        </div>
        {enabled && (
          <div className="desk-cluster" title={clusterName}>
            <ClusterIcon size={20} />
            <span>
              <small>Cluster</small>
              {clusterName}
            </span>
          </div>
        )}
        <nav aria-label="Main navigation">
          {!passwordLogin &&
            Object.entries(navigation).map(
              ([section, items]) =>
                items.length > 0 && (
                  <div key={section} role="group" aria-label={section}>
                    <p className="nav-group">{section}</p>
                    {items.map(({ page: p, icon: Icon }) => (
                      <a
                        key={p}
                        aria-label={label(p)}
                        title={label(p)}
                        className={page === p ? "current" : ""}
                        href={p === "settings" && updateVersion ? "#/settings?section=updates" : pageURL(p, context)}
                        aria-current={page === p ? "page" : undefined}
                        onClick={() => setMenu(false)}
                      >
                        <Icon />
                        {label(p)}
                        {p === "settings" && updateVersion && (
                          <small style={{ color: "var(--nav-accent)" }} title={"Cluster Desk " + updateVersion + " available"}>Update</small>
                        )}
                      </a>
                    ))}
                  </div>
                ),
            )}
        </nav>
        <div className="sidebar-foot">
          <LockKeyhole size={16} />
          {passwordLogin ? (
            <span>
              Not signed in
              <small className="sign-in-where">{location.host}</small>
            </span>
          ) : (
            <span>
              {identity?.username ||
                (identity?.mode === "local"
                  ? "Local session"
                  : "Cluster session")}
              <small>
                {identity?.role ||
                  (writable ? "Write access enabled" : "Read-only inventory")}
              </small>
            </span>
          )}
          {enabled &&
            (!!identity?.loginURL ||
              identity?.authMethod === "password") && (
              <button
                aria-label="Sign out"
                className="logout"
                onClick={async () => {
                  try {
                    const r = await fetch("/auth/logout", {
                      method: "POST",
                      credentials: "same-origin",
                      headers: { "X-ClusterDesk-Request": "1" },
                    });
                    if (!r.ok) throw Error();
                    sessionStorage.setItem("cd-signed-out", "1");
                    clearTab();
                    location.reload();
                  } catch {
                    setNotice(
                      "Sign out failed. Retry before leaving this device.",
                    );
                  }
                }}
              >
                Sign out
              </button>
            )}
        </div>
      </aside>

    </>
  );
}
