export const diagnosticViews = {
  nodes: "Nodes",
  pods: "Pending pods",
  events: "Events",
};

export type DiagnosticView = keyof typeof diagnosticViews;
type DiagnosticDetail =
  | { view: "nodes"; node: string; uid: string }
  | { view: "pods"; scope: string; pod: string; uid: string };

const paramsFor = (hash: string) => new URLSearchParams(hash.split("?")[1]);
const hrefFor = (params: URLSearchParams) => "#/diagnostics?" + params;

function knownView(view: string | null): DiagnosticView | undefined {
  switch (view) {
    case "nodes":
    case "pods":
    case "events":
      return view;
  }
}

export function diagnosticRoute(hash: string): {
  view: DiagnosticView;
  detail?: DiagnosticDetail;
} {
  const params = paramsFor(hash);
  const node = params.get("node");
  const pod = params.get("pod");
  const uid = params.get("uid") ?? "";
  if (node) return { view: "nodes", detail: { view: "nodes", node, uid } };
  if (pod) {
    const scope = params.get("scope") ?? params.get("namespace") ?? "";
    return { view: "pods", detail: { view: "pods", pod, scope, uid } };
  }
  return { view: knownView(params.get("view")) ?? "nodes" };
}

export function diagnosticDetailLink(hash: string, detail: DiagnosticDetail) {
  const params = paramsFor(hash);
  if (!hash.startsWith("#/diagnostics")) {
    for (const key of [...params.keys()]) {
      if (key !== "namespace") params.delete(key);
    }
  } else {
    const directory =
      knownView(params.get("from")) ?? diagnosticRoute(hash).view;
    if (directory !== detail.view) params.set("from", directory);
  }
  for (const key of ["node", "pod", "scope", "uid"]) params.delete(key);
  params.set("view", detail.view);
  if (detail.view === "nodes") {
    params.set("node", detail.node);
  } else {
    params.set("scope", detail.scope);
    params.set("pod", detail.pod);
  }
  if (detail.uid) params.set("uid", detail.uid);
  return hrefFor(params);
}

export function diagnosticBack(hash: string) {
  const params = paramsFor(hash);
  const view = knownView(params.get("from")) ?? diagnosticRoute(hash).view;
  for (const key of ["from", "node", "pod", "scope", "uid", "maintenance"]) params.delete(key);
  params.set("view", view);
  return hrefFor(params);
}

export function diagnosticViewLink(hash: string, view: DiagnosticView) {
  const before = paramsFor(diagnosticBack(hash));
  if (before.get("view") === view) return hrefFor(before);
  const next = new URLSearchParams();
  const namespace = before.get("namespace");
  if (namespace) next.set("namespace", namespace);
  next.set("view", view);
  return hrefFor(next);
}

export function observationLink(
  page: "logs" | "monitoring",
  target:
    | { scope: string; pod: string; uid: string }
    | { node: string; uid: string },
) {
  const q = new URLSearchParams(target);
  const namespace = paramsFor(location.hash).get("namespace");
  if (namespace) q.set("namespace", namespace);
  return "#/" + page + "?" + q;
}
