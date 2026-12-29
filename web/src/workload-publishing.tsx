import { useState } from "react";
import { ArrowRight, Globe, Network, Plus, RefreshCw, Server, Boxes } from "lucide-react";
import type { IngressSummary, LBService, WorkloadPublishing as Publishing } from "./api/generated";
import { useData } from "./use-data";
import { ServiceEditor } from "./load-balancer-editor";
import { IngressEditor } from "./ingress-editor";
import { Warnings } from "./components";
import "./load-balancers.css";
import "./ingresses.css";
import "./workload-publishing.css";

type Props = { namespace: string; name: string; uid: string; writable: boolean; inventoryRevision: number };
type Editor =
  | { kind: "service"; initial?: LBService; remove?: boolean }
  | { kind: "route"; initial?: IngressSummary; service: LBService; port: number };

const options = {
  ClusterIP: "Use the Service name inside the cluster. Add an Ingress for HTTP or HTTPS access.",
  NodePort: "Reach this Service through a port on node addresses. Check which networks can reach those nodes.",
  LoadBalancer: "Request an address from the cluster’s load balancer provider. The address can remain pending.",
};
type Exposure = keyof typeof options;

export function WorkloadPublishing(props: Props) {
  return <PublishingView key={props.namespace + "/" + props.uid} {...props} />;
}

