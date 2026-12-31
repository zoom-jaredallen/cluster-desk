import { lazy, Suspense } from "react";
import { canWrite } from "./access";
import type { Page } from "./model";
import type { Identity } from "./api/generated";
import { workspace } from "./workspace-host";

const Storage = lazy(() =>
  import("./storage").then((m) => ({ default: m.Storage })),
);
const Snapshots = lazy(() =>
  import("./snapshots").then((m) => ({ default: m.Snapshots })),
);
const Longhorn = import.meta.env.DEV ? lazy(() =>
  import("./longhorn").then((m) => ({ default: m.Longhorn })),
) : workspace<Parameters<typeof import("./longhorn").Longhorn>[0]>("longhorn","Longhorn","Longhorn");

export function storageRoute(page: Page) {
  if (page === "storage" || page === "snapshots" || page === "longhorn") return page;
}

type Props = {
  page: NonNullable<ReturnType<typeof storageRoute>>;
  enabled: boolean;
  checking: boolean;
  unavailable: boolean;
  namespace: string;
  scope: string;
  revision: number;
  session?: Identity;
  sessionKey: string;
  admin: boolean;
};

export function StorageScreen({
  page, enabled, checking, unavailable, namespace, scope, revision, session, sessionKey, admin,
}: Props) {
  if (unavailable) return <p role="alert">Could not verify storage access. Refresh to try again.</p>;
  if (!enabled) return (
    <p role="status">{checking ? "Checking access…" :
      "Enable Workloads or Disks in a full console session to use storage management."}</p>
  );
  const writable = admin && canWrite(session, scope);
  return (
    <Suspense fallback={<p role="status">Loading storage…</p>}>
      {page === "storage" && (
        <Storage namespace={namespace} revision={revision} writable={writable}
          clusterWritable={!!session?.storageClusterAdmin} />
      )}
      {page === "snapshots" && (
        <Snapshots namespace={namespace} revision={revision} writable={writable} />
      )}
      {page === "longhorn" && (
        <Longhorn key={sessionKey} namespace={namespace} revision={revision} viewScope={sessionKey} />
      )}
    </Suspense>
  );
}
