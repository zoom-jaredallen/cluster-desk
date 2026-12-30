import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (p, name) => p.getByRole("button", { name, exact: true });

function registerVMAndDiskRegressions({ fixture, base }) {
  for (const changes of [1, 2]) {
    test(`CD-BUG-0088 bulk start counts actual skips with ${changes} changed guests`, async (t) => {
      const { page, vms } = await fixture(t);
      vms.push({ ...vms[1], name: "worker", uid: "worker" });
      const starts = [];
      await page.route("**/vms/*/start", (r) => {
        const uid = r.request().headers()["x-clusterdesk-vm-uid"];
        starts.push(uid);
        if (starts.length <= changes)
          Object.assign(vms.find((v) => v.uid === uid), { status: "Running", instanceUID: "boot-" + uid });
        return r.fulfill({ status: 202 });
      });
      await page.goto(base() + "/#/vms");
      await page.getByLabel("Select VMs on this page").check();
      await button(page, "Start").click();
      const dialog = page.getByRole("dialog");
      await dialog.getByText("2 eligible · 1 skipped").waitFor();
      await button(dialog, "Start 2 VMs").click();
      await button(dialog, "Done").waitFor();
      await page.getByText("Running", { exact: true }).nth(changes).waitFor({ state: "attached" });
      assert.deepEqual(starts.sort(), ["vm-stopped", "worker"]);
      assert.equal(await dialog.getByText("Accepted", { exact: true }).count(), 2);
      assert.match(await dialog.innerText(), /2 requested · 1 skipped/);
    });
  }

  test("CD-A11Y-0010 keyboard deselection focuses adjacent guests then the inventory checkbox", async (t) => {
    const { page, vms } = await fixture(t);
    vms.push(...["worker", "other"].map((name) => ({ ...vms[1], name, uid: name })));
    await page.goto(base() + "/#/vms");
    const all = page.getByLabel("Select VMs on this page");
    await all.check();
    await button(page, "Show selected").press("Enter");
    const dialog = page.getByRole("dialog");
    const buttons = dialog.getByRole("button", { name: /^Deselect / });
    await buttons.first().waitFor();
    for (const index of [1, 0, 1, 0]) {
      const names = await buttons.evaluateAll((items) => items.map((el) => el.getAttribute("aria-label")));
      await buttons.nth(index).press("Enter");
      await button(dialog, names[index]).waitFor({ state: "detached" });
      const next = names[index + 1] ?? names[index - 1];
      const target = next ? button(dialog, next) : all;
      assert.ok(await target.evaluate((el) => el === document.activeElement), next ?? "inventory checkbox");
    }
    assert.equal(await dialog.count(), 0);
  });

  async function disk(t, failed = false) {
    const { page, disks } = await fixture(t);
    Object.assign(disks[0], { phase: failed ? "Failed" : "Succeeded", claimRequest: "24Gi" });
    const state = {
      page, disks, reads: 0, writes: [],
      review: {
        uid: "disk-root", resourceVersion: "17", claimUid: "claim", claimVersion: "8",
        requestedGiB: 24, minimumExpansionGiB: 25, requested: "24Gi", allocated: "24Gi",
      },
    };
    await page.route("**/disks/root/management**", (r) => {
      if (r.request().method() === "GET") {
        state.reads++;
        return r.fulfill({ json: state.review });
      }
      state.writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 409, json: { message: "Storage changed. Refresh." } });
    });
    await page.goto(base() + "/#/disks?namespace=lab");
    return state;
  }

  for (const destination of ["dashboard", "disks?namespace=other"]) {
    test("CD-BUG-0105 a late blank disk cannot redirect from " + destination, async (t) => {
      const { page, disks } = await fixture(t);
      const gate = Promise.withResolvers();
      await page.route("**/lab/disks", async (r) => {
        await gate.promise;
        const created = { ...disks[0], name: "scratch", uid: "scratch-id", blank: true };
        disks.push(created);
        return r.fulfill({ status: 201, json: created });
      });
      await page.goto(base() + "/#/dashboard");
      await page.locator('main[data-page="dashboard"]').waitFor();
      await page.goto(base() + "/#/disks?namespace=lab");
      await button(page, "Create blank disk").click();
      const dialog = page.getByRole("dialog");
      await dialog.getByLabel("Disk name").fill("scratch");
      try {
        await Promise.all([page.waitForRequest("**/lab/disks"), button(dialog, "Create disk").click()]);
        if (destination === "dashboard") await page.goBack();
        else await page.goto(base() + "/#/" + destination);
        await dialog.waitFor({ state: "detached" });
      } finally {
        gate.resolve();
      }
      await page.getByText(/DataVolume requested/).waitFor();
      assert.equal(new URL(page.url()).hash, "#/" + destination);
    });
  }

  test("CD-BUG-0106 a stale deletion requires new evidence and fresh consent", async (t) => {
    const state = await disk(t);
    const { page, review, writes } = state;
    await button(page, "root").click();
    const remove = button(page, "Delete disk");
    const submit = button(page, "Delete permanently");
    const name = page.getByLabel("Confirm disk name");
    await remove.click();
    await name.fill("root");
    review.claimVersion = "9";
    await submit.click();
    await page.getByText("Storage changed. Refresh.").waitFor();
    assert.equal(await name.inputValue(), "");
    assert.ok(await submit.isDisabled());
    await button(page, "Cancel").click();
    assert.ok(await remove.isDisabled());
    await button(page, "Refresh storage review").click();
    await remove.click();
    assert.ok(await submit.isDisabled());
    await name.fill("root");
    await submit.click();
    await page.getByText("Storage changed. Refresh.").waitFor();
    assert.equal(state.reads, 2);
    assert.deepEqual(writes.map((w) => w.claimVersion), ["8", "9"]);
  });

  for (const outcome of ["retained", "missing", "replaced"]) {
    test("CD-BUG-0107 a lost upload deletion checks identity before retry when " + outcome, async (t) => {
      const { page } = await disk(t, true);
      let deletes = 0;
      const gate = Promise.withResolvers();
      await page.route("**/uploads/root", async (r) => {
        if (r.request().method() === "DELETE") {
          deletes++;
          assert.equal(r.request().headers()["x-clusterdesk-disk-uid"], "disk-root");
          await gate.promise;
          return r.abort("failed");
        }
        if (deletes && outcome === "missing")
          return r.fulfill({ status: 404, json: { message: "Upload no longer visible." } });
        const uid = deletes && outcome === "replaced" ? "replacement" : "disk-root";
        return r.fulfill({ json: { uid, phase: "Failed", canDiscard: true } });
      });
      await button(page, "root").click();
      const remove = page.getByRole("button", { name: /Delete unfinished upload/ });
      page.once("dialog", (d) => d.accept());
      try {
        await Promise.all([page.waitForRequest("**/uploads/root"), remove.click()]);
        if (outcome === "retained") {
          // An unrelated inventory read before the lost reply cannot certify the outcome.
          await Promise.all([
            page.waitForResponse((r) => r.url().endsWith("/uploads/root") && r.request().method() === "GET"),
            button(page, "Refresh").click(),
          ]);
        }
      } finally {
        gate.resolve();
      }
      await page.getByRole("alert").filter({ hasText: /unknown|fetch|failed/i }).first().waitFor();
      assert.ok(await remove.isDisabled());
      await button(page, "Check upload status").click();
      if (outcome === "retained") {
        await page.getByText(/original upload still exists/i).waitFor();
        assert.ok(await remove.isEnabled());
      } else {
        await page.getByRole("alert").filter({ hasText: /no longer visible|identity changed/i }).first().waitFor();
        assert.equal(await remove.isVisible() && await remove.isEnabled(), false);
      }
      assert.equal(deletes, 1);
    });
  }

  test("CD-BUG-0108 a refreshed claim changes both the expansion minimum and reviewed version", async (t) => {
    const { page, disks, review, writes } = await disk(t);
    await button(page, "root").click();
    const expand = button(page, "Expand claim");
    await expand.waitFor();
    disks[0].claimRequest = "48Gi";
    Object.assign(review, { claimVersion: "9", requestedGiB: 48, minimumExpansionGiB: 49, requested: "48Gi" });
    await button(page, "Refresh").click();
    await page.getByText(/48 GiB/).first().waitFor();
    await expand.click();
    assert.equal(await page.getByLabel("New claim size").getAttribute("min"), "49");
    await button(page, "Request expansion").click();
    await page.getByText("Storage changed. Refresh.").waitFor();
    assert.deepEqual(writes.map((w) => [w.claimVersion, w.capacityGiB]), [["9", 49]]);
  });
}

export default function register() {
  registerVMAndDiskRegressions({ fixture, base: () => base });
}
