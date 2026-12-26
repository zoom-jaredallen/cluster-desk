import assert from "node:assert/strict";
import test from "node:test";
import { filterIncidents, incidentLink } from "../src/incident-filter.ts";
import type { Incident } from "../src/api/generated.ts";

const pod: Incident = {
  source: "Pods", severity: "warning", fingerprint: "p", rule: "pending",
  state: "active", reason: "Pending", lastObservedAt: "2026-01-01T00:00:00Z",
  nextAction: "Inspect pod", recoveryLink: "#/diagnostics?view=pods&uid=u",
  affected: { kind: "Pod", namespace: "lab", name: "pod", uid: "u", resourceVersion: "1", group: "", version: "v1", cluster: "test" }
};
test("incident-inbox keeps advice and silenced provider alerts separate",()=>{
  const rows:Incident[]=[pod,{...pod,fingerprint:"advice",state:"recommendation"},{...pod,fingerprint:"sil",state:"silenced"},{...pod,fingerprint:"unknown",state:"unknown"}];
  assert.deepEqual(filterIncidents(rows,"active",{}).map(i=>i.fingerprint),["p","unknown"]);
  assert.equal(filterIncidents(rows,"recommendation",{source:"Pods",severity:"warning",namespace:"lab"}).length,1);
  assert.equal(filterIncidents(rows,"silenced",{source:"other"}).length,0);
  assert.equal(filterIncidents(rows,"active",{namespace:"other"}).length,0);
  assert.equal(filterIncidents(rows,"active",{severity:"critical"}).length,0);
});
test("incident-inbox keeps recovery navigation inside the console",()=>{
  assert.equal(incidentLink(pod.recoveryLink),pod.recoveryLink);
  for(const link of ["javascript:alert(1)","https://example.org","#//example.org","/auth/logout"]) assert.equal(incidentLink(link),undefined);
});
