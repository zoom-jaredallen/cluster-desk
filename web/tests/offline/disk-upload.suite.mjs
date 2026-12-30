import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { inventoryBack, nextVM } from "../fixtures/vm.mjs";

export default function register() {
  for (const format of ["QCOW2", "ISO"]) {
    test(
      format +
        " streams original bytes, waits for CDI and attaches to stopped VM",
      async (t) => {
        const { page, calls, vms } = await fixture(t);
        await page.goto(base + "/#/disks?namespace=lab");
        await page
          .getByRole("button", { name: "Upload image", exact: true })
          .click();
        const bytes = Buffer.alloc(72);
        if (format === "QCOW2") {
          bytes.writeUInt32BE(0x514649fb);
          bytes.writeUInt32BE(3, 4);
          bytes.writeBigUInt64BE(2n ** 30n, 24);
        }
        await page.locator("input[type=file]").setInputFiles({
          name: "live." + format.toLowerCase(),
          mimeType: "application/octet-stream",
          buffer: bytes,
        });
        await page.getByRole("button", { name: "Start upload" }).click();
        await page.getByRole("button", { name: "View ready disk" }).click();
        await page.getByRole("button", { name: "Attach to VM" }).click();
        await page
          .getByLabel("Stopped VM")
          .selectOption({ label: "debian-test" });
        await page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).click();
        await page.getByRole("heading", { name: "debian-test" }).waitFor();
        assert.deepEqual(
          calls.find((c) => c.path.endsWith("/content")).bytes,
          bytes,
        );
        assert.deepEqual(
          calls.find((c) => c.path.endsWith("/attachments")).body,
          {
            disk: "live",
            format,
            expectedVmUID: "vm-stopped",
            expectedDiskUID: "disk-uploaded",
          },
        );
        assert.ok(
          calls.filter((c) => c.method === "POST").every((c) => c.csrf === "1"),
        );
        await page.keyboard.press("Escape");
        await inventoryBack(page);
        // Release the writable fixture before booting it in another VM.
        if (format === "QCOW2") {
          vms[1].diskNames = [];
          await page.reload({ waitUntil: "domcontentloaded" });
        }
        await page.getByRole("button", { name: "Create VM" }).click();
        await page.getByLabel("VM name").fill("new-guest");

        if (format === "ISO")
          await page
            .getByRole("dialog")
            .getByRole("button", { name: "Live ISO", exact: true })
            .click();
        await page
          .getByRole("dialog")
          .getByRole("button", { name: "Select live", exact: true })
          .click();
        await nextVM(page);
        await page
          .getByRole("dialog")
          .getByRole("button", { name: "Create VM" })
          .click();
        await page
          .getByRole("status")
          .getByText("new-guest created in lab.")
          .waitFor();
        assert.deepEqual(
          calls.find((c) => c.path.endsWith("/vms") && c.method === "POST").body,
          {
            name: "new-guest",
            disk: "live",
            expectedDiskUID: "disk-uploaded",
            architecture: "arm64",
            cpu: 2,
            memoryGiB: 2,
          },
        );
      },
    );
  }

  test("attachment requires stable disk and VM identities", async (t) => {
    const noDisk = await fixture(t, { diskUID: "" });
    await noDisk.page.goto(base + "/#/disks?namespace=lab");
    await noDisk.page.getByRole("button", { name: "root", exact: true }).click();
    assert.equal(
      await noDisk.page
        .getByRole("button", { name: "Attach to VM" })
        .isDisabled(),
      true,
    );
    const noVM = await fixture(t, { vmUID: "" });
    await noVM.page.goto(base + "/#/disks?namespace=lab");
    await noVM.page.getByRole("button", { name: "root", exact: true }).click();
    await noVM.page.getByRole("button", { name: "Attach to VM" }).click();
    await noVM.page.getByLabel("Stopped VM").waitFor();
    assert.equal(
      await noVM.page
        .getByLabel("Stopped VM")
        .locator("option:not([disabled])")
        .count(),
      1,
    );
    assert.equal(
      await noVM.page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).isDisabled(),
      true,
    );
  });
  for (const replaced of ["VM", "disk"])
    test("a replaced " + replaced + " prevents stale attachment", async (t) => {
      const { page, calls, vms, disks } = await fixture(t);
      await page.goto(base + "/#/disks?namespace=lab");
      await page.getByRole("button", { name: "root", exact: true }).click();
      await page.getByRole("button", { name: "Attach to VM" }).click();
      await page.getByLabel("Stopped VM").selectOption({ label: "debian-test" });
      (replaced === "VM" ? vms[1] : disks[0]).uid = "replacement";
      await page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).click();
      await page
        .getByRole("alert")
        .getByText(/selected resource was replaced/)
        .waitFor();
      assert.deepEqual(calls.at(-1).body, {
        disk: "root",
        format: "QCOW2",
        expectedVmUID: "vm-stopped",
        expectedDiskUID: "disk-root",
      });
      assert.deepEqual(vms[1].diskNames, []);
    });

  test("unfinished upload cleanup requires confirmation and the displayed UID", async (t) => {
    const { page, disks } = await fixture(t);
    disks[0].phase = "Failed";
    let deleted = 0;
    await page.route("**/uploads/root", (route) => {
      if (route.request().method() === "DELETE") {
        assert.equal(
          route.request().headers()["x-clusterdesk-disk-uid"],
          "disk-root",
        );
        deleted++;
        disks.length = 0;
        return route.fulfill({ status: 202 });
      }
      return route.fulfill({
        json: {
          uid: "disk-root",
          phase: "Failed",
          canDiscard: true,
          guidance: "Check scratch capacity.",
        },
      });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root" }).click();
    await page.getByText("Check scratch capacity.").waitFor();
    const remove = page.getByRole("button", { name: /Delete unfinished upload/ });
    page.once("dialog", (d) => d.dismiss());
    await remove.click();
    assert.equal(deleted, 0);
    page.once("dialog", (d) => d.accept());
    await remove.click();
    await page.getByText("Upload deletion requested.").waitFor();
    assert.equal(deleted, 1);
  });

  async function openLocalUpload(page, items) {
    await page.route("**/storage-classes*", (r) =>
      r.fulfill({ json: { items } }),
    );
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "Upload image", exact: true }).click();
    const form = page.getByRole("dialog");
    await form.locator("input[type=file]").setInputFiles({
      name: "local.iso",
      mimeType: "application/octet-stream",
      buffer: Buffer.from("original bytes"),
    });
    return form;
  }

  for (const discovered of [true, false])
    test(
      "inline upload binds the reviewed node and keeps the file, discovery " +
        discovered,
      async (t) => {
        const { page, calls, disks } = await fixture(t);
        const placement = {
          node: "worker.example",
          architecture: "amd64",
          expectedNodeUID: "worker-1",
          tolerations: [],
        };
        const bindings = [];
        await page.route("**/placement/nodes/*", (r) =>
          r.fulfill({ json: placement }),
        );
        await page.route("**/uploads/local", (r) =>
          r.fulfill({
            json: {
              uid: "disk-uploaded",
              phase: bindings.length
                ? disks.at(-1).phase
                : "WaitForFirstConsumer",
            },
          }),
        );
        await page.route("**/uploads/local/bind", (r) => {
          assert.equal(
            calls.filter((c) => c.path.endsWith("/content")).length,
            0,
          );
          bindings.push(r.request().postDataJSON());
          return r.fulfill({
            status: 202,
            json: { job: "bind", state: "Pending" },
          });
        });
        await page.setViewportSize({ width: 390, height: 844 });
        const form = await openLocalUpload(
          page,
          discovered
            ? [
                {
                  name: "local",
                  isDefault: true,
                  bindingMode: "WaitForFirstConsumer",
                  uploadDefaults: {
                    state: "ready",
                    volumeMode: "Block",
                    accessModes: ["ReadWriteMany"],
                  },
                },
              ]
            : [],
        );
        const start = form.getByRole("button", { name: "Start upload" });
        if (discovered) {
          assert.equal(await form.getByLabel("Volume mode").inputValue(), "");
          assert.ok(await start.isDisabled());
        } else await start.click();
        await form.getByLabel("Target node").fill("worker.example");
        await form.getByLabel(/Use this node/).check();
        assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1));
        if (discovered && process.env.UPLOAD_PREVIEW)
          await page.screenshot({ path: process.env.UPLOAD_PREVIEW });
        await (
          discovered
            ? start
            : form.getByRole("button", { name: "Continue upload" })
        ).click();
        await form.getByRole("button", { name: "View ready disk" }).waitFor();
        assert.deepEqual(bindings, [
          { expectedDiskUID: "disk-uploaded", placement },
        ]);
        const creates = calls.filter((c) => c.path.endsWith("/uploads"));
        assert.equal(creates.length, 1);
        assert.equal(creates[0].body.storageClass, discovered ? "local" : "");
        assert.equal(
          creates[0].body.volumeMode,
          discovered ? undefined : "Filesystem",
        );
        assert.deepEqual(
          calls.filter((c) => c.path.endsWith("/content")).map((c) => c.bytes),
          [Buffer.from("original bytes")],
        );
      },
    );
  for (const stale of [false, true])
    test(
      "upload rejects incomplete defaults and halts before transfer, replaced " +
        stale,
      async (t) => {
        const { page, calls } = await fixture(t);
        let reads = 0;
        await page.route("**/uploads/local", (r) => {
          reads++;
          return r.fulfill({
            json: {
              uid: stale ? "other" : "disk-uploaded",
              phase: stale ? "UploadReady" : "",
              blockedReason: stale ? undefined : "ErrClaimNotValid",
              guidance: "CDI found no accessMode in StorageProfile local.",
            },
          });
        });
        const form = await openLocalUpload(page, [
          {
            name: "local",
            isDefault: true,
            uploadDefaults: { state: "missing" },
          },
          { name: "other", isDefault: true },
        ]);
        const start = form.getByRole("button", { name: "Start upload" });
        assert.ok(await start.isDisabled());
        await form.getByLabel("Storage class", { exact: true }).fill("local");
        const mode = form.getByLabel("Volume mode");
        assert.equal(await mode.inputValue(), "Filesystem");
        assert.ok(await mode.locator('option[value=""]').isDisabled());
        await start.click();
        await form
          .getByText(stale ? /Disk identity changed/ : /CDI found no accessMode/)
          .waitFor();
        await form.getByRole("button", { name: "Check disk status" }).waitFor();
        assert.equal(reads, 1);
        assert.equal(calls.filter((c) => c.path.endsWith("/content")).length, 0);
      },
    );
}
