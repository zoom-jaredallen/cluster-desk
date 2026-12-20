import { requestJSON } from "./json-request";

export async function post<T>(
  url: string,
  body: unknown,
  uid?: string,
): Promise<T> {
  return requestJSON<T>(url, {
    method: "POST", body, vmUID: uid, timeoutMs: 35_000,
    failure: (_, message) => Error(
      message || "Git request failed. Check repository history before retrying.",
    ),
  });
}
