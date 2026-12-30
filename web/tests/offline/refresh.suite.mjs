import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { networkFixture } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("dashboard reuses formatted search text until the host snapshot changes", async (t) => {
    const { page, nodes } = await fixture(t);
    // Count projection of a value outside the visible page, independent of timing.
    await page.addInitScript(() => {
      window.projections = 0;
      const proto = Intl.NumberFormat.prototype;
      const getter = Object.getOwnPropertyDescriptor(proto, "format").get;
      Object.defineProperty(proto, "format", {
        get() {
          const format = getter.call(this);
          return (value) => {
            if (value === 0.123456) window.projections++;
            return format(value);
          };
        },
      });
    });
    for (let i = 1; i < 5000; i++)
      nodes.push({ ...nodes[0], name: "host-" + i, cpuUsedCores: 0.123456, memoryUsedGiB: 1 });
    await page.goto(base);
    const search = page.getByLabel("Search dashboard hosts");
    await search.fill("missing");
    const projected = await page.evaluate(() => window.projections);
    assert.ok(projected >= 4999);
    await search.fill("missing again");
    assert.equal(await page.evaluate(() => window.projections), projected);
    nodes[1].name = "missing again";
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByRole("button", { name: "missing again", exact: true }).waitFor();
  });

  for (const queued of [false,true]) test("returning online schedules one full inventory read with queued events " + queued, async t => {
    const {page} = await fixture(t);
    await page.goto(base + "/#/dashboard");
    await page.getByRole("heading", {name:"Dashboard", exact:true}).first().waitFor();
    await page.waitForLoadState("networkidle");
    const reads = [];
    page.on("request", r => {
      const u = new URL(r.url());
      if (u.pathname === "/api/v1/inventory") reads.push(u.searchParams.get("section"));
    });
    await page.clock.install();
    await page.evaluate(queued => {
      Object.defineProperty(navigator, "onLine", { configurable:true, value:queued });
      window.dispatchEvent(new Event("offline"));
      Object.defineProperty(navigator, "onLine", { configurable:true, value:true });
      window.dispatchEvent(new Event("online"));
      window.dispatchEvent(new Event("online"));
    }, queued);
    await page.clock.runFor(10);
    await page.waitForTimeout(100);
    assert.deepEqual(reads, [null]);
    await page.clock.runFor(1000);
    assert.equal(reads.length, 1);
  });

  test("pending certificate polling leaves consumer inventory on demand", async t => {
    const {page, certificate, reply} = await networkFixture(t);
    await page.clock.install();
    await reply("namespaces/lab/certificates/leaf", {...certificate, status:"pending"});
    const views = [];
    await page.route("**/pki/certificates/leaf/trace?*", r => {
      views.push(new URL(r.request().url()).searchParams.get("view"));
      return r.fulfill({json:{items:[], warnings:[]}});
    });
    await page.goto(base + "/#/certificates?namespace=lab&scope=lab&certificate=leaf&view=issuance");
    const details = page.getByRole("navigation", {name:"Certificate details"});
    await details.waitFor();
    await page.waitForLoadState("networkidle");
    const progress = page.waitForResponse(r => r.url().includes("trace?"));
    await page.clock.fastForward(8100);
    await progress;
    assert.deepEqual(views, ["issuance","issuance"]);
    await details.getByRole("link", {name:"Consumers"}).click();
    await page.getByText("No visible consumer references.").waitFor();
    const status = page.waitForResponse(r => r.url().endsWith("/certificates/leaf"));
    await page.clock.fastForward(8100);
    await status;
    await page.waitForLoadState("networkidle");
    assert.deepEqual(views, ["issuance","issuance",null]);
  });
}
