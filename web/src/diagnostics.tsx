import { guestURL, query } from "./vm-route";
import { PodHistory } from "./history-view";
import { useState } from "react";
import { useVisibleRefresh } from "./use-visible-refresh";
import {
  Cpu,
  MemoryStick,
  Download,
  RefreshCw,
  TriangleAlert,
  ChevronRight,
} from "lucide-react";
import type { VM, VMDiagnostics } from "./api/generated";
import { Pair, Status, Warnings } from "./components";
import { useData } from "./use-data";
import "./diagnostics.css";

const needsAttention = (v: VM) =>
  /error|failed|failure|backoff|unschedulable|unknown|notfound|waitingforvolume|invalid/i.test(
    v.status,
  );
export function Attention({
  vms,
  open,
  all,
}: {
  vms: VM[];
  open: (vm: VM) => void;
  all: () => void;
}) {
  const issues = vms.filter(needsAttention);
  if (!issues.length) return null;
  return (
    <section className="panel attention">
      <div className="panel-head">
        <h2>
          <TriangleAlert />
          Needs attention ({issues.length})
        </h2>
        <button className="text" onClick={all}>
          All VMs
        </button>
      </div>
      {issues.slice(0, 5).map((vm) => (
        <button
          key={vm.namespace + "/" + vm.name}
          className="issue"
          aria-label={`Investigate ${vm.name} in ${vm.namespace}, ${vm.status}`}
          onClick={() => open(vm)}
        >
          <span>
            {vm.name}
            <small>
              {vm.namespace} · {vm.guestArch || "Architecture unknown"}
            </small>
          </span>
          <Status value={vm.status} />
          <ChevronRight size={16} />
        </button>
      ))}
    </section>
  );
}
function guidance(report: VMDiagnostics) {
  if (
    !report.failures &&
    !/error|failed|backoff|unschedulable/i.test(report.status)
  )
    return "";
  const reason = [
    ...report.conditions.filter(
      (c) => c.status === "False" || c.type === "Failure",
    ),
    ...report.events.filter((e) => e.type === "Warning"),
  ]
    .map((e) => e.reason + " " + e.message)
    .join(" ");
  if (/could not set register|failed to put registers/i.test(reason))
    return "A launch reported a CPU register error. Check KVM and the host kernel on the affected node before retrying.";
  if (/FailedScheduling|Unschedulable/i.test(reason + " " + report.status))
    return "Check guest architecture, node selectors, taints and available CPU and memory. Confirm the disk can mount on an eligible node.";
  if (
    /FailedMount|FailedAttachVolume|DataVolumeError/i.test(
      reason + " " + report.status,
    )
  )
    return "Check the attached claim, its storage class and whether another guest is using it.";
  return "Review conditions and recent warnings before retrying. Earlier events can describe a different launch.";
}
function stamp(s: string) {
  return s && Number.isFinite(Date.parse(s))
    ? new Date(s).toLocaleString()
    : "Time unavailable";
}
function download(report: VMDiagnostics) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify(report, null, 2) + "\n"], {
      type: "application/json",
    }),
  );
  link.download = report.namespace + "-" + report.name + "-diagnostics.json";
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 30000);
}
type OverviewReport = VMDiagnostics & { eventsCheckedAt?: string };

function mergeDiagnostics(old: OverviewReport, next: OverviewReport, revision: string) {
  if (!next.eventsDeferred) return next;
  if (next.uid !== old.uid || next.eventRevision !== revision) return undefined;
  return { ...next, eventsCheckedAt: old.eventsCheckedAt || old.sampledAt };
}

