import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Drawer, Pair } from "./components";
import { namespaced } from "./model";
import { useData } from "./use-data";
import type {
  PackagePlan,
  PKIPlatform,
  PKIPlatformIntent,
  PKIPlatformDraft,
  PKIRecord,
  PKIReport,
} from "./api/generated";
import "./certificate-platform.css";

type Props = { namespace: string; revision: number; writable: boolean };
type Kind = PKIPlatformIntent["kind"];
const endpoint = "/api/v1/pki/installation";

function download(name: string, manifest: string) {
  const link = document.createElement("a");
  const url = URL.createObjectURL(
    new Blob([manifest], { type: "application/yaml" }),
  );
  link.href = url;
  link.download = name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function Draft({
  kind,
  namespace,
  close,
}: {
  kind: Kind;
  namespace: string;
  close: () => void;
}) {
  const trust = kind === "Bundle";
  const [review, setReview] = useState<{
    draft: PKIPlatformDraft;
    filename: string;
  }>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const read = (k: string) => String(data.get(k) || "").trim();
    const body: PKIPlatformIntent = {
      kind,
      namespace: read("namespace"),
      name: read("name"),
      ...(trust
        ? {
            trustNamespace: read("trustNamespace"),
            configMap: read("configMap"),
          }
        : { days: Number(read("days")) }),
    };
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setReview(undefined);
    setError("");
    try {
      const response = await fetch(endpoint + "/review", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(body),
        cache: "no-store",
        redirect: "error",
        signal: controller.signal,
      });
      if (response.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      const result = await response.json();
      if (!response.ok)
        throw new Error(result.message || "Check access and retry.");
      setReview({ draft: result, filename: body.name + ".yaml" });
    } catch (e) {
      if (!controller.signal.aborted)
        setError(e instanceof Error ? e.message : "Review failed. Try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title={trust ? "Distribute public trust" : "Set an expiry alert"}
      onClose={close}
      footer={
        <>
          <button onClick={close}>Close</button>
          {review ? (
            <button
              className="primary"
              onClick={() => download(review.filename, review.draft.manifest)}
            >
              Download Git draft
            </button>
          ) : (
            <button className="primary" disabled={busy} form="platform-draft">
              {busy ? "Checking…" : "Review manifest"}
            </button>
          )}
        </>
      }
    >
      <div className="certificate-platform-draft">
        <p>
          {trust
            ? "trust-manager reads public CA certificates from ca.crt and writes a ConfigMap of the same name as the Bundle in one namespace."
            : "Prometheus evaluates expiry for one certificate namespace. Your existing Alertmanager handles delivery."}
        </p>
        <form
          id="platform-draft"
          onSubmit={submit}
          onChange={() => {
            setReview(undefined);
            setError("");
          }}
        >
          <fieldset disabled={busy}>
            {trust && (
              <>
                <label>
                  Configured trust-manager trust namespace
                  <input name="trustNamespace" required />
                </label>
                <label>
                  Public source ConfigMap
                  <input name="configMap" required />
                </label>
              </>
            )}
            <label>
              {trust
                ? "Destination namespace"
                : "Certificate and rule namespace"}
              <input name="namespace" defaultValue={namespace} required />
            </label>
            <label>
              {trust
                ? "New Bundle and destination ConfigMap name"
                : "New PrometheusRule name"}
              <input
                name="name"
                required
                maxLength={63}
                defaultValue={trust ? "" : "certificate-expiry"}
              />
            </label>
            {!trust && (
              <label>
                Warn before expiry (days)
                <input
                  name="days"
                  required
                  type="number"
                  min={1}
                  max={90}
                  defaultValue={14}
                />
              </label>
            )}
          </fieldset>
        </form>
        {error && <p role="alert">{error}</p>}
        {review && (
          <>
            <p role="status">
              Draft ready. Review the checks and YAML before downloading.
            </p>
            <ul>
              {review.draft.checks.map((text, i) => (
                <li key={i}>{text}</li>
              ))}
            </ul>
            <pre>{review.draft.manifest}</pre>
          </>
        )}
        <p>
          Nothing is applied here. Validate admission and review the diff in the
          owning repository before merging. Return to check reconciliation.
        </p>
      </div>
    </Drawer>
  );
}

function Evidence({ rows }: { rows: PKIRecord[] }) {
  return (
    <>
      {rows.map((row, i) => (
        <Pair key={i} name={row.name}>
          {row.state}
          {row.detail && <small>{row.detail}</small>}
        </Pair>
      ))}
    </>
  );
}

function Lifecycle({
  installation,
  plan,
  writable,
}: {
  plan: PackagePlan;
  installation: PKIPlatform;
  writable: boolean;
}) {
  const crds = installation.checks.filter((r) => r.kind === "CRD");
  const clear =
    crds.length === 6 &&
    crds.every((r) => r.state === "missing") &&
    [
      "HelmRelease",
      "ValidatingWebhookConfiguration",
      "MutatingWebhookConfiguration",
    ].every((name) =>
      installation.checks.some(
        (r) => r.name === name && r.state === "available",
      ),
    ) &&
    !installation.resources.some(
      (r) => r.kind === "HelmRelease" || r.kind.includes("Webhook"),
    );

  return (
    <>
      <Pair name="Catalog version">{plan.version}</Pair>
      <Pair name="Lifecycle owner">
        {plan.owner} · {plan.state.replaceAll("-", " ")}
      </Pair>
      {plan.revision && <Pair name="Reported revision">{plan.revision}</Pair>}
      <p>{plan.summary}</p>
      <details>
        <summary>Compatibility, permissions and recovery</summary>
        <Pair name="Catalog digest">{plan.digest}</Pair>
        {plan.checks.map((c) => (
          <Pair key={c.resource} name={c.resource}>
            {c.state}
          </Pair>
        ))}
        <ul>
          {[...(plan.effects || []), ...(plan.recovery || [])].map((s, i) => (
            <li key={i}>{s}</li>
          ))}
        </ul>
      </details>
      {plan.state === "review" && !clear && (
        <p role="alert">
          Resolve existing resources or incomplete CRD, release and webhook
          checks before preparing a new installation.
        </p>
      )}
      {clear && plan.state === "review" && plan.manifest && (
        <details>
          <summary>Review pinned Flux installation</summary>
          <p>
            Confirm the active repository path, install namespace, RBAC and CRD
            retention. Validate the diff before merging. Flux applies the
            change.
          </p>
          <pre>{plan.manifest}</pre>
          {writable && (
            <button
              onClick={() => download("cert-manager.yaml", plan.manifest!)}
            >
              Download installation manifest
            </button>
          )}
        </details>
      )}
      {plan.installation ? (
        <p>Open Marketplace → cert-manager to review setup or check installation progress.</p>
      ) : plan.standaloneAvailable === false && (
        <p>
          Standalone installation and recovery require the separately authorized
          operator workflow. This browser cannot launch a Helm job.
        </p>
      )}
    </>
  );
}

// Limit suggestions to a later stable patch within the same minor.
function patchUpgrade(current: string, target: string) {
  const stable = /^v?(\d+)\.(\d+)\.(\d+)$/;
  const old = stable.exec(current),
    next = stable.exec(target);
  return (
    old &&
    next &&
    old[1] === next[1] &&
    old[2] === next[2] &&
    Number(next[3]) > Number(old[3])
  );
}

function Installation({ namespace, revision, writable }: Props) {
  const [tick, refresh] = useState(0);
  const [draft, open] = useState<Kind>();
  const result = useData<PKIPlatform>(endpoint, revision + tick);
  const data = result.data;
  const plan = useData<PackagePlan>(
    data ? "/api/v1/catalog/cert-manager/plan" : "",
    revision + tick,
  );
  const diagnostics = useData<PKIReport>(
    data ? "/api/v1/pki/diagnostics" : "",
    revision + tick,
  );
  const releases =
    data?.resources.filter((r) => r.kind === "HelmRelease") || [];
  const supports = (kind: Kind) =>
    data?.checks.some(
      (c) => c.name === kind && ["available", "partial"].includes(c.state),
    );
  return (
    <>
      <div className="certificate-platform-links">
        <button disabled={result.busy} onClick={() => refresh((v) => v + 1)}>
          Refresh checks
        </button>
        <a href={"#/marketplace" + namespaced(namespace)}>Marketplace</a>
      </div>
      {result.error && <p role="alert">{result.error}</p>}
      {result.busy && <p role="status">Checking cluster-wide installation…</p>}
      {data && !result.busy && (
        <>
          <p>
            These checks span the cluster. Controller workloads use{" "}
            <strong>{data.namespace}</strong>.
          </p>
          <div className="certificate-platform-links">
            <a href={"#/workloads" + namespaced(data.namespace)}>
              Controller workloads
            </a>
            <a href={"#/gitops" + namespaced(namespace)}>GitOps delivery</a>
            <a href={"#/helmreleases" + namespaced(data.namespace)}>
              Helm releases in {data.namespace}
            </a>
          </div>
          {diagnostics.error && (
            <p role="alert">
              Controller workloads unavailable. Check namespace access.
            </p>
          )}
          {diagnostics.data?.items
            .filter(
              (v) => v.kind === "Deployment" && v.namespace === data.namespace,
            )
            .map((v) => (
              <Pair key={v.uid || v.name} name={v.name}>
                {v.state} · {v.detail}{" "}
                <a
                  href={
                    "#/rollouts?" +
                    new URLSearchParams({
                      namespace: v.namespace,
                      scope: v.namespace,
                      kind: "Deployment",
                      workload: v.name,
                    })
                  }
                >
                  Inspect rollout
                </a>
              </Pair>
            ))}
          {plan.busy && <p role="status">Checking the Marketplace release…</p>}
          {plan.error && (
            <p role="alert">
              Marketplace checks unavailable. Verify catalog access and refresh
              before installation.
            </p>
          )}
          {!plan.busy && plan.data && (
            <Lifecycle
              installation={data}
              plan={plan.data}
              writable={writable}
            />
          )}
          <details>
            <summary>CRDs and admission</summary>
            <Evidence
              rows={data.checks.filter(
                (r) => r.kind === "CRD" || r.name.includes("Webhook"),
              )}
            />
            <Evidence
              rows={data.resources.filter((r) => r.kind.includes("Webhook"))}
            />
            <p>
              Webhook counts cover cert-manager hooks pointing to this
              controller namespace. CA data alone cannot establish connectivity.
              Verify admission with a reviewed test issuance.
            </p>
          </details>
          <details>
            <summary>Upgrade, recover or plan removal</summary>
            <Evidence
              rows={data.checks.filter((r) => r.name === "HelmRelease")}
            />
            <p>
              Confirm ownership before acting. Matches use release and chart
              names. A custom chart reference may be missing.
            </p>
            {releases.map((r) => (
              <Pair key={r.uid} name={r.namespace + "/" + r.name}>
                {r.detail}{" "}
                <a
                  href={
                    "#/gitops?" +
                    new URLSearchParams({
                      namespace: r.namespace,
                      scope: r.namespace,
                      kind: r.kind,
                      name: r.name,
                      uid: r.uid || "",
                    })
                  }
                >
                  Review delivery and history
                </a>{" "}
                ·{" "}
                <a href={"#/helmreleases" + namespaced(r.namespace)}>
                  Open Helm releases
                </a>
              </Pair>
            ))}
            {data.sources?.map((source) => {
              const release = releases.find((r) => r.uid === source.uid);
              if (!release) return null;
              const target = plan.data?.version || "";
              return (
                <div key={source.uid}>
                  <p>
                    <a
                      href={source.url}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      Open Git directory for {release.namespace}/{release.name}
                    </a>{" "}
                    · Applied revision {source.revision}
                  </p>
                  {patchUpgrade(source.chartVersion, target) && (
                    <details>
                      <summary>
                        Compare catalog patch for {release.name}
                      </summary>
                      <p>
                        Proposed change to spec.chart.spec.version at release
                        revision {release.resourceVersion}. Confirm the chart
                        publisher, source file, pinned images and migration
                        requirements. Recheck Git and live revisions before
                        merging.
                      </p>
                      <pre>
                        {[
                          "- version: " + source.chartVersion,
                          "+ version: " + target,
                        ].join("\n")}
                      </pre>
                    </details>
                  )}
                </div>
              );
            })}
            <ol>
              <li>
                Compare the installed version with the proposed chart,
                Kubernetes support and migration notes. Back up CRDs, issuer
                configuration and Secrets securely. Test restore in isolation.
              </li>
              <li>
                Keep the current owner. For Flux, review the pinned chart, image
                digests, RBAC, webhook settings and retained values in Git. Use
                Helm release actions only where the owner allows them.
              </li>
              <li>
                Follow delivery and inspect rollouts. Review a restart there if
                available. On failure, check storage compatibility before
                reverting the source. Verify admission and a test leaf.
              </li>
            </ol>
            <p>
              Before removal, inventory every issuer, certificate, consumer,
              trust bundle and Secret owner reference. Keep CRDs and Secrets.
              Stop if coverage or recovery is uncertain. Destructive teardown is
              unavailable here.
            </p>
          </details>
          <details>
            <summary>Trust, approval policy and expiry alerts</summary>
            <Evidence
              rows={data.checks.filter((r) =>
                [
                  "Bundle",
                  "CertificateRequestPolicy",
                  "PrometheusRule",
                  "Alertmanager",
                ].includes(r.name),
              )}
            />
            <Evidence
              rows={data.resources.filter((r) => r.kind === "Bundle")}
            />
            <p>
              Counts cover up to 100 objects per API. Partial results need
              further review. Verify the extension controllers and delivery
              separately. Manage approver policy and signer bindings in their
              source.
            </p>
            {writable ? (
              <div className="certificate-platform-links">
                <button
                  disabled={!supports("Bundle")}
                  onClick={() => open("Bundle")}
                >
                  Prepare trust bundle
                </button>
                <button
                  disabled={!supports("PrometheusRule")}
                  onClick={() => open("PrometheusRule")}
                >
                  Prepare expiry alert
                </button>
              </div>
            ) : (
              <p>Draft preparation requires writable platform access.</p>
            )}
            <p>
              Drafts require a readable Bundle or PrometheusRule API. Install
              missing extensions through their owner.
            </p>
          </details>
          {draft && writable && (
            <Draft
              kind={draft}
              namespace={namespace}
              close={() => open(undefined)}
            />
          )}
        </>
      )}
    </>
  );
}

export function CertificatePlatform(props: Props) {
  const [expanded, show] = useState(false);
  return (
    <section
      className="panel certificate-platform"
      aria-label="Certificate platform"
    >
      <details onToggle={(e) => show(e.currentTarget.open)}>
        <summary>Installation and optional controllers</summary>
        {expanded && <Installation key={props.namespace} {...props} />}
      </details>
    </section>
  );
}
