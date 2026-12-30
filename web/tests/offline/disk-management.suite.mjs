import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageReview } from "../fixtures/storage.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("snapshot review binds rollback and removal to separate confirmations", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = [];
    const path = "**/lab/vms/debian-test/recovery";
    await page.route(path, (r) =>
      r.fulfill({
        json: {
          operations: [
            {
              action: "snapshot",
              name: "before",
              uid: "snap",
              phase: "Ready",
              restorable: true,
            },
          ],
        },
      }),
    );
    await page.route(path + "/before", (r) => {
      const req = r.request();
      if (req.method() === "GET")
        return r.fulfill({
          json: {
            vmVersion: "1",
            snapshotUID: "snap",
            snapshotVersion: "4",
            policy: "Delete",
            restores: [],
            currentDisks: ["boot"],
          },
        });
      writes.push([req.method(), req.postDataJSON()]);
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Recovery");
    await page.getByText("Snapshots and clones", { exact: true }).click();
    await page
      .getByRole("button", { name: "Review snapshot before" })
      .click({ timeout: 2500 });
    for (const [i, label, confirm] of [
      [0, "Roll back VM", "debian-test"],
      [1, "Delete snapshot", "before"],
    ]) {
      if (i)
        await page
          .getByRole("button", { name: "Review snapshot before" })
          .click();
      await page.getByRole("button", { name: label, exact: true }).click();
      const submit = page.getByRole("button", {
        name: i ? "Confirm deletion" : "Confirm rollback",
      });
      assert.ok(await submit.isDisabled());
      await page.getByLabel("Type " + confirm, { exact: true }).fill(confirm);
      await page.getByLabel(/I have verified/).check();
      if (process.env.DESK_CAPTURE && i === 0)
        for (const width of [1280, 390]) {
          await page.setViewportSize({ width, height: 850 });
          await submit.scrollIntoViewIfNeeded();
          await page.screenshot({
            path: process.env.DESK_CAPTURE + "/review-" + width + ".png",
          });
        }
      await submit.click();
      await page.getByText(/Request accepted\. Refresh/).waitFor();
      assert.deepEqual(writes[i], [
        i ? "DELETE" : "POST",
        {
          vmVersion: "1",
          snapshotUID: "snap",
          snapshotVersion: "4",
          confirmName: confirm,
          acknowledge: true,
        },
      ]);
    }
  });

  test("web image import reviews a public source before submitting", async (t) => {
    const { page } = await fixture(t);
    let submitted;
    await page.route("**/namespaces/lab/imports", (r) => {
      submitted = r.request().postDataJSON();
      return r.fulfill({
        status: 201,
        json: { name: "media", namespace: "lab", uid: "new" },
      });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "Import image" }).click();
    const source = page.getByRole("combobox", { name: "Source", exact: true });
    await source.selectOption("registry");
    assert.equal(await page.getByText(/platform manifest digest/).count(), 1);
    await source.selectOption("http");
    assert.equal(await page.getByText(/platform manifest digest/).count(), 0);
    await page.getByLabel("Disk name", { exact: true }).fill("media");
    await page.getByLabel("Image format", { exact: true }).selectOption("ISO");
    await page
      .getByLabel("Source URL", { exact: true })
      .fill("https://images.example.org/installer.iso");
    await page.getByRole("button", { name: "Review import" }).click();
    assert.equal(submitted, undefined);
    await page.getByRole("button", { name: "Start import" }).click();
    await page.getByText(/Import requested/).waitFor();
    assert.equal(submitted.url, "https://images.example.org/installer.iso");
    assert.equal(submitted.source, "http");
    assert.equal(submitted.format, "ISO");
  });
  test("disk actions are immediately available and survive inventory refreshes", async (t) => {
    const { page, disks } = await fixture(t);
    disks[0].phase = "UploadReady";
    await page.clock.install();
    let reads = 0;
    await page.route("**/disks/root/management**", (r) => {
      assert.equal(r.request().method(), "GET");
      reads++;
      return r.fulfill({ json: storageReview });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const workspace = page.getByRole("article");
    assert.equal(
      await workspace
        .getByRole("button", { name: /Manage storage|Hide storage controls/ })
        .count(),
      0,
    );
    const copy = workspace.getByRole("button", { name: "Copy disk" });
    await copy.waitFor();
    for (const progress of ["10%", "20%", "30%"]) {
      disks[0].transferProgress = progress;
      await page.clock.fastForward(60000);
      await page.clock.fastForward(750);
      await workspace.getByText(progress, { exact: true }).waitFor();
      assert.equal(await copy.count(), 1);
    }
    assert.equal(reads, 1);
    const refresh = workspace.getByRole("button", {
      name: "Refresh storage review",
    });
    await refresh.click();
    await copy.waitFor();
    assert.equal(reads, 2);
    disks[0].phase = "Succeeded";
    await page.clock.fastForward(60000);
    await page.clock.fastForward(750);
    await workspace.getByText("Succeeded", { exact: true }).waitFor();
    await copy.waitFor();
    assert.equal(reads, 3);
  });

  test("upload namespace picker browses past the default and supports keyboard search", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          uploadConfigured: true,
          role: "administrator",
          allNamespaceAdmin: true,
        },
      }),
    );
    await page.route("**/managed-namespaces?view=scope", (r) =>
      r.fulfill({
        json: {
          items: [
            "default",
            ...Array.from({ length: 100 }, (_, i) => "team-" + i),
            "zoomnode",
          ].map((name) => ({ name })),
        },
      }),
    );
    await page.goto(base + "/#/disks");
    await page.getByRole("button", { name: "Upload image", exact: true }).click();
    const field = page.getByLabel("Namespace", { exact: true });
    assert.equal(await field.inputValue(), "default");
    const bytes = Buffer.alloc(72);
    bytes.writeUInt32BE(0x514649fb);
    bytes.writeUInt32BE(3, 4);
    bytes.writeBigUInt64BE(189n * 2n ** 30n, 24);
    const file = page.locator("input[type=file]");
    await file.setInputFiles({
      name: "sample.qcow2",
      mimeType: "application/octet-stream",
      buffer: bytes,
    });
    await page.getByText(/Minimum 189 GiB/).waitFor();
    await field.click();
    await page.getByRole("option", { name: "zoomnode", exact: true }).click();
    assert.equal(await field.inputValue(), "zoomnode");
    assert.equal(await file.evaluate((el) => el.files[0].name), "sample.qcow2");
    await page.getByText(/Minimum 189 GiB/).waitFor();
    await field.fill("eam-99");
    await page.getByRole("option", { name: "team-99", exact: true }).waitFor();
    await field.press("ArrowDown");
    await field.press("Enter");
    assert.equal(await field.inputValue(), "team-99");
    assert.equal(await field.getAttribute("aria-expanded"), "false");
    await field.press("ArrowDown");
    await field.press("Escape");
    assert.equal(await field.getAttribute("aria-expanded"), "false");
    assert.ok(await page.getByRole("dialog").isVisible());
  });

  for (const [op, button, method] of [
    ["Copy disk", "Create copy", "POST"],
    ["Expand claim", "Request expansion", "PATCH"],
    ["Delete disk", "Delete permanently", "DELETE"],
  ]) {
    test("reviewed storage " + op, async (t) => {
      const { page } = await fixture(t);
      let submitted;
      await page.route("**/disks/root/**", (r) => {
        if (r.request().method() === "GET")
          return r.fulfill({ json: storageReview });
        assert.equal(r.request().method(), method);
        submitted = r.request().postDataJSON();
        return r.fulfill({
          status: 409,
          json: { message: "Storage changed. Refresh." },
        });
      });
      await page.goto(base + "/#/disks?namespace=lab");
      await page.getByRole("button", { name: "root", exact: true }).click();
      await page.getByRole("button", { name: op, exact: true }).click();
      if (method === "POST")
        await page.getByLabel("Disk name", { exact: true }).fill("copy");
      if (method === "DELETE") {
        assert.equal(
          await page.getByRole("button", { name: button }).isDisabled(),
          true,
        );
        await page.getByLabel("Confirm disk name").fill("root");
      }
      assert.equal(submitted, undefined);
      await page.getByRole("button", { name: button }).click();
      await page.getByText("Storage changed. Refresh.").waitFor();
      assert.equal(submitted.claimVersion, "8");
      assert.equal(submitted.uid, "disk-root");
      if (method === "PATCH") assert.equal(submitted.capacityGiB, 25);
      if (method === "POST") assert.equal(submitted.name, "copy");
      if (method === "DELETE") assert.equal(submitted.confirmName, "root");
    });
  }
  test("managed operator sees copy without administration controls", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    await page.route("**/disks/root/management**", (r) =>
      r.fulfill({ json: storageReview }),
    );
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    await page.getByRole("button", { name: "Copy disk" }).waitFor();
    for (const name of ["Expand claim", "Delete disk", "Import image"])
      assert.equal(await page.getByRole("button", { name }).count(), 0);
  });
}
