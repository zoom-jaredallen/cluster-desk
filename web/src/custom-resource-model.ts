import type { CustomResourceInstance, CustomResourceList, CustomResourceType } from "./api/generated";

export const definitionKey = (type: CustomResourceType) => type.resource + "." + type.group;

export function resourceSelection(types: CustomResourceType[], namespace: string, params: URLSearchParams) {
  const scope = params.get("crScope") === namespace;
  const requested = scope && types.find((type) => definitionKey(type) === params.get("crType"));
  const type = requested || types[0];
  const candidate = params.get("crVersion");
  const valid = requested && candidate && requested.versions.includes(candidate);
  const version = valid ? candidate : type?.preferredVersion;
  const name = params.get("crName");
  const uid = params.get("crUID");
  const identity = /^[a-z0-9][a-z0-9.-]{0,252}$/;
  const item = valid && name && uid && identity.test(name) && identity.test(uid) ? { name, uid } : undefined;
  return { type, version, item, changed: !!(scope && params.has("crType") && !valid) };
}

// The server binds each continuation to a version and namespace. Refuse to
// splice a changed or repeated instance into a previously observed page.
export function appendInstances(previous: CustomResourceList | undefined, page: CustomResourceList, version: string) {
  if (page.nextCursor && page.nextCursor === previous?.nextCursor) return;
  const items = [...(previous?.items ?? [])];
  const names = new Set(items.map((row) => row.name));
  const ids = new Set(items.map((row) => row.uid));
  for (const row of page.items) {
    if (row.version !== version || names.has(row.name) || ids.has(row.uid)) return;
    names.add(row.name);
    ids.add(row.uid);
    items.push(row);
  }
  return { ...page, items, total: previous?.total ?? page.total };
}

export function conditionLabel(row: CustomResourceInstance) {
  const ready = row.conditions.find((condition) => condition.type === "Ready");
  if (ready) return ready.status === "True" ? "Ready" : ready.status === "False" ? "Not ready" : "Readiness unknown";
  const first = row.conditions[0];
  return first ? first.type + " · " + first.status : "Metadata only";
}
