import { PermissionScope } from "./permission-scope";
import { useVisibleRefresh } from "./use-visible-refresh";
import { permissionReads } from "./permission-reads";
import { useContext, useEffect, useId, useState, type ComponentProps } from "react";
import type { PermissionDecision } from "./api/generated";
import "./permissions.css";

type Action =
  | "start"
  | "stop"
  | "restart"
  | "pause"
  | "resume"
  | "edit"
  | "adminEdit"
  | "vmDelete"
  | "serial"
  | "vnc"
  | "expand"
  | "diskDelete"
  | "copy"
  | "import"
  | "snapshot"
  | "clone"
  | "restore"
  | "snapshotDelete"
  | "poolCreate"
  | "poolChange"
  | "poolDelete"
  | "publish"
  | "withdraw"
  | "bridgeCreate"
  | "bridgeDelete"
  | "cancelMigration";
type Props = ComponentProps<"button"> & {
  permission: Action;
  namespace: string;
  resourceName?: string;
};

// A new target never inherits the previous target's decision. The API still
// checks the write itself, including resource versions and admission.
export function useDecision({
  permission,
  namespace,
  resourceName = "",
}: Pick<Props, "permission" | "namespace" | "resourceName">) {
  const id = useId();
  const path =
    "/api/v1/namespaces/" +
    encodeURIComponent(namespace) +
    "/permissions/" +
    permission +
    "?" +
    new URLSearchParams({ name: resourceName });
  const pool = useContext(PermissionScope);
  const [result, set] = useState<{
    path: string;
    pool: typeof pool;
    decision: PermissionDecision;
  }>();
  const [refresh, retry] = useState({ tick: 0, force: false });
  useVisibleRefresh(namespace ? 45000 : 0, () =>
    retry((r) => ({ tick: r.tick + 1, force: false })),
  );
  useEffect(() => {
    if (!namespace || document.hidden || !navigator.onLine) return;
    const request = (pool ?? permissionReads())(path + (refresh.force ? "&refresh=1" : ""));
    let active = true;
    request.result.then((decision) => {
      if (active) set({ path, pool, decision });
    });
    return () => {
      active = false;
      request.release();
    };
  }, [path, namespace, refresh, pool]);
  const decision = result?.path === path && result.pool === pool ? result.decision : undefined;
  const allowed = decision?.allowed === true && decision.state === "allowed";
  const reason = allowed
    ? ""
    : decision?.reason ||
      (namespace ? "Checking permission…" : "Choose a namespace first.");
  return {
    allowed,
    reason,
    id,
    note: !allowed && (
      <span className="permission-note" id={id} role="status">
        {reason}{" "}
        {decision && (
          <button
            type="button"
            className="text"
            onClick={() => {
              set(undefined);
              retry((r) => ({ tick: r.tick + 1, force: true }));
            }}
          >
            Check again
          </button>
        )}
      </span>
    ),
  };
}
export function PermissionButton({
  permission,
  namespace,
  resourceName,
  disabled,
  ...button
}: Props) {
  const { allowed, reason, id, note } = useDecision({
    permission,
    namespace,
    resourceName,
  });
  return (
    <>
      <button
        {...button}
        disabled={disabled || !allowed}
        title={reason || button.title}
        aria-describedby={allowed ? button["aria-describedby"] : id}
      />
      {note}
    </>
  );
}
export function ConsoleLink({
  mode,
  namespace,
  name,
  href,
  children,
}: {
  mode: "serial" | "vnc";
  namespace: string;
  name: string;
  href: string;
  children: React.ReactNode;
}) {
  const { allowed, id, note } = useDecision({
    permission: mode,
    namespace,
    resourceName: name,
  });
  return allowed ? (
    <a href={href} target="_blank" rel="noreferrer">
      {children}
    </a>
  ) : (
    <>
      <button disabled aria-describedby={id}>
        {children}
      </button>
      {note}
    </>
  );
}
