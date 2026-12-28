// Run from the project root with mise exec -- node <this file>.
import assert from "node:assert/strict";
import { chromium } from "../../../web/node_modules/playwright-core/index.mjs";
import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const browser = await chromium.launch({ channel: "chrome" });
const dir = fileURLToPath(new URL("../../../bin/m6/", import.meta.url));
await mkdir(dir, { recursive: true });
const entries = ["node", "recovery", "placement"],
  errors = [];
let screens = 0,
  runs = 0;
const url = (entry, theme, paused) =>
  new URL(entry + ".html?" + theme + (paused || entry === "index" ? "" : "&full"), import.meta.url).href;
const act = (page, id) =>
  page
    .locator('button[data-do="' + id + '"]:visible')
    .last()
    .click();
const tab = (p, name) => p.getByRole("tab", { name, exact: true }).click();
async function open(view, width, theme, paused = false) {
  const p = await browser.newPage({
    viewport: { width, height: width === 5120 ? 2880 : width === 2560 ? 1440 : width < 500 ? 844 : 900 },
    deviceScaleFactor: 1,
    colorScheme: theme,
    hasTouch: width < 500,
    reducedMotion: "reduce",
  });
  p.setDefaultTimeout(2300);
  p.on("pageerror", (e) => errors.push(e.message));
  p.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  p.on("requestfailed", (r) => errors.push(r.url()));
  await p.route(/^https?:/, (r) => {
    errors.push("Unexpected network");
    return r.abort();
  });
  await p.goto(url(view, theme, paused));
  await p.locator("main").waitFor();
  return p;
}
async function layout(p, key) {
  const problems = await p.evaluate(() => {
    let bad = [];
    if (document.documentElement.scrollWidth > innerWidth + 1) bad.push("horizontal scroll");
    const q = document.querySelector("dialog[open]")
      ? "dialog[open] *"
      : "#app :is(button,select,h1,h2,dd,dt,.trail,.panel,.sections,.commands,.origin,.measure,.gallery,.lane,.identity,header,footer)";
    for (const el of document.querySelectorAll(q)) {
      const b = el.getBoundingClientRect();
      if (!b.width || !el.clientWidth || el.closest("[hidden]") || getComputedStyle(el).visibility === "hidden")
        continue;
      if (el.scrollWidth > el.clientWidth + 2 || b.right > innerWidth + 2 || b.left < -2)
        bad.push(el.tagName + " " + el.className + " " + el.textContent.slice(0, 22));
    }
    return bad;
  });
  if (problems.length) errors.push([key, p.viewportSize().width, ...problems]);
  screens++;
}
const shot = (p, name) => p.screenshot({ path: dir + name + ".png", animations: "disabled" });
const has = async (p, t) => assert((await p.locator("main").innerText()).includes(t), "Expected " + t);
async function typed(p, id) {
  const field = p.locator("#confirm");
  await field.fill("worker-02");
  assert(await p.locator("dialog .primary").isDisabled());
  await field.fill("worker-03");
  await act(p, id);
}
async function onScreen(p) {
  assert(
    await p.evaluate(() => {
      const e = document.activeElement,
        b = e.getBoundingClientRect();
      return e.tagName === "BUTTON" && b.top >= 0 && b.bottom < innerHeight - 40;
    }),
    "Offscreen keyboard focus",
  );
}
async function storage(p) {
  await has(p, "Keep worker-03 online");
  await layout(p, "hold");
  assert.equal(await p.locator("[data-do=next],[data-do=ready],[data-do=tests]").count(), 0);
  await act(p, "recheck");
  await has(p, "Still waiting");
  await layout(p, "still waiting");
  await act(p, "advance");
  await has(p, "Confirm the mount");
  await act(p, "recheck");
  await has(p, "Storage is mounted");
  await layout(p, "mounted");
  assert.equal(await p.locator("button[data-do=next]").count(), 0);
}
async function pause(view, width, theme) {
  const p = await open(view, width, theme, true);
  await shot(p, [view, width, theme, "pause"].join("-"));
  await has(p, "fieldnotes-k6q");
  await has(p, "worker-03");
  await layout(p, "pause entry");
  await act(p, "budget");
  await p.getByText("0 · Wait for readiness", { exact: true }).waitFor();
  await p.keyboard.press("Escape");
  if (view === "placement") {
    await act(p, "target-1");
    await has(p, "Not submitted");
    await act(p, "target-0");
  }
  await act(p, "volume");
  await p.getByText("Not verified", { exact: true }).waitFor();
  await p.keyboard.press("Escape");
  if (width === 390) {
    await act(p, "stop");
    await act(p, "stop-confirm");
    await has(p, "Evacuation stopped");
    await has(p, "Mount pending");
    await act(p, "resume");
    const dialog = await p.locator("dialog").innerText();
    assert.match(dialog, /1 accepted/);
    assert.match(dialog, /Serving on worker-03/);
    assert.match(dialog, /Mount pending on worker-01/);
    await layout(p, "resume checks");
    await shot(p, [view, width, theme, "resume"].join("-"));
    await typed(p, "approve-resume");
  }
  await storage(p);
  await act(p, "ready");
  await has(p, "one more disruption");
  await act(p, "next");
  await act(p, "volume");
  await p.locator("dialog").getByText("Checking worker-02", { exact: true }).waitFor();
  await p.keyboard.press("Escape");
  await act(p, "ready");
  await has(p, "safe to take offline");
  await has(p, "SHA-256 matched");
  await has(p, "HTTP 200");
  await layout(p, "safe");
  if (width === 1440 || width === 390) await shot(p, [view, width, theme, "safe"].join("-"));
  await act(p, "tests");
  await act(p, "return");
  await typed(p, "approve-return");
  await has(p, "Maintenance verified");
  await p.close();
  runs++;
}
async function trip(view, width, theme, fault = "normal") {
  const p = await open(view, width, theme);
  const name = [view, width, theme].join("-");
  if (fault !== "normal") {
    await act(p, "options");
    await act(p, "case-" + fault);
  }
  if (fault === "normal") await shot(p, name);
  if (width === 1440 && fault === "normal") {
    const opener = p.locator("footer .recent");
    await opener.focus();
    await p.keyboard.press("Enter");
    await p.keyboard.press("Escape");
    assert(await opener.evaluate((e) => document.activeElement === e));
    const repeat = p.locator("main [data-do=refresh]");
    if (await repeat.count()) {
      await repeat.focus();
      await p.keyboard.press("Enter");
      assert(await repeat.evaluate((e) => document.activeElement === e));
    }
    const daily = p.locator("main .panel [data-do=schedule]");
    if (await daily.count()) {
      await daily.focus();
      await p.keyboard.press("Enter");
      await p.keyboard.press("Escape");
      assert(await daily.evaluate((e) => document.activeElement === e));
    }
  }
  await layout(p, name);
  if (view === "recovery") {
    await act(p, "point-2");
    await has(p, "failure domain");
    await act(p, "point-0");
    await onScreen(p);
  }
  if (view === "placement") {
    await act(p, "target-1");
    await act(p, "proposed");
    await has(p, "250m");
    await act(p, "actual");
    await onScreen(p);
  }
  await act(p, "repair");
  await layout(p, "repair");
  assert(await p.locator("[data-do=review-restore]").isDisabled());
  await p.locator("[data-key=binding]").selectOption("v2");
  await act(p, "review-restore");
  await layout(p, "review");
  await act(p, "close");
  assert.equal(await p.locator("dialog[open]").count(), 0);
  await act(p, "repair");
  await act(p, "review-restore");
  await act(p, "restart");
  await layout(p, "verify");
  await act(p, "verify");
  await layout(p, "proof");
  await tab(p, "Resources");
  await layout(p, "advice");
  await has(p, "736 MiB");
  await act(p, "proposed");
  await has(p, "250m");
  await layout(p, "projection");
  await tab(p, "Preflight");
  await has(p, "500m CPU");
  await act(p, "review-move");
  await layout(p, "review-move");
  if (fault === "normal" && [390, 1440].includes(width)) await shot(p, name + "-review");
  await p.keyboard.press("Escape");
  assert.equal(await p.locator("dialog[open]").count(), 0);
  await act(p, "review-move");
  await typed(p, "approve-review-move");
  await layout(p, "waiting");
  assert.equal(await p.locator("button[data-do=next]").count(), 0);
  if (fault === "lost") {
    await act(p, "recover");
  }
  if (fault === "normal") await storage(p);
  await act(p, "ready");
  await act(p, "next");
  await act(p, "ready");
  await has(p, "evacuated");
  await act(p, "tests");
  if (fault === "prior") {
    await has(p, "original scheduling");
    assert.equal(await p.locator("button[data-do=return]").count(), 0);
  } else {
    await act(p, "return");
    await typed(p, "approve-return");
    await has(p, "Scheduling enabled");
  }
  await has(p, "Maintenance verified");
  await layout(p, "verified");
  await act(p, "tasks");
  await layout(p, "receipts");
  await p.keyboard.press("Escape");
  await act(p, "reset");
  await has(p, "Startup failed");
  await p.close();
  runs++;
}
try {
  for (const width of [1440, 390, 320, 720, 1024, 2560, 5120]) {
    for (const theme of ["light", "dark"]) {
      const p = await open("index", width, theme);
      await layout(p, "index");
      assert.equal(await p.locator(".previews a").count(), 3);
      await act(p, "begin");
      await Promise.all(
        p
          .frames()
          .slice(1)
          .map((frame) => frame.locator("h1").waitFor({ state: "attached" })),
      );
      assert.match(await p.locator(".previews a").first().getAttribute("href"), /full/);
      await act(p, "reset");
      await onScreen(p);
      await Promise.all(
        p
          .frames()
          .slice(1)
          .map((frame) => frame.locator("h1").waitFor({ state: "attached" })),
      );
      await p.evaluate(() => window.scrollTo(0, 0));
      assert.match(await p.locator(".previews a").first().getAttribute("href"), /paused/);
      if (width === 1440 || width === 390) await shot(p, "index-" + width + "-" + theme);
      await p.close();
      await Promise.all(
        entries.map(async (view) => {
          await trip(view, width, theme);
          await pause(view, width, theme);
        }),
      );
    }
  }
  for (const view of entries) {
    for (const fault of ["lost", "prior"]) await trip(view, 390, "dark", fault);
    const p = await open(view, 390, "light");
    await act(p, "options");
    await act(p, "case-gap");
    await tab(p, "Resources");
    await has(p, "Withheld");
    await p.locator("[data-key=period]").selectOption("30d");
    await has(p, "736 MiB");
    await p.locator("[role=tab][aria-selected=true]").focus();
    await p.keyboard.press("Home");
    await has(p, "Evacuation checks");
    await p.keyboard.press("ArrowRight");
    await has(p, "Recovery points");
    await act(p, "back");
    await has(p, "Evacuation checks");
    await act(p, "options");
    await act(p, "case-single");
    await tab(p, "Resources");
    await has(p, "No other worker");
    await tab(p, "Preflight");
    await has(p, "No other worker");
    assert.equal(await p.locator("[data-do=review-move]").count(), 0);
    await act(p, "menu");
    await p.locator("dialog [data-do=schedule]").click();
    await act(p, "schedule-review");
    await act(p, "schedule-set");
    await tab(p, "Recovery");
    await has(p, "Suspended");
    await act(p, "theme");
    assert(await p.locator("html.vm-dark").count());
    await p.close();
  }
  console.log({ runs, screens, errors: errors.length });
  assert.deepEqual(errors.slice(0, 6), []);
} finally {
  await browser.close();
}
