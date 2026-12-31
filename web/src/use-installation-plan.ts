import { useEffect, useState } from "react";
import type { ApplicationAssessment, ApplicationDetail, ApplicationIntent, ApplicationProfileGuide, Identity, StorageClaimList } from "./api/generated";
import { allowed, cleanIntent, installPath, request, visibleFields } from "./market-intent";
import { validNamespace } from "./model";
import { useData } from "./use-data";
import { message } from "./market-submission";
import { reviewState, type InstallState, type InstallEvent } from "./market-review-state";
import { useResources } from "./market-resources";

type PlanInputs = {
  detail: ApplicationDetail;
  identity?: Identity;
  profile: ApplicationProfileGuide;
  revision: number;
  unavailable: boolean;
  state: InstallState;
  dispatch: (event: InstallEvent) => void;
  editing: boolean;
  pendingEdit: { current: boolean };
};

function useClaims(fields: ApplicationDetail["fields"], draft: ApplicationIntent, ns: string, revision: number, enabled: boolean) {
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
    enabled && volumes.length
      ? "/api/v1/storage/claims?" + new URLSearchParams({ namespace: ns })
      : "",
    revision,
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
  return { volumes, claims, validClaims, unsupported, storage };
}

export function useInstallationPlan({
  detail, identity, profile, revision, unavailable, state, dispatch, editing, pendingEdit,
}: PlanInputs) {
  const { ns, draft, recover, tick, phase, plan } = state;
  const { review, op, unknown, busy } = installProgress(phase);
  const canWrite =
    !!ns && validNamespace(ns) && allowed(identity, ns) && !unavailable;
  const fields = visibleFields(detail.fields, draft);
  const { volumes, claims, validClaims, unsupported, storage } = useClaims(
    fields, draft, ns, revision + tick, canWrite && !op,
  );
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
    const answers = { ...draft.answers };
    for (const c of claims) answers[c.id] = { name: c.name, uid: c.uid };
    dispatch({ type: "adopt", expected: draft, draft: { ...draft, answers } });
  }, [resources.ready, draft, editing, busy]);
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
  const { assessment, eligible, current } = reviewState(
    key, complete, plan, review, recover, Date.now(),
  );
  const { waiting, setBinding } = usePendingClaim(
    resources, claims, !eligible && !editing && !review && !op && !unknown && !busy, dispatch,
  );
  useAssessment({
    enabled: complete && !op && !unknown && !review, key, url, serialized, pendingEdit, dispatch,
  });
  useExpiry(!!review && !busy, current?.expiresAt, dispatch);
  return {
    review, op, unknown, busy, canWrite, fields, resources, managed, claims, volumes,
    intent, serialized, url, complete, current, assessment, eligible, key, setBinding, waiting,
    storage, supported, unsupported, validClaims,
  };
}

function usePendingClaim(
  resources: ReturnType<typeof useResources>, claims: ReturnType<typeof useClaims>["claims"],
  enabled: boolean, dispatch: PlanInputs["dispatch"],
) {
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
  const waiting = enabled && !!pendingClaim && attempt < 8;
  useEffect(() => {
    if (!waiting || !pendingClaim) return;
    const timer = setTimeout(
      () => {
        setBinding({ uid: pendingClaim.uid, attempt: attempt + 1 });
        dispatch({ type: "refresh" });
      },
      Math.min(3000 * (attempt + 1), 12000),
    );
    return () => clearTimeout(timer);
  }, [waiting, pendingClaim?.uid, attempt]);
  return { waiting, setBinding };
}

function useAssessment({ enabled, key, url, serialized, pendingEdit, dispatch }:
  Pick<PlanInputs, "pendingEdit" | "dispatch"> & { enabled: boolean; key: string; url: string; serialized: string }
) {
  useEffect(() => {
    if (!enabled) return;
    // Keep local validation immediate. Wait for a pause between edits before
    // reading live cluster state, and discard any superseded assessment.
    const controller = new AbortController();
    const timer = setTimeout(() => {
      pendingEdit.current = false;
      request<ApplicationAssessment>(
        url + "/plan",
        JSON.parse(serialized),
        controller.signal,
      )
        .then((result) => {
          if (!controller.signal.aborted) dispatch({ type: "assessed", plan: { key, result } });
        })
        .catch((err) => {
          if (!controller.signal.aborted)
            dispatch({ type: "assessed", plan: { key, error: message(err) } });
        });
    }, pendingEdit.current ? 450 : 200);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [key, url, serialized, enabled, pendingEdit, dispatch]);
}

function useExpiry(active: boolean, expiresAt: string | undefined, dispatch: PlanInputs["dispatch"]) {
  useEffect(() => {
    if (!active) return;
    const invalidate = () => dispatch({ type: "expire" });
    if (!expiresAt) {
      invalidate();
      return;
    }
    const timer = setTimeout(invalidate, Math.max(0, Date.parse(expiresAt) - Date.now()));
    return () => clearTimeout(timer);
  }, [active, expiresAt, dispatch]);
}

function installProgress(phase: InstallState["phase"]) {
  const review = "review" in phase ? phase.review : undefined;
  const op = phase.kind === "operation" ? phase.operation : undefined;
  const unknown = phase.kind === "unknown" || phase.kind === "checking" ? phase.body : undefined;
  const busy = phase.kind === "provisioning" || phase.kind === "previewing" ||
    phase.kind === "confirming" || phase.kind === "checking";
  return { review, op, unknown, busy };
}
