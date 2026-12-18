import { applicationName } from "./brand";
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Download } from "lucide-react";
import type {
  Error as ApiError,
  ExtensionInfo,
  ExtensionInventory,
  ExtensionPermission,
  ExtensionPlan,
  ExtensionRequest,
  ApplicationDependency,
} from "./api/generated";
import { Drawer, NameList, Pair, Status } from "./components";
import { trustsViewer, canReviewOffer, newer } from "./viewer-versions";
import { Lifecycle } from "./marketplace";

export type ViewerSelection =
  | { kind: "inspect"; name: string }
  | { kind: "remove"; name: string }
  | { kind: "offer"; name: string; version: string }
  | { kind: "upload" };

const reviewTitle: Record<ExtensionPlan["action"], string> = {
  install: "Install review",
  upgrade: "Upgrade review",
  rollback: "Rollback review",
  replace: "Replacement review",
  remove: "Removal review",
  unchanged: "Viewer unchanged",
};

function ViewerIdentity({ viewer }: { viewer: ExtensionInfo }) {
  return (
    <>
      <Pair name="Viewer">{viewer.name}</Pair>
      <Pair name="Version">{viewer.version || "Legacy"}</Pair>
      <Pair name="Manifest API">{viewer.apiVersion}</Pair>
      <Pair name="Loaded state">
        <Status value={viewer.enabled ? "Enabled" : "Disabled"} />
      </Pair>
      <Pair name="Verification">
        {viewer.verified ? "Verified" : "Unverified"}
      </Pair>
      <Pair name="SHA-256 digest">
        <code>{viewer.digest}</code>
      </Pair>
    </>
  );
}

function Permissions({ permissions }: { permissions: ExtensionPermission[] }) {
  if (!permissions.length) return <p className="hint">None</p>;
  return (
    <ul className="extension-permissions">
      {permissions.map((permission) => (
        <li
          key={
            permission.group +
            "/" +
            permission.version +
            "/" +
            permission.resource
          }
        >
          <div className="extension-permission-label">
            <strong>{permission.kind}</strong>
            <span>
              Namespaced <code>{permission.verb}</code>
            </span>
          </div>
          <code className="extension-api">
            {[permission.group, permission.version, permission.resource]
              .filter(Boolean)
              .join("/")}
          </code>
          <dl>
            {Object.entries(permission.columns).map(([label, field]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>
                  <code>{field}</code>
                </dd>
              </div>
            ))}
          </dl>
        </li>
      ))}
    </ul>
  );
}

