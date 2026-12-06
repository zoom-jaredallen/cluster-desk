import { useProfile } from "./desk-profile";
import { useState } from "react";
import { Monitor, SquareTerminal } from "lucide-react";
import type { VM } from "./model";
import { PermissionButton } from "./permission-button";
import { Connect } from "./connect";
export function GuestConsole({ vm }: { vm: VM }) {
  const { profile } = useProfile();
  const [mode, open] = useState<"vnc" | "serial" | null>(null);
  if (vm.status !== "Running")
    return <p>The guest must be running to open a console.</p>;
  const url = mode
    ? "/console.html?" +
      new URLSearchParams({
        mode,
        namespace: vm.namespace,
        vm: vm.name,
        uid: vm.uid,
        ...(vm.instanceUID ? { instanceUID: vm.instanceUID } : {}),
        ...(profile
          ? { display: JSON.stringify(profile.console ?? null) }
          : {}),
      })
    : "";
  return (
    <section className="vm-card">
      <h2>Guest console</h2>
      <p>
        {vm.namespace} / {vm.name} · Switching console or leaving this tab
        closes the embedded connection.
      </p>
      {vm.graphicsDisabled && (
        <p>Graphical access is disabled on this instance.</p>
      )}
      {vm.serialDisabled && <p>Serial access is disabled on this instance.</p>}
      <div className="vm-line">
        {(["vnc", "serial"] as const)
          .filter(
            (x) => !(x === "vnc" ? vm.graphicsDisabled : vm.serialDisabled),
          )
          .map((x) => (
            <PermissionButton
              key={x}
              permission={x}
              namespace={vm.namespace}
              resourceName={vm.name}
              disabled={mode === x}
              onClick={() => open(x)}
            >
              {x === "vnc" ? (
                <Monitor size={16} />
              ) : (
                <SquareTerminal size={16} />
              )}
              {x === "vnc" ? "Open graphical" : "Open serial"}
            </PermissionButton>
          ))}
        {mode && <button onClick={() => open(null)}>Close console</button>}
      </div>
      {mode && (
        <iframe
          key={url}
          className="vm-screen"
          allowFullScreen
          title={mode + " console for " + vm.name}
          src={url}
        />
      )}
      {(!vm.graphicsDisabled ||
        !vm.serialDisabled ||
        vm.sshGateway ||
        vm.rdpGateway) && <h3>Separate window and native clients</h3>}
      <Connect vm={vm} />
    </section>
  );
}