export function Diagnostics({
  vm,
  revision,
  summary = false,
}: {
  vm: VM;
  revision: number;
  summary?: boolean;
}) {
  const [rev, setRev] = useState(0);
  const [poll, setPoll] = useState({ revision: 0, filter: "" });
  const url = vm.uid
    ? "/api/v1/namespaces/" +
      encodeURIComponent(vm.namespace) +
      "/vms/" +
      encodeURIComponent(vm.name) +
      "/diagnostics?uid=" +
      encodeURIComponent(vm.uid)
    : "";
  const { data: d, error, busy } = useData<OverviewReport>(url, revision + rev, {
    ...poll,
    scope: JSON.stringify([summary, vm.uid, vm.status, vm.instanceUID, vm.node, vm.ready]),
    parameter: "eventRevision",
    canMerge: (old, filter) => old.eventRevision === filter,
    merge: mergeDiagnostics,
  });
  useVisibleRefresh(
    15000,
    () => setPoll((old) => ({
      revision: old.revision + 1,
      filter: summary && old.revision % 4 !== 3 ? d?.eventRevision || "" : "",
    })),
    true,
    () => setRev((v) => v + 1),
  );
  if (!url) return null;
  if (summary)
    return (
      <>
        <h2>Health and utilization</h2>
        {error && <p role="alert">{error}</p>}
        {!d && busy && <p>Reading guest status…</p>}
        {d && (
          <>
            {(d.findings?.[0] ||
              guidance(d) ||
              (d.status && d.status !== vm.status)) && (
              <p>
                {d.findings?.[0]?.title ||
                  guidance(d) ||
                  "Reported state · " + d.status}
              </p>
            )}
            {d.findings?.[0] && <p>{d.findings[0].nextStep}</p>}
            {d.sampledAt && <small>Observed {stamp(d.sampledAt)}</small>}
            {d.sampledAt && (
              <small>
                {d.warnings.some((w) => w.startsWith("Events:"))
                  ? "Event evidence unavailable"
                  : "Events checked " + stamp(d.eventsCheckedAt || d.sampledAt)}
              </small>
            )}
            {!d.launchers.length && <p>No launcher metrics reported.</p>}
            {d.launchers.map((p) => (
              <section key={p.uid || p.name}>
                <h3>Launcher pod · {p.phase}</h3>
                <small>{p.name} · Includes virtualization overhead</small>
                <div className="launcher-metrics">
                  <div>
                    <span>
                      <Cpu size={17} />
                      CPU
                    </span>
                    <strong>
                      {p.cpuCores == null
                        ? "Unavailable"
                        : Math.round(p.cpuCores * 1000) + " mCPU"}
                    </strong>
                  </div>
                  <div>
                    <span>
                      <MemoryStick size={18} />
                      Memory
                    </span>
                    <strong>
                      {p.memoryMiB == null
                        ? "Unavailable"
                        : Math.round(p.memoryMiB).toLocaleString() + " MiB"}
                    </strong>
                  </div>
                </div>
                {p.sampledAt && (
                  <small>Metrics sampled {stamp(p.sampledAt)}</small>
                )}
                <PodHistory
                  at={p.sampledAt || d.sampledAt}
                  cpu={p.cpuCores}
                  memory={p.memoryMiB}
                />
                {p.uid && (
                  <a
                    href={
                      "#/monitoring?" +
                      new URLSearchParams({
                        namespace: vm.namespace,
                        scope: vm.namespace,
                        pod: p.name,
                        uid: p.uid,
                      })
                    }
                  >
                    Historical resource usage
                  </a>
                )}
              </section>
            ))}
          </>
        )}
        <p>
          <a href={guestURL(vm, "Events", query().get("inspect") === "1")}>
            View conditions and events
          </a>
        </p>
      </>
    );
  const hint = d && guidance(d);
  return (
    <section className="diagnostics" aria-label="VM diagnostics">
      <header>
        <h3>Diagnostics</h3>
        <button
          className="text"
          disabled={busy}
          onClick={() => setRev((v) => v + 1)}
        >
          <RefreshCw size={14} /> Refresh diagnostics
        </button>
      </header>
      {error && <p role="alert">{error}</p>}
      {!d && busy && <p>Reading guest status…</p>}
      {d && (
        <>
          {hint && (!d.findings?.length || d.failures > 0 || d.retryAt) && (
            <div className="diagnostic-tip">
              {d.failures > 0 && (
                <strong>Consecutive launch failures · {d.failures}</strong>
              )}
              {!d.findings?.length && hint}
              {d.lastFailedInstanceUID && (
                <small>Last failed instance · {d.lastFailedInstanceUID}</small>
              )}
              {d.retryAt && <small>Retry after {stamp(d.retryAt)}</small>}
            </div>
          )}
          {!!d.findings?.length && (
            <section aria-label="Diagnostic findings">
              <h4>What to check</h4>
              <p>
                Recent warnings can outlive a failure. Match the source and time
                to the affected launch.
              </p>
              {d.findings.map((f) => (
                <article
                  className="event-warning"
                  key={f.code + "/" + f.source}
                >
                  <strong>{f.title}</strong>
                  <small>
                    {f.source} · {stamp(f.time)}
                  </small>
                  {f.nextStep}
                </article>
              ))}
            </section>
          )}
          {d.guestOS && <Pair name="Guest OS">{d.guestOS}</Pair>}
          {d.addresses.length > 0 && (
            <Pair name="Guest addresses">{d.addresses.join(", ")}</Pair>
          )}
          {d.launchers.map((p) => (
            <div className="launcher" key={p.name}>
              <strong>Launcher pod · {p.phase}</strong>
              <small>
                {p.name} · {p.node || "Unassigned"}
              </small>
              <Pair name="Pod CPU">
                {p.cpuCores == null
                  ? "Unavailable"
                  : Math.round(p.cpuCores * 1000) + " mCPU"}
              </Pair>
              <Pair name="Pod memory">
                {p.memoryMiB == null
                  ? "Unavailable"
                  : Math.round(p.memoryMiB) + " MiB"}
              </Pair>
              <PodHistory
                at={d.sampledAt}
                cpu={p.cpuCores}
                memory={p.memoryMiB}
              />
              {p.sampledAt && (
                <small>Metrics sampled {stamp(p.sampledAt)}</small>
              )}
            </div>
          ))}
          <Warnings items={d.warnings} />
          <details>
            <summary>Conditions ({d.conditions.length})</summary>
            {d.conditions.length === 0 && <p>No conditions reported.</p>}
            {d.conditions.map((c, i) => (
              <article key={i}>
                <strong>
                  {c.type} · {c.status}
                </strong>
                <small>
                  {c.source} · {stamp(c.time)}
                </small>
                {c.reason} {c.message}
              </article>
            ))}
          </details>
          <details open={!!hint}>
            <summary>Recent events ({d.events.length})</summary>
            {d.events.length === 0 && (
              <p>
                No visible events. Kubernetes retains events for a limited time.
              </p>
            )}
            {d.events.map((e, i) => (
              <article
                className={e.type === "Warning" ? "event-warning" : ""}
                key={i}
              >
                <strong>
                  {e.type} · {e.reason}
                  {e.count > 1 && " × " + e.count}
                </strong>
                <small>
                  {e.source} · {stamp(e.time)}
                </small>
                {e.message}
              </article>
            ))}
          </details>
          <small>
            Updated {stamp(d.sampledAt)} · Refreshes every 15 seconds while
            visible.
          </small>
          <button onClick={() => download(d)}>
            <Download size={15} /> Download report
          </button>
          <small>
            Review addresses, conditions and event messages before sharing.
          </small>
        </>
      )}
    </section>
  );
}
