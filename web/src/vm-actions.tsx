import { useState } from "react";
import { Monitor, SquareTerminal } from "lucide-react";
import type { VM } from "./model";
export function VMActions({
  vm,
  notify,
}: {
  vm: VM;
  notify: (s: string) => void;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const running = vm.status === "Running",
    stopped = vm.status === "Stopped";
  const consoleLink = (mode: string) =>
    "/console.html?" +
    new URLSearchParams({
      namespace: vm.namespace,
      vm: vm.name,
      mode,
    }).toString();
  async function power() {
    const verb = running ? "stop" : "start";
    if (running && !confirm("Stop " + vm.name + " in " + vm.namespace + "?"))
      return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(
        "/api/v1/namespaces/" +
          encodeURIComponent(vm.namespace) +
          "/vms/" +
          encodeURIComponent(vm.name) +
          "/" +
          verb,
        {
          method: "POST",
          credentials: "same-origin",
          headers: {
            "Content-Type": "application/json",
            "X-ClusterDesk-Request": "1",
            "X-ClusterDesk-VM-UID": vm.uid,
          },
          body: "{}",
        },
      );
      if (!response.ok) {
        const body = await response.json().catch(() => ({}));
        throw Error(
          body.message || "VM action failed (" + response.status + ")",
        );
      }
      notify(
        (running ? "Stop" : "Start") +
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
      {stopped || running ? (
        <button disabled={busy || !vm.uid} onClick={() => void power()}>
          {busy ? "Submitting…" : running ? "Stop VM" : "Start VM"}
        </button>
      ) : (
        <small>
          Guest controls are available when the VM reaches a stable state.
        </small>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}
