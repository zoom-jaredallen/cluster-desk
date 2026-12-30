import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("performance history exposes units, window controls and mobile layout", async (t) => {
    const { page } = await fixture(t, { writable: false });
    await page.clock.install();
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto(base);
    const charts = page.getByRole("region", { name: "Cluster performance" });
    await charts.getByText(/1 sample/).waitFor();
    assert.equal(await charts.locator(".trend-grid").count(),0)
    await page.clock.fastForward(60000)
    await page.getByRole("button",{name:"Refresh",exact:true}).click()
    await charts.getByText(/2 samples/).waitFor()
    await charts.getByLabel("History range").selectOption("60");
    assert.equal(
      (await charts.locator("svg[aria-hidden=true]").count()) >= 3,
      true,
    );
    assert.equal(
      await charts.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    await charts
      .getByText("Requested storage", { exact: false })
      .first()
      .waitFor();
  });

  test("history follows observed samples and clears on scope changes", async (t) => {
    const { page } = await fixture(t);
    let i = 0;
    await page.route(/\/inventory(?:\?|$)/, (r) =>
      r.fulfill({
        json: {
          nodes: [
            {
              name: "edge",
              arch: "arm64",
              cpuCores: 4,
              memoryGiB: 8,
              cpuUsedCores: 1 + Math.sin(++i) * 0.5,
              memoryUsedGiB: 3 + i / 18,
            },
          ],
          vms: [],
          disks: [],
          warnings: [],
          boundStorage: [{ class: "local", claims: 3, requestedGiB: 20 }],
        },
      }),
    );
    // Fix only Date. Advancing all timers also fires background refreshes,
    // which can straddle the 15-second sample buckets on a busy runner.
    const start = Date.UTC(2026, 0, 1, 12, 0, 5);
    await page.clock.setFixedTime(start);
    await page.goto(base);
    const charts = page.getByRole("region", { name: "Cluster performance" });
    await charts.getByText(/1 sample/).waitFor();
    for (let n = 0; n < 6; n++) {
      await page.clock.setFixedTime(start + (n + 1) * 60000);
      await page.getByRole("button", { name: "Refresh", exact: true }).click();
      await charts.getByText(new RegExp(n + 2 + " samples")).waitFor();
    }
    assert.equal(await charts.locator("polyline").count(), 3);
    await charts.getByRole("slider").press("Home");
    await charts.getByText(/Selected/).waitFor();
    await charts.getByRole("button", { name: "Latest sample" }).click();
    if (process.env.DESK_HISTORY_SCREENSHOT)
      await page.screenshot({ path: process.env.DESK_HISTORY_SCREENSHOT });
    await page.goto(base + "/#/dashboard?namespace=lab");
    await charts.getByText(/1 sample/).waitFor();
    assert.equal(await charts.locator("polyline").count(), 0);
  });

  test("resource history preserves pod identity and exposes gaps at phone width", async (t) => {
    const { page } = await storageFixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    const pod = "api-worker-" + "a".repeat(47);
    const calls = [];
    await page.route("**/api/v1/operations/resource-history?*", (route) => {
      const search = new URL(route.request().url()).searchParams;
      calls.push(Object.fromEntries(search));
      if (search.get("window") === "7d") {
        return route.fulfill({
          json: {
            scope: "pod",
            namespace: "lab",
            name: pod,
            uid: "current-pod",
            state: "noSamples",
            window: "7d",
            start: "2026-11-28T02:00:00Z",
            end: "2026-12-05T02:00:00Z",
            stepSeconds: 1800,
            generatedAt: "2026-12-05T02:00:20Z",
            currentState: "missing",
            series: [],
          },
        });
      }
      return route.fulfill({
        json: {
          scope: "pod",
          namespace: "lab",
          name: pod,
          uid: "current-pod",
          state: "partial",
          window: "1h",
          start: "2026-12-05T01:00:00Z",
          end: "2026-12-05T02:00:00Z",
          stepSeconds: 30,
          generatedAt: "2026-12-05T02:00:20Z",
          currentState: "available",
          current: {
            timestamp: "2026-12-05T02:00:00Z",
            cpu: 0.125,
            memory: 50331648,
          },
          capacity: {
            basis: "podResources",
            cpuRequest: 0.5,
            memoryRequest: 67108864,
            memoryLimit: 134217728,
          },
          series: [
            {
              metric: "cpu",
              unit: "cores",
              state: "available",
              samples: [
                { timestamp: "2026-12-05T01:59:00Z", value: 0 },
                { timestamp: "2026-12-05T02:00:00Z", value: 0.125 },
              ],
            },
            {
              metric: "memory",
              unit: "bytes",
              state: "unavailable",
              samples: [],
            },
          ],
        },
      });
    });
    await page.goto(
      base +
        "/#/monitoring?namespace=other&scope=lab&pod=" +
        pod +
        "&uid=current-pod",
    );
    await page
      .getByText("Some historical readings are missing or unavailable.")
      .waitFor();
    await page.getByText("128 MiB", { exact: true }).waitFor();
    await page.getByText("119 of 121 intervals have no sample.").waitFor();
    assert.equal(await page.locator("main h1").innerText(), pod);
    const cursor = page.getByRole("slider", { name: "Sample time" });
    await cursor.press("ArrowLeft");
    assert.match(await cursor.getAttribute("aria-valuetext"), /CPU usage.*No sample/);
    await cursor.press("ArrowLeft");
    assert.match(await cursor.getAttribute("aria-valuetext"), /CPU usage.*0 cores/);
    assert.equal(calls.length, 1);
    const expander = page.getByText("View cpu usage samples", { exact: true });
    await expander.focus();
    await expander.press("Enter");
    const table = page.getByRole("table", { name: "CPU usage samples" });
    await table.getByText("0 cores", { exact: true }).waitFor();
    await table.getByText("No sample", { exact: true }).first().waitFor();
    assert.equal(
      await page
        .getByRole("link", { name: "Pod logs", exact: true })
        .getAttribute("href"),
      "#/logs?scope=lab&pod=" + pod + "&uid=current-pod&namespace=other",
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
    );
    await page.getByLabel("Time range").selectOption("7d");
    await page
      .getByText("No historical samples are available for this time range.")
      .waitFor();
    assert.equal(
      await page.getByRole("table", { name: "CPU usage samples" }).count(),
      0,
    );
    for (const call of calls) {
      assert.equal(call.namespace, "lab");
      assert.equal(call.uid, "current-pod");
      assert.equal(call.pod, pod);
    }
    assert.deepEqual(
      [...new Set(calls.map((call) => call.window))],
      ["1h", "7d"],
    );
  });

  test("resource history keeps current readings when Prometheus is disabled and clears stale links", async (t) => {
    const { page } = await storageFixture(t);
    await page.route("**/api/v1/operations/resource-history?*", (route) => {
      const search = new URL(route.request().url()).searchParams;
      if (search.has("pod")) {
        return route.fulfill({
          status: 409,
          json: { message: "fixture private upstream detail" },
        });
      }
      return route.fulfill({
        json: {
          scope: "node",
          name: "worker.arm",
          uid: "node-live",
          state: "disabled",
          window: "1h",
          start: "2026-12-05T01:00:00Z",
          end: "2026-12-05T02:00:00Z",
          stepSeconds: 30,
          generatedAt: "2026-12-05T02:00:00Z",
          currentState: "available",
          current: {
            timestamp: "2026-12-05T01:59:40Z",
            cpu: 0.7,
            memory: 1073741824,
          },
          capacity: {
            basis: "nodeAllocatable",
            cpu: 4,
            memory: 4294967296,
            ephemeralStorage: 10737418240,
          },
          series: [],
        },
      });
    });
    await page.goto(base + "/#/monitoring?node=worker.arm");
    await page.getByText("Prometheus history is not configured.").waitFor();
    await page.getByText("4 cores", { exact: true }).waitFor();
    await page.getByRole("link", { name: "Dashboard session history" }).waitFor();
    await page.evaluate(() => {
      location.hash = "#/monitoring?scope=lab&pod=demo&uid=old";
    });
    await page
      .getByRole("alert")
      .filter({
        hasText: "The resource identity changed. Reopen it from the inventory.",
      })
      .waitFor();
    assert.equal(await page.getByText("4 cores", { exact: true }).count(), 0);
    assert.equal(
      await page.getByText("fixture private upstream detail").count(),
      0,
    );
  });
}
