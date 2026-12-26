import { parseAllDocuments, stringify } from "yaml";
import type {
  ImageDeploymentDraftV1 as Draft,
  ImageHTTPProbe,
} from "./api/generated";

export const digestPattern = /^sha256:[a-f0-9]{64}$/;
export function parseReference(text: string) {
  const match =
    /^([a-z0-9.-]+(?::[0-9]{1,5})?)\/([a-z0-9._/-]+)(?:@((?:sha256:)[a-f0-9]{64})|:([\w.-]{1,128}))$/.exec(
      text,
    );
  if (match)
    return {
      host: match[1],
      repository: match[2],
      reference: match[3] || match[4],
    };
}
// OCI tags have no default ordering. Compare only complete numeric releases
// with the same spelling convention within one repository.
export function higherRelease(selected: string, candidate: string) {
  const release = /^(v?)(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
  const a = release.exec(selected),
    b = release.exec(candidate);
  if (!a || !b || a[1] !== b[1]) return false;
  for (let i = 2; i <= 4; i++)
    if (a[i] !== b[i]) return BigInt(b[i]) > BigInt(a[i]);
  return false;
}
export function imageName(image: string) {
  return image
    .split("/")
    .at(-1)!
    .split(/[:@]/)[0]
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, "-")
    .slice(0, 52)
    .replace(/^-+|-+$/g, "");
}
export function initialDraft(namespace: string): Draft {
  return {
    namespace,
    name: "",
    image: "",
    replicas: 1,
    cpuRequest: "100m",
    memoryRequest: "128Mi",
    environment: [],
    mounts: [],
    ports: [],
  };
}
const http = (probe?: ImageHTTPProbe) =>
  probe && {
    httpGet: { path: probe.path, port: probe.port },
    initialDelaySeconds: probe.initialDelaySeconds,
    periodSeconds: probe.periodSeconds,
  };
const roles = ["control-plane", "master"].map((role) => ({
  key: "node-role.kubernetes.io/" + role,
  operator: "DoesNotExist",
}));
function resources(d: Draft) {
  const selector = { "clusterdesk.local/workload": "deployment-" + d.name };
  const labels = { "app.kubernetes.io/name": d.name, ...selector };
  const metadata = { name: d.name, namespace: d.namespace, labels };
  const container = {
    name: "main",
    image: d.image,
    command: d.command,
    args: d.args,
    ports: d.ports.length
      ? d.ports.map((containerPort) => ({ containerPort, protocol: "TCP" }))
      : undefined,
    env: d.environment.length
      ? d.environment.map((e) => ({
          name: e.name,
          valueFrom: {
            [e.kind === "Secret" ? "secretKeyRef" : "configMapKeyRef"]: {
              name: e.source,
              key: e.key,
            },
          },
        }))
      : undefined,
    resources: {
      requests: { cpu: d.cpuRequest, memory: d.memoryRequest },
      limits:
        d.cpuLimit || d.memoryLimit
          ? { cpu: d.cpuLimit || undefined, memory: d.memoryLimit || undefined }
          : undefined,
    },
    readinessProbe: http(d.readiness),
    livenessProbe: http(d.liveness),
    volumeMounts: d.mounts.length
      ? d.mounts.map((v, i) => ({
          name: "claim-" + i,
          mountPath: v.mountPath,
          readOnly: v.readOnly,
        }))
      : undefined,
    securityContext: {
      allowPrivilegeEscalation: false,
      seccompProfile: { type: "RuntimeDefault" },
    },
  };
  const pod = {
    automountServiceAccountToken: false,
    tolerations: d.tolerations?.length ? d.tolerations : undefined,
    nodeSelector: d.architecture
      ? { "kubernetes.io/arch": d.architecture }
      : undefined,
    affinity: d.workersOnly
      ? {
          nodeAffinity: {
            requiredDuringSchedulingIgnoredDuringExecution: {
              nodeSelectorTerms: [{ matchExpressions: roles }],
            },
          },
        }
      : undefined,
    imagePullSecrets: d.pullSecret ? [{ name: d.pullSecret }] : undefined,
    containers: [container],
    volumes: d.mounts.length
      ? d.mounts.map((v, i) => ({
          name: "claim-" + i,
          persistentVolumeClaim: { claimName: v.claim, readOnly: v.readOnly },
        }))
      : undefined,
  };
  const deployment = {
    apiVersion: "apps/v1",
    kind: "Deployment",
    metadata,
    spec: {
      replicas: d.replicas,
      selector: { matchLabels: selector },
      template: { metadata: { labels }, spec: pod },
    },
  };
  const service = {
    apiVersion: "v1",
    kind: "Service",
    metadata: {
      ...metadata,
      labels: { ...labels, "app.kubernetes.io/managed-by": "cluster-desk" },
    },
    spec: {
      type: "ClusterIP",
      selector,
      ports: [
        { protocol: "TCP", port: d.servicePort, targetPort: d.targetPort },
      ],
    },
  };
  return d.servicePort ? [deployment, service] : [deployment];
}
export function manifest(d: Draft) {
  return resources(d)
    .map((o) =>
      stringify(o, { aliasDuplicateObjects: false, lineWidth: 0, indent: 2 }),
    )
    .join("---\n");
}

