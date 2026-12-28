// Run with mise exec -- node docs/development/multi-cluster-management/study.browser.mjs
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
const designs = ["fleet", "compare", "history"];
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
async function prepare(p, k) {
  if (k === "fleet") await click(p, "compare");
  await click(p, "fix");
}
async function approve(p, edit = false) {
  await click(p, "login");
  await click(p, "authorize");
  if (edit) {
    await p.selectOption("#binding", "");
    assert(await p.locator('[data-do="review"]').isDisabled());
    await p.selectOption("#binding", "east-auth");
  }
  await click(p, "review");
  await p.fill("#confirm", "WE-41/garden");
  assert(await p.locator('[data-do="submit"]').isDisabled());
  await p.fill("#confirm", "EA-73/garden");
  await click(p, "submit");
}
try {
  if (process.env.M8_PREVIEWS) {
    const preview = await page({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 0.5 });
    for (const k of designs) {
      await preview.goto(url(k));
      await preview.screenshot({ path: fileURLToPath(new URL(k + ".png", import.meta.url)) });
    }
    await preview.close();
  }
  const p = await page();
  for (const k of [...designs, "index"])
    for (const w of [320, 390, 768, 1024, 1440, 2560, 5120])
      for (const dark of [false, true]) {
        await p.setViewportSize({
          width: w,
          height: w <= 390 ? 844 : w <= 1024 ? 920 : Math.round(w * 0.625),
        });
        await p.goto(url(k, "normal", dark));
        await check(p, k + w + dark);
        if ([390, 1440].includes(w) || (w === 5120 && !dark))
          await p.screenshot({ path: save + k + w + (dark ? "-dark" : "") + ".png" });
        if (k === "index") continue;
        if ([320, 390, 1440, 5120].includes(w)) {
          await prepare(p, k);
          await check(p, k + w + "setup");
          await approve(p);
          await check(p, k + w + "receipt");
          await click(p, "advance");
          await visible(p, "Release verified");
          cases++;
        }
      }
  for (const k of designs) {
    await p.setViewportSize({ width: 1440, height: 900 });
    for (const mode of ["platform", "failure", "lost", "git", "viewer", "source", "revoked", "changed"]) {
      await p.goto(url(k, mode));
      if (["revoked", "changed"].includes(mode)) {
        assert(!/EA-73|Fieldnotes/.test(await p.locator("main").innerText()));
        await click(p, "search");
        await p.fill("#find", "EA-73");
        await visible(p, "No matching");
        await p.keyboard.press("Escape");
      } else {
        await prepare(p, k);
        if (mode === "platform") {
          await visible(p, "only runs on AMD64");
          await p.selectOption("#version", "1.7.11");
        }
        if (mode === "viewer") {
          await click(p, "login");
          await click(p, "authorize");
          assert(await p.locator('[data-do="review"]').isDisabled());
          await click(p, "cancel");
          cases++;
          continue;
        }
        if (mode === "source") await click(p, "renew");
        await approve(p, true);
        if (mode === "lost") {
          await click(p, "advance");
          await visible(p, "P-844");
        }
        if (mode === "git")
          for (const text of ["Draft PR opened", "Waiting for Flux", "Flux observed the change"]) {
            await visible(p, text);
            await click(p, "advance");
          }
        await click(p, "advance");
        if (mode === "failure") {
          await visible(p, "HTTP 503 after rollout");
          await p.screenshot({ path: save + "failed.png" });
          await click(p, "restore");
          await approve(p);
          for (const field of ["Running", "Requested"])
            assert.match(await p.locator("dl>div").filter({ hasText: field }).innerText(), /1\.7\.9/);
          await click(p, "history");
          await click(p, "receipt");
          await click(p, "advance");
          await visible(p, "Previous release restored");
          await visible(p, "P-845");
          await click(p, "history");
          await click(p, "log");
          await click(p, "receipt");
          assert.match(await p.locator("dl>div").filter({ hasText: "Requested" }).innerText(), /1\.7\.9/);
        } else await visible(p, "Release verified");
      }
      cases++;
    }
  }
  await p.goto(url("fleet"));
  await click(p, "site-2");
  await visible(p, "Retry connection");
  await click(p, "search");
  await p.fill("#find", "WE-41");
  await click(p, "site-1");
  assert.equal(await p.locator('main [data-do="site-1"]').getAttribute("aria-pressed"), "true");
  await p.locator("#tab-fleet").focus();
  await p.keyboard.press("ArrowRight");
  assert.equal(await p.locator("#tab-compare").getAttribute("aria-selected"), "true");
  await click(p, "fix");
  await click(p, "back");
  await click(p, "fix");
  await click(p, "login");
  await click(p, "authorize");
  await click(p, "review");
  await p.fill("#confirm", "EA-73/garden");
  await click(p, "switch");
  await click(p, "scope-1");
  assert.equal(await p.locator("#confirm").count(), 0);
  await click(p, "reset");
  await click(p, "inspect");
  await click(p, "disconnect");
  await click(p, "remove");
  await visible(p, "East disconnected");
  await click(p, "reset");
  await click(p, "theme");
  assert(await p.locator("html.vm-dark").count());
  await click(p, "settings");
  await p.selectOption("#scenario", "platform");
  await click(p, "start");
  await prepare(p, "fleet");
  await visible(p, "only runs on AMD64");
  console.log({ layouts, cases, errors: errors.length });
  if (errors.length) console.log(JSON.stringify(errors.slice(0, 6)));
  assert.equal(errors.length, 0);
} finally {
  await chrome.close();
}
