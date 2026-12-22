import test from "node:test";
import assert from "node:assert/strict";
import {
  launchAddress,
  matchesApp,
  releaseKey,
  storedGroups,
  recentLaunches,
} from "../src/launch-model.ts";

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

test("group membership only restores unique installation and shortcut keys", () => {
  const group = {
    id: "abc",
    name: "Home",
    keys: ["app:lab:abc", "shortcut:1-2-3"],
  };
  assert.deepEqual(
    storedGroups([
      null,
      {},
      { ...group, name: " " },
      {
        ...group,
        keys: [...group.keys, ...group.keys, null, 34, "https://example.org/"],
      },
      group,
    ]),
    [group],
  );
  assert.deepEqual(storedGroups({}), []);
});
test("launch history keeps the latest 50 unique identities without addresses", () => {
  const rows = Array.from({ length: 55 }, (_, i) => ({
    key: "app:lab:" + i,
    at: 100 - i,
  }));
  assert.deepEqual(
    recentLaunches([
      null,
      42,
      {},
      { key: "https://example.org/", at: 3 },
      { ...rows[0], url: "https://example.org/" },
      ...rows,
    ]),
    rows.slice(0, 50),
  );
});
