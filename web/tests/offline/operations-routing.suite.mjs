import assert from "node:assert/strict";
import { test } from "node:test";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

async function operationsFixture(t) {
  const { page } = await fixture(t);
  const unexpected = [];
  page.on("request", request => {
    const { pathname, search } = new URL(request.url());
    if (pathname === "/api/v1/inventory" || pathname === "/api/v1/events")
      unexpected.push(pathname + search);
  });
  page.on("console", message => {
    if (message.type() === "error") unexpected.push(message.text());
  });
  page.on("requestfailed", request => {
    const reason = request.failure()?.errorText;
    if (reason !== "net::ERR_ABORTED") unexpected.push([reason, request.url()]);
  });
  page.on("response", response => {
    if (response.status() >= 400) unexpected.push([response.status(), response.url()]);
  });
  t.after(() => assert.deepEqual(unexpected, []));
  return page;
}

export default function register() {
  test("Operations routes leave shell inventory idle across deep links, Back, scope changes and reconnect", async t => {
    const page = await operationsFixture(t);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.emulateMedia({ colorScheme: "light" });
    let identity = {
      mode: "managed", authenticated: true, username: "operator",
      role: "administrator", writable: true, allNamespaceAdmin: true,
    };
    await page.route("**/api/v1/session", route => route.fulfill({ json: identity }));
    await page.route("**/operations/custom-resource-types?*", route => {
      const namespace = new URL(route.request().url()).searchParams.get("namespace");
      return route.fulfill({ json: { items: [], warnings: [identity.username + " as " + identity.role + " in " + namespace] } });
    });

    await page.goto(base + "/#/custom-resources?namespace=lab");
    const lab = page.getByText("operator as administrator in lab", { exact: true });
    await lab.waitFor();
    const refresh = page.locator(".topbar .refresh");
    const discovery = page.waitForResponse("**/operations/custom-resource-types?namespace=lab");
    await refresh.click();
    await discovery;
    await page.goto(base + "/#/application-trace?namespace=lab");
    await page.getByText("Open a current resource and choose Trace application.").waitFor();
    assert.equal(await refresh.count(), 0);
    await page.goBack();
    await lab.waitFor();

    await page.goto(base + "/#/custom-resources?namespace=other");
    await page.getByText("operator as administrator in other", { exact: true }).waitFor();
    identity = { ...identity, role: "viewer", writable: false, allNamespaceAdmin: false };
    await page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-session-expired")));
    const viewer = page.getByText("operator as viewer in other", { exact: true });
    await viewer.waitFor();
    await page.context().setOffline(true);
    await page.waitForFunction(() => !navigator.onLine);
    const resumed = page.waitForResponse("**/api/v1/session");
    await page.context().setOffline(false);
    await (await resumed).finished();
    await viewer.waitFor();

    identity = { ...identity, username: "observer" };
    await page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-session-expired")));
    await page.getByText("observer as viewer in other", { exact: true }).waitFor();
  });

  test("Operations routes load embedded custom resources only on the namespace Resources tab", async t => {
    const page = await operationsFixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.route("**/managed-namespaces*", route => route.fulfill({ json: { items: [
      { name: "lab", uid: "ns-lab", status: "Active", owner: "Cluster Desk", actions: [] },
    ] } }));
    const reads = [];
    page.on("request", request => {
      if (/\/assets\/custom-resources-.*\.js$/.test(request.url())) reads.push("screen");
    });
    await page.route("**/operations/custom-resource-types?*", route => {
      reads.push(new URL(route.request().url()).searchParams.get("namespace"));
      return route.fulfill({ json: { items: [], warnings: [] } });
    });
    await page.goto(base + "/#/namespaces?namespace=lab");
    const resources = page.getByRole("tab", { name: "Resources", exact: true });
    await resources.waitFor();
    assert.deepEqual(reads, []);
    await resources.click();
    await page.getByRole("heading", { name: "No accessible definitions in lab" }).waitFor();
    assert.equal(await page.locator(".cr-toolbar").getByText("lab", { exact: true }).count(), 0);
    assert.deepEqual(reads, ["screen", "lab"]);
  });

  test("Operations diagnostics loads node maintenance only with both grants", async t => {
    const page = await operationsFixture(t);
    const detail = "**/operations/nodes/worker?uid=node-1";
    const identity = {
      mode: "managed", authenticated: true, username: "operator", role: "administrator",
      writable: true, writeNamespaces: ["other"], nodeMaintenance: true,
    };
    const chunks = [];
    page.on("request", request => {
      if (/\/assets\/node-maintenance-.*\.js$/.test(request.url())) chunks.push(request.url());
    });
    await page.route("**/api/v1/session", route => route.fulfill({ json: identity }));
    await page.route(detail, route => route.fulfill({ json: {
      node: { name: "worker", uid: "node-1", architecture: "arm64", ready: "Ready", unschedulable: false },
      conditions: [], taints: [], capacity: [], podsState: "available", podCoverage: "cluster",
      pods: [], budgetsState: "available", budgets: [],
    } }));
    const status = page.getByRole("heading", { name: "Node status" });
    const cordon = page.getByRole("button", { name: "Cordon node", exact: true });
    async function recheck(grants) {
      Object.assign(identity, grants);
      const read = page.waitForResponse(detail);
      await page.evaluate(() => window.dispatchEvent(new Event("clusterdesk-session-expired")));
      await (await read).finished();
      await status.waitFor();
    }
    await page.goto(base + "/#/diagnostics?namespace=lab&node=worker&uid=node-1");
    await status.waitFor();
    assert.equal(await cordon.count(), 0);
    await recheck({ writeNamespaces: ["lab"], nodeMaintenance: false });
    assert.equal(await cordon.count(), 0);
    assert.deepEqual(chunks, []);
    await recheck({ nodeMaintenance: true });
    await cordon.waitFor();
    assert.equal(chunks.length, 1);
    await recheck({ nodeMaintenance: false });
    await cordon.waitFor({ state: "detached" });
  });

  test("Operations routes open no screen or shell inventory while Workloads is disabled", async t => {
    const page = await operationsFixture(t);
    await page.setViewportSize({ width: 320, height: 720 });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.route("**/api/v1/capabilities", route => route.fulfill({ json: { modules: [] } }));
    const reads = [];
    page.on("request", request => {
      const { pathname } = new URL(request.url());
      if (pathname.startsWith("/api/v1/operations/") ||
          /\/assets\/(fleet-overview|application-lifecycle|image-deployment-view|operational-intelligence|custom-resources|diagnostics-operations|limits|rollouts)-/.test(pathname))
        reads.push(pathname);
    });
    for (const pageName of ["clusters", "stacks", "deploy", "capacity", "alerts", "application-trace",
      "custom-resources", "diagnostics", "limits", "rollouts"]) {
      await page.goto(base + "/#/" + pageName + "?namespace=lab");
      await page.locator('main[data-page="' + pageName + '"]').getByText(/Enable Workloads in a full console session/).waitFor();
    }
    assert.deepEqual(reads, []);
  });
}
