import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";
import { existsSync } from "node:fs";

const output = new URL("../../cmd/deskapp/preview/dist/", import.meta.url);
const origin = "http://127.0.0.1:7073";
const state = (revision) => ({
  revision,
  manifest: {
    name: "lab-sources",
    version: "1.0.0",
    apiVersion: "clusterdesk.local/v2",
    resources: [
      {
        kind: "GitRepository",
        group: "source.toolkit.fluxcd.io",
        version: "v1",
        resource: "gitrepositories",
        columns: { Interval: "spec.interval", Ready: "condition.Ready" },
      },
      {
        kind: "OCIRepository",
        group: "source.toolkit.fluxcd.io",
        version: "v1",
        resource: "ocirepositories",
        columns: { Interval: "spec.interval", Ready: "condition.Ready" },
      },
    ],
  },
  result: {
    module: "lab-sources",
    warnings: [],
    items: ["GitRepository", "OCIRepository"].map((kind, i) => ({
      kind,
      name: i ? "example-2" : "example-1",
      namespace: "lab",
      detail: "Interval 5m",
      status: i ? "Not ready" : "Ready",
      fields: { Interval: "5m", Ready: i ? "False" : "True" },
    })),
  },
});

test("local viewer shares table controls and recovers from invalid drafts without contacting a cluster", async (t) => {
  const html = await readFile(new URL("developer.html", output));
  const chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  const browser = await chromium.launch({
    executablePath:
      process.env.CHROME_BIN || (existsSync(chrome) ? chrome : undefined),
  });
  t.after(() => browser.close());
  const page = await browser.newPage({
    viewport: { width: 1280, height: 820 },
    colorScheme: "light",
  });
  page.setDefaultTimeout(6000);
  const errors = [],
    outside = [];
  let sample = state("one"),
    reads = 0,
    cacheHits = 0;
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", async (r) => {
    const u = new URL(r.request().url()),
      path = u.pathname;
    if (u.origin === origin && path === "/")
      return r.fulfill({ contentType: "text/html", body: html });
    if (u.origin === origin && path === "/__deskapp/preview") {
      reads++;
      const etag = '"' + sample.revision + '"';
      if (r.request().headers()["if-none-match"] === etag) {
        cacheHits++;
        return r.fulfill({ status: 304 });
      }
      return r.fulfill({ json: sample, headers: { etag } });
    }
    if (u.origin === origin && /^\/assets\/[\w.-]+\.(js|css)$/.test(path))
      return r.fulfill({
        contentType: path.endsWith(".js") ? "text/javascript" : "text/css",
        body: await readFile(new URL(path.slice(1), output)),
      });
    outside.push(path);
    return r.abort();
  });
  await page.goto(origin);
  const first = page.getByRole("button", { name: "example-1", exact: true });
  await first.waitFor();
  const shot = async (label) => {
    if (process.env.SCREENSHOTS)
      await page.screenshot({
        path: process.env.SCREENSHOTS + "/" + label + ".png",
        fullPage: true,
      });
  };
  const fits = async () =>
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  await fits();
  await shot("desktop");
  await page.getByLabel("Filter kind").selectOption("OCIRepository");
  assert.equal(await first.count(), 0);
  await page.getByLabel("Filter kind").selectOption("");
  await page
    .getByRole("button", { name: "Sort by Resource", exact: true })
    .click();
  await page.setViewportSize({ width: 390, height: 844 });
  await fits();
  await shot("phone-light");
  await page.getByLabel("Preview palette").selectOption("neon-circuit");
  await page.locator("html[data-theme=neon-circuit]").waitFor();
  await fits();
  await page.setViewportSize({ width: 1280, height: 820 });
  await page.waitForResponse((r) => r.status() === 304);
  assert(cacheHits > 0);
  const search = page.getByLabel("Search resources");
  await search.fill("oci");
  assert.equal(await first.count(), 0);
  await search.fill("");
  await first.focus();
  await page.keyboard.press("Enter");
  await page.getByRole("dialog").waitFor();
  await page.keyboard.press("Escape");
  await page.getByLabel("Theme", { exact: true }).selectOption("dark");
  await fits();
  await shot("desktop-dark");
  await page.setViewportSize({ width: 390, height: 844 });
  await fits();
  await shot("phone");
  assert(
    await page.evaluate(() =>
      document.documentElement.classList.contains("vm-dark"),
    ),
  );
  await page.getByRole("button", { name: "Permissions", exact: true }).click();
  await page
    .getByText("gitrepositories.source.toolkit.fluxcd.io", { exact: true })
    .waitFor();
  await fits();
  await shot("permissions");
  await page.getByRole("button", { name: "Resources", exact: true }).click();
  for (const [value, copy] of Object.entries({
    denied: "Access denied",
    missing: "API unavailable",
    partial: "Partial results",
    offline: "Connection lost",
    stale: "Outdated data",
    empty: "No resources visible in this scope.",
  })) {
    await page.getByLabel("Scenario", { exact: true }).selectOption(value);
    await (
      value === "empty"
        ? page.getByText(copy, { exact: true })
        : page.locator(".dev-warning").getByText(copy, { exact: true })
    )
      .first()
      .waitFor();
    if (value !== "partial" && value !== "stale")
      assert.equal(await first.count(), 0);
    await fits();
  }
  await page.getByLabel("Scenario", { exact: true }).selectOption("samples");
  await first.waitFor();
  sample = { error: "samples.json failed validation", revision: "two" };
  await page.getByText(sample.error).waitFor();
  assert.equal(await first.count(), 0);
  sample = state("three");
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await first.waitFor();
  assert(reads >= 3);
  assert.deepEqual(errors, []);
  assert.deepEqual(outside, []);
});
