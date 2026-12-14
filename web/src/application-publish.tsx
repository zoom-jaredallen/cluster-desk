import { useState, lazy, Suspense } from "react";
import type { ManagedItem, DNSDestinations } from "./api/generated";
import { Pair } from "./components";
import { IngressEditor } from "./ingress-editor";
import { useData } from "./use-data";
import { reviewAllowed, title, mode } from "./dns-model";
import { Lookup, type Samples } from "./dns-lookup";
import { certificateLink } from "./certificate-navigation";
import "./ingresses.css";
import "./dns.css";
const CertificateRequest = lazy(() =>
  import("./certificate-request").then((m) => ({
    default: m.CertificateRequest,
  })),
);
const DNS = lazy(() =>
  import("./dns-editor").then((m) => ({ default: m.Editor })),
);

export default function Publish({
  item,
  ns,
  refresh,
}: {
  item: ManagedItem;
  ns: string;
  refresh: () => void;
}) {
  const r = item.runtime,
    route = r?.route;
  const [draft, setHost] = useState("");
  const host = route?.rules[0]?.host ?? draft.trim().toLowerCase();
  const [dialog, open] = useState("");
  const [certificate, setCert] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, load] = useState(0);
  const [samples, sample] = useState<Samples>({});
  const available = r?.routeState === "private";
  const valid =
    host.length <= 253 &&
    /^[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z][a-z0-9-]*$/.test(host);
  const destinations = useData<DNSDestinations>(
    route ? "/api/v1/dns/destinations?discover=true" : "",
    revision,
  );
  const matches =
    destinations.data?.items.filter((d) =>
      host.endsWith("." + d.zone.replace(/\.$/, "")),
    ) ?? [];
  const target = matches.find((d) => dialog === "dns-" + d.id);
  const close = () => open("");
  const port = item.chart === "home-assistant" ? 8123 : 80;
  const addresses = route?.addresses ?? [];
  const ips = addresses.filter((a) => /^\d+(\.\d+){3}$/.test(a));
  const ipv6 = addresses.filter((a) => a.includes(":"));
  const kind =
    target?.types.includes("A") && ips.length
      ? "A"
      : target?.types.includes("AAAA") && ipv6.length
        ? "AAAA"
        : (target?.types[0] ?? "A");
  const tls = route?.tls[0];
  return (
    <div className="publication">
      {notice && <p role="status">{notice}</p>}
      <section>
        <h3>{route ? "Traefik route" : "Publish through Traefik"}</h3>
        <Pair name="Web Service">
          {ns}/{item.name} · {port}
        </Pair>
        {route ? (
          <>
            <Pair name="Hostname">{host}</Pair>
            <Pair name="Ingress class">{route.className}</Pair>
            <Pair name="TLS">{tls?.secret || "HTTP only"}</Pair>
            {route.certificate && (
              <a href={certificateLink(ns, route.certificate)}>
                View certificate
              </a>
            )}
            <Pair name="Controller addresses">
              {addresses.join(", ") || "Awaiting address"}
            </Pair>
            {r?.routeState === "changed" && (
              <p role="alert">
                The Service changed. Withdraw this route before republishing.
              </p>
            )}
            <p>
              Withdrawal removes the Ingress. DNS records, certificates and the
              application remain.
            </p>
            <button
              disabled={route.withdrawing}
              onClick={() => open("withdraw")}
            >
              {route.withdrawing ? "Withdrawing…" : "Withdraw route"}
            </button>
          </>
        ) : available ? (
          <>
            <p>
              Choose a hostname and a certificate. The route uses the web port
              only. DNS is reviewed separately after creation.
            </p>
            <label className="field">
              Application hostname
              <input
                value={draft}
                placeholder="app.example.org"
                onChange={(e) => {
                  setHost(e.target.value);
                  setCert("");
                  setNotice("");
                }}
              />
            </label>
            {certificate && (
              <p>
                <a href={certificateLink(ns, certificate)}>
                  Check {certificate}
                </a>{" "}
                before creating the route.
              </p>
            )}
            <div className="release-tools">
              <button disabled={!valid} onClick={() => open("certificate")}>
                Request certificate
              </button>
              <button
                className="primary"
                disabled={!valid || r?.health !== "Healthy"}
                onClick={() => open("route")}
              >
                Configure route
              </button>
            </div>
            {r?.health !== "Healthy" && (
              <p>Wait for a healthy workload before publishing.</p>
            )}
            <p>
              Already have a certificate or TLS Secret? Choose it when
              configuring the route. HTTP is also available for testing.
            </p>
            {item.chart === "home-assistant" && (
              <p>
                Configure Home Assistant to trust the Traefik proxy before using
                forwarded requests.
              </p>
            )}
          </>
        ) : (
          <p role="alert">
            {r?.routeState === "conflict"
              ? "The route name is in use by another resource. Check Ingresses."
              : "Route status unavailable. Check Ingress permissions and refresh."}
          </p>
        )}
      </section>
      {route && r?.routeState !== "changed" && (
        <section>
          <h3>DNS for {host}</h3>
          <p>
            Use an address reachable by your clients. An assigned address does
            not confirm DNS or browser access.
          </p>
          {destinations.error ? (
            <p role="alert">{destinations.error}</p>
          ) : destinations.busy ? (
            <p>Checking DNS destinations…</p>
          ) : !matches.length ? (
            <p>
              No matching managed zone. Configure this hostname with your DNS
              provider.
            </p>
          ) : (
            matches.map((d) => (
              <div key={d.id} className="publish-zone">
                <strong>{title(d)}</strong>
                <p>
                  {mode(d)} · {d.message || d.status}
                </p>
                {reviewAllowed(d, true) && d.policy !== "bootstrap" && (
                  <button onClick={() => open("dns-" + d.id)}>
                    Configure DNS · {d.id}
                  </button>
                )}
                {d.canLookup && (
                  <Lookup
                    key={host}
                    destination={d}
                    samples={samples}
                    observe={(k, v) => sample((prev) => ({ ...prev, [k]: v }))}
                    now={Date.now()}
                    initialName={host}
                    initialType={d.types[0]}
                  />
                )}
              </div>
            ))
          )}
          <a href="#/dns">DNS management</a>
        </section>
      )}
      <Suspense fallback={<p role="status">Loading editor…</p>}>
        {dialog === "certificate" && (
          <CertificateRequest
            namespace={ns}
            revision={0}
            application={{ name: item.name + "-web", host }}
            writable={(n) => n === ns}
            close={close}
            advanced={() => {}}
            accepted={(cert) => {
              setCert(cert.name);
              close();
              setNotice(
                "Certificate requested. Wait for issuance before creating the TLS route.",
              );
            }}
          />
        )}
        {(dialog === "route" || (dialog === "withdraw" && route)) && (
          <IngressEditor
            namespace={ns}
            initial={dialog === "withdraw" ? route : undefined}
            service={item.name}
            certificate={certificate}
            application={{ host, uid: item.uid, port }}
            close={close}
            done={() => {
              setNotice(
                dialog === "withdraw"
                  ? "Withdrawal submitted."
                  : "Route submitted. Check the controller address and DNS.",
              );
              close();
              refresh();
            }}
          />
        )}
        {target && (
          <DNS
            change={{
              destination: target.id,
              action: "create",
              preset: {
                name: host,
                type: kind,
                values: kind === "A" ? ips : kind === "AAAA" ? ipv6 : [],
              },
            }}
            destinations={[target]}
            namespace={ns}
            loading={false}
            writable={true}
            vms={false}
            refresh={() => load((x) => x + 1)}
            close={close}
            done={(message) => {
              setNotice(message);
              close();
              load((x) => x + 1);
            }}
          />
        )}
      </Suspense>
    </div>
  );
}
