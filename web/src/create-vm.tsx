import { useState } from "react";
import type { FormEvent } from "react";
import { Drawer } from "./components";
import type { Disk, Node, Placement } from "./api/generated";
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
    [architecture, setArch] = useState("arm64"),
    [cpu, setCPU] = useState(2),
    [memoryGiB, setRam] = useState(2),
    [disk, setDisk] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [placement, setPlacement] = useState<Placement | null>();
  const ready = disks.filter(
    (d) => d.namespace === ns && d.phase === "Succeeded",
  );
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (placement === null) return;
    if (!validNamespace(ns) || !ns || !validNamespace(name) || !name) {
      setError("Use valid Kubernetes names for the VM and namespace.");
      return;
    }
    const boot = ready.find((d) => d.uid === disk);
    if (!boot?.uid) {
      setError("Choose a current boot volume.");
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
          }),
        },
      );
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
            disabled={busy || !disk || placement === null}
            form="vm-create"
          >
            {busy ? "Creating…" : "Create VM"}
          </button>
        </>
      }
    >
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
                setDisk("");
              }}
              required
              maxLength={63}
              disabled={!!namespace}
            />
          </label>
          <label className="field">
            Boot volume
            <select
              value={disk}
              required
              onChange={(e) => setDisk(e.target.value)}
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
              {ready.length
                ? "Only succeeded volumes from this namespace are listed."
                : "Upload a bootable image in this namespace first."}
            </small>
          </label>
          <label className="field">
            Guest architecture
            <select
              value={architecture}
              onChange={(e) => {
                setArch(e.target.value);
                setPlacement(undefined);
              }}
            >
              <option value="arm64">ARM64</option>
              <option value="amd64">AMD64</option>
            </select>
            <small>Choose the architecture of the guest image.</small>
          </label>
          <NodePlacement
            key={architecture}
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
          <p className="notice">The VM is created in the stopped state.</p>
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
