import { immutable } from "../fixtures/immutable.mjs";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

const image = "registry.example/team/relay@sha256:" + "a".repeat(64);
const defaults = immutable({
  image, replicas: 1, cpuRequest: "100m", memoryRequest: "128Mi",
  ports: [8080], volumes: [], variables: [], requiresPullSecret: false, askHostname: false,
});
const latest = immutable({
  schemaVersion: 1, id: "relay", owner: "qa-owner", owned: true,
  revision: 2, digest: "a".repeat(64), defaults,
});
const earlier = immutable({
  ...latest, revision: 1, digest: "b".repeat(64),
  defaults: {
    ...defaults, architecture: "arm64", cpuLimit: "1",
    readiness: { path: "/healthz", port: 8080, initialDelaySeconds: 0, periodSeconds: 10 },
  },
});

function deploymentRegressionTests({ fixture, access, base }) {
  async function draft(t, width, colorScheme) {
    const { page } = await fixture(t, { touch: width === 320 });
    await page.setViewportSize({ width, height: width === 320 ? 720 : 900 });
    await page.emulateMedia({ colorScheme });
    await access(page, "administrator");
    await page.route("**/namespaces/lab/image-registries*", route => route.fulfill({ json: { items: [] } }));
    await page.route("**/api/v1/private-templates**", route => {
      const path = new URL(route.request().url()).pathname;
      return route.fulfill({ json: path.endsWith("/1") ? earlier :
        path.endsWith("/2") ? latest : { persistent: true, items: [latest] } });
    });
    await page.goto(base() + "/#/deploy?namespace=lab");
    const ui = page.locator(".image-studio");
    const field = name => ui.getByLabel(name, { exact: true });
    const button = name => ui.getByRole("button", { name, exact: true });
    async function select() {
      await button("Private templates").press("Enter");
      await ui.getByRole("button", { name: /relay · qa-owner/ }).press("Enter");
      await button("Use template").waitFor();
    }
    return { page, field, button, ui, select };
  }

  for (const width of [320, 1440]) for (const theme of ["light", "dark"]) {
    test(`CD-BUG-0014 entering Templates preserves keyboard focus at ${width} ${theme}`, async t => {
      const { page, field, button, ui } = await draft(t, width, theme);
      await field("Container image").fill(image);
      await field("Workload name").fill("local-draft");
      // Reach the new control as soon as React inserts it, before the next
      // animation frame. A deferred focus reset would swallow Enter.
      await ui.evaluate(root => {
        const observer = new MutationObserver(() => {
          const next = Array.from(root.querySelectorAll("button")).find(b => b.textContent === "Export template");
          if (!next) return;
          observer.disconnect();
          next.focus();
        });
        observer.observe(root, { childList: true, subtree: true });
      });
      await button("Save as private template").press("Enter");
      const control = button("Export template");
      await control.waitFor();
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
      assert.ok(await control.evaluate(el => el === document.activeElement), "Export lost keyboard focus");
      const [download] = await Promise.all([page.waitForEvent("download"), page.keyboard.press("Enter")]);
      assert.equal(download.suggestedFilename(), "workload-template.json");
    });

    test(`CD-BUG-0001 leaving an unsaved draft requires consent at ${width} ${theme}`, async t => {
      const { page, field } = await draft(t, width, theme);
      await field("Workload name").fill("campaign-notes");
      await field("Container image").fill(image);
      const warnings = [];
      page.on("dialog", async dialog => {
        warnings.push(dialog.message());
        await dialog.dismiss();
      });
      if (width === 320) await page.getByRole("button", { name: "Open navigation" }).click();
      const nav = page.getByRole("navigation", { name: "Main navigation" });
      await nav.getByRole("link", { name: "Dashboard", exact: true }).click();
      await page.waitForFunction(() => location.hash.startsWith("#/deploy") || document.querySelector('main[data-page="dashboard"]'));
      if (!warnings.length) await page.goBack();
      await field("Container image").waitFor();
      assert.equal(await field("Workload name").inputValue(), "campaign-notes");
      assert.equal(await field("Container image").inputValue(), image);
      assert.match(warnings[0], /unsaved deployment/i);
      await page.evaluate(() => { location.hash = "#/deploy?namespace=other"; });
      await page.waitForURL("**/#/deploy?namespace=lab");
      assert.equal(await field("Workload name").inputValue(), "campaign-notes");
      assert.equal(warnings.length, 2);
    });

    test(`CD-BUG-0012 leaving the picker cancels a late template selection at ${width} ${theme}`, async t => {
      const { page, field, button, select } = await draft(t, width, theme);
      const local = image.replace("relay", "local");
      await field("Container image").fill(local);
      await field("Workload name").fill("local-draft");
      await select();
      const deliver = Promise.withResolvers();
      const url = "**/private-templates/relay/versions/2";
      await page.route(url, async route => {
        await deliver.promise;
        await route.fulfill({ json: latest }).catch(async error => {
          if (!await route.request().failure()) throw error;
        });
      });
      try {
        const [request] = await Promise.all([page.waitForRequest(url), button("Use template").press("Enter")]);
        await button("Back to draft").press("Enter");
        await field("Workload name").fill("local-edited");
        deliver.resolve();
        const response = await request.response();
        if (response) await response.finished();
        await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
        assert.equal(await field("Workload name").inputValue(), "local-edited");
        assert.equal(await field("Container image").inputValue(), local);
      } finally {
        deliver.resolve();
      }
    });

    test(`CD-BUG-0013 template comparison includes removed fields at ${width} ${theme}`, async t => {
      const { ui, select } = await draft(t, width, theme);
      await select();
      await ui.getByRole("combobox", { name: /^Revision/ }).selectOption("1");
      const comparison = await ui.getByText(/Changed since revision 1/).innerText();
      for (const key of ["architecture", "cpuLimit", "readiness"]) assert.ok(comparison.includes(key), comparison);
    });

    test(`CD-BUG-0014 changing a port keeps exported probes and Service bound at ${width} ${theme}`, async t => {
      const { page, field, button, ui } = await draft(t, width, theme);
      await field("Container image").fill(image);
      await field("Workload name").fill("local-draft");
      await ui.locator("summary").filter({ hasText: "Networking and health" }).press("Enter");
      await field("Container port").fill("8080");
      await field("Readiness probe").check();
      await field("HTTP path").fill("/healthz");
      await field("Liveness probe").check();
      await ui.getByLabel("HTTP path", { exact: true }).last().fill("/livez");
      await field("Create a private ClusterIP Service").check();
      await field("Container port").fill("8181");
      for (const select of await ui.getByRole("combobox", { name: /Probe port|Target port/ }).all())
        assert.equal(await select.inputValue(), "8181");
      await button("Save as private template").press("Enter");
      const [download] = await Promise.all([page.waitForEvent("download"), button("Export template").press("Enter")]);
      const buffer = await readFile(await download.path());
      const exported = JSON.parse(buffer).defaults;
      assert.deepEqual(exported.ports, [8181]);
      assert.equal(exported.readiness.port, 8181);
      assert.equal(exported.liveness.port, 8181);
      assert.equal(exported.targetPort, 8181);
      await field("Import template file").setInputFiles({ name: "template.json", mimeType: "application/json", buffer });
      await ui.getByText(/Fresh draft/).waitFor();
    });
  }
}

export default function register() {
  deploymentRegressionTests({ fixture, access, base: () => base });
}
