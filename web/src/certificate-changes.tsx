import { reviewExpired, useReviewExpired } from "./use-review-expiry";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import { useData } from "./use-data";
import { DNSAdvice } from "./certificate-health";
import { IssuerPreflight } from "./certificate-preflight";
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent, ReactNode } from "react";
import type {
  Certificate,
  PKIChange,
  PKIPolicy,
  PKIRecord,
  PKIResult,
} from "./api/generated";
import { NamespaceField } from "./access";
import { Drawer, Pair, Status } from "./components";
import {
  certificatePath,
  downloadCertificateFile,
  namespacePKIPath,
  ownerLabel,
  renewalStatus,
  safeSourceURL,
} from "./certificate-navigation";

export async function sendCertificateChange(
  ns: string,
  body: PKIChange,
  signal?: AbortSignal,
): Promise<PKIResult> {
  return requestJSON<PKIResult>(namespacePKIPath(ns) + "/change", {
    method: "POST", body, signal,
    failure: (status, message) => Error(message || "Certificate operation failed (" + status + ")."),
  });
}

const errorText = (error: unknown) =>
  error instanceof Error ? error.message : "Certificate operation failed.";
export function PKIWarnings({ items }: { items?: string[] }) {
  return items && items.length > 0 ? (
    <ul className="certificate-warnings" aria-label="Coverage and warnings">
      {items.map((item, i) => (
        <li key={i}>{item}</li>
      ))}
    </ul>
  ) : null;
}

const actionLabel = {
  create: "Request certificate",
  edit: "Edit certificate policy",
  delete: "Retire certificate",
  renew: "Renew now",
  rotate: "Rotate key",
  approve: "Approve request",
  deny: "Deny request",
  submit: "Submit certificate signing request",
};
type Action = keyof typeof actionLabel;
type Target = { name: string; uid?: string; resourceVersion?: string };
type Review = { ns: string; intent: PKIChange; result: PKIResult };

const splitNames = (value: string) =>
  value
    .trim()
    .split(/[\s,]+/)
    .filter(Boolean);

type FieldName<K extends keyof PKIPolicy> = { key: K; label: string };
type ListPolicyKey =
  | "dnsNames"
  | "ipAddresses"
  | "uris"
  | "emails"
  | "organizations"
  | "usages"
  | "countries"
  | "localities"
  | "provinces"
  | "organizationalUnits";
type MetadataKey = "secretLabels" | "secretAnnotations";
type StringField = FieldName<
  | "commonName"
  | "duration"
  | "renewBefore"
  | "issuerName"
  | "issuerGroup"
  | "secretName"
> & { hint?: string; required?: boolean };
const durationFields: StringField[] = [
  { key: "duration", label: "Requested lifetime", hint: "For example, 2160h." },
  {
    key: "renewBefore",
    label: "Renew before expiry",
    hint: "For example, 720h.",
  },
];

