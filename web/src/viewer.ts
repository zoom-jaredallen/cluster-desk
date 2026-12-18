import {followConsoleAppearance} from "./console-appearance";
import {bootstrap,terminalAppearance} from "./appearance-runtime";
import { displaySettings } from "./connection-settings";
import "./viewer.css";
import { settings, save } from "./connection-settings";
const params = new URLSearchParams(location.search);
const ns = params.get("namespace"),
  vm = params.get("vm"),
  mode = params.get("mode");
const el = (id: string) => document.getElementById(id)!;
const button = (id: string) => el(id) as HTMLButtonElement;
const input = (id: string) => el(id) as HTMLInputElement;
const screen = el("screen"),
  status = el("status"),
  again = button("again"),
  stop = button("stop"),
  keys = button("keys"),
  full = button("full");
let dispose: (() => void) | undefined,
  closed = false;
function notice(message: string) {
  el("notice").textContent = message;
  el("notice").hidden = !message;
}
function connected() {
  if (closed) return;
  status.textContent = "Connected";
  status.dataset.state = "live";
  stop.disabled = false;
  if (mode === "vnc") {
    keys.hidden = false;
    button("tab").disabled = button("escape").disabled = false;
  }
}
function close(message: string) {
  if (closed) return;
  closed = true;
  status.textContent = message;
  status.dataset.state = "closed";
  el("recovery").hidden = false;
  el("settings").hidden = true;
  button("options").hidden = true;
  again.hidden = false;
  stop.hidden = true;
  keys.hidden = true;
  button("tab").disabled = button("escape").disabled = true;
  dispose?.();
  dispose = undefined;
  screen.replaceChildren();
}
again.onclick = () => location.reload();
stop.onclick = () => close("Disconnected");
full.hidden = !document.fullscreenEnabled;
async function fullscreen() {
  try {
    if (document.fullscreenElement) await document.exitFullscreen();
    else await document.documentElement.requestFullscreen();
  } catch {
    notice(
      "Full screen is unavailable in this browser. Try the browser’s full screen command.",
    );
  }
}
full.onclick = () => void fullscreen();
document.addEventListener("fullscreenchange", () => {
  full.textContent = document.fullscreenElement
    ? "Exit full screen"
    : "Full screen";
});
window.addEventListener(
  "keydown",
  (e) => {
    if (
      !full.hidden &&
      e.ctrlKey &&
      e.shiftKey &&
      !e.altKey &&
      !e.metaKey &&
      e.key === "Enter"
    ) {
      e.preventDefault();
      e.stopImmediatePropagation();
      if (!e.repeat) void fullscreen();
    }
  },
  true,
);
function display(rfb: import("@novnc/novnc").default) {
  const options = button("options"),
    panel = el("settings"),
    prefs = params.has("display")
      ? displaySettings(params.get("display"))
      : settings();
  options.hidden = false;
  options.onclick = () => {
    panel.hidden = !panel.hidden;
    options.setAttribute("aria-expanded", String(!panel.hidden));
  };
  const q = input("quality"),
    c = input("compression"),
    scale = input("scale");
  q.value = String(prefs.quality);
  c.value = String(prefs.compression);
  scale.checked = prefs.scale;
  function apply() {
    rfb.qualityLevel = Number(q.value);
    rfb.compressionLevel = Number(c.value);
    rfb.scaleViewport = scale.checked;
    el("q").textContent = q.value;
    el("c").textContent = c.value;
  }
  apply();
  panel.oninput = () => {
    apply();
    if (params.has("display")) {
      notice("Display adjusted for this session. Set defaults in Settings.");
      return;
    }
    if (
      !save({
        quality: Number(q.value),
        compression: Number(c.value),
        scale: scale.checked,
      })
    )
      notice("Display changes apply only to this session.");
  };
  keys.onclick = () => rfb.sendCtrlAltDel();
  button("escape").onclick = () => rfb.sendKey(0xff1b, "Escape");
  button("tab").onclick = () => {
    rfb.sendKey(0xffe9, "AltLeft", true);
    try {
      rfb.sendKey(0xff09, "Tab");
    } finally {
      rfb.sendKey(0xffe9, "AltLeft", false);
    }
  };
}
async function connect() {
  if (!ns || !vm || !(mode === "vnc" || mode === "serial"))
    throw Error("Missing namespace, virtual machine or console type.");
  const title =
    ns +
    " / " +
    vm +
    " · " +
    (mode === "vnc" ? "Graphical console" : "Serial console");
  document.title = title + " · " + bootstrap.name;
  followConsoleAppearance(title);
  el("heading").textContent = title;
  const inventory = el("inventory") as HTMLAnchorElement;
  if (window.parent !== window) inventory.target = "_top";
  inventory.href = "/#/vms?" + new URLSearchParams({ namespace: ns });
  const path =
    "/api/v1/namespaces/" +
    encodeURIComponent(ns) +
    "/vms/" +
    encodeURIComponent(vm) +
    "/consoles/" +
    mode;
  // Load the renderer before acquiring a short-lived connection ticket.
  const viewer = mode === "vnc" ? await import("@novnc/novnc") : null;
  const serial =
    mode === "serial"
      ? await Promise.all([
          import("@xterm/xterm"),
          import("@xterm/addon-fit"),
          import("@xterm/xterm/css/xterm.css"),
        ])
      : null;
  const headers = new Headers({ "X-ClusterDesk-Request": "1" });
  for (const [key, header] of [
    ["uid", "X-ClusterDesk-VM-UID"],
    ["instanceUID", "X-ClusterDesk-Instance-UID"],
  ]) {
    if (params.has(key)) headers.set(header, params.get(key)!);
  }
  const res = await fetch(path + "/tickets", {
    method: "POST",
    headers,
    cache: "no-store",
  });
  if (!res.ok) {
    const problem = await res.json();
    throw Error(problem.message || "Console access denied");
  }
  const grant: import("./api/generated").ConsoleGrant = await res.json();
  if (
    !grant.ticket ||
    !grant.uid ||
    !grant.instanceUID ||
    (params.has("uid") && params.get("uid") !== grant.uid) ||
    (params.has("instanceUID") &&
      params.get("instanceUID") !== grant.instanceUID)
  )
    throw Error("The console identity could not be verified.");
  // Keep identity across reloads, never the single-use credential.
  history.replaceState(
    null,
    "",
    location.pathname +
      "?" +
      new URLSearchParams({
        namespace: ns,
        vm,
        mode,
        uid: grant.uid,
        instanceUID: grant.instanceUID,
      }),
  );
  const placement = el("placement");
  placement.textContent = [
    "At connection",
    grant.node,
    grant.architecture?.toUpperCase(),
    "Instance " + grant.instanceUID.slice(0, 8),
  ]
    .filter(Boolean)
    .join(" · ");
  placement.title = grant.instanceUID;
  placement.hidden = false;
  const url = new URL(path + "/stream", location.origin);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("ticket", grant.ticket);
  if (closed) return;
  if (viewer) {
    const rfb = new viewer.default(screen, url.href, {
      wsProtocols: ["binary"],
    });
    dispose = () => rfb.disconnect();
    display(rfb);
    rfb.addEventListener("connect", connected);
    rfb.addEventListener("disconnect", () => close("Connection closed"));
    rfb.addEventListener("securityfailure", () =>
      close("The graphical connection was rejected."),
    );
  }
  if (serial) {
    const term = new serial[0].Terminal({
      cursorBlink: true,
      scrollback: 1000,
    });
    const fit = new serial[1].FitAddon();
    term.loadAddon(fit);
    const stopTheme = terminalAppearance(term);
    term.open(screen);
    fit.fit();
    const ws = new WebSocket(url, "binary");
    ws.binaryType = "arraybuffer";
    ws.onopen = () => {
      connected();
      term.focus();
    };
    ws.onmessage = (e) => {
      if (!closed) term.write(new Uint8Array(e.data));
    };
    ws.onclose = () => close("Connection closed");
    ws.onerror = () => close("Connection failed");
    const data = term.onData((value) => {
      if (ws.readyState === WebSocket.OPEN)
        ws.send(new TextEncoder().encode(value));
    });
    const observer = new ResizeObserver(() => {
      if (!closed) fit.fit();
    });
    observer.observe(screen);
    dispose = () => {
      observer.disconnect();
      stopTheme();
      data.dispose();
      ws.close();
      term.dispose();
    };
  }
}
window.addEventListener("pagehide", () => close("Disconnected"));
connect().catch((err) =>
  close(err instanceof Error ? err.message : "Console connection failed"),
);
