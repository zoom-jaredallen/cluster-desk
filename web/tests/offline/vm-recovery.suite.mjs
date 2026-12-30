import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("VM networks preserve the default and update one secondary bridge at a time", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    const primary = {
      name: "main",
      network: "Pod network",
      binding: "masquerade",
      primary: true,
      removable: false,
      reason: "Default network",
    };
    const secondary = {
      name: "data",
      network: "lab/blue",
      binding: "bridge",
      primary: false,
      removable: true,
    };
    await page.route("**/vms/debian-test/networks", (route) => {
      const request = route.request();
      assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
      if (request.method() === "GET")
        return route.fulfill({
          json: {
            resourceVersion: String(42 + writes.length),
            interfaces: writes.length === 1 ? [primary, secondary] : [primary],
            attachments: [
              {
                name: "blue",
                uid: "nad",
                resourceVersion: "8",
                plugin: "bridge",
                ipam: "whereabouts",
              },
            ],
          },
        });
      assert.equal(request.method(), "PATCH");
      assert.equal(request.headers()["x-clusterdesk-request"], "1");
      writes.push(request.postDataJSON());
      return route.fulfill({ status: 204 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Network");
    const panel = page.locator(".vm-detail");
    await panel.getByRole("button", { name: "Refresh networks" }).waitFor();
    await panel.getByText("Default network").waitFor();
    assert.equal(
      await panel.getByRole("button", { name: /Remove interface/ }).count(),
      0,
    );
    await panel.getByLabel("Interface name").fill("data");
    await panel.getByLabel("Network attachment").selectOption("blue");
    await panel.getByText(/bridge · IP allocation via whereabouts/).waitFor();
    await panel.getByText("Adapter options").click();
    await panel.getByLabel("Adapter model").selectOption("virtio");
    await panel.getByLabel("MAC address (optional)").fill("02:00:00:00:00:33");
    await panel.getByRole("button", { name: "Add interface" }).click();
    const remove = panel.getByRole("button", { name: "Remove interface data" });
    await remove.waitFor();
    assert.deepEqual(writes, [
      {
        action: "add",
        name: "data",
        resourceVersion: "42",
        attachment: "blue",
        attachmentUID: "nad",
        attachmentVersion: "8",
        model: "virtio",
        macAddress: "02:00:00:00:00:33",
      },
    ]);
    page.once("dialog", (d) => d.dismiss());
    await remove.click();
    assert.equal(writes.length, 1);
    page.once("dialog", (d) => d.accept());
    await remove.click();
    await panel.getByText(/Removed data/).waitFor();
    assert.deepEqual(writes[1], {
      action: "remove",
      name: "data",
      resourceVersion: "43",
    });
    await remove.waitFor({ state: "detached" });
  });

  test("read-only VM networks remain visible without Multus discovery", async (t) => {
    const { page } = await fixture(t, { writable: false });
    await page.route("**/vms/pi-vm/networks", (route) =>
      route.fulfill({
        json: {
          resourceVersion: "1",
          interfaces: [
            {
              name: "main",
              network: "Pod network",
              binding: "masquerade",
              primary: true,
              removable: false,
              reason: "Default network",
            },
          ],
          attachments: [],
          discoveryWarning: "Cannot list attachments",
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Network");
    const panel = page.locator(".vm-detail");
    await panel.getByRole("button", { name: "Refresh networks" }).waitFor();
    await panel.getByText("Default network").waitFor();
    await panel.getByText("Cannot list attachments").waitFor();
    assert.equal(
      await panel.getByRole("button", { name: "Add interface" }).count(),
      0,
    );
  });

  test("VM recovery submits named copies and restores only a ready snapshot by UID", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    const operations = [
      {
        action: "snapshot",
        name: "before",
        uid: "saved-id",
        phase: "Ready",
        restorable: true,
        excludedVolumes: ["seed"],
      },
      {
        action: "snapshot",
        name: "later",
        uid: "pending-id",
        phase: "InProgress",
        restorable: false,
      },
    ];
    await page.route("**/lab/vms/debian-test/recovery", (route) => {
      const request = route.request();
      assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
      if (request.method() === "GET")
        return route.fulfill({ json: { operations } });
      assert.equal(request.headers()["x-clusterdesk-request"], "1");
      const change = request.postDataJSON();
      writes.push(change);
      if (change.name === "taken")
        return route.fulfill({ status: 409, json: { message: "Target exists" } });
      operations.unshift({
        action: change.action,
        name: change.name,
        uid: "op-" + change.name,
        phase: "Pending",
        restorable: false,
      });
      return route.fulfill({ status: 202 });
    });
    await page.route("**/lab/vms/debian-test/recovery/before/disks?*", (route) =>
      route.fulfill({
        json: {
          snapshot: "before",
          snapshotUID: "saved-id",
          observedAt: "2026-11-25T09:12:00Z",
          coverage: "partial",
          volumes: [{ name: "seed", state: "omitted" }],
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Recovery");
    await page.getByText("Snapshots and clones", { exact: true }).click();
    const panel = page.locator(".vm-recovery");
    await panel.getByText(/Excluded volumes.*seed/).waitFor();
    const restore = panel.getByRole("button", { name: /Restore to new VM/ });
    assert.equal(await restore.count(), 1);
    await restore.click();
    const consent = panel.getByLabel(/I reviewed the disk coverage/);
    await panel.getByLabel("New VM name").fill("taken");
    await consent.check();
    await panel.getByRole("button", { name: "Restore snapshot" }).click();
    await panel.getByText("Target exists").waitFor();
    await panel.getByLabel("New VM name").fill("from-before");
    await panel.getByRole("button", { name: "Restore snapshot" }).click();
    await panel.getByText(/Request accepted for from-before/).waitFor();
    await panel.getByRole("button", { name: "Clone VM" }).click();
    await panel.getByLabel("New VM name").fill("duplicate");
    assert.equal(
      await panel.getByRole("button", { name: "Create clone" }).isDisabled(),
      true,
    );
    await panel.getByLabel("Source snapshot").selectOption("saved-id");
    await consent.check();
    await panel.getByRole("button", { name: "Create clone" }).click();
    await panel.getByText(/Request accepted for duplicate/).waitFor();
    await panel.getByRole("button", { name: "Take snapshot" }).click();
    await panel.getByLabel("Snapshot name").fill("checkpoint");
    await panel.getByRole("button", { name: "Create snapshot" }).click();
    await panel.getByText(/Request accepted for checkpoint/).waitFor();
    assert.deepEqual(writes, [
      {
        action: "restore",
        name: "taken",
        snapshot: "before",
        snapshotUID: "saved-id",
      },
      {
        action: "restore",
        name: "from-before",
        snapshot: "before",
        snapshotUID: "saved-id",
      },
      {
        action: "clone",
        name: "duplicate",
        snapshot: "before",
        snapshotUID: "saved-id",
      },
      { action: "snapshot", name: "checkpoint" },
    ]);
  });

  test("read-only recovery shows partial access and controller failures without write actions", async (t) => {
    const { page } = await fixture(t, { writable: false });
    await page.route("**/lab/vms/debian-test/recovery", (r) =>
      r.fulfill({
        json: {
          cloneIssue: "Listing denied in this namespace.",
          operations: [
            {
              action: "snapshot",
              name: "attempt",
              uid: "failed",
              phase: "Failed",
              message: "No matching snapshot class",
              restorable: false,
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Recovery");
    await page.getByText("Snapshots and clones", { exact: true }).click();
    const panel = page.locator(".vm-recovery");
    await panel.getByText(/Listing denied/).waitFor();
    await panel.getByText("No matching snapshot class").waitFor();
    assert.equal(
      await panel
        .getByRole("button", { name: /Clone VM|Take snapshot|Restore to new VM/ })
        .count(),
      0,
    );
  });

  test("RC15 recovery traces partial disk evidence and resets copy acknowledgement on refresh", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 850 });
    const resource = "**/lab/vms/debian-test/recovery";
    const writes = [];
    let reads = 0,
      denied = false;
    await page.route(resource, (route) => {
      const request = route.request();
      if (request.method() === "GET")
        return route.fulfill({
          json: {
            operations: [
              {
                action: "snapshot",
                name: "disk-trace",
                uid: "trace-uid",
                phase: "Ready",
                restorable: true,
              },
            ],
          },
        });
      writes.push(request.postDataJSON());
      return route.fulfill({ status: 202 });
    });
    await page.route(resource + "/disk-trace/disks?*", (route) => {
      const request = route.request();
      assert.equal(request.method(), "GET");
      assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
      assert.equal(
        new URL(request.url()).searchParams.get("snapshotUID"),
        "trace-uid",
      );
      reads++;
      if (denied)
        return route.fulfill({
          status: 403,
          json: { message: "Private upstream diagnostic" },
        });
      return route.fulfill({
        json: {
          snapshot: "disk-trace",
          snapshotUID: "trace-uid",
          observedAt: "2026-11-25T09:12:00Z",
          coverage: "partial",
          content: "vmsnapshot-content-trace-uid",
          volumes: [
            {
              name: "root",
              state: "ready",
              sourceClaim: "debian-root-data-volume",
              csiSnapshot: "vmsnapshot-trace-uid-volume-root",
              csiContent: "snapcontent-root",
              driver: "driver.longhorn.io",
              restoreSize: "10Gi",
              restores: [
                {
                  name: "verify-copy",
                  target: "copy",
                  claim: "copy-root",
                  state: "complete",
                },
              ],
            },
            {
              name: "data",
              state: "omitted",
              message: "KubeVirt did not capture this volume.",
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Recovery");
    await page.getByText("Snapshots and clones", { exact: true }).click();
    const inspect = page.getByText("Inspect snapshot disks", { exact: true });
    await inspect.waitFor();
    assert.equal(reads, 0);
    await inspect.press("Enter");
    const table = page.getByRole("table", { name: "Snapshot volumes" });
    await table.getByText("Controller complete · copy / copy-root").waitFor();
    assert.equal(
      await table.getByText("Omitted from recovery", { exact: true }).count(),
      1,
    );
    assert.equal(
      await table.evaluate(
        (node) => node.scrollWidth <= node.parentElement.clientWidth + 1,
      ),
      true,
    );
    if (process.env.DESK_CAPTURE) {
      await table.scrollIntoViewIfNeeded();
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/recovery-disks-390.png",
      });
    }
    await inspect.press("Enter");
    await table.waitFor({ state: "hidden" });

    await page.setViewportSize({ width: 1440, height: 900 });
    await page
      .getByRole("button", { name: "Restore to new VM from disk-trace" })
      .press("Enter");
    await page.getByLabel("New VM name", { exact: true }).fill("checked-copy");
    const consent = page.getByLabel(
      "I reviewed the disk coverage and accept that some disk data may be missing.",
    );
    const submit = page.getByRole("button", {
      name: "Restore snapshot",
      exact: true,
    });
    await consent.waitFor();
    assert.ok(await submit.isDisabled());
    await consent.check();
    assert.ok(await submit.isEnabled());
    if (process.env.DESK_CAPTURE) {
      await consent.scrollIntoViewIfNeeded();
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/recovery-disks-1440.png",
      });
    }

    denied = true;
    await page
      .getByRole("button", { name: "Refresh status", exact: true })
      .click();
    await page
      .getByText(
        "Disk coverage could not be verified. Check read permissions or refresh.",
        { exact: true },
      )
      .waitFor();
    assert.ok(await submit.isDisabled());
    assert.equal(await consent.isChecked(), false);
    assert.equal(await page.getByText("Private upstream diagnostic").count(), 0);
    await consent.check();
    await submit.press("Enter");
    await page
      .getByText("Request accepted for checked-copy. Check its status below.", {
        exact: true,
      })
      .waitFor();
    assert.deepEqual(writes, [
      {
        action: "restore",
        name: "checked-copy",
        snapshot: "disk-trace",
        snapshotUID: "trace-uid",
      },
    ]);
  });
}
