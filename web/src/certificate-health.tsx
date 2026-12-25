import {
  Clock,
  Files,
  ShieldAlert,
  ScanLine,
  TriangleAlert,
} from "lucide-react";
import type { Certificate } from "./api/generated";
import {
  certificateLink,
  certificateIssuerLink,
  certificateParams,
  certificateURL,
} from "./certificate-navigation";
import {
  type certificateHealth,
  dayIn,
  shiftDay,
  zoneFor,
  deadline,
  metrics,
  coveredNames,
} from "./certificate-health-model";
import { createContext, useContext } from "react";
import "./certificate-health.css";

export const CertificateHealth = createContext<ReturnType<typeof certificateHealth> | null>(null);
export function useCertificateHealth() {
  const health = useContext(CertificateHealth);
  if (!health) throw new Error("Certificate workspace is missing");
  return health;
}

function inventory(risk: string, reset = false) {
  const p = certificateParams();
  p.delete("tab");
  p.delete("page");
  if (reset)
    for (const k of [
      "q",
      "health",
      "owner",
      "issuerKind",
      "expiryWindow",
      "keyType",
      "work",
      "sort",
    ])
      p.delete(k);
  if (risk && risk !== metrics[0]) p.set("risk", risk);
  else p.delete("risk");
  return certificateURL(p);
}
export function Zone() {
  const p = certificateParams();
  return (
    <label className="cert-zone">
      Time zone{" "}
      <select
        value={p.get("zone") === "local" ? "local" : "utc"}
        onChange={(e) => {
          if (e.target.value === "local") p.set("zone", "local");
          else p.delete("zone");
          location.hash = certificateURL(p);
        }}
      >
        <option value="utc">UTC</option>
        <option value="local">
          {Intl.DateTimeFormat().resolvedOptions().timeZone}
        </option>
      </select>
    </label>
  );
}
type Props = { items: Certificate[]; now: number };
export function Metrics({ items, now, health }: { health: boolean } & Props) {
  const { includesRisk } = useCertificateHealth();
  const risk = certificateParams().get("risk") || metrics[0];
  const counts = new Map(
    metrics.map((label) => [
      label,
      items.filter((c) => includesRisk(c, label, now)).length,
    ]),
  );
  return (
    <nav className="cert-metrics" aria-label="Certificate totals in scope">
      {!health && (
        <select
          className="cert-view-select"
          aria-label="Certificate risk"
          value={risk}
          onChange={(e) => (location.hash = inventory(e.target.value))}
        >
          {metrics.map((label) => (
            <option value={label} key={label}>
              {label} · {counts.get(label)}
            </option>
          ))}
        </select>
      )}
      {metrics.map((label, i) => {
        const Icon = [Files, TriangleAlert, Clock, ShieldAlert, ScanLine][i];
        return (
          <a
            key={label}
            aria-current={!health && label === risk ? "true" : undefined}
            href={inventory(label, health)}
          >
            <span>
              <Icon size={16} aria-hidden />
              {label}
            </span>
            <strong>{counts.get(label)}</strong>
          </a>
        );
      })}
    </nav>
  );
}
function Outlook({ items, now }: Props) {
  const zone = zoneFor(certificateParams()),
    today = dayIn(now, zone);
  const weeks = Array.from({ length: 6 }, (_, i) => ({
    from: shiftDay(today, i * 7),
    to: shiftDay(today, i * 7 + 6),
    renew: 0,
    expire: 0,
  }));
  for (const c of items)
    for (const kind of ["renew", "expire"] as const) {
      const t = Date.parse(
        (kind === "renew" ? c.renewalTime : c.notAfter) || "",
      );
      if (!Number.isFinite(t)) continue;
      const day = dayIn(t, zone),
        w = weeks.find((w) => w.from <= day && w.to >= day);
      if (w) w[kind]++;
    }
  const max = Math.max(1, ...weeks.flatMap((w) => [w.renew, w.expire]));
  return (
    <section className="panel certificate-panel">
      <h2>Renewal outlook</h2>
      <p className="certificate-muted">
        Weekly controller targets and expiries · {zone}
      </p>
      <div className="cert-legend">
        <span>Renewals</span>
        <span>Expiries</span>
      </div>
      <div className="cert-weeks">
        {weeks.map((w) => {
          const p = certificateParams();
          for (const k of [
            "event",
            "calendarIssuer",
            "calendarNamespace",
            "calendarStatus",
            "calendarOwner",
          ])
            p.delete(k);
          for (const [k, v] of Object.entries({
            tab: "calendar",
            calendar: "agenda",
            from: w.from,
            to: w.to,
            day: w.from,
          }))
            p.set(k, v);
          const label = new Date(w.from + "T00:00:00Z").toLocaleDateString(
            "en-GB",
            { day: "numeric", month: "short", timeZone: "UTC" },
          );
          return (
            <a
              key={w.from}
              href={certificateURL(p)}
              aria-label={
                label +
                ", " +
                w.renew +
                " renewal targets, " +
                w.expire +
                " expiries"
              }
            >
              <span>
                {[w.renew, w.expire].map((n, i) => (
                  <b key={i} style={{ height: (n / max) * 75 + "%" }}>
                    <small>{n}</small>
                  </b>
                ))}
              </span>
              {label}
            </a>
          );
        })}
      </div>
      <small>
        Choose a week to open its agenda. Expiry dates can change after renewal.
      </small>
    </section>
  );
}
export function Health({ items, now, partial }: { partial: boolean } & Props) {
  const { issue, includesRisk } = useCertificateHealth();
  const urgent = items
    .filter((c) => issue(c, now))
    .sort(
      (a, b) =>
        (Date.parse(a.notAfter || "") || Infinity) -
        (Date.parse(b.notAfter || "") || Infinity),
    );
  const states = [
    "Verified match",
    "Delivery mismatch",
    "Trust failed",
    "Inconclusive",
    "Unchecked",
  ];
  const counts = states.map(
    (s) => items.filter((c) => includesRisk(c, s, now)).length,
  );
  const issuers = new Map<string, { c: Certificate; n: number }>();
  for (const c of items) {
    const k = [
      c.issuer.group,
      c.issuer.kind,
      c.issuer.kind === "ClusterIssuer" ? "" : c.namespace,
      c.issuer.name,
    ].join("/");
    const v = issuers.get(k) || { c, n: 0 };
    v.n++;
    issuers.set(k, v);
  }
  return (
    <div className="cert-health">
      <div className="cert-column">
        <section className="panel certificate-panel">
          <h2>Needs attention</h2>
          {urgent.length === 0 && (
            <p>
              {partial
                ? "No exceptions among the visible certificates. Coverage is incomplete."
                : "No current exceptions in the visible inventory. Check delivery coverage and unknown states separately."}
            </p>
          )}
          {urgent.slice(0, 6).map((c) => (
            <a
              className="cert-line"
              key={c.namespace + "/" + c.name}
              href={certificateLink(c.namespace, c.name)}
            >
              <span>
                <strong>{c.name}</strong>
                <small>
                  {c.namespace} · Expiry · {deadline(c.notAfter, now)}
                </small>
              </span>
              <span>{issue(c, now)} →</span>
            </a>
          ))}
          {urgent.length > 6 && (
            <a href={inventory("Needs attention", true)}>
              View all {urgent.length} exceptions
            </a>
          )}
        </section>
        <Outlook items={items} now={now} />
      </div>
      <div className="cert-column">
        <section className="panel certificate-panel">
          <h2>Delivery coverage</h2>
          <p>
            <strong>{items.length - counts[4]}</strong> of {items.length} with
            delivery results
          </p>
          <div className="cert-coverage" aria-hidden>
            {counts.map((n, i) => (
              <span key={i} style={{ flex: n }} />
            ))}
          </div>
          {states.map((s, i) => (
            <a key={s} className="cert-line" href={inventory(s, true)}>
              {s}
              <strong>{counts[i]}</strong>
            </a>
          ))}
          <small>
            Checks run on request against approved endpoints. This tab remembers
            results for ten minutes or until the certificate changes. A match
            compares sampled connections to the Secret and checks trust. Open
            the certificate for issuance evidence.
          </small>
        </section>

        <section className="panel certificate-panel">
          <h2>Issuers</h2>
          <div className="cert-signers">
            {[...issuers]
              .sort((a, b) => b[1].n - a[1].n)
              .map(([k, { c, n }]) => (
                <a
                  className="cert-line"
                  key={k}
                  href={
                    c.issuer.group && c.issuer.group !== "cert-manager.io"
                      ? certificateLink(c.namespace, c.name)
                      : certificateIssuerLink(c.issuer, c.namespace)
                  }
                >
                  <span>
                    {c.issuer.name || "Unspecified"}
                    <small>
                      {c.issuer.kind === "ClusterIssuer"
                        ? "ClusterIssuer"
                        : c.namespace + " · " + (c.issuer.kind || "Issuer")}
                    </small>
                  </span>
                  <strong>{n}</strong>
                </a>
              ))}
          </div>
          {!items.length && <p>No visible certificates.</p>}
        </section>
      </div>
    </div>
  );
}
export function DNSAdvice({
  names,
  change,
}: {
  names: string[];
  change: (names: string[]) => void;
}) {
  if (!names.some((n) => n.startsWith("*."))) return null;
  const redundant = coveredNames(names);
  return (
    <aside className="certificate-notice" aria-label="Wildcard coverage">
      <strong>Check wildcard coverage</strong>
      <p>
        A wildcard covers one label. Keep the parent domain and deeper names if
        needed. ACME wildcards require a matching DNS-01 solver. Check its zone
        and credential references before issuance.
      </p>
      {!!redundant.length && (
        <>
          <p role="status">
            Already covered by a wildcard · {redundant.join(", ")}. Some
            authorities reject redundant names.
          </p>
          <button
            type="button"
            onClick={() => change(names.filter((n) => !redundant.includes(n)))}
          >
            Remove covered names
          </button>
        </>
      )}
    </aside>
  );
}
