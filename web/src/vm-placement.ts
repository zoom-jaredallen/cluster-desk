import type { BootPlacement, Disk, InstanceType, InstanceTypeRef, Node, Placement, VMCreate } from "./api/generated";

export type Mode = "disk" | "install" | "live";
export type Topology = Pick<BootPlacement, "nodes"> & { state: BootPlacement["state"] | "checking" };
export type NodeChoice =
  | { scope: string; kind: "automatic" }
  | { scope: string; kind: "pending" }
  | { scope: string; kind: "confirmed"; value: Placement; listed: boolean };

export function nodeChoice(scope: string, value: Placement | null | undefined, nodes: readonly Node[]): NodeChoice {
  if (value === undefined) return { scope, kind: "automatic" };
  if (value === null) return { scope, kind: "pending" };
  return { scope, kind: "confirmed", value, listed: nodes.some(n => n.name === value.node) };
}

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
  if (!boot) return disk ? "Disk changed. Select it again." : "Select boot media";
  const issue = unavailable(boot, mode, used);
  if (issue) return issue;
  if (mode === "install") {
    if (!target) return "Select the installation target";
    const targetIssue = unavailable(target, "target", used);
    if (targetIssue) return targetIssue;
    if (!confirmed) return "Confirm the installer can overwrite the target";
  }
  return volumes.some(v => v.state === "changed")
    ? "Storage changed. Check the claim and reselect the disk."
    : "";
}

function volumeSummary(volumes: Topology[], hosts: BootPlacement["nodes"] | undefined, boot?: Disk) {
  if (volumes.some(v => v.state === "checking")) return "Checking volume affinity…";
  if (volumes.some(v => v.state === "changed")) return "Review the current storage binding.";
  if (hosts) {
    const names = hosts.slice(0, 4).map(n => n.name).join(", ");
    const unit = hosts.length === 1 ? "node" : "nodes";
    return hosts.length + " matching storage " + unit + " · " + names + (hosts.length > 4 ? " …" : "");
  }
  if (volumes.some(v => v.state === "unknown"))
    return "Storage placement unknown. Verify the claim and host before starting.";
  if (volumes.some(v => v.state === "pending")) return "Placement depends on claim binding.";
  return boot ? "No volume node affinity. Kubernetes still checks scheduling." : "";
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
  if (!current) return { lost: false, placement: suggestedNode ? null : undefined };
  if (current.kind === "automatic") return { lost: false, placement: undefined };
  if (current.kind === "pending") return { lost: false, placement: null };

  // A manually entered host may be outside a partial inventory. Losing a
  // previously visible host invalidates its confirmation.
  const selected = current.value;
  const lost = selected.architecture !== architecture ||
    (current.listed && !nodes.some(n => n.name === selected.node && n.arch === architecture));
  return { lost, placement: lost ? null : selected };
}

function placementConflict(
  checking: boolean,
  hosts: BootPlacement["nodes"] | undefined,
  fits: BootPlacement["nodes"] | undefined,
  placement: Placement | null | undefined,
) {
  if (checking) return "Checking storage placement…";
  if (hosts && !hosts.length) return "No visible node matches all selected volumes. Check storage affinity.";
  if (fits && !fits.length) return "Storage requires a different architecture. Check the image and guest settings.";
  if (placement && fits && !fits.some(n => n.name === placement.node))
    return "This node cannot access all selected volumes. Choose a matching node.";
  return placement === null ? "Review and confirm the target node" : "";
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
  const conflict = placementConflict(checking, hosts, fits, placement);
  return {
    ...sizing, architecture, onlyArch, scope, suggestedNode, hint, eligible,
    placement, conflict, lost, media: mediaIssue(input, volumes),
    locality: volumeSummary(volumes, hosts, boot),
    uncertain: volumes.some(v => v.state === "unknown" || v.state === "pending"),
    conflictSection: fits && !fits.length && hosts?.length ? "compute" : "placement",
  };
}
