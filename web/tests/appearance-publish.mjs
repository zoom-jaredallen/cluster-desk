// Invoked only by TestAppearanceBrowser against its disposable local Go server.
import { chromium } from "playwright-core";
import { existsSync } from "node:fs";
import assert from "node:assert/strict";

const origin = process.argv[2];
assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/);
const chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const browser = await chromium.launch({
  executablePath:
    process.env.CHROME_BIN || (existsSync(chrome) ? chrome : undefined),
});
const page = await browser.newPage({
  colorScheme: "light",
  viewport: { width: 1366, height: 960 },
});
page.setDefaultTimeout(60000);
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
page.on("console", (m) => {
  if (
    ["warning", "error"].includes(m.type()) &&
    !m.text().includes("Failed to load resource")
  )
    errors.push(m.text());
});
const snap = async (name) => {
  if (process.env.DESK_SCREENSHOTS)
    await page.screenshot({
      path: process.env.DESK_SCREENSHOTS + "/" + name + ".png",
    });
};
const role = (kind, name) => page.getByRole(kind, { name, exact: true });
const click = (name) => role("button", name).click();
const publish = async () => {
  await click("Review changes");
  await role("heading", "Review appearance changes").waitFor();
  await click("Publish changes");
  await page.getByText("Appearance published.", { exact: true }).waitFor();
};
try {
  // Profile, review, publication, bootstrap, images and assets use the real server.
  // Optional providers never contact a cluster.
  await page.route("**/api/v1/**", (r) => {
    const path = new URL(r.request().url()).pathname;
    if (
      path === "/api/v1/session" ||
      /^\/api\/v1\/desk\/(appearance|profile)/.test(path)
    )
      return r.continue();
    if (path === "/api/v1/capabilities")
      return r.fulfill({ json: { modules: ["workloads"] } });
    if (path.endsWith("/events")) return r.fulfill({ status: 204 });
    if (path.endsWith("/inventory"))
      return r.fulfill({
        json: { vms: [], nodes: [], disks: [], warnings: [] },
      });
    return r.fulfill({ json: { items: [], warnings: [] } });
  });
  await page.goto(origin + "/#/settings?section=appearance");
  await role("heading", "Shared themes").waitFor();
  await snap("admin-library");
  const fits = async () =>
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  await page.setViewportSize({ width: 320, height: 812 });
  await fits();
  await role("tab", "Themes").focus();
  await page.keyboard.press("ArrowRight");
  await role("textbox", "Display name").fill("A".repeat(40));
  await fits();
  await click("Discard changes");
  await role("tab", "Branding").focus();
  await page.keyboard.press("ArrowLeft");
  await click("Duplicate Neon Circuit");
  await role("textbox", "Theme name").fill("My night shift");
  await role("textbox", "Primary color").fill("#007899");
  await role("checkbox", "Approve for everyone").check();
  await click("Fine-tune");
  await role("textbox", "Light link").fill("#FFFFFF");
  assert.ok(await role("button", "Save draft").isDisabled());
  await page
    .getByRole("button", { name: /Use suggested color/ })
    .first()
    .click();
  await click("Fine-tune");
  await click("Dark");
  await fits();
  await snap("editor-phone");
  await page.emulateMedia({ forcedColors: "active" });
  await fits();
  await page.emulateMedia({ forcedColors: "none" });
  await page.setViewportSize({ width: 1366, height: 960 });
  await snap("custom-editor");
  await click("Save draft");
  await role("radio", "Make Neon Circuit the default").check();
  await role("checkbox", "Approve Classic").uncheck();
  await role("tab", "Branding").click();
  await role("textbox", "Display name").fill("Orchid Lab");
  const bytes = Buffer.from(
    await page.evaluate(() => {
      const c = document.createElement("canvas");
      c.width = c.height = 64;
      const ctx = c.getContext("2d");
      ctx.fillStyle = "#8b079e";
      ctx.fillRect(0, 0, 64, 64);
      ctx.fillStyle = "#fff";
      ctx.fillRect(16, 16, 32, 32);
      return c.toDataURL().split(",")[1];
    }),
    "base64",
  );
  for (const name of ["Logo", "Favicon"]) {
    await page.getByLabel(name, { exact: true }).setInputFiles({
      name: "mark.png",
      mimeType: "image/png",
      buffer: bytes,
    });
    await page.getByText(name + " · 64 × 64 px").waitFor();
  }
  await snap("branding");
  await publish();
  await page.locator('html[data-theme="neon-circuit"]').waitFor();
  await page.locator(".brand").getByText("Orchid Lab").waitFor();
  await page.reload();
  await role("heading", "Shared themes").waitFor();
  assert.match(await page.title(), /Orchid Lab$/);
  assert.ok(
    await page.locator(".brand img").evaluate(async (i) => {
      await i.decode();
      return i.naturalWidth === 64;
    }),
  );
  assert.match(
    await page.locator('link[rel="icon"]').getAttribute("href"),
    /^\/branding\/[0-9a-f]{64}$/,
  );
  await role("link", "Preferences").click();
  await role("radio", "My night shift").waitFor();
  assert.equal(await role("radio", "Classic").count(), 0);
  for (const name of ["Dark", "My night shift"]) {
    await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url().endsWith("/desk/profile") &&
          r.request().method() === "PUT" &&
          r.ok(),
      ),
      role("radio", name).check(),
    ]);
  }
  await page.reload();
  await page.locator("html.vm-dark[data-theme^=custom-]").waitFor();
  await page.setViewportSize({ width: 320, height: 812 });
  await role("radio", "My night shift").scrollIntoViewIfNeeded();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await snap("custom-phone");
  await page.setViewportSize({ width: 1366, height: 960 });
  await role("link", "Appearance").click();
  await click("Delete My night shift");
  await publish();
  await page.locator("html.vm-dark[data-theme=neon-circuit]").waitFor();
  await page.getByText(/previous theme is unavailable/).waitFor();
  await role("checkbox", "Use Classic in this editor").check();
  await click("Restore factory appearance");
  await click("Discard changes");
  assert.equal(
    await role("radio", "Make Neon Circuit the default").isChecked(),
    true,
  );
  // Visit the real HTML entry with a signed-out session to check public data.
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: false,
        authMethod: "password",
        setupRequired: false,
        writeNamespaces: [],
      },
    }),
  );
  await page.goto(origin + "/welcome");
  await role("heading", "Sign in").waitFor();
  await page.getByText("Use your Orchid Lab account.").waitFor();
  await snap("branded-login");
  assert.deepEqual(errors, []);
  console.log(
    "Published, reloaded, selected and retired a theme using real Go handlers. Verified branding, mobile and sign-in.",
  );
} catch (error) {
  console.error((await page.locator("body").innerText()).slice(-1400), errors);
  await snap("publish-error");
  throw error;
} finally {
  await browser.close();
}
