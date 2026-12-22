import test from "node:test";
import assert from "node:assert/strict";
import {
  launchAddress,
  installationTiles,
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

test("a private installation keeps its tile identity while its verified route changes", () => {
  const op = {
    id: "one",
    namespace: "home",
    name: "movies",
    uid: "controller",
    package: { id: "jellyfin" },
    title: "Jellyfin",
    state: "endpointsReady",
    accessKind: "web",
  };
  const route = {
    ...op,
    chart: "jellyfin",
    status: "Ready",
    address: "https://films.test",
  };
  const key = releaseKey(route);
  const manual = {
    key,
    name: op.title,
    operationId: op.id,
    url: "https://custom.test",
  };
  const build = (apps = [route], ops = [op], links = [], incomplete = false) =>
    installationTiles(
      apps,
      ops,
      new Map(links.map((l) => [l.key, l])),
      "home",
      {
        chartNames: {},
        operationURL: (o) => o.id,
        operationStatus: (s) => s,
        incomplete,
      },
    );
  assert.equal(build([])[0].action, "Set up access");
  assert.equal(build()[0].key, key);
  assert.equal(build().length, 1);
  assert.equal(build()[0].url, "https://films.test/");
  assert.equal(build([], [op], [manual])[0].url, "https://custom.test/");
  assert.equal(build([], [op], [{ ...manual, operationId: "old" }])[0].url, "");
  assert.equal(
    build([route], [op], [{ ...manual, operationId: "old" }])[0].url,
    "https://films.test/",
  );
  assert.equal(build([route], [], [manual])[0].url, "https://films.test/");
  assert.equal(build([route], [op], [manual], true)[0].url, "");
  assert.equal(build([route, route], [op], [manual])[0].url, "");
  assert.equal(build([], [op, { ...op, uid: "other" }], [manual])[0].url, "");
  assert.equal(
    build([], [{ ...op, accessKind: "client" }], [manual])[0].action,
    "Connection details",
  );
  assert.equal(
    build([route], [{ ...op, state: "failed" }], [manual])[0].action,
    "failed",
  );
  assert.deepEqual(
    build(
      [],
      [
        { ...op, state: "superseded" },
        { ...op, namespace: "away" },
      ],
    ),
    [],
  );
});
