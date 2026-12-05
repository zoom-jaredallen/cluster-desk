// Invoked only by scripts/e2e/certificates.py with disposable credentials.
// Browser operations use the real managed handler. kubectl simulates the
// independent enrollment approver and verifies the leaf outside Cluster Desk.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";

import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { chromium } from "playwright-core";

const [origin, ns, dir, stage] = process.argv.slice(2);
assert.match(
  origin,
  stage === "decisions"
    ? /^http:\/\/127\.0\.0\.1:\d+$/
    : /^https:\/\/localhost:\d+$/,
);
assert.match(ns, /^desk-pki-[0-9a-f]{10}$/);
const mac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN || (existsSync(mac) ? mac : undefined),
});
try {
  const ctx = await browser.newContext(
    stage === "decisions"
      ? {}
      : {
          ignoreHTTPSErrors: true,
          clientCertificates: [
            {
              origin,
              certPath: join(dir, "client.crt"),
              keyPath: join(dir, "client.key"),
            },
          ],
          extraHTTPHeaders: { "X-ClusterDesk-User": "admin" },
          viewport: { width: 1440, height: 940 },
        },
  );
  const page = await ctx.newPage();
  page.setDefaultTimeout(18000);
  const errors = [];
  page.on("pageerror", () => errors.push("uncaught page error"));
  page.on("response", (r) => {
    if (r.status() >= 400 && /\/pki\//.test(r.url()))
      console.log("PKI response", r.status(), new URL(r.url()).pathname);
  });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const radio = (name) => page.getByRole("radio", { name });
  const goto = (query) =>
    page.goto(origin + "/#/certificates?namespace=" + ns + "&" + query);
  const screenshot = async (name) => {
    if (process.env.DESK_PKI_SCREENSHOTS)
      await page.screenshot({
        path: join(process.env.DESK_PKI_SCREENSHOTS, name + ".png"),
      });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  };
  const download = async (name, file) => {
    const pending = page.waitForEvent("download");
    await button(name).click();
    const item = await pending;
    const path = join(dir, file);
    await item.saveAs(path);
    return readFileSync(path);
  };
  if (stage === "decisions") {
    for (const [name, action] of [
      ["allow", "Approve request"],
      ["refuse", "Deny request"],
    ]) {
      await goto("tab=requests&requestNamespace=" + ns + "&request=" + name);
      await button(action).click();
      await page
        .getByLabel("Decision reason")
        .fill("Disposable signer qualification");
      await button("Review decision").click();
      await page.getByLabel("Confirm request name").fill(name);
      const done = page.waitForResponse(
        (r) =>
          r.url().endsWith("/pki/change") && r.request().method() === "POST",
      );
      await page
        .locator('button[type="submit"]')
        .filter({ hasText: action })
        .click();
      assert.equal((await done).status(), 200);
    }
  } else if (stage === "issue") {
    await goto("testIssuer=ca&testIssuerKind=Issuer");
    await page.getByLabel("Certificate name", { exact: true }).fill("leaf");
    await page.getByLabel(/^DNS names/).fill("guest.example.test");
    await page
      .locator('select:has(option[value="Issuer/ca"])')
      .selectOption("Issuer/ca");
    await button("Open advanced request").click();
    await page.getByLabel(/^New TLS Secret/).fill("leaf-tls");
    await page.getByLabel(/^Requested lifetime/).fill("48h");
    await page.getByLabel(/^Renew before expiry/).fill("12h");
    await page.getByLabel(/^Retained request revisions/).fill("10");
    await page.getByText("Key and usage settings", { exact: true }).click();
    await page.getByLabel("Key algorithm").selectOption("ECDSA");
    await page.getByLabel("Key size (bits)").fill("256");
    await page.getByLabel("Key rotation policy").selectOption("Always");
    await button("Review request").click();
    await page.getByLabel("Confirm certificate name").fill("leaf");
    const done = page.waitForResponse(
      (r) => r.url().endsWith("/pki/change") && r.request().method() === "POST",
    );
    await page
      .locator('button[type="submit"]')
      .filter({ hasText: "Request certificate" })
      .click();
    assert.equal((await done).status(), 200);
    console.log("Browser requested the reviewed leaf policy");
  } else if (stage === "renew") {
    await goto("scope=" + ns + "&certificate=leaf");
    await button("Renew now").click();
    await button("Review renewal").click();
    await page.getByLabel("Confirm certificate name").fill("leaf");
    const done = page.waitForResponse(
      (r) => r.url().endsWith("/pki/change") && r.request().method() === "POST",
    );
    await page
      .locator('button[type="submit"].primary')
      .filter({ hasText: "Renew now" })
      .click();
    assert.equal((await done).status(), 200);
    console.log("Browser submitted reviewed renewal");
  } else if (stage === "issuer") {
    await goto("tab=issuers&issuerAction=create");
    await page
      .locator('select[aria-label="Scope"]')
      .selectOption("ClusterIssuer");
    await page
      .getByLabel("Issuer name", { exact: true })
      .fill(ns + "-bootstrap");
    await page
      .locator('select[aria-label="Provider"]')
      .selectOption("selfSigned");
    await button("Continue").click();
    await button("Review issuer").click();
    await page.getByLabel("Confirm issuer name").fill(ns + "-bootstrap");
    await screenshot("issuer-review");
    const done = page.waitForResponse(
      (r) =>
        r.url().endsWith("/pki/issuers") && r.request().method() === "POST",
    );
    await button("Create issuer").click();
    assert.equal((await done).status(), 202);
    console.log("Browser created the reviewed ClusterIssuer");
  } else {
    const cdp = await ctx.newCDPSession(page);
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
    await goto("tab=health");
    await page.getByRole("heading", { name: "Delivery coverage" }).waitFor();
    await goto("tab=history");
    await page.getByRole("heading", { name: "Certificate history" }).waitFor();
    await page.getByRole("link", { name: "leaf", exact: true }).first().waitFor();
    await goto("scope=" + ns + "&certificate=leaf");
    await button("Inspect public certificate").click();
    await page.getByText(/stored leaf matches the owned CertificateRequest/).waitFor();
    console.log("Browser verified Health, scoped History and issued-to-stored comparison");
    await goto("tab=calendar&calendar=agenda");
    await button("Download calendar snapshot").waitFor();
    const calendar = await download("Download calendar snapshot", "trial.ics");
    assert.match(calendar.toString(), /BEGIN:VEVENT/);
    assert.match(calendar.toString(), /leaf/);
    await screenshot("calendar");
    await page.setViewportSize({ width: 390, height: 844 });
    await screenshot("calendar-phone");
    await page.setViewportSize({ width: 1440, height: 940 });
    await goto("scope=" + ns + "&certificate=leaf");
    await button("Export").waitFor();
    await screenshot("detail");
    await button("Export").click();
    await button("Register passkey").waitFor();
    await button("Review export").click();
    await download("Download", "chain.pem");
    for (const [format, file] of [
      [/^Leaf certificate Public/, "leaf.pem"],
      [/^Leaf certificate \(DER\)/, "leaf.der"],
      [/^CA certificates/, "ca.pem"],
    ]) {
      await radio(format).check();
      await button("Review export").click();
      await download("Download", file);
    }
    const kube = (...args) =>
      execFileSync("kubectl", ["-n", ns, ...args], { encoding: "utf8" });
    const password = readFileSync(0, "utf8");
    await radio(/PKCS#12 bundle/).check();
    await button("Register passkey").click();
    const credential = JSON.parse(
      await page
        .getByLabel("Public credential for the policy administrator")
        .inputValue(),
    );
    const policy = {
      grants: [
        {
          actor: "admin",
          namespace: ns,
          certificate: "leaf",
          public: true,
          exporter: "tester",
          credential,
        },
      ],
    };
    kube(
      "patch",
      "configmap",
      "exports",
      "--type=merge",
      "-p",
      JSON.stringify({ data: { "policy.json": JSON.stringify(policy) } }),
    );
    for (let i = 0; i < 45; i++) {
      await page
        .locator("#main")
        .getByRole("button", { name: "Refresh", exact: true })
        .click();
      if (
        await button("Register a replacement passkey")
          .waitFor({ timeout: 3000 })
          .then(
            () => true,
            () => false,
          )
      )
        break;
    }
    await button("Register a replacement passkey").waitFor();
    for (const [format, file] of [
      [/PKCS#12 bundle/, "leaf.pfx"],
      [/^Private key/, "leaf-key.pem"],
    ]) {
      await radio(format).check();
      await button("Review export").click();
      await page
        .getByLabel("Type " + ns + "/leaf to confirm")
        .fill(ns + "/leaf");
      await page.locator('input[name="password"]').fill(password);
      await page.locator('input[name="repeat"]').fill(password);
      await download("Verify and download", file);
    }
    console.log("Browser calendar and six downloads completed");
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
