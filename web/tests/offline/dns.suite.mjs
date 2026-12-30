import { test } from "node:test";
import assert from "node:assert/strict";
import { dnsFixture } from "../fixtures/dns.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("DNS directory spans pages, preserves search and shows sampled answers on desktop and phone", async (t) => {
    const { page, name, queries, calls, history } = await dnsFixture(t, { count: 500 });
    await page.goto(base + "/#/dns?namespace=lab");
    await page
      .getByRole("navigation", { name: "Main navigation" })
      .getByRole("link", { name: "DNS" })
      .click();
    const search = page.getByLabel("Search DNS records");
    await search.waitFor();
    assert.equal(await page.title(), "DNS · Cluster Desk");
    assert.equal(queries.length, 5);
    assert.ok(queries.every((q) => !q.has("namespace")));
    assert.ok(!calls.some((c) => c.path.endsWith("/inventory")));
    await page.getByRole("button", { name: "Sort by Name" }).click();
    await search.fill("not-present");
    await page.getByText("No resources match these filters.").waitFor();
    await search.fill("build");
    await page.getByRole("link", { name }).press("Enter");
    await page.getByText(/Request accepted · operator/).waitFor();
    assert.deepEqual(history.at(-1), { resource: "lab-dns/" + name, namespace: "", limit: "10" });
    assert.equal(await page.locator("main h1").innerText(), name);
    assert.equal(await page.getByText("Back to records").count(), 0);
    assert.equal(await page.getByRole("button", {name:"Check answer"}).locator("svg").count(), 1);
    await page.getByRole("button", { name: "Check answer" }).click();
    await page.getByText("Observed", { exact: true }).waitFor();
    await page.getByRole("link", { name: "Back to DNS" }).click();
    await page.getByRole("cell", { name: /Observed/ }).waitFor();
    assert.equal(await search.inputValue(), "build");
    assert.ok(page.url().includes("sort=name%3Adesc"));
    await search.fill("very-long");
    await page.setViewportSize({ width: 375, height: 812 });
    await page.getByRole("link", { name: /very-long/ }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("link", { name: /very-long/ }).click();
    await page.getByRole("heading", { name: /very-long/ }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("DNS direct conflict keeps targets, rereads identity and requires a new review", async (t) => {
    const { page, name, requests } = await dnsFixture(t, { conflict: true });
    await page.goto(base + "/#/dns");
    await page.getByRole("link", { name }).click();
    await page.getByRole("button", { name: "Edit record" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Targets").fill("192.0.2.88");
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByRole("button", { name: "Apply record" }).click();
    await dialog.getByText(/Review your draft again/).waitFor();
    assert.equal(await dialog.getByLabel("Targets").inputValue(), "192.0.2.88");
    await dialog.getByRole("button", { name: "Keep draft and use latest source" }).click();
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByRole("button", { name: "Apply record" }).click();
    await page.getByText(/Source saved/).waitFor();
    assert.deepEqual(
      requests.map((r) => r.op),
      ["review", "apply", "review", "apply"],
    );
    assert.equal(requests[0].body.uid, "source-id");
    assert.equal(requests[2].body.revision, "8");
    assert.deepEqual(requests[3].body, { ticket: "review-8" });
    assert.equal(
      await page.getByLabel("Name", { exact: true }).inputValue(),
      name,
    );
    await page.getByText("Waiting for a resolver check.").waitFor();
    await page.getByRole("button", { name: "Check answer" }).click();
    await page.getByText("Mismatch", { exact: true }).waitFor();
    if (process.env.DNS_SCREENSHOTS)
      await page.screenshot({path: process.env.DNS_SCREENSHOTS + "/comparison.png", fullPage: true});
    const comparison = page.locator(".dns-outcome");
    assert.match(await comparison.innerText(), /192\.0\.2\.88/);
    assert.match(await comparison.innerText(), /192\.0\.2\.9/);
    assert.equal(await page.getByText(/Verify the result in Lookup/).count(), 0);
  });

  test("DNS ExternalDNS removal requires the exact name and preserves source identity", async (t) => {
    const { page, name, row, queries, requests, history } = await dnsFixture(t, {
      external: true,
    });
    await page.goto(base + "/#/dns?namespace=lab");
    await page.getByRole("link", { name }).click();
    assert.equal(queries[0].get("namespace"), "lab");
    await page.getByText(/Request accepted · operator/).waitFor();
    assert.deepEqual(history.at(-1), { resource: "lab-dns/" + name, namespace: "lab", limit: "10" });
    await page.getByRole("button", { name: "Remove source" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText(/upsert-only/).waitFor();
    await dialog.getByRole("button", { name: "Review change" }).click();
    const apply = dialog.getByRole("button", { name: "Remove source" });
    const confirm = dialog.getByLabel(/to confirm/);
    await confirm.fill(name.toUpperCase());
    assert.equal(await apply.isDisabled(), true);
    await confirm.fill(name);
    await apply.click();
    await page.getByText(/Source removed/).waitFor();
    const { sourceKind, owner, editable, ...identity } = row;
    assert.deepEqual(requests[0].body, { ...identity, action: "delete" });
    assert.deepEqual(requests[1].body, { ticket: "review-7", confirm: name });
  });

  test("DNS Git handoff copies explicitly selected addresses, has no apply and restores keyboard focus", async (t) => {
    const { page, requests } = await dnsFixture(t, {
      mode: "git",
      writable: false,
    });
    await page.goto(base + "/#/dns");
    await page.setViewportSize({ width: 390, height: 890 });
    const create = page.getByRole("button", { name: "Create record" });
    await create.press("Enter");
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill("new");
    await dialog.getByText(/Copy an address from/).click();
    const addresses = dialog.getByLabel("Available addresses");
    await addresses.selectOption("10.43.1.2");
    await addresses.selectOption("192.0.2.50");
    await dialog.getByRole("button", { name: "Prepare Git change" }).click();
    assert.equal(
      await dialog
        .getByRole("link", { name: "Open Git source" })
        .getAttribute("href"),
      "https://git.example.test/dns",
    );
    const pair = dialog.locator(".pair").filter({ hasText: "Destination" });
    const label = await pair.locator("span").first().boundingBox();
    const value = await pair.locator("strong").first().boundingBox();
    assert.ok(
      label && value && value.y >= label.y + label.height,
      "Phone reviews should stack long destination values below their labels",
    );
    assert.equal(await dialog.getByRole("button", { name: /Apply/ }).count(), 0);
    await page.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });
    assert.ok(await create.evaluate((el) => document.activeElement === el));
    assert.deepEqual(requests, [
      {
        op: "review",
        body: {
          destination: "lab-dns",
          action: "create",
          name: "new.pods.home.arpa",
          type: "A",
          values: ["10.43.1.2", "192.0.2.50"],
          ttl: 300,
        },
      },
    ]);
  });

  test("DNS bootstrap supplies only the destination and action and explains an unknown Git path", async (t) => {
    const { page, requests } = await dnsFixture(t, {
      mode: "git",
      bootstrap: true,
    });
    await page.goto(base + "/#/dns?tab=destinations");
    await page.getByRole("button", { name: "Prepare zone setup" }).click();
    await page.getByRole("button", { name: "Prepare Git change" }).click();
    await page.getByText(/Locate the owning manifest/).waitFor();
    assert.deepEqual(requests, [
      { op: "review", body: { destination: "lab-dns", action: "bootstrap" } },
    ]);
  });

  test("DNS denies deep links without starting discovery and hides unavailable changes", async (t) => {
    const { page } = await dnsFixture(t, { admin: false, mode: "observe" });
    const paths = [];
    page.on("request", (r) => {
      if (r.url().includes("/dns/")) paths.push(r.url());
    });
    await page.goto(base + "/#/dns");
    await page.getByText(/requires cluster administrator access/).waitFor();
    assert.equal(
      await page.getByRole("link", { name: "DNS", exact: true }).count(),
      0,
    );
    assert.deepEqual(paths, []);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "local",
          authenticated: true,
          writable: true,
          dnsAdmin: true,
        },
      }),
    );
    await page.reload();
    await page.getByLabel("Search DNS records").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Create record" }).count(),
      0,
    );
  });

  test("DNS public review requires an explicit target and exact confirmation", async (t) => {
    const { page, requests } = await dnsFixture(t, { external: true });
    await page.route("**/api/v1/dns/destinations", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id: "lab-dns",
              kind: "external",
              audience: "public",
              zone: "example.test",
              mode: "direct",
              provider: "webhook",
              status: "ready",
              message: "",
              types: ["A"],
              namespaces: ["lab"],
              canReview: true,
              canLookup: false,
            },
          ],
        },
      }),
    );
    await page.route("**/api/v1/dns/review", (r) =>
      r.fulfill({
        json: {
          mode: "direct",
          summary: "Publish",
          before: "",
          after: "New source",
          ticket: "public",
          confirm: "web.example.test",
        },
      }),
    );
    await page.goto(base + "/#/dns");
    await page.getByRole("button", { name: "Create record" }).click();
    const dialog = page.getByRole("dialog");
    assert.equal(await dialog.getByText(/Copy an address/).count(), 0);
    await dialog.getByLabel("Name", { exact: true }).fill("web");
    await dialog.getByLabel("Targets").fill("192.0.2.33");
    await dialog.getByRole("button", { name: "Review change" }).click();
    const apply = dialog.getByRole("button", { name: "Apply record" });
    await apply.waitFor();
    assert.ok(await apply.isDisabled());
    await dialog.getByLabel(/to confirm/).fill("web.example.test");
    await apply.click();
    await page.getByText(/Source saved/).waitFor();
    assert.deepEqual(requests, [
      { op: "apply", body: { ticket: "public", confirm: "web.example.test" } },
    ]);
  });

  test("DNS keeps partial inventory distinct from an empty or denied scope", async (t) => {
    const { page, row } = await dnsFixture(t, { mode: "observe" });
    await page.route("**/api/v1/dns/records?*", (r) =>
      r.fulfill({ json: { items: [row], warnings: ["Ingress reads denied"] } }),
    );
    await page.goto(base + "/#/dns");
    await page.getByText(/Partial DNS inventory/).waitFor();
    await page.getByRole("link", { name: row.name }).waitFor();
    await page.route("**/api/v1/dns/records?*", (r) =>
      r.fulfill({ status: 403, json: { message: "Scope denied" } }),
    );
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText(/Access denied. Check DNS permissions/).waitFor();
    assert.equal(await page.getByRole("link", { name: row.name }).count(), 0);
    assert.equal(await page.getByText(/No requested records/).count(), 0);
  });

  test("DNS installation hints require an explicit discovery request", async (t) => {
    const { page } = await dnsFixture(t);
    const checks = [];
    await page.route("**/api/v1/dns/destinations*", (r) => {
      const discover = new URL(r.request().url()).searchParams.get("discover");
      checks.push(discover);
      return r.fulfill({
        json: { items: [], hints: discover ? ["Found kube-system/coredns"] : [] },
      });
    });
    await page.goto(base + "/#/dns");
    await page
      .getByRole("button", { name: "Check installed controllers" })
      .click();
    await page.getByText("Found kube-system/coredns").waitFor();
    assert.equal(checks[0], null);
    assert.equal(checks.at(-1), "true");
  });

  test("DNS namespace readers must select an enrolled scope before listing", async (t) => {
    const { page, queries } = await dnsFixture(t, {
      external: true,
      mode: "observe",
    });
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          dnsReader: true,
        },
      }),
    );
    await page.goto(base + "/#/dns");
    await page
      .getByText(/Choose a namespace listed under Domains/)
      .waitFor();
    assert.equal(queries.length, 0);
    assert.equal(
      await page.getByRole("button", { name: "Create record" }).count(),
      0,
    );
    assert.equal(
      await page.getByRole("link", { name: "Diagnostics", exact: true }).count(),
      0,
    );
  });
}
