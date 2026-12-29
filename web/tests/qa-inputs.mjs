import assert from "node:assert/strict";
import { test } from "node:test";

export function inputTests({ fixture, base }) {
  test("CD-BUG-0043 a delayed public file cannot overwrite a newer paste", async t => {
    const { page } = await fixture(t);
    await page.goto(base() + "/#/ssh-keys?namespace=lab");
    await page.getByRole("button", { name: "Import key" }).click();
    const dialog = page.getByRole("dialog");
    await page.evaluate(() => {
      const gate = Promise.withResolvers();
      File.prototype.text = () => {
        window.completeFile = gate.resolve;
        return gate.promise;
      };
    });
    const first = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f";
    const second = first.slice(0, -1) + "g";
    await dialog.getByLabel("Public key file").setInputFiles({
      name: "early.pub", mimeType: "text/plain", buffer: Buffer.from(first),
    });
    await page.waitForFunction(() => typeof window.completeFile === "function");
    await dialog.getByLabel("Key name").fill("Laptop");
    await dialog.locator("textarea").fill(second);
    await dialog.getByText(/SHA256:/).first().waitFor();
    await page.evaluate(async value => {
      window.completeFile(value);
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    }, first);
    assert.equal(await dialog.locator("textarea").inputValue(), second);
    const sent = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/ssh-keys"));
    await page.route("**/namespaces/lab/ssh-keys", r => r.fulfill({status:409,json:{message:"Already present"}}));
    await dialog.getByRole("button", { name: "Import key" }).click();
    assert.equal((await sent).postDataJSON().publicKey, second);
  });
  test("CD-BUG-0002 immediate reconnect revalidates the session after focus", async t => {
    const { page } = await fixture(t);
    await page.goto(base() + "/#/dashboard");
    await page.locator('main[data-page="dashboard"]').waitFor();
    let reads = 0;
    await page.route("**/api/v1/session", r => {
      reads++;
      return reads === 1 ? r.abort("internetdisconnected") : r.fallback();
    });
    const failed = page.waitForEvent("requestfailed", r => r.url().endsWith("/session"));
    await page.evaluate(() => {
      // Keep the reconnect inside the focus coalescing window regardless of CI load.
      performance.now = () => 1000;
      window.dispatchEvent(new Event("focus"));
    });
    await failed;
    await page.evaluate(() => {
      window.dispatchEvent(new Event("offline"));
      window.dispatchEvent(new Event("online"));
      window.dispatchEvent(new Event("focus"));
    });
    await page.locator('main[data-page="dashboard"]').waitFor({timeout: 4000});
    assert.equal(reads, 2);
  });
  test("CD-A11Y-0001 a Security groups denial is announced", async t => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/security-groups*", r => r.fulfill({status:403,json:{message:"Access denied here"}}));
    await page.goto(base() + "/#/security-groups?namespace=lab");
    const warning = page.locator("main").getByText(/Access denied here/);
    await warning.waitFor();
    assert.equal(await warning.getAttribute("role"), "alert");
  });
}
