import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import {
  ArrowRight,
  Check,
  RefreshCw,
  RotateCcw,
  Lock,
  TriangleAlert,
  Clipboard,
  AlignLeft,
} from "lucide-react";
import type {
  CapacityReport,
  ImageDeploymentDraftV1 as Draft,
  ImageDeploymentInput,
  ImageDeploymentResult as Result,
  ImageProfiles,
  ImageResolution,
  ImageSelection,
  TemplateDefaults,
  PrivateTemplateV1,
} from "./api/generated";
import { NamespaceField } from "./access";
import { CodePane } from "./market-helm";
import { requestJSON } from "./json-request";
import { useData } from "./use-data";
import { traceLink } from "./operation-links";
import { capacitySummary } from "./capacity-draft";
import {
  formatManifest,
  digestPattern,
  imageName,
  initialDraft,
  manifest,
  parseManifest,
  parseReference,
} from "./image-deployment";
import { ImageRegistry, ImageEvidence } from "./image-registry";
import { DeploymentSettings } from "./deployment-settings";
import { Templates } from "./private-template-library";
import { restoreDefaults, safeDefaults, validTemplatePorts } from "./private-templates";
import "./image-deployment.css";

const modes = [
  "Guided",
  "Advanced YAML",
  "Images",
  "Private templates",
] as const;
type Mode = (typeof modes)[number];
const base = (ns: string) => "/api/v1/namespaces/" + encodeURIComponent(ns);
const actions: Record<string, string> = {
  create: "Deploy",
  resume: "Continue deployment",
  withdraw: "Withdraw Service",
  delete: "Delete workload",
};
const api = <T,>(url: string, signal: AbortSignal, body?: unknown) =>
  requestJSON<T>(url, {
    method: body ? "POST" : "GET",
    body,
    signal,
    timeoutMs: 35000,
    failure: (status, msg) =>
      Object.assign(
        new Error(
          msg ||
            "Request failed. Check the selected namespace and your permissions.",
        ),
        { status },
      ),
  });
const isPin = (v: string) => digestPattern.test(v.split("@")[1] || "");
const initialNS = (ns: string, allowed?: string[]) =>
  ns && (!allowed || allowed.includes(ns)) ? ns : allowed?.[0] || "default";
