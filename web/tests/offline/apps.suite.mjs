import { test } from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { settleLayout } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("Apps reads a single scoped inventory at 1, 10, 100, and 250 installations", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({ json: {
        authenticated: true, mode: "local", writable: true,
        persistentState: true, clusterName: "Home lab",
      } }),
    );
    let lists = 0, requests = 0, count = 1;
    await page.route("**/api/v1/management/app-installs", (r) => {
      lists++;
      return r.fulfill({ json: { items: [] } });
    });
    await page.route("**/api/v1/launcher*", (r) => {
      requests++;
      const items = Array.from({ length: count }, (_, i) => ({
        id: i.toString(16).padStart(32, "0"), namespace: "lab-" + i,
        name: "notes", uid: "release-" + i, title: "Notes " + i,
        package: { id: "notes" }, state: "endpointsReady",
      }));
      return r.fulfill({ json: {
        items: [{ ...items[0], chart: "notes", status: "Ready", address: "https://notes.example.test/" }],
        partial: false, installations: { items },
      } });
    });
    for (count of [1, 10, 100, 250]) {
      const started = performance.now();
      const response = page.waitForResponse((r) => r.url().includes("/api/v1/launcher"));
      if (count === 1) await page.goto(base + "/#/apps");
      else await page.getByRole("button", { name: "Refresh", exact: true }).click();
      const url = new URL((await response).url());
      assert.equal(url.searchParams.get("includeInstallations"), "true");
      const tiles = page.locator(".launch-item");
      await tiles.nth(count - 1).waitFor();
      t.diagnostic(count + " tiles visible after " + Math.round(performance.now() - started) + " ms");
      assert.equal(await tiles.count(), count);
      assert.equal(await page.getByRole("link", { name: /Open Notes/ }).count(), 1);
      assert.equal(lists, 0);
    }
    assert.equal(requests, 4);
  });

  test("Apps shows metadata while route checks are slow and suppresses partial addresses until retry", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({ json: {
        authenticated: true, mode: "local", writable: true,
        persistentState: true, clusterName: "Home lab",
      } }),
    );
    const op = {
      id: "a".repeat(32), namespace: "lab", name: "notes", uid: "live",
      title: "Notes", package: { id: "notes" }, state: "endpointsReady",
    };
    const slow = Promise.withResolvers();
    let requests = 0, lists = 0;
    await page.route("**/api/v1/namespaces/lab/management/app-installs", (r) => {
      lists++;
      return r.fulfill({ json: { items: [op] } });
    });
    await page.route("**/api/v1/launcher?namespace=lab&includeInstallations=true", async (r) => {
      requests++;
      if (requests === 2) await slow.promise;
      return r.fulfill({ json: {
        items: [{ ...op, chart: "notes", status: "Ready", address: "https://notes.example.test/" }],
        partial: requests === 2, installations: { items: [op] },
      } });
    });
    await page.goto(base + "/#/apps?namespace=lab");
    const open = page.getByRole("link", { name: /Open Notes/ });
    const access = page.getByRole("button", { name: /Check access for Notes/ });
    const refresh = page.getByRole("button", { name: "Refresh", exact: true });
    await open.waitFor();
    const started = performance.now();
    await refresh.click();
    try {
      await access.waitFor({ timeout: 3000 });
      t.diagnostic("metadata fallback visible after " + Math.round(performance.now() - started) + " ms");
      assert.equal(await open.count(), 0);
      assert.equal(lists, 1);
    } finally {
      slow.resolve();
    }
    await page.getByText("Checking apps…").waitFor({ state: "hidden" });
    assert.equal(await open.count(), 0);
    await refresh.click();
    await open.waitFor();
    assert.deepEqual([requests, lists], [3, 1]);
  });

  test("Apps keeps scoped installations available while refreshing routes and rejects stale joins", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({ json: {
        authenticated: true, mode: "local", writable: true,
        persistentState: true, clusterName: "Home lab",
      } }),
    );
    const op = {
      id: "a".repeat(32), namespace: "lab", name: "notes", uid: "live",
      title: "Notes", package: { id: "notes" }, state: "endpointsReady",
    };
    let lists = 0, routes = 0;
    let items = [op];
    await page.route("**/api/v1/namespaces/lab/management/app-installs", (r) => {
      lists++;
      return r.fulfill({ json: { items } });
    });
    const slow = Promise.withResolvers();
    await page.route("**/api/v1/launcher?namespace=lab*", async (r) => {
      if (++routes === 2) await slow.promise;
      return r.fulfill({ json: { items: [
        { ...op, chart: "notes", status:"Ready", address: "https://notes.example.test/" },
      ] } });
    });
    await page.goto(base + "/#/apps?namespace=lab");
    const open = page.getByRole("link", { name: /Open Notes/ });
    const access = page.getByRole("button", { name: /Check access for Notes/ });
    const refresh = page.getByRole("button", { name: "Refresh", exact: true });
    await open.waitFor();
    items = [{ ...op, uid: "replacement" }];
    await refresh.click();
    await access.waitFor();
    assert.equal(await open.count(), 0);
    assert.equal(
      await page.getByRole("link", { name: "Installed applications" }).getAttribute("href"),
      "#/marketplace?view=directory&namespace=lab",
    );
    assert.equal(await open.count(), 0);
    slow.resolve();
    const settled = () => page.getByText("Checking apps…").waitFor({ state: "hidden" });
    await settled();
    assert.equal(await open.count(), 0);
    items = [op, { ...op, id: "b".repeat(32) }];
    await refresh.click();
    await access.waitFor({state:"hidden"});
    await settled();
    assert.equal(await open.count(), 0);
    assert.equal(await page.locator(".launch-item").count(),0);
    items = [op];
    await refresh.click();
    await open.waitFor();
    assert.deepEqual([lists, routes], [4, 4]);
  });

  test("Apps separates launch, pinning, private access, and release management", async (t) => {
    const { page, calls } = await fixture(t);
    const app = { chart: "nginx", name: "desk-nginx", status: "Ready" };
    let uid = "stage-uid";
    await page.route("**/api/v1/launcher*", (route) =>
      route.fulfill({
        json: {
          partial: false,
          nodeName: "pi5",
          items: [
            {
              ...app,
              namespace: "lab",
              uid: "web",
              address: "https://lab.example.test/",
            },
            {
              ...app,
              namespace: "staging",
              uid,
              address: uid === "stage-uid" ? "https://old.example.test/" : "",
            },
            {
              ...app,
              name: "desk-pihole",
              chart: "pihole",
              namespace: "network",
              uid: "dns",
              address: "https://dns.example.test/admin/",
            },
            {
              ...app,
              name: "desk-home-assistant",
              chart: "home-assistant",
              namespace: "home",
              uid: "lights",
              address: "https://home.example.test/",
            },
          ],
        },
      }),
    );
    await page
      .context()
      .route("https://*.example.test/**", (r) =>
        r.fulfill({ body: "Application", contentType: "text/html" }),
      );
    await page.goto(base + "/#/apps");
    const search = page.getByRole("searchbox", { name: "Search installed apps" });
    await page.getByRole("link", { name: /Open NGINX · lab/ }).waitFor();
    await page.locator(".desk-cluster").getByText("pi5").waitFor();
    assert.equal(await page.locator(".launch-item").count(), 4);
    assert.equal(await page.locator(".launch-dock").count(), 0);
    assert.equal(
      await page.locator(".launcher").getByText("Workspace").count(),
      0,
    );
    assert.ok(!calls.find((c) => c.path.endsWith("infrastructure")));
    assert.equal(
      await page
        .locator(".topbar .shell-icon,.topbar .appearance-picker")
        .count(),
      0,
    );
    assert.equal(await page.getByText("127.0.0.1", { exact: true }).count(), 0);
    for (const width of [320, 390, 768, 1000, 1440, 5120]) {
      await page.setViewportSize({ width, height: width === 1000 ? 625 : 900 });
      await settleLayout(page);
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
      assert.ok(
        await page.evaluate(
          () =>
            document.querySelector(".topbar").getBoundingClientRect().bottom <
              innerHeight / 3 &&
            !document
              .elementFromPoint(innerWidth / 2, innerHeight - 10)
              ?.closest(".topbar,.brand"),
        ),
      );
      for (const selector of [
        ".topbar",
        ".brand",
        ".topbar :is(.mobile-menu,.compact-toggle):visible",
        ".topbar .refresh:visible",
        ".topbar .scope:visible",
        "#main-sidebar",
        ".app-search-slot input:visible",
      ]) {
        assert.equal(
          await page.locator(selector).count(),
          1,
          selector + " at " + width,
        );
      }
      assert.equal(
        await page
          .locator(".launcher :is(select,input[type=search]), .topbar .desk-find")
          .count(),
        0,
      );
      await page.evaluate(() =>
        Promise.all([...document.images].map((i) => i.decode().catch(() => {}))),
      );
      const row = await page
        .locator(".launch-item")
        .evaluateAll((els) => els.map((el) => el.getBoundingClientRect().top));
      assert.equal(
        row.filter((y) => y === row[0]).length,
        width < 500 ? 2 : width <= 768 ? 3 : 4,
        "first row at " + width,
      );
      if (process.env.DESK_APPS_SHOTS)
        await page.screenshot({
          animations: "disabled",
          path: resolve(process.env.DESK_APPS_SHOTS, "apps-" + width + ".png"),
        });
    }
    await page.setViewportSize({ width: 1366, height: 900 });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.waitForFunction(
      () => document.documentElement.classList.contains("vm-dark"),
      null,
      { timeout: 2500 },
    );
    await settleLayout(page);
    if (process.env.DESK_APPS_SHOTS) {
      await page.screenshot({
        animations: "disabled",
        path: resolve(process.env.DESK_APPS_SHOTS, "apps-dark.png"),
      });
    }
    await search.fill("nginx");
    await search.press("Enter");
    assert.equal(await page.evaluate(() => document.activeElement.tagName), "A");
    await page.keyboard.press("ArrowRight");
    assert.match(
      await page.evaluate(() =>
        document.activeElement.getAttribute("aria-label"),
      ),
      /staging/,
    );
    await page
      .getByRole("button", { name: /Options for NGINX · staging/ })
      .click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText("Edit launch address").click();
    await dialog.getByLabel("Existing web address").fill("javascript:alert(1)");
    await dialog.getByText("Review link").click();
    await dialog.getByRole("alert").waitFor();
    await dialog
      .getByLabel("Existing web address")
      .fill("https://stage.example.test/path");
    await dialog.getByText("Review link").click();
    await dialog.getByText("Confirm link").click();
    await search.fill("nginx staging");
    const [tab] = await Promise.all([
      page.waitForEvent("popup"),
      search.press("Enter"),
    ]);
    await tab.waitForLoadState();
    assert.equal(tab.url(), "https://stage.example.test/path");
    assert.ok(await tab.evaluate(() => window.opener === null));
    await tab.close();
    await page.bringToFront();
    await search.fill("");
    await page.getByRole("button", { name: /Options for NGINX · lab/ }).click();
    await dialog.getByText("Pin to top").click();
    await page.locator(".launch-dock .launch-item").waitFor();
    assert.equal(
      await page.getByRole("link", { name: /Open NGINX · lab/ }).count(),
      1,
    );
    await page.getByLabel("List view", { exact: true }).click();
    await page.getByRole("button", { name: "Add shortcut" }).click();
    await dialog.getByLabel("Name", { exact: true }).fill("My lab");
    await dialog
      .getByLabel("Existing web address")
      .fill("https://lab.example.test/custom");
    await dialog.getByText("Review link").click();
    await dialog.getByText("Confirm link").click();
    uid = "replacement";
    await page.reload();
    await search.waitFor();
    await page.getByRole("link", { name: /Open My lab/ }).waitFor();
    await page.locator(".launch-dock .launch-item").waitFor();
    assert.equal(await page.locator(".launch-item").count(), 5);
    await page.getByRole("button",{name:/Set up access for NGINX · staging/}).waitFor();
    assert.equal(await page.getByRole("link", { name: /staging/ }).count(), 0);
    assert.equal(
      await page.getByRole("link", { name: /Open NGINX · lab/ }).count(),
      1,
    );
    assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
    await page.getByLabel("Make Apps the start page").click();
    await page.goto(base + "/");
    await page.waitForURL("**/#/apps");
  });

  test("Apps links to Marketplace with one search and the same application scope", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/launcher*", (r) =>
      r.fulfill({ json: { items: [], partial: false } }),
    );
    await page.route("**/api/v1/catalog", (r) =>
      r.fulfill({ json: { entries: [] } }),
    );
    await page.route("**/api/v1/extensions", (r) =>
      r.fulfill({ json: { items: [], packages: [] } }),
    );
    await page.route("**/api/v1/namespaces/lab/management/marketapps", (r) =>
      r.fulfill({ json: { items: [], canCreate: true } }),
    );
    await page.goto(base + "/#/apps?namespace=lab");
    await page
      .locator("main")
      .getByRole("link", { name: "Marketplace", exact: true })
      .click();
    await page.getByRole("searchbox", { name: "Search apps" }).waitFor();
    assert.equal(await page.locator(".topbar .desk-find").count(), 0);
    for (const width of [320, 390, 1440, 5120]) {
      await page.setViewportSize({ width, height: 900 });
      await page.locator(".market-feature").first().waitFor();
      await settleLayout(page);
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
      if (process.env.DESK_APPS_SHOTS)
        await page.screenshot({
          animations: "disabled",
          path: resolve(process.env.DESK_APPS_SHOTS, "market-" + width + ".png"),
        });
    }
    await page.getByRole("searchbox", { name: "Search apps" }).fill("Pi-hole");
    assert.equal(await page.getByRole("link", { name: "Browse Pi-hole" }).count(), 0);
    // Saved legacy links still support managing existing releases.
    await page.goto(base + "/#/marketplace?namespace=lab&view=applications&chart=pihole");
    await page.getByRole("button", { name: "Configure Pi-hole" }).waitFor();
    assert.equal(
      await page.locator(".helm-target input,.helm-target select").count(),
      0,
    );
    assert.equal(await page.locator(".topbar .scope:visible").innerText(), "lab");
    assert.equal(await page.getByRole("button", { name: /^Refresh/ }).count(), 1);
    await page.getByRole("link", { name: "All applications" }).click();
    await page.getByRole("button", { name: "Configure NGINX" }).waitFor();
  });

  test("Apps uses the top bar to filter and refresh web destinations without a second copy", async (t) => {
    const { page } = await fixture(t);
    const items = ["lab", "staging"].map((namespace) => ({
      namespace,
      chart: "nginx",
      name: "desk-nginx",
      uid: namespace,
      status: "Ready",
      address: "https://" + namespace + ".example.test",
    }));
    let count = 0;
    await page.route("**/api/v1/launcher*", async (route) => {
      count++;
      await route.fulfill({
        json: {
          nodeName: "pi5",
          partial: false,
          items: [
            ...items,
            { ...items[0], uid: "unpublished", address: "" },
            {
              ...items[0],
              uid: "rejected",
              address: "https://service.namespace.svc",
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/apps?namespace=lab");
    const lab = page.getByRole("link", { name: /Open NGINX · lab/ });
    await lab.waitFor();
    assert.equal(await page.locator(".launch-item").count(), 3);
    assert.equal(await page.locator("a.launch-item").count(),1);
    await lab.hover();
    assert.equal(
      await lab
        .locator("strong svg")
        .evaluate((el) => getComputedStyle(el).opacity),
      "1",
    );
    const previous = count;
    await Promise.all([
      page.waitForResponse((r) => r.url().includes("launcher?namespace=lab")),
      page.getByRole("button", { name: "Refresh", exact: true }).click(),
    ]);
    assert.equal(count, previous + 1);
    await page.locator(".topbar .scope").click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "All namespaces" })
      .click();
    await page.getByRole("link", { name: /Open NGINX · staging/ }).waitFor();
    assert.equal(await page.locator(".launch-item").count(), 4);
    await page
      .locator("main")
      .getByRole("link", { name: "Marketplace", exact: true })
      .click();
    await page.getByRole("searchbox", { name: "Search apps" }).waitFor();
    assert.equal(await page.locator(".crumb-cluster").innerText(), "pi5");
  });
}
