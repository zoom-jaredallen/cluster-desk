import { useEffect, useRef, useState } from "react";
import { IconButton } from "./vm-tool-button";
import { SquareTerminal, Unplug } from "lucide-react";
import type {
  ModuleItem,
  PodTerminalTicket,
  WorkloadContainer,
} from "./api/generated";
import { terminalAppearance } from "./appearance-runtime";
import { submit } from "./workload-api";

export function PodTerminal({
  item,
  containers,
}: {
  item: ModuleItem;
  containers: WorkloadContainer[];
}) {
  const [container, select] = useState(containers[0]?.name || "");
  const [active, setActive] = useState(false),
    [message, setMessage] = useState("");
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!active || !host.current) return;
    const target = host.current;
    let disposed = false,
      socket: WebSocket | undefined,
      cleanup = () => {};
    let ended = false;
    const finish = (message: string) => {
      if (!disposed && !ended) {
        ended = true;
        setMessage(message);
        setActive(false);
      }
    };
    async function open() {
      setMessage("Requesting terminal access…");
      const base =
        "/api/v1/namespaces/" +
        encodeURIComponent(item.namespace) +
        "/pods/" +
        encodeURIComponent(item.name) +
        "/terminal/";
      const [{ Terminal }, { FitAddon }] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
        import("@xterm/xterm/css/xterm.css"),
      ]);
      if (disposed) return;
      const { ticket } = await submit<PodTerminalTicket>(base + "tickets", {
        uid: item.uid,
        container,
      });
      if (disposed) return;
      const term = new Terminal({
        fontSize: 13,
        scrollback: 500,
        allowProposedApi: false,
      });
      const fit = new FitAddon();
      term.loadAddon(fit);
      const stopTheme = terminalAppearance(term);
      term.open(target);
      const url = new URL(base + "stream", location.href);
      url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      url.searchParams.set("ticket", ticket);
      url.searchParams.set("container", container);
      const ws = (socket = new WebSocket(url, "binary"));
      ws.binaryType = "arraybuffer";
      function send(channel: number, value: string) {
        if (ws.readyState !== WebSocket.OPEN) return;
        const bytes = new TextEncoder().encode(value);
        const frame = new Uint8Array(bytes.length + 1);
        frame[0] = channel;
        frame.set(bytes, 1);
        ws.send(frame);
      }
      const resize = () =>
        send(4, JSON.stringify({ Width: term.cols, Height: term.rows }));
      const observer = new ResizeObserver(() => {
        if (!disposed) fit.fit();
      });
      observer.observe(target);
      cleanup = () => {
        stopTheme();
        observer.disconnect();
        term.dispose();
      };
      term.onData((data) => send(0, data));
      term.onResize(resize);
      ws.onopen = () => {
        if (disposed) return;
        fit.fit();
        resize();
        term.focus();
        setMessage("Connected to " + container + " · /bin/sh");
      };
      ws.onmessage = (e) => {
        if (disposed) return;
        const bytes = new Uint8Array(e.data);
        if (bytes[0] === 1 || bytes[0] === 2) term.write(bytes.subarray(1));
        if (bytes[0] === 3) {
          try {
            const result = JSON.parse(
              new TextDecoder().decode(bytes.subarray(1)),
            );
            finish(
              result.status === "Success"
                ? "Terminal closed."
                : "Shell exited or /bin/sh is unavailable.",
            );
          } catch {
            finish("Terminal ended.");
          }
        }
      };
      ws.onerror = () =>
        finish(
          "Terminal unavailable. Check Pod access, shell availability and WebSocket support.",
        );
      ws.onclose = () =>
        finish("Terminal disconnected. Reopen to start a new shell.");
    }
    void open().catch((e) =>
      finish(e instanceof Error ? e.message : "Terminal unavailable."),
    );
    return () => {
      disposed = true;
      socket?.close();
      cleanup();
    };
  }, [active, container, item.uid, item.namespace, item.name]);
  return (
    <>
      <div className="pod-control">
        <h3>Interactive terminal</h3>
        {containers.length > 1 ? (
          <select
            aria-label="Terminal container"
            disabled={active}
            value={container}
            onChange={(e) => select(e.target.value)}
          >
            {containers.map((c) => (
              <option key={c.name}>{c.name}</option>
            ))}
          </select>
        ) : (
          <span>{container}</span>
        )}
        <IconButton
          name={active ? "Disconnect terminal" : "Open terminal"}
          icon={active ? <Unplug /> : <SquareTerminal />}
          disabled={!container}
          onClick={() => {
            setMessage("");
            setActive((v) => !v);
          }}
        />
      </div>
      <small>
        Runs /bin/sh with the container’s permissions. Leaving this view or
        staying idle for two minutes disconnects the session.
      </small>
      {message && <p role="status">{message}</p>}
      {active && <div className="pod-terminal" ref={host} />}
    </>
  );
}
