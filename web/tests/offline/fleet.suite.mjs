import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";

export const local = immutable({
  id: "ea-73", label: "Harbour", origin: "https://east.example.test", state: "ready",
  architectures: ["arm64"], readyNodes: 2, nodes: 2, cpuPercent: 68, freeMilliCPU: 2560,
  observedAt: "2026-12-29T01:18:21Z", version: "v1.37.3+k3s1",
});
export const west = immutable({
  ...local, id: "we-41", origin: "https://west.example.test", architectures: ["amd64"],
});
const orchard = immutable({
  id: "or-77", label: "Orchard", origin: "https://orchard.example.test", state: "offline",
  partial: true, message: "The peer did not respond.",
});
export const current = immutable({
  namespace: "lab", namespaceUid: "ns-east", name: "fieldnotes", uid: "east-fieldnotes",
  container: "web", resourceVersion: "42", image: "registry.example.test/fieldnotes:1.7.10",
  ready: 1, replicas: 3, healthy: false,
});
export const candidate = immutable({
  ...current, uid: "west-fieldnotes", namespaceUid: "ns-west",
  image: "registry.example.test/fieldnotes:1.7.11", ready: 3, healthy: true,
});
export const respond = (route, json, status = 200) => route.fulfill({ status, json });
export async function capture(page, file, fullPage = true) {
  const directory = process.env.CLUSTERDESK_M8_CAPTURES;
  if (!directory) return;
  await mkdir(directory, { recursive: true });
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement && document.activeElement.matches(".skip"))
      document.activeElement.blur();
    window.scrollTo({ top: 0, behavior: "instant" });
  });
  await page.screenshot({ path: join(directory, file + ".png"), animations: "disabled", fullPage });
}
export async function openFleet(t, { fixture, base }, options = {}) {
  const { page } = await fixture(t, { touch: options.width === 320 });
  await page.setViewportSize({ width: options.width || 1440, height: 900 });
  await page.emulateMedia({ colorScheme: options.theme || "light", reducedMotion: "reduce" });
  const failed = [];
  const consoleErrors = [];
  page.on("requestfailed", req => {
    if (req.failure()?.errorText === "NS_ERROR_ABORT" && options.expectedAbort?.(req)) return;
    if (req.url().startsWith(base()) && req.failure()?.errorText !== "net::ERR_ABORTED" &&
        !req.url().endsWith("/promotions/apply")) failed.push(req.url());
  });
  page.on("console", message => {
    if (message.type() === "error" &&
        !/^Failed to load resource: (?:net::ERR_FAILED|the server responded with a status of (?:401|403|404|409|503)\b)/.test(message.text()))
      consoleErrors.push(message.text());
  });
  t.after(() => {
    assert.deepEqual(failed, []);
    assert.deepEqual(consoleErrors, []);
  });
  const calls = [];
  await page.route("**/api/v1/fleet/*", async route => {
    const url = new URL(route.request().url());
    calls.push(url);
    const installations = options.installations || (options.localOnly ? [local] : [local, west, orchard]);
    const ids = url.searchParams.get("peers")?.split(",");
    let sites = ids ? installations.filter(site => ids.includes(site.id)) : installations;
    if (options.read) {
      const result = await options.read(url, route, sites);
      if (result === false) return;
      if (result) sites = result;
    }
    if (url.pathname.endsWith("/search")) {
      const q = (url.searchParams.get("q") || "").toLowerCase();
      const ns = url.searchParams.get("namespace");
      const extended = options.apps?.(url) || [];
      sites = sites.map(site => site.state === "offline" || site.state === "denied"
        ? site
        : { ...site,
            applications: (site.id === local.id ? [current, ...extended] : [candidate])
              .filter(app => (!ns || app.namespace === ns) &&
                [app.name, app.uid].some(value => value.toLowerCase().includes(q))),
            cursor: site.id === local.id && extended.length && !url.searchParams.has("cursor") ? "next-local-page" : undefined,
          });
    }
    await respond(route, { localId: local.id, sites, partial: sites.some(site => site.partial) });
  });
  await options.configure?.(page);
  await page.goto(base() + "/#/clusters?namespace=lab");
  return { page, calls };
}

