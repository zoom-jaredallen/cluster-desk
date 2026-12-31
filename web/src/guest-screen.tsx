import { VMPanels, VMWorkspace } from "./guest-packages";
import { canWrite, type ConsoleAccess } from "./console-access";
import type { Snapshot } from "./model";
import type { Identity } from "./api/generated";
import type { useConsoleNavigation } from "./use-console-navigation";

export function GuestScreen({
  state,
  identity,
  access,
  snapshot: s,
  refresh: refreshInventory,
  revision,
  done: vmDone,
}: {
  state: Pick<ReturnType<typeof useConsoleNavigation>, "route" | "pick">;
  identity?: Identity;
  access: ConsoleAccess;
  snapshot: Snapshot;
  refresh: () => void;
  revision: number;
  done: (message: string) => void;
}) {
  const { route, pick } = state;
  const { namespace } = route;
  const { admin, moduleMissing, showGuestAdministration, disksEnabled } = access;
  const canManage = (ns: string) => canWrite(identity, ns) && !moduleMissing;
  return (
    <VMWorkspace
      admin={admin}
      listKey={route.navKey}
      key={namespace}
      actor={identity?.username || identity?.mode || "local"}
      s={s}
      pick={pick}
      canManage={canManage}
      refresh={refreshInventory}
      panel={(vm, pane) => (
        <VMPanels
          revision={revision}
          vm={vm}
          pane={pane}
          s={s}
          pick={pick}
          writable={canManage(vm.namespace)}
          admin={admin}
          showGuestAdministration={showGuestAdministration}
          disks={disksEnabled}
          notify={vmDone}
        />
      )}
    />
  );
}
