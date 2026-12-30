import type { DeskPolicy, DeskStatus, RestoreReview } from "./api/generated";

type Request =
  | { type: "save"; policy: DeskPolicy }
  | { type: "backup"; remote: boolean }
  | { type: "integrity" }
  | { type: "review" }
  | { type: "apply"; ticket: string };

export type SettingsEffect = Request | { type: "read" | "reload" }
  | { type: "refresh"; policy?: DeskPolicy };
export type SettingsEvent =
  | { type: "edit"; draft: DeskPolicy }
  | { type: "reset" | "logout" | "retry" }
  | { type: "save"; revision: string }
  | Exclude<Request, { type: "save" }>
  | { type: "saved"; id: number; policy: DeskPolicy }
  | { type: "done"; id: number; message?: string }
  | { type: "reviewed"; id: number; review: RestoreReview }
  | { type: "failed"; id: number; status?: number; error: string }
  | { type: "read"; id: number; policy?: DeskPolicy };

// Tickets belong only to a successful review and the single outgoing effect.
// Pending operations retain the policy snapshot, never files or confirmation.
type Operation = Exclude<Request, { type: "apply" }> | { type: "apply" };
export type SettingsState = {
  id: number;
  draft?: DeskPolicy;
  review?: RestoreReview;
  error?: string;
  notice?: string;
} & (
  | { phase: "submitting" | "checking" | "unknown"; operation: Operation }
  | { phase: "idle" | "retired" | "saved" | "created" | "checked" | "reviewed"
      | "restored" | "rejected" | "matched" | "unchanged" | "conflict"
      | "history" | "restoreUnknown" }
);

export const initialSettings: SettingsState = { phase: "idle", id: 0 };
type Result = { state: SettingsState; effect?: SettingsEffect };

export function settingsSnapshot(
  result: { status?: number; data?: DeskStatus }, last?: DeskStatus,
) {
  if (result.status === 401 || result.status === 403) return;
  return result.data?.policy?.revision ? result.data : last;
}

export function checking(state: SettingsState) {
  return state.phase === "checking" || state.phase === "unknown";
}

export function locked(state: SettingsState) {
  return checking(state) || state.phase === "submitting" ||
    state.phase === "retired" || state.phase === "restored";
}

export function canSave(state: SettingsState, revision: string) {
  return !locked(state) && state.draft?.revision === revision;
}

function samePolicy(a: DeskPolicy, b: DeskPolicy) {
  return a.activityDays === b.activityDays && a.taskDays === b.taskDays &&
    a.backupDays === b.backupDays && a.scheduled === b.scheduled &&
    a.schedule === b.schedule;
}

// Preserve changes made after submission. Only advance the draft's base
// revision when the server confirms exactly the fields we sent.
function laterDraft(draft: DeskPolicy | undefined, sent: DeskPolicy, confirmed: DeskPolicy) {
  if (!draft || draft === sent) return;
  return draft.revision === sent.revision ? { ...draft, revision: confirmed.revision } : draft;
}

function reconcile(state: SettingsState, operation: Operation, current: DeskPolicy): SettingsState {
  const { id, draft } = state;
  if (operation.type === "backup")
    return { id, phase: "history", error: "Backup outcome unknown. Check the refreshed local history before creating another archive." };
  if (operation.type === "apply")
    return { id, phase: "restoreUnknown", error: "Restore outcome unknown. Check current settings and sign-in access before verifying the archive again." };
  if (operation.type !== "save") return state;
  if (state.error) return { id, draft, phase: "conflict", error: state.error };
  const sent = operation.policy;
  if (samePolicy(current, sent))
    return { id, phase: "matched", draft: laterDraft(draft, sent, current),
      notice: "Save outcome unknown. Current settings match your request." };
  if (!draft)
    return { id, phase: sent.revision === current.revision ? "unchanged" : "conflict",
      error: "Save outcome unknown. Check the refreshed policy before making further changes." };
  if (sent.revision === current.revision)
    return { id, draft, phase: "unchanged", error: "Save outcome unknown. The stored policy is unchanged. Review your draft before saving again." };
  return { id, draft, phase: "conflict", error: "Save outcome unknown. Settings changed. Close this draft and review the latest policy." };
}

type Pending = SettingsState & { operation: Operation };

function readback(state: Pending, error?: string): Result {
  return {
    state: { ...state, phase: "checking", id: state.id + 1, error },
    effect: { type: "read" },
  };
}

function submitted(state: Pending, event: SettingsEvent): Result {
  const { operation, id, draft } = state;
  if (event.type === "failed") {
    if (operation.type === "save" && event.status === 409)
      return readback(state, event.error);
    const uncertain = event.status === undefined || event.status === 408 || event.status >= 500;
    if (uncertain && operation.type !== "review" && operation.type !== "integrity")
      return readback(state);
    return { state: { id, draft, phase: "rejected", error: event.error } };
  }
  if (operation.type === "save" && event.type === "saved") {
    if (!event.policy?.revision || !samePolicy(event.policy, operation.policy)) return readback(state);
    return {
      state: { id, phase: "saved", draft: laterDraft(draft, operation.policy, event.policy),
        notice: "Application settings saved." },
      effect: { type: "refresh", policy: event.policy },
    };
  }
  if (operation.type === "review" && event.type === "reviewed")
    return { state: { id, phase: "reviewed", review: event.review } };
  if (event.type !== "done") return { state };
  const effect = { type: "refresh" } as const;
  switch (operation.type) {
    case "backup":
      return { state: { id, phase: "created", notice: operation.remote
        ? "Local archive created. Remote sync runs separately." : "Encrypted local archive created." }, effect };
    case "integrity":
      return { state: { id, phase: "checked", notice: event.message }, effect };
    case "apply":
      return { state: { id, phase: "restored", notice: event.message }, effect: { type: "reload" } };
    default:
      return { state };
  }
}

function observe(state: Pending, event: SettingsEvent): Result {
  if (event.type === "retry" && state.phase === "unknown") return readback(state, state.error);
  if (event.type !== "read") return { state };
  return { state: event.policy?.revision ? reconcile(state, state.operation, event.policy)
    : { ...state, phase: "unknown" } };
}

export function transition(state: SettingsState, event: SettingsEvent): Result {
  const { id, draft, phase } = state;
  const ignore = { state };
  if (phase === "retired" || ("id" in event && event.id !== id)) return ignore;
  if (event.type === "logout") return { state: { phase: "retired", id: id + 1 } };
  if (phase === "restored") return ignore;
  if (event.type === "edit") {
    if (draft) return { state: { ...state, draft: event.draft } };
    if (state.review || locked(state)) return ignore;
    return { state: { id, phase: "idle", draft: event.draft, notice: state.notice } };
  }
  if (event.type === "reset" && phase !== "submitting") {
    return { state: checking(state) ? { ...state, draft: undefined }
      : { phase: "idle", id, notice: state.notice } };
  }
  if (phase === "checking" || phase === "unknown") return observe(state, event);
  if (phase === "submitting") return submitted(state, event);

  function submit(effect: Request): Result {
    const operation = effect.type === "apply" ? { type: "apply" } as const : effect;
    return { state: { id: id + 1, draft, phase: "submitting", operation }, effect };
  }
  switch (event.type) {
    case "save":
      return draft && canSave(state, event.revision) ? submit({ type: "save", policy: draft }) : ignore;
    case "apply":
      return event.ticket && state.review?.ticket === event.ticket ? submit(event) : ignore;
    case "review":
    case "backup":
    case "integrity":
      return draft || state.review ? ignore : submit(event);
    default:
      return ignore;
  }
}
