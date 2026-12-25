const text = (value: unknown) => typeof value === "string";
const optionalText = (value: unknown) => value === undefined || text(value);
const record = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value);

function permission(p: unknown) {
  return record(p) && text(p.group) && text(p.version) && text(p.resource) &&
    text(p.verb) && optionalText(p.kind) && record(p.columns) &&
    Object.values(p.columns).every(text);
}

function viewer(v: unknown) {
  return v === undefined || (record(v) && text(v.name) && text(v.digest) &&
    optionalText(v.version) && optionalText(v.apiVersion) && text(v.version || v.apiVersion) &&
    typeof v.enabled === "boolean" && typeof v.verified === "boolean" &&
    optionalText(v.signer) && Array.isArray(v.permissions) && v.permissions.every(permission));
}

function review(r: unknown) {
  return r === undefined || (record(r) && text(r.action) && text(r.signer) &&
    text(r.baseRevision) && text(r.targetRevision) && optionalText(r.accessNamespace) &&
    optionalText(r.accessSubject) && optionalText(r.accessRisk) &&
    viewer(r.current) && viewer(r.candidate));
}

// Older records may omit namespace or use apiVersion instead of version.
// Several outcomes can legitimately share the same request ID.
function entry(e: unknown) {
  return record(e) && text(e.action) && text(e.requestId) && text(e.actor) &&
    text(e.resource) && optionalText(e.namespace) && optionalText(e.certificateUID) &&
    text(e.time) && Number.isFinite(Date.parse(e.time)) &&
    typeof e.status === "number" && Number.isInteger(e.status) &&
    e.status >= 100 && e.status <= 599 && review(e.extension);
}

export function validActivity(page: unknown) {
  return record(page) && Array.isArray(page.items) && page.items.every(entry) &&
    (page.next === undefined || (text(page.next) && !!page.next.trim() && page.items.length > 0));
}
