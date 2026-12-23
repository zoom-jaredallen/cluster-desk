import { useState } from "react";
import { ChevronRight, Link2, Settings2, Terminal } from "lucide-react";
import { Drawer } from "./components";
import type { Tile } from "./launch-model";
import type { ApplicationOperation, ApplicationWebBackend } from "./api/generated";
import { useData } from "./use-data";
import {
  installPath,
  operationStatus,
  sameOperation,
  privateHTTP,
} from "./market-intent";
import { PolicyEditor } from "./launch-policy";
import { TileMark } from "./launch-library";
import { IngressEditor } from "./ingress-editor";
import { ServiceEditor } from "./load-balancer-editor";
import { lbLink } from "./load-balancer-route";
import "./ingresses.css";
import "./load-balancers.css";

type Method = "Ingress" | "NodePort" | "LoadBalancer";

function policyNotice(backend: ApplicationWebBackend, method?: Method) {
  const { networkPolicy, policyExample, targetPort } = backend;
  if (!networkPolicy || networkPolicy === "unrestricted") return null;
  const source =
    method === "Ingress"
      ? "Check that the ingress controller can reach the pods."
      : method
        ? "Check the allowed sources. Pods may see a forwarding node’s IP instead of the client’s."
        : "Check which sources can reach the pods before publishing.";
  return (
    <div className="launch-policy" role="status">
      {networkPolicy === "unknown" ? (
        <>Couldn’t verify NetworkPolicies. Check incoming traffic rules before relying on this address.</>
      ) : (
        <>
          <strong>NetworkPolicy {policyExample}</strong>
          {networkPolicy === "noMatchingRule"
            ? ` No ingress rule allows TCP ${targetPort} on at least one pod. Review the pod’s ingress rules.`
            : ` Access to TCP ${targetPort} may be restricted. ${source}`}
        </>
      )}
    </div>
  );
}

