import { APIVersion, projections, schema, type Manifest } from "./contract.ts";
export {
  APIVersion,
  projections,
  schema,
  type Manifest,
  type Projection,
  type Resource,
} from "./contract.ts";

const reserved = new Set([
  "dashboard",
  "nodes",
  "vms",
  "disks",
  "marketplace",
  "workloads",
  "certificates",
  "gitops",
]);

function objectKeys(value: object, path: string, allowed?: readonly string[]) {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new TypeError(path + " must be an object");
  const keys = Object.keys(value);
  if (allowed) {
    for (const key of keys) {
      if (!allowed.includes(key))
        throw new TypeError(path + "." + key + " is not supported");
    }
  }
  return keys;
}

function field(value: string, path: string, pattern: string, max = 63) {
  if (
    typeof value !== "string" ||
    value.length > max ||
    !new RegExp(pattern).test(value)
  )
    throw new TypeError("Invalid " + path);
}

// Authoring feedback for typed objects. Only the host/CLI can validate raw
// bytes and detect duplicate JSON keys before a package is signed or loaded.
function validate(m: Manifest) {
  objectKeys(m, "viewer", schema.required);
  if (m.apiVersion !== APIVersion) throw new TypeError("Invalid apiVersion");
  const { name, version, resources } = schema.properties;
  field(m.name, "name", name.pattern);
  if (reserved.has(m.name)) throw new TypeError("Reserved viewer name");
  field(m.version, "version", version.pattern, version.maxLength);
  if (
    !Array.isArray(m.resources) ||
    m.resources.length < resources.minItems ||
    m.resources.length > resources.maxItems
  )
    throw new TypeError("Invalid resources count");

  const seen = new Set<string>();
  const rule = resources.items.properties;
  for (const [i, r] of m.resources.entries()) {
    const path = "resources[" + i + "]";
    objectKeys(r, path, Object.keys(rule));
    field(r.group, path + ".group", rule.group.pattern, rule.group.maxLength);
    field(r.version, path + ".version", rule.version.pattern);
    field(r.kind, path + ".kind", rule.kind.pattern);
    if (r.listKind !== undefined) {
      field(r.listKind, path + ".listKind", rule.listKind.pattern);
      if (r.listKind === r.kind) throw new TypeError("Use a distinct " + path + ".listKind");
    }
    field(r.resource, path + ".resource", rule.resource.pattern);
    if (new RegExp(rule.kind.not.pattern).test(r.kind))
      throw new TypeError("Reserved " + path + ".kind");
    if (r.resource === rule.resource.not.const)
      throw new TypeError("Reserved " + path + ".resource");
    const id = [r.group, r.version, r.resource].join("/");
    if (seen.has(id)) throw new TypeError("Repeated API at " + path);
    seen.add(id);
    const keys = objectKeys(r.columns, path + ".columns");
    if (
      keys.length < rule.columns.minProperties ||
      keys.length > rule.columns.maxProperties
    )
      throw new TypeError("Invalid " + path + ".columns count");
    for (const key of keys) {
      const location = path + ".columns." + key;
      field(key, location, rule.columns.propertyNames.pattern);
      if (!projections.includes(r.columns[key]))
        throw new TypeError("Unsupported projection at " + location);
    }
  }
}

export function defineViewer(input: Omit<Manifest, "apiVersion">): Manifest {
  const manifest: Manifest = { apiVersion: APIVersion, ...input };
  validate(manifest);
  return manifest;
}

export function encode(manifest: Manifest): Uint8Array<ArrayBuffer> {
  validate(manifest);
  const bytes = new TextEncoder().encode(
    JSON.stringify(manifest, null, 2) + "\n",
  );
  if (bytes.length > 65536) throw new RangeError("Manifest exceeds 64 KiB");
  return bytes;
}

export function requirements(manifest: Manifest) {
  validate(manifest);
  return manifest.resources.map(({ group, version, resource, kind }) => ({
    group,
    version,
    resource,
    kind,
    verb: "list" as const,
    scope: "namespaced" as const,
  }));
}

// Verify only the signature. Never derive trust from a key in the package.
export async function verifySignature(
  data: Uint8Array<ArrayBuffer>,
  signature: string,
  trusted: CryptoKey,
): Promise<boolean> {
  if (
    data.length > 65536 ||
    signature.length > 256 ||
    trusted.type !== "public" ||
    trusted.algorithm.name !== "Ed25519"
  )
    return false;
  const encoded = signature.trim().replace(/[\r\n]/g, "");
  if (!/^[a-zA-Z0-9+/]{86}==$/.test(encoded)) return false;
  const raw = atob(encoded);
  if (btoa(raw) !== encoded) return false;
  return crypto.subtle.verify(
    "Ed25519",
    trusted,
    Uint8Array.from(raw, (ch) => ch.charCodeAt(0)),
    data,
  );
}
export type {
  PackageKind,
  PackageDescriptor,
  RepositoryIndex,
} from "./marketplace.ts";