function PublishingView({ namespace, name, uid, writable, inventoryRevision }: Props) {
  const [revision, refresh] = useState(0);
  const [editor, open] = useState<Editor>();
  const [choice, select] = useState<Exposure>("ClusterIP");
  const [message, announce] = useState("");
  const root = "/api/v1/namespaces/" + encodeURIComponent(namespace);
  const result = useData<Publishing>(root + "/workload-publishing/" + encodeURIComponent(name)
    + "?" + new URLSearchParams({ uid }), revision + inventoryRevision);
  const data = result.data;
  const reload = () => refresh(n => n + 1);
  const close = () => open(undefined);
  if (result.error || !data || data.target.uid !== uid || data.target.name !== name) {
    if (result.busy) return <p role="status">Checking Service selectors and routes…</p>;
    return <div role="alert">{result.error || "The Deployment changed. Reopen it from Workloads."} <button onClick={reload}>Retry</button></div>;
  }
  const services = data.services.filter(s => s.type === choice);
  const canPublish = writable && !data.target.reason && !result.busy;
  const suffix = choice === "ClusterIP" ? "" : choice === "NodePort" ? "-node" : "-lb";
  const defaultName = name.replaceAll(".", "-").slice(0, 63 - suffix.length).replace(/-+$/, "") + suffix;
  const done = (text: string) => {
    close();
    announce(text);
    reload();
  };
  return <section className="publication panel" aria-label="Publish workload">
    <div className="pub-heading">
      <h2>Network access</h2>
      <button onClick={reload} disabled={result.busy}><RefreshCw size={15} /> Refresh</button>
    </div>
    {message && <p role="status">{message}</p>}
    <Warnings items={data.warnings} />
    {data.target.reason && <p role="status">{data.target.reason}</p>}
    <div className="pub-types" role="group" aria-label="Service type">
      {(Object.keys(options) as Exposure[]).map(key => <button key={key}
        aria-pressed={choice === key} onClick={() => select(key)}>
        {key}<span>{data.services.filter(s => s.type === key).length}</span>
      </button>)}
    </div>
    <div className="pub-heading pub-hint">
      <p>{options[choice]}</p>
      {canPublish && <button className="primary" onClick={() => open({ kind: "service" })}>
        <Plus size={16} /> Create Service</button>}
    </div>
    {!services.length && <p>{data.warnings.length ? "No matches in the available results." :
      "No " + choice + " Services select this Deployment’s Pod labels."}</p>}
    {services.map(service => {
      const routes = data.ingresses.flatMap(row => row.rules.filter(rule => rule.service === service.name)
        .map(rule => ({ row, rule })));
      const internal = service.clusterIP === "None" ? "Headless" : service.clusterIP || "Address pending";
      const external = choice === "LoadBalancer" ? service.addresses.join(", ") || "Address pending" :
        choice === "NodePort" ? "Node addresses" : internal;
      return <article key={service.uid} className="pub-service">
        <div className="pub-heading">
          <h3>{service.name}</h3>
          <div className="pub-actions">
            {canPublish && service.editable && <button onClick={() => open({kind:"service", initial:service})}>Edit Service</button>}
            {canPublish && service.managed && <button onClick={() => open({kind:"service", initial:service, remove:true})}>Withdraw Service</button>}
            {!service.managed && <span>Service is read-only here</span>}
          </div>
        </div>
        <div className="pub-flow">
          <div><span><Network size={16}/>{choice}</span><strong>{external}</strong></div>
          <ArrowRight size={16} aria-hidden="true"/>
          <div><span><Server size={16}/>Service</span><strong>{service.name}.{namespace}</strong>
            {choice !== "ClusterIP" && <span>ClusterIP · {internal}</span>}</div>
          <ArrowRight size={16} aria-hidden="true"/>
          <div><span><Boxes size={16}/>Endpoints</span><strong>{service.known ? service.ready + " of " + service.total + " ready" : "Readiness unknown"}</strong></div>
        </div>
        <Warnings items={service.warnings}/>
        {service.ports.map(p => <div key={p.name + p.protocol + p.port} className="pub-port">
          <span>{p.protocol}{p.nodePort ? " · Node " + p.nodePort : ""}</span>
          <span>Service port <b>{p.port}</b></span><span>Container port <b>{p.target}</b></span>
          {canPublish && p.protocol === "TCP" && service.status !== "Withdrawing" &&
            <button onClick={() => open({kind:"route",service,port:p.port})}><Globe size={15}/> Add Ingress</button>}
        </div>)}
        {routes.map(({row, rule},i) => <div className="pub-route" key={row.uid+i}>
          <span><b>{rule.host || "All hosts"}{rule.path || "/"}</b> · {rule.pathType} · {rule.portName || rule.port}
          <small>{row.name} · {row.className || "Default class"} · {row.tls.some(t => t.hosts.includes(rule.host)) ? "TLS configured" : "TLS unverified"}</small></span>
          {canPublish && row.managed && !row.withdrawing && <button onClick={() => open({kind:"route",service,port:rule.port,initial:row})}>Withdraw Ingress</button>}
        </div>)}
      </article>;
    })}
    <details><summary>How traffic reaches this Deployment</summary>
      <p>Services match Pod labels and can also select Pods from other workloads. A Service port forwards to the container’s target port. Network policies can still restrict access.</p>
      <p>For a web address, publish a ClusterIP Service first. Add an Ingress to a TCP port and choose its hostname, path and TLS settings. Verify DNS and controller readiness separately.</p>
    </details>
    {writable && editor?.kind === "service" && <ServiceEditor namespace={namespace}
      selection={"Deployment/"+name} initial={editor.initial} remove={!!editor.remove}
      publishing={editor.initial ? undefined : {target:data.target,name:defaultName,exposure:choice,port:data.ports[0]}}
      close={close} done={(_, serviceName, exposure) => {
        if (exposure && Object.hasOwn(options, exposure)) select(exposure as Exposure);
        done(serviceName ? "Service change accepted. Check its address and endpoints." : "Withdrawal accepted. Check for remaining routes.");
      }}/>}
    {writable && editor?.kind === "route" && <IngressEditor namespace={namespace} service={editor.service.name}
      certificate="" initial={editor.initial} backend={{
        uid: editor.service.uid, port: editor.port,
        publishing: { deploymentName: name, deploymentUID: uid, serviceVersion: editor.service.version },
      }}
      close={close} done={()=>done(editor.initial?"Ingress withdrawal accepted.":"Ingress accepted. Verify the host and route.")}/>}
  </section>;
}
