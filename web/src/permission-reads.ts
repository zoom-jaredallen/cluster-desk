import type { PermissionDecision } from "./api/generated";

// A console owns one pool per effective identity. Share only in-flight
// observations. The last subscriber cancels the request on navigation.
export function permissionReads() {
  type Pending = {
    controller: AbortController;
    result: Promise<PermissionDecision>;
    listeners: number;
  };
  const pending = new Map<string, Pending>();
  return (url: string) => {
    let current = pending.get(url);
    if (!current) {
      const controller = new AbortController();
      const result = read(url, controller.signal).finally(() => {
        if (pending.get(url)?.controller === controller) pending.delete(url);
      });
      current = { controller, result, listeners: 0 };
      pending.set(url, current);
    }
    const request = current;
    request.listeners++;
    return {
      result: request.result,
      release() {
        if (--request.listeners === 0 && pending.get(url) === request) {
          pending.delete(url);
          request.controller.abort();
        }
      },
    };
  };
}

async function read(url: string, signal: AbortSignal): Promise<PermissionDecision> {
  try {
    const res = await fetch(url, {
      signal: AbortSignal.any([signal, AbortSignal.timeout(12000)]),
      cache: "no-store",
      redirect: "error",
    });
    if (res.status === 401 && !signal.aborted)
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    if (res.ok) {
      const decision = await res.json();
      if (typeof decision?.reason === "string" && typeof decision.allowed === "boolean")
        return decision;
    }
  } catch {
    // Unknown is never an affirmative permission decision.
  }
  return {
    state: "unknown",
    allowed: false,
    reason: "Could not verify permission for this action.",
  };
}