// Compare the supplied objects to the exact round trip. Unsupported fields,
// changed ownership and additional documents must never silently disappear.
function sameShape(value: unknown, expected: unknown, at: string) {
  if (value === expected) return;
  if (
    value &&
    expected &&
    typeof value === "object" &&
    typeof expected === "object" &&
    Array.isArray(value) === Array.isArray(expected)
  ) {
    for (const key of new Set([
      ...Object.keys(value),
      ...Object.keys(expected),
    ])) {
      if (!Object.hasOwn(value, key) || !Object.hasOwn(expected, key))
        throw Error("Missing or unsupported field at " + at + "." + key + ".");
      sameShape(
        Reflect.get(value, key),
        Reflect.get(expected, key),
        at + "." + key,
      );
    }
    return;
  }
  throw Error(
    "Check " +
      at +
      ". This field must match the supported Deployment or private Service.",
  );
}
export function formatManifest(text: string, previous: Draft) {
  parseManifest(text, previous);
  return parseAllDocuments(text)
    .map((doc) => doc.toString({ indent: 2, lineWidth: 0 }))
    .join("");
}
export function parseManifest(text: string, previous: Draft): Draft {
  if (text.length > 65536) throw Error("Keep YAML below 64 KiB.");
  const docs = parseAllDocuments(text, {
    strict: true,
    uniqueKeys: true,
    prettyErrors: false,
  });
  if (!docs.length || docs.length > 2)
    throw Error("Use one Deployment and an optional ClusterIP Service.");
  const [deployment, service] = docs.map((doc) => {
    const problem = doc.errors[0] || doc.warnings[0];
    if (problem)
      throw Error(
        "Check YAML near line " +
          text.slice(0, problem.pos[0]).split("\n").length +
          " · " +
          problem.code,
      );
    return doc.toJS({ maxAliasCount: 0 });
  });
  const pod = deployment?.spec?.template?.spec,
    c = pod?.containers?.[0];
  if (
    !c ||
    typeof c.image !== "string" ||
    deployment.metadata?.namespace !== previous.namespace
  )
    throw Error(
      "Keep the selected namespace and one main container. Change namespace in Guided mode.",
    );
  const probe = (p: any) =>
    p && {
      path: p.httpGet?.path,
      port: p.httpGet?.port,
      initialDelaySeconds: p.initialDelaySeconds,
      periodSeconds: p.periodSeconds,
    };
  const d: Draft = {
    name: deployment.metadata.name,
    namespace: previous.namespace,
    image: c.image,
    selection: previous.image === c.image ? previous.selection : undefined,
    replicas: deployment.spec.replicas,
    architecture: pod.nodeSelector?.["kubernetes.io/arch"],
    workersOnly: !!pod.affinity,
    command: c.command,
    args: c.args,
    tolerations: pod.tolerations,
    pullSecret: pod.imagePullSecrets?.[0]?.name,
    cpuRequest: c.resources?.requests?.cpu,
    memoryRequest: c.resources?.requests?.memory,
    cpuLimit: c.resources?.limits?.cpu,
    memoryLimit: c.resources?.limits?.memory,
    environment: (c.env ?? []).map((v: any) => {
      const s = v.valueFrom?.secretKeyRef;
      const ref = s || v.valueFrom?.configMapKeyRef;
      if (!ref)
        throw Error(
          "Use a Secret or ConfigMap key reference for each environment variable.",
        );
      return {
        kind: s ? "Secret" : "ConfigMap",
        name: v.name,
        source: ref.name,
        key: ref.key,
      };
    }),
    mounts: (c.volumeMounts ?? []).map((v: any, i: number) => ({
      claim: pod.volumes?.[i]?.persistentVolumeClaim?.claimName,
      mountPath: v.mountPath,
      readOnly: v.readOnly,
    })),
    ports: (c.ports ?? []).map((p: any) => p.containerPort),
    readiness: probe(c.readinessProbe),
    liveness: probe(c.livenessProbe),
    servicePort: service?.spec?.ports?.[0]?.port,
    targetPort: service?.spec?.ports?.[0]?.targetPort,
  };
  if (
    !Number.isInteger(d.replicas) ||
    d.replicas < 1 ||
    d.replicas > 1000 ||
    typeof d.name !== "string" ||
    !d.ports.every(Number.isInteger) ||
    [
      d.cpuRequest,
      d.memoryRequest,
      ...d.environment.flatMap((e) => [e.name, e.source, e.key]),
      ...d.mounts.flatMap((v) => [v.claim, v.mountPath]),
    ].some((v) => typeof v !== "string") ||
    [d.cpuLimit, d.memoryLimit, d.pullSecret, d.architecture].some(
      (v) => v !== undefined && typeof v !== "string",
    ) ||
    [d.servicePort, d.targetPort].some(
      (v) => v !== undefined && !Number.isInteger(v),
    ) ||
    d.mounts.some((v) => typeof v.readOnly !== "boolean") ||
    [d.readiness, d.liveness].some(
      (v) =>
        v !== undefined &&
        (!v ||
          typeof v.path !== "string" ||
          ![v.port, v.initialDelaySeconds, v.periodSeconds].every(
            Number.isInteger,
          )),
    ) ||
    (d.tolerations !== undefined &&
      (!Array.isArray(d.tolerations) ||
        d.tolerations.length > 8 ||
        d.tolerations.some(
          (t) =>
            !t ||
            typeof t.key !== "string" ||
            typeof t.value !== "string" ||
            t.operator !== "Equal" ||
            t.effect !== "NoSchedule" ||
            Object.keys(t).length !== 4,
        ))) ||
    [d.command, d.args].some(
      (items) =>
        items !== undefined &&
        (!Array.isArray(items) || !items.every((v) => typeof v === "string")),
    )
  )
    throw Error(
      "Check replica count, ports, reference names and quoted resource quantities.",
    );
  sameShape(
    service === undefined ? [deployment] : [deployment, service],
    JSON.parse(JSON.stringify(resources(d))),
    "resources",
  );
  return d;
}
