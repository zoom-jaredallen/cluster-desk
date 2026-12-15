import test from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { existsSync } from "node:fs";
import { chromium } from "playwright-core";
import { createServer } from "vite";

// Exercise the isolated panel without requiring a configured cluster or session.
test("platform review preserves scope, recovers after denial and invalidates edited drafts", async (t) => {
  const entry = resolve("src/platform-fixture.tsx");
  const server = await createServer({
    configFile: false,
    server: { host: "127.0.0.1", port: 0 },
    esbuild: { jsx: "automatic" },
    plugins: [
      {
        name: "fixture",
        resolveId(id) {
          if (id === "/platform-fixture.tsx") return entry;
        },
        load(id) {
          if (id === entry)
            return `import React from "react";import {createRoot} from "react-dom/client"; import "./style.css";import {CertificatePlatform} from "./certificate-platform";createRoot(document.getElementById("root")).render(<CertificatePlatform namespace="lab" revision={0} writable={true}/>);`;
        },
      },
    ],
  });
  await server.listen();
  t.after(() => server.close());
  const mac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  const browser = await chromium.launch({
    executablePath:
      process.env.CHROME_BIN || (existsSync(mac) ? mac : undefined),
  });
  t.after(() => browser.close());
  for (const width of [1440, 390]) {
    const p = await browser.newPage({ viewport: { width, height: 900 } });
    p.setDefaultTimeout(5000);
    const errors = [];
    p.on("pageerror", (e) => errors.push(e.message));
    const root = server.resolvedUrls.local[0];
    await p.route(root, (r) =>
      r.fulfill({
        contentType: "text/html",
        body: '<!doctype html><meta name="viewport" content="width=device-width"><div id="root"></div><script type="module" src="/platform-fixture.tsx"></script>',
      }),
    );
    let reads = 0,
      attempts = 0;
    await p.route("**/api/v1/**", async (r) => {
      const request = r.request(),
        path = new URL(request.url()).pathname;
      if (path.endsWith("/desk/workspaces")) return r.fulfill({json:{items:[{id:"cert-manager",state:"bundled"}]}});
      if (path.endsWith("/installation")) {
        reads++;
        return r.fulfill({
          json: {
            namespace: "controllers",
            checks: [
              { kind: "API", name: "Bundle", state: "denied" },
              { kind: "API", name: "PrometheusRule", state: "available" },
            ],
            sources: [
              {
                uid: "uid-1",
                url: "https://github.com/example/lab/tree/main/clusters/lab",
                revision: "main@sha1:abc",
                chartVersion: "v1.21.2",
              },
            ],
            resources: [
              {
                kind: "HelmRelease",
                namespace: "delivery",
                name: "custom",
                uid: "uid-1",
                state: "Possible release",
              },
            ],
          },
        });
      }
      if (path.endsWith("/diagnostics"))
        return r.fulfill({
          json: {
            items: [
              {
                kind: "Deployment",
                name: "custom",
                namespace: "controllers",
                state: "Ready",
                detail: "2 of 2 ready",
              },
            ],
            warnings: [],
          },
        });
      if (path.endsWith("/plan"))
        return r.fulfill({
          json: {
            version: "v1.21.3",
            state: "review",
            manifest: "kind: HelmRelease",
            owner: "Existing installation",
            checks: [],
            digest: "sha256:example",
          },
        });
      assert.equal(path, "/api/v1/pki/installation/review");
      assert.equal(request.headers()["x-clusterdesk-request"], "1");
      assert.deepEqual(request.postDataJSON(), {
        kind: "PrometheusRule",
        name: "certificate-expiry",
        namespace: "lab",
        days: 14,
      });
      return ++attempts === 1
        ? r.fulfill({
            status: 403,
            json: { message: "Check read permission." },
          })
        : r.fulfill({
            json: {
              manifest: "kind: PrometheusRule",
              checks: ["Verify delivery."],
            },
          });
    });
    await p.goto(root);
    const toggle = p.getByText("Installation and optional controllers");
    await toggle.waitFor();
    assert.equal(reads, 0);
    await toggle.click();
    await p.getByText("Upgrade, recover or plan removal").click();
    await p.getByText("Compare catalog patch for custom").click();
    await p.getByText("+ version: v1.21.3", { exact: false }).waitFor();
    assert.equal(
      await p.getByText("Download installation manifest").count(),
      0,
    );
    assert.equal(
      await p.getByText("Review delivery and history").getAttribute("href"),
      "#/gitops?namespace=delivery&scope=delivery&kind=HelmRelease&name=custom&uid=uid-1",
    );
    assert.match(
      await p
        .getByText("Inspect rollout", { exact: true })
        .getAttribute("href"),
      /scope=controllers/,
    );
    await p.getByText("Trust, approval policy and expiry alerts").click();
    assert.ok(await p.getByText("Prepare trust bundle").isDisabled());
    assert.ok(
      await p.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (process.env.PLATFORM_SHOTS)
      await p.screenshot({
        path: process.env.PLATFORM_SHOTS + "/platform-" + width + ".png",
        fullPage: true,
      });
    await p.getByText("Prepare expiry alert").click();
    await p.getByText("Review manifest").click();
    await p.getByText("Check read permission.").waitFor();
    await p.getByText("Review manifest").click();
    await p.getByText("Download Git draft").waitFor();
    if (process.env.PLATFORM_SHOTS)
      await p.screenshot({
        path: process.env.PLATFORM_SHOTS + "/review-" + width + ".png",
      });
    await p.getByLabel("Warn before expiry (days)").fill("21");
    assert.equal(await p.getByText("Download Git draft").count(), 0);
    await p.keyboard.press("Escape");
    await p.getByRole("dialog").waitFor({ state: "detached" });
    assert.deepEqual(errors, []);
    await p.close();
  }
});
