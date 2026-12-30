import { immutable } from "../fixtures/immutable.mjs";
import { base, newContext } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

function capacityTests(newContext, base) {
  const scope = "lab";
  const plan = "/api/v1/namespaces/lab/operations/capacity/preview";
  const amounts = immutable({ cpu: "4000m", memory: "8Gi", pods: "100" });
  const used = immutable({ cpu: "250m", memory: "128Mi", pods: "1" });
  const remaining = immutable({ cpu: "3750m", memory: "8064Mi", pods: "99" });
  const node = immutable({
    name: "worker-a", uid: "node-a", architecture: "arm64", ready: "Ready",
    allocatable: amounts, requested: used, remaining, placed: 0, findings: [],
    contributors: [{ namespace: scope, kind: "Deployment", name: "sample", requests: used }],
  });
  const snapshot = immutable({
    observedAt: "2026-12-28T12:00:00Z", outcome: "snapshot", coverage: "cluster",
    nodesState: "available", podsState: "available", metricsState: "disabled",
    quotaState: "unchecked", defaultsState: "unchecked", volumeState: "unchecked",
    architectures: [{ ...node, nodes: 1 }], nodes: [node], findings: [],
    current: 0, additional: 0, placed: 0,
  });
  function preview(body, n) {
    const requests = {
      cpu: body.requests?.cpu ?? "0",
      memory: body.requests?.memory ?? "0",
      pods: "1",
    };
    const additional = body.replicas + (body.surge ?? 0);
    const afterPlacement = {
      cpu: (3750 - additional * Number.parseInt(requests.cpu, 10)) + "m",
      memory: (8064 - additional * Number.parseInt(requests.memory, 10)) + "Mi",
      pods: String(99 - additional),
    };
    return {
      ...snapshot, observedAt: new Date(Date.parse(snapshot.observedAt) + n * 1000).toISOString(),
      outcome: "estimated", additional, placed: additional, requests,
      quotaState: "available", defaultsState: "available", volumeState: "available",
      architectures: [{ ...node, nodes: 1, remaining: afterPlacement }],
      nodes: [{ ...node, placed: additional, remaining: afterPlacement }],
    };
  }

  async function fixture(t, respond = (route, body, n) => route.fulfill({ json: preview(body, n) })) {
    const context = await newContext(t, {
      viewport: { width: 320, height: 640 }, colorScheme: "dark", hasTouch: true,
      timezoneId: "UTC", serviceWorkers: "block", reducedMotion: "reduce",
    });
    const errors = [];
    const posts = [];
    t.after(async () => {
      assert.deepEqual(errors, [], "Unexpected fixture or browser error");
    });
    await context.route("**/*", (route) => {
      const req = route.request();
      const url = new URL(req.url());
      if (url.origin !== base()) {
        errors.push("External request " + url.origin);
        return route.abort();
      }
      if (!url.pathname.startsWith("/api/v1/")) return route.continue();
      const path = url.pathname;
      const send = (json) => route.fulfill({ json });
      if (req.method() === "POST" && path === plan) {
        const body = req.postDataJSON();
        posts.push(body);
        return respond(route, body, posts.length);
      }
      if (req.method() === "GET") {
        switch (path) {
          case "/api/v1/session":
            return send({ authenticated: true, mode: "managed", username: "qa-admin", role: "administrator",
              allNamespaceAdmin: true, writable: false, clusterName: "Capacity fixture" });
          case "/api/v1/capabilities":
            return send({ modules: ["workloads"], features: ["workloads"] });
          case "/api/v1/operations/capacity":
            return send(snapshot);
          case "/api/v1/desk/workspaces":
          case "/api/v1/managed-namespaces":
            return send({ items: [] });
          case "/api/v1/inventory":
            return send({ nodes: [], vms: [], disks: [], warnings: [] });
          case "/api/v1/events":
            return route.fulfill({ status: 204 });
        }
      }
      errors.push(req.method() + " " + path);
      return route.fulfill({ status: 404, json: { message: "Unexpected local route" } });
    });
    const page = await context.newPage();
    page.setDefaultTimeout(3500);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(base() + "/#/capacity?namespace=" + scope + "&preview=true");
    const body = page.locator(".capacity-plan");
    const form = body.locator("form");
    const input = (name) => form.getByLabel(name, { exact: true });
    const button = (name) => body.getByRole("button", { name, exact: true });
    await body.getByRole("heading", { name: "Capacity by architecture", exact: true }).waitFor();
    await input("CPU request").waitFor();
    return { page, body, form, input, button, posts };
  }

  async function fill(f, replicas, cpu = "500m", memory = "256Mi") {
    await f.input("Replicas").fill(String(replicas));
    await f.input("CPU request").fill(cpu);
    await f.input("Memory request").fill(memory);
  }
  const estimate = (f) => f.button("Estimate placement").press("Enter");
  const fit = (f, n) => f.body.getByRole("heading", { name: "Estimated fit for " + n + " of " + n + " additional pods" });

  async function revalidateSession(page) {
    const [session] = await Promise.all([
      page.waitForResponse("**/api/v1/session"),
      page.evaluate(() => window.dispatchEvent(new Event("focus"))),
    ]);
    assert.equal(session.status(), 200);
    await session.finished();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
  }

  test("CD-BUG-0044 CPU and memory entries made only of spaces do not submit a zero-resource preview", async (t) => {
    const f = await fixture(t);
    await fill(f, 2, "   ", "   ");
    await estimate(f);
    await f.page.waitForFunction(() => {
      const scope = document.querySelector(".capacity-plan");
      return !!scope.querySelector(".capacity-form [role=alert], .capacity-form input:invalid") ||
        scope.querySelector(".capacity-summary h2").textContent.startsWith("Estimated fit");
    });
    assert.deepEqual(f.posts, [], "Whitespace satisfies browser REQUIRED input but parsing drops both request amounts and submits");
  });

  test("CD-BUG-0045 routine session revalidation preserves a draft after filtering the results table", async (t) => {
    const f = await fixture(t);
    await fill(f, 3);
    await estimate(f);
    await fit(f, 3).waitFor();
    const search = f.body.getByRole("textbox", { name: "Search Capacity by node" });
    await search.fill("worker-a");
    await f.page.waitForURL((url) => url.hash.includes("capacity-q=worker-a"));
    assert.equal(await f.input("Replicas").inputValue(), "3");
    await revalidateSession(f.page);
    const actual = {
      replicas: await f.input("Replicas").inputValue(),
      cpu: await f.input("CPU request").inputValue(),
      memory: await f.input("Memory request").inputValue(),
      preview: await fit(f, 3).isVisible(),
    };
    await f.input("CPU request").scrollIntoViewIfNeeded();
    assert.deepEqual(actual, { replicas: "3", cpu: "500m", memory: "256Mi", preview: true });
  });
}

export default function register() {
  capacityTests(newContext, () => base);
}
