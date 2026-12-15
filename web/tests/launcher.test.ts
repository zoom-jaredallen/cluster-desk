import test from "node:test";
import assert from "node:assert/strict";
import { launchAddress, matchesApp, releaseKey } from "../src/launch-model.ts";

test("only open complete web addresses, no credentials or internal services", () => {
  for (const url of [
    "javascript:alert(1)",
    "//test",
    "https://alice:p@host/",
    "https://host/?token=1",
    "https://service.lab.svc.cluster.local:80",
    "http://foo.svc.",
    "https://x\\bad",
    "file:///tmp",
    "https://host/#secret",
  ])
    assert.equal(launchAddress(url), "", url);
  assert.equal(
    launchAddress("https://example.test/admin/"),
    "https://example.test/admin/",
  );
  assert.equal(
    launchAddress("http://[fd01::55]:3000"),
    "http://[fd01::55]:3000/",
  );
});
test("pinning uses the installation identity and search includes the namespace", () => {
  const a = {
    name: "desk-dns",
    namespace: "home",
    uid: "before",
    chart: "pihole",
  };
  assert.notEqual(releaseKey(a), releaseKey({ ...a, uid: "after" }));
  assert(matchesApp(["Pi-hole", a.namespace, a.name], "PIhole home"));
  assert(!matchesApp(["Pi-hole", a.namespace, a.name], "PIhole stage"));
});
