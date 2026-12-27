import type {
  NamespaceProfile, NamespaceSetupRequest, NamespaceSetupResult, NamespaceSetupRow,
} from "./api/generated";

export function compareRows(profile: NamespaceProfile, current: NamespaceSetupRow[], overrides: Record<string, string>): NamespaceSetupRow[] {
  const values = [
    ...Object.entries(profile.quota),
    ...Object.entries(profile.defaultRequest ?? {}).map(([key, value]) => ["defaultRequest." + key, value]),
    ...Object.entries(profile.defaultLimit ?? {}).map(([key, value]) => ["defaultLimit." + key, value]),
  ];
  return values.map(([key, value]) => {
    const row = current.find(r => r.key === key);
    const proposed = overrides[key] ?? value;
    return { ...row, key, proposed, remaining: row?.proposed === proposed ? row.remaining : undefined };
  });
}

export function quotaEffect(row: NamespaceSetupRow, parseGiB: (value: string) => number | null) {
  const count = row.key === "services.loadbalancers";
  const cpu = row.key === "requests.cpu";
  if (count && /^0+$/.test(row.proposed)) return "Blocked";
  const used = parseGiB(row.used ?? "");
  const proposed = parseGiB(row.proposed);
  if (used === null || proposed === null) return "Unknown";
  const delta = proposed - used;
  const value = Math.abs(delta) * (count || cpu ? 1024 ** 3 : 1);
  const unit = count ? "" : cpu ? " CPU" : " GiB";
  return Number(value.toPrecision(5)) + unit + (delta < 0 ? " over" : " left");
}

export function confirmedRequest(request: NamespaceSetupRequest, result: NamespaceSetupResult): NamespaceSetupRequest | undefined {
  if (!result.requestId || !result.token || !result.expires || result.namespace !== request.namespace ||
      result.profileId !== request.profileId || result.version !== request.version ||
      result.uid !== request.uid || result.state !== (request.uid ? "review" : "create")) return;
  return { ...request, confirm: { name: request.namespace, token: result.token, expires: result.expires } };
}

// The receipt owns the reviewed overrides. Never replay a draft or a confirmation on resume.
export function resumeRequest(result: NamespaceSetupResult, target: { namespace: string; uid: string }, rollback = false): NamespaceSetupRequest | undefined {
  if (!result.requestId || !result.uid || result.uid !== target.uid || result.namespace !== target.namespace ||
      (rollback ? !result.canRollback : !["created", "incomplete"].includes(result.state))) return;
  return {
    namespace: target.namespace, uid: target.uid, profileId: result.profileId, version: result.version,
    requestId: result.requestId, ...(rollback && { rollback: true }),
  };
}
