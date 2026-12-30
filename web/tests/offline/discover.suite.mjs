import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { extensionSigner, extensionManifest, extensionSignature, extensionInventory, extensionPlan } from "../fixtures/viewers.mjs";

export default function register() {
  test("RC42 Discover groups signed versions and restores search across refresh and Back", async (t) => {
    const { page } = await fixture(t);
    const packages = ["1.1.0", "1.0.0"].map((version) => ({
      id: "flux-sources",
      title: "flux-sources",
      publisher: "Cluster Desk",
      version,
      source: "bundled",
      repository: "viewers",
      kind: "viewer",
      architectures: ["arm64", "amd64"],
      permissions: ["get gitrepositories"],
      dependencies: ["flux"],
      signer: "fixture",
      artifact: "sample",
      digest: "sha256:fixture" + version,
      cpuM: 10,
      memoryMiB: 32,
    }));
    await page.route("**/api/v1/extensions", (r) =>
      r.fulfill({ json: { items: [], packages, canReview: false } }),
    );
    await page.route("**/api/v1/catalog", (r) =>
      r.fulfill({ json: { entries: [] } }),
    );
    await page.goto(base + "/#/marketplace?namespace=lab");
    const search = page.getByLabel("Search apps");
    const open = page.getByRole("button", { name: "Inspect flux-sources" });
    // A browser can scroll while giving keyboard focus to an off-screen action.
    await page.setViewportSize({ width: 390, height: 460 });
    await open.waitFor();
    await open.focus();
    await page.evaluate(() => new Promise(resolve =>
      requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
    ));
    await page.getByRole("tooltip").getByText("Inspect flux-sources").waitFor();
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 1280, height: 720 });
    for (const input of ["flux sources", "Cluster Desk", "flux-sources"]) {
      await search.fill(input);
      await open.waitFor();
      assert.equal(await open.count(), 1);
    }
    await open.click();
    await page.getByLabel("Package version").selectOption({ index: 1 });
    await page.reload();
    await page.getByText("get gitrepositories", { exact: true }).waitFor();
    assert.match(
      await page
        .getByLabel("Package version")
        .evaluate((e) => e.selectedOptions[0].text),
      /1.0.0/,
    );
    assert.equal(
      await page.getByRole("button", { name: "Review change" }).count(),
      0,
    );
    await page.goBack();
    await open.waitFor();
    assert.equal(await search.inputValue(), "flux-sources");
    assert.match(page.url(), /namespace=lab/);
  });

  test("RC42 API detection alone never grants access or claims the catalog version", async (t) => {
    const { page } = await fixture(t);
    const pkg = {
      id: "cert-manager",
      moduleId: "certificates",
      name: "cert-manager",
      publisher: "Maintainers",
      version: "v9.0.0",
      state: "unknown",
      checks: [],
    };
    await page.route("**/api/v1/catalog", (r) =>
      r.fulfill({ json: { entries: [pkg] } }),
    );
    await page.route("**/api/v1/catalog/cert-manager/plan", (r) =>
      r.fulfill({
        json: {
          state: "externally-managed",
          owner: "Existing installation",
          checks: [],
          effects: [],
          recovery: [],
          version: pkg.version,
        },
      }),
    );
    await page.goto(base + "/#/marketplace");
    await page
      .getByRole("button", { name: /View package: cert-manager/ })
      .click();
    await page.getByText("Unverified", { exact: true }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Open Certificates" }).count(),
      0,
    );
    await page.reload();
    await page.getByText("Existing installation", { exact: true }).waitFor();
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    assert.equal(new URL(page.url()).hash, "#/marketplace");
  });

  test("RC42 only the matching bundled offer can start a signed review", async (t) => {
    const { page } = await fixture(t);
    const offer = {
      name: "backups",
      version: "2.0.0",
      signer: extensionSigner,
      signature: extensionSignature,
      manifest: extensionManifest,
      description: "Backups",
    };
    const pkg = {
      id: offer.name,
      version: offer.version,
      signer: offer.signer,
      title: "Backups",
      publisher: "Lab",
      kind: "viewer",
      architectures: ["arm64"],
      permissions: ["list backups"],
      dependencies: [],
      repository: "viewers",
      source: "Bundled",
      digest: "sha256:bundled",
    };
    await page.route("**/api/v1/extensions", (r) =>
      r.fulfill({
        json: {
          ...extensionInventory,
          items: [],
          offers: [offer],
          packages: [
            pkg,
            {
              ...pkg,
              source: "Snapshot",
              publisher: "Independent",
              digest: "sha256:other",
            },
          ],
        },
      }),
    );
    await page.route("**/api/v1/catalog", (r) =>
      r.fulfill({ json: { entries: [] } }),
    );
    let posts = 0;
    await page.route("**/api/v1/extensions/review", (r) => {
      posts++;
      return r.fulfill({ json: extensionPlan });
    });
    await page.goto(base + "/#/marketplace");
    const inspect = page.getByRole("button", { name: "Inspect backups" });
    await inspect.last().click();
    await page.getByText(/Inspection only/).waitFor();
    await page.keyboard.press("Escape");
    await inspect.first().click();
    await page.getByRole("button", { name: "Review version 2.0.0" }).click();
    await page.getByRole("button", { name: "Review change" }).waitFor();
    await page.keyboard.press("Escape");
    await page.getByLabel("Package version").waitFor();
    assert.equal(posts, 0);
  });

  test("RC43 review a Helm app on mobile and desktop before submitting", async (t) => {
    const { page } = await fixture(t);
    const posts = [];
    await page.route("**/management/marketapps", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({
          json: { canCreate: true, items: [], sources: ["Flux"] },
        });
      posts.push(r.request().postDataJSON());
      return r.fulfill({
        json: {
          name: "desk-nginx",
          uid: "test",
          reviewToken: posts.length === 1 ? "bound" : undefined,
        },
      });
    });
    await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
    for (const width of [5120, 320]) {
      await page.setViewportSize({ width, height: 820 });
      await page.getByRole("button", { name: "Configure NGINX" }).waitFor();
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
    await page.getByRole("button", { name: "Configure NGINX" }).click();
    await page.getByRole("button", { name: "Review installation" }).click();
    await page.getByText("No Kubernetes API access").waitFor();
    assert.equal(posts.length, 1);
    assert.equal(posts[0].data.service, "ClusterIP");
    await page.getByRole("button", { name: "Install NGINX" }).click();
    await page
      .getByRole("status")
      .filter({ hasText: /submitted/ })
      .waitFor();
    assert.equal(posts[1].reviewToken, "bound");
  });

  test("Marketplace distinguishes unavailable source, stalled Pod and private release", async (t) => {
    const { page } = await fixture(t);
    const path = base + "/#/marketplace?namespace=lab&view=applications";
    const requests = [];
    let ready = false;
    await page.route("**/management/marketapps*", (r) => {
      requests.push(r.request().method());
      return r.fulfill({
        json: {
          sources: [ready ? "K3s" : "Flux"], canCreate: ready,
          items: ready ? [
            { name: "desk-pihole", chart: "pihole", version: "1.1.0",
              uid: "dns", status: "Waiting for pod", actions: [],
              data: { service: "ClusterIP", claim: "settings", secret: "dns" } },
            { name: "desk-nginx", chart: "nginx", version: "1.1.0",
              uid: "web", status: "Ready", actions: [],
              runtime: { health: "Healthy", restarts: 0, address: "http://desk-nginx.lab.svc/" },
              data: { service: "ClusterIP" } },
          ] : [],
        },
      });
    });
    await page.goto(path);
    await page.getByText(/approved chart repository is unavailable/).waitFor();
    const configure = page.getByRole("button", { name: "Configure Pi-hole" });
    assert.equal(await configure.isDisabled(), true);
    ready = true;
    await page.reload();
    await page.getByText(/Waiting for pod/).waitFor();
    await page.getByText("desk-nginx.lab.svc · ClusterIP").waitFor();
    assert.equal(await configure.isEnabled(), true);
    await page.getByRole("link", { name: "desk-nginx", exact: true }).click();
    await page.getByRole("heading", { name: "desk-nginx", exact: true }).waitFor();
    assert.equal(await page.getByRole("link", { name: "Open application" }).count(), 0);
    assert.ok(requests.length >= 2 && requests.every((m) => m === "GET"));
  });

  test("custom viewer keeps batch filters but resets local paging and namespace cursors", async (t) => {
    const { page } = await fixture(t);
    const requests = [];
    await page.route("**/api/v1/modules/custom-widget**", (r) => {
      const q = new URL(r.request().url()).searchParams;
      const namespace = q.get("namespace"), cursor = q.get("cursor");
      requests.push(Object.fromEntries(q));
      const items = Array.from({ length: 14 }, (_, i) => ({
        uid: String(i), name: namespace + (cursor ? "-second-" : "-first-") + i,
        namespace, kind: "Widget", status: i ? "Ready" : "Pending", fields: {}, detail: "",
      }));
      return r.fulfill({ json: {
        module: "custom-widget", warnings: [], items, next: cursor ? undefined : "a+/=",
      } });
    });
    const url = base + "/#/module/custom-widget?namespace=";
    await page.goto(url + "lab");
    await page.getByLabel("Rows per page for resources").selectOption("10");
    await page.getByLabel("Search resources").fill("lab");
    await page.getByLabel("Filter status").selectOption("Ready");
    await page.getByRole("button", { name: "Sort by Resource", exact: true }).press("Enter");
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await page.getByText("Page 2 of 2").waitFor();
    await page.getByRole("button", { name: "Next batch" }).press("Enter");
    const first = page.locator("tbody .resource-name").first();
    await first.waitFor();
    assert.equal(await first.innerText(), "lab-second-1");
    assert.equal(await page.getByLabel("Search resources").inputValue(), "lab");
    assert.equal(await page.getByLabel("Filter status").inputValue(), "Ready");
    assert.equal(await page.locator("th[aria-sort]").getAttribute("aria-sort"), "ascending");
    await page.goto(url + "other");
    await page.getByRole("button", { name: "other-first-0", exact: true }).waitFor();
    await page.goto(url + "lab");
    await first.waitFor();
    assert.equal(await first.innerText(), "lab-first-0");
    assert.deepEqual(requests, [
      { namespace: "lab", page: "viewer" },
      { namespace: "lab", page: "viewer", cursor: "a+/=" },
      { namespace: "other", page: "viewer" },
      { namespace: "lab", page: "viewer" },
    ]);
  });

  test("Discover sends all selectors with a cursor and restarts when search changes", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) => r.fulfill({ json: {
      authenticated: true, mode: "local", writable: true, applicationCatalog: true,
      applicationAdmin: true, persistentState: true, clusterName: "Home",
    } }));
    const requests = [];
    await page.route("**/api/v1/marketplace/applications?*", (r) => {
      const q = Object.fromEntries(new URL(r.request().url()).searchParams);
      requests.push(q);
      const title = q.q + (q.cursor ? " second" : " first");
      return r.fulfill({ json: {
        items: [{
          title, id: "sample", version: "1.0.0", publisher: "lab", repository: "lab",
          digest: "sha256:" + "a".repeat(64), categories: ["Home"], architectures: ["arm64"],
        }],
        warnings: [], categories: ["Home"], nextCursor: q.cursor ? undefined : "p+/=",
      } });
    });
    await page.goto(base + "/#/marketplace");
    const catalog = page.getByRole("region", { name: "Application catalog" });
    await catalog.getByLabel("Category").selectOption("Home");
    await catalog.getByLabel("Architecture").selectOption("arm64");
    const search = page.getByRole("searchbox", { name: "Search apps" });
    await search.fill("server");
    await catalog.getByRole("button", { name: "View server first" }).waitFor();
    await catalog.getByRole("button", { name: "Next", exact: true }).press("Enter");
    await catalog.getByRole("button", { name: "View server second" }).waitFor();
    const filters = { signed: "true", limit: "25", architecture: "arm64", category: "Home" };
    assert.deepEqual(requests.at(-1), { ...filters, q: "server", cursor: "p+/=" });
    await search.fill("data");
    await catalog.getByRole("button", { name: "View data first" }).waitFor();
    assert.deepEqual(requests.at(-1), { ...filters, q: "data" });
  });
}
