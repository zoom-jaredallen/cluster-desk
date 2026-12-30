import { createElement, lazy, Suspense, type ComponentType, type ComponentProps, type ReactElement, type RefObject } from "react";
import type { Identity } from "./api/generated";
import type { Page } from "./model";

type Scope = { readScope: string; sessionKey: string; namespace: string; navKey: string };
type ScreenProps = {
  namespace: string;
  sessionKey: string;
  revision: number;
  query: URLSearchParams;
  session?: Pick<Identity, "writeNamespaces" | "writable" | "nodeMaintenance">;
  admin: boolean;
  namespaceWritable: boolean;
  scopeWritable: boolean;
  dirty: RefObject<boolean | "saved" | "busy">;
  chooseNamespace: () => void;
};

type OperationsRoute = {
  scope: (scope: Scope) => string | undefined;
  inventory: boolean;
  refresh: "shell" | "screen";
  Screen: (props: ScreenProps) => ReactElement;
};

// Console and WorkspaceBoundary already remount for changed grants and pages.
// Only add keys for screens that also reset on a finer-grained change.
const pageScope = () => undefined;
const namespaceScope = ({ sessionKey, namespace }: Scope) => sessionKey + ":" + namespace;
const navigationScope = ({ sessionKey, navKey }: Scope) => sessionKey + navKey;

// Construct each lazy component once when the route is declared. Only pass
// the props its workspace expects, even when the shell changes identity.
function screen<P extends object>(
  load: () => Promise<{ default: ComponentType<P> }>,
  props: (context: ScreenProps) => NoInfer<P>,
): OperationsRoute["Screen"] {
  const Workspace = lazy(load);
  return context => createElement(Workspace, props(context));
}

const Intelligence = lazy(() => import("./operational-intelligence"));
const Resources = lazy(() => import("./custom-resources").then(m => ({ default: m.CustomResources })));
const NodeMaintenance = lazy(() => import("./node-maintenance").then(m => ({ default: m.NodeMaintenance })));

// The namespace inspector embeds the same lazy workspace with its own fallback.
export function CustomResources(props: ComponentProps<typeof Resources>) {
  return createElement(Suspense, {
    fallback: createElement("p", { role: "status" }, "Loading workspace…"),
  }, createElement(Resources, props));
}

function intelligence(page: ComponentProps<typeof Intelligence>["page"]): OperationsRoute["Screen"] {
  return ({ namespace, revision, query }) => createElement(Intelligence, { page, namespace, revision, query });
}

const routes: Partial<Record<Page, OperationsRoute>> = {
  clusters: {
    scope: ({ namespace, readScope }) => JSON.stringify([namespace, readScope]),
    inventory: false,
    refresh: "shell",
    Screen: screen(
      () => import("./fleet-overview"),
      ({ namespace, revision, sessionKey }) => ({ namespace, revision, sessionKey }),
    ),
  },
  stacks: {
    scope: namespaceScope,
    inventory: false,
    refresh: "shell",
    Screen: screen(
      async () => ({ default: (await import("./application-lifecycle")).ApplicationLifecycle }),
      ({ namespace, revision, namespaceWritable, dirty }) => ({
        namespace, revision, writable: namespaceWritable,
        onDirty: value => { dirty.current = value; },
      }),
    ),
  },
  deploy: {
    scope: navigationScope,
    inventory: false,
    refresh: "screen",
    Screen: screen(
      () => import("./image-deployment-view"),
      ({ namespace, query, session, admin, dirty }) => ({
        namespace, query, admin, dirty, allowed: session?.writeNamespaces, writable: !!session?.writable,
      }),
    ),
  },
  capacity: {
    scope: navigationScope,
    inventory: false,
    refresh: "screen",
    Screen: intelligence("capacity"),
  },
  alerts: {
    scope: ({ sessionKey, namespace }) => sessionKey + namespace,
    inventory: false,
    refresh: "screen",
    Screen: intelligence("alerts"),
  },
  "application-trace": {
    scope: navigationScope,
    inventory: false,
    refresh: "screen",
    Screen: intelligence("application-trace"),
  },
  "custom-resources": {
    scope: namespaceScope,
    inventory: false,
    refresh: "shell",
    Screen: ({ namespace, revision }) => createElement(CustomResources, { namespace, revision }),
  },
  diagnostics: {
    scope: pageScope,
    inventory: false,
    refresh: "screen",
    Screen: screen(
      async () => ({ default: (await import("./diagnostics-operations")).Diagnostics }),
      ({ namespace, revision, scopeWritable, session }) => ({
        namespace, revision, writable: scopeWritable,
        nodeActions: session?.nodeMaintenance
          ? (node, refresh) => createElement(NodeMaintenance, { key: node.uid, node, refresh })
          : undefined,
      }),
    ),
  },
  limits: {
    scope: pageScope,
    inventory: false,
    refresh: "shell",
    Screen: screen(
      async () => ({ default: (await import("./limits")).Limits }),
      ({ namespace, revision, scopeWritable, chooseNamespace }) => ({
        namespace, revision, writable: scopeWritable, chooseNamespace,
      }),
    ),
  },
  rollouts: {
    scope: pageScope,
    inventory: false,
    refresh: "screen",
    Screen: screen(
      async () => ({ default: (await import("./rollouts")).Rollouts }),
      ({ namespace, revision, scopeWritable }) => ({ namespace, revision, writable: scopeWritable }),
    ),
  },
};

export function operationsRoute(page: Page) {
  return Object.hasOwn(routes, page) ? routes[page] : undefined;
}
