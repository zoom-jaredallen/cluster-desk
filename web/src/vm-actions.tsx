import { Drawer } from "./components";
import { useTasks } from "./vm-tasks";
import { PermissionButton } from "./permission-button";
import { useState } from "react";
import { Connect } from "./connect";
import type { VM } from "./model";
import { VMSettingsEditor } from "./vm-settings";
import { VMAdministrationPanel } from "./vm-administration";
import { available, powerVM } from "./vm-operations";
export function VMActions({
  vm,
  admin,
  notify,
}: {
  vm: VM;
  admin: boolean;
  notify: (s: string) => void;
}) {
  const [panel, setPanel] = useState<"power" | "manage" | null>(null),
    [busy, setBusy] = useState(false),
    [editing, setEditing] = useState(false),
    [error, setError] = useState("");
  const running = vm.status === "Running",
    stopped = vm.status === "Stopped";

  const tasks = useTasks();
  const action = stopped ? "Start" : "Stop";
  async function power() {
    if (!stopped && !confirm("Stop " + vm.name + " in " + vm.namespace + "?"))
      return;
    setBusy(true);
    setError("");
    try {
      if (tasks.batch)
        await tasks.batch(stopped ? "start" : "stop", [
          {
            namespace: vm.namespace,
            name: vm.name,
            uid: vm.uid,
            instanceUID: vm.instanceUID,
          },
        ]);
      else
        await tasks.send(vm, stopped ? "start" : "stop", () =>
          powerVM(vm, stopped ? "start" : "stop"),
        );
      notify(
        action +
          (tasks.batch ? " queued for " : " requested for ") +
          vm.name +
          ". Refresh to view the latest VM status.",
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "VM action failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section>
      <h3>Guest access</h3>
      {running && <Connect vm={vm} />}
      {vm.status === "CrashLoopBackOff" && (
        <p>
          The guest failed to start. Check the VM events for the cause. Stop the
          VM to cancel further startup attempts.
        </p>
      )}
      {stopped || available(vm, "stop") ? (
        <PermissionButton
          namespace={vm.namespace}
          resourceName={vm.name}
          permission={stopped ? "start" : "stop"}
          disabled={busy || !vm.uid || editing || !!panel}
          onClick={() => void power()}
        >
          {busy ? "Submitting…" : action + " VM"}
        </PermissionButton>
      ) : (
        <small>
          Guest controls are available when the VM reaches a stable state.
        </small>
      )}
      {stopped && !editing && !panel && (
        <PermissionButton
          namespace={vm.namespace}
          resourceName={vm.name}
          permission="edit"
          className="vm-edit-button"
          disabled={busy || !vm.uid}
          onClick={() => setEditing(true)}
        >
          Edit VM settings
        </PermissionButton>
      )}
      {stopped && editing && (
        <Drawer title={"Edit " + vm.name} onClose={() => setEditing(false)}>
          <VMSettingsEditor
            key={vm.uid}
            vm={vm}
            cancel={() => setEditing(false)}
            notify={(msg) => {
              setEditing(false);
              notify(msg);
            }}
          />
        </Drawer>
      )}
      {!editing && !panel && (
        <div className="op-buttons">
          {(running || vm.status === "Paused") && (
            <button
              disabled={busy || !vm.uid}
              onClick={() => setPanel("power")}
            >
              More power actions
            </button>
          )}
          {admin && (
            <button
              disabled={busy || !vm.uid}
              onClick={() => setPanel("manage")}
            >
              Manage VM
            </button>
          )}
        </div>
      )}
      {panel && (panel === "power" || admin) && (
        <VMAdministrationPanel
          vm={vm}
          mode={panel}
          close={() => setPanel(null)}
          notify={(msg) => {
            setPanel(null);
            notify(msg);
          }}
        />
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}
