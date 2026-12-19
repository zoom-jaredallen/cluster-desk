import { requestJSON } from "./json-request";

export class WorkloadValidationError extends Error {}

export function submit<T>(url: string, body: unknown): Promise<T> {
  return requestJSON<T>(url, {
    method: "POST",
    body,
    failure(status, message) {
      if (status === 400 || status === 422)
        return new WorkloadValidationError(message || "Check the form and try again.");
      return Error(message || "Request failed. Refresh before retrying.");
    },
  });
}
