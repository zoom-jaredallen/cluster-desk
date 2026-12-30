import { createElement, lazy, Suspense, type ComponentType, type ComponentProps, type RefObject } from "react";
import type { Page } from "./model";

export function onDemand<T extends object>(
  load: () => Promise<{ default: ComponentType<T> }>,
) {
  const Page = lazy(load);
  return function Section(props: T) {
    return createElement(Suspense, {
      fallback: createElement("p", { role: "status" }, "Loading workspace…"),
    }, createElement(Page, props));
  };
}

type Scope = { readScope: string; sessionKey: string; namespace: string; navKey: string };
type ScreenProps = {
  namespace: string;
  sessionKey: string;
  revision: number;
  query: URLSearchParams;
  allowed?: string[];
  sessionWritable: boolean;
  nodeMaintenance?: boolean;
  admin: boolean;
  namespaceWritable: boolean;
  writable: boolean;
  dirty: RefObject<boolean | "saved" | "busy">;
  chooseNamespace: () => void;
};

type OperationsRoute = {
  scope: (scope: Scope) => string | undefined;
  inventory: boolean;
  refresh: "shell" | "screen";
  Screen: ComponentType<ScreenProps>;
};

// Console and WorkspaceBoundary already remount for changed grants and pages.
// Only add keys for screens that also reset on a finer-grained change.
const pageScope = () => undefined;
const namespaceScope = ({ sessionKey, namespace }: Scope) => sessionKey + ":" + namespace;
const navigationScope = ({ sessionKey, navKey }: Scope) => sessionKey + navKey;

const Stacks = lazy(() => import("./application-lifecycle").then(m => ({ default: m.ApplicationLifecycle })));
const Deploy = lazy(() => import("./image-deployment-view"));
const Intelligence = lazy(() => import("./operational-intelligence"));
// The namespace inspector embeds the same lazy workspace with its own fallback.
export const CustomResources = onDemand(
  async () => ({ default: (await import("./custom-resources")).CustomResources }),
);

function intelligence(page: ComponentProps<typeof Intelligence>["page"]): OperationsRoute["Screen"] {
  return ({ namespace, revision, query }) => createElement(Intelligence, { page, namespace, revision, query });
}

const routes: Partial<Record<Page, OperationsRoute>> = {
  clusters: {
    scope: ({ namespace, readScope }) => JSON.stringify([namespace, readScope]),
    inventory: false,
    refresh: "shell",
    Screen: lazy(() => import("./fleet-overview")),
  },
  stacks: {
    scope: namespaceScope,
    inventory: false,
    refresh: "shell",
    Screen: ({ namespace, revision, namespaceWritable, dirty }) => createElement(Stacks, {
      namespace, revision, writable: namespaceWritable,
      onDirty: value => { dirty.current = value; },
    }),
  },
  deploy: {
    scope: navigationScope,
    inventory: false,
    refresh: "screen",
    Screen: ({ namespace, query, allowed, admin, dirty, sessionWritable }) => createElement(Deploy, {
      namespace, query, admin, dirty, allowed, writable: sessionWritable,
    }),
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
    Screen: CustomResources,
  },
  diagnostics: {
    scope: pageScope,
    inventory: false,
    refresh: "screen",
    Screen: lazy(() => import("./diagnostics-operations").then(m => ({ default: m.Diagnostics }))),
  },
  limits: {
    scope: pageScope,
    inventory: false,
    refresh: "shell",
    Screen: lazy(() => import("./limits").then(m => ({ default: m.Limits }))),
  },
  rollouts: {
    scope: pageScope,
    inventory: false,
    refresh: "screen",
    Screen: lazy(() => import("./rollouts").then(m => ({ default: m.Rollouts }))),
  },
};

export function operationsRoute(page: Page) {
  return Object.hasOwn(routes, page) ? routes[page] : undefined;
}
