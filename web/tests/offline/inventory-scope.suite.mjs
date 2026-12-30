import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { inventoryBack } from "../fixtures/vm.mjs";

export default function register() {
  test("workload invalidations refresh just one kind and recover from a denied partial read", async t => {
    const { page } = await fixture(t);
    await page.addInitScript(() => {
      window.EventSource = class extends EventTarget {
        constructor(url) {
          super();
          if (url.includes("topic=workloads")) window.workloadEvents = this;
        }
        close() {}
      };
    });
    const reads = [];
    await page.route("**/api/v1/modules/workloads*", route => {
      const kind = new URL(route.request().url()).searchParams.get("kind");
      reads.push(kind);
      if (kind) return route.fulfill({ status: 403, json: { message: "access denied" } });
      const name = reads.length === 1 ? "before-refresh" : "after-refresh";
      return route.fulfill({ json: {
        module: "workloads", warnings: [],
        items: [{ namespace: "lab", kind: "Pod", name, status: "Running", detail: "", fields: {} }],
      } });
    });
    await page.goto(base + "/#/workloads?namespace=lab");
    await page.getByText("before-refresh", { exact: true }).first().waitFor();
    await page.evaluate(() => {
      window.workloadEvents.dispatchEvent(new MessageEvent("invalidate", {
        data: JSON.stringify({ resources: ["Pod"] }),
      }));
    });
    await page.getByText("after-refresh", { exact: true }).first().waitFor();
    assert.deepEqual(reads, [null, "Pod", null]);
  });

  test("login and permission failures preserve server decisions", async (t) => {
    const loggedOut = await fixture(t, { loggedIn: false });
    await loggedOut.page.goto(base);
    await loggedOut.page.getByRole("link", { name: "Sign in" }).waitFor();
    assert.ok(!loggedOut.calls.some((c) => c.path.endsWith("/inventory")));
    const blocked = await fixture(t, { denied: true, writable: false });
    await blocked.page.goto(base + "/#/disks");
    await blocked.page
      .getByText("403 Forbidden · Namespace access denied")
      .waitFor();
    assert.equal(
      await blocked.page
        .getByRole("button", { name: "Upload image" })
        .isDisabled(),
      true,
    );
  });

  test("mobile navigation reaches host list without document overflow", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base);
    const open = page.getByRole("button", { name: "Open navigation" });
    assert.equal(
      await page.getByRole("navigation", { name: "Main navigation" }).count(),
      0,
    );
    await open.press("Enter");
    const close = page.getByRole("button", { name: "Close navigation" });
    assert.ok(await close.evaluate((e) => e === document.activeElement));
    await close.press("Escape");
    assert.ok(await open.evaluate((e) => e === document.activeElement));
    await open.click();
    await page.getByRole("link", { name: "Host nodes" }).click();
    await page.getByRole("button", { name: "pi5" }).waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
  });

  test("large inventory is paginated and preserves selection and shareable filters", async (t) => {
    const { page, vms } = await fixture(t);
    for (let i = 0; i < 1000; i++) {
      vms.push({
        ...vms[0],
        name: "worker-" + String(i).padStart(4, "0"),
        uid: "uuid-" + i,
      });
    }
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByLabel("Rows per page for virtual machines").selectOption("50");
    await page.getByText("Page 1 of 21").waitFor();
    assert.equal(await page.locator("tbody tr").count(), 50);
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await page.getByText("Page 2 of 21").waitFor();
    const search = page.getByRole("textbox", { name: "Search resources" });
    await search.fill("worker-0999");
    assert.equal(
      await search.evaluate((el) => document.activeElement === el),
      true,
    );
    assert.match(page.url(), /q=worker-0999/);
    await page.reload();
    await page.getByRole("button", { name: "worker-0999" }).click();
    await page
      .locator(".vm-detail")
      .getByRole("heading", { name: "worker-0999" })
      .waitFor();
    await inventoryBack(page);
    assert.equal(
      await page
        .getByRole("button", { name: "worker-0999" })
        .evaluate((el) => document.activeElement === el),
      true,
    );
  });

  test("pod logs require an explicit request and respect container-specific denial", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/modules/workloads*", (route) =>
      route.fulfill({
        json: {
          module: "workloads",
          warnings: [],
          items: [
            {
              namespace: "lab",
              kind: "Pod",
              name: "worker",
              status: "Running",
              detail: "",
              fields: { Containers: "main, helper" },
            },
          ],
        },
      }),
    );
    let streams = 0;
    await page.route("**/pods/worker/logs?*", (route) => {
      streams++;
      return new URL(route.request().url()).searchParams.get("container") ===
        "main"
        ? route.fulfill({
            contentType: "text/plain",
            body: "<b>literal pod output</b>",
          })
        : route.fulfill({
            status: 403,
            json: { message: "Access denied to pods/log" },
          });
    });
    await page.goto(base + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "worker" }).click();
    assert.equal(streams, 0);
    const follow = page.getByRole("button", { name: "View logs", exact: true });
    await follow.waitFor();
    assert.equal(await follow.locator("svg").count(), 1);
    await follow.focus();
    await page.getByRole("tooltip").filter({ hasText: "View logs" }).waitFor();
    await page.keyboard.press("Escape");
    assert.equal(streams, 0);
    await page.getByRole("button", { name: "View logs" }).click();
    await page.getByText("<b>literal pod output</b>", { exact: true }).waitFor();
    await page
      .getByRole("combobox", { name: "Container", exact: true })
      .selectOption("helper");
    await page.getByRole("button", { name: "View logs" }).click();
    await page.getByText("Access denied to pods/log", { exact: true }).waitFor();
    assert.equal(await page.locator(".pod-logs pre").count(), 0);
    assert.equal(streams, 2);
  });

  test("session expiry clears the selected module and its workspace", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "example" }).click();
    await page.getByRole("article").waitFor();
    await page.route("**/api/v1/session", (route) =>
      route.fulfill({
        json: { authenticated: false, mode: "cluster", loginURL: "/auth/login" },
      }),
    );
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.getByRole("article").waitFor({ state: "detached" });
    assert.equal(await page.getByRole("button", { name: "example" }).count(), 0);
  });
}
