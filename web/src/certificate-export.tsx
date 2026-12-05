import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import type {
  Certificate,
  PKIExportApproval,
  PKIExportDownload,
  PKIExportIntent,
  PKIExportReview,
  PKIExportSource,
} from "./api/generated";
import { Drawer, Pair } from "./components";
import "./certificate-export.css";

type Format = PKIExportIntent["format"];
const formats: Record<Format, [string, string]> = {
  pem: ["Leaf certificate", "Public certificate in PEM format"],
  der: ["Leaf certificate (DER)", "Binary public certificate"],
  chain: [
    "Full chain",
    "Leaf followed by the supplied chain certificates in PEM order",
  ],
  ca: [
    "CA certificates",
    "Public certificates from ca.crt. Verify trust independently.",
  ],
  pkcs8: ["Private key", "Password-encrypted PKCS#8 PEM"],
  pfx: [
    "PKCS#12 bundle",
    "Password-protected PFX with the private key, leaf and supplied chain",
  ],
};
const sensitive = (format: Format) => format === "pkcs8" || format === "pfx";
const canVerify = () =>
  window.isSecureContext &&
  typeof PublicKeyCredential !== "undefined" &&
  typeof PublicKeyCredential.parseCreationOptionsFromJSON === "function" &&
  typeof PublicKeyCredential.parseRequestOptionsFromJSON === "function" &&
  typeof PublicKeyCredential.prototype.toJSON === "function";

async function passkey(
  review: PKIExportReview,
  create: boolean,
  signal: AbortSignal,
) {
  const { publicKey } = JSON.parse(review.options || "{}");
  const credential = create
    ? await navigator.credentials.create({
        publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey),
        signal,
      })
    : await navigator.credentials.get({
        publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey),
        signal,
      });
  if (!(credential instanceof PublicKeyCredential))
    throw new Error("Passkey verification was cancelled.");
  return JSON.stringify(credential.toJSON());
}

async function post(path: string, body: object, signal: AbortSignal) {
  const response = await fetch(path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
    },
    body: JSON.stringify(body),
    cache: "no-store",
    redirect: "error",
    signal,
  });
  if (!response.ok) {
    if (response.status === 401)
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    const detail = await response.json().catch(() => ({}));
    throw new Error(
      detail.message ||
        "Export failed. Refresh and review the certificate again.",
    );
  }
  return response;
}

