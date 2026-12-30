import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageReview } from "../fixtures/storage.mjs";

export default function register() {
  test("permission polling pauses when hidden or offline and checks once on resume", async (t) => {
    const { page } = await fixture(t);
    await page.clock.install();
    let calls = 0;
    await page.route("**/disks/root/management**", (r) => r.fulfill({ json: storageReview }));
    await page.route("**/lab/permissions/expand**", (r) => {
      calls++;
      return r.fulfill({ json: { allowed: true, state: "allowed", reason: "" } });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const expand = page.getByRole("button", { name: "Expand claim" });
    await expand.waitFor();
    await page.waitForFunction(() => [...document.querySelectorAll("button")].some(
      b => b.textContent.trim() === "Expand claim" && !b.disabled));
    assert.equal(calls, 1);
    const availability = (hidden, online) => page.evaluate(([hidden, online]) => {
      Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
      Object.defineProperty(navigator, "onLine", { configurable: true, value: online });
      document.dispatchEvent(new Event("visibilitychange"));
      window.dispatchEvent(new Event(online ? "online" : "offline"));
    }, [hidden, online]);
    await availability(true, true);
    await page.clock.fastForward(50000);
    await availability(false, false);
    await page.clock.fastForward(50000);
    assert.equal(calls, 1);
    const resumed = page.waitForResponse(r => r.url().includes("/lab/permissions/expand"));
    await availability(false, true);
    await resumed;
    assert.equal(calls, 2);
  });

  test("namespace and named claim permission gates expansion, distinguishes failure and refreshes", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 375, height: 740 });
    let requests = 0;
    await page.route("**/disks/root/management**", (r) =>
      r.fulfill({ json: storageReview }),
    );
    await page.route("**/lab/permissions/expand**", (r) => {
      const u = new URL(r.request().url());
      assert.equal(u.searchParams.get("name"), "root");
      if (++requests > 1 && requests <= 3)
        assert.equal(u.searchParams.get("refresh"), "1");
      if (requests === 1)
        return r.fulfill({
          json: {
            allowed: false,
            state: "denied",
            reason: "Kubernetes denies patch on persistentvolumeclaims in lab.",
          },
        });
      if (requests === 2) return r.fulfill({ status: 503 });
      return r.fulfill({ json: { allowed: true, state: "allowed", reason: "" } });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const expand = page.getByRole("button", { name: "Expand claim" });
    await page.getByText(/Kubernetes denies patch/).waitFor();
    assert.ok(await expand.isDisabled());
    assert.ok(await page.getByRole("button", { name: "Copy disk" }).isEnabled());
    if (process.env.DESK_SCREENSHOTS) {
      await expand.scrollIntoViewIfNeeded();
      await page.screenshot({
        path: process.env.DESK_SCREENSHOTS + "/denied.png",
      });
    }
    await page.getByRole("button", { name: "Check again" }).click();
    await page.getByText(/Could not verify permission/).waitFor();
    assert.ok(await expand.isDisabled());
    await page.getByRole("button", { name: "Check again" }).click();
    await expand.click();
    await page.getByRole("button", { name: "Request expansion" }).waitFor();
  });

  test("module API access is on demand, scoped and refreshable on mobile", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    const checks = [];
    await page.route("**/modules/workloads/capabilities*", (route) => {
      const url = new URL(route.request().url());
      checks.push(url.searchParams);
      return route.fulfill({
        json: {
          module: "workloads",
          namespace: "lab",
          resources: [
            {
              group: "apps",
              version: "v1",
              resource: "deployments",
              kind: "Deployment",
              verb: "list",
              state: "allowed",
              reason: "",
            },
            {
              group: "",
              version: "v1",
              resource: "pods",
              kind: "Pod",
              verb: "list",
              state: checks.length === 1 ? "denied" : "allowed",
              reason: checks.length === 1 ? "Listing pods is denied." : "",
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/workloads?namespace=lab");
    const trigger = page.getByRole("button", { name: "API access", exact: true });
    await trigger.waitFor({ timeout: 3000 });
    assert.equal(checks.length, 0);
    await trigger.click();
    await page.getByText("Listing pods is denied.").waitFor();
    assert.equal(checks[0].get("namespace"), "lab");
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
    await page.getByRole("button", { name: "Check again", exact: true }).click();
    await page.getByText("Listing pods is denied.").waitFor({ state: "hidden" });
    assert.equal(checks.at(-1).get("refresh"), "1");
    await page.getByText("Can list", { exact: true }).nth(1).waitFor();
  });

  test("workload scaling sends the reviewed version and requires fresh review on conflict", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const item = {
      namespace: "lab",
      kind: "Deployment",
      name: "sample",
      uid: "original",
      status: "Ready",
      detail: "",
      fields: {},
    };
    await page.route("**/api/v1/modules/workloads*", (r) =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
    );
    let writes = [],
      reads = 0;
    await page.route("**/workloads/deployments/sample", (r) =>
      r.fulfill({
        json: {
          ...item,
          resourceVersion: String(++reads),
          actions: ["scale"],
          containers: [{ name: "main", image: "nginx" }],
          replicas: 1,
          revisions: [],
        },
      }),
    );
    await page.route("**/workloads/deployments/sample/actions", (r) => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 409, json: { message: "Workload changed" } });
    });
    await page.goto(base + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "sample" }).click();
    await page.getByRole("button", { name: "Scale", exact: true }).click();
    await page.getByLabel(/Desired replicas/).fill("0");
    // The conflict message can render before the fresh review request completes.
    const refreshed = page.waitForResponse(
      (response) =>
        response.url().endsWith("/workloads/deployments/sample") &&
        response.request().method() === "GET" &&
        response.ok(),
    );
    await page.getByRole("button", { name: "Confirm scale" }).click();
    await page.getByText("Workload changed").waitFor();
    assert.deepEqual(writes, [
      {
        action: "scale",
        uid: "original",
        resourceVersion: "1",
        confirmName: "sample",
        replicas: 0,
      },
    ]);
    await refreshed;
    assert.equal(reads, 2);
  });

  test("managed Secret replacement hides values on review and binds the selected object", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const item = {
      name: "settings",
      uid: "a",
      resourceVersion: "8",
      status: "Managed",
      detail: "",
      actions: ["update", "delete"],
    };
    let sent;
    await page.route("**/management/secrets*", (r) => {
      if (r.request().method() === "POST") {
        sent = r.request().postDataJSON();
        return r.fulfill({
          status: 202,
          json: { name: item.name, uid: item.uid },
        });
      }
      return r.fulfill({ json: { canCreate: true, items: [item] } });
    });
    await page.goto(base + "/#/secrets?namespace=lab");
    await page.getByRole("button", { name: "settings", exact: true }).click();
    await page.getByRole("button", { name: "Replace keys" }).click();
    await page.getByLabel("Key 1", { exact: true }).fill("mode");
    await page.getByLabel("Value 1", { exact: true }).fill("fixture-value");
    await page.getByRole("button", { name: "Review change" }).click();
    assert.equal(await page.getByText("fixture-value").count(), 0);
    await page.getByLabel("Confirm name").fill("settings");
    await page.getByRole("button", { name: "Apply change" }).click();
    await page.getByText(/Change accepted/).waitFor();
    assert.equal(sent.uid, "a");
    assert.equal(sent.resourceVersion, "8");
    assert.deepEqual(sent.data, { mode: "fixture-value" });
  });
}
