type Options = {
  method: "GET" | "POST";
  body?: unknown;
  signal?: AbortSignal;
  failure: (status: number, message: string) => Error;
};

function errorMessage(data: unknown): string {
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

function unavailable(read: boolean, reason: string) {
  return Error(read
    ? reason + " Refresh to try again."
    : reason + " Outcome unknown. Refresh and check the result before retrying.");
}

// Single attempt. A lost response does not mean the change failed.
export async function requestJSON<T>(url: string, options: Options): Promise<T> {
  const { method, body, signal, failure } = options;
  signal?.throwIfAborted();
  const deadline = AbortSignal.timeout(30_000);
  const read = method === "GET";
  const init: RequestInit = {
    method,
    credentials: "same-origin",
    cache: "no-store",
    redirect: "error",
    signal: signal ? AbortSignal.any([signal, deadline]) : deadline,
    headers: read
      ? { Accept: "application/json" }
      : { "Content-Type": "application/json", "X-ClusterDesk-Request": "1" },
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
  return data as T;
}
