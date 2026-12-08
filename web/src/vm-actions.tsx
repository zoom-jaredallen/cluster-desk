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
  const [editing, setEditing] = useState(false);
  function done(message: string) {
    setEditing(false);
    notify(message);
  }
  return (
    <section>
      {vm.status === "Running" && <Connect vm={vm} />}
      {vm.status === "CrashLoopBackOff" && (
        <p>
          The guest failed to start. Check Events for the cause. Use Stop in the
          toolbar to cancel further startup attempts.
        </p>
      )}
      {!editing && vm.status === "Stopped" && !vm.fluxOwner && (
        <div className="op-buttons">
          <PermissionButton
            namespace={vm.namespace}
            resourceName={vm.name}
            permission="edit"
            className="vm-edit-button"
            disabled={!vm.uid}
            onClick={() => setEditing(true)}
          >
            Edit VM settings
          </PermissionButton>
        </div>
      )}
      {editing && vm.status === "Stopped" && !vm.fluxOwner && (
        <Drawer title={"Edit " + vm.name} onClose={() => setEditing(false)}>
          <VMSettingsEditor
            key={vm.uid}
            vm={vm}
            cancel={() => setEditing(false)}
            notify={done}
          />
        </Drawer>
      )}
      {admin && vm.uid && <VMAdministrationPanel vm={vm} notify={done} />}
    </section>
  );
}
