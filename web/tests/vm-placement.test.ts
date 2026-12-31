import { test } from "node:test";
import assert from "node:assert/strict";
import { evaluatePlacement, nodeChoice, selectMedia, unavailable } from "../src/vm-placement.ts";

const arm = { name: "worker", architecture: "arm64" };
const x86 = { name: "tower", architecture: "amd64" };
const nodes = [arm, x86].map(n => ({name: n.name, arch: n.architecture, cpuCores: 4, memoryGiB: 8}));
const boot = { name: "root", namespace: "lab", uid: "one", format: "QCOW2", phase: "Succeeded" };
const iso = { ...boot, format: "ISO", name: "linux", uid: "two" };
const target = { ...boot, name: "blank", uid: "three", blank: true, phase: "WaitForFirstConsumer" };
const restricted = (...nodes: typeof arm[]) => ({state: "restricted", nodes});
const base = Object.freeze({
  ns: "lab", mode: "disk", disks: [boot, iso, target], disk: boot.uid, boot,
  targetUID: "", used: new Set<string>(), confirmed: false, nodes, types: [],
  cpu: 2, memoryGiB: 2, revision: 0,
});
const named = {
  node: "worker", expectedNodeUID: "uid-worker", architecture: "arm64", tolerations: [],
};

test("VM placement selects media by namespace, UID and boot method", () => {
  assert.equal(selectMedia(base).firstBoot, true);
  for (const changes of [{ns: "team"}, {disk:"replacement"}, {mode:"live"}])
    assert.equal(selectMedia({...base, ...changes}).boot, undefined);
  const selected = selectMedia({...base, mode: "install", disk: iso.uid, targetUID: target.uid});
  assert.equal(selected.boot, iso);
  assert.equal(selected.target, target);
  assert.equal(selected.firstBoot, false);
  assert.equal(unavailable(target, "target", base.used), "");
  assert.match(unavailable(boot, "disk", new Set(["lab/root"])), /Referenced/);
});

test("VM placement distinguishes pending, unknown and incompatible storage", () => {
  for (const [state, reason] of [["pending", /binding/], ["unknown", /unknown/], ["checking", /Checking/]]) {
    const plan = evaluatePlacement({...base, bootTopology: {state, nodes: []}});
    assert.match(plan.locality, reason);
    assert.equal(plan.uncertain, state !== "checking");
  }
  const install = {...base, mode:"install", disk:iso.uid, boot:iso, targetUID:target.uid,
    target, bootTopology: restricted(arm, x86), targetTopology: restricted(x86)};
  const result = evaluatePlacement(install);
  assert.equal(result.architecture, "amd64");
  assert.equal(result.suggestedNode, "tower");
  assert.match(result.media, /overwrite/);
  assert.equal(evaluatePlacement({...install, confirmed:true}).media, "");
  assert.match(evaluatePlacement({...install, override:"arm64"}).conflict, /architecture/);
  for (const host of [{...arm, name:"missing"}, {...x86, architecture:"arm64"}]) {
    assert.match(evaluatePlacement({...install, targetTopology:restricted(host)}).conflict, /No visible node/);
  }
});

test("VM placement retains a confirmed identity only in its reviewed scope", () => {
  const profile = {scope:"namespace",name:"small"};
  const type = {...profile, uid:"type",resourceVersion:"1",architecture:"arm64",cpu:2,memory:"2Gi"};
  const input = {...base, profile, types:[type], bootTopology:restricted(arm)};
  const plan = evaluatePlacement(input);
  assert.equal(plan.placement, null);
  const choice = nodeChoice(plan.scope, named, nodes);
  assert.equal(evaluatePlacement({...input, choice}).placement, named);
  for (const change of [
    {ns:"other"}, {boot:undefined}, {disk:"replacement"}, {revision:1}, {override:"amd64"},
    {types:[{...type, uid:"new"}]}, {types:[{...type, resourceVersion:"2"}]}, {nodes:[nodes[1]]},
  ]) assert.notEqual(evaluatePlacement({...input, choice, ...change}).placement, named);
  assert.equal(evaluatePlacement({...input, types:[]}).computeReady,false);
  assert.equal(evaluatePlacement({...input, override:"amd64"}).computeReady,false);
});

test("automatic placement and pending confirmation remain distinct after loss of a named host", () => {
  const input = { ...base, bootTopology: restricted(arm) };
  const { scope } = evaluatePlacement(input);
  const automatic = nodeChoice(scope, undefined, nodes);
  const pending = nodeChoice(scope, null, nodes);
  assert.equal(evaluatePlacement({ ...input, choice: automatic }).placement, undefined);
  assert.equal(evaluatePlacement({ ...input, choice: pending }).placement, null);
  const choice = nodeChoice(scope, named, nodes);
  const lost = evaluatePlacement({ ...input, choice, nodes: [] });
  assert.equal(lost.lost, true);
  assert.equal(lost.placement, null);
  assert.equal(evaluatePlacement({ ...input, choice: pending }).placement, null);
  const manual = nodeChoice(scope, named, []);
  assert.equal(evaluatePlacement({ ...input, choice: manual, nodes: [] }).placement, named);
});
