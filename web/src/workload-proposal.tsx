import { useEffect, useRef, useState } from "react";
import { GitBranch } from "lucide-react";
import type { ModuleItem, WorkloadProposal, WorkloadProposalRequest } from "./api/generated";
import { Pair } from "./components";
import { ExchangeUnavailable, requestJSON } from "./json-request";

class ProposalError extends Error {
  constructor(readonly status: number, message: string) {
    super(message || "Git request failed. Check repository history before retrying.");
  }
}

type Proposal = ReturnType<typeof useProposal>;
export function useProposal(item: ModuleItem, enabled: boolean) {
  const root = "/api/v1/namespaces/" + encodeURIComponent(item.namespace) + "/workload-proposals/";
  const receipt = "deployment-proposal/" + item.uid;
  const [record, setRecord] = useState<WorkloadProposal>();
  const [review, setReview] = useState<WorkloadProposalRequest>();
  const [original, setOriginal] = useState<WorkloadProposal>();
  const [image, setImage] = useState("");
  const [replicas, setReplicas] = useState("");
  const [field, setField] = useState("image");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const [stale, setStale] = useState(false);
  const [retry, setRetry] = useState(false);
  const [saved, setSaved] = useState(() => {
    try {
      const id = sessionStorage.getItem(receipt) ?? "";
      return /^[a-zA-Z0-9_-]{1,5000}$/.test(id) ? id : "";
    } catch { return ""; }
  });
  const tracking = !!record && ["draft", "merged", "ready", "superseded", "closed"].includes(record.state);
  const selected = { name: item.name, uid: item.uid };

  async function request(path: string, body?: WorkloadProposalRequest, signal?: AbortSignal) {
    const result = await requestJSON<WorkloadProposal>(root + path, {
      method: body ? "POST" : "GET", body, signal,
      failure: (status, message) => new ProposalError(status, message),
    });
    if (result.namespace !== item.namespace || result.name !== item.name || (result.uid && result.uid !== item.uid))
      throw Error("Deployment identity changed. Return to Workloads and select it again.");
    return result;
  }

  async function inspect(container?: string, signal?: AbortSignal) {
    setBusy(true);
    setError("");
    setReview(undefined);
    setRecord(undefined);
    setOriginal(undefined);
    setStale(false);
    try {
      const result = await request("review", { ...selected, container }, signal);
      if (!signal?.aborted) {
        setRecord(result);
        if (!result.replicasAllowed) setField("image");
      }
    } catch (e) {
      if (!signal?.aborted) setError((e as Error).message);
    } finally {
      if (!signal?.aborted) setBusy(false);
    }
  }
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    void inspect(undefined, controller.signal);
    return () => controller.abort();
  }, [enabled, item.uid]);

  async function preview(reverseOf?: string) {
    if (busy || !record) return;
    setBusy(true);
    setError("");
    const body = { ...selected, ...(reverseOf ? { reverseOf } :
      field === "replicas" ? { replicas: Number(replicas) } : { container: record.container, image: image.trim() }) };
    try {
      const result = await request("review", body);
      if (result.state !== "reviewed" || !result.reviewId || !result.requestId || !result.before || !result.after ||
          !result.base || !result.file || result.uid !== item.uid)
        throw Error(result.reason || "The source could not be reviewed. Refresh it and try again.");
      setOriginal(record);
      setRecord(result);
      setReview({ ...body, reviewId: result.reviewId, requestId: result.requestId });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function delivered(result: WorkloadProposal) {
    setStale(false);
    setRecord(result);
    setReview(undefined);
    setPending(false);
    setRetry(false);
    setOriginal(undefined);
  }

  async function track(id: string, recovery = false) {
    setBusy(true);
    setError("");
    try {
      const reopen = !recovery && !tracking && id === saved;
      const result = await request(encodeURIComponent(id) + (reopen ? "?recover=true" : ""));
      if (result.requestId !== id || result.uid !== item.uid) throw Error("The delivery record does not match this request.");
      if (reopen && result.state === "reviewed" && result.draftBranch) {
        delivered(result);
        setError(result.reason);
        if (result.reviewId && result.base && result.file && result.before && result.after &&
            ((result.field === "image" && result.container) ||
             (result.field === "replicas" && /^\d+$/.test(result.after)))) {
          setReview({
            ...selected, requestId: id, reviewId: result.reviewId,
            ...(result.field === "replicas" ? { replicas: Number(result.after) } :
              { container: result.container, image: result.after }),
          });
          setPending(true);
          setRetry(true);
        }
      } else delivered(result);
    } catch (e) {
      if (!recovery && tracking) setStale(true);
      if (recovery && e instanceof ProposalError && e.status === 404) {
        setRetry(true);
        setError("No pull request found. Retry the same reviewed request to resume draft creation.");
      } else setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function apply() {
    if (busy || !review?.requestId || (pending && !retry)) return;
    setBusy(true);
    setError("");
    setRetry(false);
    // Keep only the opaque receipt in this tab, without the review token.
    const id = review.requestId;
    try { sessionStorage.setItem(receipt, id); } catch { /* Storage is optional. */ }
    setSaved(id);
    try {
      const result = await request("apply", review);
      if (result.requestId !== id || !result.state || result.state === "reviewed") throw new ExchangeUnavailable();
      delivered(result);
    } catch (e) {
      if (e instanceof ExchangeUnavailable || (e instanceof ProposalError && e.status >= 500)) {
        setPending(true);
        await track(id, true);
      } else {
        // A conflict can arrive after the branch was created. Keep its
        // receipt available for lookup, but retire the old confirmation.
        setReview(undefined);
        setPending(false);
        setError((e as Error).message);
      }
    } finally {
      setBusy(false);
    }
  }

  function back() {
    setRecord(original);
    setReview(undefined);
    setError("");
    setRetry(false);
    setPending(false);
  }
  return { record, review, tracking, busy, error, saved, pending, retry, stale,
    field, setField, image, setImage, replicas, setReplicas, inspect, preview, apply, track, back };
}

function Image({ value }: { value?: string }) {
  if (!value) return <strong>Unverified</strong>;
  const [name, digest] = value.split("@");
  const index = name.lastIndexOf(":");
  const tag = index > name.lastIndexOf("/") ? name.slice(index + 1) : "";
  return <>
    <strong>{tag || digest?.slice(7, 19) || name}</strong>
    {(tag || digest) && <code>{value}</code>}
  </>;
}

export function Comparison({ record }: { record: WorkloadProposal }) {
  const replicas = record.field === "replicas";
  const before = record.state === "reviewed" ? (replicas ? "Configured" : "Running") : "Before";
  return <div className="deployment-compare deployment-diff">
    <div><span>{before}</span>{replicas ? <strong>{record.before}</strong> : <Image value={record.before} />}</div>
    <div><span>{record.reconciliation === "applied" ? "Applied" : "Proposed"}</span>{replicas ? <strong>{record.after}</strong> : <Image value={record.after} />}</div>
  </div>;
}

export function Source({ record }: { record: WorkloadProposal }) {
  return <section className="panel deployment-panel deployment-source">
    <div>
      <h2><GitBranch aria-hidden="true" /> Flux source</h2>
      <p>{record.repository || "Unverified"} {record.branch && " / " + record.branch}</p>
    </div>
    {record.file && <div><strong>Manifest</strong>
      <p>{record.sourceUrl?.startsWith("https://github.com/") ?
        <a href={record.sourceUrl} target="_blank" rel="noopener noreferrer">{record.file}</a> :
        <code>{record.file}</code>}</p>
    </div>}
    {record.base && <div><strong>Base commit</strong><p><code>{record.base}</code></p></div>}
    {record.kustomization && <div><strong>Kustomization</strong><p>{record.kustomization}</p></div>}
  </section>;
}

export function DeliveryRecord({ proposal }: { proposal: Proposal }) {
  const { record, saved, busy, track } = proposal;
  return <section className="panel deployment-panel">
    <h2>Delivery record</h2>
    {proposal.stale && <p className="deployment-warning">Last known delivery. Refresh to verify its current state.</p>}
    {record && <>
      {record.pullUrl?.startsWith("https://github.com/") && <Pair name="GitHub">
        <a href={record.pullUrl} target="_blank" rel="noopener noreferrer">Open pull request</a>
      </Pair>}
      {record.draftBranch && <Pair name="Draft branch"><code>{record.draftBranch}</code></Pair>}
      <Pair name="Checks">{record.checks || "Unknown"}</Pair>
      <Pair name="Merge">{record.merge || "Unknown"}</Pair>
      {record.mergeCommit && <Pair name="Merge commit"><code>{record.mergeCommit}</code></Pair>}
      <Pair name="Flux reconciliation">{record.reconciliation || "Unknown"}</Pair>
      <Pair name="Applied revision"><code>{record.appliedRevision || "Unverified"}</code></Pair>
      <Pair name="Deployment">{record.rollout || "Unknown"}</Pair>
      <Pair name="Service endpoints">{record.endpoints || "Unverified"}</Pair>
    </>}
    {!busy && !proposal.review && saved && saved !== record?.requestId &&
      <button disabled={busy} onClick={() => void track(saved)}>View last proposal</button>}
  </section>;
}

export function Decision({ proposal: p, close, configured, showSource }: {
  proposal: Proposal; close: () => void; configured?: number; showSource: () => void;
}) {
  const { record, busy, error, review, field } = p;
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (review) title.current?.focus();
  }, [review]);
  if (!record) return <section className="panel deployment-panel">
    {error ? <><p role="alert">{error}</p><button disabled={busy} onClick={() => void p.inspect()}>Refresh source</button></> :
      <p role="status">Checking Git source…</p>}
  </section>;
  const editing = record.state === "inspect";
  const expired = !review && record.state === "reviewed";
  const replicas = editing ? field === "replicas" : record.field === "replicas";
  const heading = review ? (review.reverseOf ? "Review revert" : replicas ? "Review replica change" : "Review image change") :
    expired ? "Review expired" : !editing ? "Git source unavailable" : replicas ? "Change replicas" : "Change image";
  return <form className="panel deployment-decision" onSubmit={event => {
    event.preventDefault();
    if (editing) void p.preview();
  }}>
    <div className="deployment-panel">
      <div className="deployment-line">
        <h2 tabIndex={-1} ref={title}>{heading}</h2>
        <button type="button" className="deployment-link" onClick={showSource}>Full digests</button>
      </div>
      {editing ? <>
        <div className="work-grid">
          {record.replicasAllowed && <label>Change
            <select value={field} disabled={busy} onChange={e => p.setField(e.target.value)}>
              <option value="image">Container image</option><option value="replicas">Replicas</option>
            </select>
          </label>}
          {!replicas && (record.containers?.length ?? 0) > 1 && <label>Container
            <select value={record.container} disabled={busy} onChange={event => {
              p.setImage("");
              void p.inspect(event.target.value);
            }}>{record.containers?.map(name => <option key={name}>{name}</option>)}</select>
          </label>}
        </div>
        <div className="deployment-compare">
          <div><span>{replicas ? "Configured" : "Running"}</span>
            {replicas ? <strong>{configured ?? "Unknown"}</strong> : <Image value={record.before} />}
          </div>
          {replicas ? <label>Proposed replicas
            <input required type="number" min={0} max={1000} disabled={busy} value={p.replicas}
              onChange={e => p.setReplicas(e.target.value)} />
          </label> : <label>Proposed image
            <textarea required spellCheck={false} rows={4} disabled={busy} value={p.image}
              placeholder="registry/path@sha256:…" onChange={e => p.setImage(e.target.value)} />
          </label>}
        </div>
        <p>{replicas ? "Only the replica count changes. Zero stops all replicas." :
          <>Use a full image reference with an immutable SHA-256 digest. Only the <b>{record.container}</b> image changes.</>}</p>
      </> : (review || expired) && <>
        <Comparison record={record} />
        <Pair name="Field"><code>{replicas ? "spec.replicas" : "spec.template.spec.containers[" + record.container + "].image"}</code></Pair>
        <Pair name="Base"><code>{record.branch} · {record.base}</code></Pair>
        <Pair name="Manifest"><code>{record.file}</code></Pair>
        {record.draftBranch && <Pair name="Reviewed branch"><code>{record.draftBranch}</code></Pair>}
        <p>GitHub approval and merge are required before Flux can apply this change.</p>
        {review?.reverseOf && <p>The current version stays in place until Flux applies the revert.</p>}
        {replicas && record.after === "0" && <p className="deployment-warning">This stops all replicas.</p>}
      </>}
      {!editing && !review && !expired && <p>{record.reason || "The source could not be verified."}</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {busy && <p role="status">Checking Git…</p>}
    </div>
    <div className="deployment-actions">
      <button type="button" disabled={busy} onClick={close}>{p.pending ? "Close" : "Cancel"}</button>
      {editing ? <>
        {error && <button type="button" disabled={busy} onClick={() => void p.inspect(record.container)}>Refresh source</button>}
        <button className="primary" disabled={busy}>Review change</button>
      </> : review ? <>
        {!p.pending && <button type="button" disabled={busy} onClick={p.back}>Back</button>}
        {p.pending && !p.retry ? <button type="button" disabled={busy} onClick={() => void p.track(review.requestId!, true)}>Check draft</button> :
          <button type="button" className="primary" disabled={busy} onClick={() => void p.apply()}>
            {p.retry ? "Retry same request" : "Create draft PR"}
          </button>}
      </> : <button type="button" disabled={busy} onClick={() => void p.inspect(record.container)}>Refresh source</button>}
    </div>
  </form>;
}
