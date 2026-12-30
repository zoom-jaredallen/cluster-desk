import { test } from "node:test";
import assert from "node:assert/strict";
import { access, adminReport, administration } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab, inventoryBack } from "../fixtures/vm.mjs";

export default function register() {
  test("write scope includes an empty namespace and excludes existing foreign VMs and disks", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator", ["empty-lab"]);
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await page.getByText(/read-only in lab/i).waitFor();
    assert.ok(
      await page.getByRole("button", { name: "Stop", exact: true }).isDisabled(),
    );
    await inventoryBack(page);
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("Namespace", { exact: true }).waitFor();
    assert.deepEqual(
      await page
        .getByLabel("Namespace", { exact: true })
        .locator("option")
        .allTextContents(),
      ["empty-lab"],
    );
    await page.keyboard.press("Escape");
    await page.getByRole("link", { name: "Disks", exact: true }).click();
    for (const name of ["Upload image", "Create blank disk"]) {
      await page.getByRole("button", { name }).click();
      assert.equal(
        await page.getByLabel("Namespace", { exact: true }).inputValue(),
        "empty-lab",
      );
      await page.keyboard.press("Escape");
    }
    await page.getByRole("button", { name: "root", exact: true }).click();
    await page.getByRole("heading",{level:1,name:"root"}).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Attach to VM" }).count(),
      0,
    );
  });
  test("operator reviews running actions with the current instance identity", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    const writes = await administration(page, {
      ...adminReport,
      instanceUID: "running-boot",
      instanceVersion: "24",
      actions: ["pause", "restart"],
    });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Pause", exact: true }).click();
    assert.equal(writes.length, 0);
    await page.getByRole("button", { name: "Pause 1 VM" }).click();
    await page.getByText("Accepted", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Done" }).click();
    assert.deepEqual(writes, [
      {
        path: "/api/v1/namespaces/lab/vms/pi-vm/pause",
        uid: "vm-running",
        method: "POST",
        body: {
          resourceVersion: "14",
          instanceUID: "running-boot",
          instanceVersion: "24",
        },
      },
    ]);
    await inventoryBack(page);
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    assert.equal(
      await page.getByRole("heading", { name: "VM administration" }).count(),
      0,
    );
  });
  test("administrator reviews run strategy, priority and label edits on mobile", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    assert.equal(
      await page.getByRole("button", { name: "Manage VM" }).count(),
      0,
    );
    await page.getByLabel("Run strategy", { exact: true }).selectOption("Always");
    await page.getByLabel("Priority class", { exact: true }).fill("normal");
    await page.getByLabel("Label value 1").fill("lab");
    await page
      .getByRole("button", { name: "Review changes", exact: true })
      .click();
    await page.getByText(/may start/i).waitFor();
    assert.equal(writes.length, 0);
    assert.equal(
      await page
        .locator(".vm-content")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    await page.getByRole("button", { name: "Apply VM changes" }).click();
    await page.getByText(/Administration settings saved/).waitFor();
    assert.deepEqual(writes[0].body, {
      resourceVersion: "14",
      runStrategy: "Always",
      priorityClassName: "normal",
      labels: { owner: "lab" },
    });
  });
  test("VM deletion defaults to retaining disks and requires exact name confirmation", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page);
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Review deletion" }).click();
    const del = page.getByRole("button", { name: "Delete VM", exact: true });
    assert.equal(await del.isDisabled(), true);
    await page.getByLabel("Confirm VM name").fill("debian-test");
    await del.click();
    await page.getByText(/Deletion requested/).waitFor();
    assert.deepEqual(writes, [
      {
        path: "/api/v1/namespaces/lab/vms/debian-test/administration",
        uid: "vm-stopped",
        method: "DELETE",
        body: {
          resourceVersion: "14",
          confirmName: "debian-test",
          deleteOwnedDisks: false,
          ownedDisks: ["root"],
          retainedDisks: ["iso"],
          deleteReview: "review-14",
        },
      },
    ]);
  });
  test("bulk power accepts eligible VMs and keeps rejected requests visible", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].status = "Stopped";
    const requests = [];
    await page.route("**/vms/*/start", (route) => {
      const uid = route.request().headers()["x-clusterdesk-vm-uid"];
      requests.push(uid);
      return uid === "vm-running"
        ? route.fulfill({ status: 409, json: { message: "VM was replaced" } })
        : route.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select VMs on this page").check();
    await page.getByRole("button", { name: "Start", exact: true }).click();
    assert.equal(requests.length, 0);
    await page.getByRole("button", { name: "Start 2 VMs" }).click();
    await page.getByText(/VM was replaced/).waitFor();
    await page.getByText("Accepted", { exact: true }).waitFor();
    assert.deepEqual(requests.sort(), ["vm-running", "vm-stopped"]);
  });

  test("deleting owned disks needs a second acknowledgement and respects storage restrictions", async (t) => {
    const { page } = await fixture(t);
    const report = { ...adminReport };
    const writes = await administration(page, report);
    await page.goto(base + "/#/vms");
    const open = async () => {
      await page
        .getByRole("button", { name: "debian-test", exact: true })
        .click();
      await vmTab(page, "Settings");
      await page.getByRole("button", { name: "Review deletion" }).click();
    };
    report.cascadeReason = "Disk ownership could not be verified.";
    await open();
    await page.getByText(report.cascadeReason).waitFor();
    const cascade = page.getByLabel("Also delete VM-owned disks");
    assert.equal(await cascade.count(), 0);
    await page.keyboard.press("Escape");
    await inventoryBack(page);
    report.cascadeReason = "";
    await open();
    await cascade.check();
    await page.getByLabel("Confirm VM name").fill("debian-test");
    const del = page.getByRole("button", {
      name: "Delete VM and disks",
      exact: true,
    });
    assert.equal(await del.isDisabled(), true);
    await page.getByLabel(/permanently erase/).check();
    await del.click();
    await page.getByText(/Deletion requested/).waitFor();
    assert.equal(writes[0].body.deleteOwnedDisks, true);
  });
  test("bulk review skips a replaced selection even when the name still matches", async (t) => {
    const { page, vms, calls } = await fixture(t);
    await page.goto(base + "/#/vms");
    const box = page.getByLabel("Select lab/debian-test");
    await box.check();
    vms[1].uid = "different";
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.waitForFunction(
      () =>
        !document.querySelector('[aria-label="Select lab/debian-test"]')?.checked,
    );
    const start = page.getByRole("button", { name: "Start", exact: true });
    assert.ok(await start.isDisabled());
    await start.focus();
    await page
      .getByRole("tooltip")
      .getByText(/VM changed, disappeared/)
      .waitFor();
    assert.ok(
      await page.getByRole("button", { name: "Review VM deletion" }).isDisabled(),
    );
    assert.equal(calls.filter((c) => c.path.endsWith("/start")).length, 0);
  });
  test("bulk resume reviews one paused instance and skips the stopped VM", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].status = "Paused";
    vms[0].instanceUID = "paused";
    const writes = await administration(page, {
      ...adminReport,
      instanceUID: "paused",
      instanceVersion: "32",
      actions: ["resume"],
    });
    await page.route("**/vms/debian-test/administration", (r) =>
      r.fulfill({ json: adminReport }),
    );
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select VMs on this page").check();
    await page.getByRole("button", { name: "More", exact: true }).click();
    await page.getByRole("button", { name: "Resume", exact: true }).click();
    await page.getByText("Unavailable for this VM.").waitFor();
    await page.getByRole("button", { name: "Resume 1 VM", exact: true }).click();
    await page.getByText("Accepted", { exact: true }).waitFor();
    assert.deepEqual(writes, [
      {
        path: "/api/v1/namespaces/lab/vms/pi-vm/resume",
        method: "POST",
        uid: "vm-running",
        body: {
          resourceVersion: "14",
          instanceUID: "paused",
          instanceVersion: "32",
        },
      },
    ]);
  });
  test("a rejected restart requires a fresh review", async (t) => {
    const { page } = await fixture(t);
    await administration(page, {
      ...adminReport,
      instanceUID: "running-boot",
      instanceVersion: "2",
      actions: ["restart"],
    });
    let attempts = 0;
    await page.route("**/vms/pi-vm/restart", (r) => {
      attempts++;
      return r.fulfill({ status: 409, json: { message: "Instance changed" } });
    });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Restart", exact: true }).click();
    await page.getByRole("button", { name: "Restart 1 VM" }).click();
    await page.getByText("Instance changed").waitFor();
    assert.equal(attempts, 1);
    assert.equal(
      await page.getByRole("button", { name: "Restart 1 VM" }).count(),
      0,
    );
  });
  test("metadata review shows removed labels and added annotations before submission", async (t) => {
    const { page } = await fixture(t);
    const writes = await administration(page);
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Remove label 1" }).click();
    await page.getByRole("button", { name: "Add annotation" }).click();
    await page.getByLabel("Annotation key 1").fill("notes");
    await page.getByLabel("Annotation value 1").fill("lab\nbackup");
    await page
      .getByRole("button", { name: "Review changes", exact: true })
      .click();
    const heading = page.getByRole("heading", {
      name: "Changes to lab/debian-test",
    });
    await heading.waitFor();
    assert.equal(
      await heading.evaluate((el) => document.activeElement === el),
      true,
    );
    await page.getByText(/→ Remove/).waitFor();
    await page.getByRole("button", { name: "Apply VM changes" }).click();
    await page.getByText(/Administration settings saved/).waitFor();
    assert.deepEqual(writes[0].body, {
      resourceVersion: "14",
      labels: {},
      annotations: { notes: "lab\nbackup" },
    });
  });
  test("a viewer sees an explicit read-only scope without creation or power access", async (t) => {
    const { page } = await fixture(t);
    await access(page, "viewer", []);
    await page.goto(base + "/#/vms");
    await page.getByText("Your account has read-only access.").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Create VM" }).isDisabled(),
      true,
    );
    // Viewers can select a guest to inspect settings and read action restrictions.
    await page.getByLabel("Select lab/pi-vm").check();
    const tools = page.getByRole("group", { name: "VM actions" });
    assert.ok(await tools.getByRole("button", { name: "Stop" }).isDisabled());
    await tools.getByRole("button", { name: "Review VM deletion" }).click();
    const review = page.getByRole("dialog");
    await review.getByText(/requires administrator access/).waitFor();
    assert.equal(await review.getByLabel("Confirm VM name").count(), 0);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    assert.ok(
      await page.getByRole("button", { name: "Stop", exact: true }).isDisabled(),
    );
  });
  test("an operator can start a managed VM but can only read its template YAML", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    await page.route("**/vms/debian-test/template-yaml", (route) =>
      route.fulfill({ json: { resourceVersion: "7", document: "domain: {}\n" } }),
    );
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await page
      .getByRole("button", { name: "Start", exact: true })
      .click({ trial: true });
    await page.getByRole("button", { name: "View template YAML" }).click();
    const input = page.getByLabel("Guest template YAML");
    await input.waitFor();
    assert.equal(await input.isEditable(), false);
    assert.equal(
      await page.getByRole("button", { name: "Preview changes" }).count(),
      0,
    );
  });
}
