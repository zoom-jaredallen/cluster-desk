import assert from "node:assert/strict";
import { test } from "node:test";
import { generateKeyPairSync, sign } from "node:crypto";
import {
  APIVersion,
  defineViewer,
  encode,
  requirements,
  verifySignature,
} from "./index.ts";
import { widgets } from "./example.ts";

test("typed draft and the contract agree on host permissions", () => {
  assert.equal(widgets.apiVersion, APIVersion);
  assert.deepEqual(requirements(widgets), [
    {
      group: "example.org",
      version: "v1",
      resource: "widgets",
      kind: "Widget",
      scope: "namespaced",
      verb: "list",
    },
  ]);
  const result = encode(widgets);
  assert.equal(result.at(-1), 10);
  assert.deepEqual(JSON.parse(new TextDecoder().decode(result)), widgets);
});

test("authoring errors point at the invalid field", () => {
  const resource = widgets.resources[0];
  const draft = {
    name: widgets.name,
    version: widgets.version,
    resources: [resource],
  };
  assert.throws(() => defineViewer({ ...draft, version: "01.0.0" }), /version/);
  assert.throws(
    () => defineViewer({ ...draft, login: "http://invalid" }),
    /login/,
  );
  assert.throws(
    () => defineViewer({ ...draft, resources: [resource, resource] }),
    /resources\[1\]/,
  );
  assert.throws(() => defineViewer({ ...draft, name: "vms" }), /name/);
  for (const [field, value] of [
    ["group", "other.k8s.io"],
    ["version", "v1/other"],
    ["resource", "secrets"],
    ["kind", "SeCrEt"],
    ["columns", { Token: "spec.token" }],
  ]) {
    assert.throws(
      () =>
        defineViewer({
          ...draft,
          resources: [{ ...resource, [field]: value }],
        }),
      new RegExp(field),
    );
  }
});

test("signature covers the exact encoded bytes with an independent trust anchor", async () => {
  const { publicKey, privateKey } = generateKeyPairSync("ed25519");
  const trust = await crypto.subtle.importKey(
    "spki",
    publicKey.export({ type: "spki", format: "der" }),
    "Ed25519",
    false,
    ["verify"],
  );
  const data = encode(widgets);
  const signature = sign(null, data, privateKey).toString("base64");
  assert.equal(await verifySignature(data, signature, trust), true);
  assert.equal(
    await verifySignature(data.subarray(1), signature, trust),
    false,
  );
  assert.equal(await verifySignature(data, "??", trust), false);
});

test("list kind override is retained without adding permissions", () => {
  const draft = {
    name: widgets.name,
    version: widgets.version,
    resources: [{ ...widgets.resources[0], listKind: "widget-Inventory" }],
  };
  const manifest = defineViewer(draft);
  assert.equal(JSON.parse(new TextDecoder().decode(encode(manifest))).resources[0].listKind, "widget-Inventory");
  assert.deepEqual(requirements(manifest), requirements(widgets));
  for (const listKind of ["", null, "invalid/kind", widgets.resources[0].kind]) {
    assert.throws(() => defineViewer({
      ...draft,
      resources: [{ ...widgets.resources[0], listKind }],
    }), /listKind/);
  }
});
