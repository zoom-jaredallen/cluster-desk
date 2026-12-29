import { useEffect, useRef, useState, type ChangeEvent } from "react";
import { Braces, ChevronLeft, FileCode2, List, Plus, Search, Upload } from "lucide-react";
import type {
  ComponentSpec, ImageDeploymentDraftV1, ImageProfile, ImageProfiles, ImageResolution, StackDraft,
  StackFinding, StackReport, StackRequest,
} from "./api/generated";
import { Drawer, Warnings } from "./components";
import { digestPattern, parseReference } from "./image-deployment";
import { ExchangeUnavailable } from "./json-request";
import {
  LifecycleConflict, LifecycleNotice, LifecycleProblem, LifecycleReview, StackSteps, lifecycleBase, lifecyclePost,
  lifecycleRead, operationPath, useLifecycleSubmit,
} from "./stack-progress";

const LIMIT = 256 * 1024;
const newDraft = (namespace: string): StackDraft => ({ version: 1, name: "", namespace, components: [], volumes: [] });
const emptyDeployment = (namespace: string, name: string): ImageDeploymentDraftV1 => ({
  name, namespace, image: "", replicas: 1, cpuRequest: "100m", memoryRequest: "64Mi", environment: [], mounts: [], ports: [],
});

type Mode = "compose" | "yaml-import" | "visual" | "yaml";
type Intent = { body: StackRequest; result: StackReport; id: string };

