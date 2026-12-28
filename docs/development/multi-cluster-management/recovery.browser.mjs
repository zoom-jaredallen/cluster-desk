// Run with mise exec -- node docs/development/multi-cluster-management/recovery.browser.mjs
import { chromium } from "../../../web/node_modules/playwright-core/index.mjs";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { mkdir } from "node:fs/promises";
const chrome = await chromium.launch({ channel: "chrome" });
const save = fileURLToPath(new URL("../../../bin/m8/", import.meta.url));
await mkdir(save, { recursive: true });
let layouts = 0,
  cases = 0;
const errors = [];
const url = (key, mode = "normal", dark = false) =>
  new URL(key + ".html?case=" + mode + (dark ? "&dark" : ""), import.meta.url).href;
const page = async (options = {}) => {
  const p = await chrome.newPage(options);
  p.setDefaultTimeout(2800);
  p.on("pageerror", (e) => {
    console.log(e.message);
    errors.push(e.message);
  });
  p.on("requestfailed", (r) => errors.push(r.url()));
  p.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  await p.route(/^https?:/, (r) => {
    errors.push(r.request().url());
    return r.abort();
  });
  return p;
};
const click = async (p, k) =>
  p
    .locator(
      ((await p.locator("dialog[open]").count()) ? "dialog[open] " : "") + '[data-do="' + k + '"]:visible',
    )
    .first()
    .click();
