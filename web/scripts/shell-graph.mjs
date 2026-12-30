import { relative, resolve, sep } from "node:path";

// Rollup's importedIds excludes dynamic imports and erased TypeScript types.
function sourceGraph(context, directory) {
  const graph = new Map();
  for (const id of context.getModuleIds()) {
    const name = relative(directory, id);
    if (name.startsWith("..") || !/\.tsx?$/.test(name)) continue;
    const imports = context.getModuleInfo(id).importedIds;
    graph.set(name.split(sep).join("/"), imports.map(child =>
      relative(directory, child).split(sep).join("/")));
  }
  return graph;
}

export function checkSourceGraph(graph, entry, optionalEntries = []) {
  if (!graph.has(entry)) throw Error("Missing build entry " + entry);
  const visited = new Set(), path = new Set();
  function walk(name, eager) {
    if (!graph.has(name) || visited.has(name)) return;
    if (path.has(name))
      throw Error("Runtime import cycle: " + [...path, name].join(" -> "));
    if (eager && optionalEntries.includes(name))
      throw Error("Eager workspace import: " + [...path, name].join(" -> "));
    path.add(name);
    for (const child of graph.get(name)) walk(child, eager);
    path.delete(name);
    visited.add(name);
  }
  walk(entry, true);
  for (const name of graph.keys()) walk(name, false);
}

export function sourceGraphPlugin(entry, optionalEntries = []) {
  return {
    name: "cluster-desk-source-graph",
    generateBundle() {
      checkSourceGraph(sourceGraph(this, resolve("src")), entry, optionalEntries);
    },
  };
}
