import { useEffect, useRef, useState } from "react";
import type {
  ApplicationAssessment,
  ApplicationConfirmation,
  ApplicationDetail,
  ApplicationIntent,
  ApplicationOperation,
  ApplicationProfileGuide,
  ApplicationReview,
  Identity,
  StorageClaimList,
} from "./api/generated";
import {
  allowed,
  audiences,
  cleanIntent,
  initialIntent,
  initialNamespace,
  installPath,
  owner,
  samePin,
  request,
  ResponseError,
  visibleFields,
} from "./market-intent";
import { Findings, GuidanceFields, Requirements } from "./market-fields";
import { useData } from "./use-data";
import { OperationView } from "./market-operation";
import { validNamespace } from "./model";
import { CatalogIcon } from "./market-icon";
import { ArrowLeft, CodeXml, ExternalLink, Server } from "lucide-react";
import {
  chartOptions,
  decodeValues,
  editable,
  encodeValues,
  newerStable,
} from "./market-values";
import { stringify } from "yaml";
import { ResourceSettings, useResources } from "./market-resources";
import { CodePane, HelmEditor, Manifest } from "./market-helm";

export function Website({ url }: { url?: string }) {
  if (!url) return null;
  try {
    const u = new URL(url);
    if (
      u.protocol !== "https:" ||
      u.username ||
      u.password ||
      u.hash ||
      u.search
    )
      return null;
    return (
      <a target="_blank" rel="noopener noreferrer" href={u.href}>
        {u.host}
        <ExternalLink size={14} aria-hidden />
      </a>
    );
  } catch {
    return null;
  }
}
function ChartVersion({
  detail,
  select,
}: {
  detail: ApplicationDetail;
  select?: (d: ApplicationDetail["versions"][number]) => void;
}) {
  const choices = chartOptions(detail.chartChoices ?? [], detail.versions);
  const version = detail.guidance?.chartVersion;
  return (
    <div className="helm-version">
      {select &&
      choices.length > 1 &&
      choices.some((c) => c.digest === detail.summary.digest) ? (
        <label>
          Chart version
          <select
            value={detail.summary.digest}
            onChange={(e) => {
              const next = choices.find(
                (c) => c.digest === e.currentTarget.value,
              );
              if (next) select(next);
            }}
          >
            {choices.map((c, i) => (
              <option key={c.digest} value={c.digest}>
                {c.chartVersion}
                {i === 0 ? " · Newest signed" : ""}
                {c.appVersion ? " · App " + c.appVersion : ""}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <div>
          Chart version<strong>{version ?? "Unavailable"}</strong>
        </div>
      )}
      <div>
        App version<strong>{detail.appVersion || "Not supplied"}</strong>
      </div>
      {newerStable(
        detail.upstreamStable,
        choices[0]?.chartVersion ?? version,
      ) && (
        <small style={{ gridColumn: "1 / -1" }}>
          Upstream {detail.upstreamStable} · Awaiting verification
        </small>
      )}
    </div>
  );
}

type Setup = {
  selectChart?: (d: ApplicationDetail["versions"][number]) => void;
  detail: ApplicationDetail;
  identity?: Identity;
  namespace: string;
  revision: number;
  unavailable: boolean;
  recovery?: ApplicationOperation;
  close: () => void;
  remember: (op: ApplicationOperation) => void;
};
type Draft = {
  yaml?: string;
  ns: string;
  intent: ApplicationIntent;
  recover?: string;
};
type Session = Setup & {
  profile: ApplicationProfileGuide;
  saved?: Draft;
  back: (draft: Draft) => void;
};
const message = (e: unknown) =>
  e instanceof Error ? e.message : "Request unavailable.";
function useStage(stage: string) {
  const ref = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    ref.current?.focus({ preventScroll: true });
    ref.current?.scrollIntoView({ block: "nearest" });
  }, [stage]);
  return ref;
}
function Steps({ current }: { current: number }) {
  return (
    <ol className="guide-steps">
      {["Details", "Setup", "Review"].map((step, i) => (
        <li key={step} aria-current={i === current ? "step" : undefined}>
          <b>{i + 1}</b>
          {step}
        </li>
      ))}
    </ol>
  );
}

export function GuidedSetup(props: Setup) {
  const { detail, close } = props;
  const { summary, guidance } = detail;
  const [profile, pick] = useState(
    props.recovery
      ? guidance?.profiles.find((p) => p.profile === props.recovery?.profile)
      : guidance?.profiles[0],
  );
  const [config, configure] = useState(!!props.recovery);
  const [saved, save] = useState<Draft>();
  const heading = useStage(String(config));
  useEffect(() => {
    if (config) return;
    const escape = (e: KeyboardEvent) => {
      if (
        e.key === "Escape" &&
        (!saved || window.confirm("Discard this installation draft?"))
      )
        close();
    };
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [config, close, saved]);
  if (config && profile)
    return (
      <SetupForm
        {...props}
        profile={profile}
        saved={saved}
        back={(d) => {
          if (props.recovery) {
            close();
            return;
          }
          save(d);
          configure(false);
        }}
      />
    );
  return (
    <section className="guide-grid" aria-label="Application details">
      <article className="guide-panel">
        <div className="guide-identity">
          <CatalogIcon digest={summary.iconDigest} />
          <div>
            <h2 ref={heading} tabIndex={-1}>
              {summary.title}
            </h2>
            <p>
              {summary.publisher} / {summary.repository} ·{" "}
              {summary.architectures.join(" · ").toUpperCase()}
            </p>
            <Website url={detail.website} />
          </div>
        </div>
        <Steps current={0} />
        <p>{summary.description || detail.description}</p>
        {summary.blocked && <p role="status">{summary.blocked}</p>}
        <ChartVersion
          detail={detail}
          select={
            props.selectChart
              ? (d) => {
                  if (
                    !saved ||
                    window.confirm(
                      "Switch charts and discard the current settings and volume bindings?",
                    )
                  )
                    props.selectChart?.(d);
                }
              : undefined
          }
        />
        {guidance && guidance.profiles.length > 1 && (
          <label>
            Deployment profile
            <select
              value={profile?.profile}
              onChange={(e) => {
                if (
                  saved &&
                  !window.confirm(
                    "Switch profiles and discard the current settings and volume bindings?",
                  )
                )
                  return;
                save(undefined);
                pick(
                  guidance.profiles.find((p) => p.profile === e.target.value),
                );
              }}
            >
              {guidance.profiles.map((p) => (
                <option key={p.profile}>{p.profile}</option>
              ))}
            </select>
          </label>
        )}
        {profile ? (
          <Requirements profile={profile} />
        ) : (
          <p role="alert">
            No supported deployment profile. Check the catalog version.
          </p>
        )}
        {detail.evidence.map((v, i) => (
          <p key={i}>{v}</p>
        ))}
        <div className="guide-actions">
          <button
            className="primary"
            disabled={!profile || props.unavailable || !!summary.blocked}
            onClick={() => configure(true)}
          >
            {summary.blocked ? "Pending" : "Configure " + summary.title}
          </button>
          <button
            onClick={() => {
              if (!saved || window.confirm("Discard this installation draft?"))
                close();
            }}
          >
            <ArrowLeft size={16} />
            Return to results
          </button>
        </div>
      </article>
      <section className="guide-panel">
        <h3>Installation target</h3>
        <p>
          {props.identity?.clusterName || "Current cluster"} /{" "}
          {saved?.ns ?? initialNamespace(detail)}
        </p>
        <p>
          {saved?.ns && saved.ns !== initialNamespace(detail)
            ? "Selected namespace"
            : guidance?.chartDefault
              ? "Chart namespace default"
              : "Application namespace"}{" "}
          · {guidance?.preferredIsolation}
        </p>
        <p>Supported controllers · {detail.reconcilers.join(", ")}</p>
        {detail.lifecycle
          .filter((l) => l.startsWith(profile?.profile + ":"))
          .map((l) => (
            <p key={l}>{l}</p>
          ))}
        {props.unavailable && (
          <p role="alert">Refresh the catalog before configuring this app.</p>
        )}
      </section>
    </section>
  );
}

function SetupForm({
  detail,
  identity,
  profile,
  revision,
  unavailable,
  namespace,
  back,
  saved,
  recovery,
  close,
  remember,
}: Session) {
  const { summary } = detail;
  const [ns, setNs] = useState(
    () => saved?.ns ?? recovery?.namespace ?? initialNamespace(detail),
  );
  const [draft, setDraft] = useState(
    () => saved?.intent ?? initialIntent(detail, profile),
  );
  const [editing, setEditing] = useState<{
    original: string;
    baseline?: string;
  }>();
  const [authored, setAuthored] = useState(saved?.yaml);
  const [lastTab, setLastTab] = useState(0);
  const editButton = useRef<HTMLButtonElement>(null);
  function closeEditor() {
    setEditing(undefined);
    requestAnimationFrame(() => editButton.current?.focus());
  }
  const [tick, refresh] = useState(0);
  const [review, setReview] = useState<ApplicationReview>();
  const [op, setOp] = useState<ApplicationOperation>();
  const [recover, recoverFrom] = useState<string | undefined>(
    saved?.recover ?? recovery?.id,
  );
  function returnToDetails() {
    back({ ns, intent: draft, recover, yaml: authored });
  }
  const [unknown, setUnknown] = useState<ApplicationConfirmation>();
  const [busy, setBusy] = useState(false);
  const lock = useRef(false);
  const [error, setError] = useState("");
  const [plan, setPlan] = useState<{
    key: string;
    result?: ApplicationAssessment;
    error?: string;
  }>();
  const canWrite =
    !!ns && validNamespace(ns) && allowed(identity, ns) && !unavailable;
  const fields = visibleFields(detail.fields, draft);
  const volumes = fields.filter((f) => f.type === "existingFilesystemClaim");
  const unsupported = fields.some(
    (f) =>
      ![
        "existingFilesystemClaim",
        "existingSecret",
        "configMapRef",
        "integer",
        "text",
        "enum",
        "quantity",
        "boolean",
      ].includes(f.type),
  );
  const storage = useData<StorageClaimList>(
    canWrite && !op && volumes.length
      ? "/api/v1/storage/claims?" + new URLSearchParams({ namespace: ns })
      : "",
    revision + tick,
    undefined,
    10000,
  );
  const claims =
    storage.data?.items.filter(
      (c) =>
        c.namespace === ns &&
        c.uid &&
        (c.phase === "Bound" || c.phase === "Pending") &&
        c.volumeMode !== "Block",
    ) ?? [];
  const validClaims =
    !volumes.length ||
    (!storage.busy &&
      storage.data?.state === "available" &&
      volumes.every((f) => {
        const selected = draft.answers[f.id];
        return (
          (!selected && !f.required) ||
          claims.some(
            (c) => c.uid === selected?.uid && c.name === selected?.name,
          )
        );
      }));
  const supported = profile.endpoints.every((ep) =>
    ep.options.some(
      (o) =>
        o.audience ===
        draft.access.find((a) => a.endpoint === ep.endpoint)?.audience,
    ),
  );
  const intent = cleanIntent(detail.fields, draft);
  const serialized = JSON.stringify(intent);
  const url = installPath(ns);
  const resources = useResources(
    url,
    serialized,
    revision + tick,
    canWrite &&
      !op &&
      !unknown &&
      !review &&
      fields.some(
        (f) =>
          f.type === "existingSecret" || f.type === "existingFilesystemClaim",
      ),
  );
  const managed = new Set(resources.data?.resources.map((r) => r.id));
  useEffect(() => {
    const claims = resources.ready?.resources.filter(
      (r) =>
        r.kind === "PersistentVolumeClaim" &&
        r.uid &&
        !draft.answers[r.id]?.uid,
    );
    if (!claims?.length || editing || busy) return;
    setDraft((old) => {
      if (old !== draft) return old;
      const answers = { ...old.answers };
      for (const c of claims) answers[c.id] = { name: c.name, uid: c.uid };
      return { ...old, answers };
    });
  }, [resources.ready, draft, editing, busy]);
  async function provision() {
    if (lock.current || !resources.reviewing) return;
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      await resources.create();
      refresh((t) => t + 1);
    } catch (e) {
      stale(e);
    } finally {
      resources.show(undefined);
      setBusy(false);
      lock.current = false;
    }
  }
  const complete =
    !resources.needed &&
    canWrite &&
    supported &&
    validClaims &&
    !unsupported &&
    fields.every(
      (f) =>
        !f.required ||
        f.type === "existingSecret" ||
        f.type === "configMapRef" ||
        draft.answers[f.id]?.value ||
        draft.answers[f.id]?.uid,
    ) &&
    draft.name.length <= 53;
  const key = JSON.stringify([ns, serialized, revision, tick]);
  const assessment = plan?.key === key && complete ? plan.result : undefined;
  const eligible = assessment?.state === "eligible" && !!assessment.planDigest;
  const current =
    review &&
    eligible &&
    assessment?.planDigest === review.assessment.planDigest
      ? review
      : undefined;
  // Refresh the claim inventory while a reviewed volume binds.
  // Delayed binding is eligible immediately. Never repeat resource creation.
  const pendingClaim = resources.ready?.resources.find(
    (r) =>
      r.kind === "PersistentVolumeClaim" &&
      r.uid &&
      claims.some((c) => c.uid === r.uid && c.phase === "Pending"),
  );
  const [binding, setBinding] = useState<{ uid: string; attempt: number }>();
  const attempt =
    pendingClaim && binding?.uid === pendingClaim.uid ? binding.attempt : 0;
  const waiting =
    !!pendingClaim &&
    !eligible &&
    attempt < 8 &&
    !editing &&
    !review &&
    !op &&
    !unknown &&
    !busy;
  useEffect(() => {
    if (!waiting || !pendingClaim) return;
    const timer = setTimeout(
      () => {
        setBinding({ uid: pendingClaim.uid, attempt: attempt + 1 });
        refresh((t) => t + 1);
      },
      Math.min(3000 * (attempt + 1), 12000),
    );
    return () => clearTimeout(timer);
  }, [waiting, pendingClaim?.uid, attempt]);
  const stage = useStage(
    current || resources.reviewing ? "review" : op ? "operation" : "setup",
  );
  useEffect(() => {
    if (!complete || op || unknown || review) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      request<ApplicationAssessment>(
        url + "/plan",
        JSON.parse(serialized),
        controller.signal,
      )
        .then((result) => {
          if (!controller.signal.aborted) setPlan({ key, result });
        })
        .catch((err) => {
          if (!controller.signal.aborted) setPlan({ key, error: message(err) });
        });
    }, 200);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [key, url, serialized, complete, op, unknown, review]);
  useEffect(() => {
    if (!review) return;
    function invalidate() {
      setReview(undefined);
      setError("Review expired or inputs changed. Check settings again.");
      refresh((t) => t + 1);
    }
    if (!current || !Number.isFinite(Date.parse(review.expiresAt))) {
      invalidate();
      return;
    }
    const timer = setTimeout(
      invalidate,
      Math.max(0, Date.parse(review.expiresAt) - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [review, current]);
  useEffect(() => {
    function escape(e: KeyboardEvent) {
      if (
        e.key === "Escape" &&
        !editing &&
        !busy &&
        !op &&
        !unknown &&
        !(e.target instanceof HTMLSelectElement)
      ) {
        if (resources.reviewing) resources.show(undefined);
        else if (review) setReview(undefined);
        else returnToDetails();
      }
    }
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [
    review,
    busy,
    op,
    unknown,
    back,
    ns,
    draft,
    recover,
    editing,
    authored,
    resources.reviewing,
  ]);
  function edit(next: ApplicationIntent) {
    setAuthored(
      authored &&
        encodeValues(
          fields,
          cleanIntent(detail.fields, next).answers,
          false,
          authored,
        ),
    );
    setReview(undefined);
    if (JSON.stringify(cleanIntent(detail.fields, next)) !== serialized)
      setPlan(undefined);
    setError("");
    setDraft(next);
  }
  function changeNamespace(value: string) {
    setBinding(undefined);
    setNs(value);
    recoverFrom(undefined);
    edit({
      ...draft,
      answers: Object.fromEntries(
        Object.entries(draft.answers).filter(([, a]) => !a.uid),
      ),
    });
  }
  function stale(e: unknown) {
    setError(message(e));
    setReview(undefined);
    setPlan(undefined);
    refresh((t) => t + 1);
  }
  async function preview() {
    if (lock.current || !eligible || !assessment?.planDigest) return;
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      const next = await request<ApplicationReview>(url + "/review", {
        intent,
        planDigest: assessment.planDigest,
        recoverOperation: recover,
      });
      if (
        next.assessment.state !== "eligible" ||
        next.assessment.planDigest !== assessment.planDigest ||
        !next.reviewToken ||
        next.recoverOperation !== recover
      )
        throw Error("The plan changed. Review it again.");
      setReview(next);
    } catch (e) {
      stale(e);
    } finally {
      setBusy(false);
      lock.current = false;
    }
  }
  async function confirm(replay?: ApplicationConfirmation) {
    if (lock.current || (!replay && !current)) return;
    if (!replay && current && Date.parse(current.expiresAt) <= Date.now()) {
      stale(Error("Review expired. Check settings again."));
      return;
    }
    const body = replay ?? {
      intent,
      planDigest: assessment!.planDigest!,
      reviewToken: current!.reviewToken,
      confirmationName: intent.name,
      idempotencyKey: Array.from(
        crypto.getRandomValues(new Uint8Array(16)),
        (x) => x.toString(16).padStart(2, "0"),
      ).join(""),
      recoverOperation: recover,
    };
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      const accepted = await request<ApplicationOperation>(
        url + "/confirm",
        body,
      );
      if (
        accepted.namespace !== ns ||
        accepted.name !== intent.name ||
        !samePin(accepted.package, intent.package) ||
        accepted.planDigest !== body.planDigest ||
        !accepted.id
      )
        throw Error("Check installation history for the accepted operation.");
      remember(accepted);
      setOp(accepted);
      setUnknown(undefined);
      setReview(undefined);
    } catch (e) {
      if (
        !replay &&
        e instanceof ResponseError &&
        [400, 403, 409, 422].includes(e.status)
      )
        stale(e);
      else {
        setUnknown(body);
        setReview(undefined);
        setError(
          "The outcome is unknown. Retry with the same request ID or inspect History.",
        );
      }
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }
  if (op)
    return (
      <OperationView
        cluster={identity?.clusterName}
        initial={op}
        title={summary.title}
        remember={remember}
        close={close}
        recover={() => {
          recoverFrom(op.id);
          setOp(undefined);
          refresh((t) => t + 1);
          setPlan(undefined);
        }}
      />
    );
  if (unknown)
    return (
      <section className="guide-panel">
        <h2 role="alert">{error}</h2>
        <button disabled={busy} onClick={() => confirm(unknown)}>
          Check same request
        </button>
        <a
          href={
            "#/marketplace?" +
            new URLSearchParams({ view: "history", namespace: ns, guided: "1" })
          }
        >
          Inspect History
        </a>
        <button onClick={close}>Return to results</button>
      </section>
    );
  return (
    <section
      className={
        current || resources.reviewing
          ? "guide-readback"
          : editing
            ? "guide-grid paired"
            : "guide-grid"
      }
      aria-label="Application setup"
    >
      <article className="guide-panel">
        <div className="guide-identity">
          <CatalogIcon digest={summary.iconDigest} />
          <div>
            <h2 tabIndex={-1} ref={stage}>
              {resources.reviewing
                ? "Review resources"
                : current
                  ? "Review changes"
                  : "Configure " + summary.title}
            </h2>
            <Website url={detail.website} />
          </div>
        </div>
        <Steps current={current ? 2 : 1} />
        {error && (
          <p role="alert" className="guide-note">
            {error}
          </p>
        )}
        {resources.reviewing ? (
          <>
            <p>
              {identity?.clusterName || "Current cluster"} · Namespace {ns}
            </p>
            <ResourceSettings resources={resources} />
            <p>
              New resources stay in this namespace if you cancel or remove the
              app. You’ll review the installation separately.
            </p>
          </>
        ) : current ? (
          <>
            <h3>
              {summary.title} · {profile.profile}
            </h3>
            <p>
              {summary.publisher} / {summary.repository} · Chart{" "}
              {detail.guidance?.chartVersion}{" "}
              {detail.appVersion && " · App " + detail.appVersion}
            </p>
            <dl>
              <div>
                <dt>Cluster</dt>
                <dd>{identity?.clusterName || "Current cluster"}</dd>
              </div>
              <div>
                <dt>Namespace</dt>
                <dd>{ns}</dd>
              </div>
              <div>
                <dt>Release</dt>
                <dd>{intent.name}</dd>
              </div>
              <div>
                <dt>Managed by</dt>
                <dd>{owner(current.delivery)}</dd>
              </div>
              {fields
                .filter((f) => intent.answers[f.id]?.value !== undefined)
                .map((f) => (
                  <div key={f.id}>
                    <dt>{f.label}</dt>
                    <dd>{intent.answers[f.id].value}</dd>
                  </div>
                ))}
            </dl>
            <h3>Access and storage</h3>
            <Findings
              assessment={current.assessment}
              profile={profile}
              reviewed
            />
            {profile.endpoints.some(
              (ep) => ep.protocol === "http" && ep.ports.length === 1,
            ) &&
              intent.access.every((a) => a.audience === "cluster") && (
                <p>
                  No LAN route. For private HTTP services, use a temporary local
                  port-forward after verification.
                </p>
              )}
            <dl>
              {profile.storage.map((m) => (
                <div key={m.mount}>
                  <dt>{m.purpose}</dt>
                  <dd>
                    {intent.answers[m.input]?.name} → {m.mount} ·{" "}
                    {m.readOnly ? "read-only" : "writable"}
                  </dd>
                </div>
              ))}
            </dl>
            <p>
              Retained on removal ·{" "}
              {current.retainClaims.join(", ") || "No existing claims"}
            </p>
            {current.delivery === "k3s" && (
              <p className="guide-note">
                <strong>The K3s installer uses cluster-admin.</strong>{" "}
                {profile.runtimeApiAccess
                  ? "The app requests Kubernetes API access."
                  : "The app needs no API token."}
              </p>
            )}
            {current.assessment.manifestPreview && (
              <details>
                <summary>Manifest preview</summary>
                <Manifest text={current.assessment.manifestPreview} />
              </details>
            )}
            {current.assessment.helmValuesJson && (
              <details>
                <summary>Helm values</summary>
                <CodePane
                  label="values.yaml"
                  text={stringify(
                    JSON.parse(current.assessment.helmValuesJson),
                    { lineWidth: 0 },
                  )}
                />
              </details>
            )}
            <details>
              <summary>Reviewed resources and source</summary>
              <p>Package {summary.version}</p>
              <p>{current.objects.join(", ")}</p>
              <p>Chart {current.chartDigest}</p>
              <p>Settings {current.valuesDigest}</p>
              <p>Manifest {current.renderDigest}</p>
              <p>{current.installerImage}</p>
            </details>
            <small>
              Review expires at{" "}
              {new Date(current.expiresAt).toLocaleTimeString()}
            </small>
          </>
        ) : (
          <fieldset className="guide-section helm-settings" disabled={busy}>
            <small className="helm-mobile-target">
              {identity?.clusterName || "Current cluster"} · Namespace{" "}
              {ns || "unset"} · Release {draft.name}
            </small>
            <ChartVersion detail={detail} />
            {editing ? (
              <HelmEditor
                fields={fields}
                allFields={detail.fields}
                draft={draft}
                claims={claims}
                original={editing.original}
                baseline={editing.baseline}
                settings={(live, change) => (
                  <GuidanceFields
                    profile={{ ...profile, endpoints: [] }}
                    detail={detail}
                    include={
                      new Set(
                        editable(fields)
                          .filter((f) => !managed.has(f.id))
                          .map((f) => f.id),
                      )
                    }
                    intent={live}
                    edit={change}
                    claims={claims}
                  />
                )}
                initialTab={
                  lastTab === 2 && !assessment?.manifestPreview ? 0 : lastTab
                }
                preview={assessment?.manifestPreview}
                apply={(intent, text, tab) => {
                  edit(intent);
                  setAuthored(text);
                  setLastTab(tab);
                  closeEditor();
                }}
                close={closeEditor}
              />
            ) : (
              <>
                <label>
                  Namespace
                  <input
                    readOnly={!!recover}
                    value={ns}
                    list="guide-namespaces"
                    autoCapitalize="none"
                    onChange={(e) => changeNamespace(e.target.value.trim())}
                  />
                </label>
                <datalist id="guide-namespaces">
                  {[
                    ...new Set([
                      initialNamespace(detail),
                      namespace,
                      ...(identity?.writeNamespaces ?? []),
                    ]),
                  ]
                    .filter(Boolean)
                    .map((n) => (
                      <option key={n} value={n} />
                    ))}
                </datalist>
                {ns !== initialNamespace(detail) && (
                  <small>Default namespace · {initialNamespace(detail)}</small>
                )}
                {!canWrite && (
                  <p role="alert" className="guide-note">
                    {unavailable
                      ? "Refresh the application source before continuing."
                      : !ns || !validNamespace(ns)
                        ? "Enter a valid namespace."
                        : "Installation is unavailable for your account in this namespace."}
                  </p>
                )}
                {recover && (
                  <p>
                    Recovering the previous request in {ns}. Check the settings
                    and select current volumes before reviewing again.
                  </p>
                )}
                <ResourceSettings resources={resources} key={ns} />
                {resources.error && <p role="alert">{resources.error}</p>}
                <GuidanceFields
                  include={
                    new Set(
                      fields.filter((f) => !managed.has(f.id)).map((f) => f.id),
                    )
                  }
                  profile={profile}
                  detail={detail}
                  intent={draft}
                  edit={edit}
                  claims={claims}
                />
                {canWrite &&
                  volumes.some((f) => !managed.has(f.id)) &&
                  !resources.pending &&
                  !resources.error &&
                  (storage.busy ? (
                    <p role="status">Checking volumes…</p>
                  ) : storage.error || storage.data?.state !== "available" ? (
                    <p role="alert">
                      {storage.error ||
                        "Cannot verify all claims in this namespace."}
                    </p>
                  ) : !claims.length ? (
                    <p role="alert" className="guide-note">
                      No available filesystem claims in {ns}.{" "}
                      <a
                        href={
                          "#/storage?" + new URLSearchParams({ namespace: ns })
                        }
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        View storage claims
                      </a>{" "}
                      in another tab, then return and recheck settings.
                    </p>
                  ) : (
                    !validClaims &&
                    volumes.length > 1 && (
                      <p role="status">
                        Select a separate existing volume for each required
                        mount.
                      </p>
                    )
                  ))}
                {unsupported && (
                  <p role="alert">
                    This profile has unsupported settings. Installation is
                    disabled.
                  </p>
                )}
                {draft.name.length > 53 && (
                  <p role="alert">
                    This application ID exceeds the Helm release name limit.
                  </p>
                )}
                {resources.needed && !!editable(fields).length && (
                  <small>Create the resources above to edit Helm values.</small>
                )}
                <div className="helm-secondary">
                  {(!!editable(fields).length ||
                    assessment?.helmValuesJson) && (
                    <button
                      ref={editButton}
                      disabled={
                        !canWrite ||
                        resources.needed ||
                        resources.pending ||
                        (!assessment?.helmValuesJson &&
                          editable(fields).every(
                            (f) => f.type === "existingFilesystemClaim",
                          ) &&
                          !validClaims)
                      }
                      onClick={() => {
                        const baseline = assessment?.helmValuesJson;
                        let original = baseline
                          ? stringify(JSON.parse(baseline), { lineWidth: 0 })
                          : encodeValues(fields, draft.answers);
                        if (authored) {
                          try {
                            decodeValues(
                              authored,
                              fields,
                              draft.answers,
                              claims,
                              baseline,
                            );
                            original = authored;
                          } catch {
                            /* Rebuild from current bindings. */
                          }
                        }
                        setEditing({ baseline, original });
                      }}
                    >
                      <CodeXml size={16} aria-hidden />
                      {editable(fields).length
                        ? "Edit Helm values"
                        : "View Helm values"}
                    </button>
                  )}

                  {canWrite && (
                    <button
                      onClick={() => {
                        setBinding(undefined);
                        setPlan(undefined);
                        refresh((t) => t + 1);
                      }}
                    >
                      Recheck settings
                    </button>
                  )}
                </div>
                {waiting ? (
                  <p role="status">
                    Waiting for storage. Checking again automatically…
                  </p>
                ) : assessment ? (
                  <Findings assessment={assessment} profile={profile} />
                ) : (
                  complete && (
                    <p role="status">
                      {(plan?.key === key && plan.error) ||
                        "Checking compatibility…"}
                    </p>
                  )
                )}
              </>
            )}
          </fieldset>
        )}
        {!editing && (
          <div className="guide-actions">
            {resources.needed ? (
              <button
                className="primary"
                disabled={
                  busy ||
                  !resources.ready?.reviewToken ||
                  unsupported ||
                  !supported
                }
                onClick={() =>
                  resources.reviewing
                    ? provision()
                    : resources.show(resources.ready?.reviewToken)
                }
              >
                {resources.reviewing ? "Create resources" : "Review resources"}
              </button>
            ) : current ? (
              <button
                className="primary"
                disabled={busy}
                onClick={() => confirm()}
              >
                {current.delivery === "git"
                  ? "Prepare Git proposal"
                  : "Install " + summary.title}
              </button>
            ) : (
              <button
                className="primary"
                disabled={busy || !eligible}
                onClick={preview}
              >
                Review installation
              </button>
            )}
            <button
              disabled={busy}
              onClick={() =>
                resources.reviewing
                  ? resources.show(undefined)
                  : current
                    ? setReview(undefined)
                    : returnToDetails()
              }
            >
              Back
            </button>
            <button
              disabled={busy}
              onClick={() => {
                if (window.confirm("Discard this installation draft?")) close();
              }}
            >
              Cancel
            </button>
          </div>
        )}{" "}
        {busy && (
          <p role="status">
            {current
              ? "Submitting the reviewed request…"
              : "Verifying this plan…"}
          </p>
        )}
      </article>
      {!current && !editing && !resources.reviewing && (
        <section className="guide-panel">
          <h2 className="helm-target">
            <Server size={19} aria-hidden />
            Deployment target
          </h2>
          <dl className="helm-target-list">
            <div>
              <dt>Cluster</dt>
              <dd>{identity?.clusterName || "Current cluster"}</dd>
            </div>
            <div>
              <dt>Namespace</dt>
              <dd>{ns || "Not selected"}</dd>
            </div>
            <div>
              <dt>Release</dt>
              <dd>{draft.name}</dd>
            </div>
            <div>
              <dt>Profile</dt>
              <dd>{profile.profile}</dd>
            </div>
          </dl>
          {draft.access.map((a) => (
            <p key={a.endpoint}>
              {a.endpoint} · {audiences[a.audience] || "Choose access"}
              {!supported ? " unavailable" : ""}
            </p>
          ))}
          <details>
            <summary>Requirements and permissions</summary>
            <Requirements profile={profile} />
          </details>
        </section>
      )}
    </section>
  );
}
