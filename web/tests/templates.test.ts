import test from "node:test";
import assert from "node:assert/strict";
import {
  validateTemplate,
  importTemplate,
  readTemplates,
  saveTemplate,
  deleteTemplate,
} from "../src/templates.ts";

const preset = {
  version: 1,
  name: "Lab installer",
  architecture: "amd64",
  cpu: 4,
  memoryGiB: 8,
  bootMethod: "install",
} as const;

test("version 1 round trips all boot methods and hardware limits", async () => {
  for (const settings of [
    { ...preset, bootMethod: "live" },
    { ...preset, cpu: 128, memoryGiB: 1024 },
    {
      ...preset,
      architecture: "arm64",
      bootMethod: "boot",
      cpu: 1,
      memoryGiB: 1,
    },
  ]) {
    const file = new File([JSON.stringify(settings)], "shared.json");
    assert.deepEqual(await importTemplate(file), settings);
  }
});

test("rejects extra fields, missing fields, invalid settings and unsupported versions", () => {
  for (const extra of [
    "sshPublicKey",
    "namespace",
    "placement",
    "disk",
    "confirmed",
    "hostname",
    "expectedTargetUID",
  ]) {
    assert.throws(() => validateTemplate({ ...preset, [extra]: "private" }));
  }
  for (const change of [
    { version: 2 },
    { version: "1" },
    { architecture: "x86" },
    { bootMethod: undefined },
    { bootMethod: "iso" },
    { name: " " },
    { name: "a".repeat(65) },
    { name: "x\ny" },
    { cpu: "2" },
    { cpu: 0 },
    { cpu: 1.5 },
    { cpu: 129 },
    { memoryGiB: 0 },
    { memoryGiB: 1025 },
    { memoryGiB: NaN },
  ])
    assert.throws(() => validateTemplate({ ...preset, ...change }));
  for (const value of [null, [], {}, 3])
    assert.throws(() => validateTemplate(value));
});

test("rejects oversized and malformed files with actionable messages", async () => {
  await assert.rejects(
    importTemplate(new File([" ".repeat(16385)], "big.json")),
    /16 KiB/,
  );
  await assert.rejects(importTemplate(new File(["{"], "invalid.json")), /JSON/);
});

test("saves locally, rejects duplicates and removes only the chosen template", () => {
  let raw: string | null = null;
  const storage = {
    getItem: () => raw,
    setItem: (_: string, next: string) => {
      raw = next;
    },
  };
  assert.deepEqual(readTemplates(storage), []);
  saveTemplate(storage, preset);
  assert.deepEqual(JSON.parse(raw!), [preset]);
  assert.throws(
    () => saveTemplate(storage, { ...preset, name: " lab installer " }),
    /already/,
  );
  const second = { ...preset, name: "Second" };
  saveTemplate(storage, second);
  assert.throws(
    () => deleteTemplate(storage, { ...preset, cpu: 2 }),
    /changed/,
  );
  deleteTemplate(storage, preset);
  assert.deepEqual(readTemplates(storage), [second]);
  raw = "invalid data";
  assert.throws(() => saveTemplate(storage, preset));
  assert.equal(raw, "invalid data");
});

test("version 2 saves a portable type name and scope, never a live identity or manual sizing", () => {
  const shared = {
    version: 2,
    name: "Shared",
    architecture: "amd64",
    bootMethod: "boot",
    instanceType: { scope: "namespace", name: "general.small" },
  };
  assert.deepEqual(validateTemplate(shared), shared);
  for (const change of [
    { cpu: 1 },
    { namespace: "lab" },
    { instanceType: null },
    ...[
      { uid: "old" },
      { resourceVersion: "9" },
      { scope: "global" },
      { name: "other/type" },
      { name: "bad..type" },
    ].map((fields) => ({
      instanceType: { ...shared.instanceType, ...fields },
    })),
  ])
    assert.throws(() => validateTemplate({ ...shared, ...change }));
});
