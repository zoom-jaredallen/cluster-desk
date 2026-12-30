import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  for (const status of ["Starting", "CrashLoopBackOff"]) {
    test(`operator can cancel or confirm stopping a VM in ${status}`, async (t) => {
      const { page, calls, vms } = await fixture(t);
      vms[0].status = status;
      await page.goto(base + "/#/vms?namespace=lab");
      await page.getByRole("button", { name: "pi-vm", exact: true }).click();
      await vmTab(page, "Settings");
      const panel = page.locator(".vm-detail");
      assert.equal(
        await panel.getByRole("button", { name: "Open serial" }).count(),
        0,
      );
      const stop = panel.getByRole("button", { name: "Stop", exact: true });
      const requests = () => calls.filter((c) => c.path.endsWith("/stop"));
      await stop.click();
      await page.getByRole("button", { name: "Cancel" }).click();
      assert.equal(requests().length, 0);
      await stop.click();
      const reads = [];
      page.on("request", r => {
        if (r.method() === "GET" && /\/(session|capabilities|inventory)$/.test(new URL(r.url()).pathname))
          reads.push(new URL(r.url()).pathname);
      });
      const refreshed = page.waitForResponse(r => new URL(r.url()).pathname === "/api/v1/inventory");
      await page.getByRole("button", { name: "Stop 1 VM" }).click();
      await refreshed;
      assert.deepEqual(reads, ["/api/v1/inventory"]);
      await page.getByText("Accepted", { exact: true }).waitFor();
      assert.equal(requests().length, 1);
      assert.equal(requests()[0].path, "/api/v1/namespaces/lab/vms/pi-vm/stop");
      assert.equal(requests()[0].method, "POST");
    });
  }

  test("scope and placement use live fields and expose missing telemetry", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base);
    await page.getByRole("button", { name: "pi5" }).waitFor();
    assert.equal(await page.getByText("Unavailable", { exact: true }).count(), 2);
    await page.getByRole("link", { name: "Virtual machines" }).click();
    await page.getByRole("button", { name: "Filters", exact: true }).click();
    await page.getByLabel("Host architecture filter").selectOption("arm64");
    assert.equal(await page.locator("tbody tr").count(), 1);
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    const panel = page.getByRole("article", { name: "root", exact: true });
    await vmTab(page, "Hardware");
    await page
      .locator(".vm-detail")
      .getByRole("button", { name: "root" })
      .click();
    assert.match(await panel.innerText(), /24 GiB/);
    await panel.getByRole("link", { name: "pi-vm" }).click();
    await vmTab(page, "Console");
    await page
      .locator(".vm-detail")
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    assert.match(
      await page
        .locator(".vm-detail")
        .getByRole("link", { name: "Graphical console" })
        .getAttribute("href"),
      /mode=vnc&uid=vm-running&instanceUID=running-boot/,
    );
    await page
      .locator(".vm-detail")
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "All namespaces" }).click();
    await page.getByRole("searchbox", { name: "Search namespaces" }).fill("lab");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "lab", exact: true })
      .click();
    assert.match(page.url(), /namespace=lab/);
    await page.goto(base + "/#/module/custom-widget");
    await page.getByRole("button", { name: "example" }).waitFor();
    await page.getByRole("link", { name: "Marketplace" }).click();
    await page.getByRole("button", { name: "View package" }).click();
    await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
    await page.getByText("main@sha1:abc").waitFor();
    assert.equal(await page.getByText("Download GitOps manifest").count(), 0);
    await page.getByRole("button", { name: "Open resource module" }).click();
    assert.match(page.url(), /gitops/);
  });
}
