import assert from "node:assert/strict";
import { chromium } from "playwright-core";

const [origin, spki] = process.argv.slice(2);
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN || "/usr/bin/google-chrome",
  args: [`--ignore-certificate-errors-spki-list=${spki}`],
});
const page = await browser.newPage();
page.setDefaultTimeout(45_000);
page.on("response", (response) => {
  const url = new URL(response.url());
  if (response.request().isNavigationRequest()) {
    console.log("Navigation", response.status(), url.pathname);
  }
});
try {
  await page.goto(origin);
  await page.getByRole("link", { name: "Sign in", exact: true }).click();
  await page.locator('input[name="login"]').fill("reader@example.org");
  await page.locator('input[name="password"]').fill(process.env.OIDC_TEST_PASSWORD);
  await page.locator('button[type="submit"]').click();
  await page.getByRole("button", { name: "Sign out" }).waitFor();
  const response = (ns) =>
    page.evaluate(async (namespace) => {
      const result = await fetch("/api/v1/modules/workloads?namespace=" + namespace);
      return { status: result.status, body: await result.json() };
    }, ns);
  const allowed = await response("team-a");
  assert.equal(allowed.status, 200);
  assert.deepEqual(allowed.body.items.map((r) => r.name), [
    "visible-workload",
  ]);
  assert.equal((await response("team-b")).status, 403);
  await page.goto(origin + "/#/workloads?namespace=team-a");
  await page.getByText("visible-workload", { exact: true }).first().waitFor();
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByRole("link", { name: "Sign in", exact: true }).waitFor();
  assert.equal((await response("team-a")).status, 401);
  console.log(`Chromium ${browser.version()} passed Dex login, authorized workload rendering, namespace denial and logout.`);
} catch (error) {
  const url = new URL(page.url());
  console.error("Browser stopped at", url.origin + url.pathname, await page.title());
  throw error;
} finally {
  await browser.close();
}
