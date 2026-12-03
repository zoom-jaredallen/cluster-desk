import { useState } from "react";
import type { FormEvent } from "react";
import { Drawer } from "./components";
import type { Disk, Node, Placement, VMCreate } from "./api/generated";
import { TemplatePanel } from "./template-panel";
import { NodePlacement } from "./placement";
import { validNamespace } from "./model";
export function CreateVM({
  namespace,
  disks,
  nodes,
  onDone,
  onClose,
}: {
  namespace: string;
  disks: Disk[];
  nodes: Node[];
  onDone: (name: string, ns: string) => void;
  onClose: () => void;
}) {
  const [ns, setNS] = useState(namespace || "default"),
    [name, setName] = useState(""),
    [architecture, setArch] = useState<VMCreate["architecture"]>("arm64"),
    [cpu, setCPU] = useState(2),
    [memoryGiB, setRam] = useState(2),
    [install, setInstall] = useState(false),
    [disk, setDisk] = useState(""),
    [targetUID, setTargetUID] = useState(""),
    [confirmed, setConfirmed] = useState(false),
    [hostname, setHostname] = useState(""),
    [key, setKey] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [placement, setPlacement] = useState<Placement | null>();
  const [placementRevision, setPlacementRevision] = useState(0);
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
  const boot = ready.find((d) => d.uid === disk && d.uid);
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
    if (placement === null) return;
    if (!validNamespace(ns) || !ns || !validNamespace(name) || !name) {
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
            cpu,
            memoryGiB,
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
          <button
            className="primary"
            disabled={
              busy ||
              !boot ||
              placement === null ||
              (install && (!target || !confirmed))
            }
            form="vm-create"
          >
            {busy ? "Creating…" : "Create VM"}
          </button>
        </>
      }
    >
      <TemplatePanel
        disabled={busy}
        settings={{
          architecture,
          cpu,
          memoryGiB,
          bootMethod: install ? "install" : "boot",
        }}
        onApply={(template) => {
          setArch(template.architecture);
          setCPU(template.cpu);
          setRam(template.memoryGiB);
          setInstall(template.bootMethod === "install");
          selectDisk("");
          setPlacement(undefined);
          // Clear NodePlacement’s reviewed node even when architecture is unchanged.
          setPlacementRevision((revision) => revision + 1);
        }}
      />
      <form id="vm-create" onSubmit={submit}>
        <fieldset disabled={busy}>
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
          <label className="field">
            Namespace
            <input
              value={ns}
              onChange={(e) => {
                setNS(e.target.value);
                selectDisk("");
              }}
              required
              maxLength={63}
              disabled={!!namespace}
            />
          </label>
          <label className="field">
            Boot method
            <select
              value={install ? "install" : "boot"}
              onChange={(e) => {
                setInstall(e.target.value === "install");
                selectDisk("");
              }}
            >
              <option value="boot">Boot an existing disk or live ISO</option>
              <option value="install">Install from an uploaded ISO</option>
            </select>
          </label>
          <label className="field">
            {install ? "Installer ISO" : "Boot volume"}
            <select
              value={disk}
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
          <label className="field">
            Guest architecture
            <select
              value={architecture}
              onChange={(e) => {
                setArch(e.target.value === "amd64" ? "amd64" : "arm64");
                setPlacement(undefined);
              }}
            >
              <option value="arm64">ARM64</option>
              <option value="amd64">AMD64</option>
            </select>
            <small>Choose the architecture of the guest image.</small>
          </label>
          <NodePlacement
            key={architecture + placementRevision}
            nodes={nodes}
            architecture={architecture}
            value={placement}
            onChange={setPlacement}
          />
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
          {firstBoot && (
            <details>
              <summary>First boot (optional)</summary>
              <p>
                Use these settings with images that support cloud-init NoCloud.
                Anyone who can read the Kubernetes VM can see them.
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
                  Use one public key for the image’s default user. Never enter a
                  private key.
                </small>
              </label>
            </details>
          )}
          <p className="notice">
            The VM is created in the stopped state.
            {install &&
              " Start it and open the console to install. After installation, stop the VM and put the target disk first in the boot order or detach the ISO."}
          </p>
        </fieldset>
      </form>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </Drawer>
  );
}
