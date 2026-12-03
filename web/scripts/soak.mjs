// Run only against the synthetic API fixture via a loopback port forward.
import { chromium } from "playwright-core";
import { performance } from "node:perf_hooks";
import { setTimeout as delay } from "node:timers/promises";
const port = Number(process.argv[2]),
  seconds = Number(process.argv[3] || 1800);
const base = "http://127.0.0.1:" + port;
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN,
  headless: true,
});
const latencies = [],
  firstViews = [],
  failures = [],
  pages = [];
try {
  for (let i = 0; i < 5; i++) {
    const page = await browser.newPage({
      extraHTTPHeaders: { Authorization: "Bearer fixture-" + i },
    });
    page.on("pageerror", (error) => failures.push(error.message));
    page.on("response", (response) => {
      if (!response.url().includes("/api/v1/inventory")) return;
      if (!response.ok()) failures.push("inventory " + response.status());
      void response.finished().then(() => {
        const t = response.request().timing();
        if (t.responseEnd >= 0) latencies.push(t.responseEnd);
      });
    });
    const start = performance.now();
    await page.goto(base + "/#/vms");
    await page.getByText("100 of 100 visible resources").waitFor();
    firstViews.push(Math.round(performance.now() - start));
    pages.push(page);
  }
  console.log(JSON.stringify({ firstViews }));
  const deadline = performance.now() + seconds * 1000;
  while (performance.now() < deadline) {
    await delay(Math.min(30000, deadline - performance.now()));
    for (const page of pages) {
      if (!(await page.getByText("100 of 100 visible resources").isVisible()))
        throw Error("Inventory unavailable");
    }
    if (failures.length) throw Error(failures.join(", "));
  }
  const warm = latencies.slice(5).sort((a, b) => a - b);
  if (!warm.length) throw Error("No refreshed inventories");
  console.log(
    JSON.stringify({
      seconds,
      sessions: pages.length,
      requests: warm.length,
      p50ms: warm[Math.ceil(warm.length * 0.5) - 1],
      p95ms: warm[Math.ceil(warm.length * 0.95) - 1],
    }),
  );
} finally {
  await browser.close();
}
