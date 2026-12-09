export class WorkloadValidationError extends Error {}

export async function submit<T>(url: string, body: unknown): Promise<T> {
  const response = await fetch(url, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
    },
    body: JSON.stringify(body),
  });
  const data = await response.json().catch(() => null);
  if (response.status === 400 || response.status === 422)
    throw new WorkloadValidationError(
      data?.message || "Check the form and try again.",
    );
  if (!response.ok || !data)
    throw Error(data?.message || "Request failed. Refresh before retrying.");
  return data;
}
