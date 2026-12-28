// Run from the project root with mise exec -- node docs/development/application-lifecycle/study.browser.mjs
import { chromium } from "../../../web/node_modules/playwright-core/index.mjs";
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const chrome = await chromium.launch({ channel: "chrome" });
const save = fileURLToPath(new URL("../../../bin/m7/evidence/", import.meta.url));
await mkdir(save, { recursive: true });
const designs = ["updates", "stack", "path"],
  faults = [];
let layouts = 0,
  trials = 0;
const url = (entry, mode, theme) => new URL(entry + ".html?" + theme + "&start=" + mode, import.meta.url).href;
const hit = async (p, id) =>
  p
    .locator(
      ((await p.locator("dialog[open]").count()) ? "dialog[open] " : "main ") +
        `button[data-do="${id}"]:visible`,
    )
    .first()
    .click();
const tab = (p, id) => p.locator("#tab-" + id).click();
const has = (p, str) => p.getByText(str, { exact: false }).first().waitFor();
async function layout(p, name) {
  const bad = await p.evaluate(() => {
    const b = [];
    if (document.documentElement.scrollWidth > innerWidth + 1) b.push("body");
    for (const x of document.querySelectorAll(
      document.querySelector("dialog[open]")
        ? "dialog[open] :is(button,select,code,h2)"
        : "main :is(.panel,button,select,.flash,code,h1,h2),footer,header",
    )) {
      const r = x.getBoundingClientRect();
      if (!r.width || x.closest(".sections,.source")) continue;
      if (r.x < -2 || r.right > innerWidth + 2 || (x.scrollWidth > x.clientWidth + 3 && x.clientWidth))
        b.push([
          x.className || x.tagName,
          x.innerText.slice(0, 16),
          Math.round(r.right),
          x.clientWidth,
          x.scrollWidth,
        ]);
    }
    return b;
  });
  if (bad.length) faults.push([name, bad]);
  layouts++;
}
async function open(v, w, t, m = "ready") {
  const p = await chrome.newPage({
    viewport: { width: w, height: w === 5120 ? 2880 : w === 2560 ? 1440 : w < 500 ? 844 : 900 },
    colorScheme: t,
    hasTouch: w < 500,
    reducedMotion: "reduce",
  });
  p.setDefaultTimeout(2400);
  p.on("pageerror", (e) => faults.push(e.message));
  p.on("console", (msg) => {
    if (msg.type() === "error") faults.push(msg.text());
  });
  p.on("requestfailed", (r) => faults.push(r.url()));
  await p.route(/^https?:/, (r) => {
    faults.push("External request");
    return r.abort();
  });
  await p.goto(url(v, m, t));
  await p.locator("main").waitFor();
  return p;
}
const capture = (p, k) => p.screenshot({ path: save + k + ".png", fullPage: true });
async function flow(v, w, t) {
  const k = v + "-" + w + "-" + t;
  const p = await open(v, w, t);
  await layout(p, k);
  if (v === "stack") {
    await hit(p, "only1");
    await p.keyboard.press("Escape");
    assert.equal(await p.locator("main input:checked").count(), 3);
  }
  await p.locator('header [data-do="theme"]').click();
  assert.equal(await p.locator("html").evaluate((el) => el.classList.contains("vm-dark")), t === "light");
  await p.locator('header [data-do="theme"]').click();
  await hit(p, "inspect");
  await hit(p, "close");
  await p.keyboard.press("Control+k");
  await p.locator("#lookup").fill("zzzz");
  await has(p, "No matching views");
  await p.keyboard.press("Escape");
  if ([390, 1440].includes(w)) await capture(p, k);
  await p.locator("#tab-" + v).focus();
  await p.keyboard.press("ArrowRight");
  await p.keyboard.press("ArrowLeft");
  assert.equal(await p.locator("#tab-" + v).getAttribute("aria-selected"), "true");
  await tab(p, "import");
  await layout(p, k + " compose");
  await hit(p, "source");
  await has(p, "./data");
  assert(await p.locator("[data-do=deploy]").isDisabled());
  const claim = t === "dark" ? "garden-postgres" : "db-data";
  await p.getByLabel("Data volume").selectOption(claim);
  await p.getByLabel("Password reference").selectOption("fieldnotes-db");
  await hit(p, "yaml");
  const editor = p.locator("#yaml"),
    raw = await editor.inputValue();
  await editor.fill("services: [");
  await hit(p, "save");
  await has(p, "Draft unchanged");
  await editor.fill(raw.replaceAll("replicas: 2", "replicas: 3"));
  await hit(p, "save");
  assert.equal(await p.getByLabel("Web replicas").inputValue(), "3");
  await hit(p, "deploy");
  await has(p, claim === "db-data" ? "empty 20 GiB" : "Use garden-postgres in place");
  await layout(p, k + " deploy");
  await p.keyboard.press("Escape");
  assert.equal(await p.getByLabel("Data volume").inputValue(), claim);
  await hit(p, "deploy");
  await hit(p, "deny");
  await has(p, "API denied");
  assert.match(await p.locator("#announce").innerText(), /API denied/);
  await hit(p, "retry");
  await hit(p, "install");
  await hit(p, "begin");
  await hit(p, "review");
  await layout(p, k + " review");
  await hit(p, "close");
  await hit(p, "review");
  await hit(p, "apply");
  await has(p, "0 of 3");
  assert.match(await p.locator("#announce").innerText(), /0 of 3/);
  assert(await p.locator(".flash:focus").count());
  if (v === "path") await has(p, "Untested");
  await layout(p, k + " failure");
  if ([390, 1440].includes(w)) await capture(p, k + "-failure");
  await hit(p, "recheck");
  await hit(p, "restore");
  await hit(p, "close");
  await hit(p, "restore");
  await p.locator('dialog [data-do="reverse"]').focus();
  await p.keyboard.press("Enter");
  assert.match(await p.locator("#announce").innerText(), /API 1.7.9 restored/);
  assert(await p.locator(".flash:focus").count());
  await has(p, "API 1.7.9 restored");
  await hit(p, "proof");
  for (const s of [
    "Web · 2.3.5",
    "API · 1.7.9",
    "Database · 16.4.1",
    "HTTP 200",
    claim + " retained",
    "3/3 ready",
  ])
    await has(p, s);
  await layout(p, k + " proof");
  await hit(p, "close");
  await tab(p, "history");
  await hit(p, "back");
  await p.locator("footer [data-do=reset]").click();
  await has(p, "Review 3 updates");
  await p.locator("header [data-do=refresh]").click();
  await has(p, "Evidence refreshed");
  await p.close();
  trials++;
}
async function branch(v, m) {
  const p = await open(v, 1440, "light", m);
  if (m === "unsafe") {
    await has(p, "API restore blocked");
    assert.equal(await p.locator('[data-do="restore"]').count(), 0);
    await hit(p, "storage");
    await has(p, "Database protection");
    await has(p, "R-018");
    await has(p, "registry owner");
    await hit(p, "close");
    await hit(p, "digest");
    await p.locator("dialog[open]").getByText("Previous · unavailable").waitFor();
  } else if (m === "missing") {
    assert(await p.getByLabel("Include API").isDisabled());
    await hit(p, "review");
    await hit(p, "apply");
    await has(p, "Update verified");
  } else if (m === "git") {
    await hit(p, "review");
    await hit(p, "apply");
    await has(p, "Draft #42");
    await hit(p, "merge");
    await has(p, "Flux has not reconciled");
    await hit(p, "reconcile");
    await hit(p, "restore");
    await hit(p, "reversePR");
    await tab(p, "history");
    await hit(p, "back");
    await has(p, "Reverse PR #43 awaits review");
    await hit(p, "revmerge");
    await tab(p, "history");
    await hit(p, "back");
    await has(p, "Reverse change merged");
    await hit(p, "reverse");
    await has(p, "API 1.7.9 restored");
  } else if (m === "moved") {
    await hit(p, "review");
    await hit(p, "apply");
    await has(p, "Nothing was applied");
    assert.match(await p.locator("#announce").innerText(), /Nothing was applied/);
    await hit(p, "resolve");
    await hit(p, "review");
    await has(p, "sha256:e48f015b");
  } else {
    await p.getByLabel("Include Web").uncheck();
    await p.getByLabel("Include Database").uncheck();
    await hit(p, "review");
    await hit(p, "apply");
    await has(p, "Web unchanged");
    await hit(p, "restore");
    await hit(p, "reverse");
    await has(p, "API 1.7.9 restored");
  }
  trials++;
  await p.close();
}
try {
  for (const t of ["light", "dark"]) {
    for (const w of [320, 390, 720, 1024, 1440, 2560, 5120]) {
      const p = await open("index", w, t);
      await layout(p, "gallery-" + w + "-" + t);
      if (w === 1440 || w === 390) await capture(p, "gallery-" + w + "-" + t);
      assert.equal(await p.locator(".previews a").count(), 3);
      await p.getByLabel("Simulation", { exact: true }).selectOption("failed");
      await p.locator(".previews a").first().click();
      await has(p, "API failed");
      await p.close();
      for (const v of designs) {
        if (w === 390 || w === 1440) {
          await flow(v, w, t);
          continue;
        }
        const study = await open(v, w, t);
        await layout(study, v + w + t);
        await hit(study, "review");
        await layout(study, v + w + t + " review");
        await hit(study, "apply");
        await layout(study, v + w + t + " failed");
        await study.close();
      }
    }
  }
  for (const v of designs) for (const m of ["missing", "moved", "git", "single", "unsafe"]) await branch(v, m);
} finally {
  console.log({ trials, layouts, issues: faults.length });
  if (faults.length) console.log(JSON.stringify(faults.slice(0, 12)));
  await chrome.close();
}
assert.equal(faults.length, 0);
