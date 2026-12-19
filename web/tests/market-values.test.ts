import { stringify } from "yaml";
import test from "node:test";
import assert from "node:assert/strict";
import {
  decodeValues,
  encodeValues,
} from "../src/market-values.ts";
import { chartOptions, newerStable } from "../src/market-versions.ts";
const fields = [
  {
    profile: "p",
    id: "size",
    helmPath: ["worker", "count"],
    minimum: 1,
    maximum: 4,
    type: "integer",
    required: true,
    chartDefaultJson: "1",
  },
  {
    profile: "p",
    id: "flag",
    helmPath: ["enabled"],
    type: "boolean",
    required: true,
  },
  {
    profile: "p",
    id: "quality",
    helmPath: ["quality"],
    type: "enum",
    choices: ["Auto", "HD"],
    required: false,
  },
  {
    profile: "p",
    id: "storage",
    type: "existingFilesystemClaim",
    helmPath: ["persistence", "existingClaim"],
    required: true,
  },
  { profile: "p", id: "credential", type: "existingSecret", required: true },
];
const claims = [{ name: "movies", uid: "current" }];
const draft = {
  size: { value: "3" },
  flag: { value: "false" },
  storage: { name: "movies", uid: "current" },
  credential: { name: "never-copy", uid: "hidden" },
};
test("Helm editor round trips approved paths without identity or secret material", () => {
  const text = encodeValues(fields, draft);
  assert.match(text, /count: 3/);
  assert.doesNotMatch(text, /never-copy|current|credential|hidden/);
  assert.equal(encodeValues(fields, {}, true).trim(), "worker:\n  count: 1");
  assert.deepEqual(decodeValues(text, fields, draft, claims).answers, draft);
  assert.equal(
    decodeValues(text + "quality: HD\n", fields, draft, claims).answers.quality
      .value,
    "HD",
  );
  assert.throws(
    () =>
      decodeValues(text, fields, draft, [{ name: "movies", uid: "different" }]),
    /replaced/,
  );
});
test("guided edits keep authored comments and remove cleared settings", () => {
  const source =
    encodeValues(fields, draft).replace("count: 3", "count: 3 # preserve") +
    "quality: HD\n";
  const text = encodeValues(
    fields,
    { ...draft, size: { value: "4" } },
    false,
    source,
  );
  assert.match(text, /count: 4 # preserve/);
  assert.doesNotMatch(text, /quality/);
  assert.equal(
    decodeValues(text, fields, draft, claims).answers.size.value,
    "4",
  );
});
test("Helm editor rejects unapproved, ambiguous or unsafe YAML", () => {
  for (const text of [
    "worker:\n  count: 0",
    "worker:\n  count: 2\n  count: 3",
    "worker: &w {count: 1}",
    "worker: {count: !!int 1}",
    "---\n{}\n---\n{}",
    "quality: Bad",
    "image: bad",
    "__proto__: 1",
    "constructor: null",
    "enabled: yes",
    "worker: [1]",
    "worker: {count: 1.2}",
    "worker: {count: 1}\nenabled: true\npersistence: {existingClaim: unknown}",
    "x".repeat(17000),
  ]) {
    assert.throws(() => decodeValues(text, fields, draft, claims));
  }
});
test("only identify a newer upstream stable chart with a comparable version", () => {
  assert.equal(newerStable("v1.10.0", "1.9.0"), true);
  for (const x of [
    "1.0.0",
    "1.9.0",
    "2.0.0-beta",
    "v1.10",
    "2.0.0+build.1",
    "v01.10.0",
    undefined,
  ])
    assert.equal(newerStable(x, "1.9.0"), false);
});
test("chart choices use signed package pins, not package chronology", () => {
  const versions = [
    { version: "2.1.0", digest: "one" },
    { version: "2.0.0", digest: "two" },
    { version: "1.0.0", digest: "three" },
  ];
  const options = versions.map((p, i) => ({
    ...p,
    chartVersion: ["1.9.1", "1.10.0", "1.0.0-beta"][i],
    chartDigest: p.digest,
  }));
  assert.deepEqual(
    chartOptions(
      [...options, { ...options[0], digest: "foreign", chartVersion: "9.0.0" }],
      versions,
    ).map((c) => c.chartVersion),
    ["1.10.0", "1.9.1"],
  );
  assert.deepEqual(
    chartOptions(
      [options[0], { ...options[1], chartVersion: "1.9.1" }],
      versions,
    ),
    [],
  );
});
test("full install file preserves locked siblings, lists and references", () => {
  const baseline = JSON.stringify({
    worker: { count: 3, image: "verified" },
    enabled: false,
    persistence: { existingClaim: "movies", enabled: true },
    admin: { existingSecret: "admin" },
    tolerations: [{ effect: "NoSchedule" }],
  });
  const yaml = encodeValues(
    fields,
    draft,
    false,
    stringify(JSON.parse(baseline)),
  );
  const decode = (v: string) =>
    decodeValues(v, fields, draft, claims, baseline);
  assert.match(yaml, /NoSchedule/);
  assert.deepEqual(decode(yaml.replace("count: 3", "count: 2")).answers, {
    ...draft,
    size: { value: "2" },
  });
  for (const text of [
    yaml.replace("verified", "other"),
    yaml.replace("admin", "new"),
    yaml.replace("NoSchedule", "PreferNoSchedule"),
    yaml.replace("verified", "&ref verified"),
    yaml.replace("image: verified", ""),
    yaml + "extra: true\n",
    encodeValues(fields, draft),
  ])
    assert.throws(() => decode(text), /locked|approved/);
});
