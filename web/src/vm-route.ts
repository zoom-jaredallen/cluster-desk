import type { VM } from "./model";
export const panes = [
  "Overview",
  "Console",
  "Hardware",
  "Network",
  "Recovery",
  "Events",
  "Settings",
] as const;
export type Pane = (typeof panes)[number];
export const query = () => new URLSearchParams(location.hash.split("?")[1]);
export function listURL(q = query()) {
  for (const key of ["vm", "uid", "target", "pane", "inspect"]) q.delete(key);
  return "#/vms" + (q.size ? "?" + q : "");
}
export function guestURL(
  vm: Pick<VM, "namespace" | "name" | "uid">,
  pane: Pane = "Overview",
  inspect = false,
  q = location.hash.split("?")[0] === "#/vms"
    ? query()
    : new URLSearchParams({ namespace: vm.namespace }),
) {
  q.set("target", vm.namespace);
  q.set("vm", vm.name);
  q.set("uid", vm.uid);
  q.set("pane", pane);
  if (inspect) q.set("inspect", "1");
  else q.delete("inspect");
  return "#/vms?" + q;
}
export function selected(q: URLSearchParams, vms: VM[]) {
  const ns = q.get("target") || q.get("namespace");
  return vms.find(
    (v) =>
      v.uid &&
      v.uid === q.get("uid") &&
      v.name === q.get("vm") &&
      v.namespace === ns,
  );
}
export function placement(vm: VM, nodes: { name: string; arch: string }[]) {
  const arch = vm.hostArch || vm.guestArch;
  if (!vm.node || !arch || !nodes.some((n) => n.name === vm.node))
    return "Placement is not confirmed.";
  const count = nodes.filter(
    (n) => n.name !== vm.node && n.arch === arch,
  ).length;
  return count
    ? count +
        " other visible " +
        arch.toUpperCase() +
        " host" +
        (count === 1 ? "" : "s") +
        ". CPU, capacity, disks and networking still need to match."
    : "No second " +
        arch.toUpperCase() +
        " host is visible. Plan for an interruption before draining this node.";
}
