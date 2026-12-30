import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("namespace directory opens a workspace and binds adoption and deletion to the reviewed object", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const item = {
      name: "lab-tools",
      uid: "uid1",
      resourceVersion: "7",
      status: "Active",
      detail: "Shared tools",
      owner: "Unclaimed",
      actions: ["adopt"],
      requestedBytes: 8589934592,
      vmCount: 1,
      podCount: 2,
      claimCount: 1,
      claims: [{ name: "media", requestedBytes: 8589934592, reclaim: "Delete" }],
    };
    let writes = [];
    await page.route("**/managed-namespaces*", (r) => {
      if (r.request().method() === "POST") {
        writes.push(r.request().postDataJSON());
        if (writes.length === 1)
          Object.assign(item, {
            owner: "Cluster Desk",
            actions: ["update", "delete"],
            resourceVersion: "8",
            reviewToken: "fresh",
          });
        return r.fulfill({
          status: 202,
          json: { name: item.name, uid: item.uid },
        });
      }
      return r.fulfill({
        json: { canCreate: true, items: writes.length > 1 ? [] : [item] },
      });
    });
    await page.goto(base + "/#/namespaces");
    await page.getByRole("link", { name: "lab-tools", exact: true }).click();
    await page
      .getByText("Volume reclaim policy · Delete", { exact: true })
      .waitFor();
    await page.getByRole("button", { name: "Review adoption" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Confirm namespace name").fill(item.name);
    const adopt = dialog.getByRole("button", { name: "Adopt namespace" });
    assert(await adopt.isDisabled());
    await dialog.getByRole("checkbox").check();
    await adopt.click();
    await page.getByRole("button", { name: "Delete namespace" }).click();
    const remove = dialog.getByRole("button", { name: "Delete namespace" });
    assert(await remove.isDisabled());
    await dialog.getByLabel("Confirm namespace name").fill(item.name);
    await remove.click();
    await page.getByText(/lab-tools has been removed/).waitFor();
    assert.equal(writes.length, 2);
    assert.equal(writes[0].acknowledgeOwnership, true);
    assert.equal(writes[0].uid, "uid1");
    assert.equal(writes[1].resourceVersion, "8");
    assert.equal(writes[1].reviewToken, "fresh");
  });
  test("namespace creation keeps workload enrolment separate and protected namespaces read only", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    let writes = [];
    const items = [
      {
        name: "kube-system",
        uid: "sys",
        resourceVersion: "1",
        owner: "Protected",
        reason: "Platform namespace",
        detail: "",
        status: "Active",
        actions: [],
      },
    ];
    await page.route("**/managed-namespaces*", (r) => {
      if (r.request().method() === "POST") {
        const v = r.request().postDataJSON();
        writes.push(v);
        items.push({
          ...items[0],
          name: v.name,
          uid: "new",
          owner: "Cluster Desk",
          reason: "",
          actions: ["update"],
        });
        return r.fulfill({ status: 202, json: { name: v.name, uid: "new" } });
      }
      const name = new URL(r.request().url()).searchParams.get("name");
      return r.fulfill({
        json: {
          canCreate: true,
          items: items.filter((i) => !name || name === i.name),
        },
      });
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/namespaces");
    await page.getByRole("link", { name: "kube-system", exact: true }).click();
    await page.getByText("Platform namespace").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Delete namespace" }).count(),
      0,
    );
    await page.getByRole("link", { name: "All namespaces", exact: true }).click();
    await page.getByRole("button", { name: "Create namespace" }).click();
    const d = page.getByRole("dialog"),
      save = d.getByRole("button", { name: "Create namespace" });
    await d.getByLabel("Namespace name").fill("Bad Name");
    assert(await save.isDisabled());
    await d.getByLabel("Namespace name").fill("media");
    await save.click();
    await page.getByRole("button", { name: "Review Flux enrolment" }).click();
    await d.getByRole("link", { name: "Download request" }).waitFor();
    assert.equal(writes.length, 1);
    assert.equal(writes[0].name, "media");
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("namespace picker scales to 500 names and keeps view filtering separate from grants", async (t) => {
    const { page } = await fixture(t);
    const names = Array.from(
      { length: 500 },
      (_, i) => "team-" + String(i).padStart(3, "0"),
    );
    await access(page, "administrator", names.slice(0, 250));
    await page.route("**/api/v1/managed-namespaces?view=scope", (route) =>
      route.fulfill({ json: { items: names.map((name) => ({ name })) } }),
    );
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "All namespaces" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText("team-000", { exact: true }).waitFor();
    assert.equal(
      await page.getByText("Managed namespaces", { exact: true }).count(),
      0,
    );
    assert.ok((await dialog.locator(".ns-option").count()) <= 9);
    await dialog.getByRole("button", { name: "Managed only" }).click();
    const search = dialog.getByRole("searchbox");
    await search.fill("team-499");
    await dialog.getByText("No matching namespaces").waitFor();
    await dialog.getByRole("button", { name: "All", exact: true }).click();
    await search.press("Enter");
    await page.waitForURL(/namespace=team-499/);
    await page.getByText(/Read-only in team-499/).waitFor();
    await page.getByRole("button", { name: "team-499", exact: true }).click();
    await dialog.getByRole("button", { name: "All namespaces" }).click();
    await page.waitForURL(/#\/vms$/);
  });

  test("cluster administrator can select a newly created namespace on mobile", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (route) =>
      route.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          role: "administrator",
          allNamespaceAdmin: true,
        },
      }),
    );
    await page.route("**/api/v1/managed-namespaces?view=scope", (route) =>
      route.fulfill({
        json: { items: [{ name: "new-team" }, { name: "a".repeat(63) }] },
      }),
    );
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "All namespaces" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText("Cluster-wide administration").waitFor();
    assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
    await dialog.getByRole("button", { name: "new-team", exact: true }).click();
    await page.waitForURL(/namespace=new-team/);
    await page.getByRole("button", { name: "Create VM" }).click();
    assert.equal(
      await page.getByLabel("Namespace", { exact: true }).inputValue(),
      "new-team",
    );
    assert.ok(await page.getByLabel("Namespace", { exact: true }).isDisabled());
    await dialog.getByText(/Change scope in the top bar/).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Browse namespaces" }).count(),
      0,
    );
    await page.keyboard.press("Escape");
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByRole("button", { name: "Browse namespaces" }).click();
    const longName = page.getByRole("option", { name: "a".repeat(63) });
    await longName.waitFor();
    assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
    await longName.click();
    const field = page.getByLabel("Namespace", { exact: true });
    assert.equal(await field.inputValue(), "a".repeat(63));
    await page.route("**/managed-namespaces?view=scope", (r) =>
      r.fulfill({ status: 403, json: { message: "Forbidden" } }),
    );
    await field.click();
    await dialog.getByText(/Namespace list unavailable/).waitFor();
    await field.fill("known-team");
    await field.press("Tab");
    assert.equal(await field.inputValue(), "known-team");
  });

  test("platform pages use the shared namespace, including restricted scopes and browser history", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator", ["lab"]);
    await page.route("**/api/v1/managed-namespaces?view=scope", (r) =>
      r.fulfill({ json: { items: [{ name: "lab" }, { name: "other" }] } }),
    );
    const reads = [];
    await page.route("**/management/*", (r) => {
      reads.push(new URL(r.request().url()).pathname);
      return r.fulfill({ json: { items: [], canCreate: true } });
    });
    await page.goto(base + "/#/configmaps");
    const choose = page.getByRole("button", { name: "Choose namespace" });
    await choose.waitFor();
    assert.deepEqual(reads, []);
    await choose.click();
    await page.getByRole("dialog").getByText("lab", { exact: true }).click();
    await page.getByText("No ConfigMaps in this scope.").waitFor();
    assert.equal(await page.locator("main table").count(), 0);
    await page.locator(".page-actions").getByText("Create ConfigMap").waitFor();
    await page.getByRole("link", { name: "Secrets", exact: true }).click();
    await page.getByText("No Secrets in this scope.").waitFor();
    await page.locator("header.topbar .scope").click();
    await page.getByRole("dialog").getByText("other", { exact: true }).click();
    await page.getByText("Management unavailable in this namespace").waitFor();
    assert.equal(await page.getByText("Create Secret").count(), 0);
    assert.ok(reads.length >= 2 && reads.every((p) => p.includes("/lab/")));
    await page.goBack();
    await page.getByText("No Secrets in this scope.").waitFor();
  });

  test("cluster-wide directory omits redundant grants and the sidebar keeps account controls reachable", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          role: "administrator",
          username: "operator",
          allNamespaceAdmin: true,
        },
      }),
    );
    await page.route("**/api/v1/managed-namespaces", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              name: "finance",
              uid: "1",
              status: "Active",
              actions: [],
              owner: "Unclaimed",
            },
          ],
        },
      }),
    );
    await page.setViewportSize({ width: 1024, height: 600 });
    await page.goto(base + "/#/namespaces");
    await page.getByRole("link", { name: "finance" }).waitFor();
    assert.equal(await page.getByText("Kubernetes RBAC").count(), 0);
    assert.equal(await page.getByLabel("Workload access").count(), 0);
    await page.locator("nav").getByRole("link").last().focus();
    assert.ok(
      await page
        .locator(".sidebar-foot")
        .evaluate((el) => el.getBoundingClientRect().bottom <= innerHeight),
    );
  });
}