function PolicyFields({
  policy,
  onChange,
  editing,
  csr,
}: {
  policy: PKIPolicy;
  onChange: (policy: PKIPolicy) => void;
  editing: boolean;
  csr: boolean;
}) {
  const [dnsText, setDNSText] = useState(() =>
    (policy.dnsNames || []).join("\n"),
  );
  function update<K extends keyof PKIPolicy>(key: K, value: PKIPolicy[K]) {
    onChange({ ...policy, [key]: value });
  }

  function stringField({ key, label, hint, required }: StringField) {
    return (
      <label className="field" key={key}>
        {label}
        <input
          type="text"
          value={policy[key] || ""}
          spellCheck={false}
          required={required}
          onChange={(e) => update(key, e.target.value)}
        />
        {hint && <small>{hint}</small>}
      </label>
    );
  }

  function textList({ key, label }: FieldName<ListPolicyKey>, hint?: string) {
    return (
      <label className="field" key={key}>
        {label}
        <textarea
          defaultValue={(policy[key] || []).join("\n")}
          rows={2}
          onChange={(e) =>
            update(
              key,
              key === "usages" ||
                key === "organizations" ||
                key === "localities" ||
                key === "provinces" ||
                key === "organizationalUnits"
                ? e.target.value
                    .split(/[\n,]+/)
                    .map((value) => value.trim())
                    .filter(Boolean)
                : splitNames(e.target.value),
            )
          }
        />
        {hint && <small>{hint}</small>}
      </label>
    );
  }

  function numberField(
    { key, label }: FieldName<"size" | "renewPercent" | "revisionLimit">,
    max?: number,
  ) {
    return (
      <label className="field" key={key}>
        {label}
        <input
          type="number"
          min={1}
          max={max}
          value={policy[key] || ""}
          onChange={(e) => update(key, Number(e.target.value))}
        />
      </label>
    );
  }

  function choice(
    {
      key,
      label,
    }: FieldName<"algorithm" | "encoding" | "rotation" | "issuerKind">,
    values: string[],
    defaultLabel = "Use issuer defaults",
  ) {
    const value = policy[key] || "";
    const options =
      value && !values.includes(value) ? [...values, value] : values;
    return (
      <label className="field" key={key}>
        {label}
        <select value={value} onChange={(e) => update(key, e.target.value)}>
          <option value="">{defaultLabel}</option>
          {options.map((option) => (
            <option key={option}>{option}</option>
          ))}
        </select>
      </label>
    );
  }

  function metadataField(key: MetadataKey, label: string) {
    return (
      <label className="field">
        {label}
        <textarea
          rows={2}
          defaultValue={Object.entries(policy[key] || {})
            .map(([name, value]) => name + "=" + value)
            .join("\n")}
          onChange={(e) => {
            const entries = e.target.value
              .split("\n")
              .map((line) => {
                const index = line.indexOf("=");
                return index < 0
                  ? [line.trim(), ""]
                  : [line.slice(0, index).trim(), line.slice(index + 1).trim()];
              })
              .filter(([name]) => !!name);
            update(key, Object.fromEntries(entries));
          }}
        />
      </label>
    );
  }

  return (
    <>
      {!csr && (
        <>
          <label className="field">
            DNS names
            <textarea
              rows={3}
              value={dnsText}
              onChange={(e) => {
                setDNSText(e.target.value);
                update("dnsNames", splitNames(e.target.value));
              }}
            />
            <small>Separate names with commas or new lines.</small>
          </label>
          <DNSAdvice
            names={policy.dnsNames || []}
            change={(names) => {
              setDNSText(names.join("\n"));
              update("dnsNames", names);
            }}
          />
        </>
      )}
      <div className="certificate-form-grid">
        {choice(
          { key: "issuerKind", label: "Issuer kind" },
          ["Issuer", "ClusterIssuer"],
          "Issuer",
        )}
        {stringField({
          key: "issuerName",
          label: "Issuer name",
          required: true,
        })}
      </div>
      {stringField({
        key: "issuerGroup",
        label: "Issuer API group",
        hint: "Defaults to cert-manager.io.",
      })}
      {csr ? (
        textList(
          { key: "usages", label: "Usages" },
          "For example, digital signature, server auth.",
        )
      ) : (
        <>
          {editing ? (
            <Pair name="TLS Secret">{policy.secretName || "—"}</Pair>
          ) : (
            stringField({
              key: "secretName",
              label: "New TLS Secret",
              hint: "Leave blank to allocate a unique name.",
            })
          )}
          <h3>Renewal policy</h3>
          <div className="certificate-form-grid">
            {durationFields.map((field) =>
              stringField(
                policy.renewPercent && field.key === "renewBefore"
                  ? {
                      ...field,
                      hint: "Clear the renewal percentage to use a time interval.",
                    }
                  : field,
              ),
            )}
            {numberField(
              { key: "renewPercent", label: "Renew before (%)" },
              100,
            )}
            {numberField({
              key: "revisionLimit",
              label: "Retained request revisions",
            })}
          </div>
          <p className="certificate-muted">
            Protected key downloads require every issued request revision. Set
            retention before the first renewal if you need this option.
          </p>
          <details className="certificate-form-settings">
            <summary>Subject and alternative names</summary>
            {stringField({ key: "commonName", label: "Common name" })}
            {textList({ key: "organizations", label: "Organizations" })}
            {textList({
              key: "organizationalUnits",
              label: "Organizational units",
            })}
            {textList({ key: "countries", label: "Countries" })}
            {textList({ key: "provinces", label: "States or provinces" })}
            {textList({ key: "localities", label: "Localities" })}
            {textList({ key: "ipAddresses", label: "IP addresses" })}
            {textList({ key: "uris", label: "URIs" })}
            {textList({ key: "emails", label: "Email addresses" })}
          </details>
          <details className="certificate-form-settings">
            <summary>Key and usage settings</summary>
            <div className="certificate-form-grid">
              {choice({ key: "algorithm", label: "Key algorithm" }, [
                "RSA",
                "ECDSA",
                "Ed25519",
              ])}
              {numberField({ key: "size", label: "Key size (bits)" })}
              {choice({ key: "encoding", label: "Key encoding" }, [
                "PKCS1",
                "PKCS8",
              ])}
              {choice({ key: "rotation", label: "Key rotation policy" }, [
                "Always",
                "Never",
              ])}
            </div>
            {textList(
              { key: "usages", label: "Usages" },
              "For example, digital signature, server auth, client auth.",
            )}
            <label className="certificate-check">
              <input
                type="checkbox"
                checked={policy.isCA || false}
                onChange={(e) => update("isCA", e.target.checked)}
              />{" "}
              Request a CA certificate
            </label>
            <fieldset className="certificate-fieldset">
              <legend>Additional output formats</legend>
              {["DER", "CombinedPEM"].map((format) => (
                <label key={format} className="certificate-check">
                  <input
                    type="checkbox"
                    checked={policy.outputFormats?.includes(format) || false}
                    onChange={(e) =>
                      update(
                        "outputFormats",
                        e.target.checked
                          ? [...(policy.outputFormats || []), format]
                          : (policy.outputFormats || []).filter(
                              (item) => item !== format,
                            ),
                      )
                    }
                  />{" "}
                  {format}
                </label>
              ))}
            </fieldset>
          </details>
          <details className="certificate-form-settings">
            <summary>TLS Secret metadata</summary>
            <p className="certificate-muted">
              Enter one label-compatible name=value per line. Use the
              pki.clusterdesk.local/ prefix. Clear an edited field to remove its
              current entries under this prefix.
            </p>
            {metadataField("secretLabels", "Secret template labels")}
            {metadataField("secretAnnotations", "Secret template annotations")}
          </details>
        </>
      )}
    </>
  );
}

