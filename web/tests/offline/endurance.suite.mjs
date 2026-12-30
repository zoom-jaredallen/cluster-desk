import { test } from "node:test";
import assert from "node:assert/strict";
import { exercise, allowedRequest } from "../../scripts/endurance.mjs";
import { accountIdentity, signedInIdentity } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("endurance browser traverses the console and restores connectivity", async t => {
    const {page} = await fixture(t);
    page.setDefaultTimeout(10000);
    let signedIn = false;
    await page.route("**/api/v1/session", r =>
      r.fulfill({json: signedIn ? signedInIdentity : accountIdentity()}));
    await page.route("**/auth/password", r => {
      signedIn = true;
      return r.fulfill({status: 204});
    });
    const origin = base;
    const violations = [];
    await page.route("**/*", r => {
      const req = r.request();
      if (allowedRequest(origin, req.url(), req.method(), !signedIn)) return r.fallback();
      violations.push(req.method());
      return r.abort();
    });
    await page.goto(origin + "/#/marketplace");
    await page.locator("#sign-in-username").fill("fixture");
    await page.locator("#sign-in-password").fill("fixture-only");
    await page.getByRole("button", { name:"Sign in", exact:true }).click();
    await page.locator('main[data-page="marketplace"] .market-showcase').waitFor();
    await exercise(page, origin, "lab");
    const result = await exercise(page, origin, "lab");
    assert.equal(Object.keys(result.steps).length, 6);
    assert.deepEqual(violations, []);
  });
  test("endurance browser only allows its origin and an explicit login", () => {
    const host = "https://console.test";
    assert.ok(allowedRequest(host, host+"/api/v1/session", "GET", false));
    assert.ok(allowedRequest(host, host+"/auth/password", "POST", true));
    assert.ok(!allowedRequest(host, host+"/auth/password", "POST", false));
    assert.ok(!allowedRequest(host, "https://other.test/", "GET", true));
    for (const method of ["POST", "DELETE", "PATCH", "PUT"])
      assert.ok(!allowedRequest(host, host+"/api/v1/install", method, true));
  });
}
