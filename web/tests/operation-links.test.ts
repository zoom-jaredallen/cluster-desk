import test from "node:test";
import assert from "node:assert/strict";
import { capacityLink, traceLink } from "../src/operation-links.ts";

test("capacity-plan and application-trace links retain scope and refuse missing identities", () => {
  const target = { namespace: "lab", kind: "Deployment", name: "worker", uid: "uid-a" };
  assert.equal(traceLink(target), "#/application-trace?namespace=lab&kind=Deployment&name=worker&uid=uid-a");
  assert.equal(capacityLink(target, "2", "1"), "#/capacity?namespace=lab&kind=Deployment&name=worker&uid=uid-a&replicas=2&surge=1");
  assert.equal(traceLink({...target, uid: ""}), undefined);
  assert.equal(traceLink({...target, kind: "Secret"}), undefined);
  assert.equal(capacityLink({...target, kind: "Job"}), undefined);
});
