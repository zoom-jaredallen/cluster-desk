import type { Identity } from "./api/generated";
import type { Selection } from "./catalog";
import type { completionHandlers } from "./console-actions";
import { canWrite, type ConsoleAccess } from "./console-access";
import type { Snapshot } from "./model";
import { ResourceWorkspace } from "./resource-workspace";
import type { useConsoleNavigation } from "./use-console-navigation";

type Props = Pick<ReturnType<typeof completionHandlers>, "diskDone" | "workloadDone"> & {
  selection: Selection;
  state: Pick<ReturnType<typeof useConsoleNavigation>, "route" | "detail" | "networkQuery" | "setSheet">;
  identity?: Identity;
  access: ConsoleAccess;
  routingEnabled: boolean;
  snapshot: Snapshot;
  revision: number;
  refresh: () => void;
};

// Replacing an object or changing its effective permissions discards all pending editors.
export default function ResourceScreen({
  selection: activeItem,
  state,
  identity,
  access,
  routingEnabled,
  snapshot: s,
  revision,
  refresh,
  diskDone,
  workloadDone,
}: Props) {
  const {
    route: { page, namespace },
    detail,
    networkQuery,
    setSheet,
  } = state;
  const { canPropose, writable, admin, moduleMissing, operationsEnabled, storageEnabled, vmsEnabled } =
    access;
  return (
    <ResourceWorkspace
      key={JSON.stringify([
        page,
        namespace,
        networkQuery.get("target"),
        networkQuery.get("itemKind"),
        page === "workloads" && canPropose,
        detail,
        networkQuery.get("uid"),
        identity?.role,
        identity?.username,
        identity?.mode,
        writable,
      ])}
      selection={activeItem}
      canPropose={canPropose}
      page={page}
      namespace={namespace}
      s={s}
      local={identity?.mode === "local"}
      allowed={identity?.writeNamespaces}
      admin={admin}
      writable={
        "namespace" in activeItem.item && canWrite(identity, activeItem.item.namespace) && !moduleMissing
      }
      operationsEnabled={operationsEnabled}
      routingEnabled={routingEnabled}
      storageEnabled={storageEnabled}
      guestsEnabled={vmsEnabled}
      canUpload={identity?.uploadConfigured === true}
      revision={revision}
      refresh={refresh}
      edit={setSheet}
      diskDone={diskDone}
      workloadDone={workloadDone}
    />
  );
}