function ManifestReview({ value }: { value: PKIResult }) {
  return (
    <>
      {value.summary && <p role="status">{value.summary}</p>}
      {value.secretName && <Pair name="TLS Secret">{value.secretName}</Pair>}
      <PKIWarnings items={value.warnings} />
      {value.before && (
        <details open>
          <summary>Current configuration</summary>
          <pre className="certificate-manifest">{value.before}</pre>
        </details>
      )}
      {value.after && (
        <details open>
          <summary>Proposed configuration</summary>
          <pre className="certificate-manifest">{value.after}</pre>
        </details>
      )}
    </>
  );
}

function GitHandoff({
  review,
  busy,
  check,
}: {
  review: Review;
  busy: boolean;
  check: (mode: "copy" | "download") => Promise<void>;
}) {
  const result = review.result;
  const url = safeSourceURL(result.url);
  return (
    <>
      <h3>Git handoff</h3>
      <Pair name="Source">
        {result.source ||
          "Confirm the controlling source with your GitOps administrator."}
      </Pair>
      <Pair name="Observed revision">{result.revision || "Unknown"}</Pair>
      <p>
        Find the controlling file in the repository, compare the proposed
        configuration with its current branch, then submit the change through
        the repository’s review process.
      </p>
      <div className="certificate-action-row">
        {result.after && (
          <>
            <button
              disabled={busy}
              type="button"
              onClick={() => void check("copy")}
            >
              Copy configuration
            </button>
            <button
              disabled={busy}
              type="button"
              onClick={() => void check("download")}
            >
              Download configuration
            </button>
          </>
        )}
        {url && (
          <a
            className="certificate-button"
            href={url}
            target="_blank"
            rel="noreferrer"
          >
            Open source in repository
          </a>
        )}
      </div>
      <p>
        After merge, refresh the certificate and verify the observed source
        revision and issuance. Revert the repository change to recover.
      </p>
    </>
  );
}

