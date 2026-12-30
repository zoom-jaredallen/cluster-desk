import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
function longhornWorkspaceTests(storageFixture, url) {
  test("Longhorn workspace connects health, replica evidence, recovery and reviewed changes", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("session", {
      mode: "managed",
      authenticated: true,
      role: "administrator",
      writable: true,
      allNamespaceAdmin: true,
      storageClusterAdmin: true,
      writeNamespaces: ["lab"],
    });
    const created = "2026-11-01T01:00:00Z";
    const record = (name, fields) => ({
      name,
      uid: name + "-id",
      revision: "42",
      created,
      fields,
      managed: false,
    });
    const names = [
      "orders-db",
      "grafana",
      "catalog-data",
      "metrics-store",
      "registry",
      "git-data",
      "reports-db",
    ];
    const nodes = ["edge-01", "edge-02", "edge-03", "edge-04"];
    const items = names.map((name, i) => ({
      name,
      uid: name + "-id",
      namespace: i ? "platform" : "commerce",
      claim: name,
      attachment: "attached",
      health: i ? "healthy" : "degraded",
      node: nodes[i % 4],
      desiredReplicas: 3,
      provisionedBytes: 80 * 2 ** 30,
    }));
    const disks = nodes.map((node, i) => ({
      node,
      name: "fast",
      capacityBytes: 960 * 2 ** 30,
      availableBytes: [540, 600, 101, 679][i] * 2 ** 30,
    }));
    await reply("storage/longhorn", {
      state: "available",
      items,
      capacity: {
        state: "available",
        disks,
        scheduledBytes: 2400 * 2 ** 30,
        reservedBytes: 128 * 2 ** 30,
      },
    });
    const data = {
      settings: [
        record("default-data-locality", {
          value: "disabled",
          readOnly: "false",
          options: "disabled, best-effort",
          fluxRelease: "longhorn",
          fluxManifest: "helmrelease.yaml",
        }),
        record("storage-minimal-available-percentage", {
          value: "25",
        }),
        record("storage-over-provisioning-percentage", {
          value: "100",
          readOnly: "true",
        }),
      ],
      volumes: items.map((v) =>
        record(v.name, {
          state: "attached",
          claim: v.name,
          backupTargetName: "lab-store",
          namespace: v.namespace,
          size: String(v.provisionedBytes),
          robustness: v.health,
          numberOfReplicas: "3",
        }),
      ),
      replicas: items.flatMap((v, i) =>
        [0, 1, 2].map((j) =>
          record(v.name + "-r" + j, {
            ownerUID: v.uid,
            ownerName: v.name,
            volumeName: v.name,
            nodeID: nodes[(i + j) % 4],
            healthyAt: created,
            failedAt: !i && j === 2 ? "2026-12-17T23:42:00Z" : "",
            currentState: !i && j === 2 ? "stopped" : "running",
            diskID: "ssd",
            instanceManagerName: "manager-" + j,
          }),
        ),
      ),
      nodes: nodes.map((n) =>
        record(n, {
          "condition.Ready": "True",
          "condition.Schedulable": "True",
          allowScheduling: "true",
          disks: JSON.stringify({
            fast: {
              diskType: "filesystem",
              allowScheduling: "true",
              storageReserved: String(32 * 2 ** 30),
            },
          }),
          diskStatus: JSON.stringify({
            fast: {
              diskUUID: "ssd",
              Schedulable: "True",
              storageScheduled: String(600 * 2 ** 30),
              storageMaximum: String(960 * 2 ** 30),
              storageAvailable: String(101 * 2 ** 30),
              Ready: "True",
            },
          }),
        }),
      ),
      events: ["ReplicaFailed", "SnapshotCreated", "BackupCompleted"].map(
        (reason, i) =>
          record("event-" + i, {
            reason,
            source: ["edge-03", "snapshot-controller", "lab-store"][i],
            subjectUID: items[0].uid,
            subject: items[0].name,
            kind: "Volume",
            lastSeen: "2026-12-17T" + ["23:42", "22:00", "18:00"][i] + ":00Z",
          }),
      ),
      backups: items.flatMap((v) =>
        ["02", "10", "18"].map((h) =>
          record("bk-" + v.name + h, {
            volumeName: v.name,
            volumeCreated: "2026-12-17T02:00:00Z",
            sourceVolumeUID: v.uid,
            state: "Completed",
            backupTargetName: "lab-store",
            backupCreatedAt: "2026-12-17T" + h + ":00:00Z",
          }),
        ),
      ),
      snapshots: items.flatMap((v) =>
        ["06", "14", "22"].map((h) =>
          record("snap-" + v.name + h, {
            volume: v.name,
            ownerUID: v.uid,
            readyToUse: "true",
            creationTime: "2026-12-17T" + h + ":00:00Z",
          }),
        ),
      ),
    };
    for (const [name, time] of [
      ["earlier", "21:54"],
      ["same-second", "21:54"],
    ]) {
      data.snapshots.push(
        record(name, {
          volume: items[0].name,
          ownerUID: items[0].uid,
          readyToUse: "true",
          creationTime: "2026-12-17T" + time + ":00Z",
        }),
      );
    }
    for (let i = 0; i < 6; i++) {
      data.snapshots.push(
        record("burst-" + i, {
          volume: items[1].name,
          ownerUID: items[1].uid,
          readyToUse: "true",
          creationTime: "2026-12-17T13:00:00Z",
        }),
      );
    }
    data.backups.push(
      record("retired", {
        volumeName: "orders-db",
        volumeCreated: created,
        backupTargetName: "lab-store",
        sourceVolumeUID: "previous-uid",
        backupCreatedAt: "2026-12-17T11:00:00Z",
        state: "Completed",
      }),
    );
    let complete = false;
    const recordTask = () => ({
      name: "orders-db",
      uid: "task-1",
      revision: "2",
      created: "2026-12-17T23:44:00Z",
      managed: false,
      fields: {
        title: "Expand volume",
        state: complete ? "Observed" : "Pending",
        reason: complete ? "Expanded." : "Waiting for the requested size.",
        collection: "volumes",
      },
    });
    let taskReads = 0;
    let volumeOutage = false;
    const posts = [];
    await page.route("**/api/v1/storage/longhorn-ops/*", (r) => {
      const key = new URL(r.request().url()).pathname.split("/").pop();
      if (key === "volumes" && volumeOutage)
        return r.fulfill({ status: 503, json: { message: "Unavailable" } });
      if (key === "tasks" && r.request().method() === "GET") taskReads++;
      if (r.request().method() === "POST") {
        const body = r.request().postDataJSON();
        if (body.values?.size === "40Gi")
          return r.fulfill({
            status: 409,
            json: { message: "Review the change again." },
          });
        posts.push(body);
        return r.fulfill({
          json: {
            name: body.name,
            state: body.confirm ? "accepted" : "review",
            token: "abc",
            taskId: body.confirm && key !== "backups" ? "task-1" : undefined,
            expires: 2000000000,
            namespace: "longhorn-system",
            impact:
              key === "backups"
                ? body.confirm
                  ? [
                      "Private location",
                      "s3://test.example/store?backup=bk-orders-db18&volume=orders-db",
                    ]
                  : ["Private location"]
                : key === "settings"
                  ? [
                      "Cluster-wide change.",
                      "Commit to org/lab · main · infra/helmrelease.yaml at abc. Flux lab/storage will reconcile this change.",
                    ]
                  : ["Growth is irreversible."],
          },
        });
      }
      return r.fulfill({
        json: {
          state: "available",
          observed: "2026-12-17T23:44:00Z",
          items:
            key === "tasks" && posts.length >= 2
              ? [recordTask()]
              : (data[key] ?? []),
          commands:
            key === "backups"
              ? [
                  {
                    action: "revealBackupURL",
                    title: "Reveal backup URL",
                    fields: [],
                    destructive: true,
                    create: false,
                    impact: "Displays a private location.",
                  },
                ]
              : key === "settings"
                ? [
                    {
                      action: "setting",
                      title: "Edit setting",
                      fields: ["value:text"],
                      destructive: true,
                      create: false,
                      impact: "Changes a cluster-wide setting.",
                    },
                  ]
                : key === "volumes"
                  ? [
                      {
                        action: "create",
                        title: "Create volume",
                        create: true,
                        destructive: false,
                        fields: [
                          "numberOfReplicas:positive",
                          "dataEngine:v1|v2",
                        ],
                        impact: "Create.",
                      },
                      {
                        action: "expand",
                        title: "Expand volume",
                        create: false,
                        destructive: false,
                        fields: ["size:quantity"],
                        impact: "Growth is irreversible.",
                      },
                    ]
                  : [],
        },
      });
    });
    const shot = async (name) => {
      if (process.env.LONGHORN_SCREENSHOTS)
        await page.screenshot({
          path: process.env.LONGHORN_SCREENSHOTS + "/" + name + ".png",
        });
      assert.equal(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        true,
      );
    };
    const nav = (s) =>
      page
        .getByRole("navigation", { name: "Longhorn", exact: true })
        .getByRole("link", { name: s, exact: true })
        .click();
    await page.setViewportSize({ width: 1440, height: 900 });
    const reads = [];
    page.on("request", request => {
      const path = new URL(request.url()).pathname;
      if (request.method() === "GET" && path.startsWith("/api/v1/storage/longhorn"))
        reads.push(path.slice("/api/v1/storage/".length));
    });
    await page.goto(url() + "/#/longhorn");
    await page.getByText("Replica Failed", { exact: true }).waitFor();
    await page.getByText("Allocation by engine").waitFor();
    assert.deepEqual(
      reads.slice().sort(),
      ["events", "nodes", "replicas", "tasks", "volumes"].map(k => "longhorn-ops/" + k),
    );
    await shot("dashboard");
    await page.getByText("Allocation by engine").click();
    await page.getByText("V1 · Filesystem").waitFor({ timeout: 5000 });
    await page.getByText("Allocation by engine").click();
    const refreshDashboard = () => page.getByRole("button", {name: "Refresh Longhorn"}).click();
    // An impossible disk reading invalidates both physical and scheduling totals.
    const originalStatus = data.nodes[0].fields.diskStatus;
    const invalid = JSON.parse(originalStatus);
    invalid.fast.storageAvailable = String(961 * 2 ** 30);
    data.nodes[0].fields.diskStatus = JSON.stringify(invalid);
    await refreshDashboard();
    await page.getByText("Complete disk capacity unavailable.").waitFor({timeout: 3000});
    assert.equal(await page.getByText("Allocation by engine").count(), 0);
    data.nodes[0].fields.diskStatus = originalStatus;
    // A failed volume collection must leave independent capacity visible.
    volumeOutage = true;
    await refreshDashboard();
    await page.getByText("Inventory incomplete", {exact: true}).waitFor({timeout: 5000});
    await page.getByText("Allocation by engine").waitFor({timeout: 5000});
    volumeOutage = false;
    await refreshDashboard();
    await page.getByRole("link", { name: "View replica placement" }).click();
    await page.getByText("Other copies").waitFor();
    await shot("matrix");
    await page.getByRole("link", { name: "Inspect edge-03" }).click();
    await page.getByText("Replicas on this node").waitFor();
    await nav("Backup & Restore");
    await page.getByText("Choose a recovery point").waitFor();
    await page.getByText(/source unverified/).first().waitFor();
    const current = page
      .locator(".lh-track")
      .filter({ hasText: "orders-db" })
      .first();
    assert.equal(
      await current.getByRole("button", { name: /^Backup bk-orders-db/ }).count(),
      3,
    );
    assert.equal(
      await current.getByRole("button", { name: /^Backup retired/ }).count(),
      0,
    );
    const previous = page.locator(".lh-track").filter({ hasText: /source unverified/ });
    await previous.getByRole("button", { name: /^Backup retired/ }).click();
    await page.getByText(/original volume could not be verified/).waitFor();
    assert.equal(await page.getByText("Inspect volume →").count(), 0);
    await current.getByRole("button", { name: /^orders-db/ }).click();
    await shot("timeline");
    const dense = page
      .locator('.lh-list[data-dense="true"]')
      .filter({ hasText: "burst-5" });
    await dense
      .getByRole("button", { name: /burst-5/ })
      .click({ timeout: 3000 });
    await page
      .locator(".lh-board aside")
      .getByText("burst-5", { exact: true })
      .waitFor({ timeout: 2000 });
    const nearby = ["snap-orders-db22", "earlier", "same-second"];
    for (const width of [1440, 1100]) {
      await page.setViewportSize({ width, height: 900 });
      const track = page
        .locator(".lh-track")
        .filter({ hasText: "orders-db" })
        .first();
      const buttons = track.locator(".lh-line button");
      await buttons.first().waitFor({ timeout: 4000 });
      const boxes = await buttons.evaluateAll((items) =>
        items.map((b) => b.getBoundingClientRect().toJSON()),
      );
      for (const [i, a] of boxes.entries())
        for (const b of boxes.slice(i + 1))
          assert.ok(
            a.right <= b.left ||
              b.right <= a.left ||
              a.bottom <= b.top ||
              b.bottom <= a.top,
            "overlapping recovery points",
          );
      for (const name of nearby) {
        const point = track.getByRole("button", {
          name: new RegExp("^Snapshot " + name + " "),
        });
        await point.click({ timeout: 2000 });
        assert.equal(await point.getAttribute("aria-pressed"), "true");
        await page
          .locator(".lh-board aside")
          .getByText(name, { exact: true })
          .waitFor({ timeout: 2000 });
      }
      await track
        .getByRole("button", { name: /^Snapshot earlier / })
        .press("Enter");
      await page
        .locator(".lh-board aside")
        .getByText("earlier", { exact: true })
        .waitFor({ timeout: 2000 });
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.getByRole("button", { name: /Backup bk-orders-db18/ }).click();
    await page.getByText("Remote backup", { exact: true }).waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.waitForFunction(() => {
      const tab = document.querySelector(".lh-nav [aria-current]");
      return tab && tab.getBoundingClientRect().right <= innerWidth;
    });
    await shot("timeline-phone");
    await page
      .locator(".lh-track")
      .getByRole("button", { name: /same-second/ })
      .click({ timeout: 3000 });
    await page
      .locator(".lh-board aside")
      .getByText("same-second", { exact: true })
      .waitFor({ timeout: 2000 });
    await nav("Nodes");
    await page
      .getByRole("button", { name: /orders-db edge-03 Failed/ })
      .waitFor();
    await shot("placement-phone");
    await page
      .getByRole("button", { name: /orders-db edge-03 Failed/ })
      .click();
    await page.getByText("Other copies").waitFor();
    await shot("matrix-phone");
    await nav("Dashboard");
    await page.getByText("Replica Failed", { exact: true }).waitFor();
    await shot("dashboard-phone");
    await page.setViewportSize({ width: 1440, height: 900 });
    for (const tab of ["Recurring Jobs", "Events", "Advanced", "Settings"]) {
      await nav(tab);
      await page.locator(".lh-catalog").waitFor();
    }
    await page
      .getByText(/1 setting is missing its manager definition/)
      .waitFor({ timeout: 2500 });
    data.settings.push(
      record("default-replica-count", {
        applied: "true",
        value: JSON.stringify({ v1: "1", v2: "2" }),
      }),
    );
    await nav("Volumes");
    await page
      .getByRole("button", { name: "Create volume" })
      .click({ timeout: 3000 });
    const replicas = page.getByRole("dialog").getByLabel("Number Of Replicas");
    const engine = page.getByRole("dialog").getByLabel("Data Engine");
    await page.waitForFunction(
      () => document.querySelector("dialog input[type=number]")?.value === "1",
      null,
      { timeout: 3000 },
    );
    await engine.selectOption("v2");
    assert.equal(await replicas.inputValue(), "2");
    await replicas.fill("4");
    await engine.selectOption("v1");
    assert.equal(await replicas.inputValue(), "4");
    await page.keyboard.press("Escape");
    await page.getByLabel("Select orders-db", { exact: true }).check();
    await shot("volumes");
    await page.getByRole("button", { name: "Saved views" }).click();
    await page.getByLabel("View name").fill("Placement review");
    await page.getByRole("button", { name: "Save view", exact: true }).click();
    await page.getByRole("link", { name: "Placement review" }).waitFor();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Close" })
      .click();
    await page.getByRole("button", { name: "Expand volume" }).click();
    await page.getByRole("dialog").getByLabel("Size").fill("40Gi");
    await page.getByRole("button", { name: "Review change" }).click();
    await page.getByText(/Review the change again/).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Confirm 0 requests" }).count(),
      0,
    );
    await page.getByRole("button", { name: "Refresh inventory" }).click();
    await page.getByRole("button", { name: "Expand volume" }).click();
    await page.getByRole("dialog").getByLabel("Size").fill("100Gi");
    await page.getByRole("button", { name: "Review change" }).click();
    const confirm = page.getByRole("button", { name: "Confirm 1 request" });
    await confirm.waitFor();
    await page
      .getByText("80 GiB → 100 GiB", { exact: true })
      .waitFor({ timeout: 2000 });
    assert.equal(posts.length, 1);
    assert.equal(posts[0].uid, items[0].uid);
    const earlierReads = taskReads;
    await confirm.click();
    await page.getByText(/· accepted/).waitFor();
    await page
      .getByRole("dialog")
      .getByText(/Waiting for the requested size/)
      .waitFor();
    assert.equal(posts.length, 2);
    assert.equal(posts[1].confirm.token, "abc");
    assert.equal(taskReads - earlierReads, 1, "dialog and tray share the task read");
    await page.keyboard.press("Escape");
    await page
      .getByRole("button", { name: /Recent tasks/ })
      .click({ timeout: 4000 });
    await page
      .locator(".vm-tray")
      .getByText(/Waiting for the requested size/)
      .waitFor({ timeout: 4000 });
    await page
      .locator(".vm-tray")
      .getByRole("link", { name: "Longhorn tasks" })
      .click();
    await page
      .locator(".lh-catalog tbody")
      .getByText("Pending", { exact: true })
      .first()
      .waitFor({ timeout: 5000 });
    await page.reload();
    await page
      .locator(".lh-catalog tbody")
      .getByText("Pending", { exact: true })
      .first()
      .waitFor({ timeout: 5000 });
    assert.equal(posts.length, 2);
    await shot("task-history");
    await nav("Volumes");
    await page.getByText("80 GiB", { exact: true }).first().waitFor();
    data.volumes[0].fields.size = String(100 * 2 ** 30);
    complete = true;
    await page
      .getByText("100 GiB", { exact: true })
      .first()
      .waitFor({ timeout: 12000 });
    await nav("Settings");
    await page
      .getByRole("button", { name: "default-data-locality", exact: true })
      .click({ timeout: 5000 });
    await page
      .getByRole("button", { name: "Edit setting", exact: true })
      .click();
    const dialog = page.getByRole("dialog");
    assert.equal(
      await dialog.getByLabel("Flux manifest for longhorn").inputValue(),
      "helmrelease.yaml",
    );
    await dialog
      .getByLabel(/^Value/)
      .selectOption("best-effort", { timeout: 5000 });
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByText(/Commit to org\/lab/).waitFor({ timeout: 5000 });
    assert.equal(posts[2].manifest, "helmrelease.yaml");
    assert.equal(posts[2].confirm, undefined);
    await shot("flux-review");
    page.once("dialog", async (prompt) => {
      assert.match(prompt.message(), /Discard unsaved setting changes/);
      await prompt.accept();
    });
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await nav("Backup & Restore");
    await page.getByRole("button", { name: /Backup bk-orders-db18/ }).click();
    await page
      .getByRole("button", { name: "Reveal backup URL" })
      .click({ timeout: 3000 });
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByText(/ready for confirmation/).waitFor({ timeout: 3000 });
    assert.equal(await dialog.getByLabel("Backup URL").count(), 0);
    await dialog.getByRole("textbox").fill("bk-orders-db18");
    await dialog
      .getByRole("button", { name: "Confirm 1 request" })
      .click({ timeout: 3000 });
    assert.match(
      await dialog.getByLabel("Backup URL").inputValue({ timeout: 3000 }),
      /^s3:\/\/test\.example/,
    );
    await dialog
      .getByRole("button", { name: "Close", exact: true })
      .last()
      .click();
    assert.equal(await page.getByLabel("Backup URL").count(), 0);
  });
  test("Longhorn health rechecks volumes on return and dates events separately", async (t) => {
    const { page } = await storageFixture(t);
    const reads = [];
    let health = "healthy";
    let eventTime = "2026-12-18T05:10:00Z";
    await page.route("**/api/v1/storage/longhorn-ops/*", (route) => {
      const request = route.request();
      assert.equal(request.method(), "GET");
      const key = new URL(request.url()).pathname.split("/").pop();
      reads.push(key);
      if (key === "volumes" && health === "disconnected")
        return route.abort();
      if (key === "volumes" && health === "unavailable")
        return route.fulfill({ status: 503, json: { message: "Unavailable" } });
      return route.fulfill({
        json: {
          state: "available",
          observed: key === "events" ? eventTime : "2026-12-18T05:06:58Z",
          items: key === "volumes" ? [{
            name: "database", uid: "db", revision: "1",
            fields: { state: "attached", robustness: health, namespace: "lab" },
          }] : [],
          commands: [],
        },
      });
    });
    const nav = page.getByRole("navigation", { name: "Longhorn", exact: true });
    const refresh = nav.getByRole("button", { name: "Refresh Longhorn" });
    const healthy = page.getByRole("heading", { name: "No degraded or faulted volumes reported" });
    const returnToDashboard = async (next) => {
      await nav.getByRole("link", { name: "Backup & Restore" }).click();
      await page.getByRole("link", { name: "Recovery points", exact: true }).waitFor();
      health = next;
      reads.length = 0;
      await nav.getByRole("link", { name: "Dashboard" }).click();
      await page.getByText(/Events checked /).waitFor({ timeout: 5000 });
      assert.equal(reads.filter(key => key === "volumes").length, 1);
    };

    await page.goto(url() + "/#/longhorn");
    await healthy.waitFor({ timeout: 5000 });
    await page.getByText(/Events checked 2026-12-18 05:10:00 UTC/).waitFor({ timeout: 5000 });
    await returnToDashboard("unavailable");
    await page.getByRole("heading", { name: "Inventory incomplete" }).waitFor({ timeout: 5000 });
    assert.equal(await healthy.count(), 0);
    assert.equal(await refresh.getAttribute("title"), "Refresh");
    await returnToDashboard("healthy");
    await healthy.waitFor({ timeout: 5000 });

    eventTime = "2026-12-18T05:11:00Z";
    reads.length = 0;
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await page.getByText(/Events checked 2026-12-18 05:11:00 UTC/).waitFor({ timeout: 5000 });
    assert.deepEqual(reads, ["events"]);
    assert.equal(await refresh.getAttribute("title"), "Last read 2026-12-18 05:06:58 UTC");
    assert.equal(await page.getByText(/Volume health checked 2026-12-18 05:06:58 UTC/).count(), 1);

    await returnToDashboard("faulted");
    await page.getByRole("heading", { name: "database is faulted" }).waitFor({ timeout: 5000 });
    assert.equal(await healthy.count(), 0);

    health = "healthy";
    reads.length = 0;
    await nav.getByRole("link", { name: "Nodes", exact: true }).click();
    await page.getByLabel("Volume health").selectOption("healthy");
    await page.getByRole("link", { name: "database", exact: true }).waitFor({ timeout: 5000 });
    assert.equal(reads.filter(key => key === "volumes").length, 1);

    await returnToDashboard("disconnected");
    await page.getByRole("heading", { name: "Inventory incomplete" }).waitFor({ timeout: 5000 });
    assert.equal(await refresh.getAttribute("title"), "Refresh");
  });
  for (const [scenario, responses] of [
    ["recover from one gateway error", [502, 200]],
    ["stop after a second gateway error", [502, 502]],
    ["do not retry denied access", [403]],
  ]) {
    test("Longhorn backups " + scenario, async (t) => {
      const { page, reply } = await storageFixture(t);
      await reply("storage/longhorn", { state: "available", items: [] });
      let reads = 0;
      await page.route("**/api/v1/storage/longhorn-ops/*", (route) => {
        const request = route.request();
        assert.equal(request.method(), "GET");
        const backups = request.url().endsWith("/backups");
        const status = backups ? responses[reads++] : 200;
        if (status !== 200)
          return route.fulfill({ status, body: "Unavailable" });
        return route.fulfill({
          json: {
            state: "available",
            observed: "2026-12-18T05:06:58Z",
            commands: [],
            items: backups
              ? [{
                  name: "backup-test",
                  uid: "b",
                  revision: "1",
                  fields: { state: "Completed", volumeName: "test" },
                }]
              : [],
          },
        });
      });
      await page.goto(url() + "/#/longhorn?section=recovery&view=backups");
      const last = responses.at(-1);
      const result = last === 200
        ? page.getByRole("button", { name: "backup-test", exact: true })
        : page.getByRole("alert").filter({ hasText: "Backups · " + last });
      await result.waitFor({ timeout: 5000 });
      assert.equal(reads, responses.length);
    });
  }

  const button = (scope, name) => scope.getByRole("button", { name, exact: true });
  async function openChange(t, action) {
    const { page, reply } = await storageFixture(t);
    const create = action === "create";
    const purge = action === "snapshotPurge";
    const section = create ? "systembackups" : "volumes";
    const title = create ? "Create system backup" : purge ? "Purge removed snapshots" : "Expand volume";
    const fields = create ? ["volumeBackupPolicy:if-not-present|always|disabled"] : purge ? [] : ["size:quantity"];
    const command = { action, title, create, destructive: purge, fields, impact: "Fixture change" };
    const items = ["orders-db", "reports-db"].map(name => ({
      name, uid: name + "-id", revision: "42", created: "2026-11-01T01:00:00Z", managed: false,
      fields: { state: "attached", claim: name, namespace: "lab", size: String(80 * 2 ** 30),
        robustness: "healthy", numberOfReplicas: "3" },
    }));
    const state = { posts: [] };
    await reply("storage/longhorn?*", { state: "available", items: [] });
    await page.route("**/api/v1/storage/longhorn-ops/**", async route => {
      const request = route.request();
      const active = new URL(request.url()).pathname.endsWith("/" + section);
      if (request.method() === "GET") return route.fulfill({ json: {
        state: "available", observed: new Date().toISOString(),
        items: active && !create ? items : [], commands: active ? [command] : [],
      } });
      assert.ok(active);
      const body = request.postDataJSON();
      state.posts.push(body);
      if (state.gate) await state.gate.promise;
      if (state.reject?.(body)) return route.fulfill({ status: 409, json: { error: { message: "Review rejected." } } });
      return route.fulfill({ status: body.confirm ? 202 : 200, json: {
        name: body.name, namespace: "longhorn-system", impact: [command.impact],
        ...(body.confirm ? { state: "accepted", taskId: "task-" + body.name } : {
          state: "review", token: "review-token", expires: Math.floor(Date.now() / 1000) + 300,
        }),
      } });
    });
    await page.goto(url() + "/#/longhorn?section=" + (create ? "recovery&view=" : "") + section);
    if (!create) await page.getByLabel("Select orders-db", { exact: true }).check();
    if (purge) await page.getByLabel("Select reports-db", { exact: true }).check();
    await button(page, title).click();
    const dialog = page.getByRole("dialog");
    if (create) {
      await dialog.getByLabel("Resource name").fill("orders-safety");
      await dialog.locator("select").selectOption("always");
    } else if (!purge) await dialog.getByLabel("Size").fill("100Gi");
    return { state, page, dialog };
  }

  for (const action of ["create", "expand"]) {
    test("CD-BUG-0081 Longhorn " + action + " cannot change while its review is pending", async t => {
      const { state, page, dialog } = await openChange(t, action);
      const field = dialog.getByLabel(action === "create" ? "Resource name" : "Size");
      const expected = await field.inputValue();
      state.gate = Promise.withResolvers();
      try {
        await Promise.all([page.waitForRequest("**/longhorn-ops/*"), button(dialog, "Review change").click()]);
        assert.equal(await field.isEditable(), false);
      } finally {
        state.gate.resolve();
      }
      await button(dialog, "Confirm 1 request").click();
      await button(dialog, "Close").waitFor();
      const [, submitted] = state.posts;
      assert.equal(action === "create" ? submitted.name : submitted.values.size, expected);
    });
  }

  test("CD-BUG-0082 Longhorn purges confirm exactly the eligible volumes on retry", async t => {
    const { state, dialog } = await openChange(t, "snapshotPurge");
    state.reject = body => body.name === "reports-db";
    const review = button(dialog, "Review change");
    const confirm = button(dialog, "Confirm 1 request");
    await review.click();
    await confirm.waitFor();
    assert.equal(await dialog.locator("label b").innerText(), "orders-db");
    await dialog.getByLabel(/Type orders-db to confirm/).fill("orders-db");
    await confirm.click();
    await button(dialog, "Review excluded rows").click();
    state.reject = undefined;
    await review.click();
    await confirm.waitFor();
    assert.equal(await dialog.locator("label b").innerText(), "reports-db");
    assert.equal(await dialog.locator("header p").innerText(), "reports-db");
    const input = dialog.getByLabel("Type reports-db to confirm");
    await input.fill("2");
    assert.ok(await confirm.isDisabled());
    await input.fill("reports-db");
    await confirm.click();
    await button(dialog, "Close").waitFor();
    assert.deepEqual(state.posts.filter(x => x.confirm).map(x => x.name), ["orders-db", "reports-db"]);
  });

  test("CD-BUG-0083 Longhorn expired reviews preserve the draft and require a fresh check", async t => {
    const { state, page, dialog } = await openChange(t, "expand");
    await page.clock.install({ time: new Date() });
    await button(dialog, "Review change").click();
    const confirm = button(dialog, "Confirm 1 request");
    await confirm.waitFor();
    await page.clock.fastForward(310_000);
    assert.ok(await confirm.isDisabled());
    await dialog.getByText(/review expired/i).waitFor();
    await button(dialog, "Edit").click();
    assert.equal(await dialog.getByLabel("Size").inputValue(), "100Gi");
    assert.equal(state.posts.length, 1);
  });

  test("CD-BUG-0083 Longhorn skips a row that expires while the previous confirmation is pending", async t => {
    const { state, page, dialog } = await openChange(t, "snapshotPurge");
    await page.clock.install({ time: new Date() });
    await button(dialog, "Review change").click();
    await dialog.getByLabel("Type 2 to confirm").fill("2");
    state.gate = Promise.withResolvers();
    try {
      await Promise.all([page.waitForRequest("**/longhorn-ops/volumes"), button(dialog, "Confirm 2 requests").click()]);
      await page.clock.fastForward(310_000);
    } finally {
      state.gate.resolve();
    }
    await button(dialog, "Review excluded rows").waitFor();
    assert.deepEqual(state.posts.filter(x => x.confirm).map(x => x.name), ["orders-db"]);
    await dialog.getByText(/Review expired before submission/).waitFor();
  });

  test("CD-BUG-0083 Longhorn rejection reports no task and permits re-review", async t => {
    const { state, dialog } = await openChange(t, "expand");
    state.reject = body => !!body.confirm;
    await button(dialog, "Review change").click();
    await button(dialog, "Confirm 1 request").click();
    await dialog.getByText(/Review rejected/).waitFor();
    assert.doesNotMatch(await dialog.innerText(), /Follow progress/);
    await button(dialog, "Edit").click();
    await button(dialog, "Review change").click();
    await button(dialog, "Confirm 1 request").waitFor();
    assert.equal(state.posts.length, 3);
  });
}

export default function register() {
  longhornWorkspaceTests(storageFixture, () => base);
}
