import type {
  ImageDeploymentDraftV1 as Draft,
  TemplateDefaults as Defaults,
  ImageHTTPProbe,
} from "./api/generated";
function probe(p?: ImageHTTPProbe) {
  if (p)
    return {
      path: p.path,
      port: p.port,
      initialDelaySeconds: p.initialDelaySeconds,
      periodSeconds: p.periodSeconds,
    };
}
export function safeDefaults(
  d: Draft,
  storageClass = "",
  askHostname = false,
  requirements?: Pick<Defaults, "askHostname" | "requiresPullSecret">,
): Defaults {
  return {
    image: d.image,
    replicas: d.replicas,
    architecture: d.architecture || undefined,
    workersOnly: d.workersOnly,
    cpuRequest: d.cpuRequest,
    memoryRequest: d.memoryRequest,
    cpuLimit: d.cpuLimit || undefined,
    memoryLimit: d.memoryLimit || undefined,
    ports: [...d.ports],
    servicePort: d.servicePort,
    targetPort: d.targetPort,
    readiness: probe(d.readiness),
    liveness: probe(d.liveness),
    volumes: d.mounts.map(({ mountPath, readOnly }) => ({
      mountPath,
      readOnly,
    })),
    variables: d.environment.map(({ name, kind }) => ({ name, kind })),
    requiresPullSecret: !!d.pullSecret || !!requirements?.requiresPullSecret,
    storageClass: storageClass || undefined,
    askHostname: askHostname || !!requirements?.askHostname,
  };
}
export function restoreDefaults(t: Defaults, namespace: string): Draft {
  return {
    namespace,
    name: "",
    image: t.image,
    replicas: t.replicas,
    architecture: t.architecture,
    workersOnly: t.workersOnly,
    cpuRequest: t.cpuRequest,
    memoryRequest: t.memoryRequest,
    cpuLimit: t.cpuLimit,
    memoryLimit: t.memoryLimit,
    environment: t.variables.map(({ name, kind }) => ({
      name,
      kind,
      source: "",
      key: "",
    })),
    mounts: t.volumes.map(({ mountPath, readOnly }) => ({
      mountPath,
      readOnly,
      claim: "",
    })),
    ports: [...t.ports],
    servicePort: t.servicePort,
    targetPort: t.targetPort,
    readiness: probe(t.readiness),
    liveness: probe(t.liveness),
  };
}
export function exportDefaults(t: Defaults) {
  return JSON.stringify({ schemaVersion: 1, defaults: t }, null, 2);
}
const keys = (v: unknown, allowed: string[]) =>
  !!v &&
  typeof v === "object" &&
  !Array.isArray(v) &&
  Object.keys(v).every((k) => allowed.includes(k));
const bounded = (v: unknown) =>
  typeof v === "string" &&
  v.length > 0 &&
  v.length <= 256 &&
  !/[\x00-\x1f]/.test(v);
const port = (v: number) => Number.isInteger(v) && v >= 1 && v <= 65535;
export function validTemplatePorts(d: Defaults | Draft) {
  return Array.isArray(d.ports) && d.ports.length <= 32 && d.ports.every(port) &&
    ((d.servicePort === undefined && d.targetPort === undefined) ||
      (port(d.servicePort!) && d.ports.includes(d.targetPort!))) &&
    [d.readiness, d.liveness].every((p) => !p || d.ports.includes(p.port));
}
export function readDefaults(text: string): Defaults {
  const bad = Error(
    "Choose a version 1 template with a pinned image and supported fields.",
  );
  if (text.length > 16384) throw bad;
  let file;
  try {
    file = JSON.parse(text);
  } catch {
    throw bad;
  }
  if (!keys(file, ["schemaVersion", "defaults"]) || file.schemaVersion !== 1)
    throw bad;
  const d: Defaults = file.defaults;
  if (
    !keys(d, [
      "image",
      "replicas",
      "architecture",
      "workersOnly",
      "cpuRequest",
      "memoryRequest",
      "cpuLimit",
      "memoryLimit",
      "ports",
      "servicePort",
      "targetPort",
      "readiness",
      "liveness",
      "volumes",
      "variables",
      "requiresPullSecret",
      "storageClass",
      "askHostname",
    ]) ||
    !bounded(d.image) ||
    !/^([a-z0-9.-]+(:\d+)?\/)?[a-z0-9._/-]+@sha256:[a-f0-9]{64}$/.test(
      d.image,
    ) ||
    !Number.isInteger(d.replicas) ||
    d.replicas < 1 ||
    d.replicas > 1000 ||
    ![undefined, "arm64", "amd64"].includes(d.architecture) ||
    (d.workersOnly !== undefined && typeof d.workersOnly !== "boolean") ||
    typeof d.requiresPullSecret !== "boolean" ||
    typeof d.askHostname !== "boolean" ||
    !bounded(d.cpuRequest) ||
    !bounded(d.memoryRequest) ||
    [d.cpuLimit, d.memoryLimit, d.storageClass].some(
      (v) => v !== undefined && !bounded(v),
    ) ||
    !validTemplatePorts(d) ||
    !Array.isArray(d.variables) ||
    d.variables.length > 64 ||
    !d.variables.every(
      (v) =>
        keys(v, ["name", "kind"]) &&
        bounded(v.name) &&
        ["Secret", "ConfigMap"].includes(v.kind),
    ) ||
    !Array.isArray(d.volumes) ||
    d.volumes.length > 16 ||
    !d.volumes.every(
      (v) =>
        keys(v, ["mountPath", "readOnly"]) &&
        bounded(v.mountPath) &&
        v.mountPath.startsWith("/") &&
        typeof v.readOnly === "boolean",
    ) ||
    [d.readiness, d.liveness].some(
      (p) =>
        p !== undefined &&
        (!keys(p, ["path", "port", "initialDelaySeconds", "periodSeconds"]) ||
          !bounded(p.path) ||
          !p.path.startsWith("/") ||
          p.path.startsWith("//") ||
          /[?#]/.test(p.path) ||
          !Number.isInteger(p.periodSeconds) ||
          p.periodSeconds < 1 ||
          !Number.isInteger(p.initialDelaySeconds) ||
          p.initialDelaySeconds < 0),
    )
  )
    throw bad;
  return d;
}