function operationId() {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (n) => n.toString(16).padStart(2, "0")).join("");
}
type Review = { input: ImageDeploymentInput; result: Result };
export default function ImageDeployment({
  namespace,
  allowed,
  admin,
  writable,
  query,
  dirty,
}: {
  namespace: string;
  allowed?: string[];
  admin: boolean;
  writable: boolean;
  query: URLSearchParams;
  dirty: RefObject<boolean | "saved" | "busy">;
}) {
  const [draft, setDraft] = useState(() =>
    initialDraft(initialNS(namespace, allowed)),
  );
  const [mode, setMode] = useState<Mode>("Guided");
  const [text, write] = useState("");
  const [image, setImage] = useState("");
  const [preferred, prefer] = useState("");
  const [evidence, observe] = useState<ImageResolution>();
  const [drift, changed] = useState<ImageResolution>();
  const [review, showReview] = useState<Review>();
  const [receipt, progress] = useState<Result>();
  const [capacity, estimate] = useState<CapacityReport>();
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [message, say] = useState("");
  const [storageClass, storage] = useState("");
  const [requiresPull, pull] = useState(false);
  const [askHostname, ask] = useState(false);
  const [hostname, route] = useState("");
  const [origin, from] = useState<PrivateTemplateV1>();
  const [cursor, move] = useState("");
  const [generation, bump] = useState(0);
  const controller = useRef<AbortController | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const ns = draft.namespace;
  const unsaved = !receipt && (
    !!image || !!storageClass || !!hostname ||
    JSON.stringify(draft) !== JSON.stringify(initialDraft(ns)) ||
    (mode === "Advanced YAML" && text !== manifest(draft))
  );
  useLayoutEffect(() => {
    dirty.current = unsaved;
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = true;
    };
    if (unsaved) window.addEventListener("beforeunload", warn);
    return () => {
      dirty.current = false;
      window.removeEventListener("beforeunload", warn);
    };
  }, [dirty, unsaved]);
  const canWrite = admin && writable && (!allowed || allowed.includes(ns));
  const profiles = useData<ImageProfiles>(
    ns && /^[a-z0-9][-a-z0-9]*$/.test(ns)
      ? base(ns) +
          "/image-registries" +
          (cursor ? "?continue=" + encodeURIComponent(cursor) : "")
      : "",
    generation,
  );
  const list = profiles.data || { items: [] };
  const invalidArch =
    evidence &&
    (evidence.state === "incompatible" ||
      (draft.architecture &&
        evidence.platforms.length &&
        !evidence.platforms.includes(draft.architecture)));
  const template =
    isPin(draft.image) &&
    validTemplatePorts(draft) &&
    !draft.readiness?.path.match(/[?#]/) &&
    !draft.liveness?.path.match(/[?#]/)
      ? safeDefaults(draft, storageClass, !!hostname, {
          requiresPullSecret: requiresPull,
          askHostname,
        })
      : undefined;
  function focus() {
    const previous = document.activeElement;
    requestAnimationFrame(() => {
      // A keyboard user may have already reached a control in the new view.
      const current = document.activeElement;
      if (current && current !== document.body && current !== previous) return;
      root.current
        ?.querySelector<HTMLElement>("[data-focus]")
        ?.focus({ preventScroll: true });
      root.current?.scrollIntoView({ block: "start" });
    });
  }
  function patch(fields: Partial<Draft>) {
    setDraft((old) => ({ ...old, ...fields }));
    estimate(undefined);
    showReview(undefined);
    changed(undefined);
    fail("");
    say("");
  }
  function setNamespace(namespace: string) {
    if (namespace === ns) return;
    patch({
      namespace,
      pullSecret: undefined,
      selection: undefined,
      image: draft.selection ? "" : draft.image,
      environment: draft.environment.map((v) => ({
        ...v,
        source: "",
        key: "",
      })),
      mounts: draft.mounts.map((m) => ({ ...m, claim: "" })),
    });
    observe(undefined);
    move("");
    prefer("");
    route("");
    storage("");
  }
  function select(value: string, id = "") {
    const name =
      !draft.name || draft.name === imageName(image)
        ? imageName(value)
        : draft.name;
    setImage(value);
    prefer(id);
    observe(undefined);
    patch({ image: value, selection: undefined, name });
  }
  function reset() {
    setDraft(initialDraft(ns));
    setImage("");
    prefer("");
    observe(undefined);
    changed(undefined);
    estimate(undefined);
    showReview(undefined);
    progress(undefined);
    pull(false);
    ask(false);
    from(undefined);
    storage("");
    route("");
    say("");
    fail("");
    write("");
    setMode("Guided");
    bump((v) => v + 1);
    focus();
  }
  function useTemplate(t: TemplateDefaults, v?: PrivateTemplateV1) {
    const next = restoreDefaults(t, ns);
    next.name = imageName(t.image);
    reset();
    setDraft(next);
    setImage(t.image);
    from(v);
    pull(t.requiresPullSecret);
    ask(t.askHostname);
    storage(t.storageClass || "");
    say(
      "Fresh draft. Choose this namespace’s storage and configuration." +
        (t.askHostname
          ? " Choose a hostname separately before publishing."
          : ""),
    );
  }
  async function run(fn: (s: AbortSignal) => Promise<void>) {
    if (controller.current) return;
    const c = new AbortController();
    controller.current = c;
    wait(true);
    say("");
    fail("");
    try {
      await fn(c.signal);
    } catch (e) {
      if (!c.signal.aborted) {
        fail(
          e instanceof Error ? e.message : "Check your draft and try again.",
        );
        focus();
      }
    } finally {
      if (controller.current === c) {
        controller.current = null;
        wait(false);
      }
    }
  }
  useEffect(() => {
    const id = query.get("request");
    if (id && /^[a-z0-9-]{1,63}$/.test(id) && namespace === ns)
      void refresh(id);
    return () => {
      controller.current?.abort();
      controller.current = null;
    };
  }, []);
  function refresh(id: string) {
    return run(async (signal) => {
      const r = await api<Result>(
        base(ns) + "/image-deployments/" + id,
        signal,
      ).catch((error: unknown) => {
        // An admission or digest change can reject apply before reservation.
        // Return the draft only after an explicit check. Never replay the write.
        if (
          !signal.aborted &&
          receipt?.state === "uncertain" &&
          !receipt.deploymentUID &&
          draft.image &&
          error instanceof Error &&
          "status" in error &&
          error.status === 404
        ) {
          progress(undefined);
          throw new Error(
            error.message +
              " Check Workloads before reviewing the preserved draft again.",
          );
        }
        throw error;
      });
      if (!draft.name) setDraft({ ...draft, name: r.name });
      progress(r);
      focus();
    });
  }
  function switchMode(next: Mode) {
    if (mode === next) return;
    try {
      if (mode === "Advanced YAML") {
        const parsed = parseManifest(text, draft);
        if (parsed.image !== draft.image) {
          setImage(parsed.image);
          observe(undefined);
          prefer("");
        }
        patch(parsed);
      }
      if (next === "Advanced YAML") write(manifest(draft));
      fail("");
      setMode(next);
      focus();
    } catch (e) {
      fail((e as Error).message);
    }
  }
  function source(value: string): ImageSelection | undefined {
    const ref = parseReference(value);
    if (!ref) return;
    const found = list.items.find(
      (p) =>
        (!preferred || p.id === preferred) &&
        ref.host === p.host &&
        (ref.repository === p.repository ||
          ref.repository.startsWith(p.repository + "/")),
    );
    if (found)
      return {
        profile: found.id,
        repository: ref.repository,
        reference: ref.reference,
      };
  }
  async function resolve(s: ImageSelection, signal: AbortSignal) {
    return api<ImageResolution>(base(ns) + "/images/resolve", signal, {
      profile: s.profile,
      repository: s.repository,
      reference: s.reference,
    });
  }
  function bind(d: Draft, s: ImageSelection, e: ImageResolution) {
    observe(e);
    return {
      ...d,
      image: e.image,
      selection: { ...s, expectedDigest: e.digest },
    };
  }
  function inspect() {
    void run(async (signal) => {
      const s = source(image);
      if (!s)
        throw Error(
          "Choose a tag from an approved registry, or enter a repository pinned with @sha256 and review directly.",
        );
      const e = await resolve(s, signal);
      patch(bind(draft, s, e));
      if (mode === "Images")
        say(
          "Digest selected. The tag will be checked again before deployment.",
        );
    });
  }
  async function preview(d: Draft, signal: AbortSignal) {
    try {
      const report = await api<CapacityReport>(
        base(ns) + "/operations/capacity/preview",
        signal,
        {
          architecture: d.architecture || undefined,
          tolerations: d.tolerations,
          replicas: d.replicas,
          requests: { cpu: d.cpuRequest, memory: d.memoryRequest },
          claims: d.mounts.map((m) => m.claim),
        },
      );
      estimate(report);
      return report;
    } catch (e) {
      signal.throwIfAborted();
      estimate(undefined);
      say(
        "Placement estimate unavailable. Admission and scheduling are separate checks.",
      );
    }
  }
  async function plan(action = "create", replacement?: ImageResolution) {
    return run(async (signal) => {
      let d =
        mode === "Advanced YAML" && action === "create" && !receipt
          ? parseManifest(text, draft)
          : draft;
      const creating = action === "create";
      if (creating) {
        if (!d.name || !ns || !d.image)
          throw Error("Enter a namespace, workload name and image.");
        if (requiresPull && !d.pullSecret)
          throw Error("Choose a new image pull Secret in Configuration.");
        if (
          d.mounts.some((m) => !m.claim) ||
          d.environment.some((e) => !e.source || !e.key)
        )
          throw Error(
            "Choose fresh storage and configuration bindings in this namespace.",
          );
        const s =
          d.selection || (!isPin(d.image) ? source(d.image) : undefined);
        if (s) {
          const e = replacement || (await resolve(s, signal));
          if (
            !replacement &&
            s.expectedDigest &&
            s.expectedDigest !== e.digest
          ) {
            changed(e);
            showReview(undefined);
            focus();
            return;
          }
          d = bind(d, s, e);
          if (
            e.state === "incompatible" ||
            (d.architecture &&
              e.platforms.length &&
              !e.platforms.includes(d.architecture))
          )
            throw Error("Choose an image and architecture that match.");
        } else if (!isPin(d.image))
          throw Error(
            "Use an approved registry tag or supply a fully qualified image with @sha256 and its 64-character digest.",
          );
        if (mode === "Advanced YAML") {
          setImage(d.image);
          write(manifest(d));
        }
        setDraft(d);
        changed(undefined);
        if (origin)
          await api<PrivateTemplateV1>(
            "/api/v1/private-templates/" +
              origin.id +
              "/versions/" +
              origin.revision,
            signal,
          );
        const report = await preview(d, signal);
        if (report?.outcome === "blocked")
          throw Error(
            report.findings[0]?.message ||
              "The capacity estimate is blocked. Review placement and requests.",
          );
      }
      const input = {
        draft:
          creating || (action === "resume" && !receipt?.deploymentUID)
            ? d
            : ({ name: receipt?.name || d.name, namespace: ns } as Draft),
        requestId: receipt?.requestId || operationId(),
        action,
      };
      const result = await api<Result>(
        base(ns) + "/image-deployments/review",
        signal,
        input,
      );
      showReview({ input, result });
      focus();
    });
  }
  function apply() {
    if (!review) return;
    void run(async (signal) => {
      const { input, result } = review;
      const d = input.draft;
      if (input.action === "create" && d.selection) {
        const e = await resolve(d.selection, signal);
        if (e.digest !== d.selection.expectedDigest) {
          changed(e);
          showReview(undefined);
          focus();
          return;
        }
      }
      if (input.action === "create" && origin)
        await api<PrivateTemplateV1>(
          "/api/v1/private-templates/" +
            origin.id +
            "/versions/" +
            origin.revision,
          signal,
        );
      const data = {
        ...input,
        reviewId: result.reviewId,
        confirm: ns + "/" + d.name,
      };
      const url =
        "#/deploy?" +
        new URLSearchParams({ namespace: ns, request: input.requestId });
      try {
        sessionStorage.setItem("deployment-receipt", url);
      } catch {}
      try {
        const r = await api<Result>(
          base(ns) + "/image-deployments/apply",
          signal,
          data,
        );
        progress(r);
      } catch (e) {
        signal.throwIfAborted();
        progress({
          ...result,
          state: "uncertain",
          message:
            "Verify the receipt before retrying. A rejected request may have no receipt.",
          nextAction: "refresh",
          reviewId: undefined,
        });
        throw e;
      } finally {
        showReview(undefined);
        focus();
      }
    });
  }
  const trace =
    receipt &&
    traceLink({
      namespace: ns,
      name: receipt.name,
      kind: "Deployment",
      uid: receipt.deploymentUID,
    });
  const back = () => {
    showReview(undefined);
    changed(undefined);
    fail("");
    focus();
  };
  const guided = mode === "Guided";
  const editing = !receipt && !review && !drift;
  let previous = "";
  try {
    const item = sessionStorage.getItem("deployment-receipt");
    if (
      item &&
      /^#\/deploy\?namespace=[a-z0-9-]+&request=[a-z0-9-]+$/.test(item)
    )
      previous = item;
  } catch {}
  const controls = (
    <div className="deploy-actions deploy-submit">
      {guided && (
        <button onClick={reset}>
          <RotateCcw size={14} />
          Reset draft
        </button>
      )}
      <button
        onClick={() => switchMode("Private templates")}
        disabled={!template && guided}
      >
        Save as private template
      </button>
      <button
        className="primary"
        disabled={!canWrite || (!!invalidArch && guided)}
        onClick={() => plan()}
      >
        Review deployment
        <ArrowRight size={16} />
      </button>
    </div>
  );
  const summary = (
    <section className="deploy-panel deploy-summary">
      <h2>Deployment summary</h2>
      <p className="deploy-scope">
        {ns}/{draft.name || "workload"}
      </p>
      <dl>
        <div>
          <dt>Access</dt>
          <dd>
            {draft.servicePort
              ? "ClusterIP · " + draft.servicePort
              : "No Service"}
          </dd>
        </div>
        <div>
          <dt>Replicas</dt>
          <dd>
            {draft.replicas} · {draft.architecture || "Automatic"}
          </dd>
        </div>
        <div>
          <dt>Per replica</dt>
          <dd>
            {draft.cpuRequest} CPU · {draft.memoryRequest}
          </dd>
        </div>
        <div>
          <dt>Placement</dt>
          <dd>{draft.workersOnly ? "Workers only" : "Eligible nodes"}</dd>
        </div>
        <div>
          <dt>Storage</dt>
          <dd>
            {draft.mounts.map((m) => m.claim || "Unbound").join(", ") ||
              "Ephemeral"}
          </dd>
        </div>
        {draft.environment.length > 0 && (
          <div>
            <dt>Configuration</dt>
            <dd>
              {draft.environment
                .map((v) => v.name)
                .filter(Boolean)
                .join(", ") || "Unbound"}
            </dd>
          </div>
        )}
        {draft.readiness && (
          <div>
            <dt>Readiness</dt>
            <dd>
              HTTP · {draft.readiness.port}
              {draft.readiness.path}
            </dd>
          </div>
        )}
        {draft.liveness && (
          <div>
            <dt>Liveness</dt>
            <dd>
              HTTP · {draft.liveness.port}
              {draft.liveness.path}
            </dd>
          </div>
        )}
      </dl>
      {capacity && <p>{capacitySummary(capacity)}</p>}
      {guided && editing && (
        <button
          onClick={() =>
            run(async (signal) => {
              await preview(draft, signal);
            })
          }
        >
          Estimate placement
        </button>
      )}
      <ImageEvidence evidence={evidence} />
    </section>
  );
  const code = (edit: boolean) => (
    <div className="guide deploy-code">
      <CodePane
        text={edit ? text : manifest(draft)}
        label={edit ? "Deployment YAML" : "Manifest preview"}
        editLabel="Deployment YAML"
        change={
          edit
            ? (value) => {
                write(value);
                fail("");
              }
            : undefined
        }
      />
      <div className="deploy-actions">
        {edit && (
          <>
            <button
              onClick={() => {
                try {
                  write(formatManifest(text, draft));
                  fail("");
                } catch (e) {
                  fail((e as Error).message);
                }
              }}
            >
              <AlignLeft size={16} />
              Format YAML
            </button>
            <button
              onClick={() => {
                write(manifest(draft));
                fail("");
              }}
            >
              Discard YAML edits
            </button>
          </>
        )}
        <button
          onClick={() =>
            run(async () => {
              await navigator.clipboard.writeText(
                edit ? text : manifest(draft),
              );
              say("YAML copied.");
            })
          }
        >
          <Clipboard size={15} />
          Copy YAML
        </button>
      </div>
    </div>
  );
  return (
    <div className="image-studio" ref={root}>
      <fieldset disabled={busy}>
        <div className="deploy-bar" tabIndex={-1} data-focus>
          {editing ? (
            <div
              className="deploy-tabs"
              role="group"
              aria-label="Deployment tools"
            >
              {modes.map((v) => (
                <button
                  key={v}
                  aria-label={v}
                  aria-pressed={mode === v}
                  onClick={() => switchMode(v)}
                >
                  {v === "Private templates" ? (
                    <>
                      <span className="deploy-long">Private </span>Templates
                    </>
                  ) : v === "Advanced YAML" ? (
                    <>
                      <span className="deploy-long">Advanced </span>YAML
                    </>
                  ) : (
                    v
                  )}
                </button>
              ))}
            </div>
          ) : (
            <h2>
              {drift
                ? "The image changed"
                : review
                  ? "Review deployment"
                  : "Deployment receipt"}
            </h2>
          )}
          {editing && previous && <a href={previous}>Reopen last receipt</a>}
          <span className="deploy-lock">
            <Lock size={14} />
            Private by default
          </span>
        </div>
        {busy && <p role="status">Checking the selected operation…</p>}
        {error && (
          <p role="alert" className="deploy-error">
            {error}
          </p>
        )}
        {message && (
          <p role="status" className="deploy-note">
            {message}
          </p>
        )}
        {!canWrite && (
          <p className="deploy-note">
            Deployment requires a write-enabled administrator in this namespace.
          </p>
        )}
        {drift ? (
          <section className="deploy-panel">
            <h2>Review the replacement build</h2>
            <p>Nothing was created. Your settings are intact.</p>
            <strong>Previously selected</strong>
            <code>{draft.image}</code>
            <strong>Now resolved</strong>
            <code>{drift.image}</code>
            <ImageEvidence evidence={drift} />
            <div className="deploy-actions">
              <button onClick={back}>Edit draft</button>
              <button className="primary" onClick={() => plan("create", drift)}>
                Review new digest
              </button>
            </div>
          </section>
        ) : review ? (
          <div className="deploy-main">
            <section className="deploy-panel">
              <h2>
                {actions[review.input.action]} · {ns}/{review.input.draft.name}
              </h2>
              <p>{review.result.message}</p>
              <code>{draft.image}</code>
              {review.result.effects?.map((x) => (
                <p key={x}>{x}</p>
              ))}
              {review.result.warnings?.map((x) => (
                <p className="deploy-note" key={x}>
                  {x}
                </p>
              ))}
              {draft.mounts.map((v) => (
                <p key={v.mountPath}>
                  Existing claim {v.claim} → {v.mountPath} ·{" "}
                  {v.readOnly ? "Read only" : "Read and write"}
                </p>
              ))}
              {review.result.expiresAt && (
                <small>
                  Review expires at{" "}
                  {new Date(review.result.expiresAt).toLocaleTimeString()}
                </small>
              )}
              <div className="deploy-actions">
                <button onClick={back}>Back</button>
                <button
                  className="primary"
                  disabled={!canWrite || !review.result.reviewId}
                  onClick={apply}
                >
                  {review.input.action === "create"
                    ? "Deploy to " + ns
                    : actions[review.input.action]}
                </button>
              </div>
            </section>
            {review.input.action === "create" && (
              <>
                {summary}
                {code(false)}
              </>
            )}
          </div>
        ) : receipt ? (
          <div className="deploy-columns">
            <section className="deploy-panel">
              <h2>
                {receipt.namespace}/{receipt.name}
              </h2>
              <strong>{receipt.state}</strong>
              <p role="status">{receipt.message}</p>
              <p>
                Ready replicas · {receipt.readyReplicas ?? "Unchecked"} &nbsp;
                Ready endpoints · {receipt.readyEndpoints ?? "Unchecked"}
              </p>
              {receipt.warnings?.map((w) => (
                <p key={w}>{w}</p>
              ))}
              <small>Request {receipt.requestId}</small>
              <div className="deploy-actions">
                <button onClick={() => refresh(receipt.requestId)}>
                  <RefreshCw size={15} />
                  Refresh receipt
                </button>
                {receipt.nextAction && actions[receipt.nextAction] && (
                  <button
                    className={receipt.nextAction === "resume" ? "primary" : ""}
                    onClick={() => plan(receipt.nextAction)}
                  >
                    Review{" "}
                    {receipt.nextAction === "resume"
                      ? "next step"
                      : actions[receipt.nextAction].toLowerCase()}
                  </button>
                )}
                {template && (
                  <button
                    onClick={() => {
                      progress(undefined);
                      setMode("Private templates");
                    }}
                  >
                    Save as private template
                  </button>
                )}
                <button onClick={reset}>New deployment</button>
              </div>
            </section>
            <section className="deploy-panel">
              <h2>Verify access</h2>
              <p>
                Readiness alone cannot confirm HTTP access. Test the application
                from an in-cluster client.
              </p>
              {receipt.serviceUID && (
                <code>
                  {receipt.name}.{ns}.svc
                  {draft.servicePort ? ":" + draft.servicePort : ""}
                </code>
              )}
              {trace && <a href={trace}>Trace application</a>}
              <a href={"#/workloads?namespace=" + ns}>Open Workloads</a>
              <a href={"#/load-balancers?namespace=" + ns}>
                Review NodePort or LoadBalancer access
              </a>
              <a href={"#/ingresses?namespace=" + ns}>
                Review HTTPS routing {hostname}
              </a>
            </section>
          </div>
        ) : mode === "Private templates" ? (
          <Templates
            defaults={template}
            use={useTemplate}
            back={() => setMode("Guided")}
          />
        ) : mode === "Images" ? (
          <>
            <div className="deploy-actions">
              <NamespaceField
                value={ns}
                allowed={allowed}
                onChange={setNamespace}
              />
              {cursor && (
                <button onClick={() => move("")}>First repositories</button>
              )}
              <button onClick={() => switchMode("Guided")}>
                Use in deployment
                <ArrowRight size={16} />
              </button>
            </div>
            {profiles.error && <p role="alert">{profiles.error}</p>}
            <ImageRegistry
              base={base(ns)}
              profiles={list}
              choose={(p, ref) =>
                select(p.host + "/" + p.repository + ":" + ref, p.id)
              }
              selected={image}
              inspect={inspect}
              busy={busy}
              evidence={evidence}
              move={move}
            />
          </>
        ) : mode === "Advanced YAML" ? (
          <div className="deploy-advanced">
            <div className="deploy-form">
              {code(true)}
              {controls}
            </div>
            <section className="deploy-panel">
              <h2>
                Editing {ns}/{draft.name || "workload"}
              </h2>
              <p>
                Edit one Deployment and an optional private ClusterIP Service.
                Use Guided to change namespace. Include only supported fields
                and keep matching selectors.
              </p>
              <p>
                Commands and arguments are supported. Use Secret references for
                credentials. Format checks the structure and keeps comments.
                Returning to Guided or reviewing rebuilds YAML from supported
                fields.
              </p>
              <small>
                Changes return to the form when you select Guided. Review checks
                the edited manifest against live permissions and admission.
              </small>
            </section>
          </div>
        ) : (
          <div className="deploy-main">
            <div className="deploy-form">
              <section className="deploy-panel">
                <h2>Image and destination</h2>
                <div className="deploy-fields">
                  <NamespaceField
                    value={ns}
                    allowed={allowed}
                    onChange={setNamespace}
                  />
                  <label>
                    Workload name
                    <input
                      value={draft.name}
                      placeholder="From image name"
                      maxLength={52}
                      onChange={(e) => patch({ name: e.target.value })}
                    />
                  </label>
                </div>
                <div className="deploy-image">
                  <label>
                    Container image
                    <input
                      aria-label="Container image"
                      value={image}
                      spellCheck={false}
                      placeholder={
                        list.items.length
                          ? list.items[0].host +
                            "/" +
                            list.items[0].repository +
                            ":stable"
                          : "registry.example/team/image@sha256:…"
                      }
                      onChange={(e) => select(e.target.value.trim())}
                    />
                  </label>
                  {list.items.length > 0 && (
                    <button onClick={inspect} disabled={!image}>
                      Inspect image
                    </button>
                  )}
                </div>
                {!evidence &&
                  (profiles.error ? (
                    <p role="alert">{profiles.error}</p>
                  ) : (
                    <small>
                      {list.items.length
                        ? "Use a tag from Images or paste a pinned image."
                        : "No registry profile selected. Paste a complete image digest to deploy."}
                    </small>
                  ))}
                {evidence && (
                  <p className="deploy-fit" role="status">
                    <Check size={16} />
                    Digest selected · Rechecked before deployment
                  </p>
                )}
                {invalidArch && (
                  <p className="deploy-error" role="alert">
                    <TriangleAlert size={16} />
                    Image and placement do not match. Change the image or
                    architecture.
                  </p>
                )}
              </section>
              <div className="deploy-options">
                <DeploymentSettings
                  key={generation}
                  draft={draft}
                  patch={patch}
                  storageClass={storageClass}
                  setStorage={storage}
                  requiresPull={requiresPull}
                  hostname={hostname}
                  setHostname={route}
                />
              </div>
              {controls}
            </div>
            {summary}
            <div className="deploy-wide">{code(false)}</div>
          </div>
        )}
      </fieldset>
    </div>
  );
}
