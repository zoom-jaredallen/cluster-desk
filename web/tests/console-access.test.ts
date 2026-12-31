import assert from "node:assert/strict";
import test from "node:test";
import { certificateAccess, consoleAccess, canWrite } from "../src/console-access.ts";

const user = {
  authenticated: true, mode: "managed", writable: true, role: "administrator" as const,
  writeNamespaces: ["lab"], loginURL: "", uploadConfigured: true,
};
const cap = { modules: ["workloads", "gitops"], writable: true, uploadConfigured: true };

test("write scope, cluster proposals and visible catalog tools use independent gates", () => {
  const access = consoleAccess(user, cap, "workloads", "lab");
  assert.ok(access.writable && access.operationsEnabled && access.manageApps);
  assert.equal(access.canPropose, false);
  assert.equal(consoleAccess(user, cap, "workloads", "other").writable, false);
  const admin = { ...user, allNamespaceAdmin: true };
  assert.ok(consoleAccess(admin, cap, "workloads", "lab").canPropose);
  for (const modules of [["workloads"], ["gitops"], []])
    assert.equal(consoleAccess(admin, { ...cap, modules }, "workloads", "lab").canPropose, false);
  assert.equal(canWrite({ ...user, role: "viewer" }, "lab"), false);
  assert.equal(canWrite({ ...user, writeNamespaces: [] }, ""), false);
});

test("feature omissions preserve legacy capabilities while explicit removals retire actions", () => {
  assert.ok(consoleAccess(user, cap, "disks", "lab").canUpload);
  const disabled = consoleAccess(user, { ...cap, features: [] }, "disks", "lab");
  assert.ok(disabled.moduleMissing && !disabled.canUpload && !disabled.writable);
  assert.equal(consoleAccess(user, undefined, "module/example", "lab").moduleMissing, false);
  assert.equal(consoleAccess(user, cap, "module/example", "lab").moduleMissing, true);
  const proxy = consoleAccess({ ...user, mode: "proxy-viewer" }, cap, "workloads", "lab");
  assert.ok(!proxy.operationsEnabled && !proxy.deliveryEnabled && !proxy.storageEnabled && !proxy.showGuestAdministration);
});

test("certificate issuers use their namespace and logs require cluster access", () => {
  const query = new URLSearchParams("issuerNamespace=other");
  const access = certificateAccess(user, query, "lab");
  assert.equal(access.writable, false);
  assert.equal(access.canWrite("lab"), true);
  assert.equal(access.logAccess, false);
  query.delete("issuerNamespace");
  assert.equal(certificateAccess(user, query, "lab").writable, true);
  assert.equal(certificateAccess({ ...user, allNamespaceAdmin: true }, query, "lab").logAccess, true);
  assert.equal(certificateAccess({ ...user, role: "viewer" }, query, "lab").canWrite("lab"), false);
  assert.equal(consoleAccess(user, undefined, "storage", "lab").storageEnabled, false);
  assert.equal(consoleAccess(user, { ...cap, modules: [] }, "storage", "lab").storageEnabled, true);
});
