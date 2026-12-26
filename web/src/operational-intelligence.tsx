import { lazy, Suspense } from "react";
import { diagnosticDetailLink } from "./diagnostics-navigation";

const Capacity = lazy(() => import("./capacity-plan").then(m => ({ default: m.CapacityPlan })));
const Trace = lazy(() => import("./application-trace").then(m => ({ default: m.ApplicationTrace })));
const Alerts = lazy(() => import("./alert-delivery"));

export default function OperationalIntelligence({ page, namespace, revision, query }: {
  page: "capacity" | "alerts" | "application-trace";
  namespace: string;
  revision: number;
  query: URLSearchParams;
}) {
  const value = (key: string) => query.get(key) || undefined;
  const number = (key: string) => {
    const raw = value(key);
    return raw && /^\d{1,4}$/.test(raw) ? Number(raw) : undefined;
  };
  const kind = value("kind"), name = value("name"), uid = value("uid");
  return <Suspense fallback={<p role="status">Loading operations…</p>}>
    {page === "capacity" ? (
      <Capacity key={revision} namespace={namespace} kind={kind} name={name} uid={uid}
        replicas={number("replicas")} surge={number("surge")} rollout={value("surge") === "auto"} architecture={value("architecture")}
        cpu={value("cpu")} memory={value("memory")} preview={value("preview") === "true"} />
    ) : page === "alerts" ? (
      <Alerts namespace={namespace} revision={revision} />
    ) : namespace && kind && name && uid ? (
      <Trace key={revision} namespace={namespace} kind={kind} name={name} uid={uid}
        openPod={(scope, pod, uid) => {
          location.hash = diagnosticDetailLink(location.hash, { view: "pods", scope, pod, uid });
        }} />
    ) : <p role="status">Open a current resource and choose Trace application.</p>}
  </Suspense>;
}
