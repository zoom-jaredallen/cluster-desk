import { test } from "node:test";
import assert from "node:assert/strict";
import { initialDraft } from "../src/image-deployment.ts";
import {
  restoreDefaults,
  exportDefaults,
  readDefaults,
  safeDefaults,
} from "../src/private-templates.ts";
test("private-templates allowlist and rebind every destination-specific value", () => {
  const draft = {
    ...initialDraft("PRIVATE-A"),
    name: "PRIVATE-name",
    image: "host.invalid/notes@sha256:" + "a".repeat(64),
    pullSecret: "PRIVATE-credential",
    args: ["PRIVATE-literal"],
    mounts: [{ claim: "PRIVATE-data", mountPath: "/files", readOnly: false }],
    environment: [
      {
        kind: "Secret",
        name: "TOKEN",
        source: "PRIVATE-source",
        key: "PRIVATE-key",
      },
    ],
  };
  const text = exportDefaults(safeDefaults(draft, "fast", true));
  assert.doesNotMatch(text, /PRIVATE/);
  const obj = JSON.parse(text);
  for (const bad of [
    { ...obj, schemaVersion: 99 },
    { ...obj, defaults: { ...obj.defaults, pullSecret: "private" } },
    { ...obj, defaults: { ...obj.defaults, replicas: "1" } },
    {
      ...obj,
      defaults: {
        ...obj.defaults,
        variables: [{ kind: "Secret", name: "TOKEN", source: "bad" }],
      },
    },
  ])
    assert.throws(() => readDefaults(JSON.stringify(bad)));
  const restored = restoreDefaults(readDefaults(text), "studio");
  assert.equal(restored.namespace, "studio");
  assert.equal(restored.environment[0].source, "");
  assert.equal(restored.mounts[0].claim, "");
  assert.equal(restored.image, draft.image);
  const imported = readDefaults(text);
  const exported = safeDefaults(restored, "fast", false, imported);
  assert.equal(exported.requiresPullSecret, true);
  assert.equal(exported.askHostname, true);
});
