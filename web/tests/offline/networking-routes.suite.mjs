import assert from "node:assert/strict";
import { test } from "node:test";
import { base } from "../fixtures/runtime.mjs";
import { networkFixture, sampleService } from "../fixtures/network.mjs";
import { dnsFixture } from "../fixtures/dns.mjs";

function trace(t, page) {
  const requests = [], failures = [];
  page.on("request", request => {
    const url = new URL(request.url());
    if (url.pathname.startsWith("/api/v1/"))
      requests.push(request.method() + " " + url.pathname.slice(8) + url.search);
  });
  page.on("pageerror", error => failures.push(error.message));
  page.on("requestfailed", r => {
    if (r.failure()?.errorText !== "net::ERR_ABORTED") failures.push(new URL(r.url()).pathname);
  });
  t.after(() => {
    assert.deepEqual(failures, []);
    assert.deepEqual(requests.filter(r => !r.startsWith("GET ") || r.startsWith("GET inventory")), []);
    if (process.env.DESK_NETWORK_TRACE) t.diagnostic(JSON.stringify(requests));
  });
  return requests;
}

export default function register() {
  for (const [resource, parameter, name] of [["ingresses", "ingress", "front"], ["load-balancers", "service", "web"]]) {
    test("Networking route " + resource + " follows the selected identity on refresh and Back", async t => {
      const { page, ingress, reply } = await networkFixture(t);
      const calls = trace(t, page);
      const path = scope => "namespaces/" + scope + "/" + resource + "/" + name;
      const target = scope => base + "/#/" + resource + "?scope=" + scope + "&" + parameter + "=" + name;
      for (const scope of ["lab", "other"]) {
        const row = resource === "ingresses" ? ingress : sampleService();
        await reply(path(scope), { ...row, namespace: scope, uid: scope + "-id", addresses: [scope + ".example.test"] });
      }
      await page.goto(target("lab"));
      const visible = scope => page.getByText(scope + ".example.test", {exact: true}).first();
      await visible("lab").waitFor();
      await page.goto(target("other"));
      await visible("other").waitFor();
      assert.equal(await visible("lab").count(), 0);
      const refresh = page.locator(".topbar .refresh");
      assert.equal(await refresh.count(), 1);
      const done = page.waitForResponse("**/" + path("other"));
      await refresh.focus();
      await page.keyboard.press("Enter");
      await done;
      await page.goBack();
      await visible("lab").waitFor();
      assert.equal(await visible("other").count(), 0);
      assert.deepEqual(calls.filter(c => c.includes("/" + resource + "/")), ["lab", "other", "other", "lab"].map(ns => "GET " + path(ns)));
    });
    checkBookmark({
      label: "Networking route " + resource, resource,
      bookmark: resource + "?scope=lab&" + parameter + "=" + name,
      match: "**/namespaces/lab/" + resource + "/" + name,
      disabled: /Enable Workloads or Virtual machines/, unavailable: /Could not verify networking access/,
    });
  }
  checkBookmark({
    label: "Storage route", resource: "storage/claims", bookmark: "storage",
    match: "**/storage/claims*", disabled: /Enable Workloads or Disks/, unavailable: /Could not verify storage access/,
  });
  function checkBookmark({label, resource, bookmark, match, disabled, unavailable}) {
    for (const outcome of ["disabled", "unavailable"]) {
      test(label + " waits for access when capabilities are " + outcome, async t => {
        const { page } = await networkFixture(t);
        const calls = trace(t, page);
        const gate = Promise.withResolvers();
        await page.route("**/api/v1/capabilities*", async route => {
          await gate.promise;
          return outcome === "disabled"
            ? route.fulfill({json:{modules: [], features: []}})
            : route.fulfill({status:503, json:{message:"Unavailable"}});
        });
        try {
          await page.goto(base + "/#/" + bookmark);
          await page.getByText("Checking access…", {exact:true}).first().waitFor({timeout:2500});
          assert.deepEqual(calls.filter(c => c.includes(resource)), []);
        } finally {
          gate.resolve();
        }
        const message = outcome === "disabled" ? disabled : unavailable;
        await page.getByText(message).waitFor({ timeout: 3000 });
        assert.deepEqual(calls.filter(c => c.includes(resource)), []);
        if (outcome === "unavailable") {
          await page.route("**/api/v1/capabilities*", r => r.fulfill({json:{modules: []}}));
          const resumed = page.waitForRequest(match);
          await page.locator(".topbar .refresh").press("Enter");
          await resumed;
        }
      });
    }
  }
  test("Networking route DNS removes an active record after loss of access", async t => {
    const {page, name} = await dnsFixture(t);
    const calls = trace(t, page);
    await page.goto(base + "/#/dns?namespace=lab");
    await page.getByRole("link", {name}).press("Enter");
    await page.getByRole("heading", {name, exact: true}).first().waitFor();
    await page.route("**/api/v1/session", r => r.fulfill({json: {
      mode: "managed", username: "viewer", role: "viewer", authenticated: true, writable: false,
    }}));
    const before = calls.filter(c => c.startsWith("GET dns/")).length;
    await page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-session-expired")));
    await page.getByText(/DNS administration requires/).waitFor();
    assert.equal(await page.getByRole("button", {name:"Edit record"}).count(), 0);
    assert.equal(calls.filter(c => c.startsWith("GET dns/")).length, before);
  });
  test("Networking route recovers an expired Ingress chunk and reconnects without writing", async t => {
    const { page, writes } = await networkFixture(t);
    const chunk = /\/assets\/ingresses-[\w-]+\.js$/;
    await page.route(chunk, route => route.fulfill({status:404, body:""}));
    await page.goto(base + "/#/ingresses?scope=lab&ingress=front");
    const reload = page.getByRole("alert").getByRole("button", {name:"Reload"});
    await reload.waitFor();
    await page.unroute(chunk);
    await reload.press("Enter");
    const rules = page.getByRole("heading", {name:"Routing rules"});
    await rules.waitFor();
    await page.context().setOffline(true);
    await page.waitForFunction(() => !navigator.onLine);
    const resumed = page.waitForResponse("**/namespaces/lab/ingresses/front");
    await page.context().setOffline(false);
    await (await resumed).finished();
    await rules.waitFor();
    assert.equal(await reload.count(), 0);
    assert.deepEqual(writes, []);
  });

  test("Workspace toolbar adapts to a narrow content area at double zoom", async t => {
    const { page, writes } = await networkFixture(t);
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(base + "/#/ingresses?scope=lab&ingress=front");
    await page.getByRole("heading", { name: "Routing rules" }).waitFor();
    await page.evaluate(() => { document.body.style.zoom = "200%"; });
    const search = page.getByRole("button", { name: /^Search Cluster Desk/ });
    await search.focus();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.keyboard.press("Enter");
    await page.getByRole("dialog").waitFor();
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    await page.waitForFunction(() => document.activeElement?.classList.contains("desk-find"));
    assert.deepEqual(writes, []);
  });
}
