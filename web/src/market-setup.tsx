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
  request,
  ResponseError,
  visibleFields,
} from "./market-intent";
import { Findings, GuidanceFields, Requirements } from "./market-fields";
import { useData } from "./use-data";
import { OperationView } from "./market-operation";
import { validNamespace } from "./model";
import { AppIcon } from "./app-icon";
import { ArrowLeft } from "lucide-react";

type Setup = {
  detail: ApplicationDetail;
  identity?: Identity;
  namespace: string;
  revision: number;
  unavailable: boolean;
  close: () => void;
  remember: (op: ApplicationOperation) => void;
};
type Session = Setup & { profile: ApplicationProfileGuide; back: () => void };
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
  const [profile, pick] = useState(guidance?.profiles[0]);
  const [config, configure] = useState(false);
  const heading = useStage(String(config));
  useEffect(() => {
    if (config) return;
    const escape = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [config, close]);
  if (config && profile)
    return (
      <SetupForm {...props} profile={profile} back={() => configure(false)} />
    );
  return (
    <section className="guide-grid" aria-label="Application details">
      <article className="guide-panel">
        <div className="guide-identity">
          <AppIcon id={summary.id} />
          <div>
            <h2 ref={heading} tabIndex={-1}>
              {summary.title}
            </h2>
            <p>
              {summary.publisher} / {summary.repository} · Chart{" "}
              {guidance?.chartVersion} ·{" "}
              {summary.architectures.join(" · ").toUpperCase()}
            </p>
          </div>
        </div>
        <Steps current={0} />
        <p>{detail.description}</p>
        {guidance && guidance.profiles.length > 1 && (
          <label>
            Deployment profile
            <select
              value={profile?.profile}
              onChange={(e) =>
                pick(
                  guidance.profiles.find((p) => p.profile === e.target.value),
                )
              }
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
            disabled={!profile || props.unavailable}
            onClick={() => configure(true)}
          >
            Configure {summary.title}
          </button>
          <button onClick={close}>
            <ArrowLeft size={16} />
            Return to results
          </button>
        </div>
      </article>
      <section className="guide-panel">
        <h3>Installation target</h3>
        <p>
          {props.identity?.clusterName || "Current cluster"} /{" "}
          {initialNamespace(detail)}
        </p>
        <p>
          {guidance?.chartDefault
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
  close,
  remember,
}: Session) {
  const { summary } = detail;
  const [ns, setNs] = useState(() => initialNamespace(detail));
  const [draft, setDraft] = useState(() => initialIntent(detail, profile));
  const [tick, refresh] = useState(0);
  const [review, setReview] = useState<ApplicationReview>();
  const [op, setOp] = useState<ApplicationOperation>();
  const [recover, recoverFrom] = useState<string>();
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
        c.phase === "Bound" &&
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
  const complete =
    canWrite &&
    supported &&
    validClaims &&
    !unsupported &&
    fields.every(
      (f) =>
        !f.required || draft.answers[f.id]?.value || draft.answers[f.id]?.uid,
    ) &&
    draft.name.length <= 53;
  const intent = cleanIntent(detail.fields, draft);
  const serialized = JSON.stringify(intent);
  const url = installPath(ns);
  const key = JSON.stringify([ns, serialized, revision, tick]);
  const assessment = plan?.key === key && complete ? plan.result : undefined;
  const eligible = assessment?.state === "eligible" && !!assessment.planDigest;
  const current =
    review &&
    eligible &&
    assessment?.planDigest === review.assessment.planDigest
      ? review
      : undefined;
  const stage = useStage(current ? "review" : op ? "operation" : "setup");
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
        !busy &&
        !op &&
        !unknown &&
        !(e.target instanceof HTMLSelectElement)
      ) {
        if (review) setReview(undefined);
        else back();
      }
    }
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [review, busy, op, unknown, back]);
  function edit(next: ApplicationIntent) {
    setReview(undefined);
    setPlan(undefined);
    setError("");
    setDraft(next);
  }
  function changeNamespace(value: string) {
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
      idempotencyKey: crypto.randomUUID().replaceAll("-", ""),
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
        accepted.package.digest !== intent.package.digest ||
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
        <button onClick={close}>Return to results</button>
      </section>
    );
  return (
    <section
      className={current ? "guide-readback" : "guide-grid"}
      aria-label="Application setup"
    >
      <article className="guide-panel">
        <h2 tabIndex={-1} ref={stage}>
          {current ? "Review changes" : "Configure " + summary.title}
        </h2>
        <Steps current={current ? 2 : 1} />
        {error && (
          <p role="alert" className="guide-note">
            {error}
          </p>
        )}
        {current ? (
          <>
            <h3>
              {identity?.clusterName || "Current cluster"} / {ns} /{" "}
              {intent.name}
            </h3>
            <p>
              {summary.title} · {profile.profile} · {owner(current.delivery)}
            </p>
            <h3>Access and storage</h3>
            <Findings assessment={current.assessment} />
            {profile.endpoints.map((e) => (
              <p key={e.endpoint}>
                {e.endpoint} ·{" "}
                {e.ports
                  .map((p) => p.transport + " " + p.servicePort)
                  .join(", ")}
              </p>
            ))}
            {intent.access.every((a) => a.audience === "cluster") && (
              <p>
                Cluster only. No LAN route. Use a verified private connection to
                open setup.
              </p>
            )}
            <dl>
              {profile.storage.map((m) => (
                <div key={m.input}>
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
            <details>
              <summary>Reviewed resources and source</summary>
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
          <fieldset className="guide-section" disabled={busy}>
            <label>
              Namespace
              <input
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
            <p>
              {detail.guidance?.chartDefault
                ? "Chart default"
                : "Application default"}{" "}
              · {initialNamespace(detail)}. Choose an existing namespace.
            </p>
            {!canWrite && (
              <p role="alert" className="guide-note">
                {unavailable
                  ? "Refresh the application source before continuing."
                  : !ns || !validNamespace(ns)
                    ? "Enter a valid namespace."
                    : "Installation is unavailable for your account in this namespace."}
              </p>
            )}
            <GuidanceFields
              profile={profile}
              detail={detail}
              intent={draft}
              edit={edit}
              claims={claims}
            />
            {canWrite &&
              !!volumes.length &&
              (storage.busy ? (
                <p role="status">Checking volumes…</p>
              ) : storage.error || storage.data?.state !== "available" ? (
                <p role="alert">
                  {storage.error ||
                    "Cannot verify all claims in this namespace."}
                </p>
              ) : !claims.length ? (
                <p role="alert" className="guide-note">
                  No bound filesystem volumes. Prepare storage in {ns} before
                  continuing.
                </p>
              ) : (
                !validClaims && (
                  <p className="guide-note" role="status">
                    Select a separate existing volume for each required mount.
                  </p>
                )
              ))}
            {unsupported && (
              <p role="alert">
                This profile has unsupported settings. Installation is disabled.
              </p>
            )}
            {draft.name.length > 53 && (
              <p role="alert">
                This application ID exceeds the Helm release name limit.
              </p>
            )}
            {assessment ? (
              <Findings assessment={assessment} />
            ) : (
              complete && (
                <p role="status">
                  {(plan?.key === key && plan.error) ||
                    "Checking compatibility…"}
                </p>
              )
            )}
            {canWrite && (
              <button
                onClick={() => {
                  setPlan(undefined);
                  refresh((t) => t + 1);
                }}
              >
                Recheck settings
              </button>
            )}
          </fieldset>
        )}
        <div className="guide-actions">
          {current ? (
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
            onClick={() => (current ? setReview(undefined) : back())}
          >
            Back
          </button>
          <button disabled={busy} onClick={close}>
            Cancel
          </button>
        </div>
        {busy && (
          <p role="status">
            {current
              ? "Submitting the reviewed request…"
              : "Verifying this plan…"}
          </p>
        )}
      </article>
      {!current && (
        <section className="guide-panel">
          <h3>Installation target</h3>
          <p>
            {identity?.clusterName || "Current cluster"} /{" "}
            {ns || "Select a namespace"}
          </p>
          <p>
            {draft.name} · {profile.profile}
          </p>
          {draft.access.map((a) => (
            <p key={a.endpoint}>
              {a.endpoint} · {audiences[a.audience] || "Choose access"}
              {!supported ? " unavailable" : ""}
            </p>
          ))}
          <Requirements profile={profile} />
        </section>
      )}
    </section>
  );
}
