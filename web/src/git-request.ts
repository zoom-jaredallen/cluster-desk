export async function post<T>(
  url: string,
  body: unknown,
  uid?: string,
): Promise<T> {
  const r = await fetch(url, {
    method: "POST",
    cache: "no-store",
    redirect: "error",
    signal: AbortSignal.timeout(35000),
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
      ...(uid ? { "X-ClusterDesk-VM-UID": uid } : {}),
    },
    body: JSON.stringify(body),
  }).catch(() => {
    throw Error("Outcome unknown. Check the repository before trying again.");
  });
  if (!r.ok) {
    const e = await r.json().catch(() => ({}));
    throw Error(
      e.message ||
        "Git request failed. Check repository history before retrying.",
    );
  }
  return r.json();
}
