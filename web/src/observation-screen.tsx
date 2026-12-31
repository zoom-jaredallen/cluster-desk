import { lazy, Suspense } from "react";
import { canWrite } from "./access";
import type { Page } from "./model";
import type { Identity } from "./api/generated";

const Delivery = lazy(() =>
  import("./delivery").then((m) => ({ default: m.Delivery })),
);
const Drift = lazy(() => import("./drift").then((m) => ({ default: m.Drift })));
const Logbook = lazy(() =>
  import("./logbook").then((m) => ({ default: m.Logbook })),
);
const ResourceHistory = lazy(() =>
  import("./resource-history").then((m) => ({ default: m.ResourceHistory })),
);

export function observationRoute(page: Page) {
  if (page === "logs" || page === "monitoring" || page === "drift" || page === "gitops") return page;
}

type Props = {
  page: NonNullable<ReturnType<typeof observationRoute>>;
  delivery: boolean;
  operations: boolean;
  checking: boolean;
  namespace: string;
  scope: string;
  revision: number;
  session?: Identity;
  admin: boolean;
  canPropose: boolean;
};

export function ObservationScreen({
  page, delivery, operations, checking, namespace, scope, revision, session, admin, canPropose,
}: Props) {
  const available = page === "gitops" || page === "drift" ? delivery : operations;
  if (!available) return (
    <p role="status">{checking ? "Checking access…" :
      "This workspace requires the corresponding module in a full console session."}</p>
  );
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      {page === "gitops" && (
        <Delivery canPropose={canPropose} namespace={namespace} revision={revision}
          writable={!!session?.fluxReconcile && admin && canWrite(session, scope)} />
      )}
      {page === "drift" && <Drift revision={revision} />}
      {page === "logs" && <Logbook namespace={namespace} revision={revision} writable={!!session?.writable} />}
      {page === "monitoring" && <ResourceHistory namespace={namespace} revision={revision} writable={false} />}
    </Suspense>
  );
}
