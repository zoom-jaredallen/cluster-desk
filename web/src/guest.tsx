import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import type { GuestDetails, VM } from "./api/generated";
import { Pair } from "./components";
import "./guest.css";

export function GuestPanel({ vm }: { vm: VM }) {
  const [open, setOpen] = useState(false);
  if (!vm.uid || vm.status !== "Running") return null;
  return (
    <details
      className="guest-details"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>Guest details</summary>
      {open && <GuestReport key={vm.uid} vm={vm} />}
    </details>
  );
}

function GuestReport({ vm }: { vm: VM }) {
  const { namespace, name, uid } = vm;
  const [revision, setRevision] = useState(0);
  const [report, setReport] = useState<GuestDetails>();
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    setReport(undefined);
    setError("");
    async function read() {
      const url = `/api/v1/namespaces/${encodeURIComponent(namespace)}/vms/${encodeURIComponent(name)}/guest`;
      const response = await fetch(url, {
        headers: { "X-ClusterDesk-VM-UID": uid },
        signal: controller.signal,
        cache: "no-store",
      });
      if (!response.ok) {
        const body = await response.json().catch(() => ({}));
        throw Error(
          body.message || `Guest details unavailable (${response.status})`,
        );
      }
      const data: GuestDetails = await response.json();
      if (!controller.signal.aborted) setReport(data);
    }
    void read().catch((e) => {
      if (!controller.signal.aborted) setError(e.message);
    });
    return () => controller.abort();
  }, [namespace, name, uid, revision]);
  if (!report && !error) return <p role="status">Reading guest details…</p>;
  return (
    <>
      {error && <p role="alert">{error}</p>}
      {report && (
        <>
          <Pair name="Guest agent">
            {[report.agent, report.agentVersion].filter(Boolean).join(" · ")}
          </Pair>
          {report.warning && <p role="status">{report.warning}</p>}
          <Pair name="Operating system">{report.os || "Not reported"}</Pair>
          {report.kernel && <Pair name="Kernel">{report.kernel}</Pair>}
          {report.machine && <Pair name="Machine">{report.machine}</Pair>}
          {report.hostname && <Pair name="Hostname">{report.hostname}</Pair>}
          {report.timezone && <Pair name="Time zone">{report.timezone}</Pair>}
          <h4>Network interfaces</h4>
          {!report.interfaces.length && <p>No interfaces reported.</p>}
          {report.interfaces.map((item, index) => (
            <div className="guest-interface" key={index}>
              <strong>
                {[item.name, item.device].filter(Boolean).join(" · ") ||
                  `Interface ${index + 1}`}
              </strong>
              <div>{item.addresses.join(", ") || "No address reported"}</div>
              <small>
                {[item.mac, item.state, item.source]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            </div>
          ))}
        </>
      )}
      <button
        className="text"
        type="button"
        onClick={() => setRevision((v) => v + 1)}
      >
        <RefreshCw size={14} /> Refresh guest details
      </button>
    </>
  );
}
