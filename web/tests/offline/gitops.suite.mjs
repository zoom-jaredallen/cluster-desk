import { test } from "node:test";
import assert from "node:assert/strict";
import { opButton } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("drift separates ownership, a remembered configuration change and desired fields", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("capabilities*", {
      modules: ["gitops", "workloads"],
      features: ["gitops", "workloads"],
    });
    let hash = "one";
    await page.route("**/drift/inventory*", (r) =>
      r.fulfill({
        json: {
          namespace: "lab",
          name: "site",
          uid: "owner",
          revision: "main@sha1:abcdef",
          total: 2,
          offset: 0,
          items: [
            {
              namespace: "lab",
              name: "web",
              kind: "Deployment",
              uid: "obj",
              state: "owned",
              fingerprint: hash,
            },
            { namespace: "lab", name: "lost", kind: "Service", state: "missing" },
          ],
        },
      }),
    );
    await page.route("**/drift/compare", (r) => {
      const body = r.request().postDataJSON();
      assert.equal(body.uid, "obj");
      assert.equal(body.name, "web");
      return r.fulfill({
        json: {
          namespace: "lab",
          name: "web",
          kind: "Deployment",
          uid: "obj",
          resourceVersion: "13",
          matched: 0,
          different: 1,
          skipped: true,
          fields: [
            {
              path: "spec.replicas",
              desired: "3",
              live: "1",
              state: "different",
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/drift?scope=lab&name=site&uid=owner");
    await page
      .getByText("Missing", { exact: true })
      .filter({ visible: true })
      .first()
      .waitFor();
    await opButton(page, "Remember this page").click();
    hash = "two";
    await page.reload();
    await page
      .getByText("Settings changed", { exact: false })
      .filter({ visible: true })
      .first()
      .waitFor();
    await page.getByRole("link", { name: "Compare web" }).click();
    await page.setViewportSize({ width: 390, height: 844 });
    const input = page.getByRole("textbox", { name: "Rendered manifest" });
    await input.fill("kind: Deployment\n# PRIVATE-MARKER");
    await opButton(page, "Compare with live").click();
    await page.getByText("spec.replicas", { exact: true }).waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
    assert.equal(
      await page.evaluate(() =>
        JSON.stringify([localStorage, sessionStorage, location.href]).includes(
          "PRIVATE-MARKER",
        ),
      ),
      false,
    );
    await input.fill("changed");
    assert.equal(
      await page.getByText("spec.replicas", { exact: true }).count(),
      0,
    );
  });

  test("GitOps reads bookmarked Flux kinds and filters a complete inventory locally", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("capabilities*", { modules: ["gitops"], features: ["gitops"] });
    const kinds = [
      "Kustomization",
      "HelmRelease",
      "GitRepository",
      "HelmRepository",
      "OCIRepository",
      "HelmChart",
    ];
    const requests = [];
    await page.route("**/api/v1/delivery?*", (route) => {
      const query = new URL(route.request().url()).searchParams;
      assert.equal(query.get("namespace"), "lab");
      const filter = query.get("kind");
      requests.push(filter);
      const state =
        filter === "HelmChart"
          ? "missing"
          : filter === "HelmRelease"
            ? "denied"
            : "available";
      const visible = filter ? [filter] : kinds;
      const items = visible.map((kind) => ({
        namespace: "lab",
        kind,
        name: kind.toLowerCase(),
        uid: kind,
        health: "ready",
      }));
      return route.fulfill({
        json: {
          coverage: "managed-namespaces",
          kinds: visible.map((kind) => ({ kind, state })),
          items: state === "available" ? items : [],
        },
      });
    });
    await page.goto(base + "/#/gitops?namespace=lab&deliveryKind=HelmChart");
    const select = page.getByLabel("Flux kind", { exact: true });
    await select.waitFor();
    assert.deepEqual(requests, ["HelmChart"]);
    assert.equal(await select.locator("option").count(), 7);
    assert.equal(await page.getByText(/No supported Flux APIs/).count(), 0);
    await page.getByText("Incomplete Flux APIs (1)").click();
    await page.getByText(/Supported API version is not served/).waitFor();
    await select.selectOption("HelmRelease");
    await page.getByText(/Kubernetes denied access/).waitFor({ state: "attached" });
    await select.selectOption("GitRepository");
    const git = page.getByRole("link", { name: "gitrepository", exact: true });
    const helm = page.getByRole("link", { name: "helmrelease", exact: true });
    await git.waitFor();
    await select.selectOption("");
    await helm.waitFor();
    await select.selectOption("GitRepository");
    await helm.waitFor({ state: "detached" });
    await git.waitFor();
    await select.selectOption("HelmRelease");
    await helm.waitFor();
    await git.waitFor({ state: "detached" });
    assert.deepEqual(requests, ["HelmChart", "HelmRelease", "GitRepository", null]);
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText(/Kubernetes denied access/).waitFor({ state: "attached" });
    assert.deepEqual(requests.slice(4), ["HelmRelease"]);
    await page.goto(base + "/#/gitops?namespace=lab&deliveryKind=Secret");
    await page.getByText(/Select a supported Flux kind/).waitFor();
    assert.equal(requests.length, 5);
    await page.getByRole("link", { name: "All GitOps resources" }).click();
    await git.waitFor();
    assert.deepEqual(requests.slice(5), [null]);
  });

  test("GitOps follows scoped Flux revisions and distinguishes a queued request from health", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("session", {
      mode: "managed",
      authenticated: true,
      role: "administrator",
      writable: true,
      writeNamespaces: ["lab"],
      fluxReconcile: true,
    });
    await reply("capabilities*", {
      modules: ["gitops", "workloads"],
      features: ["gitops", "workloads"],
    });
    const item = {
      namespace: "lab",
      kind: "Kustomization",
      name: "checkout",
      uid: "checkout-uid",
      resourceVersion: "41",
      generation: 3,
      observedGeneration: 3,
      health: "failed",
      reason: "BuildFailed",
      guidance:
        "Check the manifest path and overlays in the selected source revision.",
    };
    const ready = {
      ...item,
      name: "reporting",
      uid: "report-uid",
      health: "ready",
    };
    await reply("delivery?namespace=lab", {
      coverage: "managed-namespaces",
      kinds: [
        { kind: "Kustomization", state: "available" },
        { kind: "HelmRelease", state: "denied" },
        { kind: "OCIRepository", state: "missing" },
      ],
      items: [item, ready],
    });
    const requestedAt = new Date().toISOString();
    const operations = [];
    let requestState = "none";
    let stale = true;
    const detail = {
      item,
      source: {
        namespace: "lab",
        kind: "GitRepository",
        name: "apps",
        uid: "source-uid",
      },
      sourceState: "available",
      dependencies: [{ namespace: "lab", kind: "Kustomization", name: "base" }],
      dependenciesTruncated: false,
      desired: "main@sha1:3333",
      desiredBasis: "Latest artifact reported ready by GitRepository",
      attempted: "main@sha1:2222",
      applied: "main@sha1:1111",
      reconcileAllowed: true,
    };
    await page.route(
      "**/api/v1/namespaces/lab/delivery/Kustomization/checkout?uid=checkout-uid",
      (route) =>
        route.fulfill({
          json: {
            ...detail,
            requestState,
            ...(requestState === "none" ? {} : { requestedAt }),
            ...(requestState === "handled" ? { handledAt: requestedAt } : {}),
          },
        }),
    );
    await page.route(
      "**/api/v1/namespaces/lab/delivery/Kustomization/checkout/reconcile",
      (route) => {
        const body = route.request().postDataJSON();
        operations.push(body);
        if (!body.confirm) {
          return route.fulfill({
            json: {
              state: "review",
              requestedAt,
              token: "fixture-token",
              expires: Math.floor(Date.now() / 1000) + 120,
            },
          });
        }
        if (stale) {
          stale = false;
          return route.fulfill({
            status: 409,
            json: {
              message: "The Flux object changed. Refresh and review again.",
            },
          });
        }
        requestState = "pending";
        return route.fulfill({
          status: 202,
          json: { state: "accepted", requestedAt },
        });
      },
    );

    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/gitops?namespace=lab");
    await page.getByRole("link", { name: "checkout", exact: true }).waitFor();
    await page
      .getByLabel("Attention", { exact: true })
      .selectOption("needs-attention");
    assert.equal(
      await page.getByRole("link", { name: "reporting", exact: true }).count(),
      0,
    );
    await page.getByText("Incomplete Flux APIs (2)").click();
    await page.getByText("Kubernetes denied access.", { exact: false }).waitFor();
    await page.getByRole("link", { name: "checkout", exact: true }).click();
    await page.getByText("main@sha1:2222", { exact: true }).waitFor();
    const source = page.getByRole("link", { name: /GitRepository.*apps/ });
    assert.match(
      await source.getAttribute("href"),
      /scope=lab&kind=GitRepository&name=apps&uid=source-uid/,
    );
    assert.match(
      await page
        .getByRole("link", { name: "Inspect drift" })
        .getAttribute("href"),
      /scope=lab&name=checkout&uid=checkout-uid/,
    );
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth),
      390,
    );
    const open = page.getByRole("button", { name: "Review reconcile" });
    const dialog = page.getByRole("dialog", { name: "Review reconcile" });
    await open.click();
    await dialog.getByRole("button", { name: "Cancel" }).click();
    assert(await open.evaluate((node) => node === document.activeElement));
    await open.click();
    await dialog.getByRole("button", { name: "Run admission review" }).click();
    const confirm = dialog.getByRole("button", {
      name: "Request reconciliation",
    });
    await dialog.getByLabel("Type checkout to confirm").fill("other");
    assert(await confirm.isDisabled());
    await dialog.getByLabel("Type checkout to confirm").fill("checkout");
    await confirm.click();
    await dialog
      .getByRole("alert")
      .getByText("The Flux object changed. Refresh and review again.")
      .waitFor();
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await open.click();
    await dialog.getByRole("button", { name: "Run admission review" }).click();
    await dialog.getByLabel("Type checkout to confirm").fill("checkout");
    await confirm.click();
    await page
      .getByText("Pending controller acknowledgement", { exact: true })
      .waitFor();
    assert.deepEqual(operations[0], {
      uid: "checkout-uid",
      resourceVersion: "41",
    });
    assert.equal(operations[3].confirm.requestedAt, requestedAt);
    requestState = "handled";
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText("Handled by Flux", { exact: true }).waitFor();
    await page.getByText("BuildFailed", { exact: true }).waitFor();
    Object.assign(detail, { remote: true, reconcileAllowed: false });
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText(/deploys to a remote cluster/).waitFor();
    assert.equal(
      await page.getByRole("link", { name: "Workload logs" }).count(),
      0,
    );
    assert.equal(
      await page.getByRole("link", { name: "Rollout recovery" }).count(),
      0,
    );
    assert.equal(await open.count(), 0);
    await page.getByRole("link", { name: "Back to GitOps" }).click();
    await page.getByRole("link", { name: "checkout", exact: true }).waitFor();
    assert.equal(
      await page.getByLabel("Attention", { exact: true }).inputValue(),
      "needs-attention",
    );
  });
}
