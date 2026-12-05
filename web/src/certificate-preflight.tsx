import { useState } from "react";
import type { PKIIssuerDetail } from "./api/generated";
import { namespacePKIPath } from "./certificate-navigation";
import { useData } from "./use-data";

export function IssuerPreflight({
  ns,
  name,
  kind,
  group,
}: {
  ns: string;
  name?: string;
  kind?: string;
  group?: string;
}) {
  const [requested, setRequested] = useState("");
  const valid = (v: string) =>
    v.length <= 253 &&
    v.split(".").every((s) => /^[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?$/.test(s));
  const cluster = kind === "ClusterIssuer";
  const path =
    name &&
    valid(name) &&
    (cluster || valid(ns)) &&
    (!group || group === "cert-manager.io")
      ? (cluster ? "/api/v1/pki" : namespacePKIPath(ns)) +
        "/issuers/" +
        encodeURIComponent(name)
      : "";
  const result = useData<PKIIssuerDetail>(path === requested ? path : "", 0);
  if (!path) return null;
  const d = result.data,
    config = d?.config,
    acme = config?.provider === "acme",
    server = config?.settings.server;
  return (
    <div className="cert-preflight">
      <button
        type="button"
        aria-expanded={requested === path}
        onClick={() => setRequested(requested === path ? "" : path)}
      >
        {requested === path ? "Hide issuer checks" : "Check issuer and solver"}
      </button>
      {requested === path && (
        <div aria-live="polite">
          {result.busy ? (
            "Reading issuer configuration…"
          ) : !d ? (
            "Issuer details unavailable. Check the scope and permissions before review."
          ) : (
            <>
              <p>
                <strong>
                  {name} · {d.issuer.state}
                </strong>{" "}
                · {config?.provider}
              </p>
              {acme && (
                <>
                  <p>
                    {server ===
                    "https://acme-staging-v02.api.letsencrypt.org/directory"
                      ? "Let’s Encrypt staging. Clients normally reject this test chain."
                      : server ===
                          "https://acme-v02.api.letsencrypt.org/directory"
                        ? "Let’s Encrypt production. Public issuance can disclose DNS names in transparency logs and consume rate limits."
                        : "Check the ACME directory and its trust policy."}
                  </p>
                  <strong>Configured solvers</strong>
                  <ul>
                    {config?.solvers?.map((s, i) => (
                      <li key={i}>
                        {
                          {
                            route53: "DNS-01 · Route 53",
                            cloudflare: "DNS-01 · Cloudflare",
                            httpIngress: "HTTP-01 · Ingress",
                            httpGateway: "HTTP-01 · Gateway",
                            unsupported: "Other solver",
                          }[s.type]
                        }{" "}
                        ·{" "}
                        {s.dnsZones?.join(", ") ||
                          s.dnsNames?.join(", ") ||
                          "No DNS selector shown"}
                        {Object.keys(s.matchLabels || {}).length > 0 &&
                          " · Label selector"}
                      </li>
                    ))}
                  </ul>
                  <small>
                    cert-manager selects a solver for each name. This check does
                    not contact the provider or test credentials.
                  </small>
                </>
              )}
              {d.credentials.length > 0 && (
                <>
                  <strong>Credential references</strong>
                  <ul>
                    {d.credentials.map((c, i) => (
                      <li key={i}>
                        {c.purpose} · {c.name} · {c.state}
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
}
