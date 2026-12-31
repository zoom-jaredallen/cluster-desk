import { lazy, Suspense, type ComponentType } from "react";
import { Globe, Network, Waypoints } from "lucide-react";
import type { Capabilities, Identity } from "./api/generated";
import type { Page } from "./model";
import { canWrite } from "./access";
import { dnsLink } from "./dns-navigation";
import { lbBack } from "./load-balancer-route";

const DNS = lazy(() => import("./dns"));
const Ingresses = lazy(() => import("./ingresses").then(m => ({ default: m.Ingresses })));
const LoadBalancers = lazy(() => import("./load-balancers").then(m => ({ default: m.LoadBalancers })));

export function networkingAccess(session: Identity | undefined, capabilities?: Capabilities) {
  // Older servers omit features. A missing response is not an older server.
  const vms = capabilities && (!capabilities.features || capabilities.features.includes("vms"));
  const workloads = capabilities?.modules?.includes("workloads");
  return {
    routing: session?.mode !== "proxy-viewer" && !!(vms || workloads),
    dns: session?.dnsAdmin === true || session?.dnsReader === true,
  };
}

type ScreenProps = {
  namespace: string;
  scope: string;
  name: string;
  revision: number;
  session?: Identity;
  admin: boolean;
  writable: boolean;
  vms: boolean;
  workloads: boolean;
};
type Route = {
  page: "ingresses" | "load-balancers" | "dns";
  icon: typeof Globe;
  access: keyof ReturnType<typeof networkingAccess>;
  detail: "ingress" | "service" | "record";
  back: () => string;
  inventory: boolean;
  refresh: "shell" | "screen";
  scope: (props: ScreenProps) => string;
  Screen: ComponentType<ScreenProps>;
};

function ingressParent() {
  const query = new URLSearchParams(location.hash.split("?")[1]);
  for (const key of ["scope", "certificate", "ingress", "tab", "create", "service"])
    query.delete(key);
  return "#/ingresses" + (query.size ? "?" + query : "");
}

// Session changes remount the console. Within one session a DNS record
// shares its directory, while a different Service or Ingress resets edits.
export const networkingRoutes: Route[] = [
  {
    page: "load-balancers", icon: Network, access: "routing", detail: "service",
    back: lbBack, inventory: false, refresh: "shell",
    scope: ({ namespace, name, scope }) => namespace + "/" + name + "/" + scope,
    Screen: ({ namespace, revision, workloads, session, admin, scope }) =>
      <LoadBalancers namespace={namespace} revision={revision} ingressesEnabled
        workloadsEnabled={workloads} writable={admin && canWrite(session, scope)} />,
  },
  {
    page: "ingresses", icon: Globe, access: "routing", detail: "ingress",
    back: ingressParent, inventory: false, refresh: "shell",
    scope: ({ namespace, name, scope }) => namespace + "/" + scope + "/" + name,
    Screen: ({ namespace, revision, workloads, session, admin, scope }) =>
      <Ingresses namespace={namespace} revision={revision} operationsEnabled={workloads}
        writable={admin && canWrite(session, scope)} />,
  },
  {
    page: "dns", icon: Waypoints, access: "dns", detail: "record",
    back: dnsLink, inventory: false, refresh: "shell",
    scope: ({ namespace, session }) => JSON.stringify([session?.mode, session?.username, namespace]),
    Screen: ({ namespace, revision, session, writable, vms }) =>
      <DNS namespace={namespace} revision={revision} admin={session?.dnsAdmin === true}
        writable={writable} vms={vms} />,
  },
];

export function networkingRoute(page: Page) {
  return networkingRoutes.find(route => route.page === page);
}

export function NetworkingScreen({ route, access, checking, unavailable, ...props }: ScreenProps & {
  route: Route;
  access: ReturnType<typeof networkingAccess>;
  checking: boolean;
  unavailable: boolean;
}) {
  if (!access[route.access]) {
    if (route.access === "dns")
      return <p role="status">DNS administration requires cluster administrator access. For read-only inventory, sign in with an enrolled namespace role.</p>;
    if (unavailable) return <p role="alert">Could not verify networking access. Refresh to try again.</p>;
    return <p role="status">{checking ? "Checking access…" : "Enable Workloads or Virtual machines in a full console session to use networking."}</p>;
  }
  return (
    <Suspense fallback={<p role="status">{route.access === "dns" ? "Loading DNS…" : "Loading workspace…"}</p>}>
      <route.Screen key={route.scope(props)} {...props} />
    </Suspense>
  );
}