export default function LaunchAccess({
  tile,
  canPublish,
  dnsEnabled,
  address,
  close,
}: {
  tile: Tile;
  canPublish: boolean;
  dnsEnabled: boolean;
  address: () => void;
  close: () => void;
}) {
  const initial = tile.operation;
  const [revision, refresh] = useState(0);
  const [local, showLocal] = useState(false);
  const [policy, configure] = useState(false);
  const [message, report] = useState("");
  const [method, choose] = useState<Method>();
  const check = useData<ApplicationOperation>(
    initial
      ? installPath(initial.namespace) +
          "/operations/" +
          encodeURIComponent(initial.id) +
          (canPublish ? "?checkNetworkPolicy=true" : "")
      : "",
    revision,
    undefined,
    12000,
  );
  const current =
    initial &&
    !check.busy &&
    !check.error &&
    check.data &&
    sameOperation(initial, check.data)
      ? check.data
      : undefined;
  const web = current && privateHTTP(current) ? current : undefined;
  const backend =
    canPublish && web?.webBackend?.serviceUID ? web.webBackend : undefined;
  const notice = backend && policyNotice(backend, method);
  const workload =
    backend?.uid && backend.version && backend.name && backend.kind && backend.targetPort
      ? {
          serviceUID: backend.serviceUID,
          workload: {
            kind: backend.kind,
            name: backend.name,
            uid: backend.uid,
            version: backend.version,
            instance: "",
            reason: "",
            summary: "",
          },
          key: backend.kind + "/" + backend.name,
          target: backend.targetPort,
        }
      : undefined;
  const back = () => choose(undefined);
  const canConfigure = backend && workload && web &&
    (backend.networkPolicy === "restrictedSources" || backend.networkPolicy === "noMatchingRule" || !!backend.policySources?.length);
  if (policy && canConfigure)
    return (
      <PolicyEditor
        app={web}
        backend={backend}
        close={() => configure(false)}
        done={(text) => {
          configure(false);
          report(text);
          refresh((n) => n + 1);
        }}
      />
    );
  if (web && backend && method === "Ingress")
    return (
      <IngressEditor
        namespace={tile.space}
        service={web.privateService}
        certificate=""
        backend={{ uid: backend.serviceUID, port: web.privatePort }}
        policyNotice={notice}
        close={back}
        done={(row) => {
          location.hash =
            "#/ingresses?" +
            new URLSearchParams({ scope: tile.space, ingress: row.name });
        }}
      />
    );
  if (web && workload && (method === "NodePort" || method === "LoadBalancer"))
    return (
      <ServiceEditor
        namespace={tile.space}
        selection={workload.key}
        remove={false}
        web={{
          applicationId: web.id,
          serviceUID: workload.serviceUID,
          workload: workload.workload,
          type: method,
          port: web.privatePort,
          target: workload.target,
          name: web.privateService,
        }}
        policyNotice={notice}
        close={back}
        done={(ns, name) => {
          location.hash = lbLink(ns, name);
        }}
      />
    );
  return (
    <Drawer
      title={
        web || !initial || (!current && initial.accessKind === "web")
          ? "Set up access"
          : "Connection details"
      }
      onClose={close}
      footer={<button onClick={close}>Close</button>}
    >
      <div className="launch-options launch-access">
        <div className="launch-who">
          <TileMark tile={tile} />
          <div>
            <strong>{tile.name}</strong>
            <small>
              {tile.space} / {tile.release}
            </small>
          </div>
        </div>
        {initial && check.busy ? (
          <p role="status">Checking the installation…</p>
        ) : initial && !current ? (
          <>
            <p role="alert">
              {check.error ||
                "The installation identity changed. Refresh Apps before continuing."}
            </p>
            <button onClick={() => refresh((n) => n + 1)}>Check again</button>
          </>
        ) : current && !web ? (
          <>
            <strong>{operationStatus(current.state)}</strong>
            <p>
              {current.nextCheck ||
                "No verified web endpoint. Check the installation for connection details."}
            </p>
          </>
        ) : (
          <>
            <button onClick={address}>
              <Link2 size={16} />
              Use existing URL
            </button>
            {web && (
              <>
                <button aria-expanded={local} onClick={() => showLocal(!local)}>
                  <Terminal size={16} />
                  Port forwarding
                </button>
                {local && (
                  <div className="launch-forward">
                    <p>
                      Check your kubectl context, then run this on your device.
                    </p>
                    <code>
                      kubectl --namespace {tile.space} port-forward --address
                      127.0.0.1 service/{web.privateService} :{web.privatePort}
                    </code>
                    <p>
                      Open http://127.0.0.1 with the local port shown. Press
                      Ctrl+C to stop.
                    </p>
                  </div>
                )}
              </>
            )}
            {backend && web && (
              <section>
                <h3>Publish web access</h3>
                {message && <p role="status">{message}</p>}
                {notice}
                {canConfigure && (
                  <button onClick={() => { report(""); configure(true); }} aria-label="Configure NetworkPolicy">
                    <span>
                      Configure NetworkPolicy
                      <small>{backend.policySources?.length ? "Review allowed sources or add another" : "Allow a source on TCP " + backend.targetPort}</small>
                    </span>
                    <ChevronRight size={17} />
                  </button>
                )}
                <p>
                  Keep {web.privateService}:{web.privatePort} private and review
                  a new route before applying.
                </p>
                <button onClick={() => choose("Ingress")} aria-label="Ingress">
                  <span>
                    Ingress
                    <small>Use a hostname and optional TLS certificate</small>
                  </span>
                  <ChevronRight size={17} />
                </button>
                {workload && (
                  <>
                    <button
                      onClick={() => choose("NodePort")}
                      aria-label="NodePort"
                    >
                      <span>
                        NodePort
                        <small>Expose a port on each reachable node</small>
                      </span>
                      <ChevronRight size={17} />
                    </button>
                    <button
                      onClick={() => choose("LoadBalancer")}
                      aria-label="LoadBalancer"
                    >
                      <span>
                        LoadBalancer
                        <small>Request a dedicated network address</small>
                      </span>
                      <ChevronRight size={17} />
                    </button>
                  </>
                )}
                <div className="launch-related">
                  <a
                    href={
                      "#/certificates?" +
                      new URLSearchParams({ namespace: tile.space })
                    }
                  >
                    Certificates
                  </a>
                  {dnsEnabled && <a href="#/dns">DNS management</a>}
                </div>
                <p>
                  For a hostname, point DNS to the new address. Once verified,
                  save the link with <strong>Use existing URL</strong>.
                </p>
              </section>
            )}
            {!initial && (
              <p>
                To create a route, open the installation and choose Publishing.
              </p>
            )}
          </>
        )}
        <a href={tile.manage}>
          <Settings2 size={16} />
          Manage installation
        </a>
      </div>
    </Drawer>
  );
}
