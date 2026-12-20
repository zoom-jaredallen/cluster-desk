// Same-origin, read-only UI exercise. The caller owns authentication and timing.
import assert from "node:assert/strict";

export function allowedRequest(origin, url, method, signingIn) {
  const target = new URL(url);
  return target.origin === origin && (
    method === "GET" ||
    (signingIn && method === "POST" && target.pathname === "/auth/password" && !target.search)
  );
}

export async function exercise(page, origin, namespace) {
  const steps = {};
  const main = name => page.locator('main[data-page="' + name + '"]');
  async function visit(step, path, action, ready, scope) {
    const started = performance.now();
    const [response] = await Promise.all([
      page.waitForResponse(r => {
        const u = new URL(r.url());
        return u.origin === origin && u.pathname === "/api/v1/" + path &&
          r.request().method() === "GET" &&
          (scope === undefined || u.searchParams.get("namespace") === scope);
      }),
      action(),
    ]);
    assert.equal(response.status(), 200, step + " API status");
    const data = await response.json();
    assert.ok(data && typeof data === "object", step + " invalid response");
    if (path === "inventory") assert.ok(Array.isArray(data.nodes) && data.nodes.length);
    if (path === "modules/workloads") assert.ok(Array.isArray(data.items));
    await ready.waitFor({ state: "visible" });
    steps[step] = Math.round(performance.now() - started);
  }
  const go = hash => () => page.goto(origin + "/#/" + hash, { waitUntil: "domcontentloaded" });
  const dashboard = main("dashboard").getByRole("heading", { name: "Dashboard", exact: true });
  await visit("dashboard", "inventory", go("dashboard"), dashboard);
  await visit("refresh", "inventory", () => page.locator("header")
    .getByRole("button", { name: "Refresh", exact: true }).first().click(), dashboard);
  const workloads = main("workloads");
  await visit("scoped", "modules/workloads", go("workloads?namespace=" + encodeURIComponent(namespace)),
    workloads.getByRole("heading", { name: "Workloads", exact: true }), namespace);
  await visit("all", "modules/workloads", go("workloads"),
    workloads.getByRole("heading", { name: "Workloads", exact: true }), null);
  const next = workloads.getByRole("button", { name: "Next", exact: true }).first();
  let paged = false;
  if (await next.isVisible() && await next.isEnabled()) {
    await next.click();
    await workloads.getByRole("button", { name: "Previous", exact: true }).first().click();
    paged = true;
  }
  await visit("reconnect", "modules/workloads", async () => {
    await page.context().setOffline(true);
    await page.waitForFunction(() => !navigator.onLine);
    await page.context().setOffline(false);
  }, workloads);
  const marketplace = main("marketplace");
  await visit("discover", "catalog", go("marketplace"),
    marketplace.getByRole("button", { name: "Discover", exact: true }));
  await marketplace.getByRole("button", { name: "Installed resource viewers", exact: true }).click();
  await marketplace.getByText("Cluster controllers", { exact: true }).waitFor();
  await marketplace.getByRole("button", { name: "Discover", exact: true }).click();
  await marketplace.locator(".market-showcase").waitFor();
  return { steps, paged };
}