export function CertificateChange({
  action,
  namespace,
  target,
  policy: initial,
  initialName,
  initialNamespace,
  close,
  accepted,
  writable,
  fullPage = false,
  children,
}: {
  action: Action;
  namespace: string;
  target?: Target;
  policy?: PKIPolicy;
  initialName?: string;
  initialNamespace?: string;
  close: () => void;
  accepted: (ns: string, name: string, result: PKIResult) => void;
  writable: (ns: string) => boolean;
  fullPage?: boolean;
  children?: ReactNode;
}) {
  const id = useId();
  const [ns, setNamespace] = useState(initialNamespace || namespace);
  const [name, setName] = useState(target?.name || initialName || "");
  const [policy, setPolicy] = useState<PKIPolicy>(
    initial || { issuerKind: "Issuer" },
  );
  const [reason, setReason] = useState("");
  const [csr, setCSR] = useState("");
  const [typed, setTyped] = useState("");
  const [review, setReview] = useState<Review>();
  const expired = useReviewExpired(review?.result.expires);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const confirmInput = useRef<HTMLInputElement>(null);
  const request = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (review?.result.state === "review") confirmInput.current?.focus();
  }, [review]);

  const newResource = action === "create" || action === "submit";
  const hasPolicy = newResource || action === "edit";
  const decision = action === "approve" || action === "deny";
  const title = review
    ? review.result.state === "git"
      ? "Review source change"
      : "Review " + actionLabel[action].toLowerCase()
    : actionLabel[action];
  const canReview =
    !!ns &&
    !!name.trim() &&
    writable(ns) &&
    (newResource || (!!target?.uid && !!target?.resourceVersion)) &&
    (!hasPolicy || !!policy.issuerName?.trim()) &&
    (!decision || !!reason.trim()) &&
    (action !== "submit" || !!csr.trim());

  function back() {
    setReview(undefined);
    setTyped("");
    setError("");
    setMessage("");
  }

  async function run(
    event?: FormEvent<HTMLFormElement>,
    artifact?: "copy" | "download",
  ) {
    event?.preventDefault();
    if (busy) return;
    const confirm = review?.result;
    if (
      artifact
        ? confirm?.state !== "git"
        : review
          ? confirm?.state !== "review" || reviewExpired(confirm.expires) || typed !== review.intent.name
          : !canReview
    )
      return;
    const body: PKIChange = review
      ? review.intent
      : {
          action,
          name: name.trim(),
          uid: target?.uid,
          resourceVersion: target?.resourceVersion,
          policy: hasPolicy
            ? {
                ...policy,
                secretLabels:
                  policy.secretLabels === initial?.secretLabels
                    ? undefined
                    : policy.secretLabels,
                secretAnnotations:
                  policy.secretAnnotations === initial?.secretAnnotations
                    ? undefined
                    : policy.secretAnnotations,
              }
            : undefined,
          reason: decision ? reason.trim() : undefined,
          csr: action === "submit" ? csr.trim() : undefined,
        };
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      if (artifact && review && confirm) {
        const latest = await sendCertificateChange(
          review.ns,
          body,
          controller.signal,
        );
        const keys = [
          "state",
          "before",
          "after",
          "source",
          "url",
          "revision",
        ] as const;
        if (keys.some((key) => latest[key] !== confirm[key]) || !latest.after) {
          back();
          throw new Error(
            "The source or proposed change has changed. Review the current configuration again.",
          );
        }
        if (artifact === "copy")
          await navigator.clipboard.writeText(latest.after);
        else
          downloadCertificateFile(
            body.name + "-proposal.yaml",
            "text/yaml;charset=utf-8",
            latest.after,
          );
        setMessage(
          artifact === "copy"
            ? "Configuration copied."
            : "Configuration downloaded.",
        );
        return;
      }
      const result = await sendCertificateChange(
        review?.ns || ns,
        confirm?.token && confirm.expires
          ? {
              ...body,
              confirm: {
                name: typed,
                token: confirm.token,
                expires: confirm.expires,
              },
            }
          : body,
        controller.signal,
      );
      if (controller.signal.aborted) return;
      if (result.state === "accepted" || result.state === "active") {
        accepted(review?.ns || ns, body.name, result);
      } else if (
        result.state === "git" ||
        (result.state === "review" && result.token && result.expires)
      ) {
        setTyped("");
        setReview({ ns, intent: body, result });
      } else {
        throw new Error(
          "The review response was incomplete. Review the operation again.",
        );
      }
    } catch (failure) {
      if (controller.signal.aborted) return;
      if (review && !artifact) back();
      setError(errorText(failure));
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  const content = (
    <form
      id={id}
      className="certificate-change-form"
      onSubmit={(event) => void run(event)}
    >
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {message && <p role="status">{message}</p>}
      {review ? (
        <>
          <Pair name="Namespace">{review.ns}</Pair>
          <Pair
            name={
              decision || action === "submit"
                ? "CertificateRequest"
                : "Certificate"
            }
          >
            {review.intent.name}
          </Pair>
          <ManifestReview value={review.result} />
          {review.result.state === "git" ? (
            <GitHandoff
              review={review}
              busy={busy}
              check={(mode) => run(undefined, mode)}
            />
          ) : (
            <>
              {expired && !busy && <p role="alert">This review expired. Go back and review the change again.</p>}
              {review.result.expires && (
                <p className="certificate-muted">
                  Review expires at{" "}
                  {new Date(review.result.expires * 1000).toLocaleTimeString()}.
                </p>
              )}
              <label className="field">
                Confirm{" "}
                {decision || action === "submit" ? "request" : "certificate"}{" "}
                name
                <input
                  ref={confirmInput}
                  type="text"
                  value={typed}
                  onChange={(e) => setTyped(e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                  required
                  disabled={busy}
                />
              </label>
            </>
          )}
        </>
      ) : (
        <fieldset className="certificate-fieldset" disabled={busy}>
          {newResource ? (
            <div className="certificate-form-grid">
              <NamespaceField
                value={ns}
                scopeLocked={!!namespace}
                disabled={busy}
                onChange={setNamespace}
              />
              <label className="field">
                {action === "submit" ? "Request name" : "Certificate name"}
                <input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  maxLength={253}
                  autoComplete="off"
                  spellCheck={false}
                />
              </label>
            </div>
          ) : (
            <Pair name={decision ? "CertificateRequest" : "Certificate"}>
              {ns} / {name}
            </Pair>
          )}
          {hasPolicy && (
            <PolicyFields
              policy={policy}
              onChange={setPolicy}
              editing={action === "edit"}
              csr={action === "submit"}
            />
          )}
          {hasPolicy && (
            <>
              <IssuerPreflight
                ns={ns}
                name={policy.issuerName?.trim()}
                kind={policy.issuerKind}
                group={policy.issuerGroup}
              />
              {action === "create" && (
                <small>
                  Review checks the destination for an existing Secret or
                  Certificate claim. A new Secret can be picked up by workloads
                  already referencing its name.
                </small>
              )}
            </>
          )}
          {decision && (
            <label className="field">
              Decision reason
              <textarea
                required
                maxLength={180}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </label>
          )}
          {action === "submit" && (
            <label className="field">
              PEM certificate signing request
              <textarea
                required
                rows={7}
                maxLength={48_000}
                spellCheck={false}
                autoComplete="off"
                value={csr}
                onChange={(e) => setCSR(e.target.value)}
              />
              <small>
                Paste a signed CSR with its PEM headers. The signing key stays
                with the requester.
              </small>
            </label>
          )}
          {action === "renew" && (
            <p>
              Start a new issuance attempt. cert-manager keeps the current TLS
              Secret available while the replacement is issued.
            </p>
          )}
          {action === "rotate" && (
            <p>
              Request a replacement key and certificate. Confirm the key
              rotation policy allows a new key, then compare the new public key
              fingerprint.
            </p>
          )}
          {action === "delete" && (
            <p>
              Review the source, consumers and TLS Secret before retiring this
              Certificate. Revocation is a separate operation with the signing
              authority.
            </p>
          )}
          {decision && (
            <p>
              Approval and denial are final for this request. Kubernetes also
              enforces signer-specific permission.
            </p>
          )}
          {ns && !writable(ns) && (
            <p role="alert">Write access is required in this namespace.</p>
          )}
        </fieldset>
      )}
    </form>
  );

  const buttons = (
    <>
      {review && (
        <button type="button" disabled={busy} onClick={back}>
          Back
        </button>
      )}
      <button type="button" disabled={busy} onClick={close}>
        {review?.result.state === "git" ? "Close" : "Cancel"}
      </button>
      {review?.result.state !== "git" && (
        <button
          type="submit"
          form={id}
          className={action === "delete" && review ? "danger" : "primary"}
          disabled={
            busy || (review ? expired || typed !== review.intent.name : !canReview)
          }
        >
          {busy
            ? "Checking…"
            : review
              ? actionLabel[action]
              : "Review " +
                (action === "create" || action === "submit"
                  ? "request"
                  : action === "edit"
                    ? "policy"
                    : action === "delete"
                      ? "retirement"
                      : action === "renew"
                        ? "renewal"
                        : action === "rotate"
                          ? "rotation"
                          : "decision")}
        </button>
      )}
    </>
  );

  if (!fullPage)
    return (
      <Drawer
        title={title}
        onClose={() => {
          if (!busy) close();
        }}
        footer={buttons}
      >
        {children}
        {content}
      </Drawer>
    );

  return (
    <div className="certificate-split">
      <section className="panel certificate-panel">
        <h2>{title}</h2>
        {content}
        <div className="certificate-action-row">{buttons}</div>
      </section>
      <aside className="panel certificate-panel">
        <h2>{action === "submit" ? "Request approval" : "After issuance"}</h2>
        {action === "submit" ? (
          <p>
            Review the signing request after it appears in the Requests view.
            The configured approver and signer determine whether it can proceed.
          </p>
        ) : (
          <p>
            cert-manager writes the certificate and its key to the destination
            Secret. The renewal calendar updates when the controller reports a
            schedule.
          </p>
        )}
        {children}
      </aside>
    </div>
  );
}

function RenewalStatusCheck({ certificate: c }: { certificate: Certificate }) {
  const [revision, refresh] = useState(0);
  const result = useData<Certificate>(
    revision ? certificatePath(c.namespace) + "/" + encodeURIComponent(c.name) : "",
    revision,
    undefined,
    15000,
  );
  const current = result.data;
  let status = "Checking certificate…";
  if (!result.busy) {
    if (result.error || !current) {
      status = "Certificate status is unavailable. Check again before retrying.";
    } else if (current.uid !== c.uid || current.name !== c.name || current.namespace !== c.namespace) {
      status = "The certificate identity changed. Select it again.";
    } else {
      status = "Renewal · " + renewalStatus[current.renewal];
      if (current.revision !== undefined) status += " · Revision " + current.revision;
    }
  }
  return (
    <div>
      <button type="button" disabled={result.busy} onClick={() => refresh((n) => n + 1)}>
        Check status
      </button>
      {revision > 0 && <p role="status">{status}</p>}
    </div>
  );
}

type BatchItem = {
  certificate: Certificate;
  state: string;
  detail?: string;
  review?: PKIResult;
  intent?: PKIChange;
};

export function CertificateBatch({
  certificates,
  close,
  refresh,
}: {
  certificates: Certificate[];
  close: () => void;
  refresh: () => void;
}) {
  const [rows, setRows] = useState<BatchItem[]>(() =>
    certificates.map((certificate) => ({ certificate, state: "Selected" })),
  );
  const [busy, setBusy] = useState(false);
  const [mode, setMode] = useState<"review" | "apply">("review");
  const [typed, setTyped] = useState("");
  const stopped = useRef(false);
  useEffect(
    () => () => {
      stopped.current = true;
    },
    [],
  );
  const reviewCount = rows.filter((row) => row.state === "Reviewed").length;
  const canRetry = rows.some(
    (row) =>
      row.state === "Failed" ||
      row.state === "Unsent" ||
      row.state === "Selected",
  );

  async function run(applying: boolean) {
    if (busy) return;
    setBusy(true);
    setTyped("");
    stopped.current = false;
    for (const [index, row] of rows.entries()) {
      if (
        applying
          ? row.state !== "Reviewed"
          : !["Selected", "Failed", "Unsent"].includes(row.state)
      )
        continue;
      function update(patch: Partial<BatchItem>) {
        setRows((old) =>
          old.map((item, i) => (i === index ? { ...item, ...patch } : item)),
        );
      }
      if (stopped.current) {
        update({ state: "Unsent", detail: "Stopped before sending." });
        continue;
      }
      try {
        const c = row.certificate;
        if (!c.uid || !c.resourceVersion)
          throw new Error(
            "Certificate identity or resource version is unavailable.",
          );
        if (applying && row.review?.token && row.review.expires && row.intent) {
          update({ state: "Requesting", detail: "" });
          const result = await sendCertificateChange(c.namespace, {
            ...row.intent,
            confirm: {
              name: c.name,
              token: row.review.token,
              expires: row.review.expires,
            },
          });
          if (result.state !== "accepted" && result.state !== "active")
            throw new Error(
              "Kubernetes did not accept the request. Review it again.",
            );
          update({
            state: result.state === "accepted" ? "Accepted" : "Already issuing",
            detail: result.summary,
          });
        } else {
          update({ state: "Reviewing", detail: "" });
          const response = await fetch(
            certificatePath(c.namespace) + "/" + encodeURIComponent(c.name),
            { cache: "no-store" },
          );
          if (response.status === 401)
            window.dispatchEvent(new Event("clusterdesk-session-expired"));
          if (!response.ok)
            throw new Error("Current certificate details are unavailable.");
          const latest: Certificate = await response.json();
          if (latest.uid !== c.uid || !latest.resourceVersion)
            throw new Error(
              "The certificate identity changed. Select it again.",
            );
          if (stopped.current) {
            update({ state: "Unsent", detail: "Stopped before sending." });
            continue;
          }
          const intent = {
            action: "renew",
            name: c.name,
            uid: c.uid,
            resourceVersion: latest.resourceVersion,
          };
          const result = await sendCertificateChange(c.namespace, intent);
          if (result.state === "active") {
            update({ state: "Already issuing", detail: result.summary });
          } else if (
            result.state === "review" &&
            result.token &&
            result.expires
          ) {
            update({
              state: "Reviewed",
              detail: [result.summary, ...(result.warnings || [])]
                .filter(Boolean)
                .join(" · "),
              review: result,
              intent,
            });
          } else
            throw new Error(
              "Renewal could not be reviewed for this certificate.",
            );
        }
      } catch (error) {
        update({
          // A review can be repeated safely. An interrupted apply may already
          // have issued a renewal and must stay out of the retry set.
          state: applying && error instanceof ExchangeUnavailable ? "Unknown" : "Failed",
          detail: errorText(error),
          review: undefined,
          intent: undefined,
        });
      }
    }
    if (applying) refresh();
    setMode("apply");
    setBusy(false);
  }

  return (
    <Drawer
      title="Batch renewal"
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          {busy ? (
            <button
              type="button"
              onClick={() => {
                stopped.current = true;
              }}
            >
              Stop sending
            </button>
          ) : (
            <button type="button" onClick={close}>
              Close
            </button>
          )}
          {!busy && canRetry && (
            <button
              className={reviewCount ? "" : "primary"}
              type="button"
              onClick={() => void run(false)}
            >
              {mode === "review"
                ? "Review selected certificates"
                : "Review remaining certificates"}
            </button>
          )}
          {!busy && reviewCount > 0 && (
            <button
              className="primary"
              type="button"
              onClick={() => void run(true)}
              disabled={typed !== "renew " + reviewCount}
            >
              Renew {reviewCount}{" "}
              {reviewCount === 1 ? "certificate" : "certificates"}
            </button>
          )}
        </>
      }
    >
      <p>
        Renewals are sent one at a time. Review issuer rate limits before
        replacing certificates together. Already accepted requests continue if
        you stop sending.
      </p>
      <ul className="certificate-batch-results" aria-live="polite">
        {rows.map(({ certificate: c, state, detail }) => (
          <li key={c.namespace + "/" + c.name}>
            <strong>
              {c.namespace} / {c.name}
            </strong>
            <small>
              {ownerLabel(c)} ·{" "}
              {c.policy?.rotation === "Always"
                ? "Key rotation enabled"
                : "Check key rotation policy"}
            </small>
            <Status value={state} />
            {detail && <small>{detail}</small>}
            {state === "Unknown" && <RenewalStatusCheck certificate={c} />}
          </li>
        ))}
      </ul>
      {reviewCount > 0 && !busy && (
        <label className="field">
          Type <strong>renew {reviewCount}</strong> to confirm
          <input
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoComplete="off"
          />
        </label>
      )}
    </Drawer>
  );
}

export const requestTarget = (request: PKIRecord): Target => ({
  name: request.name,
  uid: request.uid,
  resourceVersion: request.resourceVersion,
});
