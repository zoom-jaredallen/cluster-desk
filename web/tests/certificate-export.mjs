// Invoked only by TestPKIExportBrowser. Bundle the actual drawer in memory and
// send every API call to the Go TLS fixture, including WebAuthn verification.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync } from "node:fs";
import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
import { chromium } from "playwright-core";
import { build } from "vite";

const [origin, policyFile] = process.argv.slice(2);
assert.match(origin, /^https:\/\/localhost:\d+$/);
const entry = resolve("export-harness.jsx");
const bundle = await build({
  configFile: false,
  logLevel: "error",
  plugins: [
    {
      name: "local-export-fixture",
      resolveId(id) {
        if (id === entry) return entry;
      },
      load(id) {
        if (id === entry)
          return `
    import React from "react";
    import {createRoot} from "react-dom/client";
    import "./src/style.css";
    import {CertificateExport} from "./src/certificate-export";
    createRoot(document.querySelector("main")).render(<CertificateExport
      certificate={{namespace:"lab",name:"leaf",uid:"leaf-uid"}} close={()=>location.reload()}/>);
  `;
      },
    },
  ],
  build: {
    write: false,
    cssCodeSplit: false,
    rolldownOptions: { input: entry },
  },
});
const files = new Map(
  bundle.output.map((asset) => ["/" + asset.fileName, asset]),
);
const js = bundle.output.find((x) => x.type === "chunk" && x.isEntry).fileName;
const css = bundle.output.find((x) => x.fileName.endsWith(".css")).fileName;
const mac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN || (existsSync(mac) ? mac : undefined),
  headless: true,
});
try {
  const context = await browser.newContext({
    ignoreHTTPSErrors: true,
    acceptDownloads: true,
  });
  const page = await context.newPage();
  page.setDefaultTimeout(45000);
  const errors = [];
  page.on("pageerror", () => errors.push("uncaught browser exception"));
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url());
    if (url.origin !== origin) return route.abort();
    if (url.pathname.startsWith("/api/")) return route.continue();
    if (url.pathname === "/")
      return route.fulfill({
        contentType: "text/html",
        body: `<!doctype html><meta name="viewport" content="width=device-width"><link rel="stylesheet" href="/${css}"><main></main><script type="module" src="/${js}"></script>`,
      });
    const asset = files.get(url.pathname);
    if (!asset) return route.fulfill({ status: 404 });
    return route.fulfill({
      contentType: asset.type === "chunk" ? "text/javascript" : "text/css",
      body: asset.code ?? asset.source,
    });
  });
  const cdp = await context.newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const radio = (name) => page.getByRole("radio", { name });
  async function fits() {
    assert.ok(
      await page
        .locator(".drawer-body")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
    assert.ok(
      await page
        .locator(".drawer footer")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
  }
  async function download(label, filename) {
    const pending = page.waitForEvent("download");
    await button(label).click();
    const file = await pending;
    assert.equal(file.suggestedFilename(), filename);
    assert.equal(await file.failure(), null);
    await file.delete();
    await page.getByText(/Download requested/).waitFor();
    assert.equal(await page.locator("input[type=password]").count(), 0);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(origin);
  await button("Register passkey").waitFor();
  await fits();
  await button("Review export").click();
  await download("Download", "leaf-chain.pem");
  await radio(/PKCS#12 bundle/).check();
  assert.ok(await button("Review export").isDisabled());
  await button("Register passkey").click();
  const credential = await page
    .getByLabel("Public credential for the policy administrator")
    .inputValue();
  const digest = createHash("sha256").update(credential).digest("hex");
  await page.getByText(digest, { exact: true }).waitFor();
  await fits();
  // Simulate the separate policy administrator outside the application.
  const policy = JSON.parse(await readFile(policyFile, "utf8"));
  policy.grants[0].credential = JSON.parse(credential);
  await writeFile(policyFile, JSON.stringify(policy));
  await button("Refresh").click();
  await button("Register a replacement passkey").waitFor();
  for (const [width, format, filename] of [
    [390, /PKCS#12 bundle/, "leaf.pfx"],
    [1440, /^Private key/, "leaf-key.pem"],
  ]) {
    await page.setViewportSize({ width, height: 900 });
    await radio(format).check();
    await button("Review export").click();
    await button("Verify and download").waitFor();
    await fits();
    if (process.env.CLUSTERDESK_EXPORT_SCREENSHOTS)
      await page.screenshot({
        path: resolve(
          process.env.CLUSTERDESK_EXPORT_SCREENSHOTS,
          "export-" + width + ".png",
        ),
      });
    await page.getByLabel("Type lab/leaf to confirm").fill("lab/leaf");
    await page.locator('input[name="password"]').fill("Disposable-Only-571!");
    await page.locator('input[name="repeat"]').fill("Disposable-Only-571!");
    await download("Verify and download", filename);
  }
  await radio(/PKCS#12 bundle/).check();
  await button("Review export").click();
  await page.getByLabel("Type lab/leaf to confirm").fill("lab/leaf");
  await page.locator('input[name="password"]').fill("Disposable-Only-571!");
  await page.locator('input[name="repeat"]').fill("Disposable-Only-571!");
  await writeFile(policyFile, JSON.stringify({ grants: [] }));
  await button("Verify and download").click();
  await page.getByRole("alert").waitFor();
  assert.equal(await page.locator("input[type=password]").count(), 0);
  assert.deepEqual(
    await page.evaluate(() => [localStorage.length, sessionStorage.length]),
    [0, 0],
  );
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
