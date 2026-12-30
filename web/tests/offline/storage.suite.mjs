import { test } from "node:test";
import assert from "node:assert/strict";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("Longhorn searches 500 volumes, follows identity and loads history only on demand", async (t) => {
    const { page, reply } = await storageFixture(t);
    const volume = {
      name: "pvc-" + "b".repeat(58),
      uid: "live",
      attachment: "attached",
      health: "healthy",
      namespace: "lab",
      claim: "site",
      pv: "pv-site",
      provisionedBytes: 2147483648,
      actualBytes: 123456,
      desiredReplicas: 1,
      node: "arm",
      dataEngine: "v1",
      schedulable: true,
    };
    await reply("storage/longhorn?*", {
      state: "available",
      items: Array.from({ length: 500 }, (_, i) =>
        i === 499 ? volume : { ...volume, uid: String(i), name: "pvc-" + i },
      ),
      capacity: { state: "denied", disks: [] },
    });
    const path = "storage/longhorn/" + volume.name;
    await reply(path + "?*", {
      volume,
      bindingState: "bound",
      replicaState: "available",
      replicas: [
        {
          name: "site-replica",
          node: "arm",
          disk: "ssd",
          state: "running",
          health: "healthy",
        },
      ],
      backupState: "available",
      backups: [],
      metricsAllowed: true,
    });
    const queries = [];
    await page.route("**/api/v1/" + path + "/metrics?*", (r) => {
      const q = new URL(r.request().url()).searchParams;
      queries.push(q);
      const start = "2026-01-01T00:00:00Z",
        end = "2026-01-01T01:00:00Z";
      return r.fulfill({
        json: {
          state: "available",
          window: q.get("window"),
          start,
          end,
          stepSeconds: 15,
          series: [
            "readIops",
            "writeIops",
            "readThroughput",
            "writeThroughput",
            "readLatency",
            "writeLatency",
          ].map((metric) => ({
            metric,
            node: "arm",
            samples: [
              { timestamp: start, value: 0 },
              { timestamp: end, value: 100 },
            ],
          })),
        },
      });
    });
    await page.goto(base + "/#/longhorn?namespace=lab");
    const search = page.getByLabel("Search Longhorn volumes");
    await search.fill(volume.name);
    const link = page.getByRole("link", { name: volume.name, exact: true });
    await link.focus();
    await link.press("Enter");
    await page.getByText("site-replica", { exact: true }).first().waitFor();
    assert.equal(queries.length, 0);
    await page.getByRole("button", { name: "Load I/O history" }).click();
    await page
      .getByText(/IOPS \(ops\/s\)/)
      .first()
      .waitFor();
    assert.equal(queries[0].get("uid"), volume.uid);
    assert.equal(queries[0].get("namespace"), "lab");
    await page.setViewportSize({ width: 390, height: 844 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("link", { name: "Back to Longhorn" }).click();
    assert.equal(await search.inputValue(), volume.name);
  });

  test("storage remains accessible without optional Longhorn and snapshot APIs", async (t) => {
    const { page, reply } = await storageFixture(t, "viewer", false);
    await reply("storage/longhorn?*", {
      state: "missing",
      items: [],
      message: "Longhorn is not installed",
      capacity: { state: "missing", disks: [] },
    });
    await reply("storage/snapshots?*", {
      state: "missing",
      items: [],
      message: "Snapshot API unavailable",
    });
    await reply("storage/snapshot-classes*", {
      state: "missing",
      items: [],
      message: "Snapshot API unavailable",
    });
    const unrelated = [];
    page.on("request", (r) => {
      if (/\/api\/v1\/(inventory|events|modules\/)/.test(r.url()))
        unrelated.push(r.url());
    });
    await page.goto(base + "/#/longhorn?namespace=lab");
    await page.getByText("Longhorn is not installed").first().waitFor();
    await page
      .getByRole("link", { name: "Volume snapshots", exact: true })
      .click();
    await page
      .getByText(/Snapshot API unavailable/)
      .first()
      .waitFor();
    assert.equal(
      await page
        .getByRole("button", { name: /New snapshot|Create backup/ })
        .count(),
      0,
    );
    assert.deepEqual(unrelated, []);
  });

  test("storage distinguishes one known attachment from incomplete consumer evidence", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("namespaces/lab/storage/claims/records", {
      claim: {
        name: "records",
        namespace: "lab",
        uid: "records-id",
        phase: "Bound",
        requested: "2Gi",
        capacity: "2Gi",
        accessModes: ["ReadWriteOnce"],
        volumeMode: "Filesystem",
        managed: true,
      },
      bindingState: "bound",
      classState: "missing",
      eventsState: "available",
      observations: [],
      conditions: [],
      consumers: { state: "partial", items: [] },
      attachments: {
        state: "available",
        items: [
          {
            name: "attach-1",
            node: "worker-1",
            attacher: "driver-a",
            attached: true,
            deleting: true,
          },
        ],
      },
    });
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto(base + "/#/storage?namespace=lab&scope=lab&claim=records");
    await page.getByText(/Consumers · Showing a partial inventory/).waitFor();
    await page.getByText("No consumers in the results read so far.").waitFor();
    for (const value of ["attach-1", "worker-1", "driver-a", "Removing"])
      await page.getByText(value, { exact: true }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Delete claim" }).count(),
      0,
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("storage follows a claim through reviewed capture and restore at phone width", async (t) => {
    const { page, reply } = await storageFixture(t);
    const driver = "driver.longhorn.io",
      ns = "lab",
      root = "namespaces/lab/storage/";
    const claim = {
      name: "data",
      namespace: ns,
      uid: "claim-id",
      phase: "Bound",
      storageClass: "ssd",
      requested: "2Gi",
      capacity: "2Gi",
      accessModes: ["ReadWriteOnce"],
      volumeMode: "Filesystem",
      managed: true,
    };
    const sc = {
      name: "ssd",
      uid: "class-id",
      provisioner: driver,
      allowExpansion: true,
      reclaimPolicy: "Delete",
    };
    const list = (items) => ({ state: "available", items });
    const snap = {
      namespace: ns,
      name: "safe",
      uid: "snapshot-id",
      sourceClaim: "data",
      snapshotClass: "local",
      status: "ready",
      restoreSize: "2Gi",
      driver,
      kind: "snapshot",
      retentionPolicy: "Delete",
      volumeMode: "Filesystem",
      binding: "verified",
      managed: true,
      restorable: true,
      deletable: true,
    };
    await reply("storage/claims?*", list([claim]));
    await reply("storage/classes*", list([sc]));
    await reply("storage/snapshots?*", list([]));
    await reply(
      "storage/snapshot-classes*",
      list([
        { name: "local", driver, kind: "snapshot", retentionPolicy: "Delete" },
      ]),
    );
    for (const name of ["data", "copy"])
      await reply(root + "claims/" + name, {
        claim: { ...claim, name },
        bindingState: "bound",
        volume: { name: "pv", driver, reclaimPolicy: "Delete" },
        storageClass: sc,
        classState: "available",
        eventsState: "available",
        observations: [],
        conditions: [],
        consumers: list([]),
        attachments: list([]),
      });
    await reply(root + "snapshots/safe", snap);
    const requests = [];
    await page.route("**/api/v1/" + root + "snapshots", (r) => {
      const body = r.request().postDataJSON();
      requests.push(body);
      return r.fulfill({
        json: {
          ...snap,
          ...body,
          name: body.destinationClaim || body.name,
          state: body.confirm ? "accepted" : "review",
          token: "review-token",
          expires: 2000000000,
        },
      });
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/storage?namespace=lab&scope=lab&claim=data");
    await page.getByRole("link", { name: "Create snapshot", exact: true }).waitFor();
    assert.equal(await page.locator("main h1").innerText(), "data");
    assert.equal(await page.locator(".storage-detail .resource-grid").count(), 0);
    await page.getByText("No consumers or active references found.").waitFor();
    const button = (name) => page.getByRole("button", { name, exact: true });
    await page
      .getByRole("link", { name: "Create snapshot", exact: true })
      .click();
    await page.getByLabel("Snapshot name").fill("safe");
    await page.getByLabel(/^Snapshot class/).selectOption("local");
    await button("Review snapshot").click();
    await page.getByLabel("Confirm name").fill("wrong");
    assert.ok(await button("Create snapshot").isDisabled());
    await page.getByLabel("Confirm name").fill("safe");
    await button("Create snapshot").click();
    const back = await page
      .getByRole("link", { name: "Back to Volume snapshots" })
      .getAttribute("href");
    assert.equal(new URLSearchParams(back.split("?")[1]).get("claim"), "data");
    await button("Restore to new claim").click();
    await page.getByLabel("New claim name").fill("copy");
    await page.getByLabel(/^Storage class/).fill("ssd");
    await page.getByLabel(/^Requested storage/).fill("2Gi");
    await button("Review restore").click();
    await page.getByLabel("Confirm name").fill("copy");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Restore to new claim" })
      .click();
    await page.getByRole("link", { name: "View restored claim copy" }).click();
    await page.getByRole("heading", { name: "copy", exact: true }).waitFor();
    assert.match(page.url(), /namespace=lab/);
    assert.deepEqual(
      requests.map((v) => [v.operation, v.confirm?.name, v.confirm?.token]),
      [
        ["snapshot", undefined, undefined],
        ["snapshot", "safe", "review-token"],
        ["restore", undefined, undefined],
        ["restore", "copy", "review-token"],
      ],
    );
    assert.equal(requests[0].sourceClaimUid, claim.uid);
    assert.equal(requests[2].snapshotUid, snap.uid);
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("storage keeps class writes separate from namespace administration", async (t) => {
    const { page, reply } = await storageFixture(t, "administrator", false);
    await reply("storage/classes*", {
      state: "available",
      items: [
        {
          name: "ssd",
          uid: "class-id",
          provisioner: "driver.longhorn.io",
          reclaimPolicy: "Delete",
          bindingMode: "Immediate",
        },
      ],
    });
    await reply("storage/claims?*", { state: "available", items: [] });
    await page.goto(base + "/#/storage?namespace=lab&view=classes");
    await page.getByRole("link", { name: "ssd", exact: true }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: /New StorageClass/i }).count(),
      0,
    );
    await page.getByRole("link", { name: "Claims", exact: true }).click();
    await page.getByRole("button", { name: "New claim" }).waitFor();
  });
}
