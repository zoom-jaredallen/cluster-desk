import type { Host } from "./model";
import "./host-usage.css";

const value = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 3 });
const percent = new Intl.NumberFormat(undefined, {
  style: "percent",
  maximumFractionDigits: 1,
});

export function hostReading(host: Host, cpu: boolean) {
  const used = cpu ? host.cpuUsedCores : host.memoryUsedGiB;
  const total = cpu ? host.cpuCores : host.memoryGiB;
  const ratio = used != null && total != null && total > 0 ? used / total : null;
  const amount = (n: number | null | undefined) =>
    n == null ? "Unavailable" : value.format(n) + (cpu ? (n === 1 ? " core" : " cores") : " GiB");
  return { used: amount(used), total: amount(total), ratio };
}

export function HostUsage({ host, cpu, detail = false }: {
  host: Host;
  cpu: boolean;
  detail?: boolean;
}) {
  const { used, total, ratio } = hostReading(host, cpu);
  return (
    <div className={detail ? "host-reading host-detail" : "host-reading"}>
      <div>
        {detail && <strong>{cpu ? "CPU" : "Memory"}</strong>}
        <span>{used}{detail && <span className="host-total"> / {total}</span>}</span>
        {ratio !== null && <strong>{ratio > 0 && ratio < 0.001 ? "<0.1%" : percent.format(ratio)}</strong>}
      </div>
      {ratio !== null && (
        <span className="host-track" aria-hidden="true">
          <span style={{ width: Math.min(100, ratio * 100) + "%" }} />
        </span>
      )}
    </div>
  );
}
