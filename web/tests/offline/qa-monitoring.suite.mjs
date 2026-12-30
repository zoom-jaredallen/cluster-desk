import { immutable } from "../fixtures/immutable.mjs";
import { base, newContext } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

function monitoringTests(newContext, base) {
  const inventory = "/api/v1/inventory";
  const history = "/api/v1/operations/resource-history";
  const diagnostics = "/api/v1/operations/pods/queued";
  const startClock = "2026-12-27T05:00:20Z";
  const currentStamp = "2026-12-27T05:00:00Z";
  const account = immutable({ mode: "local", authenticated: true, writable: true, clusterName: "QA only" });
  const button = (page, name) => page.getByRole("button", { name, exact: true });
  const seen = (page, value) => page.getByText(value, { exact: true });
  const session = (page) => page.getByRole("region", { name: "Cluster performance", exact: true });
  async function fixture(t, hash, reply, { clock = false, events = false } = {}) {
    const context = await newContext(t, { viewport: { width: 1440, height: 900 }, serviceWorkers: "block" });
    const errors = [];
    const calls = [];
    t.after(async () => {
      assert.deepEqual(errors, []);
    });
    if (events) await context.addInitScript(() => {
      window.EventSource = class extends EventTarget {
        constructor(url) {
          super();
          if (url.includes("/api/v1/events")) window.qaInventoryStream = this;
        }
        close() {}
      };
    });
    await context.route("**/*", (route) => {
      const request = route.request();
      const url = new URL(request.url());
      if (url.origin !== base() || request.method() !== "GET") {
        errors.push("Unexpected operation " + request.method() + " " + url.origin);
        return route.abort();
      }
      const send = (json, status = 200) => route.fulfill({ status, json });
      if (url.pathname === "/api/v1/session") return send(account);
      if (url.pathname === "/api/v1/capabilities") return send({ modules: ["workloads", "gitops"] });
      if ([history, inventory, diagnostics].includes(url.pathname)) {
        const query = Object.fromEntries(url.searchParams);
        calls.push({ path: url.pathname, query });
        return reply({ route, query, send, calls });
      }
      return route.continue();
    });
    const page = await context.newPage();
    page.setDefaultTimeout(3500);
    page.on("pageerror", (error) => errors.push(error.message));
    if (clock) await page.clock.install({ time: new Date(startClock) });
    await page.goto(base() + hash);
    return { page, calls };
  }

  function snapshot(cpu, claims = 1) {
    return {
      nodes: cpu === undefined ? [] : [{
        name: "qa-node", arch: "arm64", cpuCores: 4, memoryGiB: 8, cpuUsedCores: cpu, memoryUsedGiB: 2,
      }],
      vms: [], disks: [], warnings: [],
      boundStorage: [{ class: "local-path", claims, requestedGiB: claims }],
    };
  }

  function report(window = "1h", overrides = {}) {
    const windows = { "1h": [60, 30], "6h": [360, 60], "7d": [10080, 1800] };
    const [minutes, stepSeconds] = windows[window];
    return {
      scope: "pod", namespace: "lab", name: "queued", uid: "queued-uid", window,
      state: "available", currentState: "available",
      start: new Date(Date.parse(currentStamp) - minutes * 60_000).toISOString(),
      end: currentStamp, stepSeconds, generatedAt: startClock,
      current: { timestamp: currentStamp, cpu: 0.7, memory: 50 * 1024 * 1024 },
      capacity: { basis: "podResources", cpuRequest: 0.5, memoryLimit: 128 * 1024 * 1024 },
      series: [{ metric: "cpu", unit: "cores", state: "available", samples: [{ timestamp: currentStamp, value: 0 }] }],
      ...overrides,
    };
  }
  const podHistory = "/#/monitoring?namespace=other&scope=lab&pod=queued&uid=queued-uid";
  test("CD-BUG-0029 Monitoring marks aged readings as a snapshot or updates their displayed age", async (t) => {
    const { page, calls } = await fixture(t, podHistory, ({ send }) => send(report()), { clock: true });
    const capacity = page.getByRole("region", { name: "queued capacity", exact: true });
    const chartAge = page.locator(".history-latest time").first();
    await seen(capacity, "20 sec old").waitFor();
    await page.clock.fastForward(181_000);
    const current = await capacity.innerText();
    const latest = await chartAge.locator("..").innerText();
    const latestAge = await chartAge.innerText();
    const now = await page.evaluate(() => Date.now());
    const snapshotLabel = /\bas of\b|\bat the last read\b|\bat time of retrieval\b/i;
    const frozen = {
      current: current.includes("20 sec old") && !snapshotLabel.test(current),
      latest: latestAge === "20 sec old" && !snapshotLabel.test(latest),
    };
    assert.deepEqual(frozen, { current: false, latest: false },
      "An open Monitoring page must not keep displaying a frozen relative age as current");
  });

  test("CD-BUG-0027 a disk-only dashboard update adds no new CPU or memory observations", async (t) => {
    const { page, calls } = await fixture(t, "/#/dashboard", ({ query, send }) =>
      send(query.section === "disks" ? snapshot(undefined, 2) : snapshot(0.7)), { clock: true, events: true });
    await seen(page, "qa-node").first().waitFor();
    await page.waitForFunction(() => !!window.qaInventoryStream);
    await session(page).getByText(/1 sample/).waitFor();
    await page.clock.fastForward(16_000);
    await page.evaluate(() => window.qaInventoryStream.dispatchEvent(new MessageEvent("invalidate", {
      data: JSON.stringify({ resources: ["disks"] }),
    })));
    await page.clock.fastForward(800);
    const claims = page.getByRole("table", { name: "storage classes", exact: true });
    await seen(claims, "2").waitFor();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    const cpu = session(page).locator(".trend").filter({ hasText: "Node CPU" });
    const memory = session(page).locator(".trend").filter({ hasText: "Node memory" });
    const invented = { cpu: await cpu.locator("polyline").count(), memory: await memory.locator("polyline").count() };
    assert.deepEqual(calls.map(({ query }) => query.section), [undefined, "disks"]);
    assert.deepEqual(invented, { cpu: 0, memory: 0 }, "A disk-only response must not invent another host reading");
  });

  test("CD-BUG-0028 dashboard session history survives a transient inventory gateway failure", async (t) => {
    let interrupted = false;
    const { page, calls } = await fixture(t, "/#/dashboard", ({ send, calls }) =>
      interrupted ? send({ message: "Temporary gateway outage." }, 502) : send(snapshot(calls.length / 10)),
    { clock: true, events: true });
    await session(page).getByText(/1 sample/).waitFor();
    await page.clock.fastForward(16_000);
    await button(page, "Refresh").click();
    await seen(session(page), "Session history").waitFor();
    interrupted = true;
    await page.clock.fastForward(16_000);
    await button(page, "Refresh").click();
    await page.getByRole("alert").filter({ hasText: "Temporary gateway outage." }).waitFor();
    interrupted = false;
    await page.clock.fastForward(16_000);
    await button(page, "Retry").click();
    await seen(page, "qa-node").first().waitFor();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    const historyVisible = await seen(session(page), "Session history").isVisible();
    assert.equal(calls.length, 4);
    assert.equal(historyVisible, true, "Keep earlier observations in the same session and show a gap for the interrupted read");
  });
}

export default function register() {
  monitoringTests(newContext, () => base);
}
