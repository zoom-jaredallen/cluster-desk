import { Maintenance } from "./market-maintenance";
import { useCallback, useEffect, useRef, useState } from "react";
import type { ApplicationOperation, LauncherInventory } from "./api/generated";
import { useData } from "./use-data";
import { installPath, owner, operationStatus, samePin } from "./market-intent";
import { marketURL } from "./market-navigation";
import { validNamespace } from "./model";
import { launchAddress } from "./launch-model";
import { ExternalLink, RefreshCw } from "lucide-react";

type Props = {
  initial: ApplicationOperation;
  close: () => void;
  title?: string;
  cluster?: string;
  remember?: (op: ApplicationOperation) => void;
  recover?: () => void;
  journal?: boolean;
};
export function OperationView({
  initial,
  close,
  remember,
  title,
  cluster,
  recover,
  journal,
}: Props) {
  const [planning, plan] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const leave = useCallback(() => {
    plan(false);
    requestAnimationFrame(() => trigger.current?.focus());
  }, []);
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
    samePin(latest.package, initial.package) &&
    latest.profile === initial.profile &&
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
  if (planning && ready)
    return <Maintenance op={op} cluster={cluster} close={leave} />;
  return (
    <article className="guide-panel guide-readback">
      <h2 ref={heading} tabIndex={-1}>
        {title || op.name}
      </h2>
      <p>
        Namespace {op.namespace} · Release {op.name} · {owner(op.delivery)}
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
            <h3>{operationStatus(op.state)}</h3>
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
      {ready &&
        !url &&
        (launcher.busy ? (
          <p role="status">Verifying access…</p>
        ) : op.privateService &&
          validNamespace(op.privateService) &&
          op.namespace &&
          validNamespace(op.namespace) &&
          op.privatePort &&
          Number.isInteger(op.privatePort) &&
          op.privatePort > 0 &&
          op.privatePort <= 65535 ? (
          <section className="guide-section">
            <h3>Connect from this device</h3>
            <p>
              This private service has no verified browser address. Check that
              kubectl targets this cluster and that you have permission to
              forward ports. Run this on your device.
            </p>
            <pre>
              <code>
                kubectl --namespace {op.namespace} port-forward --address
                127.0.0.1 service/{op.privateService} :{op.privatePort}
              </code>
            </pre>
            <p>
              Wait for “Forwarding from” and open{" "}
              <code>http://127.0.0.1:PORT/</code> using the local port shown.
              Stop forwarding with Ctrl+C.
            </p>
          </section>
        ) : (
          <p>
            No verified browser address or private HTTP port. Check the service
            and its access policy, then recheck installation.
          </p>
        ))}
      <p>Operation {op.id}. Rechecking will not create another installation.</p>
      <div className="guide-actions">
        {url && (
          <a
            className="guide-primary"
            href={url}
            target="_blank"
            rel="noopener noreferrer"
          >
            Open {title || op.name} <ExternalLink aria-hidden size={16} />
          </a>
        )}
        {ready && (
          <button ref={trigger} onClick={() => plan(true)}>
            Plan update
          </button>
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
        <button onClick={close}>
          {journal ? "Return to history" : "Return to results"}
        </button>
      </div>
      <div className="guide-links">
        {!journal && (
          <a
            href={marketURL({
              view: "history",
              namespace: op.namespace,
              operation: "",
              guided: "1",
            })}
          >
            History
          </a>
        )}
        <a href={"#/apps?" + new URLSearchParams({ namespace: op.namespace })}>
          Apps
        </a>
      </div>
    </article>
  );
}
