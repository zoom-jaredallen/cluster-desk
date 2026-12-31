import { vmSubmission } from "./vm-submission";
import { useBoot } from "./boot";
import { useGuestNetwork } from "./guest-network";
import { BootKeys } from "./ssh-keys";
import { NamespaceField } from "./access";
import { useLayoutEffect, useState } from "react";
import type { FormEvent } from "react";
import { Drawer } from "./components";
import type {
  Disk,
  VMCreate,
  Node,
} from "./api/generated";
import { TemplatePanel } from "./template-panel";
import { NodePlacement } from "./placement";
import { validNamespace } from "./model";
import { useInstanceTypes } from "./create-vm-types";
import { ComputeSettings } from "./vm-compute";
import { VMReview } from "./vm-review";
import {
  Settings2,
  AlertCircle,
  CheckCircle2,
  ChevronRight,
  Cpu,
  HardDrive,
  Network,
  Server,
} from "lucide-react";
import {
  MediaPicker,
  modes,
  useTopology,
} from "./boot-media";
import {
  evaluatePlacement, nodeChoice, selectMedia, type NodeChoice, type Mode, type TypeName,
} from "./vm-placement";
import server from "./vm-server.svg";
import "./create-vm.css";

export function CreateVM({
  sourceDisk,
  used,
  dedicatedArm64,
  showKeys,
  namespace,
  allowed,
  disks,
  nodes,
  onDone,
  onClose,
}: {
  sourceDisk?: Disk;
  used: Set<string>;
  dedicatedArm64?: boolean;
  showKeys?: boolean;
  namespace: string;
  allowed?: string[];
  disks: Disk[];
  nodes: Node[];
  onDone: (name: string, ns: string, uid?: string) => void;
  onClose: () => void;
}) {
  const [ns, setNS] = useState(namespace || allowed?.[0] || "default"),
    [name, setName] = useState(""),
    [override, setArch] = useState<VMCreate["architecture"]>(),
    [mode, setMode] = useState<Mode>("disk"),
    [cpu, setCPU] = useState(2),
    [memoryGiB, setRam] = useState(2),
    [disk, setDisk] = useState(sourceDisk?.uid ?? ""),
    [targetUID, setTargetUID] = useState(""),
    [confirmed, setConfirmed] = useState(false),
    [hostname, setHostname] = useState(""),
    [key, setKey] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");

  const [source, setSource] = useState(""),
    [profile, setProfile] = useState<TypeName>(),
    [review, setReview] = useState(""),
    [summary, showSummary] = useState(false);

  const [focus, setFocus] = useState<{ id: string }>();
  function edit(id: string) {
    setReview("");
    showSummary(false);
    setFocus({ id });
    setError("");
  }
  useLayoutEffect(() => {
    if (!focus) return;
    const el = document.getElementById("build-" + focus.id);
    el?.focus({ preventScroll: true });
    el?.scrollIntoView({ block: "start" });
  }, [focus]);
  const { items, install, method, boot, target, firstBoot } = selectMedia({
    disks, ns, disk, sourceDisk, targetUID, mode,
  });
  const bootTopology = useTopology(boot);
  const targetTopology = useTopology(target);
  const [revision, reset] = useState(0);
  const [nodeReview, renewNodeReview] = useState(0);
  const [choice, selectNode] = useState<NodeChoice>();
  const { list, refresh } = useInstanceTypes(validNamespace(ns) ? ns : "");
  const types = list?.items ?? [];
  const sizing = evaluatePlacement({
    ns, disk, targetUID, sourceDisk, mode, boot, target, used, confirmed,
    bootTopology, targetTopology, nodes, override, revision, choice,
    types, profile, cpu, memoryGiB,
  });
  const {
    chosen, sizes, computeReady, architecture,
    scope, suggestedNode, hint, eligible, placement, conflict, media,
    locality, uncertain, conflictSection, lost,
  } = sizing;
  if (choice && choice.scope !== scope) selectNode(undefined);
  if (lost) {
    // Discard the child’s UID and tolerations too. Going Back must fetch fresh evidence.
    selectNode({ scope, kind: "pending" });
    renewNodeReview(v => v + 1);
  }
  function resetPlacement() {
    reset(v => v + 1);
  }
  const identity = identityIssue(ns, name, allowed);
  const network = useGuestNetwork(
    ns,
    placement,
    !!firstBoot,
    JSON.stringify([disk, architecture, scope]),
  );
  const startup = useBoot(
    architecture,
    mode !== "disk",
    install,
    boot?.name ?? "",
    target?.name ?? "",
    placement?.node ?? "",
    network.plan,
  );
  const checks = [
    ["identity", identity, "Name and namespace"],
    ["media", media, "Boot media selected"],
    [
      "compute",
      computeReady ? "" : "Check sizing or instance type",
      "Compute configured",
    ],
    [
      conflictSection,
      conflict,
      placement ? "Named node confirmed" : "Automatic scheduling",
    ],
    ["network", network.issue, "Networking configured"],
    ["firmware", startup.issue, "Boot settings configured"],
  ] as const;
  const issue = checks.find(([, message]) => !!message);
  const blocked = !!issue;
  const snapshot = JSON.stringify([
    ns,
    name,
    mode,
    disk,
    targetUID,
    architecture,
    placement,
    chosen,
    cpu,
    memoryGiB,
    hostname,
    key,
    bootTopology,
    targetTopology,
    network.plan,
    startup.request,
  ]);
  const changed = !!review && review !== snapshot;
  function selectDisk(uid: string) {
    setDisk(uid);
    resetPlacement();
    setTargetUID("");
    setConfirmed(false);
    setHostname("");
    setKey("");
    setError("");
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    const decision = vmSubmission({
      name, boot, target, install, confirmed, firstBoot: !!firstBoot, hostname, key,
      validIdentity: !identity, validHostname: validNamespace(hostname), blocked, changed,
      placement, reviewed: !!review, chosen, architecture, cpu, memoryGiB,
      networkPlan: network.plan, startup: startup.request,
    });
    if (decision.kind === "blocked") {
      if (decision.error) setError(decision.error);
      return;
    }
    if (decision.kind === "review") {
      setReview(snapshot);
      showSummary(false);
      setFocus({ id: "review" });
      setError("");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const r = await fetch(
        "/api/v1/namespaces/" + encodeURIComponent(ns) + "/vms",
        {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-ClusterDesk-Request": "1",
          },
          credentials: "same-origin",
          body: JSON.stringify(decision.body),
        },
      );
      if (r.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      if (!r.ok) {
        const b = await r.json().catch(() => ({}));
        throw Error(b.message || "VM creation failed (" + r.status + ")");
      }
      const created = await r.json().catch(() => ({}));
      onDone(name, ns, created?.uid);
    } catch (e) {
      setError(e instanceof Error ? e.message : "VM creation failed");
    } finally {
      setBusy(false);
    }
  }

  const consequence = install
    ? "The installer can overwrite " +
      (target?.name || "the target disk") +
      ". The ISO stays read-only."
    : mode === "live"
      ? "Boot the ISO read-only without an installation disk."
      : "When started, the guest writes to the existing disk. No copy is created. To keep the original unchanged, make a separate copy under Disks first.";
  const jump = (id: string) => (
    <button
      type="button"
      disabled={busy}
      aria-label={"Edit " + id}
      onClick={() => edit(id)}
    >
      Edit
    </button>
  );
  return (
    <Drawer
      title="Create virtual machine"
      onClose={() => {
        if (!busy) onClose();
      }}
      footer={
        <>
          {issue && (
            <button
              type="button"
              className="builder-issue"
              disabled={busy}
              onClick={() => edit(issue[0])}
            >
              {issue[1]}
            </button>
          )}
          <button disabled={busy} onClick={onClose}>
            Cancel
          </button>
          {review && (
            <button disabled={busy} onClick={() => edit("identity")}>
              Back
            </button>
          )}
          <button
            className="primary"
            form="vm-create"
            type="submit"
            disabled={busy || blocked || changed}
          >
            {busy ? "Creating…" : review ? "Create VM" : "Review VM"}
          </button>
        </>
      }
    >
      <div className="vm-builder">
        <button
          className="summary-toggle"
          type="button"
          aria-expanded={summary}
          aria-controls="build-summary"
          onClick={() => showSummary(!summary)}
        >
          VM summary <ChevronRight />
        </button>
        <div className="builder-grid" data-summary={summary}>
          <div className="builder-pane">
            <div hidden={!!review}>
              <TemplatePanel
                disabled={busy}
                settings={
                  profile
                    ? {
                        version: 2,
                        architecture,
                        instanceType: profile,
                        bootMethod: method,
                      }
                    : {
                        version: 1,
                        architecture,
                        cpu,
                        memoryGiB,
                        bootMethod: method,
                      }
                }
                onApply={(template) => {
                  if (sourceDisk && template.bootMethod !== "boot") {
                    setError("Choose a template that boots an existing disk.");
                    return;
                  }
                  network.clear();
                  startup.clear();
                  setSource(template.name);
                  setArch(template.architecture);
                  if (template.version === 1) {
                    setCPU(template.cpu);
                    setRam(template.memoryGiB);
                    setProfile(undefined);
                  } else setProfile(template.instanceType);
                  setMode(
                    template.bootMethod === "boot"
                      ? "disk"
                      : template.bootMethod,
                  );
                  selectDisk(sourceDisk?.uid ?? "");
                  refresh();
                  edit("identity");
                }}
              />
            </div>
            <form id="vm-create" onSubmit={submit}>
              <fieldset hidden={!!review} disabled={busy || !!review}>
                <section id="build-identity" tabIndex={-1}>
                  <h3>Virtual machine</h3>
                  <div className="builder-row">
                    <label className="field">
                      VM name
                      <input
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        required
                        maxLength={63}
                        placeholder="e.g. ubuntu-lab"
                      />
                    </label>
                    <NamespaceField
                      value={ns}
                      allowed={allowed}
                      disabled={!!sourceDisk}
                      scopeLocked={!!namespace && !sourceDisk}
                      scopeHint="Change scope in the top bar."
                      onChange={(value) => {
                        network.clear();
                        startup.clear();
                        setNS(value);
                        refresh();
                        selectDisk("");
                      }}
                    />
                  </div>
                </section>
                <section id="build-media" tabIndex={-1}>
                  <h3>Boot source</h3>
                  {!sourceDisk && (
                    <div className="media-modes">
                      {modes.map(([m, title, img]) => (
                        <button
                          type="button"
                          key={m}
                          aria-pressed={mode === m}
                          onClick={() => {
                            if (m !== mode) {
                              setMode(m);
                              selectDisk("");
                            }
                          }}
                        >
                          <img alt="" src={img} />
                          {title}
                        </button>
                      ))}
                    </div>
                  )}
                  <MediaPicker
                    key={ns + mode}
                    role={mode}
                    items={items}
                    used={used}
                    selected={boot}
                    choose={selectDisk}
                    locked={!!sourceDisk}
                  />
                  {install && (
                    <>
                      <MediaPicker
                        key={ns + "target"}
                        role="target"
                        items={items}
                        used={used}
                        selected={target}
                        choose={(uid) => {
                          setTargetUID(uid);
                          setConfirmed(false);
                          resetPlacement();
                        }}
                      />
                      <p>
                        Targets must have been created blank. They may now
                        contain data.
                      </p>
                      {target && (
                        <p>
                          <label>
                            <input
                              type="checkbox"
                              required
                              checked={confirmed}
                              onChange={(e) => setConfirmed(e.target.checked)}
                            />{" "}
                            I confirm that {target.name} can be overwritten by
                            the installer.
                          </label>
                        </p>
                      )}
                    </>
                  )}
                  {boot && <p className="disk-impact">{consequence}</p>}
                  {disk && media && <p role="status">{media}</p>}
                </section>
                <ComputeSettings
                  sizing={sizing} ns={ns} profile={profile} list={list} refresh={refresh}
                  hasNodes={!!nodes.length} override={override} dedicatedArm64={dedicatedArm64}
                  cpu={cpu} memoryGiB={memoryGiB} setCPU={setCPU} setRam={setRam} setProfile={setProfile}
                  chooseArchitecture={arch => { setArch(arch); resetPlacement(); }}
                />
                <section id="build-placement" tabIndex={-1}>
                  <h3>Placement</h3>
                  <p>{locality}</p>
                  {hint && bootTopology?.state === "unknown" && (
                    <p>
                      The claim was provisioned on {hint}. This is only a hint.
                    </p>
                  )}
                  <NodePlacement
                    key={scope + ":" + nodeReview}
                    initialNode={suggestedNode}
                    automatic
                    nodes={eligible}
                    architecture={architecture}
                    value={placement}
                    onChange={(value) => selectNode(nodeChoice(scope, value, nodes))}
                    hint="Clear the field for automatic scheduling. Confirm a named host and its tolerations below."
                  />
                  {placement && (
                    <button type="button" onClick={resetPlacement}>
                      Reset node review
                    </button>
                  )}
                  {conflict && (
                    <p role="status" className="placement-warning">
                      {conflict}
                    </p>
                  )}
                </section>
                {network.editor}
                {startup.editor}
                <section id="build-access" tabIndex={-1}>
                  {firstBoot && (
                    <details>
                      <summary>
                        <span>First boot (optional)</span> ·{" "}
                        {hostname || "Image hostname"} ·{" "}
                        {key.trim() ? "SSH key set" : "No added SSH key"}
                      </summary>
                      <p>
                        Use these settings with images that support cloud-init
                        NoCloud. Anyone who can read the Kubernetes VM can see
                        them.
                      </p>
                      <label className="field">
                        Guest hostname
                        <input
                          value={hostname}
                          maxLength={63}
                          placeholder="e.g. lab-01"
                          onChange={(e) => setHostname(e.target.value)}
                        />
                      </label>
                      {showKeys && (
                        <BootKeys namespace={ns} value={key} choose={setKey} />
                      )}
                      <label className="field">
                        SSH public key
                        <input
                          autoComplete="off"
                          spellCheck={false}
                          maxLength={8192}
                          value={key}
                          placeholder="ssh-ed25519 …"
                          onChange={(e) => setKey(e.target.value)}
                        />
                        <small>
                          Use one public key for the image’s default user. Never
                          enter a private key.
                        </small>
                      </label>
                    </details>
                  )}
                </section>
              </fieldset>
              {review && (
                <VMReview
                  sizing={sizing} ns={ns} name={name} source={source} dedicatedArm64={dedicatedArm64}
                  boot={boot} target={target} install={install} firstBoot={!!firstBoot} hostname={hostname}
                  publicKey={key} network={network.review} startup={startup.review} consequence={consequence}
                  changed={changed} jump={jump}
                />
              )}
            </form>
          </div>
          <aside
            className="builder-side"
            id="build-summary"
            aria-label="VM summary"
          >
            <h3>VM summary</h3>
            <img src={server} alt="" />
            <strong>{name || "New virtual machine"}</strong>
            <p>
              {ns || "Choose namespace"} · {architecture.toUpperCase()}
            </p>
            {(
              [
                [
                  HardDrive,
                  "Boot source",
                  boot?.name || "Choose media",
                  "media",
                ],
                [Cpu, "Compute", sizes, "compute"],
                [
                  Server,
                  "Placement",
                  placement?.node ||
                    (placement === null ? "Confirm host" : "Automatic"),
                  "placement",
                ],
                [Network, "Network", network.title, "network"],
                [Settings2, "Firmware", startup.label, "firmware"],
              ] as const
            ).map(([Icon, label, value, id]) => (
              <button
                type="button"
                key={id}
                disabled={busy}
                onClick={() => edit(id)}
              >
                <Icon />
                <span>
                  <small>{label}</small>
                  {value}
                </span>
                <ChevronRight />
              </button>
            ))}
            <h3>Before creation</h3>
            <div className="builder-checks" aria-live="polite">
              {checks.map(([id, issue, ok]) => (
                <button
                  key={ok}
                  type="button"
                  disabled={busy}
                  onClick={() => edit(id)}
                >
                  {issue || (id === "placement" && uncertain) ? (
                    <AlertCircle />
                  ) : (
                    <CheckCircle2 />
                  )}
                  {issue ||
                    (id === "placement" && uncertain
                      ? "Verify storage placement"
                      : ok)}
                </button>
              ))}
            </div>
            <p>
              The VM will be stopped. Start it from its workspace when ready.
            </p>
          </aside>
        </div>
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
      </div>
    </Drawer>
  );
}


function identityIssue(ns: string, name: string, allowed?: string[]) {
  if (!ns || !validNamespace(ns) || (allowed && !allowed.includes(ns))) return "Choose a writable namespace";
  if (!name || !validNamespace(name)) return "Enter a valid VM name";
  return "";
}
