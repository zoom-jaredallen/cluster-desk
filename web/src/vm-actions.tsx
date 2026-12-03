import { useState } from "react";
import { Monitor, SquareTerminal } from "lucide-react";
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

  const action = stopped ? "Start" : "Stop";
  const consoleLink = (mode: string) =>
    "/console.html?" +
    new URLSearchParams({
      namespace: vm.namespace,
      vm: vm.name,
      mode,
    }).toString();
  async function power() {
    if (!stopped && !confirm("Stop " + vm.name + " in " + vm.namespace + "?"))
      return;
    setBusy(true);
    setError("");
    try {
      await powerVM(vm, stopped ? "start" : "stop");
      notify(
        action +
          " requested for " +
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
      {running && (
        <div className="console-links">
          <a
            href={consoleLink("vnc")}
            target="_blank"
            rel="noopener noreferrer"
          >
            <Monitor size={15} />
            Graphical console
          </a>
          <a
            href={consoleLink("serial")}
            target="_blank"
            rel="noopener noreferrer"
          >
            <SquareTerminal size={15} />
            Serial console
          </a>
        </div>
      )}
      {vm.status === "CrashLoopBackOff" && (
        <p>
          The guest failed to start. Check the VM events for the cause. Stop the
          VM to cancel further startup attempts.
        </p>
      )}
      {stopped || available(vm, "stop") ? (
        <button
          disabled={busy || !vm.uid || editing || !!panel}
          onClick={() => void power()}
        >
          {busy ? "Submitting…" : action + " VM"}
        </button>
      ) : (
        <small>
          Guest controls are available when the VM reaches a stable state.
        </small>
      )}
      {stopped && !editing && !panel && (
        <button
          className="vm-edit-button"
          disabled={busy || !vm.uid}
          onClick={() => setEditing(true)}
        >
          Edit VM settings
        </button>
      )}
      {stopped && editing && (
        <VMSettingsEditor
          key={vm.uid}
          vm={vm}
          cancel={() => setEditing(false)}
          notify={notify}
        />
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
          notify={notify}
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
