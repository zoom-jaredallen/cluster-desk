import { useBoot } from "./boot";
import { useGuestNetwork } from "./guest-network";
import { BootKeys, BootReview } from "./ssh-keys";
import { NamespaceField } from "./access";
import { useLayoutEffect, useState } from "react";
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
import { useId } from "react";
import {
  Settings2,
  AlertCircle,
  CheckCircle2,
  ChevronRight,
  Cpu,
  HardDrive,
  Minus,
  Network,
  Plus,
  Server,
} from "lucide-react";
import {
  MediaPicker,
  modes,
  candidates,
  useTopology,
  unavailable,
  type Mode,
} from "./boot-media";
import server from "./vm-server.svg";
import "./create-vm.css";

function Quantity({
  label,
  value,
  set,
  max,
}: {
  label: string;
  value: number;
  set: (n: number) => void;
  max: number;
}) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <div className="quantity">
        <button
          type="button"
          aria-label={"Decrease " + label}
          disabled={value <= 1}
          onClick={() => set(value - 1)}
        >
          <Minus />
        </button>
        <input
          id={id}
          required
          type="number"
          min={1}
          max={max}
          value={value || ""}
          onChange={(e) => set(Number(e.target.value))}
        />
        <button
          type="button"
          aria-label={"Increase " + label}
          disabled={value >= max}
          onClick={() => set(value + 1)}
        >
          <Plus />
        </button>
      </div>
    </div>
  );
}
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
  const items = disks.filter((d) => d.namespace === ns);
  const install = mode === "install",
    method = mode === "disk" ? "boot" : mode;
  const boot = items.find(
    (d) =>
      disk &&
      d.uid === disk &&
      (!sourceDisk || d.name === sourceDisk.name) &&
      (d.format === "ISO") === (mode !== "disk"),
  );
  const target = install
    ? items.find((d) => targetUID && d.uid === targetUID)
    : undefined;
  const firstBoot = boot && mode === "disk";
  const bootTopology = useTopology(boot),
    targetTopology = useTopology(target),
    volumes = [bootTopology, targetTopology].filter((v) => !!v);
  const hosts = candidates(bootTopology, targetTopology);
  const checking = volumes.some((v) => v.state === "checking");
  const hint = boot?.provisioningNode;
  const suggestedNode =
    hosts?.length === 1
      ? hosts[0].name
      : !hosts && bootTopology?.state === "unknown" && sourceDisk
        ? hint
        : undefined;
  const onlyArch =
    hosts?.length &&
    hosts.every((n) => n.architecture === hosts[0].architecture)
      ? hosts[0].architecture
      : nodes.find((n) => n.name === suggestedNode)?.arch;
  const architecture =
    override ??
    (onlyArch === "amd64" || onlyArch === "arm64"
      ? onlyArch
      : defaultArchitecture(nodes));
  const [revision, reset] = useState(0);
  const scope = JSON.stringify([
    revision,
    ns,
    disk,
    targetUID,
    architecture,
    suggestedNode,
  ]);
  const [choice, selectNode] = useState<{
    scope: string;
    value: Placement | null | undefined;
  }>();
  if (choice && choice.scope !== scope) selectNode(undefined);
  const placement =
    choice?.scope === scope ? choice.value : suggestedNode ? null : undefined;
  function resetPlacement() {
    reset((v) => v + 1);
  }
  const { list, refresh } = useInstanceTypes(validNamespace(ns) ? ns : "");
  const types = list?.items ?? [];
  const chosen = profile && types.find((t) => typeKey(t) === typeKey(profile));
  const compatible =
    !!chosen && (!chosen.architecture || chosen.architecture === architecture);
  const matches = nodes.filter((n) => n.arch === architecture).length;
  const sizes = chosen
    ? chosen.cpu + " vCPU · " + chosen.memory
    : cpu + " vCPU · " + memoryGiB + " GiB";
  const computeReady = profile
    ? compatible
    : Number.isInteger(cpu) &&
      cpu >= 1 &&
      cpu <= 128 &&
      Number.isInteger(memoryGiB) &&
      memoryGiB >= 1 &&
      memoryGiB <= 1024;

  const identity =
    !ns || !validNamespace(ns) || (allowed && !allowed.includes(ns))
      ? "Choose a writable namespace"
      : !name || !validNamespace(name)
        ? "Enter a valid VM name"
        : "";
  const media =
    (!boot
      ? disk
        ? "Disk changed. Select it again."
        : "Select boot media"
      : unavailable(boot, mode, used)) ||
    (install &&
      (!target
        ? "Select the installation target"
        : unavailable(target, "target", used) ||
          (!confirmed
            ? "Confirm the installer can overwrite the target"
            : ""))) ||
    (volumes.some((v) => v.state === "changed")
      ? "Storage changed. Check the claim and reselect the disk."
      : "");
  const fits = hosts?.filter(
    (n) => !n.architecture || n.architecture === architecture,
  );
  const conflict = checking
    ? "Checking storage placement…"
    : hosts && !hosts.length
      ? "No visible node matches all selected volumes. Check storage affinity."
      : fits && !fits.length
        ? "Storage requires a different architecture. Check the image and guest settings."
        : placement && fits && !fits.some((n) => n.name === placement.node)
          ? "This node cannot access all selected volumes. Choose a matching node."
          : placement === null
            ? "Review and confirm the target node"
            : "";
  const locality = checking
    ? "Checking volume affinity…"
    : volumes.some((v) => v.state === "changed")
      ? "Review the current storage binding."
      : hosts
        ? hosts.length +
          " matching storage " +
          (hosts.length === 1 ? "node" : "nodes") +
          " · " +
          hosts
            .slice(0, 4)
            .map((n) => n.name)
            .join(", ") +
          (hosts.length > 4 ? " …" : "")
        : volumes.some((v) => v.state === "unknown")
          ? "Storage placement unknown. Verify the claim and host before starting."
          : volumes.some((v) => v.state === "pending")
            ? "Placement depends on claim binding."
            : boot
              ? "No volume node affinity. Kubernetes still checks scheduling."
              : "";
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
      fits && !fits.length && hosts?.length ? "compute" : "placement",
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

    if (blocked || changed || placement === null) return;
    if (!review) {
      setReview(snapshot);
      showSummary(false);
      setFocus({ id: "review" });
      setError("");
      return;
    }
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
            networkPlan: network.plan,
            ...startup.request,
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
      const created = await r.json().catch(() => ({}));
      onDone(name, ns, created?.uid);
    } catch (e) {
      setError(e instanceof Error ? e.message : "VM creation failed");
    } finally {
      setBusy(false);
    }
  }

  const uncertain = volumes.some(
    (v) => v.state === "unknown" || v.state === "pending",
  );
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
                <section id="build-compute" tabIndex={-1}>
                  <h3>Compute</h3>
                  <strong>Guest architecture</strong>
                  <div
                    className="arch-choice"
                    role="group"
                    aria-label="Guest architecture"
                  >
                    {(["amd64", "arm64"] as const).map((arch) => (
                      <button
                        key={arch}
                        type="button"
                        aria-pressed={architecture === arch}
                        onClick={() => {
                          setArch(arch);
                          resetPlacement();
                        }}
                      >
                        {arch.toUpperCase()}
                      </button>
                    ))}
                  </div>
                  <p>
                    {!override && onlyArch
                      ? "Suggested from host placement. "
                      : ""}
                    Check the image supports {architecture.toUpperCase()}.{" "}
                    {nodes.length
                      ? matches +
                        " matching " +
                        (matches === 1 ? "node" : "nodes") +
                        " in inventory."
                      : "Node inventory unavailable."}
                  </p>
                  <label className="field">
                    Compute profile
                    <select
                      value={profile ? typeKey(profile) : ""}
                      onChange={(e) => {
                        const type = types.find(
                          (t) => typeKey(t) === e.target.value,
                        );
                        setProfile(
                          type
                            ? { scope: type.scope, name: type.name }
                            : undefined,
                        );
                      }}
                    >
                      <option value="">Manual CPU and memory</option>
                      {profile && !chosen && (
                        <option value={typeKey(profile)} disabled>
                          {typeKey(profile)} ·{" "}
                          {list ? "unavailable" : "checking"}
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
                          {t.architecture
                            ? " · " + t.architecture.toUpperCase()
                            : ""}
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
                        · {profile.name} · {sizes}. KubeVirt applies the full
                        instance type, including any placement or device
                        requirements.
                      </p>
                    ) : (
                      list && (
                        <p role="alert" className="error">
                          {typeKey(profile)} is unavailable for this
                          architecture. Select another profile or use manual
                          sizing.
                        </p>
                      )
                    )
                  ) : (
                    <div className="builder-row">
                      <Quantity
                        label="Virtual CPUs"
                        value={cpu}
                        set={setCPU}
                        max={128}
                      />
                      <Quantity
                        label="Memory (GiB)"
                        value={memoryGiB}
                        set={setRam}
                        max={1024}
                      />
                    </div>
                  )}
                  {dedicatedArm64 && architecture === "arm64" && (
                    <p className="notice">
                      This cluster reserves a whole host CPU for each ARM64
                      vCPU. Choose a CPU Manager node with free cores. Instance
                      types must request dedicated CPUs.
                    </p>
                  )}
                </section>
                <section id="build-placement" tabIndex={-1}>
                  <h3>Placement</h3>
                  <p>{locality}</p>
                  {hint && bootTopology?.state === "unknown" && (
                    <p>
                      The claim was provisioned on {hint}. This is only a hint.
                    </p>
                  )}
                  <NodePlacement
                    key={scope}
                    initialNode={suggestedNode}
                    automatic
                    nodes={
                      fits
                        ? nodes.filter((n) =>
                            fits.some((f) => f.name === n.name),
                          )
                        : nodes
                    }
                    architecture={architecture}
                    value={placement}
                    onChange={(value) => selectNode({ scope, value })}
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
                <div className="vm-review" id="build-review" tabIndex={-1}>
                  <h3>Review virtual machine</h3>
                  <h4>Identity {jump("identity")}</h4>
                  <Pair name="Virtual machine">
                    {ns}/{name}
                  </Pair>
                  {source && <Pair name="Started from template">{source}</Pair>}
                  <h4>Compute {jump("compute")}</h4>
                  <Pair name="Guest">{architecture.toUpperCase()}</Pair>
                  <Pair name="Compute profile">
                    {chosen
                      ? (chosen.scope === "namespace"
                          ? "Namespace"
                          : "Cluster") +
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
                  <h4>Placement {jump("placement")}</h4>
                  <Pair name="Placement">{placement?.node || "Automatic"}</Pair>
                  <p>{locality}</p>
                  {placement?.tolerations.map((t) => (
                    <Pair key={t.key} name="Toleration">
                      {t.key}={t.value} · {t.effect}
                    </Pair>
                  ))}
                  <h4>Boot media {jump("media")}</h4>
                  <Pair name={install ? "Installer ISO" : "Boot volume"}>
                    {boot?.name || "Unavailable"}
                    {boot?.format === "ISO" ? " · read-only" : ""}
                  </Pair>
                  {install && (
                    <Pair name="Overwrite target">
                      {target?.name || "Unavailable"}
                    </Pair>
                  )}
                  <h4>Access {jump("access")}</h4>
                  {firstBoot && hostname && (
                    <Pair name="Guest hostname">{hostname}</Pair>
                  )}
                  {firstBoot && key.trim() && <BootReview value={key} />}
                  <h4>Networking {jump("network")}</h4>
                  {network.review}
                  <h4>Firmware and boot order {jump("firmware")}</h4>
                  {startup.review}
                  {(!boot || (install && !target)) && (
                    <p role="alert">Go back and select current media.</p>
                  )}
                  <p className="notice">
                    The VM is created in the stopped state. {consequence}
                    {install &&
                      " Start it and open the console to install. After installation, stop the VM and put the target disk first in the boot order or detach the ISO."}
                  </p>
                  {changed && (
                    <p role="alert">
                      The configuration changed. Go back and review the current
                      settings.
                    </p>
                  )}
                </div>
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
