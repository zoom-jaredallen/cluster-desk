import {
  Activity, ArchiveRestore, ChartNoAxesCombined, FileSliders, ArrowLeft, Boxes, Container, FileCode2, GitBranch, GitPullRequest, Globe, History,
  RefreshCw, SlidersHorizontal,
} from "lucide-react";
import { lazy, Suspense, type ReactNode, useLayoutEffect, useRef, useState } from "react";
import type { ModuleItem, RolloutDetail, TimelineReference } from "./api/generated";
import { Drawer, Pair, Status } from "./components";
import { Headroom, HorizontalScaling, useScaling } from "./horizontal-scaling";
import { operationsLink } from "./resource-route";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";
import { Comparison, Decision, DeliveryRecord, Source, useProposal } from "./workload-proposal";
import { WorkloadPublishing } from "./workload-publishing";
import "./deployment-workspace.css";

import { WorkloadHistory } from "./workload-timeline";
import { Consumers } from "./config-consumers";
import { RouteDiagnosis } from "./route-diagnosis";

const WorkloadProtection = lazy(() => import("./workload-protection").then(m => ({default: m.WorkloadProtection})));
const ResourceAdvice = lazy(() => import("./resource-advice").then(m => ({default: m.ResourceAdvice})));

const icons = { Health: Activity, Network: Globe, Configuration: FileSliders, Timeline: History,
  Image: Container, Pods: Boxes, Scaling: SlidersHorizontal, Delivery: GitPullRequest, Recovery: ArchiveRestore, Resources: ChartNoAxesCombined };
export type DeploymentSection = keyof typeof icons;
type Props = {
  actions?: ReactNode;
  initial: DeploymentSection;
  inventoryRevision: number;
  item: ModuleItem & { uid: string };
  writable: boolean;
  canPropose: boolean;
  close: () => void;
};

