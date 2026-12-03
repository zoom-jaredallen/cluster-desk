import { useEffect, useRef, useState } from "react";

export function PodLogs({
  namespace,
  name,
  containers,
}: {
  namespace: string;
  name: string;
  containers: string;
}) {
  const names = containers.split(", ").filter(Boolean);
  const [container, select] = useState(names[0] ?? "");
  const [text, setText] = useState("");
  const [status, setStatus] = useState("");
  const [active, setActive] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  async function read(previous = false) {
    request.current?.abort();
    const ctl = new AbortController();
    request.current = ctl;
    setText("");
    setActive(true);
    setStatus("Connecting…");
    try {
      const path =
        "/api/v1/namespaces/" +
        encodeURIComponent(namespace) +
        "/pods/" +
        encodeURIComponent(name) +
        "/logs";
      const response = await fetch(
        path +
          "?" +
          new URLSearchParams({
            container,
            ...(previous ? { previous: "1" } : {}),
          }),
        { signal: ctl.signal, cache: "no-store" },
      );
      if (!response.ok) {
        const error = await response.json().catch(() => ({}));
        throw new Error(
          error.message || "Log request failed (" + response.status + ")",
        );
      }
      if (!response.body) throw new Error("Log stream unavailable");
      const reader = response.body
        .pipeThrough(new TextDecoderStream())
        .getReader();
      setStatus(
        previous ? "Reading previous logs" : "Following for up to 45 seconds",
      );
      for (;;) {
        const { done, value } = await reader.read();
        if (done || ctl.signal.aborted) break;
        setText((previous) => (previous + value).slice(-131072));
      }
      if (!ctl.signal.aborted) setStatus("Stream ended");
    } catch (error) {
      if (!ctl.signal.aborted)
        setStatus(error instanceof Error ? error.message : "Log stream failed");
    } finally {
      if (!ctl.signal.aborted) setActive(false);
    }
  }
  function stop() {
    request.current?.abort();
    setActive(false);
    setStatus("Stream stopped");
  }
  return (
    <section className="pod-logs">
      <h3>Container logs</h3>
      {names.length > 1 && (
        <label>
          Container{" "}
          <select
            disabled={active}
            value={container}
            onChange={(e) => {
              select(e.target.value);
              setText("");
              setStatus("");
            }}
          >
            {names.map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
      )}
      <button className="secondary" onClick={active ? stop : () => void read()}>
        {active ? "Stop following" : "View logs"}
      </button>
      {!active && (
        <button onClick={() => void read(true)}>Previous logs</button>
      )}
      {status && (
        <p role="status" className="hint">
          {status}
        </p>
      )}
      {text && (
        <pre tabIndex={0} aria-label="Pod log output">
          {text}
        </pre>
      )}
    </section>
  );
}