const visible = async (p, t) => p.getByText(t, { exact: false }).first().waitFor();
async function check(p, key) {
  const bad = await p.evaluate(() => {
    const items = [];
    if (document.documentElement.scrollWidth > innerWidth + 1) items.push("page");
    for (const el of document.querySelectorAll(
      "main :is(button,select,input,.panel,table,th,td),header button,footer button,dialog[open] button",
    )) {
      const r = el.getBoundingClientRect();
      if (
        r.width &&
        (r.x < -1 || r.right > innerWidth + 1 || el.scrollWidth > el.clientWidth + 3) &&
        !el.closest(".sections")
      )
        items.push([el.tagName, el.textContent.slice(0, 17), [r.x, r.width], el.scrollWidth]);
    }
    return items;
  });
  if (bad.length) errors.push([key, bad]);
  layouts++;
}
const open = async (p, mode, dark) => p.goto(url("recovery", mode, dark));
async function accept(p) {
  await click(p, "login");
  await check(p, "review");
  await p.fill("#confirm", "WE-41/garden");
  assert(await p.locator('[data-do="submit"]').isDisabled());
  await p.fill("#confirm", "EA-73/garden");
  await click(p, "submit");
}
async function verify(p, http, id, v) {
  await click(p, "advance");
  await visible(p, "3 of 3 Pods ready");
  await click(p, "advance");
  assert.equal(await p.evaluate(() => document.activeElement.id), "result");
  const message = await p.locator("#announce").textContent();
  for (const term of [id, v, "EA-73/garden", "HTTP " + http]) assert(message.includes(term), message);
  await check(p, "result " + http);
}
try {
  if (process.env.M8_PREVIEWS) {
    const shot = await page({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 0.5 });
    await open(shot);
    await shot.screenshot({ path: fileURLToPath(new URL("recovery.png", import.meta.url)) });
    await shot.close();
  }
  for (const [width, height] of [
    [320, 575],
    [640, 410],
    [430, 900],
    [1366, 768],
    [1920, 1080],
    [2560, 1440],
    [3440, 1440],
    [3840, 2160],
  ]) {
    const touch = width <= 640;
    const sample = await page({
      viewport: { width, height },
      hasTouch: touch,
      deviceScaleFactor: width === 2560 ? 2 : 1,
    });
    for (const dark of [false, true]) {
      await open(sample, "normal", dark);
      await check(sample, "extended " + width);
      if (touch) {
        await sample.locator('[data-do="review"]').tap();
        await accept(sample);
        assert(
          await sample.locator('[data-do="advance"]').evaluate((el) => {
            const box = el.getBoundingClientRect();
            return box.top >= 0 && box.bottom <= innerHeight;
          }),
        );
        await verify(sample, 200, "P-844", "1.7.11");
        cases++;
      }
    }
    await sample.close();
  }
  const p = await page();
  for (const width of [320, 390, 768, 1024, 1440, 2560, 5120])
    for (const dark of [false, true]) {
      await p.setViewportSize({
        width,
        height: width <= 390 ? 844 : width <= 1024 ? 920 : Math.round(width * 0.625),
      });
      await open(p, "failure", dark);
      await check(p, "initial " + width);
      if ([390, 1440].includes(width))
        await p.screenshot({ path: save + "recovery" + width + (dark ? "-dark" : "") + ".png" });
      await p.selectOption("#version", "1.7.12");
      assert(await p.locator('[data-do="review"]').isDisabled());
      assert(
        await p.locator("#compat").evaluate((el) => {
          const box = el.getBoundingClientRect();
          return box.top >= 0 && box.bottom <= innerHeight;
        }),
      );
      await p.selectOption("#version", "1.7.11");
      await p.locator("summary").first().click();
      await p.selectOption("#binding", "");
      assert(await p.locator('[data-do="review"]').isDisabled());
      await click(p, "restore");
      assert(await p.locator('[data-do="review"]').isEnabled());
      await click(p, "review");
      await click(p, "login");
      assert((await p.locator("dialog").innerText()).includes("east-auth"));
      await click(p, "edit");
      await click(p, "promote");
      await p.selectOption("#binding", "east-auth");
      await click(p, "review");
      await accept(p);
      await verify(p, 503, "P-844", "1.7.11");
      await click(p, "reverse");
      await accept(p);
      await verify(p, 200, "P-845", "1.7.9");
      for (const [k, text] of [
        ["P-844", "503"],
        ["P-845", "200"],
      ]) {
        await click(p, k);
        assert((await p.locator("dialog").innerText()).includes("HTTP " + text));
        await p.keyboard.press("Escape");
        await p.locator("dialog").waitFor({ state: "hidden" });
      }
      cases++;
    }
  for (const width of [390, 1440]) {
    await p.setViewportSize({ width, height: 844 });
    for (const mode of ["normal", "git", "lost", "source", "viewer", "revoked", "changed", "platform"]) {
      await open(p, mode, width === 390);
      await check(p, mode + " " + width);
      await p.keyboard.press("Tab");
      assert.equal(await p.evaluate(() => document.activeElement.dataset.do), "skip");
      await p.keyboard.press("Enter");
      assert.equal(
        await p.evaluate(() => document.activeElement.id),
        ["revoked", "changed"].includes(mode) ? "blocked" : "version",
      );
      if (!["revoked", "changed"].includes(mode)) {
        await p.getByRole("combobox", { name: "From West · WE-41 · Proposed release" }).waitFor();
        await p.locator("#version").press("Tab");
      }
      await p.keyboard.press("/");
      assert.equal(await p.evaluate(() => document.activeElement.id), "filter");
      await p.fill("#filter", "EA-73");
      if (mode === "revoked" || mode === "changed") {
        assert(!(await p.locator("body").innerText()).includes("EA-73"));
        await visible(p, "No matches");
        cases++;
        continue;
      }
      await p.keyboard.press("Escape");
      await p.locator("dialog").waitFor({ state: "hidden" });
      if (mode === "platform") {
        await click(p, "proof");
        await visible(p, "East cannot run this release");
        await click(p, "close");
        await p.selectOption("#version", "1.7.11");
      }
      await click(p, "review");
      if (mode === "viewer") {
        await click(p, "login");
        await visible(p, "Viewer access");
        assert.equal(await p.locator("#confirm").count(), 0);
        cases++;
        continue;
      }
      await accept(p);
      if (mode === "source") {
        await visible(p, "West changed");
        await p.keyboard.press("Escape");
        await p.locator("dialog").waitFor({ state: "hidden" });
        assert.equal(await p.evaluate(() => document.activeElement.id), "version");
        await click(p, "review");
        await accept(p);
      }
      for (const stage of mode === "git"
        ? ["Draft opened", "Approved", "Merged"]
        : mode === "lost"
          ? ["Acknowledgement lost"]
          : []) {
        await visible(p, stage);
        if (mode === "lost") {
          await click(p, "P-844");
          await visible(p, "Acceptance unknown");
          await click(p, "close");
        }
        await click(p, "advance");
      }
      await verify(p, 200, "P-844", "1.7.11");
      assert.equal(await p.locator("main .log li").count(), 4);
      cases++;
    }
    {
      if (width === 390) await click(p, "clusters");
      await click(p, "orchard");
      await visible(p, "Offline since 09:51. Its applications");
      await click(p, "close");
    }
    await click(p, "identity");
    await click(p, "disconnect");
    await click(p, "forget");
    assert(!(await p.locator("body").innerText()).includes("EA-73"));
    await click(p, "scenario");
    await p.selectOption("#case", "failure");
    await click(p, "start");
    await visible(p, "Change release");
    await click(p, "help");
    await p.keyboard.press("Escape");
    await p.locator("dialog").waitFor({ state: "hidden" });
    await click(p, "theme");
    await click(p, "reset");
    await click(p, "normal");
  }
  assert.deepEqual(errors, []);
  console.log({ layouts, cases, errors });
} finally {
  await chrome.close();
}
