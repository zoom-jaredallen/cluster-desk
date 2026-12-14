import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { NamespaceField } from "./access";
import type {
  Certificate,
  CertificateIssue,
  CertificateIssueResult,
  CertificateIssuers,
  PKIPolicy,
} from "./api/generated";
import { Drawer, NameList, Pair } from "./components";
import { validNamespace } from "./model";
import { useData } from "./use-data";

import { IssuerPreflight } from "./certificate-preflight";
import { DNSAdvice } from "./certificate-health";
export type CertificateDraft = {
  namespace: string;
  name: string;
  policy: PKIPolicy;
};

type Review = {
  intent: CertificateIssue;
  certificate: Certificate;
  expires: number;
  token: string;
};

export function CertificateRequest({
  namespace,
  revision,
  close,
  accepted,
  advanced,
  writable,
  presetIssuer,
  application,
}: {
  namespace: string;
  revision: number;
  close: () => void;
  accepted: (certificate: Certificate) => void;
  advanced: (draft: CertificateDraft) => void;
  writable: (namespace: string) => boolean;
  presetIssuer?: string;
  application?: { name: string; host: string };
}) {
  const [ns, setNamespace] = useState(namespace);
  const [name, setName] = useState(application?.name ?? "");
  const [names, setNames] = useState(application?.host ?? "");
  const [selected, select] = useState(presetIssuer || "");
  const [review, setReview] = useState<Review>();
  const [typed, typeName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const confirmation = useRef<HTMLInputElement>(null);
  const operation = useRef<AbortController | null>(null);
  useEffect(() => () => operation.current?.abort(), []);
  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);
  const base =
    ns && validNamespace(ns)
      ? "/api/v1/namespaces/" + encodeURIComponent(ns)
      : "";
  const issuers = useData<CertificateIssuers>(
    base ? base + "/certificate-issuers" : "",
    revision,
  );
  const namespaceIssuers = issuers.data?.issuers;
  const clusterIssuers = issuers.data?.clusterIssuers;
  const options = [
    ...(namespaceIssuers?.items ?? []),
    ...(clusterIssuers?.items ?? []),
  ].map((issuer) => ({
    issuer,
    value: issuer.reference.kind + "/" + issuer.reference.name,
  }));
  const choice = options.find((option) => option.value === selected)?.issuer;
  const dnsNames = names
    .trim()
    .split(/[\s,]+/)
    .filter(Boolean);
  const canReview =
    !!base &&
    writable(ns) &&
    !!name &&
    !!dnsNames.length &&
    !issuers.busy &&
    choice?.state === "ready";

  function back() {
    setReview(undefined);
    typeName("");
    setError("");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const request = new AbortController();
    let intent: CertificateIssue;
    if (review) {
      if (typed !== review.certificate.name) return;
      intent = {
        ...review.intent,
        confirm: {
          name: typed,
          secretName: review.certificate.secretName,
          token: review.token,
          expires: review.expires,
        },
      };
    } else {
      if (!canReview || !choice) return;
      intent = {
        name,
        dnsNames,
        issuerKind:
          choice.reference.kind === "ClusterIssuer"
            ? "ClusterIssuer"
            : "Issuer",
        issuerName: choice.reference.name,
      };
    }
    operation.current = request;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(base + "/certificates", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(intent),
        signal: request.signal,
      });
      if (!response.ok) {
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        const detail = await response.json().catch(() => ({}));
        if (review) back();
        throw new Error(
          detail.message || "The certificate request could not be completed.",
        );
      }
      const result: CertificateIssueResult = await response.json();
      if (request.signal.aborted) return;
      if (result.state === "accepted") {
        accepted(result.certificate);
      } else if (
        result.token &&
        result.expires &&
        result.certificate.secretName
      ) {
        setReview({
          intent,
          certificate: result.certificate,
          token: result.token,
          expires: result.expires,
        });
      } else {
        throw new Error("The issuance review was incomplete. Review again.");
      }
    } catch (err) {
      if (!request.signal.aborted)
        setError(
          err instanceof Error
            ? err.message
            : "The certificate request failed.",
        );
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return (
    <Drawer
      title={review ? "Review certificate issuance" : "Request certificate"}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button type="button" disabled={busy} onClick={review ? back : close}>
            {review ? "Back" : "Cancel"}
          </button>
          <button
            type="submit"
            form="certificate-request"
            className="primary"
            disabled={
              busy || (review ? typed !== review.certificate.name : !canReview)
            }
          >
            {busy
              ? review
                ? "Requesting…"
                : "Reviewing…"
              : review
                ? "Request issuance"
                : "Review issuance"}
          </button>
        </>
      }
    >
      <form id="certificate-request" onSubmit={submit}>
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {review ? (
          <>
            <Pair name="Namespace">{review.certificate.namespace}</Pair>
            <Pair name="Certificate">{review.certificate.name}</Pair>
            <Pair name={review.certificate.issuer.kind}>
              {review.certificate.issuer.name}
            </Pair>
            <Pair name="DNS names">
              <NameList items={review.certificate.dnsNames} label="DNS names" />
            </Pair>
            <Pair name="New TLS Secret">{review.certificate.secretName}</Pair>
            <p>
              Kubernetes admitted the dry run. Applying this request starts
              issuance through the selected issuer. cert-manager will own the
              private key and renew the certificate.
            </p>
            <p>
              Review expires at{" "}
              {new Date(review.expires * 1000).toLocaleTimeString()}.
            </p>
            <label className="field">
              Confirm certificate name
              <input
                ref={confirmation}
                value={typed}
                onChange={(e) => typeName(e.target.value)}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
            </label>
          </>
        ) : (
          <>
            <NamespaceField
              value={ns}
              onChange={(value) => {
                setNamespace(value);
                select("");
              }}
              scopeLocked={!!namespace}
              disabled={busy}
            />
            <label className="field">
              Certificate name
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoComplete="off"
                spellCheck={false}
                maxLength={253}
                required
                disabled={busy}
              />
            </label>
            <label className="field">
              DNS names
              <textarea
                readOnly={!!application}
                value={names}
                onChange={(e) => setNames(e.target.value)}
                placeholder="web.example.test"
                autoComplete="off"
                spellCheck={false}
                maxLength={8192}
                rows={3}
                required
                disabled={busy}
              />
              <small>
                {application
                  ? "This certificate covers the application hostname. Change the hostname in Publishing."
                  : "Enter up to 32 fully qualified hostnames, one per line. Use the advanced request for wildcards or additional names."}
              </small>
            </label>
            {!application && (
              <DNSAdvice
                names={dnsNames}
                change={(next) => setNames(next.join("\n"))}
              />
            )}
            <label className="field">
              Issuer
              <select
                value={selected}
                onChange={(e) => select(e.target.value)}
                disabled={busy || issuers.busy || !options.length}
                required
              >
                <option value="">Select a ready issuer</option>
                {[
                  { label: "Namespace Issuers", kind: "Issuer" },
                  { label: "ClusterIssuers", kind: "ClusterIssuer" },
                ].map(({ label, kind }) => {
                  const group = options.filter(
                    (option) => option.issuer.reference.kind === kind,
                  );
                  return (
                    group.length > 0 && (
                      <optgroup key={kind} label={label}>
                        {group.map(({ issuer, value }) => (
                          <option
                            key={value}
                            value={value}
                            disabled={issuer.state !== "ready"}
                          >
                            {issuer.reference.name}
                            {issuer.state !== "ready"
                              ? " (readiness unavailable)"
                              : ""}
                          </option>
                        ))}
                      </optgroup>
                    )
                  );
                })}
              </select>
            </label>
            {base && issuers.busy && (
              <p role="status">Checking issuer availability…</p>
            )}
            {issuers.error && <p role="alert">{issuers.error}</p>}
            {choice && (
              <IssuerPreflight
                ns={ns}
                name={choice.reference.name}
                kind={choice.reference.kind}
                group={choice.reference.group}
              />
            )}
            {namespaceIssuers?.message && (
              <p role="status">
                Namespace Issuers · {namespaceIssuers.message}
              </p>
            )}
            {namespaceIssuers?.state === "available" &&
              !namespaceIssuers.items.length && (
                <p role="status">This namespace has no Issuers.</p>
              )}
            {clusterIssuers?.message && (
              <p role="status">ClusterIssuers · {clusterIssuers.message}</p>
            )}
            {ns && !writable(ns) && (
              <p role="alert">Write access is required in this namespace.</p>
            )}
            {!application && (
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  advanced({
                    namespace: ns,
                    name,
                    policy: {
                      dnsNames,
                      issuerKind: choice?.reference.kind || "Issuer",
                      issuerName: choice?.reference.name || "",
                      issuerGroup: choice?.reference.group,
                    },
                  })
                }
              >
                Open advanced request
              </button>
            )}
          </>
        )}
      </form>
    </Drawer>
  );
}
