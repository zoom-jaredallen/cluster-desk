import test from "node:test";
import assert from "node:assert/strict";
import { vmSubmission } from "../src/vm-submission.ts";

const draft = {
  name: "guest", boot: { name: "disk", uid: "one" }, install: false, confirmed: false,
  firstBoot: true, hostname: "guest", key: "ssh-ed25519 AAAA comment", validIdentity: true,
  validHostname: true, blocked: false, changed: false, placement: undefined, reviewed: true,
  architecture: "arm64" as const, cpu: 2, memoryGiB: 4, startup: {},
};

test("only a current reviewed VM request can carry a boot disk and public key", () => {
  for (const change of [{validIdentity:false}, {boot:undefined}, {install:true}, {changed:true},
    {blocked:true}, {validHostname:false}, {key:"invalid"}, {placement:null}])
    assert.equal(vmSubmission({...draft, ...change}).kind, "blocked");
  assert.equal(vmSubmission({...draft, reviewed:false}).kind, "review");
  const result = vmSubmission(draft);
  assert.equal(result.kind, "create");
  assert.equal(result.body.expectedDiskUID, "one");
  assert.equal(result.body.sshPublicKey, "ssh-ed25519 AAAA");
  assert.equal(result.body.cpu, 2);
});

test("installation uses only the confirmed target and pinned type", () => {
  const chosen = {scope:"cluster" as const, name:"small", uid:"type", resourceVersion:"12", cpu:8};
  const install = {...draft, firstBoot:false, install:true, chosen, target:{name:"blank", uid:"two"}};
  assert.equal(vmSubmission(install).kind, "blocked");
  const result = vmSubmission({...install, confirmed:true});
  assert.equal(result.kind, "create");
  assert.equal(result.body.expectedTargetUID, "two");
  assert.equal(result.body.sshPublicKey, undefined);
  assert.equal(result.body.cpu, 0);
  assert.deepEqual(result.body.instanceType, {scope:"cluster",name:"small",uid:"type",resourceVersion:"12"});
});
