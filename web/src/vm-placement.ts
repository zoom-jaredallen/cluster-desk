import type { BootPlacement, Disk, InstanceType, InstanceTypeRef, Node, Placement, VMCreate } from "./api/generated";

export type Mode = "disk" | "install" | "live";
export type Topology = Pick<BootPlacement, "nodes"> & { state: BootPlacement["state"] | "checking" };
export type NodeChoice = {
  scope: string;
  value: Placement | null | undefined;
  listed: boolean;
};

export type TypeName = Pick<InstanceTypeRef, "name" | "scope">;
export function typeKey(type: TypeName) {
  return type.scope + "/" + type.name;
}
function defaultArchitecture(nodes: readonly Node[]) {
  const known = nodes.filter((n) => n.arch === "amd64" || n.arch === "arm64");
  return known.length && known.every((n) => n.arch === "amd64")
    ? "amd64"
    : "arm64";
}

function candidates(...volumes: (Topology | undefined)[]) {
  let hosts: BootPlacement["nodes"] | undefined;
  for (const p of volumes) {
    if (p?.state !== "restricted") continue;
    if (!hosts) {
      hosts = p.nodes;
      continue;
    }
    const byName = new Map(p.nodes.map(node => [node.name, node]));
    hosts = hosts.flatMap(node => {
      const other = byName.get(node.name);
      if (!other || (node.architecture && other.architecture && node.architecture !== other.architecture))
        return [];
      return [node.architecture ? node : other];
    });
  }
  return hosts;
}
export function unavailable(d: Disk, role: Mode | "target", used: ReadonlySet<string>) {
  if (!d.uid) return "Missing disk identity";
  if (role === "target" && !d.blank) return "Choose a disk created blank";
  if (
    d.phase !== "Succeeded" &&
    !(role === "target" && d.phase === "WaitForFirstConsumer")
  )
    return d.phase || "Not ready";
  if (
    (role === "disk" || role === "target") &&
    used.has(d.namespace + "/" + d.name)
  )
    return "Referenced by another VM";
  return "";
}

type MediaInput = {
  disks: readonly Disk[];
  ns: string;
  sourceDisk?: Disk;
  disk: string;
  targetUID: string;
  mode: Mode;
};

export function selectMedia({ disks, ns, sourceDisk, disk, targetUID, mode }: MediaInput) {
  const items = disks.filter((d) => d.namespace === ns);
  const install = mode === "install";
  const method: "boot" | "install" | "live" = mode === "disk" ? "boot" : mode;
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
  return { items, install, method, boot, target, firstBoot } as const;
}

type PlacementInput = Omit<MediaInput, "disks"> & {
  boot?: Disk;
  target?: Disk;
  used: ReadonlySet<string>;
  confirmed: boolean;
  bootTopology?: Topology;
  targetTopology?: Topology;
  nodes: Node[];
  override?: VMCreate["architecture"];
  revision: number;
  choice?: NodeChoice;
  types: readonly InstanceType[];
  profile?: TypeName;
  cpu: number;
  memoryGiB: number;
};

function mediaIssue({ boot, disk, mode, used, confirmed, target }: PlacementInput, volumes: Topology[]) {
  const install = mode === "install";
  return (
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
      : ""));
}

function volumeSummary(volumes: Topology[], hosts: BootPlacement["nodes"] | undefined, boot?: Disk) {
  const checking = volumes.some(v => v.state === "checking");
  return checking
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
}

function compute(input: PlacementInput, architecture: VMCreate["architecture"]) {
  const { types, profile, nodes, cpu, memoryGiB } = input;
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

  return { chosen, compatible, matches, sizes, computeReady };
}

function resolveChoice(
  { choice, nodes }: PlacementInput,
  scope: string,
  architecture: VMCreate["architecture"],
  suggestedNode?: string,
) {
  const current = choice?.scope === scope ? choice : undefined;
  const selected = current?.value;
  // A manually entered host may be outside a partial inventory. Losing a
  // previously visible host is different and invalidates its confirmation.
  const lost = !!selected && (selected.architecture !== architecture ||
    (current.listed && !nodes.some(n => n.name === selected.node && n.arch === architecture)));
  const placement = lost ? null : current ? selected : suggestedNode ? null : undefined;
  return { lost, placement };
}

export function evaluatePlacement(input: PlacementInput) {
  const { ns, disk, targetUID, sourceDisk, override, revision, nodes,
    boot, target, bootTopology, targetTopology } = input;
  const volumes = [bootTopology, targetTopology].filter(v => !!v);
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
  const sizing = compute(input, architecture);
  const scope = JSON.stringify([
    revision, ns, disk, targetUID, architecture, suggestedNode,
    boot?.uid, target?.uid, sizing.chosen?.uid, sizing.chosen?.resourceVersion,
  ]);
  const fits = hosts?.filter(n => !n.architecture || n.architecture === architecture);
  const available = fits ? new Set(fits.map(n => n.name)) : undefined;
  const eligible = available ? nodes.filter(n => available.has(n.name)) : nodes;
  const { lost, placement } = resolveChoice(input, scope, architecture, suggestedNode);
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
  return {
    ...sizing, architecture, onlyArch, scope, suggestedNode, hint, eligible,
    placement, conflict, lost, media: mediaIssue(input, volumes),
    locality: volumeSummary(volumes, hosts, boot),
    uncertain: volumes.some(v => v.state === "unknown" || v.state === "pending"),
    conflictSection: fits && !fits.length && hosts?.length ? "compute" : "placement",
  };
}
