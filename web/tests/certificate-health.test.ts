import test from "node:test";
import assert from "node:assert/strict";
import {
  coveredNames,
  dayIn,
  shiftDay,
  deliveryResult,
  deadline,
} from "../src/certificate-health-model.ts";
test("wildcards cover one label only, independent of case and trailing root", () => {
  assert.deepEqual(
    coveredNames([
      "*.lab.example",
      "LAB.example",
      "A.lab.example.",
      "a.b.lab.example",
      "*.b.lab.example",
    ]),
    ["A.lab.example.", "a.b.lab.example"],
  );
});
test("calendar windows use civil dates through Sydney's DST change", () => {
  assert.equal(dayIn("2026-10-03T14:05:00Z", "Australia/Sydney"), "2026-10-04");
  assert.equal(shiftDay("2026-10-04", 6), "2026-10-10");
  assert.equal(dayIn("2026-10-04T13:01:00Z", "Australia/Sydney"), "2026-10-05");
  assert.equal(
    deadline("2026-10-04T13:00:00Z", Date.parse("2026-10-04T12:55:00Z")),
    "In 5 min",
  );
});
test("trust, identity and incomplete probes remain distinct", () => {
  const ok = {
    kind: "Endpoint",
    name: "host",
    namespace: "",
    state: "Matches",
    trust: "trusted" as const,
  };
  assert.equal(deliveryResult([]), "Unchecked");
  assert.equal(deliveryResult([ok]), "Verified match");
  assert.equal(deliveryResult([{ ...ok, trust: "untrusted" }]), "Trust failed");
  assert.equal(
    deliveryResult([ok, { ...ok, state: "Unreachable" }]),
    "Inconclusive",
  );
  assert.equal(
    deliveryResult([ok, { ...ok, state: "Mismatch" }]),
    "Delivery mismatch",
  );
  assert.equal(deliveryResult([{ ...ok, trust: undefined }]), "Inconclusive");
});

import type { Certificate } from "../src/api/generated.ts";
import {
  remember,
  observed,
  clearObservations,
} from "../src/certificate-health-model.ts";
test("delivery evidence expires and never follows a replaced or changed certificate", () => {
  const c = {
    namespace: "lab",
    name: "leaf",
    uid: "id",
    resourceVersion: "1",
    revision: 3,
  } as Certificate;
  remember(
    c,
    [
      {
        kind: "Endpoint",
        name: "example.test",
        namespace: "",
        state: "Mismatch",
      },
    ],
    1000,
  );
  assert.equal(observed(c, 1001)?.state, "Delivery mismatch");
  assert.equal(observed({ ...c, resourceVersion: "2" }, 1001), undefined);
  assert.equal(observed({ ...c, uid: "new" }, 1001), undefined);
  assert.equal(observed(c, 601000), undefined);
  clearObservations();
  assert.equal(observed(c, 1001), undefined);
});