function registerFleetBrowserTests(helpers) {
  test("M8-F16 renders authorized installation identities and independent peer launch", async t => {
    let release;
    const delayed = new Promise(resolve => { release = resolve; });
    const { page, calls } = await openFleet(t, helpers, {
      width: 1440,
      async read(url) {
        if (url.pathname.endsWith("/summary") && url.searchParams.get("peers")?.includes(west.id))
          await delayed;
      },
    });
    try {
      await page.getByText("2.56 cores", { exact: true }).waitFor();
    } finally {
      release();
    }
    await page.getByText("Partial coverage", { exact: true }).waitFor();
    const selectedStyle = await page.getByRole("rowheader").first().evaluate(cell => ({
      background: getComputedStyle(cell).backgroundColor,
      font: getComputedStyle(cell.querySelector("strong")).fontSize,
      edge: getComputedStyle(cell).borderLeftWidth,
    }));
    assert.deepEqual(selectedStyle, { background: "rgba(0, 0, 0, 0)", font: "14px", edge: "1px" });
    await capture(page, "fleet-multiple-desktop-light");
    if (process.env.CLUSTERDESK_M8_CAPTURES) {
      await page.emulateMedia({ colorScheme: "dark" });
      await page.waitForFunction(() => document.documentElement.classList.contains("vm-dark"));
      await capture(page, "fleet-multiple-desktop-dark");
      await page.emulateMedia({ colorScheme: "light" });
    }
    await page.setViewportSize({ width: 5120, height: 1024 });
    const fleet = await page.getByRole("table", { name: "Installations" }).boundingBox();
    assert.ok(fleet?.width > 4500, "Fleet table stretches across the available 5K workspace");
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 5120);
    await capture(page, "fleet-multiple-5k", false);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.getByRole("button", { name: "Inspect Harbour · we-41" }).focus();
    await page.keyboard.press("Enter");
    const remote = page.getByRole("link", { name: "Open peer console" });
    assert.equal(await remote.getAttribute("href"), west.origin + "/#/clusters");
    assert.equal(await remote.getAttribute("rel"), "noopener noreferrer");
    await page.getByRole("button", { name: "Compare fieldnotes · web", exact: true }).click();
    await page.getByRole("heading", { name: "Continue on Harbour" }).waitFor();
    assert.ok(!calls.some(url => url.origin === west.origin));
    await capture(page, "fleet-remote-destination");
  });

  test("M8-F16 isolates late searches and handles a long inventory at 320 pixels", async t => {
    let respondLate, entered;
    const late = new Promise(resolve => { respondLate = resolve; });
    const started = new Promise(resolve => { entered = resolve; });
    const { page } = await openFleet(t, helpers, {
      width: 320, theme: "dark",
      apps: (url) => url.searchParams.has("cursor")
        ? [{ ...current, uid: "last", name: "last-local" }]
        : Array.from({ length: 50 }, (_, n) => ({
          ...current, uid: "app-" + n, name: "long-workload-name-to-check-that-it-wraps-" + n,
        })),
      async read(url, route) {
        if (url.pathname.endsWith("/search") && url.searchParams.get("peers") === west.id) {
          entered();
          await late;
          await respond(route, { localId: local.id, sites: [{ ...west, applications: [
            { ...candidate, name: "stale-remote-app" },
          ] }], partial: false }).catch(() => {});
          return false;
        }
      },
    });
    await page.getByRole("combobox", { name: "Installation view" }).selectOption(west.id);
    await started;
    await page.getByRole("combobox", { name: "Installation view" }).selectOption(local.id);
    respondLate();
    await page.getByRole("button", { name: "Next results" }).click();
    await page.getByText("last-local", { exact: true }).waitFor();
    assert.equal(await page.getByText("stale-remote-app").count(), 0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 320);
    await capture(page, "fleet-mobile-dark");
  });

  test("M8-F16 clears denied projections on refresh and preserves local-only operation", async t => {
    const { page, calls } = await openFleet(t, helpers, { localOnly: true });
    await page.getByRole("heading", { name: "Installations" }).waitFor();
    const detail = page.getByRole("link", { name: "Open fieldnotes deployment" });
    await detail.waitFor();
    assert.equal(new URL(await detail.getAttribute("href"), page.url()).hash,
      "#/workloads?namespace=lab&item=fieldnotes&target=lab&itemKind=Deployment&uid=east-fieldnotes");
    assert.ok(calls.every(url => !url.searchParams.has("peers") || url.searchParams.get("peers") === local.id));
    await capture(page, "fleet-desktop-light");
    await page.route("**/api/v1/fleet/search?*", route => respond(route, {
      localId: local.id, partial: true,
      sites: [{ id: local.id, label: local.label, origin: local.origin, state: "denied", partial: true }],
    }));
    await page.getByRole("button", { name: "Refresh installations" }).click();
    await page.getByText("Access denied", { exact: true }).waitFor();
    assert.equal(await detail.count(), 0);
  });

  test("M8-F16 bounds observations and keeps unobserved peers selectable", async t => {
    const peers = Array.from({ length: 12 }, (_, index) => ({
      ...west,
      id: "peer-" + index,
      label: "Lab " + index,
      origin: "https://peer-" + index + ".example.test",
      state: index === 11 ? "changed" : "ready",
    }));
    const { page, calls } = await openFleet(t, helpers, { installations: [local, ...peers] });
    await page.getByText("Observations cover the first 10 peers.", { exact: false }).waitFor();
    await page.getByRole("tab", { name: "Clusters", exact: true }).focus();
    await page.keyboard.press("ArrowRight");
    assert.equal(await page.getByRole("tab", { name: "Compare" }).getAttribute("aria-selected"), "true");
    await page.getByRole("combobox", { name: "Installation view" }).selectOption("peer-11");
    await page.getByRole("heading", { name: "Lab 11", exact: true }).waitFor();
    await page.getByText("Identity or protocol changed", { exact: true }).first().waitFor();
    assert.equal(await page.getByRole("link", { name: "Open peer console" }).count(), 0);
    assert.ok(calls.some(url => url.searchParams.get("peers") === "peer-11"));
    assert.ok(calls.every(url => (url.searchParams.get("peers") || "").split(",").length <= 10));
  });
}

export default function register() {
  registerFleetBrowserTests({ fixture, base: () => base });
}
