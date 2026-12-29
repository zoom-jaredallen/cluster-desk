import test from "node:test";
import assert from "node:assert/strict";
import { fullName, observation, reviewAllowed } from "../src/dns-model.ts";

test("DNS normalizes relative and enrolled absolute names without redirecting foreign absolute names", () => {
  assert.equal(
    fullName(" Build.Web ", "pods.home.arpa"),
    "build.web.pods.home.arpa",
  );
  assert.equal(
    fullName("Build.Pods.Home.Arpa.", "pods.home.arpa"),
    "build.pods.home.arpa",
  );
  assert.equal(fullName("pods.home.arpa", "pods.home.arpa"), "pods.home.arpa");
  assert.equal(
    fullName("elsewhere.test.", "pods.home.arpa"),
    "elsewhere.test.",
  );
});

test("DNS observations expire and compare all requested targets independently of order", () => {
  const time = Date.parse("2026-12-01T01:00:00Z");
  const answer = {
    status: "answer",
    values: ["one.example.", "two.example."],
    ttl: 30,
    observedAt: new Date(time).toISOString(),
  };
  const values = ["TWO.example", "one.example."];
  assert.equal(observation(values, undefined, time), "Requested");
  assert.equal(observation(values, answer, time), "Observed");
  assert.equal(observation(values.slice(1), answer, time), "Mismatch");
  assert.equal(observation(values, answer, time + 30001), "Stale");
  assert.equal(
    observation(values, { ...answer, status: "timeout" }, time),
    "Timed out",
  );
  assert.equal(
    observation(values, { ...answer, status: "pending" }, time),
    "Waiting",
  );
});

test("DNS review requires explicit capability and a known path", () => {
  assert.equal(reviewAllowed({ mode: "git", canReview: true }, false), true);
  assert.equal(
    reviewAllowed({ mode: "direct", canReview: true }, false),
    false,
  );
  assert.equal(reviewAllowed({ mode: "direct", canReview: true }, true), true);
  assert.equal(
    reviewAllowed({ mode: "observe", canReview: true }, true),
    false,
  );
  assert.equal(reviewAllowed({ mode: "git", canReview: false }, true), false);
});

test("CD-BUG-0046 DNS compares IPv6 addresses in the same canonical form", () => {
  const now = Date.parse("2026-12-01T01:00:00Z");
  const answer = {
    status: "answer",
    values: ["2001:db8::42"],
    ttl: 300,
    observedAt: new Date(now).toISOString(),
  };
  assert.equal(observation(["2001:0DB8:0000:0000:0000:0:0:0042"], answer, now), "Observed");
  assert.equal(observation(["2001:db8::43"], answer, now), "Mismatch");
  assert.equal(observation(["2001:::db8::42"], answer, now), "Mismatch");
});
