import type {
  ApplicationTrace,
  ApplicationTraceNode,
} from "./api/generated";

type TraceLink = { parent: ApplicationTraceNode; evidence: string };
type Row = {
  node: ApplicationTraceNode;
  depth: number;
  links: TraceLink[];
  branch: boolean;
};

// The server binds the cursor to the complete graph. Retain cross-page
// relationships only while the root and namespace still agree.
export function appendTrace(previous: ApplicationTrace, page: ApplicationTrace) {
  if (previous.root !== page.root) return;
  const ids = new Set(previous.nodes.map((node) => node.id));
  const ns = previous.nodes[0]?.namespace;
  for (const node of page.nodes) {
    if (node.namespace !== ns || ids.has(node.id)) return;
    ids.add(node.id);
  }
  return {
    ...page,
    nodes: [...previous.nodes, ...page.nodes],
    edges: [...previous.edges, ...page.edges],
  };
}

// Share one deterministic traversal across both presentations. A resource
// appears once, but retains the evidence from every incoming edge.
export function orderTrace(
  graph: ApplicationTrace,
  collapsed: ReadonlySet<string> = new Set(),
): Row[] {
  const nodes = new Map(graph.nodes.map((node) => [node.id, node]));
  const links = new Map<string, TraceLink[]>();
  const children = new Map<string, Set<string>>();
  for (const edge of graph.edges) {
    const parent = nodes.get(edge.from);
    if (!parent || !nodes.has(edge.to) || edge.to === graph.root) continue;
    const branch = children.get(parent.id) ?? new Set();
    branch.add(edge.to);
    children.set(parent.id, branch);
    const incoming = links.get(edge.to) ?? [];
    incoming.push({ parent, evidence: edge.evidence });
    links.set(edge.to, incoming);
  }
  const priority = new Set<string>();
  for (const path of graph.paths) {
    if (path.firstFailure) priority.add(path.firstFailure);
  }
  for (const id of priority) {
    for (const link of links.get(id) ?? []) priority.add(link.parent.id);
  }
  const compare = (a: string, b: string) =>
    Number(priority.has(b)) - Number(priority.has(a)) ||
    nodes.get(a)!.name.localeCompare(nodes.get(b)!.name) ||
    a.localeCompare(b);
  const seen = new Set<string>();
  const rows: Row[] = [];
  function visit(id: string, depth: number) {
    const node = nodes.get(id);
    if (!node || seen.has(id) || depth > 10) return;
    seen.add(id);
    const next = [...(children.get(id) ?? [])].sort(compare);
    const incoming = links.get(id) ?? [];
    incoming.sort((a, b) => compare(a.parent.id, b.parent.id));
    rows.push({ node, depth, links: incoming, branch: next.length > 0 });
    if (!collapsed.has(id)) {
      for (const child of next) visit(child, depth + 1);
    }
  }
  visit(graph.root, 0);
  return rows;
}
