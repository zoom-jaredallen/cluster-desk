type Target = { namespace?: string; kind: string; name: string; uid?: string };

export function traceLink(ref: Target) {
  const { namespace, kind, name, uid } = ref;
  if (!namespace || !name || !uid || !["Ingress", "Service", "Pod", "Deployment",
    "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob"].includes(kind)) return;
  return "#/application-trace?" + new URLSearchParams({ namespace, kind, name, uid });
}

export function capacityLink(ref: Target, replicas?: string, surge?: string) {
  if (!ref.uid || !ref.namespace || !["Deployment", "StatefulSet", "ReplicaSet"].includes(ref.kind)) return;
  const q = new URLSearchParams({ namespace: ref.namespace, kind: ref.kind, name: ref.name, uid: ref.uid });
  if (replicas) q.set("replicas", replicas);
  if (surge) q.set("surge", surge);
  return "#/capacity?" + q;
}
