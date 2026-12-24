import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { stat } from "node:fs/promises";
import { join } from "node:path";

async function gzipBytes(directory, files) {
  const sizes = await Promise.all(Array.from(files, f => stat(join(directory, f + ".gz"))));
  return sizes.reduce((sum, file) => sum + file.size, 0);
}

export function shellLifecycleTests(test, fixture, networkFixture, base, directory) {
  const identity = {
    mode: "managed", authenticated: true, username: "operator",
    role: "administrator", writable: true, allNamespaceAdmin: true,
  };
  const recheck = (page) =>
    page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-session-expired")));

  test("grant change discards displayed claims and aborts a late read for the same actor", async t => {
    const { page } = await fixture(t);
    let admin = true, reads = 0;
    await page.route("**/api/v1/session", r => r.fulfill({ json: admin ? identity : {
      ...identity, role: "viewer", writable: false, allNamespaceAdmin: false,
    }}));
    await page.route("**/api/v1/storage/claims", r => {
      if (++reads === 2) return; // Leave this refresh in flight until the downgrade.
      return r.fulfill({ json: { state: "available", items: [{
        name: admin ? "private-claim" : "public-claim", uid: "id-" + reads,
        namespace: "lab", phase: "Bound", requestedBytes: 10,
      }] } });
    });
    await page.goto(base() + "/#/storage");
    await page.getByText("private-claim", { exact: true }).waitFor();
    const refresh = page.waitForRequest("**/api/v1/storage/claims");
    await page.getByRole("button", { name: "Refresh", exact: true }).first().click();
    const stale = await refresh;
    await page.waitForLoadState("domcontentloaded");
    const aborted = page.waitForEvent("requestfailed", r => r === stale);
    admin = false;
    await recheck(page);
    await Promise.all([aborted, page.getByText("public-claim", { exact: true }).waitFor()]);
    assert.equal(await page.getByText("private-claim", { exact: true }).count(), 0);
    assert.equal(reads, 3);
  });

  test("task retries never carry pending rows into a new scope for the same actor", async t => {
    const { page } = await fixture(t);
    await page.clock.install();
    let grants = ["lab", "test"], reads = 0;
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      ...identity, allNamespaceAdmin: false, writeNamespaces: grants, backgroundPower: true,
    }}));
    await page.route("**/desk/tasks?recent=true", r => {
      if (++reads > 1) return r.fulfill({ status: 503, json: {} });
      return r.fulfill({ json: { items: [{
        id: "private", uid: "vm", name: "private-vm", namespace: "lab", action: "start",
        at: Date.now(), state: "Requested",
      }] } });
    });
    await page.goto(base() + "/#/dashboard");
    const tray = page.locator(".tray-toggle");
    await tray.waitFor();
    grants.reverse();
    const session = page.waitForResponse("**/api/v1/session");
    await recheck(page);
    await session;
    await page.waitForTimeout(150);
    assert.equal(reads, 1);
    grants = ["test"];
    await recheck(page);
    await tray.waitFor({ state: "hidden" });
    await page.clock.fastForward(31000);
    await page.waitForTimeout(150);
    assert.equal(reads, 2);
    assert.equal(await tray.count(), 0);
    assert.ok(await page.evaluate(() => !JSON.stringify(sessionStorage).includes("private-vm")));
  });

  test("a failed installed workspace keeps shell navigation and a Marketplace exit", async t => {
    const { page } = await fixture(t);
    const script = `window.installedBindings = Object.keys(ClusterDeskHost)
      .filter(key => ClusterDeskHost[key] !== undefined);
    var ClusterDeskCertificates = { Certificates(){
      throw Error("fixture render failure");
    }};`;
    const hash = createHash("sha384").update(script).digest("hex");
    await page.route("**/api/v1/desk/workspaces", r => r.fulfill({ json: {
      items: [{ id: "cert-manager", state: "installed", script: hash }],
    }}));
    await page.route("**/workspace-assets/cert-manager/*.js", r =>
      r.fulfill({ contentType: "text/javascript", body: script }));
    await page.goto(base() + "/#/certificates");
    const alert = page.getByRole("alert").filter({ hasText: /Certificate workspace unavailable/ });
    await alert.waitFor();
    const bindings = await page.evaluate(() => window.installedBindings);
    for (const name of ["toolbar", "deletion", "catalog", "addresses", "tasks", "react"])
      assert.ok(bindings.includes(name), name + " missing in installed override");
    await page.getByRole("navigation", { name: "Main navigation" }).waitFor();
    await alert.getByRole("link", { name: /Marketplace/ }).click();
    await page.waitForURL(/#\/marketplace/);
    await page.getByRole("heading", { name: "Marketplace", exact: true }).first().waitFor();
  });

  for (const denied of [false, true]) {
    test("pending power tracking backs off after 503 until " + (denied ? "denial" : "completion"), async t => {
      const { page } = await fixture(t);
      await page.clock.install();
      let reads = 0;
      await page.route("**/api/v1/session", r => r.fulfill({ json: {
        ...identity, backgroundPower: true,
      }}));
      await page.route("**/desk/tasks?recent=true", r => {
        assert.equal(r.request().method(), "GET");
        reads++;
        if (reads === 2 || reads === 3) return r.fulfill({ status: 503, json: {} });
        if (reads >= 4 && denied) return r.fulfill({ status: 403, json: {} });
        return r.fulfill({ json: { items: [{
          id: "task", uid: "vm", name: "pending-vm", namespace: "lab", action: "start",
          at: Date.now(), state: reads === 1 ? "Requested" : "Observed",
        }] } });
      });
      await page.goto(base() + "/#/dashboard");
      const tray = page.locator(".tray-toggle");
      await tray.getByText("1 pending", { exact: true }).first().waitFor({ state: "attached" });
      async function step(ms, expected) {
        await page.clock.fastForward(ms);
        await page.waitForTimeout(150);
        assert.equal(reads, expected);
      }
      await step(3100, 2);
      assert.equal(await tray.count(), 1);
      await step(3100, 2);
      await step(3100, 3);
      await step(6500, 3);
      await step(6000, 4);
      if (denied) await tray.waitFor({ state: "hidden" });
      else await tray.getByText("Observed", { exact: true }).waitFor({ state: "attached" });
      await step(31000, 4);
    });
  }

  test("cold VM delivery stays bounded and CDI reuses the same host", async t => {
    const { page } = await fixture(t);
    const files = new Set();
    page.on("request", r => {
      const path = new URL(r.url()).pathname;
      if (/\.(js|css)$/.test(path)) files.add(path);
    });
    await page.goto(base() + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).waitFor();
    await page.waitForLoadState("networkidle");
    const bytes = await gzipBytes(directory, files);
    t.diagnostic("Virtual machines " + bytes + " gzip bytes in " + files.size + " files");
    assert.ok(bytes <= 250000);
    assert.ok(files.size <= 27);
    await page.evaluate(() => { window.initialHost = window.ClusterDeskHost; });
    await page.goto(base() + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "Create blank disk" }).click();
    await page.getByRole("dialog").getByLabel("Disk name").waitFor();
    assert.ok(await page.evaluate(() => window.ClusterDeskHost === window.initialHost));
  });

  test("Certificates can still mount on an ABI 2 host without list sharing", async t => {
    const { page, reply, certificate } = await networkFixture(t);
    await page.addInitScript(() => {
      const define = Object.defineProperty;
      Object.defineProperty = function (target, key, descriptor) {
        if (target === window && key === "ClusterDeskHost") {
          Object.defineProperty = define;
          const host = descriptor.value;
          const { useVisitedResource, VisitedResource } = host.visited;
          descriptor = { value: Object.freeze({ ...host, visited: { useVisitedResource, VisitedResource } }) };
        }
        return define(target, key, descriptor);
      };
    });
    await reply("certificates?*", { state: "available", items: [certificate] });
    await page.goto(base() + "/#/certificates?namespace=lab");
    await page.getByLabel("Search certificates").waitFor({timeout:5000});
    assert.equal(await page.evaluate(() => window.ClusterDeskHost.visited.useActiveDirectory), undefined);
  });

  test("bundled certificates defer VM bindings and preserve host identity across workspaces", async t => {
    const { page, reply, certificate } = await networkFixture(t);
    const files = new Set();
    page.on("request", r => {
      const path = new URL(r.url()).pathname;
      if (/\.(js|css)$/.test(path)) files.add(path);
    });
    await reply("certificates?*", { state: "available", items: [certificate] });
    await page.goto(base() + "/#/certificates?namespace=lab");
    await page.getByLabel("Search certificates").waitFor();
    const bytes = await gzipBytes(directory, files);
    t.diagnostic("Certificates " + bytes + " gzip bytes in " + files.size + " files");
    assert.deepEqual([...files].filter(p => /\/(workspace-vm-bindings|catalog|git-vm)-/.test(p)), []);
    assert.ok(bytes <= 205000);
    assert.ok(files.size <= 10);
    await page.evaluate(() => { window.initialReact = window.ClusterDeskHost.react; });
    await reply("capabilities*", { modules: ["workloads", "certificates"] });
    await page.getByRole("button", { name: "Refresh", exact: true }).first().click();
    await page.getByRole("link", { name: "Virtual machines", exact: true }).first().click();
    await page.getByRole("button", { name: "pi-vm", exact: true }).waitFor();
    assert.ok(await page.evaluate(() => Object.isFrozen(window.ClusterDeskHost) &&
      window.ClusterDeskHost.react === window.initialReact && !!window.ClusterDeskHost.toolbar));
    await page.goto(base() + "/#/certificates?namespace=lab");
    await page.getByLabel("Search certificates").waitFor();
    assert.ok(await page.evaluate(() => window.ClusterDeskHost.react === window.initialReact));
  });
}