export default function DeploymentWorkspace({ item, actions, initial, inventoryRevision, writable, canPropose, close }: Props) {
  const { name, namespace, uid } = item;
  const saved = history.state?.deploymentTimeline;
  const restoreTimeline = saved?.uid === uid && ["15m", "1h", "24h"].includes(saved.window);
  const [historyWindow, setHistoryWindow] = useState<string>(restoreTimeline ? saved.window : "1h");
  const [observedHealth, onHealth]=useState("Unverified");
  const [focus, focusOn] = useState<TimelineReference>();
  const [section, setSection] = useState<DeploymentSection>(restoreTimeline ? "Timeline" : initial);
  // Keep the investigation on this history entry when a resource link opens another view.
  useLayoutEffect(() => {
    if (section !== "Timeline" && !history.state?.deploymentTimeline) return;
    const deploymentTimeline = section === "Timeline" ? { uid, window: historyWindow } : undefined;
    history.replaceState({ ...history.state, deploymentTimeline }, "");
  }, [uid, section, historyWindow]);
  const [git, setGit] = useState(initial === "Image");
  const [drawer, setDrawer] = useState<"Git source and digests" | "Image field">();
  const [revision, refresh] = useState(0);
  const title = useRef<HTMLHeadingElement>(null);
  const proposal = useProposal(item, canPropose && git);
  const { record, tracking, busy } = proposal;
  const scaling = useScaling(item, section === "Scaling" || section === "Image", inventoryRevision);
  const { data: policy } = scaling;
  const rollout = useData<RolloutDetail>(
    !["Image","Pods","Delivery"].includes(section) ? "" :
      "/api/v1/operations/rollouts/" + [namespace, "Deployment", name].map(encodeURIComponent).join("/"),
    revision, undefined, 30_000,
  );
  const details = rollout.data?.workload?.uid === uid ? rollout.data : undefined;
  const workload = details?.workload;
  const ready = workload?.ready ?? (proposal.stale ? undefined : record?.ready);
  const desired = workload?.desired ?? (proposal.stale ? undefined : record?.desired);
  const readiness = ready != null && desired != null ? ready + " of " + desired + " Pods ready" : "Readiness unknown";
  const tabs = (Object.keys(icons) as DeploymentSection[]).filter(t => canPropose || (t !== "Image" && t !== "Delivery"));
  const failed = workload?.health === "Failed" || record?.rollout === "failed";
  const deliveryTitle = proposal.stale ? "Delivery unverified" : failed ? "Rollout blocked" :
    record?.state === "ready" ? "Rollout verified" : "Proposal · " + record?.state;
  const source = record && <Source record={record} />;
  useLayoutEffect(() => {
    title.current?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }, []);
  function go(tab: DeploymentSection, target?: TimelineReference) {
    focusOn(target);
    if (tab === "Image" || tab === "Delivery") setGit(true);
    setSection(tab);
    document.getElementById("deployment-" + tab)?.focus();
  }
  function refreshDelivery() {
    refresh(n => n + 1);
    if (section === "Image") scaling.refresh();
    if (record?.requestId && tracking && !busy) void proposal.track(record.requestId);
  }
  const rolloutLink = operationsLink("rollouts", namespace, {
    scope: namespace, kind: "Deployment", workload: name, uid, tab: "pods",
  });
  const health = <section className="panel deployment-panel">
    <div className="deployment-line">
      <h2>{section === "Pods" ? "Pod readiness" : "Live Deployment"}</h2>
      {section === "Pods" ?
        <IconButton name="Refresh Pods" icon={<RefreshCw />} disabled={rollout.busy} onClick={refreshDelivery} /> :
        <button className="deployment-link" onClick={() => go("Pods")}>View Pods</button>}
    </div>
    {rollout.busy && <p role="status">Checking Pods…</p>}
    {rollout.error && <p role="alert">{rollout.error}</p>}
    {rollout.data && !details && <p role="alert">Deployment identity changed. Return to Workloads and select it again.</p>}
    <Pair name="Readiness">{readiness}</Pair>
    {workload && <Pair name="Rollout"><Status value={workload.health} /></Pair>}
    {details?.condition && <p>{details.condition}</p>}
    {details && details.podState !== "available" && <p>Pod evidence is incomplete · {details.podState}</p>}
    {section === "Pods" ? <>
      {details?.pods.map(pod => <div className="deployment-pod" key={pod.uid}>
        <strong>{pod.name}</strong>
        <p>{pod.phase} · {pod.restarts} restarts</p>
        {pod.signal && <p>{pod.signal}</p>}
        <a href={operationsLink("logs", namespace, { scope: namespace, pod: pod.name, uid: pod.uid })}>Inspect logs</a>
      </div>)}
      {details?.podState === "available" && !details.pods.length && <p>No problem Pods reported.</p>}
      <a href={rolloutLink}>Rollout and recovery</a>
    </> : <>
      <Pair name="Service endpoints">{!proposal.stale && record?.endpoints || "Unverified"}</Pair>
      <Pair name="Autoscaling">
        <button className="deployment-link" onClick={() => go("Scaling")}>
          {!policy ? "Check policy" : policy.policies.length === 1 && policy.policies[0].targetCPU ?
            policy.policies[0].targetCPU + "% CPU target" :
            policy.policies.length ? "Inspect policies" : "No policy"}
        </button>
      </Pair>
      {policy?.policies.length === 1 && <Headroom report={policy} maximum={policy.policies[0].maxReplicas} />}
      {scaling.error && <p>Scaling ownership is unverified. Open Scaling for details.</p>}
      <Pair name="Flux revision"><code>{!proposal.stale && record?.appliedRevision || "Unverified"}</code></Pair>
    </>}
  </section>;
  return <article className="deployment-workspace" aria-labelledby="resource-title">
    <div><button className="deployment-link" disabled={busy && !!proposal.review} onClick={close}><ArrowLeft size={15} /> Deployment details</button></div>
    <div className="deployment-line">
      <div className="deployment-identity">
        <Boxes size={46} aria-hidden="true" />
        <div>
          <div className="deployment-line">
            <h1 ref={title} tabIndex={-1} id="resource-title">{name}</h1>
            {workload ? <Status value={workload.health} /> : <Status value={section==="Health"||section==="Timeline"?observedHealth:item.status} />}
          </div>
          <p>Deployment · {namespace}{record?.container && " · " + record.container}</p>
        </div>
      </div>
      <div className="deployment-tools" role="group" aria-label="Deployment actions">
        {canPropose && <div>
          {section === "Health" && <IconButton name="Propose change in Git" icon={<GitPullRequest />} onClick={() => go("Image")} />}
          <IconButton name="View Git source" icon={<GitBranch />} onClick={() => {
            setGit(true);
            setDrawer("Git source and digests");
          }} />
          <IconButton name="Inspect image field" icon={<FileCode2 />} onClick={() => {
            setGit(true);
            setDrawer("Image field");
          }} />
        </div>}
        <div>
          <IconButton name="Inspect Pods" icon={<Boxes />} onClick={() => go("Pods")} />
          <IconButton name={section==="Health"?"Autoscaling":"View scaling policy"} icon={<SlidersHorizontal />} onClick={() => go("Scaling")} />
          <IconButton name={section==="Health"?"Network":"View network"} icon={<Globe />} onClick={() => go("Network")} />
          {canPropose && <IconButton className="deployment-delivery-shortcut" name="Delivery record" icon={<History />} onClick={() => go("Delivery")} />}
        </div>
      </div>
    </div>
    <div role="tablist" className="deployment-tabs" aria-label="Deployment sections">
      {tabs.map((tab, index) => {
        const Icon = icons[tab];
        return <button key={tab} id={"deployment-" + tab} role="tab" aria-controls="deployment-panel"
          aria-selected={tab === section} tabIndex={tab === section ? 0 : -1}
          onClick={() => go(tab)} onKeyDown={event => {
            const next = { ArrowLeft: index - 1, ArrowRight: index + 1, Home: 0, End: tabs.length - 1 }[event.key];
            if (next === undefined) return;
            event.preventDefault();
            go(tabs[(next + tabs.length) % tabs.length]);
          }}><Icon size={16} aria-hidden="true" />{tab}</button>;
      })}
    </div>
    <div role="tabpanel" id="deployment-panel" aria-labelledby={"deployment-" + section}>
      {tracking && record && section !== "Network" && section !== "Scaling" && <div className={"deployment-notice" + (failed ? " deployment-warning" : "")}>
        <div role="status">
          <h2>{deliveryTitle}</h2>
          {!proposal.stale && <p>{record.reason}</p>}
          {proposal.error && <p role="alert">{proposal.error}</p>}
        </div>
        <div className="work-buttons">
          <button disabled={busy} onClick={refreshDelivery}>Refresh delivery</button>
          {failed && section !== "Pods" && <button onClick={() => go("Pods")}>Inspect failed Pods</button>}
          {!proposal.stale && failed && record.canReverse && record.requestId && <button disabled={busy} onClick={() => {
            go("Image");
            void proposal.preview(record.requestId);
          }}>Propose revert</button>}
          {record.state === "ready" && <button className="primary" disabled={busy} onClick={close}>View Deployment</button>}
        </div>
      </div>}
      {section === "Recovery" && <Suspense fallback={<p role="status">Opening recovery…</p>}>
        <WorkloadProtection key={uid} {...{namespace, name, uid, writable}} />
      </Suspense>}
      {section === "Resources" && <Suspense fallback={<p role="status">Opening resource history…</p>}>
        <ResourceAdvice key={uid} {...{namespace, name, uid, writable}} />
      </Suspense>}
      {section === "Scaling" && <HorizontalScaling item={item} scaling={scaling} writable={writable} close={close} />}
      {(section === "Health" || section === "Timeline" || section === "Configuration") &&
        <div className={section==="Health"?"ai-dashboard":"ai-full"}>
          {section !== "Configuration" && <WorkloadHistory {...{namespace,name,uid,go,onHealth,historyWindow,setHistoryWindow}} full={section==="Timeline"}/>}
          {section !== "Timeline" && <Consumers key={focus?.uid || uid} {...{namespace,name,uid,writable}} kind="Deployment"
            focus={focus} compact={section==="Health"} onExpand={()=>go("Configuration")} network={()=>go("Network")}/>}
        </div>}
      {section === "Health" && actions}
      {section === "Network" && <>
        <RouteDiagnosis {...{namespace,name,uid,focus,inventoryRevision}}/>
        <div id="publishing" tabIndex={-1}><WorkloadPublishing {...{namespace,name,uid,writable,inventoryRevision}} /></div>
      </>}
      {section === "Pods" && <div className="deployment-columns">{health}{source}</div>}
      {section === "Delivery" && <>
        {busy && <p role="status">Checking delivery…</p>}
        {!tracking && proposal.error && <p role="alert">{proposal.error}</p>}
        <div className="deployment-columns"><DeliveryRecord proposal={proposal} />{health}</div>{source}
      </>}
      {section === "Image" && <>
        <div className="deployment-columns">
          {tracking && record ? <>
            <section className="panel deployment-panel">
              <h2>{record.field === "replicas" ? "Replica change" : "Image change"}</h2>
              <Comparison record={record} />
              <Pair name="Pod readiness">{readiness}</Pair>
              {rollout.error && <p role="alert">{rollout.error}</p>}
            </section>
            <DeliveryRecord proposal={proposal} />
          </> : <>
            <Decision proposal={proposal} configured={record?.desired ?? workload?.desired ?? policy?.replicas}
              close={close} showSource={() => setDrawer("Git source and digests")} />
            {health}
          </>}
        </div>
        {source}
        {!tracking && !busy && !proposal.review && proposal.saved && <div>
          <button disabled={busy} onClick={() => void proposal.track(proposal.saved)}>View last proposal</button>
        </div>}
      </>}
    </div>
    {drawer && <Drawer title={drawer} onClose={() => setDrawer(undefined)}>
      {busy && <p role="status">Reading Git source…</p>}
      {proposal.error && <p role="alert">{proposal.error}</p>}
      {drawer === "Git source and digests" && source}
      {record?.field === "replicas" && <Pair name="Field"><code>spec.replicas</code></Pair>}
      {record?.field !== "replicas" && record?.container && <Pair name="Field"><code>spec.template.spec.containers[{record.container}].image</code></Pair>}
      {record?.field !== "replicas" && <>
        <Pair name="Current or previous"><code>{record?.before || "Unverified"}</code></Pair>
        {(record?.after || proposal.image) && <Pair name="Proposed"><code>{record?.after || proposal.image}</code></Pair>}
      </>}
      {record?.state === "excluded" && <p>{record.reason}</p>}
    </Drawer>}
  </article>;
}
