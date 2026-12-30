import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (scope, name) => scope.getByRole("button", { name, exact: true });
const workload = name => "#/workloads?namespace=lab&q=" + name;

function navigationRecoveryTests(deskBrowser, base) {
  async function browser(t) {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await page.emulateMedia({ colorScheme: "dark" });
    return page;
  }

  async function workloads(t) {
    const page = await browser(t);
    await page.route("**/api/v1/modules/workloads*", r => r.fulfill({ json: {
      module: "workloads", warnings: [], items: ["alpha-worker", "beta-worker"].map(name => ({
        namespace: "lab", name, uid: name, kind: "Pod", status: "Running", fields: {}, detail: "1/1 Ready",
      })),
    } }));
    await page.goto(base() + "/" + workload("alpha-worker"));
    await button(page, "alpha-worker").waitFor();
    return page;
  }

  test("CD-BUG-0034 a mounted table follows bookmarks and history without saving preferences", async t => {
    const page = await workloads(t);
    const writes = [];
    page.on("request", req => {
      if (req.method() === "PUT" && req.url().endsWith("/desk/profile")) writes.push(req.url());
    });
    const search = page.getByLabel("Search resources", { exact: true });
    async function check(term) {
      await page.waitForURL(url => url.hash === workload(term));
      await button(page, term).waitFor({ timeout: 3000 });
      assert.equal(await search.inputValue(), term);
    }
    await page.evaluate(hash => {
      const a = document.createElement("a");
      a.href = hash;
      a.textContent = "Open beta bookmark";
      document.body.prepend(a);
    }, workload("beta-worker"));
    await page.getByText("Open beta bookmark").press("Enter");
    await check("beta-worker");
    await page.goBack();
    await check("alpha-worker");
    await page.goForward();
    await check("beta-worker");
    assert.deepEqual(writes, []);
  });

  const instances = "#/custom-resources?namespace=lab&crScope=lab&crType=widgets.qa.example.test&crVersion=";
  async function resources(t) {
    const page = await browser(t);
    const state = { reads: [], total: 650, expired: false, versions: ["v1", "v1beta1"] };
    await page.route("**/operations/custom-resource-types?*", r => r.fulfill({ json: {
      items: [{ typeId: "widgets", group: "qa.example.test", resource: "widgets", kind: "Widget",
        versions: state.versions, preferredVersion: "v1", scope: "Namespaced", confirmed: true, conditions: true }],
      warnings: [],
    } }));
    await page.route("**/namespaces/lab/custom-resources/**", r => {
      const params = new URL(r.request().url()).searchParams;
      const start = Number(params.get("cursor"));
      state.reads.push(start);
      if (state.expired && start) return r.fulfill({ status: 410, json: { message: "Continuation expired." } });
      return r.fulfill({ json: {
        total: state.total, nextCursor: start + 100 < state.total ? String(start + 100) : undefined,
        items: Array.from({ length: Math.min(100, state.total - start) }, (_, i) => ({
          uid: "row-" + (start + i), version: params.get("version"), createdAt: "2026-01-01T00:00:00Z",
          name: "relay-" + String(start + i).padStart(3, "0"), conditions: [{ type: "Ready", status: "False" }],
        })),
      } });
    });
    return { page, state, search: page.getByLabel("Search instances", { exact: true }) };
  }

  test("CD-BUG-0007 shared instance pages load bounded continuations and explain missing ranges", async t => {
    const { page, state } = await resources(t);
    const target = n => base() + "/" + instances + "v1&cr-size=100&cr-page=" + n;
    await page.goto(target(2));
    await button(page, "relay-100").waitFor({ timeout: 3000 });
    assert.deepEqual(state.reads, [0, 100]);
    state.reads.length = 0;
    await page.reload();
    await button(page, "relay-100").waitFor();
    assert.deepEqual(state.reads, [0, 100]);
    await page.goto(target(6));
    const warning = page.getByRole("alert").filter({ hasText: "Page 6" });
    await warning.waitFor();
    assert.deepEqual(state.reads, [0, 100, 200, 300, 400]);
    await button(page, "Load more").press("Enter");
    await button(page, "relay-500").waitFor();
    assert.equal(await warning.count(), 0);
    await page.goBack();
    await button(page, "relay-100").waitFor();
    state.total = 80;
    await page.reload();
    const absent = page.getByRole("alert").filter({ hasText: "Page 2" });
    await absent.waitFor();
    await button(absent, "Return to first page").press("Enter");
    await page.waitForURL(url => !url.hash.includes("cr-page="));
    await button(page, "relay-000").waitFor();
    state.total = 111;
    state.expired = true;
    await page.goto(target(2));
    await page.reload();
    await page.getByRole("alert").filter({ hasText: "Continuation expired" }).waitFor();
    await button(page, "Return to first page").press("Enter");
    await page.waitForURL(url => !url.hash.includes("cr-page="));
  });

  test("CD-BUG-0009 retired instance versions discard their filter on entry and refresh", async t => {
    const { page, state, search } = await resources(t);
    state.total = 40;
    state.versions = ["v1"];
    const beta = base() + "/" + instances + "v1beta1&cr-q=relay-012";
    async function corrected() {
      await page.getByRole("alert").filter({ hasText: "version is no longer available" }).waitFor();
      assert.equal(await page.getByLabel("Version", { exact: true }).inputValue(), "v1");
      assert.equal(new URL(page.url()).hash, instances + "v1");
      assert.equal(await search.inputValue(), "");
      await button(page, "relay-000").waitFor();
      await page.reload();
      await button(page, "relay-000").waitFor();
      assert.equal(await search.inputValue(), "");
      await search.fill("relay-007");
      await button(page, "relay-007").waitFor();
      assert.equal(await button(page, "relay-000").count(), 0);
    }
    await page.goto(beta);
    await corrected();
    state.versions.push("v1beta1");
    await page.reload();
    await button(page, "relay-007").waitFor();
    await page.goto(beta);
    await button(page, "relay-012").waitFor();
    assert.equal(await search.inputValue(), "relay-012");
    state.versions = ["v1"];
    await button(page, "Refresh discovery").press("Enter");
    await corrected();
  });

  test("CD-UI-0002 instance name search excludes conditions and retains the coverage warning", async t => {
    const { page, search } = await resources(t);
    await page.goto(base() + "/" + instances + "v1");
    await button(page, "relay-000").waitFor();
    await search.fill("ready");
    await page.getByText("Results cover 500 loaded instances.").waitFor();
    assert.equal(await page.locator("[data-cr-uid]").count(), 0);
    await page.getByText("No resources match these filters.").waitFor();
    await search.fill("LAY-499");
    await button(page, "relay-499").waitFor();
    await search.fill("relay-610");
    await page.getByText("No resources match these filters.").waitFor();
    await button(page, "Load more").press("Enter");
    await page.getByText("Results cover 600 loaded instances.").waitFor();
    await button(page, "Load more").press("Enter");
    await button(page, "relay-610").waitFor();
  });

  test("CD-BUG-0033 filtered favourites identify each destination and remove only that view", async t => {
    const page = await workloads(t);
    const search = page.getByLabel("Search resources", { exact: true });
    const terms = ["alpha-worker", "beta-worker", "worker".repeat(70)];
    for (const term of terms) {
      await search.fill(term);
      await page.waitForURL(url => url.hash === workload(term));
      const save = page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith("/desk/profile"));
      await button(page, "Add to favourites").first().press("Enter");
      await save;
    }
    const favourites = base() + "/#/favourites?namespace=lab";
    const links = page.locator(".library-item a");
    const removals = page.locator(".library-item button");
    await page.goto(favourites);
    await links.nth(2).waitFor();
    await page.reload();
    await links.nth(2).waitFor();
    const names = await links.allInnerTexts();
    const labels = await removals.evaluateAll(items => items.map(b => b.getAttribute("aria-label")));
    assert.equal(new Set(names).size, 3);
    assert.equal(new Set(labels).size, 3);
    for (const [i, term] of terms.entries()) {
      assert.equal(await links.nth(i).getAttribute("href"), workload(term));
      assert.ok(names[i].includes(term.slice(0, 11)) && labels[i].includes(term.slice(0, 11)));
    }
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await links.nth(1).press("Enter");
    await button(page, "beta-worker").waitFor();
    await page.goto(favourites);
    await button(page, labels[1]).press("Enter");
    await links.nth(2).waitFor({ state: "detached" });
    assert.equal(await links.nth(0).getAttribute("href"), workload(terms[0]));
    assert.equal(await links.nth(1).getAttribute("href"), workload(terms[2]));
  });

  test("CD-BUG-0033 shared favourite labels distinguish views without displaying filter text", async t => {
    const page = await browser(t);
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      authenticated: true, mode: "managed", username: "operator", preferences: true, profileID: "shared",
    } }));
    await page.route("**/desk/profile", r => r.fulfill({ json: {
      revision: "1", columns: [], views: [], favourites: ["alpha-worker", "beta-worker"]
        .map(term => ({ name: "Workloads", url: workload(term) })),
    } }));
    await page.goto(base() + "/#/favourites?namespace=lab");
    await page.getByLabel("Shared with this login").check();
    const links = page.locator(".library-item a");
    await links.nth(1).waitFor();
    const names = await links.allInnerTexts();
    const labels = await page.locator(".library-item button").evaluateAll(
      items => items.map(b => b.getAttribute("aria-label")),
    );
    assert.equal(new Set(names).size, 2);
    assert.equal(new Set(labels).size, 2);
    assert.doesNotMatch([...names, ...labels].join(" "), /alpha|beta/);
  });
}

export default function register() {
  navigationRecoveryTests(deskBrowser, () => base);
}
