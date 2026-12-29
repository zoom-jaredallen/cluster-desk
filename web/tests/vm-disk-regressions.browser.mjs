import assert from "node:assert/strict";
import { test } from "node:test";

const button = (p, name) => p.getByRole("button", { name, exact: true });

export function registerVMAndDiskRegressions({ fixture, base }) {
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
}