function download(contents: string, filename: string) {
  const url = URL.createObjectURL(
    new Blob([contents], {
      type: filename.endsWith(".yaml")
        ? "application/yaml"
        : "application/json",
    }),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

function ComparedViewer({
  label,
  viewer,
}: {
  label: string;
  viewer?: ExtensionInfo;
}) {
  return (
    <section>
      <h4>{label}</h4>
      {viewer ? (
        <>
          <strong className="extension-compared-name">{viewer.name}</strong>
          <p>
            {viewer.version || "Legacy"} ·{" "}
            {viewer.enabled ? "Enabled" : "Disabled"}
          </p>
          <details>
            <summary>Identity and reads</summary>
            <Pair name="Manifest API">{viewer.apiVersion}</Pair>
            <Pair name="Verification">
              {viewer.verified ? "Verified" : "Unverified"}
            </Pair>
            <Pair name="SHA-256 digest">
              <code>{viewer.digest}</code>
            </Pair>
            <Permissions permissions={viewer.permissions} />
          </details>
        </>
      ) : (
        <p className="hint">None</p>
      )}
    </section>
  );
}

const accessText: Record<ApplicationDependency["state"], string> = {
  allowed: "List access verified",
  denied: "List access denied",
  unknown: "Access not verified",
  missing: "API not served",
};

function Dependencies({
  items,
  scope,
}: {
  items: ApplicationDependency[];
  scope?: string;
}) {
  const controllers = new Set(
    items.flatMap((row) =>
      row.controller && row.state === "missing" ? [row.controller] : [],
    ),
  );
  const uncertain = items.some(
    (row) => row.state === "unknown" || row.state === "denied",
  );
  return (
    <section className="app-dependencies" aria-label="Cluster requirements">
      <h3>Cluster requirements</h3>
      <p className="hint">
        Checked {scope ? "in " + scope : "across all namespaces"} with the
        current Kubernetes identity.
      </p>
      {items.map((row) => (
        <div
          className="app-requirement"
          key={`${row.group}/${row.version}/${row.resource}`}
        >
          <div>
            <strong>{row.kind}</strong>
            <small>
              {row.group}/{row.version}
            </small>
          </div>
          <span>{accessText[row.state]}</span>
        </div>
      ))}
      {uncertain && (
        <p>
          Check API discovery and list permissions for the resources above, then
          repeat the review. A denial does not mean the controller is missing.
        </p>
      )}
      {items.some((row) => row.state === "missing" && !row.controller) && (
        <p>
          There is no curated setup for at least one missing API. Verify its
          provider and version with the deployment owner.
        </p>
      )}
      {!uncertain && controllers.size > 0 && (
        <>
          <p>
            Check the existing deployment before adding a controller. Review its
            setup alongside the viewer files below. Repeat this review after
            setup to verify access.
          </p>
          {Array.from(controllers, (id) => (
            <Lifecycle key={id} id={id} dependency />
          ))}
        </>
      )}
    </section>
  );
}

function ReviewReport({
  plan,
  baseline,
  allowDownloads,
}: {
  plan: ExtensionPlan;
  baseline: string;
  allowDownloads: boolean;
}) {
  return (
    <>
      <p className="hint">This review prepares files for GitOps.</p>
      <details className="extension-note">
        <summary>Using standalone Helm?</summary>
        <p>
          Save the current release values and revision. Check the loaded
          revision again before applying the change.
        </p>
        <p>
          {plan.configMap
            ? "Create the reviewed immutable ConfigMap in the " + applicationName() + " namespace. Merge the downloaded values into the current release."
            : "Merge the downloaded values to clear the viewer reference."}{" "}
          Keep the trust key separate. Upgrade with the same chart version, then
          compare the loaded revision with the proposed revision. If they
          differ, inspect the rollout before restoring the previous values.
        </p>
      </details>
      {allowDownloads && !!plan.dependencies?.length && (
        <Dependencies
          key={plan.revision}
          items={plan.dependencies}
          scope={plan.accessNamespace}
        />
      )}
      <div className="extension-comparison">
        <ComparedViewer label="Current viewer" viewer={plan.current} />
        <ComparedViewer label="Proposed viewer" viewer={plan.candidate} />
      </div>
      {plan.accessRisk && (
        <section className="extension-note" aria-label="Permission review">
          <h3>Host access</h3>
          <Pair name="Risk">{plan.accessRisk}</Pair>
          <Pair name="Scope">{plan.accessNamespace || "All namespaces"}</Pair>
          <Pair name="Identity">
            {plan.accessSubject || "Current Kubernetes identity"}
          </Pair>
          <p>
            The host reads full Kubernetes objects. The viewer shows only
            declared fields. This viewer needs no installer or runtime account.
          </p>
          {plan.rbacYaml && (
            <>
              <p>
                Only denied list permissions are included. The binding affects
                the shared host account. Review it separately before merging
                into Git.
              </p>
              <details>
                <summary>Inspect Role and RoleBinding</summary>
                <pre
                  style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}
                >
                  {plan.rbacYaml}
                </pre>
              </details>
              <button
                disabled={!allowDownloads}
                onClick={() => download(plan.rbacYaml!, "viewer-access.yaml")}
              >
                <Download size={15} aria-hidden /> Download RBAC proposal
              </button>
            </>
          )}
          {plan.retireGrant && (
            <p>
              Check for <code>{plan.retireGrant}</code> in{" "}
              {plan.accessNamespace}. Before retiring its binding and Role in
              Git, verify the original digest and ownership. Confirm all
              remaining viewers still have access. Keep shared grants.
            </p>
          )}
        </section>
      )}
      <h3>Added permissions</h3>
      <Permissions permissions={plan.added} />
      <h3>Removed permissions</h3>
      <Permissions permissions={plan.removed} />
      {!!plan.warnings.length && (
        <div className="extension-note">
          <strong>Review warnings</strong>
          <ul>
            {plan.warnings.map((warning, index) => (
              <li key={index}>{warning}</li>
            ))}
          </ul>
        </div>
      )}
      <h3>Retention</h3>
      <p>Underlying Kubernetes resources and their data stay in place.</p>
      {!!plan.retained.length && (
        <div>
          Viewers retained in the new configuration{" "}
          <NameList items={plan.retained} label="retained viewers" />
        </div>
      )}
      <h3>Publish with GitOps</h3>
      <ol className="extension-handoff">
        <li>
          Check the current Git configuration for concurrent changes and verify
          ownership of the viewer configuration.
        </li>
        {plan.configMap ? (
          <li>
            Commit the immutable ConfigMap to the namespace where {applicationName()}
            runs and merge the downloaded Helm values into its release values.
          </li>
        ) : (
          plan.action === "remove" && (
            <li>
              Merge the downloaded Helm values to clear the viewer ConfigMap
              reference.
            </li>
          )
        )}
        <li>
          Manage the signer key separately through{" "}
          <code>moduleTrustConfigMap</code> with <code>public.pem</code>. Keep
          the previous ConfigMap and values for rollback.
        </li>
        <li>
          After reconciliation, return to Loaded viewers and refresh. Compare
          the loaded revision with the proposed revision below.
        </li>
      </ol>
      <p className="hint">
        A viewer package grants no RBAC. Manage Kubernetes read access
        separately.
      </p>
      <Pair name="Proposed revision">
        <code>{plan.revision}</code>
      </Pair>
      <details className="extension-review-metadata">
        <summary>Reviewed configuration</summary>
        <Pair name="Reviewed loaded revision">
          <code>{baseline}</code>
        </Pair>
        <Pair name="Trusted signer fingerprint">
          <code>{plan.signer}</code>
        </Pair>
      </details>
      <div className="extension-downloads">
        {plan.configMap && (
          <button
            className="primary"
            disabled={!allowDownloads}
            onClick={() =>
              download(plan.configMap, "clusterdesk-viewers-configmap.json")
            }
          >
            <Download size={15} aria-hidden /> Download ConfigMap
          </button>
        )}
        {plan.values && (
          <button
            className={plan.configMap ? undefined : "primary"}
            disabled={!allowDownloads}
            onClick={() =>
              download(plan.values, "clusterdesk-viewers-values.json")
            }
          >
            <Download size={15} aria-hidden /> Download values
          </button>
        )}
      </div>
    </>
  );
}

async function readSignedFile(
  file: FormDataEntryValue | null,
  label: string,
  limit: number,
  size: string,
) {
  if (!(file instanceof File) || !file.size)
    throw new Error("Choose a " + label + " file.");
  if (file.size > limit)
    throw new Error("The " + label + " must be " + size + " or smaller.");
  try {
    // Keep a BOM and original line endings so signature verification sees the uploaded bytes.
    return new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(
      await file.arrayBuffer(),
    );
  } catch {
    throw new Error("The " + label + " must contain valid UTF-8 text.");
  }
}

export function ExtensionWorkspace({
  selection,
  inventory,
  inventoryUnavailable,
  inventoryDenied,
  busy,
  refresh,
  select,
  openModule,
  installed,
}: {
  selection: ViewerSelection;
  inventory?: ExtensionInventory;
  inventoryUnavailable: boolean;
  inventoryDenied: boolean;
  busy: boolean;
  refresh: () => void;
  select: (selection?: ViewerSelection) => void;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const formID = useId();
  const [result, setResult] = useState<{
    plan: ExtensionPlan;
    baseline: string;
    expired?: boolean;
  }>();
  const [error, setError] = useState<{ message: string; conflict?: boolean }>();
  const [pending, setPending] = useState(false);
  const active = useRef<AbortController>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const plan = result?.plan;
  const inspection = selection.kind === "inspect";
  const manual = selection.kind === "upload";
  const removal = selection.kind === "remove";
  const viewer =
    "name" in selection
      ? inventory?.items.find((item) => item.name === selection.name)
      : undefined;
  const offer =
    selection.kind === "offer"
      ? inventory?.offers?.find(
          (item) =>
            item.name === selection.name && item.version === selection.version,
        )
      : undefined;
  const eligible =
    !!inventory?.canReview &&
    (!!inventory.signer || !!inventory.policyDigest) &&
    (manual ||
      (removal ? !!viewer : !!offer && canReviewOffer(inventory, offer)));

  const expiredByRefresh =
    !!result &&
    (inventoryDenied ||
      (!!inventory &&
        (!inventory.canReview ||
          inventory.revision !== result.baseline ||
          !trustsViewer(
            inventory,
            result.plan.candidate?.name ?? result.plan.current?.name ?? "",
            result.plan.signer,
          ))));
  const expired = result?.expired || expiredByRefresh;

  useEffect(() => {
    if (expiredByRefresh)
      setResult((review) =>
        review && !review.expired ? { ...review, expired: true } : review,
      );
  }, [expiredByRefresh]);

  useEffect(() => () => active.current?.abort(), []);
  useEffect(() => {
    heading.current?.focus();
  }, [selection.kind, plan]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!inventory || !eligible || busy || active.current || error?.conflict)
      return;
    const form = new FormData(event.currentTarget);
    const controller = new AbortController();
    active.current = controller;
    setPending(true);
    setError(undefined);
    try {
      const revision = inventory.revision;
      const draft: ExtensionRequest =
        removal && viewer
          ? { action: "remove", revision, name: viewer.name }
          : {
              action: "review",
              revision,
              manifest:
                offer?.manifest ??
                (await readSignedFile(
                  form.get("manifest"),
                  "signed manifest",
                  64 * 1024,
                  "64 KiB",
                )),
              signature:
                offer?.signature ??
                (await readSignedFile(
                  form.get("signature"),
                  "detached signature",
                  256,
                  "256 bytes",
                )),
            };
      const scope = String(form.get("accessNamespace") ?? "").trim();
      if (scope) draft.accessNamespace = scope;
      if (controller.signal.aborted) return;
      const response = await fetch("/api/v1/extensions/review", {
        method: "POST",
        credentials: "same-origin",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(draft),
        signal: controller.signal,
      });
      if (!response.ok) {
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        const detail: Partial<ApiError> = await response
          .json()
          .catch(() => ({}));
        if (!controller.signal.aborted)
          setError({
            message:
              detail?.message ||
              "Viewer review failed. Check the package and try again.",
            conflict: response.status === 409,
          });
        return;
      }
      const report: ExtensionPlan = await response.json();
      if (!controller.signal.aborted)
        setResult({ plan: report, baseline: revision });
    } catch (cause) {
      if (!controller.signal.aborted)
        setError({
          message:
            cause instanceof Error
              ? cause.message
              : "Viewer review failed. Try again.",
        });
    } finally {
      active.current = null;
      if (!controller.signal.aborted) setPending(false);
    }
  }

  const canRemove = !!inventory?.canReview && !!viewer;
  const versions =
    viewer?.verified && viewer.version && inventory
      ? (inventory.offers?.filter(
          (item) =>
            item.name === viewer.name &&
            item.version !== viewer.version &&
            canReviewOffer(inventory, item),
        ) ?? [])
      : [];
  const canOpen = viewer?.enabled && installed.has(viewer.name);
  const title = inspection
    ? selection.name
    : removal
      ? "Review viewer removal"
      : manual
        ? "Review signed viewer"
        : "Review curated viewer";

  return (
    <Drawer
      title={title}
      onClose={() => select()}
      footer={
        inspection && !canRemove && !canOpen ? undefined : (
          <div className="extension-footer">
            {inspection ? (
              <>
                {canRemove && (
                  <button
                    disabled={busy}
                    onClick={() =>
                      select({ kind: "remove", name: viewer.name })
                    }
                  >
                    Review removal
                  </button>
                )}
                {canOpen && (
                  <button
                    className="primary"
                    onClick={() => openModule(viewer.name)}
                  >
                    Open resource viewer
                  </button>
                )}
              </>
            ) : plan ? (
              <>
                <button onClick={() => setResult(undefined)}>
                  {manual ? "Change files" : "Review again"}
                </button>
                <button onClick={() => select()}>Return to viewers</button>
              </>
            ) : (
              <>
                <button onClick={() => select()}>Cancel</button>
                <button
                  className="primary"
                  type="submit"
                  form={formID}
                  disabled={busy || pending || !eligible || !!error?.conflict}
                >
                  {pending ? "Reviewing…" : "Review change"}
                </button>
              </>
            )}
          </div>
        )
      }
    >
      <div className="extension-workspace">
        {inspection ? (
          viewer ? (
            <>
              <ViewerIdentity viewer={viewer} />
              {versions.length > 0 && (
                <section
                  className="extension-offers"
                  aria-label="Available versions"
                >
                  <h3>Change version</h3>
                  <p className="hint">
                    Compare read permissions before publishing through Git or
                    Helm.
                  </p>
                  <ul>
                    {versions.map((item) => (
                      <li key={item.version}>
                        <button
                          disabled={busy}
                          onClick={() =>
                            select({
                              kind: "offer",
                              name: item.name,
                              version: item.version,
                            })
                          }
                        >
                          {newer(item.version, viewer.version)
                            ? "Upgrade"
                            : "Roll back"}{" "}
                          to {item.version}
                        </button>
                        <p className="hint">{item.description}</p>
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              {viewer.verified && (viewer.signer || inventory?.signer) && (
                <Pair name="Trusted signer fingerprint">
                  <code>{viewer.signer || inventory?.signer}</code>
                </Pair>
              )}
              <h3>Declared read permissions</h3>
              <Permissions permissions={viewer.permissions} />
              <p className="hint">
                Reads use your Kubernetes permissions in the selected namespace.
              </p>
            </>
          ) : (
            <p role="status">
              Viewer details are unavailable. Return to the directory and
              refresh.
            </p>
          )
        ) : (
          <>
            <form id={formID} onSubmit={submit} hidden={!!plan}>
              <h3 ref={plan ? undefined : heading} tabIndex={-1}>
                {manual
                  ? "Signed files"
                  : removal
                    ? selection.name
                    : selection.name + " " + selection.version}
              </h3>
              <p className="hint">
                {removal
                  ? "Review the effect of removing this viewer. Underlying Kubernetes resources and their data stay in place."
                  : "Check the signature, version and read permissions before preparing files for GitOps."}
              </p>
              {manual && (
                <fieldset disabled={pending}>
                  <label className="field">
                    Signed manifest
                    <input
                      type="file"
                      name="manifest"
                      accept=".json,application/json"
                      required
                    />
                    <small>Original UTF-8 JSON file, up to 64 KiB.</small>
                  </label>
                  <label className="field">
                    Detached signature
                    <input
                      type="file"
                      name="signature"
                      accept=".sig,.txt,text/plain"
                      required
                    />
                    <small>Base64 text file, up to 256 bytes.</small>
                  </label>
                </fieldset>
              )}
              <label className="field">
                Permission review namespace
                <input
                  name="accessNamespace"
                  aria-label="Permission review namespace"
                  placeholder="All namespaces"
                  maxLength={63}
                  disabled={pending}
                />
                <small>
                  Optional. Scope the access check and any RBAC proposal. The
                  viewer itself remains available wherever authorized.
                </small>
              </label>
              {offer && <p>{offer.description}</p>}
              {!eligible && !busy && !inventoryUnavailable && (
                <p role="alert">
                  This review is unavailable. Check the loaded viewer, signer
                  and administrator access.
                </p>
              )}
              {(error || inventoryUnavailable) && (
                <div className="error" role="alert">
                  <p>
                    {inventoryUnavailable
                      ? "Unable to refresh the loaded viewers. Try again."
                      : error?.message}
                  </p>
                  {(error?.conflict || inventoryUnavailable) && (
                    <button
                      type="button"
                      onClick={() => {
                        refresh();
                        setError(undefined);
                      }}
                    >
                      Refresh viewers
                    </button>
                  )}
                </div>
              )}
              {pending && (
                <p role="status">Checking the signed viewer configuration…</p>
              )}
              {busy && !pending && (
                <p role="status">Refreshing loaded viewers…</p>
              )}
            </form>
            {result && (
              <>
                <h3
                  className="extension-review-title"
                  ref={heading}
                  tabIndex={-1}
                >
                  {reviewTitle[result.plan.action]}
                </h3>
                {expired ? (
                  <p className="error" role="alert">
                    This review is out of date. Review the change against the
                    current loaded configuration before downloading.
                  </p>
                ) : (
                  <ReviewReport
                    plan={result.plan}
                    baseline={result.baseline}
                    allowDownloads={!!inventory && !busy}
                  />
                )}
                {busy && <p role="status">Refreshing loaded viewers…</p>}
                {inventoryUnavailable && !expired && (
                  <p className="error" role="alert">
                    Unable to verify the loaded viewer revision. Refresh viewers
                    before downloading.
                  </p>
                )}
                <button
                  className="extension-review-refresh"
                  disabled={busy}
                  onClick={refresh}
                >
                  Refresh viewers
                </button>
              </>
            )}
          </>
        )}
      </div>
    </Drawer>
  );
}
