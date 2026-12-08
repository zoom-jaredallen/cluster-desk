import { useEffect, useId, useState, type ComponentProps } from "react";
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
  const [result, set] = useState<{
    path: string;
    decision: PermissionDecision;
  }>();
  const [refresh, retry] = useState(0);
  useEffect(() => {
    if (!namespace) return;
    const controller = new AbortController();
    let timer: number;
    async function load(force: boolean) {
      let decision: PermissionDecision;
      try {
        const res = await fetch(path + (force ? "&refresh=1" : ""), {
          signal: AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(12000),
          ]),
          cache: "no-store",
        });
        if (!res.ok) throw Error();
        decision = await res.json();
        if (
          typeof decision?.reason !== "string" ||
          typeof decision.allowed !== "boolean"
        )
          throw Error();
      } catch {
        decision = {
          state: "unknown",
          allowed: false,
          reason: "Could not verify permission for this action.",
        };
      }
      if (controller.signal.aborted) return;
      set({ path, decision });
      timer = window.setTimeout(() => void load(false), 45000);
    }
    void load(refresh > 0);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [path, namespace, refresh]);
  const decision = result?.path === path ? result.decision : undefined;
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
              retry((n) => n + 1);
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
