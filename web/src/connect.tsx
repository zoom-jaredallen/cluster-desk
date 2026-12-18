import { applicationName } from "./brand";
import { useProfile } from "./desk-profile";
import { ConsoleLink } from "./permission-button";
import { useId, useRef, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  Monitor,
  Settings2,
  SquareTerminal,
  AppWindow,
} from "lucide-react";
import type { VM } from "./model";
import { Drawer } from "./components";
import { defaults, gateway, save, settings } from "./connection-settings";
import "./connect.css";

function Preferences() {
  const { profile, change } = useProfile();
  const [prefs, set] = useState(() =>
      profile ? (profile.console ?? defaults) : settings(),
    ),
    [message, notice] = useState("");
  function update(next: typeof prefs) {
    set(next);
    if (profile) {
      change({ console: next });
      notice("Applies to new consoles.");
      return;
    }
    notice(
      save(next)
        ? "Saved for new consoles in this browser."
        : "This browser cannot save preferences.",
    );
  }
  return (
    <div className="connection-options">
      <p>
        These defaults apply when you open a graphical console. You can also
        adjust them during a session.
      </p>
      {(["quality", "compression"] as const).map((k) => (
        <label key={k}>
          {k === "quality" ? "Image quality" : "Compression"} · {prefs[k]} / 9
          <input
            type="range"
            min="0"
            max="9"
            value={prefs[k]}
            onChange={(e) => update({ ...prefs, [k]: Number(e.target.value) })}
          />
          <small>
            {k === "quality"
              ? "Higher quality can use more bandwidth."
              : "Higher compression can save bandwidth and use more CPU."}
          </small>
        </label>
      ))}
      <label>
        <input
          type="checkbox"
          checked={prefs.scale}
          onChange={(e) => update({ ...prefs, scale: e.target.checked })}
        />{" "}
        Fit display to window
      </label>
      <button onClick={() => update({ ...defaults })}>Restore defaults</button>
      <p role="status">{message}</p>
    </div>
  );
}
function Native({ vm }: { vm: VM }) {
  const [message, notice] = useState("");
  const args = "-n " + vm.namespace + " " + vm.name;
  const commands = [
    ...(vm.graphicsDisabled
      ? []
      : [
          ["Graphical viewer", "virtctl vnc " + args],
          ["Local VNC proxy", "virtctl vnc --proxy-only " + args],
        ]),
    ...(vm.serialDisabled
      ? []
      : [["Serial terminal", "virtctl console " + args]]),
  ];
  const uri =
    "clusterdesk://vnc?" +
    new URLSearchParams({ namespace: vm.namespace, vm: vm.name, uid: vm.uid });
  async function copy(label: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      notice(label + " command copied.");
    } catch {
      notice("Select the command and copy it manually.");
    }
  }
  return (
    <div className="connection-options">
      <p>
        Use your workstation’s Kubernetes access. Check the active context
        before running a command. The graphical viewer requires virtctl and a
        compatible desktop viewer.
      </p>
      {vm.uid && !vm.graphicsDisabled && (
        <a className="launch-native" href={uri}>
          <AppWindow size={17} />
          Open native viewer
        </a>
      )}
      {!vm.graphicsDisabled && (
        <small>
          Requires the optional{" "}
          <a
            target="_blank"
            rel="noreferrer"
            href="https://github.com/zoom-jaredallen/cluster-desk/blob/main/docs/connections.md"
          >
            {applicationName()} launcher
          </a>{" "}
          on this workstation. You can always run a command below.
        </small>
      )}
      {commands.map(([label, value]) => (
        <div key={label}>
          <strong>{label}</strong>
          <div className="command-line">
            <code>{value}</code>
            <button
              aria-label={"Copy " + label}
              onClick={() => void copy(label, value)}
            >
              <Copy size={16} />
            </button>
          </div>
        </div>
      ))}
      {!vm.graphicsDisabled && (
        <small>
          The proxy prints a local port. Connect your VNC viewer to that port on
          127.0.0.1 and leave the command running.
        </small>
      )}
      <p role="status">{message}</p>
    </div>
  );
}
export function Connect({ vm }: { vm: VM }) {
  const { profile } = useProfile();
  const id = useId(),
    trigger = useRef<HTMLButtonElement>(null);
  const [open, toggle] = useState(false),
    [panel, show] = useState<"native" | "settings" | null>(null);
  const url = (mode: string) =>
    "/console.html?" +
    new URLSearchParams({
      namespace: vm.namespace,
      vm: vm.name,
      mode,
      ...(vm.uid ? { uid: vm.uid } : {}),
      ...(vm.instanceUID ? { instanceUID: vm.instanceUID } : {}),
      ...(profile ? { display: JSON.stringify(profile.console ?? null) } : {}),
    });
  const ssh = gateway(vm.sshGateway),
    rdp = gateway(vm.rdpGateway);
  if (vm.graphicsDisabled && vm.serialDisabled && !ssh && !rdp) return null;
  return (
    <div
      className="connect-box"
      onKeyDown={(e) => {
        if (e.key === "Escape" && open && !panel) {
          e.preventDefault();
          e.stopPropagation();
          toggle(false);
          trigger.current?.focus();
        }
      }}
    >
      <button
        className="connect-toggle"
        ref={trigger}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => toggle(!open)}
      >
        <Monitor size={17} />
        Connect
        <ChevronDown size={16} />
      </button>
      <div id={id} hidden={!open} className="connect-list">
        {open && (
          <>
            {!vm.graphicsDisabled && (
              <ConsoleLink
                mode="vnc"
                namespace={vm.namespace}
                name={vm.name}
                href={url("vnc")}
              >
                <Monitor />
                Graphical console
                <ExternalLink />
              </ConsoleLink>
            )}
            {!vm.serialDisabled && (
              <ConsoleLink
                mode="serial"
                namespace={vm.namespace}
                name={vm.name}
                href={url("serial")}
              >
                <SquareTerminal />
                Serial console
                <ExternalLink />
              </ConsoleLink>
            )}
          </>
        )}{" "}
        {(!vm.graphicsDisabled || !vm.serialDisabled) && (
          <button onClick={() => show("native")}>
            <AppWindow />
            Native viewer and virtctl
            <ChevronRight />
          </button>
        )}
        {ssh && (
          <a href={ssh.href} target="_blank" rel="noreferrer">
            <SquareTerminal />
            <span>
              SSH terminal<small>{ssh.host}</small>
            </span>
            <ExternalLink />
          </a>
        )}
        {rdp && (
          <a href={rdp.href} target="_blank" rel="noreferrer">
            <Monitor />
            <span>
              Remote Desktop<small>{rdp.host}</small>
            </span>
            <ExternalLink />
          </a>
        )}
        {!vm.graphicsDisabled && (
          <button onClick={() => show("settings")}>
            <Settings2 />
            Connection settings
            <ChevronRight />
          </button>
        )}
      </div>
      {panel && (
        <Drawer
          title={
            panel === "native"
              ? "Native viewer and virtctl"
              : "Connection settings"
          }
          onClose={() => show(null)}
        >
          <strong>
            {vm.namespace} / {vm.name}
          </strong>
          {panel === "native" ? <Native vm={vm} /> : <Preferences />}
        </Drawer>
      )}
    </div>
  );
}
