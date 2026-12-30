import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("RC44 workspace separates requests, current usage and scoped logs", async (t) => {
    const { page } = await fixture(t);
    const item = {
      uid: "release-1",
      name: "desk-web",
      resourceVersion: "1",
      chart: "nginx",
      version: "1.1.0",
      status: "Ready",
      actions: ["update", "delete"],
      data: { service: "ClusterIP", size: "small" },
      runtime: {
        health: "Healthy",
        node: "edge",
        pod: "desk-web-123",
        podUID: "p1",
        restarts: 0,
        metricsState: "available",
        usage: {
          cpu: 0.012,
          memory: 67108864,
          timestamp: "2026-12-14T07:22:00Z",
        },
      },
    };
    let logs = 0;
    await page.route("**/management/marketapps*", (r) =>
      r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
    );
    await page.route("**/pods/desk-web-123/logs?*", (r) => {
      logs++;
      return r.fulfill({ body: "ready to serve" });
    });
    await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
    await page.getByRole("link", { name: "desk-web", exact: true }).click();
    await page.getByText("12 mCPU").waitFor();
    await page.getByText("64 MiB").waitFor();
    assert.equal(
      await page.getByRole("link", { name: "Open application" }).count(),
      0,
    );
    for (const width of [5120, 1440, 768, 320]) {
      await page.setViewportSize({ width, height: 920 });
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
    await page.getByRole("button", { name: "Logs", exact: true }).click();
    assert.equal(logs, 0);
    await page.getByRole("button", { name: "View logs", exact: true }).click();
    await page.getByText("ready to serve").waitFor();
    await page
      .getByRole("button", { name: "Configuration", exact: true })
      .click();
    await page.getByRole("button", { name: "Edit settings" }).click();
    await page.getByLabel("Resource requests").waitFor();
    await page.keyboard.press("Escape");
    item.runtime = {
      health: "Degraded",
      reason: "CrashLoopBackOff",
      metricsState: "unavailable",
    };
    await page.reload();
    await page.getByText("CrashLoopBackOff").waitFor();
    await page.getByRole("link", { name: "All applications" }).click();
    await page.getByRole("link", { name: "desk-web", exact: true }).waitFor();
  });

  test("RC45 publish uses the release web port, reviews TLS and prepares DNS", async (t) => {
    const { page } = await fixture(t);
    const item = {
      uid: "release-45",
      name: "desk-web",
      resourceVersion: "1",
      chart: "pihole",
      version: "1.1.0",
      status: "Ready",
      actions: ["update", "delete"],
      data: { service: "ClusterIP", size: "small" },
      runtime: {
        health: "Healthy",
        routeState: "private",
        metricsState: "unavailable",
      },
    };
    const ingress = {
      name: "desk-web-web",
      namespace: "lab",
      uid: "route",
      version: "2",
      className: "traefik",
      rules: [
        {
          host: "dns.example.test",
          service: "desk-web",
          port: 80,
          path: "/",
          pathType: "Prefix",
        },
      ],
      tls: [{ hosts: ["dns.example.test"], secret: "web-tls" }],
      addresses: ["192.0.2.1"],
      managed: true,
      withdrawing: false,
    };
    const posts = [];
    await page.route("**/management/marketapps*", (r) =>
      r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
    );
    await page.route("**/ingress-options", (r) =>
      r.fulfill({
        json: {
          classes: [
            {
              name: "traefik",
              default: true,
              controller: "traefik.io/ingress-controller",
            },
          ],
          services: [
            {
              name: item.name,
              ports: [
                { name: "dns", port: 53 },
                { name: "http", port: 80 },
              ],
            },
          ],
          warnings: [],
          certificateEnabled: true,
        },
      }),
    );
    await page.route("**/certificate-issuers", (r) =>
      r.fulfill({
        json: { issuers: { items: [] }, clusterIssuers: { items: [] } },
      }),
    );
    await page.route("**/api/v1/dns/destinations*", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id: "lab",
              zone: "example.test",
              mode: "git",
              kind: "core",
              audience: "pods",
              types: ["A"],
              canReview: true,
              status: "ready",
            },
          ],
        },
      }),
    );
    await page.route("**/lab/ingresses", (r) => {
      const body = r.request().postDataJSON();
      posts.push(body);
      if (body.token)
        item.runtime = {
          ...item.runtime,
          routeState: "addressed",
          route: ingress,
        };
      return r.fulfill({
        json: {
          ingress,
          token: "review",
          expires: 2000000000,
          applied: !!body.token,
          warnings: [],
        },
      });
    });
    const btn = (name) => page.getByRole("button", { name, exact: true });
    await page.goto(
      base +
        "/#/marketplace?namespace=lab&view=applications&release=desk-web&releaseUID=release-45",
    );
    await btn("Publish application").click();
    await page.getByLabel("Application hostname").fill("dns.example.test");
    await btn("Request certificate").click();
    assert.equal(
      await page.locator("textarea").first().inputValue(),
      "dns.example.test",
    );
    await page.keyboard.press("Escape");
    await btn("Configure route").click();
    await page.getByLabel("Certificate name").fill("dns-cert");
    await btn("Review creation").click();
    await page.getByLabel(/^Confirm Ingress name/).fill("desk-web-web");
    assert.equal(posts.length, 1);
    assert.equal(posts[0].releaseUID, item.uid);
    assert.equal(posts[0].port, 80);
    assert.equal(posts[0].certificate, "dns-cert");
    await btn("Create ingress").click();
    await btn("Configure DNS · lab").waitFor();
    assert.equal(
      await page
        .getByRole("link", { name: "Open application" })
        .getAttribute("href"),
      "https://dns.example.test/",
    );
    for (const width of [5120, 1440, 768, 320]) {
      await page.setViewportSize({ width, height: 900 });
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
    await btn("Configure DNS · lab").click();
    assert.equal(
      await page
        .locator('input[placeholder="Relative or full name"]')
        .inputValue(),
      "dns.example.test",
    );
    assert.equal(
      await page.locator("textarea").first().inputValue(),
      "192.0.2.1",
    );
    assert.equal(posts.length, 2);
  });
  test("RC46 reviewed recovery from repository to private release", async (t) => {
    const { page } = await fixture(t);
    const item = {
      uid: "release-1",
      name: "desk-web",
      resourceVersion: "1",
      chart: "nginx",
      version: "1.1.0",
      status: "Ready",
      actions: ["update", "delete"],
      data: { service: "ClusterIP", size: "small" },
      runtime: {
        health: "Healthy",
        node: "edge",
        pod: "desk-web-123",
        podUID: "p1",
        restarts: 0,
        metricsState: "available",
        usage: {
          cpu: 0.012,
          memory: 67108864,
          timestamp: "2026-12-14T07:22:00Z",
        },
      },
    };
    await page.route("**/management/marketapps*", (r) =>
      r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
    );
    const jobs = [],
      posts = [];
    const id = "a".repeat(64);
    await page.route("**/management/marketbackups", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({ json: { canCreate: true, items: jobs } });
      const input = r.request().postDataJSON();
      posts.push(input);
      if (!input.reviewToken)
        return r.fulfill({ json: { reviewToken: "review", name: "desk-job" } });
      jobs.unshift({
        uid: input.name,
        name: input.name,
        detail: input.action,
        source: input.source,
        owner: "desk-web",
        createdAt: new Date().toISOString(),
        status: input.action === "catalog" ? "Complete" : "Verified",
        history: [id + "|2026-12-14T10:00:00Z|nginx:1.1.0:small:0:desk-web"],
        data: input.data,
      });
      return r.fulfill({ json: { name: input.name } });
    });
    await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
    await page.getByRole("link", { name: "desk-web", exact: true }).click();
    await page.getByText("Backups", { exact: true }).click();
    const click = (name) =>
      page.getByRole("button", { name, exact: true }).click();
    await click("Browse snapshots");
    await click("Review operation");
    await click("Confirm browse snapshots");
    await page.getByText("Restore aaaaaaaa", { exact: true }).waitFor();
    for (const width of [5120, 1440, 320]) {
      await page.setViewportSize({ width, height: 920 });
      await page.waitForTimeout(250);
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth + 1,
        ),
      );
    }
    await click("Restore aaaaaaaa");
    await click("Review operation");
    await click("Confirm restore snapshot");
    await click("Configure recovered app");
    assert.equal(
      await page.getByLabel("Release name").inputValue(),
      "desk-web-restored",
    );
    assert.equal(posts.length, 4);
    assert.equal(posts[3].data.snapshot, id);
    assert.equal(posts[3].reviewToken, "review");
  });
}
