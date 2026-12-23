// Use this transport for ordinary one-response JSON requests. Keep sign-in,
// console tickets, binary transfers (including desk profiles and Longhorn),
// upload polling and UID-bound deletion on their protocol-specific clients.
// VM creation/operations and viewer/package reviews still own their conflict,
// identity and confirmation handling. Preserve those contracts before moving them.
type Options = {
  method: "GET" | "POST" | "PATCH" | "DELETE";
  vmUID?: string;
  timeoutMs?: number;
  body?: unknown;
  signal?: AbortSignal;
  failure: (status: number, message: string) => Error;
};

export function errorMessage(data: unknown): string {
  if (!data || typeof data !== "object") return "";
  const nested = "error" in data ? data.error : undefined;
  const message = "message" in data ? data.message : undefined;
  const detail = nested && typeof nested === "object" && "message" in nested
    ? nested.message : nested;
  for (const value of [message, detail]) {
    if (typeof value === "string" && value.trim()) return value;
  }
  return "";
}

// Workflows can replace this fallback with their own recovery instructions.
export class ExchangeUnavailable extends Error {}

function unavailable(read: boolean, reason: string) {
  return new ExchangeUnavailable(read
    ? reason + " Refresh to try again."
    : reason + " Outcome unknown. Refresh and check the result before retrying.");
}

// Single attempt. A lost response does not mean the change failed.
async function exchange(url: string, options: Options, acknowledgement: boolean) {
  const { method, body, signal, failure } = options;
  signal?.throwIfAborted();
  const deadline = AbortSignal.timeout(options.timeoutMs ?? 30_000);
  const read = method === "GET";
  const init: RequestInit = {
    method,
    credentials: "same-origin",
    cache: "no-store",
    redirect: "error",
    signal: signal ? AbortSignal.any([signal, deadline]) : deadline,
    headers: {
      Accept: "application/json",
      ...(options.vmUID !== undefined && { "X-ClusterDesk-VM-UID": options.vmUID }),
      ...(!read && { "Content-Type": "application/json", "X-ClusterDesk-Request": "1" }),
    },
    body: read ? undefined : JSON.stringify(body),
  };
  let response: Response;
  let data: unknown;
  try {
    response = await fetch(url, init);
    signal?.throwIfAborted();
    deadline.throwIfAborted();
    if (response.status === 401)
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    if (response.ok && acknowledgement) {
      await response.body?.cancel().catch(() => {});
      return;
    }
    data = await response.json().catch(() => null);
    signal?.throwIfAborted();
    deadline.throwIfAborted();
  } catch {
    signal?.throwIfAborted();
    throw unavailable(read, deadline.aborted ? "Request timed out." : "Connection failed.");
  }
  if (!response.ok) throw failure(response.status, errorMessage(data));
  if (!data || typeof data !== "object" || Array.isArray(data))
    throw unavailable(read, "The server returned an invalid response.");
  return { status: response.status, data };
}

// Callers that need a result must never accept an empty success response.
export async function requestJSON<T>(url: string, options: Options): Promise<T> {
  return (await requestJSONWithStatus<T>(url, options)).data;
}

// Review and confirmation can share a path while requiring different success codes.
export async function requestJSONWithStatus<T>(url: string, options: Options) {
  return await exchange(url, options, false) as { status: number; data: T };
}

export async function sendChange(
  url: string,
  options: Options & { method: "POST" | "PATCH" | "DELETE" },
): Promise<void> {
  await exchange(url, options, true);
}
