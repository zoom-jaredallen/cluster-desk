import assert from "node:assert/strict";
import test from "node:test";
import { quantityGiB } from "../src/model.ts";
import {
  compareRows, confirmedRequest, quotaEffect, resumeRequest,
} from "../src/namespace-profile-model.ts";

const profile = {
  id: "development", name: "Development", version: "v3",
  quota: { "requests.cpu": "2", "requests.storage": "20Gi", "services.loadbalancers": "0" },
  defaultRequest: { cpu: "100m", memory: "128Mi" },
};
const request = {
  namespace: "sandbox", uid: "original", profileId: profile.id, version: profile.version,
  overrides: { "requests.storage": "18Gi" },
};
const receipt = {
  ...request, requestId: "setup1", state: "review", message: "Checked", token: "review", expires: 2000000000,
  rows: [
    { key: "requests.storage", configured: "10Gi", enforced: "8Gi", used: "6Gi", proposed: "20Gi", remaining: "14Gi" },
    { key: "services.loadbalancers", configured: "1", enforced: "1", used: "0", proposed: "0" },
  ],
  steps: [{ kind: "ResourceQuota", state: "verified", message: "" },
    { kind: "LimitRange", state: "pending", message: "" }],
  canRollback: false,
};

test("quota preview keeps configured and enforced values and recalculates after edits", () => {
  const rows = compareRows(profile, receipt.rows, request.overrides);
  const storage = rows.find(row => row.key === "requests.storage")!;
  assert.equal(storage.configured, "10Gi");
  assert.equal(storage.enforced, "8Gi");
  assert.equal(storage.proposed, "18Gi");
  assert.equal(quotaEffect(storage, quantityGiB), "12 GiB left");
  const balancer = rows.find(row => row.key === "services.loadbalancers")!;
  assert.equal(quotaEffect(balancer, quantityGiB), "Blocked");
  assert.equal(quotaEffect({ ...balancer, proposed: "1" }, quantityGiB), "1 left");
  assert.equal(rows.filter(row => row.configured !== row.proposed).length, 5);
  assert.equal(compareRows({ ...profile, defaultRequest: undefined }, receipt.rows, {}).length, 3);
});

test("missing use never reads as zero and invalid or overdrawn quotas show no invented remainder", () => {
  const row = receipt.rows[0];
  assert.equal(quotaEffect({ ...row, used: undefined, remaining: undefined }, quantityGiB), "Unknown");
  assert.equal(quotaEffect({ ...row, proposed: "bad", remaining: undefined }, quantityGiB), "Unknown");
  assert.equal(quotaEffect({ ...row, proposed: "4Gi", remaining: undefined }, quantityGiB), "2 GiB over");
  assert.equal(quotaEffect({ key: "requests.cpu", used: "650m", proposed: "2" }, quantityGiB), "1.35 CPU left");
});

test("confirmation binds exact intent, never upgrades a creation or external review to a policy write", () => {
  assert.deepEqual(confirmedRequest(request, receipt), {
    ...request, confirm: { name: "sandbox", token: receipt.token, expires: receipt.expires },
  });
  for (const diff of [{ uid: "other" }, { namespace: "elsewhere" }, { version: "v4" },
    { state: "export" }, { state: "create" }, { state: "blocked" }, { token: undefined }, { requestId: "" }]) {
    assert.equal(confirmedRequest(request, { ...receipt, ...diff }), undefined);
  }
  const creation = { ...request, uid: undefined };
  assert.equal(confirmedRequest(creation, receipt), undefined);
  assert.ok(confirmedRequest(creation, { ...receipt, state: "create", uid: undefined }));
});

test("resume needs a checked matching identity, preserves the approved version and requires explicit rollback eligibility", () => {
  const incomplete = { ...receipt, state: "incomplete" };
  const { overrides, ...source } = request;
  assert.deepEqual(resumeRequest(incomplete, request), { ...source, requestId: "setup1" });
  for (const diff of [{ uid: "replacement" }, { uid: undefined }, { namespace: "other" },
    { state: "drift" }, { state: "unconfirmed" }, { state: "verified" }]) {
    assert.equal(resumeRequest({ ...incomplete, ...diff }, request), undefined);
  }
  const verified = { ...receipt, state: "verified" };
  assert.equal(resumeRequest(verified, request, true), undefined);
  assert.deepEqual(resumeRequest({ ...verified, canRollback: true }, request, true),
    { ...source, requestId: "setup1", rollback: true });
});