export function CertificateExport({
  certificate,
  close,
}: {
  certificate: Certificate;
  close: () => void;
}) {
  return (
    <ExportDrawer
      key={[
        certificate.namespace,
        certificate.name,
        certificate.uid,
        certificate.revision,
      ].join("/")}
      certificate={certificate}
      close={close}
    />
  );
}
function ExportDrawer({
  certificate,
  close,
}: {
  certificate: Certificate;
  close: () => void;
}) {
  const { namespace, name, uid } = certificate;
  const target = namespace + "/" + name;
  const base =
    "/api/v1/namespaces/" +
    encodeURIComponent(namespace) +
    "/pki/certificates/" +
    encodeURIComponent(name) +
    "/export/";
  const [source, setSource] = useState<PKIExportSource>();
  const [format, choose] = useState<Format>("chain");
  const [exporter, select] = useState("");
  const [review, setReview] = useState<PKIExportReview>();
  const [approval, setApproval] = useState<PKIExportApproval>();
  const [refresh, reload] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const operation = useRef<AbortController | null>(null);
  const form = useRef<HTMLFormElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const blob = useRef("");
  const info = review?.source ?? source;
  const user = info?.exporters.find((x) => x.name === exporter);
  const privateFile = sensitive(format);
  const verifiedBrowser = canVerify();
  function clearFile() {
    if (blob.current) URL.revokeObjectURL(blob.current);
    blob.current = "";
  }
  function reset() {
    form.current?.reset();
    setReview(undefined);
    setApproval(undefined);
    setError("");
    setNotice("");
    clearFile();
  }
  useEffect(() => {
    const request = new AbortController();
    operation.current = request;
    setBusy(true);
    setSource(undefined);
    const currentForm = form.current;
    if (!uid) {
      setError("Refresh the certificate to load its identity.");
      setBusy(false);
      return;
    }
    post(base + "inspect", { uid }, request.signal)
      .then((r) => r.json())
      .then((data: PKIExportSource) => {
        if (request.signal.aborted) return;
        setSource(data);
        choose(data.public ? "chain" : "pkcs8");
        select(data.exporters[0]?.name ?? "");
      })
      .catch((err) => {
        if (!request.signal.aborted) setError(err.message);
      })
      .finally(() => {
        if (!request.signal.aborted) setBusy(false);
      });
    function cancel() {
      operation.current?.abort();
      currentForm?.reset();
      clearFile();
    }
    window.addEventListener("pagehide", cancel);
    return () => {
      window.removeEventListener("pagehide", cancel);
      cancel();
    };
  }, [base, uid, refresh]);
  useEffect(() => {
    if (review || approval || error || notice) heading.current?.focus();
  }, [review, approval, error, notice]);

  async function submit(event: FormEvent<HTMLFormElement>, enroll = false) {
    event.preventDefault();
    if (busy || !uid) return;
    const fields = new FormData(event.currentTarget);
    const request = new AbortController();
    operation.current = request;
    const signal = request.signal;
    setBusy(true);
    setError("");
    setNotice("");
    clearFile();
    try {
      if (enroll) {
        const registration: PKIExportReview = await (
          await post(base + "enroll", { uid, exporter }, signal)
        ).json();
        const response = await passkey(registration, true, signal);
        const result: PKIExportApproval = await (
          await post(
            base + "register",
            { ticket: registration.ticket, response },
            signal,
          )
        ).json();
        if (!signal.aborted) setApproval(result);
      } else if (!review) {
        const intent: PKIExportIntent = {
          uid,
          format,
          exporter: privateFile ? exporter : undefined,
        };
        const result: PKIExportReview = await (
          await post(base + "review", intent, signal)
        ).json();
        if (!signal.aborted) setReview(result);
      } else {
        const download: PKIExportDownload = { ticket: review.ticket };
        if (privateFile) {
          download.confirm = String(fields.get("confirm"));
          download.password = String(fields.get("password"));
          download.confirmPassword = String(fields.get("repeat"));
          if (
            download.confirm !== target ||
            download.password !== download.confirmPassword
          )
            throw new Error(
              "Check the certificate name and matching passwords. Review again.",
            );
          download.response = await passkey(review, false, signal);
        }
        const response = await post(base + "download", download, signal);
        const filename = response.headers
          .get("Content-Disposition")
          ?.match(/^attachment; filename="([a-z0-9.-]+)"$/)?.[1];
        if (!filename)
          throw new Error(
            "The server did not return a certificate attachment.",
          );
        const data = await response.blob();
        if (signal.aborted) return;
        const link = document.createElement("a");
        const url = URL.createObjectURL(data);
        blob.current = url;
        link.href = url;
        link.download = filename;
        link.click();
        window.setTimeout(() => {
          if (blob.current === url) clearFile();
        }, 1000);
        setNotice(
          "Download requested. Check your browser for " + filename + ".",
        );
        setReview(undefined);
      }
    } catch (err) {
      if (!signal.aborted) {
        clearFile();
        setReview(undefined);
        setError(
          err instanceof DOMException
            ? "Passkey verification did not finish. Review again."
            : err instanceof Error
              ? err.message
              : "Export failed. Review again.",
        );
      }
    } finally {
      form.current?.reset();
      if (!signal.aborted) setBusy(false);
    }
  }

  const allowed = (f: Format) =>
    sensitive(f)
      ? !!user && verifiedBrowser
      : !!info?.public && (f !== "ca" || !!info.ca.length);
  const canDownload = allowed(format) && (!privateFile || !!user?.approved);
  return (
    <Drawer
      title={
        approval
          ? "Approve a passkey"
          : review
            ? privateFile
              ? "Protect private material"
              : "Review export"
            : "Export certificate"
      }
      onClose={close}
      footer={
        <>
          <button
            onClick={review || approval ? reset : close}
            disabled={busy && !!(review || approval)}
          >
            {review || approval ? "Back" : "Close"}
          </button>
          {!review && (
            <button
              disabled={busy}
              onClick={() => {
                reset();
                reload((n) => n + 1);
              }}
            >
              Refresh
            </button>
          )}
          {!approval && info && (
            <button
              className="primary"
              type="submit"
              form="certificate-export"
              disabled={busy || !canDownload}
            >
              {busy
                ? "Working…"
                : !review
                  ? "Review export"
                  : privateFile
                    ? "Verify and download"
                    : "Download"}
            </button>
          )}
        </>
      }
    >
      <form
        id="certificate-export"
        method="post"
        action={base + "download"}
        ref={form}
        autoComplete="off"
        onSubmit={(event) =>
          submit(
            event,
            (event.nativeEvent as SubmitEvent).submitter?.id ===
              "enroll-export-key",
          )
        }
      >
        <h3 ref={heading} tabIndex={-1}>
          {target}
        </h3>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {notice && <p role="status">{notice}</p>}
        {busy && !info && (
          <p role="status">
            Checking access and the current issued certificate…
          </p>
        )}
        {approval ? (
          <>
            <p>
              Ask a separate policy administrator to verify your identity and
              compare this SHA-256 fingerprint with you over an independent
              channel. The new passkey cannot authorize downloads until they
              approve it for <strong>{exporter}</strong>.
            </p>
            <code>{approval.fingerprint}</code>
            <label className="field">
              Public credential for the policy administrator
              <textarea
                readOnly
                rows={7}
                value={approval.credential}
                onFocus={(e) => e.currentTarget.select()}
              />
            </label>
            <p>After approval reaches the server, select Refresh.</p>
          </>
        ) : (
          info && (
            <>
              <Pair name="TLS Secret">{info.secret}</Pair>
              <Pair name="Issued revision">{info.revision}</Pair>
              <Pair name="Valid from">
                {new Date(info.notBefore).toLocaleString()}
              </Pair>
              <Pair name="Valid until">
                {new Date(info.notAfter).toLocaleString()}
              </Pair>
              <h3>Issued leaf</h3>
              <code>{info.chain[0]}</code>
              {(format === "chain" || format === "pfx") && (
                <>
                  <h3>Supplied chain certificates</h3>
                  {info.chain.length === 1 ? (
                    <p>
                      None supplied. This file includes only the leaf
                      certificate{privateFile ? " and its key" : ""}.
                    </p>
                  ) : (
                    info.chain.slice(1).map((c) => (
                      <p key={c}>
                        <code>{c}</code>
                      </p>
                    ))
                  )}
                </>
              )}
              {format === "ca" && (
                <>
                  <h3>CA certificates from ca.crt</h3>
                  {info.ca.map((c) => (
                    <p key={c}>
                      <code>{c}</code>
                    </p>
                  ))}
                  <p>
                    Verify these fingerprints independently before trusting the
                    certificates.
                  </p>
                </>
              )}
              {review ? (
                <>
                  <Pair name="Format">{formats[format][0]}</Pair>
                  <p>
                    This one-use review expires at{" "}
                    {new Date(review.expires * 1000).toLocaleTimeString()}.
                  </p>
                  {privateFile ? (
                    <>
                      <p className="export-warning">
                        This file contains the private key. Keep the file and
                        its password separate. Verify with the approved passkey
                        for <strong>{exporter}</strong> to release it.
                      </p>
                      <label className="field">
                        Type {target} to confirm
                        <input
                          name="confirm"
                          spellCheck={false}
                          required
                          readOnly={busy}
                        />
                      </label>
                      <label className="field">
                        File password
                        <input
                          name="password"
                          type="password"
                          autoComplete="new-password"
                          required
                          minLength={16}
                          maxLength={128}
                          readOnly={busy}
                        />
                        <small>
                          Use 16–128 printable ASCII characters, including upper
                          and lower case, a number, a symbol and at least eight
                          distinct characters. Avoid spaces at either end.
                        </small>
                      </label>
                      <label className="field">
                        Confirm file password
                        <input
                          name="repeat"
                          type="password"
                          autoComplete="new-password"
                          required
                          minLength={16}
                          maxLength={128}
                          readOnly={busy}
                        />
                      </label>
                    </>
                  ) : (
                    <p>This download contains public material only.</p>
                  )}
                </>
              ) : (
                <>
                  <fieldset disabled={busy}>
                    <legend>File format</legend>
                    {(Object.keys(formats) as Format[]).map((f) => (
                      <label key={f} className="export-option">
                        <input
                          type="radio"
                          name="format"
                          checked={format === f}
                          disabled={!allowed(f)}
                          onChange={() => {
                            choose(f);
                            setError("");
                            setNotice("");
                          }}
                        />
                        <span>
                          {formats[f][0]}
                          <small>
                            {f === "ca" && !info.ca.length
                              ? "Unavailable. This Secret has no CA certificates."
                              : formats[f][1]}
                          </small>
                        </span>
                      </label>
                    ))}
                  </fieldset>
                  {!info.public && (
                    <p>Public downloads require a separate grant.</p>
                  )}
                  {info.privateNotice && <p>{info.privateNotice}</p>}
                  {!!info.exporters.length &&
                    (!verifiedBrowser ? (
                      <p>
                        Use an HTTPS browser with WebAuthn JSON support for
                        private exports.
                      </p>
                    ) : (
                      <>
                        <label className="field">
                          Private exporter
                          <select
                            value={exporter}
                            onChange={(e) => select(e.target.value)}
                            disabled={busy}
                          >
                            {info.exporters.map((u) => (
                              <option key={u.name} value={u.name}>
                                {u.name} ·{" "}
                                {u.approved
                                  ? "Approved"
                                  : "Enrollment required"}
                              </option>
                            ))}
                          </select>
                        </label>
                        {!user?.approved && (
                          <p>
                            Register a passkey and have a separate policy
                            administrator approve its public credential before
                            exporting a private key.
                          </p>
                        )}
                        <button
                          type="submit"
                          id="enroll-export-key"
                          disabled={busy}
                        >
                          {user?.approved
                            ? "Register a replacement passkey"
                            : "Register passkey"}
                        </button>
                      </>
                    ))}
                  <p>
                    Activity records the actor, certificate, format and transfer
                    outcome. Your browser controls the final save.
                  </p>
                </>
              )}
            </>
          )
        )}
      </form>
    </Drawer>
  );
}
