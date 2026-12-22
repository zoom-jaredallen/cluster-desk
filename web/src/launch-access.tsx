import { useState } from "react";
import { ChevronRight, Link2, Settings2, Terminal } from "lucide-react";
import { Drawer } from "./components";
import type { Tile } from "./launch-model";
import type { ApplicationOperation } from "./api/generated";
import { useData } from "./use-data";
import {
  installPath,
  operationStatus,
  sameOperation,
  privateHTTP,
} from "./market-intent";
import { TileMark } from "./launch-library";
import { IngressEditor } from "./ingress-editor";
import { ServiceEditor } from "./load-balancer-editor";
import { lbLink } from "./load-balancer-route";
import "./ingresses.css";
import "./load-balancers.css";

type Method = "Ingress" | "NodePort" | "LoadBalancer";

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
  const [method, choose] = useState<Method>();
  const check = useData<ApplicationOperation>(
    initial
      ? installPath(initial.namespace) +
          "/operations/" +
          encodeURIComponent(initial.id)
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
  if (web && backend && method === "Ingress")
    return (
      <IngressEditor
        namespace={tile.space}
        service={web.privateService}
        certificate=""
        backend={{ uid: backend.serviceUID, port: web.privatePort }}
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
