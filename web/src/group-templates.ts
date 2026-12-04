import type { SGGroup, SGRule } from "./api/generated";
export const starters = [
  {
    id: "web",
    name: "Web server",
    description: "Inbound HTTP and HTTPS",
    ports: [
      ["TCP", 80],
      ["TCP", 443],
    ],
    outbound: false,
  },
  {
    id: "ssh",
    name: "Linux administration",
    description: "Inbound SSH",
    ports: [["TCP", 22]],
    outbound: false,
  },
  {
    id: "rdp",
    name: "Remote desktop",
    description: "Inbound RDP over TCP and UDP",
    ports: [
      ["TCP", 3389],
      ["UDP", 3389],
    ],
    outbound: false,
  },
  {
    id: "dns",
    name: "DNS client",
    description: "Outbound DNS over UDP and TCP",
    ports: [
      ["UDP", 53],
      ["TCP", 53],
    ],
    outbound: true,
  },
] as const;
export function draftFor(id: string, groups: SGGroup[]): SGGroup | undefined {
  if (!id.includes("-") && id !== "new") return groups.find((g) => g.id === id);
  const draft: SGGroup = {
    id: crypto.randomUUID().replaceAll("-", ""),
    name: "",
    description: "",
    revision: 0,
    ingress: true,
    egress: false,
    rules: [],
    members: [],
  };
  if (id === "new") return draft;
  if (id === "new-template") return { ...draft, template: true };
  const starter = starters.find((t) => "starter-" + t.id === id);
  if (starter)
    return {
      ...draft,
      description: starter.description,
      ingress: !starter.outbound,
      egress: starter.outbound,
      rules: starter.ports.map(([protocol, port]) => ({
        protocol,
        port,
        direction: starter.outbound ? "Egress" : "Ingress",
        cidr: "",
        peer: "",
      })),
    };
  const source = groups.find(
    (g) => "copy-" + g.id === id || "template-" + g.id === id,
  );
  if (!source) return;
  return {
    ...draft,
    template: id.startsWith("template-") || undefined,
    ingress: source.ingress,
    egress: source.egress,
    description: source.description,
    rules: source.rules.map((r) => ({
      ...r,
      peer: r.peer === source.id ? draft.id : r.peer,
    })),
  };
}
export function duplicateRule(rules: SGRule[]) {
  const seen = new Set<string>();
  return rules.some((r) => {
    const key = JSON.stringify([
      r.direction,
      r.protocol,
      r.port,
      r.endPort,
      r.cidr,
      r.peer,
    ]);
    if (seen.has(key)) return true;
    seen.add(key);
    return false;
  });
}
