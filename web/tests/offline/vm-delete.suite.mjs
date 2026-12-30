import { test } from "node:test";
import assert from "node:assert/strict";
import { access, adminReport, administration } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("RC25 toolbar keeps deletion single, visible and keyboard accessible", async (t) => {
    const { page, vms } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page);
    vms[0].interfaces = [
      { name: "lan", address: "fd00::a", source: "GuestAgent" },
      { name: "default", address: "10.42.0.7" },
      { name: "lan", address: "fd00::b" },
    ];
    await page.goto(base + "/#/vms");
    const bar = page.getByRole("group", { name: "VM actions" }),
      trash = bar.getByRole("button", { name: "Review VM deletion" });
    await page.getByLabel("Select lab/debian-test").waitFor();
    assert.equal(await bar.count(), 0);
    await page.getByLabel("Select lab/debian-test").check();
    await trash.waitFor();
    await trash.focus();
    await page.getByRole("tooltip").getByText("Delete VM").waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await page.getByRole("tooltip").count(), 0);
    await page.getByLabel("Select lab/pi-vm").check();
    assert.ok(await trash.isDisabled());
    await page.getByLabel("Select lab/pi-vm").uncheck();
    await page.getByRole("button", { name: /View all 3 addresses/ }).click();
    await page.getByText("fd00::b", { exact: true }).waitFor();
    await page.keyboard.press("Escape");
    const search = page.getByLabel("Search resources");
    await search.fill("fd00::b");
    await bar
      .locator("[aria-live]")
      .filter({ hasText: /outside this page/ })
      .waitFor();
    assert.ok(await trash.isDisabled());
    await search.fill("");
    await trash.click();
    const d = page.getByRole("dialog");
    await d.getByText("root", { exact: true }).waitFor();
    await d.getByText("iso", { exact: true }).waitFor();
    await page.getByLabel("Confirm VM name").fill("debian-test");
    await page.keyboard.press("Escape");
    assert.ok(await trash.evaluate((e) => e === document.activeElement));
    assert.equal(writes.length, 0);
    await trash.click();
    assert.equal(await page.getByLabel("Confirm VM name").inputValue(), "");
    await d.getByRole("button", { name: "Cancel" }).click();
    await bar.getByRole("button", { name: "Show action labels" }).click();
    await page.reload();
    await page.getByLabel("Select lab/debian-test").check();
    await bar
      .getByRole("button", { name: "Show action labels", pressed: true })
      .waitFor();
  });
  test("RC25 stale deletion requires a new review and never reuses confirmation", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    let attempts = 0,
      reads = 0;
    await page.route("**/vms/debian-test/administration", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({
          json: { ...adminReport, resourceVersion: String(++reads) },
        });
      attempts++;
      return r.fulfill({
        status: 409,
        json: { message: "Disk ownership changed" },
      });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/debian-test").check();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByLabel("Confirm VM name").fill("debian-test");
    await page.getByRole("button", { name: "Delete VM", exact: true }).click();
    await page
      .getByText(/Disk ownership changed/)
      .first()
      .waitFor();
    await page.getByRole("button", { name: "Review again" }).click();
    assert.equal(await page.getByLabel("Confirm VM name").inputValue(), "");
    assert.equal(attempts, 1);
    assert.equal(reads, 2);
  });
  test("RC25 running delete offers a separate stop review and denies unauthorized deletion", async (t) => {
    const { page, calls } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page, {
      ...adminReport,
      deleteReason: "Stop the VM first.",
      deleteReview: "",
      instanceUID: "running-boot",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByRole("button", { name: "Review stop" }).click();
    await page.getByRole("button", { name: "Stop 1 VM" }).waitFor();
    await page.keyboard.press("Escape");
    await page.route("**/permissions/vmDelete**", (r) =>
      r.fulfill({
        json: {
          allowed: false,
          state: "denied",
          reason: "Deletion denied in lab",
        },
      }),
    );
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByText("Deletion denied in lab", { exact: false }).waitFor();
    assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
    assert.equal(writes.length, 0);
    assert.ok(!calls.some((c) => c.path.endsWith("/stop")));
  });

  test("RC25 deletion remains requested until both inventory and the original VM read confirm removal", async (t) => {
    const { page, vms } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          role: "administrator",
          username: "operator",
          backgroundPower: true,
        },
      }),
    );
    await page.route("**/desk/tasks?recent=true", (r) =>
      r.fulfill({ json: { items: [] } }),
    );
    let deleted = false,
      confirm = false,
      attempts = 0;
    await page.route("**/vms/debian-test/administration", (r) => {
      assert.equal(r.request().headers()["x-clusterdesk-vm-uid"], "vm-stopped");
      if (r.request().method() === "DELETE") {
        attempts++;
        deleted = true;
        vms.pop();
        return r.fulfill({ status: 202 });
      }
      return deleted
        ? r.fulfill({
            status: confirm ? 404 : 403,
            json: confirm
              ? {
                  code: 404,
                  message: 'virtualmachines.kubevirt.io "debian-test" not found',
                }
              : { message: "Unavailable" },
          })
        : r.fulfill({ json: adminReport });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/debian-test").check();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByLabel("Confirm VM name").fill("debian-test");
    await page.getByRole("button", { name: "Delete VM", exact: true }).click();
    await page.getByText(/Deletion requested/).waitFor();
    await page.reload();
    await page.getByRole("button", { name: /Recent tasks/ }).click();
    const task = page.locator(".task-row");
    await task.getByText("Requested", { exact: true }).waitFor();
    confirm = true;
    await task.getByText("Observed", { exact: true }).waitFor({ timeout: 16000 });
    assert.equal(attempts, 1);
  });
  test("RC25 controller ownership and read-only roles never expose a deletion submit", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page, {
      ...adminReport,
      deleteReason: "Manage this VM through its owning controller.",
    });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByText(/owning controller/).waitFor();
    assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
    await access(page, "operator");
    await page.reload();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page
      .getByRole("dialog")
      .getByText(/requires administrator access/)
      .waitFor();
    assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
    assert.equal(writes.length, 0);
  });

  test("RC25 gateway uncertainty allows a read-only removal check without replay", async (t) => {
    const { page, vms } = await fixture(t);
    await access(page, "administrator");
    let writes = 0;
    await page.route("**/vms/debian-test/administration", (r) => {
      if (r.request().method() === "DELETE") {
        writes++;
        vms.pop();
        return r.fulfill({ status: 504, body: "Gateway timeout" });
      }
      return writes
        ? r.fulfill({
            status: 404,
            json: {
              code: 404,
              message: 'virtualmachines.kubevirt.io "debian-test" not found',
            },
          })
        : r.fulfill({ json: adminReport });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/debian-test").check();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    await page.getByLabel("Confirm VM name").fill("debian-test");
    await page.getByRole("button", { name: "Delete VM", exact: true }).dblclick();
    await page
      .getByRole("alert")
      .filter({ hasText: /outcome unknown/i })
      .waitFor();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: /Recent tasks/ }).click();
    await page.getByRole("button", { name: "Check removal" }).click();
    await page.locator(".tray-body").getByText("Observed", { exact: true }).waitFor();
    assert.equal(writes, 1);
  });

  test("RC25 selectable inventory caps mixed scopes at 50 and keeps the toolbar reachable in dark mode", async (t) => {
    const { page, vms } = await fixture(t);
    await access(page, "operator", ["lab"]);
    vms.push({ ...vms[1], namespace: "other", uid: "different" });
    for (let i = 0; i < 497; i++)
      vms.push({ ...vms[0], name: "worker-" + i, uid: "extra-" + i });
    await page.goto(base + "/#/vms");
    await page
      .getByLabel("Rows per page for virtual machines")
      .selectOption("100");
    await page.getByLabel("Select other/debian-test").check();
    assert.equal(
      await page.getByLabel("Select lab/debian-test").isChecked(),
      false,
    );
    await page.getByLabel("Select VMs on this page").click();
    assert.equal(await page.locator(".pick-cell input:checked").count(), 50);
    await page.getByRole("combobox", { name: "Colour theme" }).selectOption("dark");
    const bar = page.getByRole("group", { name: "VM actions" });
    await bar.getByText(/Selection limit reached/).waitFor();
    assert.ok(
      await bar.getByRole("button", { name: "Review VM deletion" }).isDisabled(),
    );
    const bg = await page
      .locator("tr:has(.pick-cell input:checked) td")
      .first()
      .evaluate((el) => getComputedStyle(el).backgroundColor);
    assert.equal(bg, "rgb(33, 67, 87)");
    await page.locator(".pick-cell input").nth(40).scrollIntoViewIfNeeded();
    assert.ok(
      await bar.evaluate((el) => {
        const r = el.querySelector("button").getBoundingClientRect();
        return el.contains(document.elementFromPoint(r.left + 12, r.top + 12));
      }),
    );
  });

  test("Touch icons, optional labels and blocked reasons fit a narrow viewport", async (t) => {
    const { page } = await fixture(t, { touch: true });
    await access(page, "administrator");
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select VMs on this page").check();
    const bar = page.getByRole("group", { name: "VM actions" });
    await bar.getByRole("button", {name:"Show action labels",pressed:false}).tap();
    await bar
      .getByRole("button", { name: "Show action labels", pressed: true })
      .waitFor();
    const trash = bar.getByRole("button", { name: "Review VM deletion" });
    assert.match(await trash.getAttribute("aria-describedby"), /./);
    assert.ok((await trash.boundingBox()).height >= 44);
    await bar.getByRole("button", { name: "More" }).tap();
    const d = page.getByRole("dialog");
    assert.ok(await d.getByRole("button", { name: "Settings" }).isDisabled());
    await d.getByText("Select exactly one virtual machine.").first().waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });
}
