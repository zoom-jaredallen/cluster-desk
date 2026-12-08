import { Drawer } from "./components";
import { PermissionButton } from "./permission-button";
import { useState } from "react";
import { Connect } from "./connect";
import type { VM } from "./model";
import { VMSettingsEditor } from "./vm-settings";
import { VMAdministrationPanel } from "./vm-administration";

export function VMActions({
  vm,
  admin,
  notify,
}: {
  vm: VM;
  admin: boolean;
  notify: (s: string) => void;
}) {
  const [panel, setPanel] = useState<"edit" | "manage" | null>(null);
  function done(message: string) {
    setPanel(null);
    notify(message);
  }
  return (
    <section>
      <h3>Guest settings</h3>
      {vm.status === "Running" && <Connect vm={vm} />}
      {vm.status === "CrashLoopBackOff" && (
        <p>
          The guest failed to start. Check Events for the cause. Use Stop in the
          toolbar to cancel further startup attempts.
        </p>
      )}
      {!panel && (
        <div className="op-buttons">
          {vm.status === "Stopped" && (
            <PermissionButton
              namespace={vm.namespace}
              resourceName={vm.name}
              permission="edit"
              className="vm-edit-button"
              disabled={!vm.uid}
              onClick={() => setPanel("edit")}
            >
              Edit VM settings
            </PermissionButton>
          )}
          {admin && (
            <button disabled={!vm.uid} onClick={() => setPanel("manage")}>
              Manage VM
            </button>
          )}
        </div>
      )}
      {panel === "edit" && vm.status === "Stopped" && (
        <Drawer title={"Edit " + vm.name} onClose={() => setPanel(null)}>
          <VMSettingsEditor
            key={vm.uid}
            vm={vm}
            cancel={() => setPanel(null)}
            notify={done}
          />
        </Drawer>
      )}
      {panel === "manage" && admin && (
        <VMAdministrationPanel
          vm={vm}
          close={() => setPanel(null)}
          notify={done}
        />
      )}
    </section>
  );
}
