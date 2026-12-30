import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import type { DeskPolicy, DeskResult, DeskStatus, RestoreReview } from "./api/generated";
import { DeskResponseError, deskRequest } from "./desk-profile";
import {
  canSave, checking, initialSettings, locked, settingsSnapshot, transition,
  type SettingsEvent, type SettingsState,
} from "./settings-workflow";
import { useData } from "./use-data";

export function useSettingsWorkflow(revision: number) {
  const [state, render] = useState<SettingsState>(() => ({
    ...initialSettings, notice: sessionStorage.getItem("desk.restore.notice") || "",
  }));
  const current = useRef(state);
  const lifetime = useRef<AbortController | null>(null);
  const [tick, bump] = useState(0);
  const refresh = () => bump(x => x + 1);
  const [scope, changeScope] = useState<{ id: number; last?: DeskStatus }>({ id: 0 });
  const result = useData<DeskStatus>("/api/v1/desk/settings", revision + tick, String(scope.id), 30_000);
  const data = settingsSnapshot(result, scope.last);
  // Keep the most recent authorized snapshot while a write is pending.
  // A failed poll cannot erase recovery, but denial clears both copies.
  const visible = useRef(data);
  useLayoutEffect(() => {
    visible.current = data;
    if (scope.last === data) return;
    const last = state.phase === "submitting" ? data : undefined;
    if (scope.last !== last)
      changeScope(old => old.id === scope.id ? { id: old.id, last } : old);
  }, [data, scope, state.phase]);
  const [showRemote, selectRemote] = useState(false);
  useEffect(() => {
    if (state.phase === "history") selectRemote(false);
  }, [state.phase]);

  useLayoutEffect(() => {
    sessionStorage.removeItem("desk.restore.notice");
    // The shell remounts this view on a session or permission change.
    lifetime.current = new AbortController();
    current.current = state;
    return () => {
      current.current = transition(current.current, { type: "logout" }).state;
      visible.current = undefined;
      lifetime.current?.abort();
    };
  }, []);

  const observe = useEffectEvent(() => send({ type: "read", id: scope.id, policy: result.data?.policy }));
  useEffect(() => {
    if (scope.id && !result.busy) observe();
  }, [scope.id, result.busy, result.data, result.error]);

  // Claim an effect synchronously, before React renders disabled controls.
  // Only user actions submit requests. Rendering and polling never replay them.
  function send(event: SettingsEvent, file?: File, confirm?: string) {
    const { state: next, effect } = transition(current.current, event);
    if (next === current.current) return;
    current.current = next;
    render(next);
    if (!effect) return;

    const { id } = next;
    const last = visible.current;
    const done = (result?: DeskResult) => send({ type: "done", id, message: result?.message });
    const fail = (error: unknown) => send({ type: "failed", id, error: String(error),
      status: error instanceof DeskResponseError ? error.status : undefined });
    const deadline = () => AbortSignal.any([lifetime.current!.signal, AbortSignal.timeout(30_000)]);
    switch (effect.type) {
      case "read":
        // Retain the view through errors. A pre-write poll cannot prove the outcome.
        changeScope({ id, last });
        break;
      case "refresh":
        // Reopening while the GET is pending must use the acknowledged revision.
        // Retire pre-save polls so their older result cannot replace it.
        if (effect.policy && last) changeScope({ id, last: { ...last, policy: effect.policy } });
        else refresh();
        break;
      case "reload":
        // A blocked browser store must not prevent the post-restore sign-in check.
        try { sessionStorage.setItem("desk.restore.notice", next.notice || ""); } catch {}
        location.reload();
        break;
      case "save":
        deskRequest<DeskPolicy>("settings", "PUT", effect.policy, {}, deadline())
          .then(policy => send({ type: "saved", id, policy }), fail);
        break;
      case "backup":
        deskRequest("backups", "POST", undefined, {}, deadline()).then(() => done(), fail);
        break;
      case "integrity":
        deskRequest<DeskResult>("check", "POST", undefined, {}, deadline()).then(done, fail);
        break;
      case "review":
        deskRequest<RestoreReview>("restore/review", "POST", file, {}, deadline())
          .then(review => send({ type: "reviewed", id, review }), fail);
        break;
      case "apply":
        deskRequest<DeskResult>("restore/apply", "POST", file, {
          "X-Desk-Review": effect.ticket, "X-Desk-Confirm": confirm ?? "",
        }, deadline()).then(done, fail);
        break;
    }
  }

  return {
    state, send, data, result, refresh, showRemote, selectRemote,
    checking: checking(state), locked: locked(state),
    saveEnabled: !!data && canSave(state, data.policy.revision),
  };
}
