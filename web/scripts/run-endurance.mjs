import { chromium } from "playwright-core";
import { readFileSync, lstatSync, appendFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import assert from "node:assert/strict";
import { allowedRequest, exercise } from "./endurance.mjs";

const [origin, directory, credentials, asset, namespace] = process.argv.slice(2);
const now = () => Date.now() / 1000;
const log = join(directory, "browser.jsonl");
assert.equal(new URL(origin).origin, origin);
assert.equal(new URL(origin).protocol, "https:");
const {start, build} = JSON.parse(readFileSync(join(directory, "window.json")));
const smoke = process.env.DESK_ENDURANCE_SMOKE === "1";
let stage = "initialization";
let browser;

async function wait(until) {
  await sleep(Math.max(0, (until - now()) * 1000));
  assert.ok(Math.abs(now() - until) < 15, "Missed activity window");
}
function login() {
  const stat = lstatSync(credentials);
  assert.ok(stat.isFile() && !(stat.mode & 0o077) && stat.uid === process.getuid());
  const account = JSON.parse(readFileSync(credentials));
  for (const field of ["username", "password"])
    assert.ok(typeof account[field] === "string" && account[field].length > 0);
  return account;
}
try {
  const interactive = credentials === "interactive";
  if (!interactive) login();
  if (!smoke) await wait(start + 590);
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN, headless: !interactive });
  const context = await browser.newContext({ serviceWorkers: "block" });
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  let signingIn = true, failures = 0, apiReads = 0, attempted = false, assetLoaded = false;
  page.on("pageerror", () => failures++);
  page.on("crash", () => failures++);
  await context.route("**/*", route => {
    const req = route.request();
    if (!allowedRequest(origin, req.url(), req.method(), signingIn && !attempted)) {
      failures++;
      return route.abort();
    }
    if (req.method() === "POST") attempted = true;
    return route.continue();
  });
  page.on("response", r => {
    const path = new URL(r.url()).pathname;
    if (path === asset && r.ok()) assetLoaded = true;
    if (path.startsWith("/api/") && r.ok() && r.request().method() === "GET") apiReads++;
    if (r.status() >= 500 || (!signingIn && r.status() === 401) ||
        (path.startsWith("/assets/") && r.status() >= 400)) failures++;
  });
  for (let i = 0; i < (smoke ? 1 : 20); i++) {
    if (!smoke) await wait(start + 600 + 300*i);
    const began = now();
    apiReads = 0;
    if (!i) {
      stage = "sign-in";
      await page.goto(origin + "/#/marketplace", {waitUntil: "domcontentloaded"});
      await page.locator("#sign-in-username").waitFor();
      assert.ok(assetLoaded);
      if (!interactive) {
        const account = login();
        await page.locator("#sign-in-username").fill(account.username);
        await page.locator("#sign-in-password").fill(account.password);
        await page.getByRole("button", { name: "Sign in", exact: true }).click();
      }
      await page.locator('main[data-page="marketplace"] .market-showcase').waitFor({timeout: interactive ? 85000 : 20000});
      signingIn = false;
      assert.ok(attempted);
    }
    stage = "browser cycle " + (i+1);
    const result = await exercise(page, origin, namespace);
    await page.waitForTimeout(500);
    assert.equal(failures, 0);
    assert.ok(apiReads >= 6);
    if (i === 19 || smoke) await context.close();
    const row = {i, build, start: began, end: now(), mode: smoke ? "smoke" : "live", apiReads, failures, ...result};
    appendFileSync(log, JSON.stringify(row) + "\n", {mode:0o600, flag: i ? "a" : "wx"});
    console.log(stage, "complete", apiReads, "API reads");
  }
} catch (error) {
  // Browser exceptions can contain user input and signed URLs.
  console.error("Stopped during", stage, error.name);
  process.exitCode = 1;
} finally {
  await browser?.close();
}
