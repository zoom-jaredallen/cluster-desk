import { useEffect, useRef, useState } from "react";
import type { ApplicationOperation, LauncherInventory } from "./api/generated";
import { useData } from "./use-data";
import { installPath, owner } from "./market-intent";
import { marketURL } from "./market-navigation";
import { launchAddress } from "./launch-model";
import { ExternalLink, RefreshCw } from "lucide-react";

type Props = {
  initial: ApplicationOperation;
  close: () => void;
  title?: string;
  remember?: (op: ApplicationOperation) => void;
  recover?: () => void;
};
export function OperationView({
  initial,
  close,
  remember,
  title,
  recover,
}: Props) {
  const [tick, refresh] = useState(0);
  const heading = useRef<HTMLHeadingElement>(null);
  const result = useData<ApplicationOperation>(
    installPath(initial.namespace) +
      "/operations/" +
      encodeURIComponent(initial.id),
    tick,
    undefined,
    12000,
  );
  const latest = result.data;
  const verified =
    latest &&
    latest.id === initial.id &&
    latest.name === initial.name &&
    latest.namespace === initial.namespace &&
    latest.package.digest === initial.package.digest &&
    latest.planDigest === initial.planDigest &&
    (!initial.uid || initial.uid === latest.uid);
  const op = verified ? latest : initial;
  const settled = !!verified && !result.busy && !result.error;
  const ready = settled && op.state === "endpointsReady" && !!op.uid;
  const launcher = useData<LauncherInventory>(
    ready
      ? "/api/v1/launcher?" + new URLSearchParams({ namespace: op.namespace })
      : "",
    tick,
    undefined,
    10000,
  );
  const launch =
    ready &&
    !launcher.busy &&
    !launcher.error &&
    !launcher.data?.partial &&
    launcher.data?.items.find(
      (a) =>
        a.namespace === op.namespace &&
        a.name === op.name &&
        a.chart === op.package.id &&
        a.uid === op.uid &&
        a.status === "Ready",
    );
  const url = launch && launchAddress(launch.address);
  useEffect(() => {
    heading.current?.focus({ preventScroll: true });
    heading.current?.scrollIntoView({ block: "nearest" });
  }, []);
  useEffect(() => {
    if (settled) remember?.(op);
  }, [op, settled, remember]);
  const recovery =
    settled && ["reserved", "denied"].includes(op.state) && !op.uid;
  return (
    <article className="guide-panel guide-readback">
      <h2 ref={heading} tabIndex={-1}>
        {title || op.name}
      </h2>
      <p>
        {op.namespace} / {op.name} · {owner(op.delivery)}
      </p>
      <div role="status" aria-live="polite">
        {result.busy ? (
          "Checking the existing operation…"
        ) : !settled ? (
          <p className="guide-note">
            {result.error ||
              "Operation identity changed. Check History before continuing."}
          </p>
        ) : (
          <>
            <h3>
              {ready
                ? "Service endpoints ready"
                : op.state === "failed"
                  ? "Installation failed"
                  : op.state === "pendingGit"
                    ? "Waiting for Git reconciliation"
                    : op.state === "reconciling"
                      ? "Waiting for the controller"
                      : "Check installation · " + op.state}
            </h3>
            <p>{op.nextCheck}</p>
          </>
        )}
      </div>
      {op.state === "pendingGit" && initial.proposal && (
        <details>
          <summary>Reviewed Git proposal</summary>
          <pre>{initial.proposal}</pre>
        </details>
      )}
      {ready && !url && (
        <p>
          {launcher.busy
            ? "Verifying access…"
            : "No verified browser address. Check private access in Apps before opening the application."}
        </p>
      )}
      <p>Operation {op.id}. Rechecking will not create another installation.</p>
      <div className="guide-actions">
        {url && (
          <a href={url} target="_blank" rel="noopener noreferrer">
            Open {title || op.name} <ExternalLink aria-hidden size={16} />
          </a>
        )}
        {recovery && recover && (
          <button onClick={recover}>Review recovery</button>
        )}
        <button
          disabled={result.busy}
          className={url ? "" : "primary"}
          onClick={() => refresh((n) => n + 1)}
        >
          <RefreshCw size={16} aria-hidden />
          Recheck installation
        </button>
        <button onClick={close}>Return to results</button>
        <a href={marketURL({ view: "history", namespace: op.namespace })}>
          History
        </a>
        <a href={"#/apps?" + new URLSearchParams({ namespace: op.namespace })}>
          Apps
        </a>
      </div>
    </article>
  );
}
