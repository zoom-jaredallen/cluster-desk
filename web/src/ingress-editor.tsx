import { requestJSON } from "./json-request";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { NamespaceField } from "./access";
import type {
  IngressCreate,
  IngressOptions,
  IngressReview,
  IngressSummary,
  IngressWithdraw,
} from "./api/generated";
import { Drawer, Pair } from "./components";
import { validNamespace } from "./model";
import { useData } from "./use-data";

type TLSMode = "http" | "certificate" | "secret";

export function IngressEditor({
  namespace,
  initial,
  application,
  backend,
  service: initialService,
  certificate: initialCertificate,
  policyNotice,
  close,
  done,
}: {
  namespace: string;
  initial?: IngressSummary;
  backend?: { uid: string; port: number; publishing?: { deploymentName: string; deploymentUID: string; serviceVersion: string } };
  application?: { host: string; uid: string; port: number };
  service: string;
  certificate: string;
  policyNotice?: ReactNode;
  close: () => void;
  done: (row: IngressSummary) => void;
}) {
  const [ns, setNS] = useState(namespace);
  const [name, setName] = useState(
    initial?.name ||
      (backend
        ? initialService.slice(0, 59).replace(/-+$/, "") + "-web"
        : application
          ? initialService + "-web"
          : ""),
  );
  const [selectedClass, selectClass] = useState<string>();
  const [host, setHost] = useState(application?.host ?? "");
  const [path, setPath] = useState("/");
  const [pathType, setPathType] = useState<IngressCreate["pathType"]>("Prefix");
  const [service, selectService] = useState(initialService);
  const [selectedPort, selectPort] = useState<number | undefined>(
    application?.port ?? backend?.port,
  );
  const [tls, setTLS] = useState<TLSMode>(
    initialCertificate || application || backend ? "certificate" : "http",
  );
  const [certificate, setCertificate] = useState(initialCertificate);
  const [secret, setSecret] = useState("");
  const [revision, refresh] = useState(0);
  const [review, setReview] = useState<{
    body: IngressCreate | IngressWithdraw;
    result: IngressReview;
  }>();
  const [typed, confirm] = useState("");
  const [error, fail] = useState("");
  const [busy, wait] = useState(false);
  const form = useId();
  const confirmation = useRef<HTMLInputElement>(null);
  const withdrawal = !!initial;
  const action = withdrawal ? "withdrawal" : "creation";
  const root = "/api/v1/namespaces/" + encodeURIComponent(ns);
  const options = useData<IngressOptions>(
    !withdrawal && validNamespace(ns) ? root + "/ingress-options" : "",
    revision,
  );
  const classes = (options.data?.classes ?? []).filter(
    (c) => !application || c.controller === "traefik.io/ingress-controller",
  );
  const services = options.data?.services ?? [];
  const defaults = classes.filter((c) => c.default);
  const className =
    selectedClass ??
    (defaults.length === 1
      ? defaults[0].name
      : classes.length === 1
        ? classes[0].name
        : "");
  const ports = services.find((s) => s.name === service)?.ports ?? [];
  const port = selectedPort ?? (ports.length === 1 ? ports[0].port : 0);
  const certificateEnabled = options.data?.certificateEnabled !== false;
  const valid =
    withdrawal ||
    (validNamespace(ns) &&
      !!name &&
      !!host &&
      !!path &&
      classes.some((c) => c.name === className) &&
      ports.some((p) => p.port === port) &&
      (tls === "http" ||
        (tls === "certificate" && certificateEnabled && !!certificate) ||
        (tls === "secret" && !!secret)));
  const canSubmit = !busy && (review ? typed === name && !error : valid);

  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);

  async function submit() {
    if (!canSubmit) return;
    wait(true);
    fail("");
    try {
      const body: IngressCreate | IngressWithdraw = review
        ? {
            ...review.body,
            confirmName: typed,
            token: review.result.token,
            expires: review.result.expires,
          }
        : initial
          ? { name, uid: initial.uid, version: initial.version }
          : {
              name,
              className,
              releaseUID: application?.uid,
              serviceUID: backend?.uid,
              ...backend?.publishing,
              host,
              path,
              pathType,
              service,
              port,
              certificate: tls === "certificate" ? certificate : undefined,
              secret: tls === "secret" ? secret : undefined,
            };
      const result = await requestJSON<IngressReview>(
        root + "/ingresses" + (withdrawal ? "/" + encodeURIComponent(name) : ""),
        {
          method: withdrawal ? "DELETE" : "POST",
          body,
          failure: (_, message) => Error(message || "Ingress request failed. Try again."),
        },
      );
      if (review) {
        if (!result.applied)
          throw Error(
            "Could not confirm the Ingress change. Refresh to check its status.",
          );
        done(result.ingress);
      } else setReview({ body, result });
    } catch (problem) {
      fail(
        problem instanceof Error ? problem.message : "Ingress request failed.",
      );
    } finally {
      wait(false);
    }
  }

  return (
    <Drawer
      title={
        review
          ? "Review " + action
          : withdrawal
            ? "Withdraw ingress"
            : "Create ingress"
      }
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => {
              if (review) {
                setReview(undefined);
                confirm("");
                fail("");
              } else close();
            }}
          >
            {review ? "Back" : "Cancel"}
          </button>
          <button
            className="primary"
            type="submit"
            form={form}
            disabled={!canSubmit}
          >
            {busy
              ? "Submitting…"
              : review
                ? withdrawal
                  ? "Withdraw ingress"
                  : "Create ingress"
                : "Review " + action}
          </button>
        </>
      }
    >
      <form
        id={form}
        className="ingress-form"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        {policyNotice}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {review ? (
          <>
            <strong>
              {ns} / {name}
            </strong>
            <Pair name="Ingress class">
              {review.result.ingress.className || "Unspecified"}
            </Pair>
            {review.result.ingress.rules.map((rule, i) => (
              <Pair key={i} name={rule.host || "Any host"}>
                {rule.path && rule.path + " · "}
                {rule.pathType && rule.pathType + " · "}
                {rule.service && "Service " + rule.service}
                {rule.portName || rule.port
                  ? " · " + (rule.portName || rule.port)
                  : ""}
                {rule.resource}
              </Pair>
            ))}
            {review.result.ingress.tls.map((entry, i) => (
              <Pair key={i} name="TLS Secret">
                {entry.secret || "Controller default certificate"}
              </Pair>
            ))}
            <ul className="ingress-review-warnings">
              {review.result.warnings.map((warning) => (
                <li key={warning}>{warning}</li>
              ))}
            </ul>
            <small>
              Kubernetes dry run passed. Review expires at{" "}
              {new Date(review.result.expires * 1000).toLocaleTimeString()}.
            </small>
            <label className="field">
              Confirm Ingress name
              <input
                ref={confirmation}
                value={typed}
                onChange={(e) => confirm(e.target.value)}
                autoComplete="off"
                spellCheck={false}
                disabled={busy}
              />
            </label>
          </>
        ) : initial ? (
          <p>
            Withdraw{" "}
            <strong>
              {ns}/{initial.name}
            </strong>{" "}
            and stop routing traffic through this Ingress.
          </p>
        ) : (
          <>
            {application || backend ? (
              <>
                <Pair name="Route">
                  {ns}/{name}
                </Pair>
                {application ? (
                  <Pair name="Hostname">{host}</Pair>
                ) : (
                  <label className="field">
                    Hostname
                    <input
                      value={host}
                      placeholder="app.example.test"
                      required
                      maxLength={253}
                      spellCheck={false}
                      onChange={(e) => setHost(e.target.value)}
                      disabled={busy}
                    />
                  </label>
                )}
                {backend?.publishing && (
                  <>
                    <label className="field">
                      Ingress name
                      <input required value={name} onChange={e => setName(e.target.value)} disabled={busy} />
                    </label>
                    <label className="field">
                      Path
                      <input required maxLength={512} value={path} onChange={e => setPath(e.target.value)} disabled={busy} />
                    </label>
                    <label className="field">
                      Path type
                      <select value={pathType} onChange={e => setPathType(e.target.value === "Exact" ? "Exact" : "Prefix")} disabled={busy}>
                        <option value="Prefix">Prefix</option>
                        <option value="Exact">Exact</option>
                      </select>
                    </label>
                  </>
                )}
                <Pair name="Web Service">
                  {service}:{port}
                </Pair>
              </>
            ) : (
              <>
                {" "}
                <NamespaceField
                  value={ns}
                  disabled={busy}
                  onChange={(value) => {
                    setNS(value);
                    selectService("");
                    selectPort(undefined);
                    setCertificate("");
                    setSecret("");
                  }}
                />
                <label className="field">
                  Ingress name
                  <input
                    value={name}
                    required
                    maxLength={253}
                    onChange={(e) => setName(e.target.value)}
                    disabled={busy}
                  />
                </label>
              </>
            )}
            {options.busy && !options.data && (
              <p role="status">Loading Ingress classes and Services…</p>
            )}
            {options.error && (
              <p role="alert">Could not load Ingress options.</p>
            )}
            {options.data?.warnings.map((warning) => (
              <p role="status" key={warning}>
                {warning}
              </p>
            ))}
            {(options.error || !!options.data?.warnings.length) && (
              <button
                type="button"
                onClick={() => refresh((n) => n + 1)}
                disabled={busy}
              >
                Refresh options
              </button>
            )}
            <label className="field">
              Ingress class
              <select
                value={className}
                onChange={(e) => selectClass(e.target.value)}
                disabled={busy || !classes.length}
                required
              >
                <option value="">Choose a class</option>
                {classes.map((c) => (
                  <option key={c.name} value={c.name}>
                    {c.name}
                    {c.default ? " (default)" : ""}
                  </option>
                ))}
              </select>
              {options.data &&
                !classes.length &&
                !options.data.warnings.length && (
                  <small>No Ingress classes are available.</small>
                )}
            </label>
            {!application && !backend && (
              <>
                {" "}
                <label className="field">
                  Hostname
                  <input
                    value={host}
                    placeholder="app.example.test"
                    required
                    maxLength={253}
                    spellCheck={false}
                    onChange={(e) => setHost(e.target.value)}
                    disabled={busy}
                  />
                </label>
                <label className="field">
                  Path
                  <input
                    value={path}
                    required
                    maxLength={512}
                    onChange={(e) => setPath(e.target.value)}
                    disabled={busy}
                  />
                </label>
                <label className="field">
                  Path type
                  <select
                    value={pathType}
                    onChange={(e) =>
                      setPathType(
                        e.target.value === "Exact" ? "Exact" : "Prefix",
                      )
                    }
                    disabled={busy}
                  >
                    <option value="Prefix">Prefix</option>
                    <option value="Exact">Exact</option>
                  </select>
                </label>
                <label className="field">
                  Service
                  <select
                    value={service}
                    onChange={(e) => {
                      selectService(e.target.value);
                      selectPort(undefined);
                    }}
                    disabled={busy || !services.length}
                    required
                  >
                    <option value="">Choose a Service</option>
                    {services.map((entry) => (
                      <option key={entry.name}>{entry.name}</option>
                    ))}
                  </select>
                  {options.data &&
                    !services.length &&
                    !options.data.warnings.length && (
                      <small>No eligible TCP Services in this namespace.</small>
                    )}
                  {options.data && service && !ports.length && (
                    <small>
                      The selected Service has no eligible TCP ports.
                    </small>
                  )}
                </label>
                <label className="field">
                  Service port
                  <select
                    value={port || ""}
                    onChange={(e) => selectPort(Number(e.target.value))}
                    disabled={busy || !ports.length}
                    required
                  >
                    <option value="">Choose a TCP port</option>
                    {ports.map((p) => (
                      <option key={p.port} value={p.port}>
                        {p.port} TCP{p.name ? " · " + p.name : ""}
                      </option>
                    ))}
                  </select>
                </label>
              </>
            )}
            {(application || backend) &&
              options.data &&
              !ports.some((p) => p.port === port) && (
                <p role="alert">
                  This application has no eligible web Service.
                </p>
              )}
            <label className="field">
              TLS
              <select
                value={tls}
                onChange={(e) => {
                  const value = e.target.value;
                  setTLS(
                    value === "certificate" || value === "secret"
                      ? value
                      : "http",
                  );
                }}
                disabled={busy}
              >
                <option value="http">HTTP without TLS</option>
                <option value="certificate" disabled={!certificateEnabled}>
                  Ready cert-manager Certificate
                </option>
                <option value="secret">Existing TLS Secret</option>
              </select>
            </label>
            {(application || backend) && tls === "http" && (
              <p role="alert">
                HTTP sends credentials in clear text. Use TLS for sign-in pages.
              </p>
            )}
            {tls === "certificate" &&
              (certificateEnabled ? (
                <label className="field">
                  Certificate name
                  <input
                    value={certificate}
                    required
                    maxLength={253}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => setCertificate(e.target.value)}
                    disabled={busy}
                  />
                  <small>
                    Choose a ready Certificate in this namespace that covers the
                    hostname.
                  </small>
                </label>
              ) : (
                <p role="status">
                  Certificate management is disabled. Choose another TLS option.
                </p>
              ))}
            {tls === "secret" && (
              <label className="field">
                TLS Secret name
                <input
                  value={secret}
                  required
                  maxLength={253}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) => setSecret(e.target.value)}
                  disabled={busy}
                />
              </label>
            )}
          </>
        )}
      </form>
    </Drawer>
  );
}
