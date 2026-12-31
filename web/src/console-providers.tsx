import { PermissionScope } from "./permission-scope";
import { permissionReads } from "./permission-reads";
import { ProfileProvider } from "./desk-profile";
import { VMTasks } from "./vm-tasks";
import { NamespaceDiscovery } from "./access";
import { AppearanceProvider } from "./appearance";
import { useMemo, type ReactNode } from "react";
import { useCreationActions } from "./console-actions";
import { DeskNavigation } from "./desk-navigation";
import type { useConsoleSession } from "./use-console-session";
import type { useConsoleInventory, useModuleInventory } from "./use-console-inventory";
import type { useDestinations } from "./use-destinations";
import type { useConsoleNavigation } from "./use-console-navigation";
import type { ConsoleAccess } from "./console-access";

// The parent is keyed by the effective grant. These providers and their
// caches must never outlive that boundary, including on a role change.
export function ConsoleProviders({
  login,
  revision,
  state,
  access,
  inventory: inv,
  refreshInventory,
  modules,
  context,
  navigation,
  children,
}: {
  login: ReturnType<typeof useConsoleSession>;
  revision: number;
  state: ReturnType<typeof useConsoleNavigation>;
  access: ConsoleAccess;
  inventory: ReturnType<typeof useConsoleInventory>["inv"];
  refreshInventory: () => void;
  modules: Pick<ReturnType<typeof useModuleInventory>, "mod" | "singleKind">;
  context: string;
  navigation: ReturnType<typeof useDestinations>;
  children: ReactNode;
}) {
  const { session, sessionRevision, enabled, readScope } = login;
  const { vmsEnabled } = access;
  const { page } = state.route;
  const { mod, singleKind } = modules;
  const permissions = useMemo(permissionReads, [readScope]);
  const actions = useCreationActions(context, state, session.data, access);
  return (
    <NamespaceDiscovery.Provider value={!!session.data?.allNamespaceAdmin}>
      <ProfileProvider enabled={enabled && !!session.data?.preferences}>
        <AppearanceProvider enabled={enabled} revision={session.data?.appearanceRevision}>
          <VMTasks
            inventory={inv}
            refreshInventory={refreshInventory}
            readScope={readScope}
            background={enabled && vmsEnabled && session.data?.backgroundPower}
            persistent={session.data?.persistentState}
            actor={enabled ? session.data?.username || session.data?.mode || "local" : ""}
            show={page === "vms"}
            longhorn={
              enabled &&
              page === "longhorn" &&
              (session.data?.mode === "local" || !!session.data?.allNamespaceAdmin)
            }
          >
            <DeskNavigation
              readScope={readScope}
              enabled={enabled}
              page={page}
              ns={context}
              groups={navigation}
              inventory={inv.data}
              workloads={page === "workloads" && !singleKind ? mod.data : undefined}
              workloadDetail={singleKind ? mod.data : undefined}
              actions={actions}
              revision={revision + sessionRevision}
            >
              <PermissionScope.Provider value={permissions}>{children}</PermissionScope.Provider>
            </DeskNavigation>
          </VMTasks>
        </AppearanceProvider>
      </ProfileProvider>
    </NamespaceDiscovery.Provider>
  );
}
