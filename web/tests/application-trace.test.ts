import { test } from "node:test";
import assert from "node:assert/strict";
import { appendTrace, orderTrace } from "../src/application-trace-order.ts";
import type { ApplicationTrace, ApplicationTraceNode } from "../src/api/generated.ts";

function node(id: string, health: ApplicationTraceNode["health"]="observed"): ApplicationTraceNode {
  return { id, uid: id, name: id, kind: "Pod", namespace: "lab", apiVersion: "v1", resourceVersion: "1", health, reason: "" };
}
function edge(from:string,to:string){return {from,to,evidence:"Controller UID"}}
const sample: ApplicationTrace={
  root:"root", observedAt:"2026-12-26T00:00:00Z",state:"complete",warnings:[],
  nodes:[node("root"),node("right"),node("left"),node("shared","failed")],
  edges:[edge("root","right"),edge("root","left"),edge("left","shared"),edge("right","shared"),edge("shared","root")],
  paths:[{label:"/shop",firstFailure:"shared",health:"failed",reason:"Readiness"}],
};

test("application-trace orders failures first and expands shared and cyclic references once",()=>{
  const ordered = orderTrace(sample);
  assert.deepEqual(ordered.map(row=>[row.node.id,row.depth]),[["root",0],["left",1],["shared",2],["right",1]]);
  assert.deepEqual(ordered.find(r=>r.node.id==="shared")?.links.map(l=>l.parent.name),["left","right"]);
  assert.deepEqual(orderTrace(sample,new Set(["root"])).map(r=>r.node.id),["root"]);
});
test("application-trace continuations append only matching snapshots and retain cross-page links",()=>{
  const page = { ...sample, continue:"1",nodes:sample.nodes.slice(0,1),edges:[] };
  const rest = { ...sample,nodes:sample.nodes.slice(1) };
  assert.deepEqual(appendTrace(page,rest), sample);
  assert.equal(appendTrace(page,{...rest,root:"replacement"}),undefined);
  assert.equal(appendTrace(page,sample),undefined);
  assert.equal(appendTrace(page,{...rest,nodes:[{...node("foreign"),namespace:"other"}]}),undefined);
});
