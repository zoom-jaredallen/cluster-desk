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

  const audit = {
    action: "POST /api/v1/extensions/review", namespace: "lab",
    requestId: "audit-1", actor: "operator", resource: "private-viewer",
    time: "2026-12-12T05:00:02Z", status: 200,
  };

  test("Activity rejects malformed nested viewer evidence and recovers on retry", async t => {
    const { page } = await fixture(t);
    const bad = { ...audit, extension: {
      action: "remove", signer: "test", baseRevision: "old", targetRevision: "new",
      current: {
        name: "sample", enabled: true, verified: true, version: "v1", digest: "abc",
        permissions: [{ group: "test", version: "v1", resource: "samples", verb: "list", columns: null }],
      },
    }};
    let reads = 0;
    await page.route("**/api/v1/activity", r =>
      r.fulfill({ json: { items: [++reads === 1 ? bad : audit] } }));
    await page.goto(base() + "/#/activity");
    const alert = page.getByRole("alert").filter({ hasText: "Activity is incomplete" });
    await alert.getByRole("button", { name: "Retry" }).click();
    await page.getByText(audit.resource + " · lab", { exact: true }).waitFor();
    assert.equal(reads, 2);
  });

  test("Marketplace history stops a longer cursor cycle and purges rows after denial", async t => {
    const { page } = await fixture(t);
    const cursors = [];
    await page.route("**/api/v1/activity?*", r => {
      cursors.push(new URL(r.request().url()).searchParams.get("cursor"));
      if (cursors.length === 5) return r.fulfill({ status: 403, json: {} });
      return r.fulfill({ json: {
        items: [{ ...audit, requestId: "review-" + cursors.length }],
        next: cursors.length === 2 ? "second" : "first",
      } });
    });
    await page.goto(base() + "/#/marketplace?view=history");
    const older = page.getByRole("button", { name: "Load older activity" });
    await older.click();
    await page.locator(".activity-list li").nth(1).waitFor();
    await older.click();
    await page.getByRole("alert").filter({ hasText: "Activity is incomplete" }).waitFor();
    assert.equal(await older.count(), 0);
    await page.getByRole("button", { name: "Refresh", exact: true }).first().click();
    await older.click();
    await page.getByRole("alert").filter({ hasText: "403" }).waitFor();
    assert.equal(await page.getByText(audit.resource).count(), 0);
    assert.deepEqual(cursors, [null, "first", "second", null, "first"]);
  });

  test("changing history scope aborts the older page and drops previous evidence", async t => {
    const { page } = await fixture(t);
    const queries = [];
    await page.route("**/api/v1/activity?*", r => {
      const params = new URL(r.request().url()).searchParams;
      queries.push([params.get("namespace"), params.get("cursor")]);
      if (params.has("cursor")) return;
      return r.fulfill({ json: params.get("namespace") === "lab"
        ? { items: [audit], next: "old" } : { items: [] } });
    });
    await page.goto(base() + "/#/marketplace?view=history&namespace=lab");
    await page.getByText(audit.resource + " · lab").waitFor();
    const older = page.waitForRequest("**/api/v1/activity?*cursor=old");
    await page.getByRole("button", { name: "Load older activity" }).click();
    const inFlight = await older;
    const aborted = page.waitForEvent("requestfailed", r => r === inFlight);
    await page.goto(base() + "/#/marketplace?view=history&namespace=other");
    await aborted;
    await page.getByText("No recorded requests in this scope.").waitFor();
    assert.equal(await page.getByText(audit.resource).count(), 0);
    assert.deepEqual(queries, [["lab", null], ["lab", "old"], ["other", null]]);
  });

  test("stalled session and Activity GETs release queued refreshes without writes", async t => {
    const { page } = await fixture(t);
    // Shorten only the explicit read deadline. Keep native fetch cancellation.
    await page.addInitScript(() => {
      const timeout = AbortSignal.timeout.bind(AbortSignal);
      AbortSignal.timeout = ms => timeout(ms === 12000 ? 750 : ms);
    });
    const methods = [];
    page.on("request", r => {
      if (new URL(r.url()).pathname.startsWith("/api/")) methods.push(r.method());
    });
    let sessions = 0, history = 0;
    await page.route("**/api/v1/session", r => {
      if (++sessions === 1) return;
      return r.fulfill({ json: identity });
    });
    await page.route("**/api/v1/activity", r => {
      if (++history === 1) return;
      return r.fulfill({ json: { items: [audit] } });
    });
    const sessionAbort = page.waitForEvent("requestfailed", r => r.url().endsWith("/api/v1/session"));
    const sessionStart = page.waitForRequest("**/api/v1/session");
    await page.goto(base() + "/#/activity");
    await sessionStart;
    const historyStart = page.waitForRequest("**/api/v1/activity");
    await recheck(page);
    const [, first] = await Promise.all([sessionAbort, historyStart]);
    const historyAbort = page.waitForEvent("requestfailed", r => r === first);
    await recheck(page);
    await historyAbort;
    await page.getByText(audit.resource + " · lab", { exact: true }).waitFor();
    assert.equal(sessions, 3);
    assert.equal(history, 2);
    assert.ok(methods.every(method => method === "GET"));
  });

  test("failed built-in route keeps navigation across repeated failures and reload", async t => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/activity", r => r.fulfill({ json: { items: [audit] } }));
    const chunk = /\/assets\/activity-[\w-]+\.js$/;
    await page.route(chunk, r => r.fulfill({ status: 404, body: "" }));
    await page.goto(base() + "/#/activity");
    const reload = page.getByRole("alert").getByRole("button", { name: "Reload" });
    const nav = page.getByRole("navigation", { name: "Main navigation" });
    await reload.waitFor();
    await nav.getByRole("link", { name: "Dashboard" }).click();
    await page.getByText("Node metrics unavailable").first().waitFor({ state: "attached" });
    await nav.getByRole("link", { name: "Activity" }).click();
    await reload.waitFor();
    await page.unroute(chunk);
    await reload.click();
    await page.getByText(audit.resource + " · lab", { exact: true }).waitFor();
    assert.equal(await reload.count(), 0);
  });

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
      if (++reads === 2) return; // Keep a read running through the scope change.
      if (reads > 2) return r.fulfill({ status: 503, json: {} });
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
    const refresh = page.waitForRequest("**/desk/tasks?recent=true");
    await page.clock.fastForward(3100);
    const stale = await refresh;
    const aborted = page.waitForEvent("requestfailed", r => r === stale);
    grants = ["test"];
    await recheck(page);
    await Promise.all([aborted, tray.waitFor({ state: "hidden" })]);
    await page.clock.fastForward(31000);
    await page.waitForTimeout(150);
    assert.equal(reads, 3);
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

  const pending = {
    id: "task", uid: "vm", name: "pending-vm", namespace: "lab", action: "start",
    at: Date.now(), state: "Requested",
  };
  const unavailable = { status: 503, json: {} };
  for (const [scenario, failures, terminal] of [
    ["503 until completion", [unavailable, unavailable], { json: { items: [{ ...pending, state: "Observed" }] } }],
    ["503 until denial", [unavailable, unavailable], { status: 403, json: {} }],
    ["truncated JSON until session expiry", [
      { contentType: "application/json", body: '{"items":[' }, unavailable,
    ], { status: 401, json: {} }],
    ["malformed results until an empty list", [
      { json: {} }, { json: { items: {} } }, { json: { items: [null] } },
      { json: { items: [{ ...pending, state: "Invalid" }] } },
      { json: { items: [{ ...pending, state: "Observed" }, {}] } },
    ], { json: { items: [] } }],
  ]) {
    test("pending power tracking backs off after " + scenario, async t => {
      const { page } = await fixture(t);
      await page.clock.install();
      let reads = 0;
      await page.route("**/api/v1/session", r => r.fulfill({ json: {
        ...identity, backgroundPower: true,
      }}));
      const methods = [];
      page.on("request", r => {
        if (new URL(r.url()).pathname === "/api/v1/desk/tasks") methods.push(r.method());
      });
      await page.route("**/desk/tasks?recent=true", r => {
        reads++;
        return r.fulfill(reads === 1 ? { json: { items: [pending] } } : failures[reads - 2] ?? terminal);
      });
      await page.goto(base() + "/#/dashboard");
      const tray = page.locator(".tray-toggle");
      const count = tray.getByText("1 pending", { exact: true }).first();
      await count.waitFor({ state: "attached" });
      async function step(ms, expected) {
        await page.clock.fastForward(ms);
        await page.waitForTimeout(150);
        assert.equal(reads, expected);
      }
      await step(3100, 2);
      for (let i = 0; i < failures.length; i++) {
        assert.equal(await count.count(), 1);
        const delay = Math.min(6000 * 2 ** i, 30000);
        await step(delay - 1500, i + 2);
        await step(1900, i + 3);
      }
      if (terminal.json.items?.length) await tray.getByText("Observed", { exact: true }).waitFor({ state: "attached" });
      else await tray.waitFor({ state: "hidden" });
      await step(31000, failures.length + 2);
      assert.deepEqual(methods, Array(reads).fill("GET"));
    });
  }

  test("palette builds only for open searches and changed sources, preserving keyboard order", async t => {
    const { page, vms } = await fixture(t);
    // The complete search text of this single probe VM is normalised once per
    // index build. Count work in the production bundle without a timing budget.
    await page.addInitScript(() => {
      window.paletteBuilds = 0;
      const lower = String.prototype.toLowerCase;
      String.prototype.toLowerCase = function () {
        if (String(this) === "other-4999 Virtual machine · lab · Running vms") window.paletteBuilds++;
        return lower.call(this);
      };
    });
    for (let i = 2; i < 5000; i++) vms.push({ ...vms[0], name: "other-" + i, uid: "vm-" + i });
    await page.goto(base() + "/#/dashboard?namespace=lab");
    await page.getByRole("heading", { name: "Dashboard", exact: true }).first().waitFor();
    await page.waitForLoadState("networkidle");
    const builds = () => page.evaluate(() => window.paletteBuilds);
    const input = page.getByRole("combobox", { name: "Search resources and pages" });
    const selected = page.locator('#desk-results [aria-selected="true"]');
    assert.equal(await builds(), 0);
    await page.keyboard.press("Control+k");
    await input.waitFor();
    const opened = await builds();
    await page.getByLabel("Search section").selectOption("vms");
    await input.fill("virtual machine lab");
    await input.press("ArrowDown");
    assert.match(await selected.innerText(), /debian-test/);
    const rendered = () => page.evaluate(() =>
      new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    for (let i = 0; i < 5; i++) {
      await page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-view-change")));
      await rendered();
    }
    const redraws = await builds();
    const session = page.waitForResponse("**/api/v1/session");
    await recheck(page);
    await (await session).finished();
    await rendered();
    const rechecked = await builds();
    assert.match(await selected.innerText(), /debian-test/);
    vms[0].uid = "replacement";
    const refresh = page.waitForResponse("**/api/v1/inventory*");
    await page.evaluate(() => {
      window.dispatchEvent(new Event("offline"));
      window.dispatchEvent(new Event("online"));
    });
    await (await refresh).finished();
    await page.waitForFunction(before => window.paletteBuilds > before, rechecked);
    const updated = await builds();
    await input.press("ArrowUp");
    assert.match(await selected.innerText(), /pi-vm/);
    await input.press("Enter");
    await page.waitForURL(/uid=replacement/);
    await page.getByRole("heading", { name: "pi-vm", exact: true }).first().waitFor();
    const closed = await builds();
    await page.getByRole("button", { name: "Search Cluster Desk" }).click();
    await input.waitFor();
    const reopened = await builds();
    t.diagnostic(JSON.stringify({ opened, redraws, rechecked, updated, closed, reopened }));
    assert.equal(opened, 1);
    assert.equal(redraws, opened);
    assert.equal(rechecked, opened);
    assert.equal(updated, opened + 1);
    assert.equal(closed, updated);
    assert.equal(reopened, closed + 1);
  });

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