export function exportStack(base: string, draft: StackDraft, signal: AbortSignal) {
  return lifecyclePost<StackReport>(base + "/import", { action: "template", draft }, signal).then(report => {
    if (!report.yaml) throw Error(report.message || "The template could not be exported. Check the draft and try again.");
    const url = URL.createObjectURL(new Blob([report.yaml], { type: "application/yaml" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = (draft.name || "stack") + "-template.yaml";
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
}

function SourceFindings({ findings }: { findings: StackFinding[] }) {
  if (!findings.length) return null;
  return <section className="panel lifecycle-panel" aria-label="Import findings">
    <h2>Import findings</h2>
    <ul className="lifecycle-findings">{findings.map((item, i) => <li key={i}>
      <strong>{item.line > 0 && "Line " + item.line + " · "}{item.field}</strong>
      <p>{item.message} {item.resolution}</p>
    </li>)}</ul>
  </section>;
}

function taggedReference(value: string) {
  const image = value.trim();
  const [first, ...path] = image.split("/");
  const qualified = path.length > 0 && (/[.:]/.test(first) || first === "localhost");
  const reference = parseReference(qualified ? image : "docker.io/" + (path.length ? image : "library/" + image));
  return reference && !digestPattern.test(reference.reference) ? reference : undefined;
}

function registryHost(host: string) {
  return host === "index.docker.io" || host === "registry-1.docker.io" ? "docker.io" : host;
}

function TaggedImagePin({ reference, namespace, pin }: {
  reference: NonNullable<ReturnType<typeof taggedReference>>;
  namespace: string;
  pin: (result: ImageResolution) => void;
}) {
  const request = useLifecycleSubmit();
  const [found, setFound] = useState<ImageProfile[]>([]);
  const [continuation, setContinuation] = useState("");
  const [searched, setSearched] = useState(false);
  const [selected, setSelected] = useState("");
  const base = lifecycleBase(namespace);
  const profile = found.find(row => row.id === selected) ?? (found.length === 1 ? found[0] : undefined);

  function readProfiles(next?: string) {
    void request.run(async signal => {
      const path = base + "/image-registries" + (next ? "?continue=" + encodeURIComponent(next) : "");
      const page = await lifecycleRead<ImageProfiles>(path, signal);
      const matches = page.items.filter(row => registryHost(row.host) === registryHost(reference.host) &&
        (reference.repository === row.repository || reference.repository.startsWith(row.repository + "/")));
      setFound(old => [...new Map([...(next ? old : []), ...matches].map(row => [row.id, row])).values()]);
      setContinuation(page.continue ?? "");
      setSearched(true);
    });
  }

  function resolve() {
    if (!profile) return;
    void request.run(async signal => {
      const result = await lifecyclePost<ImageResolution>(base + "/images/resolve", {
        profile: profile.id, repository: reference.repository, reference: reference.reference,
      }, signal);
      const expected = profile.host + "/" + reference.repository + "@" + result.digest;
      if (!digestPattern.test(result.digest) || result.image !== expected) {
        throw Error("The registry returned an unexpected image. Check the tag or enter a digest manually.");
      }
      if (result.state === "incompatible") throw Error("The registry did not report a compatible Linux platform for this image.");
      signal.throwIfAborted();
      pin(result);
    });
  }

  return <fieldset className="lifecycle-fieldset">
    <legend>Pin the image tag</legend>
    {request.error && <LifecycleProblem>{request.error}</LifecycleProblem>}
    {!searched && <button type="button" disabled={request.busy} onClick={() => readProfiles()}><Search size={16} /> Find approved registries</button>}
    {searched && !found.length && <p>{continuation ? "No matching profile in this page." : "No approved registry profile matches this image. Enter a digest manually."}</p>}
    {!!found.length && <div className="lifecycle-fields">
      <label>Registry profile<select value={profile?.id ?? ""} disabled={request.busy} onChange={event => setSelected(event.target.value)}>
        <option value="">Choose a profile</option>
        {found.map(row => <option key={row.id} value={row.id}>{row.id} · {row.host}/{row.repository}</option>)}
      </select></label>
      <button type="button" disabled={!profile || request.busy} onClick={resolve}>Resolve and pin image</button>
    </div>}
    {continuation && <button type="button" disabled={request.busy} onClick={() => readProfiles(continuation)}>Load more registry profiles</button>}
    {searched && <button type="button" disabled={request.busy} onClick={() => { setSelected(""); readProfiles(); }}>Refresh registry profiles</button>}
    {request.busy && <p role="status">Checking registry metadata…</p>}
  </fieldset>;
}

function ComponentFields({ component, draft, edit, pinImage, imageOnly }: {
  component: ComponentSpec;
  draft: StackDraft;
  edit: (next: ComponentSpec) => void;
  pinImage: (expected: string, image: string) => void;
  imageOnly: boolean;
}) {
  const current = component.deployment ?? emptyDeployment(draft.namespace, component.name);
  const [evidence, setEvidence] = useState<ImageResolution>();
  const tag = taggedReference(current.image);
  const patch = (changes: Partial<ImageDeploymentDraftV1>) => edit({
    ...component,
    image: changes.image ?? component.image,
    name: changes.name ?? component.name,
    deployment: { ...current, ...changes },
  });
  const names = draft.components.filter(row => row.id !== component.id);
  return <>
    <div className="lifecycle-fields">
      <label>Deployment name<input value={component.name} onChange={event => patch({ name: event.target.value })} readOnly={imageOnly} /></label>
      <label>Image<input value={current.image} onChange={event => {
        setEvidence(undefined);
        patch({ image: event.target.value, selection: undefined });
      }} placeholder="registry.example.test/app@sha256:…" spellCheck={false} /></label>
      {!imageOnly && <>
        <label>Replicas<input type="number" min={0} value={current.replicas} onChange={event => patch({ replicas: Number(event.target.value) })} /></label>
        <label>CPU request<input value={current.cpuRequest} onChange={event => patch({ cpuRequest: event.target.value })} placeholder="100m" /></label>
        <label>Memory request<input value={current.memoryRequest} onChange={event => patch({ memoryRequest: event.target.value })} placeholder="64Mi" /></label>
        <label>Container ports<input key={component.id} defaultValue={current.ports.join(", ")} onBlur={event => patch({ ports: event.target.value.split(",").map(value => value.trim()).filter(Boolean).map(Number) })} placeholder="8080, 9090" /></label>
        <label>Internal Service port<input type="number" min={1} max={65535} value={current.servicePort ?? ""} onChange={event => patch({ servicePort: event.target.value === "" ? undefined : Number(event.target.value) })} /></label>
        <label>Service target port<input type="number" min={1} max={65535} value={current.targetPort ?? ""} onChange={event => patch({ targetPort: event.target.value === "" ? undefined : Number(event.target.value) })} /></label>
        <label>Image pull Secret<input value={current.pullSecret ?? ""} onChange={event => patch({ pullSecret: event.target.value || undefined })} /></label>
      </>}
    </div>
    {tag && <TaggedImagePin key={current.image} reference={tag} namespace={draft.namespace} pin={result => {
      setEvidence(result);
      pinImage(current.image, result.image);
    }} />}
    {evidence?.image === current.image && <>
      <p role="status">Image pinned. {evidence.platforms?.length
        ? "Linux platforms reported: " + evidence.platforms.map(platform => platform.toUpperCase()).join(", ") + "."
        : "Linux platforms could not be verified."}</p>
      <Warnings items={evidence.warnings ?? []} summary="Image platform warnings" />
    </>}
    {imageOnly ? <p className="muted">Use an immutable image reference. This review changes the selected image.</p> : <>
      <p className="muted">A Service created here is internal (ClusterIP). Pin the image by digest before reviewing deployment.</p>
      <fieldset className="lifecycle-fieldset">
        <legend>HTTP readiness probe</legend>
        <label className="lifecycle-check"><input type="checkbox" checked={!!current.readiness} onChange={event => patch({
          readiness: event.target.checked ? { path: "/health", port: current.targetPort ?? current.ports[0] ?? 8080, initialDelaySeconds: 0, periodSeconds: 10 } : undefined,
        })} /> Wait for a ready HTTP response</label>
        {current.readiness && <div className="lifecycle-fields">
          <label>Probe path<input value={current.readiness.path} onChange={event => patch({ readiness: { ...current.readiness!, path: event.target.value } })} /></label>
          <label>Probe port<input type="number" min={1} max={65535} value={current.readiness.port} onChange={event => patch({ readiness: { ...current.readiness!, port: Number(event.target.value) } })} /></label>
        </div>}
      </fieldset>
      {!!names.length && <fieldset className="lifecycle-fieldset">
        <legend>Depends on</legend>
        {names.map(row => <label key={row.id} className="lifecycle-check">
          <input type="checkbox" checked={component.dependsOn?.includes(row.id) ?? false} onChange={event => edit({
            ...component, dependsOn: event.target.checked ? [...(component.dependsOn ?? []), row.id] : component.dependsOn?.filter(id => id !== row.id),
          })} /> {row.name || "Unnamed component"}
        </label>)}
      </fieldset>}
      <fieldset className="lifecycle-fieldset">
        <legend>Environment references</legend>
        <p className="muted">Reference existing keys in this namespace.</p>
        {current.environment.map((row, i) => {
          const set = (updates: Partial<typeof row>) => patch({ environment: current.environment.map((entry, j) => j === i ? { ...entry, ...updates } : entry) });
          return <div className="lifecycle-fields lifecycle-binding" key={i}>
            <label>Variable name<input value={row.name} onChange={e => set({ name: e.target.value })} /></label>
            <label>Reference kind<select value={row.kind} onChange={e => set({ kind: e.target.value })}><option>Secret</option><option>ConfigMap</option></select></label>
            <label>Reference name<input value={row.source} onChange={e => set({ source: e.target.value })} /></label>
            <label>Reference key<input value={row.key} onChange={e => set({ key: e.target.value })} /></label>
            <button type="button" onClick={() => patch({ environment: current.environment.filter((_, j) => i !== j) })}>Remove reference</button>
          </div>;
        })}
        <button type="button" onClick={() => patch({ environment: [...current.environment, { name: "", kind: "Secret", source: "", key: "" }] })}><Plus size={15} /> Add reference</button>
      </fieldset>
      <fieldset className="lifecycle-fieldset">
        <legend>Volume mounts</legend>
        {current.mounts.map((row, i) => {
          const set = (updates: Partial<typeof row>) => patch({ mounts: current.mounts.map((entry, j) => j === i ? { ...entry, ...updates } : entry) });
          return <div className="lifecycle-fields lifecycle-binding" key={i}>
            <label>Volume slot<select value={row.claim} onChange={e => set({ claim: e.target.value })}><option value="">Choose a slot</option>
              {draft.volumes.map(volume => <option key={volume.slot} value={volume.slot}>{volume.slot}</option>)}</select></label>
            <label>Mount path<input value={row.mountPath} onChange={e => set({ mountPath: e.target.value })} placeholder="/var/lib/data" /></label>
            <label className="lifecycle-check"><input type="checkbox" checked={row.readOnly} onChange={e => set({ readOnly: e.target.checked })} /> Read-only mount</label>
            <button type="button" onClick={() => patch({ mounts: current.mounts.filter((_, j) => i !== j) })}>Remove mount</button>
          </div>;
        })}
        <button type="button" disabled={!draft.volumes.length} onClick={() => patch({ mounts: [...current.mounts, { claim: "", mountPath: "", readOnly: false }] })}><Plus size={15} /> Add mount</button>
      </fieldset>
    </>}
  </>;
}

export function StackEditor({ base, namespace, writable, mode: initialMode, initial, initialComponent = "", close, open, onDirty }: {
  base: string;
  namespace: string;
  writable: boolean;
  mode: Mode;
  initial?: StackReport;
  initialComponent?: string;
  close: () => void;
  open: (report: StackReport, requestId: string) => void;
  onDirty: (value: boolean | "busy" | "saved") => void;
}) {
  const [mode, setMode] = useState<Mode>(initialMode);
  const [draft, setDraft] = useState(initial?.draft ?? newDraft(namespace));
  const [source, setSource] = useState("");
  const [findings, setFindings] = useState<StackFinding[]>([]);
  const [yaml, setYAML] = useState("");
  const [yamlChanged, setYAMLChanged] = useState(false);
  const [sourceError, setSourceError] = useState("");
  const [selected, setSelected] = useState(initialComponent);
  const [review, setReview] = useState<Intent>();
  const [dirty, setDirty] = useState(false);
  const [discard, confirmDiscard] = useState(false);
  const request = useLifecycleSubmit();
  const revision = useRef(0);
  const reviewOpener = useRef<HTMLButtonElement>(null);
  const imageOnly = !!initial;
  const component = draft.components.find(row => row.id === selected) ?? draft.components[0];
  const imageChanges = imageOnly ? draft.components.filter(row => row.image !== initial.draft?.components.find(previous => previous.id === row.id)?.image) : [];
  const sourceRequiresCorrection = findings.some(finding => finding.blocking && (
    finding.message === "This Compose field has no supported stack mapping." ||
    !/^(name|services|volumes\.[^.]+)$|\.(image|volumes|environment|replicas|scale|ports|expose|depends_on)$/.test(finding.field)
  ));
  useEffect(() => {
    if (!dirty && !request.busy) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty, request.busy]);
  const validSize = (value: string) => new TextEncoder().encode(value).length <= LIMIT;

  // A file read, conversion or review can only complete for its original input.
  useEffect(() => () => { revision.current++; }, []);

  function invalidateReview() {
    revision.current++;
    setReview(undefined);
  }

  async function readDraft(path: string, body: StackRequest, signal: AbortSignal) {
    const started = ++revision.current;
    try {
      const result = await lifecyclePost<StackReport>(base + path, body, signal);
      if (started === revision.current && !signal.aborted) return result;
    } catch (error) {
      if (started === revision.current && !signal.aborted) throw error;
    }
  }

  function change(next: StackDraft) {
    invalidateReview();
    setDraft(next);
    setDirty(true);
    onDirty(true);
  }

  function editSource(value: string, editingYAML: boolean) {
    invalidateReview();
    if (editingYAML) {
      setYAML(value);
      setYAMLChanged(true);
    } else setSource(value);
    setSourceError("");
    request.clearError();
    setDirty(true);
    onDirty(true);
  }

  async function file(event: ChangeEvent<HTMLInputElement>) {
    const imported = event.target.files?.[0];
    event.target.value = "";
    if (!imported) return;
    const started = ++revision.current;
    if (imported.size > LIMIT) {
      setSourceError("Choose a file of 256 KiB or less.");
      return;
    }
    try {
      const text = await imported.text();
      if (started === revision.current) editSource(text, mode === "yaml");
    } catch {
      if (started !== revision.current) return;
      setSourceError("The file could not be read. Try selecting it again.");
    }
  }

  function convert(visual: boolean) {
    const fromCompose = mode === "compose";
    const value = mode === "yaml" ? yaml : source;
    if (!validSize(value)) {
      setSourceError("Use source of 256 KiB or less.");
      return;
    }
    if (mode === "yaml" && !yamlChanged) {
      setMode("visual");
      request.clearError();
      return;
    }
    void request.run(async signal => {
      const body = mode === "visual" ? { draft } : fromCompose ? { compose: value } : { yaml: value };
      const result = await readDraft("/import", body, signal);
      if (!result) return;
      if (!result.draft && fromCompose && result.namespace === namespace) setFindings(result.findings ?? []);
      if (!result.draft || result.namespace !== namespace)
        throw Error(result.message || result.blockers?.join(" ") || "Conversion failed. The last valid draft is available in Visual.");
      if (result.findings?.some(row => row.blocking) && mode === "yaml")
        throw Error(result.findings.filter(row => row.blocking).map(row => "Line " + row.line + " · " + row.message + " " + row.resolution).join(" "));
      if (mode !== "compose" && !fromCompose && visual && sourceRequiresCorrection)
        throw Error("Correct the blocking fields in the Compose source and convert it again.");
      setYAML(result.yaml ?? "");
      setYAMLChanged(false);
      if (mode !== "visual" || !findings.length) setFindings(result.findings ?? []);
      if (mode !== "visual") change(result.draft);
      setMode(visual ? "visual" : "yaml");
    });
  }

  function preview() {
    void request.run(async signal => {
      const body = { draft, action: imageOnly ? "update" : "create", operationId: initial?.requestId };
      const result = await readDraft("/review", body, signal);
      if (!result) return;
      if (result.namespace !== namespace) throw Error("The review belongs to another namespace. Reopen the editor.");
      setReview({ body, result, id: crypto.randomUUID() });
    });
  }

  function apply(confirmation: string) {
    if (!review) return;
    const { id, body, result } = review;
    onDirty("busy");
    void request.run(async signal => {
      try {
        let receipt: StackReport;
        try {
          receipt = await lifecyclePost<StackReport>(base + "/apply", { ...body, requestId: id, reviewId: result.reviewId, confirmation }, signal);
        } catch (reason) {
          if (reason instanceof LifecycleConflict) setReview(undefined);
          if (!(reason instanceof ExchangeUnavailable)) throw reason;
          const recovered = await lifecycleRead<StackReport>(operationPath(base, id), signal).catch(() => undefined);
          if (!recovered) throw Error("The operation could not be read. Check stack history or retry this confirmation to recover the same request.");
          receipt = recovered;
        }
        if (receipt.namespace !== namespace) throw Error("The operation belongs to another namespace.");
        onDirty("saved");
        open(receipt, receipt.requestId || id);
      } catch (reason) {
        if (!signal.aborted) onDirty(true);
        throw reason;
      }
    });
  }

  function addComponent() {
    const id = "component-" + crypto.randomUUID().slice(0, 8);
    change({ ...draft, components: [...draft.components, { id, name: "", container: "main", kind: "Deployment",
      image: "", deployment: emptyDeployment(namespace, "") }] });
    setSelected(id);
  }

  function pinImage(id: string, expected: string, image: string) {
    invalidateReview();
    setDraft(previous => ({
      ...previous,
      components: previous.components.map(row => row.id === id && row.deployment?.image === expected
        ? { ...row, image, deployment: { ...row.deployment, image, selection: undefined } }
        : row),
    }));
    setDirty(true);
    onDirty(true);
  }

  function removeComponent() {
    change({ ...draft, components: draft.components.filter(row => row.id !== component.id).map(row => ({
      ...row, dependsOn: row.dependsOn?.filter(id => id !== component.id),
    })) });
  }

  function addVolume() {
    let index = draft.volumes.length + 1;
    while (draft.volumes.some(row => row.slot === "volume-" + index)) index++;
    change({ ...draft, volumes: [...draft.volumes, { slot: "volume-" + index, create: false }] });
  }

  const title = imageOnly ? "Edit stack images" : mode === "compose" ? "Import Compose" : mode === "yaml-import" ? "Import stack YAML" : "Stack draft";
  return <div className="lifecycle-editor">
    <header className="lifecycle-section-heading">
      <div><button type="button" className="lifecycle-text-button" disabled={request.busy} onClick={() => dirty ? confirmDiscard(true) : close()}><ChevronLeft size={16} /> Back to stacks</button><h2>{title}</h2></div>
      {!imageOnly && (mode === "visual" || mode === "yaml") && <div className="lifecycle-actions" role="group" aria-label="Draft format">
        <button type="button" aria-pressed={mode === "visual"} onClick={() => mode === "yaml" && convert(true)} disabled={request.busy}><List size={16} /> Visual</button>
        <button type="button" aria-pressed={mode === "yaml"} onClick={() => mode === "visual" && convert(false)} disabled={request.busy || sourceRequiresCorrection}><Braces size={16} /> YAML</button>
      </div>}
    </header>
    {request.error && !review && <LifecycleProblem>{request.error}</LifecycleProblem>}
    {sourceError && <LifecycleProblem>{sourceError}</LifecycleProblem>}
    {request.busy && !review && <p role="status">Working on the stack draft…</p>}
    {mode !== "visual" ? <section className="panel lifecycle-panel lifecycle-source">
      <label>{mode === "compose" ? "Compose source" : "Stack YAML"}
        <textarea value={mode === "yaml" ? yaml : source} spellCheck={false} disabled={request.busy}
          onChange={event => editSource(event.target.value, mode === "yaml")} />
      </label>
      {mode === "compose" && <SourceFindings findings={findings} />}
      <p className="muted">{mode === "compose" ? "Conversion maps supported fields to a draft in this namespace. Use references for sensitive values."
        : "Use the stack draft format exported by Cluster Desk. Invalid YAML leaves the last valid draft available."}</p>
      <div className="lifecycle-actions">
        {mode === "yaml" ? <>{yamlChanged && <button disabled={request.busy} onClick={() => { setMode("visual"); setYAMLChanged(false); request.clearError(); setSourceError(""); }}>Discard YAML edits</button>}</> : <>
          <label className="lifecycle-file"><Upload size={16} /> Choose file<input type="file" onChange={event => void file(event)} accept=".yaml,.yml,text/yaml,application/yaml" disabled={request.busy} /></label>
          <button className="primary" disabled={!source.trim() || request.busy} onClick={() => convert(true)}><FileCode2 size={16} /> {mode === "compose" ? "Convert Compose" : "Open YAML draft"}</button>
        </>}
      </div>
    </section> : <>
      <SourceFindings findings={findings} />
      {sourceRequiresCorrection && <LifecycleProblem>Correct the blocking fields in Compose and convert it again. <button onClick={() => setMode("compose")}>Edit Compose source</button></LifecycleProblem>}
      {!imageOnly && <section className="panel lifecycle-panel lifecycle-fields">
        <label>Stack name<input value={draft.name} onChange={e => change({ ...draft, name: e.target.value })} /></label>
        <p>Destination namespace <strong>{namespace}</strong></p>
      </section>}
      <div className="lifecycle-master">
        <section className="panel lifecycle-panel">
          <div className="lifecycle-section-heading"><h2>Components</h2>
            {!imageOnly && <button disabled={draft.components.length >= 20} onClick={addComponent}><Plus size={16} /> Add component</button>}
          </div>
          {!draft.components.length && <p>Add a Deployment to start the draft.</p>}
          <ul className="lifecycle-selection">{draft.components.map(row => <li key={row.id}>
            <button aria-pressed={component.id === row.id} onClick={() => setSelected(row.id)}>{row.name || "Unnamed component"}</button>
          </li>)}</ul>
        </section>
        {component && <section className="panel lifecycle-panel">
          <h2>{component.name || "Component settings"}</h2>
          <ComponentFields key={component.id} component={component} draft={draft} imageOnly={imageOnly}
            pinImage={(expected, image) => pinImage(component.id, expected, image)}
            edit={next => change({ ...draft, components: draft.components.map(row => row.id === next.id ? next : row) })} />
          {!imageOnly && <button onClick={removeComponent}>Remove component</button>}
        </section>}
      </div>
      {!imageOnly && <section className="panel lifecycle-panel">
        <div className="lifecycle-section-heading"><h2>Storage bindings</h2><button disabled={draft.volumes.length >= 20} onClick={addVolume}><Plus size={16} /> Add volume slot</button></div>
        <p>Use an existing claim or create an empty claim. Move host data separately. Stack retirement retains these claims.</p>
        {draft.volumes.map((volume, index) => {
          const edit = (updates: Partial<typeof volume>) => change({
            ...draft, volumes: draft.volumes.map((row, i) => i === index ? { ...row, ...updates } : row),
          });
          return <fieldset key={volume.slot} className="lifecycle-fieldset">
            <legend>{volume.slot}</legend>
            <div className="lifecycle-fields">
              <label>Storage binding<select value={volume.create ? "new" : "existing"} onChange={e => edit({ create: e.target.value === "new", size: undefined, storageClass: undefined })}><option value="existing">Existing claim</option><option value="new">New empty claim</option></select></label>
              <label>Claim name<input value={volume.claim ?? ""} onChange={e => edit({ claim: e.target.value })} /></label>
              {volume.create && <>
                <label>Size<input value={volume.size ?? ""} onChange={e => edit({ size: e.target.value })} placeholder="20Gi" /></label>
                <label>StorageClass<input value={volume.storageClass ?? ""} onChange={e => edit({ storageClass: e.target.value })} placeholder="Namespace default" /></label>
              </>}
            </div>
          </fieldset>;
        })}
      </section>}
      <div className="lifecycle-actions">
        {!imageOnly && <button disabled={!draft.components.length || request.busy || sourceRequiresCorrection}
          onClick={() => void request.run(signal => exportStack(base, draft, signal))}>Download redacted template</button>}
        {imageOnly && imageChanges.length !== 1 && <span>Choose exactly one component image to update.</span>}
        {writable ? <button className="primary" ref={reviewOpener} disabled={request.busy || !draft.name || !draft.components.length || sourceRequiresCorrection || (imageOnly && imageChanges.length !== 1)} onClick={preview}>{imageOnly ? "Review image changes" : "Review deployment"}</button>
          : <p>Stack deployment is unavailable in this namespace. You can edit and export drafts.</p>}
      </div>
    </>}
    {discard && <Drawer title="Discard this draft?" onClose={() => confirmDiscard(false)} footer={
      <div className="lifecycle-actions"><button onClick={() => confirmDiscard(false)}>Keep editing</button><button onClick={() => { onDirty(false); close(); }}>Discard draft</button></div>
    }><p>Unsaved changes to the stack draft will be lost.</p></Drawer>}
    {review && <LifecycleReview title={imageOnly ? "Review image changes" : "Review deployment"} applyLabel={imageOnly ? "Apply image changes" : "Deploy stack"} apply={apply}
      canApply={writable} close={() => {
        setReview(undefined);
        request.clearError();
        window.requestAnimationFrame(() => reviewOpener.current?.focus());
      }} busy={request.busy} error={request.error} report={review.result}>
      <p><strong>{review.body.draft?.name}</strong> in namespace <strong>{namespace}</strong>.</p>
      {!imageOnly && <p>Services created in this operation are internal. Claims are retained if the stack is retired.</p>}
      {imageOnly && imageChanges.map(row => <dl key={row.id} className="lifecycle-facts">
        <div><dt>Component</dt><dd>{row.name} / {row.container}</dd></div>
        <div><dt>Running image</dt><dd><code>{initial?.draft?.components.find(old => old.id === row.id)?.image}</code></dd></div>
        <div><dt>Proposed image</dt><dd><code>{row.image}</code></dd></div>
      </dl>)}
      <StackSteps report={review.result} />
    </LifecycleReview>}
  </div>;
}
