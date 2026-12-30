import { relative, sep } from "node:path";

// Rollup's importedIds excludes dynamic imports and erased TypeScript types.
export function sourceGraph(context, directory) {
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

export function checkShellGraph(graph, optionalEntries) {
  if (!graph.has("main.tsx")) throw Error("Missing shell entry main.tsx");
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
  walk("main.tsx", true);
  for (const name of graph.keys()) walk(name, false);
}
