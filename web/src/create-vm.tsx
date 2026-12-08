import { BootKeys, BootReview } from "./ssh-keys";
import { NamespaceField } from "./access";
import { useLayoutEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { Drawer, Pair } from "./components";
import type {
  Disk,
  Node,
  Placement,
  VMCreate,
  InstanceTypeRef,
} from "./api/generated";
import { TemplatePanel } from "./template-panel";
import { NodePlacement } from "./placement";
import { validNamespace } from "./model";
import { useInstanceTypes } from "./create-vm-types";
import "./create-vm.css";

const steps = ["Basics", "Compute", "Media", "Review"];
type TypeName = Pick<InstanceTypeRef, "name" | "scope">;
function typeKey(type: TypeName) {
  return type.scope + "/" + type.name;
}
function defaultArchitecture(nodes: Node[]) {
  const known = nodes.filter((n) => n.arch === "amd64" || n.arch === "arm64");
  return known.length && known.every((n) => n.arch === "amd64")
    ? "amd64"
    : "arm64";
}

export function CreateVM({
  sourceDisk,
  sourceInUse,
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
  sourceInUse?: boolean;
  dedicatedArm64?: boolean;
  showKeys?: boolean;
  namespace: string;
  allowed?: string[];
  disks: Disk[];
  nodes: Node[];
  onDone: (name: string, ns: string) => void;
  onClose: () => void;
}) {
  const suggestedNode = sourceDisk?.provisioningNode;
  const hostArch = nodes.find((n) => n.name === suggestedNode)?.arch;
  const [ns, setNS] = useState(namespace || allowed?.[0] || "default"),
    [name, setName] = useState(""),
    [architecture, setArch] = useState<VMCreate["architecture"]>(() =>
      hostArch === "amd64" || hostArch === "arm64"
        ? hostArch
        : defaultArchitecture(nodes),
    ),
    [cpu, setCPU] = useState(2),
    [memoryGiB, setRam] = useState(2),
    [install, setInstall] = useState(false),
    [disk, setDisk] = useState(sourceDisk?.uid ?? ""),
    [targetUID, setTargetUID] = useState(""),
    [confirmed, setConfirmed] = useState(false),
    [hostname, setHostname] = useState(""),
    [key, setKey] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [placement, setPlacement] = useState<Placement | null | undefined>(
    suggestedNode ? null : undefined,
  );
  const [placementRevision, setPlacementRevision] = useState(0);
  const [step, setStep] = useState(0);
  const [source, setSource] = useState("");
  const [profile, setProfile] = useState<TypeName>();
  const heading = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    heading.current?.focus({ preventScroll: true });
    heading.current?.closest(".drawer-body")?.scrollTo(0, 0);
  }, [step]);
  function go(next: number) {
    setError("");
    setStep(next);
  }
  function resetPlacement() {
    setPlacement(suggestedNode ? null : undefined);
    setPlacementRevision((v) => v + 1);
  }
  const { list, refresh } = useInstanceTypes(
    step > 0 && validNamespace(ns) ? ns : "",
  );
  const types = list?.items ?? [];
  const chosen = profile && types.find((t) => typeKey(t) === typeKey(profile));
  const compatible =
    !!chosen && (!chosen.architecture || chosen.architecture === architecture);
  const matches = nodes.filter((n) => n.arch === architecture).length;
  const sizes = chosen
    ? chosen.cpu + " vCPU · " + chosen.memory
    : cpu + " vCPU · " + memoryGiB + " GiB";
  const method = install ? "install" : "boot";
  const computeReady =
    placement !== null &&
    (profile
      ? compatible
      : Number.isInteger(cpu) &&
        cpu >= 1 &&
        cpu <= 128 &&
        Number.isInteger(memoryGiB) &&
        memoryGiB >= 1 &&
        memoryGiB <= 1024);
  const ready = disks.filter(
    (d) =>
      d.namespace === ns &&
      d.phase === "Succeeded" &&
      (!install || d.format === "ISO"),
  );
  const targets = disks.filter(
    (d) =>
      d.namespace === ns &&
      d.blank &&
      d.format !== "ISO" &&
      d.uid &&
      d.uid !== disk &&
      ["Succeeded", "WaitForFirstConsumer"].includes(d.phase),
  );
  const boot = ready.find(
    (d) =>
      d.uid === disk &&
      d.uid &&
      (!sourceDisk ||
        (d.name === sourceDisk.name && !d.blank && d.format !== "ISO")),
  );
  const sourceError = !sourceDisk
    ? ""
    : sourceInUse
      ? "Another VM now references this disk. Close the form and review its use."
      : !boot
        ? "This disk changed or is no longer ready. Close the form and select the current disk."
        : "";
  const target = targets.find((d) => d.uid === targetUID);
  const firstBoot = boot && boot.format !== "ISO";
  function selectDisk(uid: string) {
    setDisk(uid);
    setTargetUID("");
    setConfirmed(false);
    setHostname("");
    setKey("");
    setError("");
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (
      (allowed && !allowed.includes(ns)) ||
      !validNamespace(ns) ||
      !ns ||
      !validNamespace(name) ||
      !name
    ) {
      setError("Use valid Kubernetes names for the VM and namespace.");
      return;
    }
    if (sourceError) return;
    if (step === 0) {
      refresh();
      return go(1);
    }
    if (!computeReady) {
      setError("Review compute sizing and node placement.");
      return;
    }
    if (step === 1) return go(2);
    if (!boot?.uid) {
      setError("Choose a current boot volume.");
      return;
    }
    if (install && (!target || !confirmed)) return;
    if (firstBoot && !validNamespace(hostname)) {
      setError(
        "Use a lowercase guest hostname with letters, numbers and internal hyphens.",
      );
      return;
    }
    // Leave comments on the client. The server parses the key itself.
    const publicKey = key
      .trim()
      .match(
        /^((?:ssh-|ecdsa-|sk-)[a-zA-Z0-9@.\-]+[ \t]+[a-zA-Z0-9+/]+=*)(?:[ \t]+[^\r\n]*)?$/,
      )?.[1];
    if (firstBoot && key.trim() && !publicKey) {
      setError(
        "Enter one OpenSSH public key without options. Never paste a private key.",
      );
      return;
    }
    if (step === 2) return go(3);
    const instanceType = chosen
      ? {
          scope: chosen.scope,
          name: chosen.name,
          uid: chosen.uid,
          resourceVersion: chosen.resourceVersion,
        }
      : undefined;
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
          body: JSON.stringify({
            name,
            architecture,
            cpu: instanceType ? 0 : cpu,
            memoryGiB: instanceType ? 0 : memoryGiB,
            instanceType,
            disk: boot.name,
            expectedDiskUID: boot.uid,
            placement,
            installTarget: install ? target?.name : undefined,
            expectedTargetUID: install ? target?.uid : undefined,
            hostname: firstBoot && hostname ? hostname : undefined,
            sshPublicKey: firstBoot ? publicKey : undefined,
          } satisfies VMCreate),
        },
      );
      if (r.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      if (!r.ok) {
        const b = await r.json().catch(() => ({}));
        throw Error(b.message || "VM creation failed (" + r.status + ")");
      }
      onDone(name, ns);
    } catch (e) {
      setError(e instanceof Error ? e.message : "VM creation failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title="Create virtual machine"
      onClose={() => {
        if (!busy) onClose();
      }}
      footer={
        <>
          <button disabled={busy} onClick={onClose}>
            Cancel
          </button>
          {step > 0 && (
            <button disabled={busy} onClick={() => go(step - 1)}>
              Back
            </button>
          )}
          <button
            className="primary"
            type="submit"
            form="vm-create"
            disabled={
              busy ||
              !!sourceError ||
              (step > 0 && !computeReady) ||
              (step >= 2 && (!boot || (install && (!target || !confirmed))))
            }
          >
            {busy ? "Creating…" : step === 3 ? "Create VM" : "Next"}
          </button>
        </>
      }
    >
      <div className="vm-wizard">
        <ol className="vm-steps" aria-label="Creation progress">
          {steps.map((label, index) => (
            <li
              key={label}
              aria-current={step === index ? "step" : undefined}
              className={index < step ? "done" : undefined}
            >
              {label}
            </li>
          ))}
        </ol>
        <h3 tabIndex={-1} ref={heading}>
          Step {step + 1} of 4 ·{" "}
          {
            [
              "Identify the guest",
              "Size and place the guest",
              "Choose boot media",
              "Review virtual machine",
            ][step]
          }
        </h3>
        {sourceError && (
          <p role="alert" className="error">
            {sourceError}
          </p>
        )}
        <div hidden={step === 3}>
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
              if (sourceDisk && template.bootMethod === "install") {
                setError("Choose a template that boots an existing disk.");
                return;
              }
              setSource(template.name);
              setArch(template.architecture);
              if (template.version === 1) {
                setCPU(template.cpu);
                setRam(template.memoryGiB);
                setProfile(undefined);
              } else setProfile(template.instanceType);
              setInstall(template.bootMethod === "install");
              selectDisk(sourceDisk?.uid ?? "");
              resetPlacement();
              refresh();
              go(0);
            }}
          />
        </div>
        <form id="vm-create" onSubmit={submit}>
          <fieldset disabled={busy || step !== 0} hidden={step !== 0}>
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
              onChange={(value) => {
                setNS(value);
                resetPlacement();
                refresh();
                selectDisk("");
              }}
            />
            {sourceDisk ? (
              <>
                <Pair name="Boot disk">{sourceDisk.name}</Pair>
                <p className="hint">
                  The VM will use this disk directly. To keep the original
                  unchanged, create a copy first.
                </p>
              </>
            ) : (
              <label className="field">
                Boot method
                <select
                  value={install ? "install" : "boot"}
                  onChange={(e) => {
                    setInstall(e.target.value === "install");
                    selectDisk("");
                  }}
                >
                  <option value="boot">
                    Boot an existing disk or live ISO
                  </option>
                  <option value="install">Install from an uploaded ISO</option>
                </select>
              </label>
            )}
            <label className="field">
              Guest architecture
              <select
                value={architecture}
                onChange={(e) => {
                  setArch(e.target.value === "amd64" ? "amd64" : "arm64");
                  resetPlacement();
                }}
              >
                <option value="arm64">ARM64</option>
                <option value="amd64">AMD64</option>
              </select>
              <small>
                {suggestedNode && hostArch && (
                  <>
                    The claim was provisioned on {suggestedNode} (
                    {hostArch.toUpperCase()}).{" "}
                  </>
                )}
                Match the guest image. Cluster Desk cannot detect the
                architecture of a disk or ISO.
              </small>
            </label>
            <p role="status" className="notice">
              {matches
                ? matches +
                  " visible " +
                  architecture.toUpperCase() +
                  " " +
                  (matches === 1 ? "node" : "nodes") +
                  ". Scheduling also depends on capacity, storage and node rules."
                : nodes.length
                  ? "No visible node matches this architecture. The VM may stay pending until a matching node is available."
                  : "Node inventory is unavailable or empty. Verify that a matching worker is available."}
            </p>
          </fieldset>
          <fieldset disabled={busy || step !== 1} hidden={step !== 1}>
            <label className="field">
              Compute profile
              <select
                value={profile ? typeKey(profile) : ""}
                onChange={(e) => {
                  const type = types.find((t) => typeKey(t) === e.target.value);
                  setProfile(
                    type ? { scope: type.scope, name: type.name } : undefined,
                  );
                }}
              >
                <option value="">Manual CPU and memory</option>
                {profile && !chosen && (
                  <option value={typeKey(profile)} disabled>
                    {typeKey(profile)} · {list ? "unavailable" : "checking"}
                  </option>
                )}
                {types.map((t) => (
                  <option
                    key={typeKey(t)}
                    value={typeKey(t)}
                    disabled={
                      !!t.architecture && t.architecture !== architecture
                    }
                  >
                    {t.scope === "namespace" ? "Namespace" : "Cluster"} ·{" "}
                    {t.name} · {t.cpu} vCPU · {t.memory}
                    {t.architecture ? " · " + t.architecture.toUpperCase() : ""}
                  </option>
                ))}
              </select>
            </label>
            <div className="vm-discovery">
              <span role="status">
                {!list
                  ? "Loading KubeVirt instance types…"
                  : types.length
                    ? types.length +
                      " visible instance " +
                      (types.length === 1 ? "type" : "types")
                    : "No visible instance types"}
              </span>
              <button type="button" onClick={refresh} disabled={!list}>
                Refresh types
              </button>
            </div>
            {list?.warnings.map((w) => (
              <p key={w} className="notice">
                {w}
              </p>
            ))}
            {profile ? (
              compatible ? (
                <p className="notice">
                  {profile.scope === "namespace"
                    ? "Namespace " + ns
                    : "Cluster"}{" "}
                  · {profile.name} · {sizes}. KubeVirt applies the full instance
                  type, including any placement or device requirements.
                </p>
              ) : (
                list && (
                  <p role="alert" className="error">
                    {typeKey(profile)} is unavailable for this architecture.
                    Select another profile or use manual sizing.
                  </p>
                )
              )
            ) : (
              <div className="vm-sizing">
                <label className="field">
                  Virtual CPUs
                  <input
                    required
                    type="number"
                    max={128}
                    value={cpu}
                    min={1}
                    step={1}
                    onChange={(e) => setCPU(Number(e.target.value))}
                  />
                </label>
                <label className="field">
                  Memory (GiB)
                  <input
                    required
                    type="number"
                    max={1024}
                    value={memoryGiB}
                    min={1}
                    step={1}
                    onChange={(e) => setRam(Number(e.target.value))}
                  />
                </label>
              </div>
            )}
            {dedicatedArm64 && architecture === "arm64" && (
              <p className="notice">
                This cluster reserves a whole host CPU for each ARM64 vCPU.
                Choose a CPU Manager node with free cores. Instance types must
                request dedicated CPUs.
              </p>
            )}
            <NodePlacement
              key={architecture + placementRevision}
              initialNode={suggestedNode}
              automatic={!!suggestedNode}
              hint={
                suggestedNode
                  ? "The claim was provisioned on " +
                    suggestedNode +
                    ". For local storage, review that host. For shared storage, clear the field to allow automatic placement."
                  : undefined
              }
              nodes={nodes}
              architecture={architecture}
              value={placement}
              onChange={setPlacement}
            />
          </fieldset>
          <fieldset disabled={busy || step !== 2} hidden={step !== 2}>
            <label className="field">
              {install ? "Installer ISO" : "Boot volume"}
              <select
                value={boot ? disk : ""}
                disabled={!!sourceDisk}
                required
                onChange={(e) => selectDisk(e.target.value)}
              >
                <option value="">Select a ready DataVolume</option>
                {ready.map((d) => (
                  <option key={d.uid || d.name} value={d.uid} disabled={!d.uid}>
                    {d.name}
                    {d.format ? " · " + d.format : ""}
                  </option>
                ))}
              </select>
              <small>
                {install
                  ? "Upload an ISO in this namespace first. The VM boots it as a read-only CD-ROM."
                  : boot?.format === "ISO"
                    ? "Live boot uses only the read-only ISO. To install onto a disk, change the boot method."
                    : "Choose a ready, bootable disk in this namespace. Make sure no other VM writes to it."}
              </small>
            </label>
            {install && (
              <>
                <label className="field">
                  Installation target
                  <select
                    required
                    value={targetUID}
                    onChange={(e) => {
                      setTargetUID(e.target.value);
                      setConfirmed(false);
                      setError("");
                    }}
                  >
                    <option value="">Select a separate disk</option>
                    {targets.map((d) => (
                      <option key={d.uid} value={d.uid}>
                        {d.name} · {d.capacity}
                        {d.phase === "WaitForFirstConsumer"
                          ? " · binds on first use"
                          : ""}
                      </option>
                    ))}
                  </select>
                  <small>
                    {targets.length
                      ? "These disks were created blank and may now contain data."
                      : "Create a blank disk in this namespace under Disks, then return here."}
                  </small>
                </label>
                {target && (
                  <p>
                    <label>
                      <input
                        type="checkbox"
                        required
                        checked={confirmed}
                        onChange={(e) => setConfirmed(e.target.checked)}
                      />{" "}
                      I confirm that {target.name} can be overwritten by the
                      installer.
                    </label>
                  </p>
                )}
              </>
            )}
            {firstBoot && (
              <details>
                <summary>
                  <span>First boot (optional)</span> · SSH access and hostname
                </summary>
                <p>
                  Use these settings with images that support cloud-init
                  NoCloud. Anyone who can read the Kubernetes VM can see them.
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
                    Use one public key for the image’s default user. Never enter
                    a private key.
                  </small>
                </label>
              </details>
            )}
          </fieldset>
          {step === 3 && (
            <div className="vm-review">
              <Pair name="Virtual machine">
                {ns}/{name}
              </Pair>
              {source && <Pair name="Started from template">{source}</Pair>}
              <Pair name="Guest">{architecture.toUpperCase()}</Pair>
              <Pair name="Compute profile">
                {chosen
                  ? (chosen.scope === "namespace" ? "Namespace" : "Cluster") +
                    " · " +
                    chosen.name
                  : "Manual"}
              </Pair>
              <Pair name="CPU and memory">{sizes}</Pair>
              {dedicatedArm64 && architecture === "arm64" && (
                <Pair name="CPU placement">
                  Dedicated cores on a CPU Manager node
                </Pair>
              )}
              <Pair name="Placement">{placement?.node || "Automatic"}</Pair>
              {placement?.tolerations.map((t) => (
                <Pair key={t.key} name="Toleration">
                  {t.key}={t.value} · {t.effect}
                </Pair>
              ))}
              <Pair name={install ? "Installer ISO" : "Boot volume"}>
                {boot?.name || "Unavailable"}
                {boot?.format === "ISO" ? " · read-only" : ""}
              </Pair>
              {install && (
                <Pair name="Overwrite target">
                  {target?.name || "Unavailable"}
                </Pair>
              )}
              {firstBoot && hostname && (
                <Pair name="Guest hostname">{hostname}</Pair>
              )}
              {firstBoot && key.trim() && <BootReview value={key} />}
              <Pair name="Network">Default pod network</Pair>
              {(!boot || (install && !target)) && (
                <p role="alert">Go back and select current media.</p>
              )}
              <p className="notice">
                The VM is created in the stopped state.
                {sourceDisk &&
                  " When started, the guest writes to the existing disk. No copy is created."}
                {install &&
                  " Start it and open the console to install. After installation, stop the VM and put the target disk first in the boot order or detach the ISO."}
              </p>
            </div>
          )}
        </form>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </div>
    </Drawer>
  );
}
