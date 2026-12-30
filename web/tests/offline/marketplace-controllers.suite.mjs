import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { extensionCurrent, extensionSigner, extensionManifest, extensionSignature, extensionInventory, extensionPlan, chooseSignedFiles } from "../fixtures/viewers.mjs";

export default function register() {
  test("Marketplace installed viewers expose only trusted version transitions", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({
        json: {
          ...extensionInventory,
          items: [{ ...extensionCurrent, version: "1.9.0" }],
          offers: ["1.10.0", "1.9.0", "1.8.0", "1.7.0"].map((version) => ({
            name: "backups",
            version,
            description: "Backup status",
            manifest: extensionManifest,
            signature: extensionSignature,
            signer: version === "1.7.0" ? "a".repeat(64) : extensionSigner,
          })),
        },
      }),
    );
    await page.goto(base + "/#/marketplace");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await button("Installed resource viewers").click();
    await button("backups").click();
    await button("Upgrade to 1.10.0").waitFor({ timeout: 3000 });
    assert.equal(
      await page.getByRole("button", { name: /^(Upgrade|Roll back) to/ }).count(),
      2,
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await button("Roll back to 1.8.0").click();
    await page
      .getByRole("heading", { name: "backups 1.8.0", exact: true })
      .waitFor({ timeout: 3000 });
  });

  test("Marketplace history loads on demand and excludes unrelated activity", async (t) => {
    const { page } = await fixture(t);
    let reads = 0;
    await page.route("**/api/v1/activity*", (route) => {
      const params = new URL(route.request().url()).searchParams;
      assert.equal(params.get("category"), "marketplace");
      assert.equal(params.get("limit"), "100");
      reads++;
      if (reads === 2) {
        assert.equal(params.get("cursor"), "earlier");
        return route.fulfill({ json: { items: [{
          time: "2026-12-11T05:00:02Z", actor: "local", namespace: "cert-manager",
          action: "Marketplace installation ready", status: 200,
          resource: "earlier-install", requestId: "older",
        }] } });
      }
      return route.fulfill({
        json: {
          next: "earlier",
          items: [
            "Marketplace installation ready",
            "Marketplace remove ready",
            "POST /api/v1/catalog/cert-manager/git-change/upgrade/commit",
            "POST vms",
          ].map((action, index) => ({
            action,
            time: "2026-12-12T05:00:02Z",
            actor: "local",
            resource: "cert-manager",
            namespace: "cert-manager",
            status: 200,
            requestId: String(index),
          })),
        },
      });
    });
    await page.goto(base + "/#/marketplace");
    const history = page.getByRole("button", { name: "Marketplace history" });
    await history.waitFor({ timeout: 3000 });
    assert.equal(reads, 0);
    await history.click();
    await page
      .getByText("Installation verified", { exact: true })
      .waitFor({ timeout: 4000 });
    await page.getByText("cert-manager removal · ready").waitFor({ timeout: 3500 });
    await page.getByText("Commit cert-manager upgrade in Git").waitFor({ timeout: 3500 });
    assert.equal(await page.locator(".activity-list li").count(), 3);
    assert.equal(reads, 1);
    const older = page.getByRole("button", { name: "Load older activity" });
    await older.click();
    await page.getByText("earlier-install").waitFor();
    assert.equal(await page.locator(".activity-list li").count(), 4);
    assert.equal(await older.count(), 0);
    assert.equal(reads, 2);
  });

  test("Marketplace removes stale controller actions on incomplete dependency review", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/git/connection", (route) =>
      route.fulfill({ json: { enabled: false, configured: false } }),
    );
    let reads = 0;
    await page.route("**/api/v1/catalog", (route) =>
      route.fulfill({
        json: {
          entries: [
            {
              id: "cert-manager",
              moduleId: "certificates",
              name: "cert-manager",
              description: "Issue certificates",
              version: "v1.21.3",
              state: "detected",
              checks: [],
            },
          ],
        },
      }),
    );
    await page.route("**/api/v1/catalog/cert-manager/plan", (route) => {
      const blocked = ++reads > 1;
      return route.fulfill({
        json: {
          package: "cert-manager",
          version: "v1.21.3",
          state: "ready",
          owner: "Flux",
          effects: [],
          recovery: [],
          checks: [
            {
              resource: "Removal preflight",
              state: blocked ? "Blocked" : "No dependents observed",
            },
            { resource: "Issuers", state: blocked ? "Unknown" : "None observed" },
          ],
          ...(blocked
            ? {}
            : {
                change: "rollback",
                filename: "patches.json",
                manifest: '{"patches":[]}',
              }),
        },
      });
    });
    await page.goto(base + "/#/marketplace");
    await page
      .getByRole("button", { name: /View package: cert-manager/ })
      .click();
    await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
    const download = page.getByRole("button", {
      name: "Download GitOps patches",
    });
    await download.waitFor({ timeout: 4000 });
    await page.getByRole("button", { name: "Refresh lifecycle report" }).click();
    await page.getByText("Blocked", { exact: true }).waitFor({ timeout: 4000 });
    assert.equal(await download.count(), 0);
    await page.getByText("Review dependencies").click();
    await page.getByText("Unknown", { exact: true }).waitFor({ timeout: 4000 });
  });

  for (const action of ["upgrade", "rollback", "remove"]) {
    test(
      "Marketplace standalone " + action + " requires a fresh, scoped review",
      async (t) => {
        const { page } = await fixture(t);
        const removing = action === "remove";
        if (removing) await page.setViewportSize({ width: 390, height: 844 });
        const entry = {
          id: "cert-manager",
          moduleId: "certificates",
          name: "cert-manager",
          description: "Issue certificates",
          version: "v1.21.3",
          state: "detected",
          checks: [],
        };
        const requests = [];
        const writes = [];
        let stale = true;
        await page.route("**/api/v1/catalog", (route) =>
          route.fulfill({ json: { entries: [entry] } }),
        );
        await page.route("**/api/v1/catalog/cert-manager/plan*", (route) => {
          const operation = new URL(route.request().url()).searchParams.get(
            "action",
          );
          requests.push(operation);
          return route.fulfill({
            json: {
              package: entry.id,
              state: "installed",
              revision: "4",
              version: entry.version,
              owner: "Standalone Helm release cert-manager/cert-manager",
              checks: [
                {
                  resource: "Removal preflight",
                  state:
                    "No dependents observed · verify ownership and CRD retention before removal",
                },
              ],
              effects: [],
              recovery: [],
              maintenanceAvailable: true,
              change: removing ? "rollback" : action,
              installation: operation
                ? {
                    state: "review",
                    action: stale ? (removing ? "rollback" : "remove") : action,
                    review: "one-review",
                    clusterUID: "cluster-a",
                    message: "Review before proceeding",
                    expiresAt: new Date(Date.now() + 300000).toISOString(),
                  }
                : undefined,
            },
          });
        });
        await page.route(
          "**/api/v1/catalog/cert-manager/installation",
          (route) => {
            if (route.request().method() === "POST") {
              writes.push(route.request().postDataJSON());
              return route.fulfill({
                status: 202,
                json: {
                  action,
                  state: "running",
                  id: "job-a",
                  message: "Checking ownership",
                },
              });
            }
            return route.fulfill({
              json: {
                action,
                state: "ready",
                id: "job-a",
                message: "Finished maintenance",
              },
            });
          },
        );
        await page.goto(base + "/#/marketplace");
        const button = (name) => page.getByRole("button", { name, exact: true });
        await button(removing ? "Installed resource viewers" : "Updates").click();
        const check = button(
          removing
            ? "Check status of cert-manager"
            : "Check versions of cert-manager",
        );
        await check.waitFor({ timeout: 3500 });
        assert.deepEqual(requests, []);
        await check.click();
        const label = {
          upgrade: "Review upgrade",
          rollback: "Review rollback",
          remove: "Review controller removal",
        }[action];
        await button(label).click();
        await page
          .getByText(/review no longer matches/i)
          .waitFor({ timeout: 3500 });
        assert.equal(
          await page.getByRole("checkbox", { name: /cluster-wide/ }).count(),
          0,
        );
        stale = false;
        await button("Refresh lifecycle report").click();
        await button(label).click();
        const confirm = button(
          { upgrade: "Upgrade", rollback: "Roll back", remove: "Remove" }[
            action
          ] + " cert-manager",
        );
        await page.getByRole("checkbox", { name: /cluster-wide/ }).check();
        const input = page
          .getByRole("dialog")
          .getByRole("textbox", { name: /to confirm/ });
        await input.fill("cert-manager");
        const confirmName = removing ? "remove cert-manager" : "cert-manager";
        if (removing) {
          assert.equal(await confirm.isDisabled(), true);
          await input.fill(confirmName);
        }
        assert.equal(writes.length, 0);
        assert.equal(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth,
          ),
          true,
        );
        await confirm.click();
        await page
          .getByText("Finished maintenance", { exact: true })
          .waitFor({ timeout: 3500 });
        assert.deepEqual(writes, [
          {
            action,
            review: "one-review",
            approveClusterScope: true,
            confirmName,
          },
        ]);
        assert.deepEqual(requests, [null, action, null, action]);
        await page.getByText("Observed progress").click();
        await page.getByText("Checking ownership", {exact:true}).waitFor({timeout:3500});
        if (removing) {
          assert.equal(await button("Open Certificates").count(), 0);
          assert.equal(await button("Open resource module").count(), 0);
        }
      },
    );
  }
  test("Marketplace commits reviewed controller pins and checks Flux separately", async (t) => {
    const { page } = await fixture(t);
    const pkg = {
      id: "cert-manager",
      moduleId: "certificates",
      name: "cert-manager",
      description: "Issue certificates",
      version: "v1.21.3",
      state: "detected",
      checks: [],
    };
    const plan = {
      ...pkg,
      package: pkg.id,
      state: "ready",
      owner: "Flux HelmRelease flux-system/cert-manager",
      effects: [],
      recovery: [],
      change: "rollback",
      filename: "patches.json",
      manifest: '{"patches":[]}',
    };
    const git = {
      enabled: true,
      configured: true,
      repository: "team/lab",
      branch: "main",
    };
    const commit = "d".repeat(40);
    const calls = [];
    const respond = (url, json) =>
      page.route("**/api/v1/" + url, (r) => r.fulfill({ json }));
    await respond("catalog", { entries: [pkg] });
    await respond("catalog/cert-manager/plan", plan);
    await respond("git/connection", git);
    await page.route("**/api/v1/catalog/cert-manager/git-change", (r) => {
      calls.push(r.request().postDataJSON());
      return r.fulfill({
        json: {
          ...git,
          path: "lab/cert-manager.yaml",
          kustomizationNamespace: "flux-system",
          kustomizationName: "apps",
          base: "b".repeat(40),
          before: "sha256:abc",
          after: "sha256:def",
          review: "fingerprint",
          commit: calls.length === 1 ? "" : commit,
        },
      });
    });
    let checks = 0;
    await page.route(
      "**/api/v1/namespaces/flux-system/delivery/Kustomization/apps",
      (r) =>
        r.fulfill({
          json: {
            item: { health: "ready" },
            applied: "main@sha1:" + (++checks > 1 ? commit : "b".repeat(40)),
          },
        }),
    );
    await page.goto(base + "/#/marketplace");
    const btn = (name) => page.getByRole("button", { name, exact: true });
    await page
      .getByRole("button", { name: /View package: cert-manager/ })
      .click();
    await btn("Refresh lifecycle report").waitFor();
    await btn("Review Git change").click({ timeout: 4000 });
    const confirm = btn("Commit rollback");
    await confirm.waitFor({ timeout: 4000 });
    assert(await confirm.isDisabled());
    await page.getByLabel("Type cert-manager to commit").fill("cert-manager");
    await confirm.click();
    await page
      .getByText("Waiting for Flux", { exact: true })
      .waitFor({ timeout: 4000 });
    await btn("Check Flux").click();
    await page
      .getByText("Flux applied this commit", { exact: true })
      .waitFor({ timeout: 4000 });
    assert.deepEqual(calls, [
      { action: "rollback" },
      { action: "rollback", review: "fingerprint", confirmName: "cert-manager" },
    ]);
  });

  test("custom viewers display projected fields with the same filters as the local preview", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/modules/custom-widget**", (r) =>
      r.fulfill({
        json: {
          module: "custom-widget",
          items: [
            {
              name: "small",
              namespace: "lab",
              kind: "Widget",
              status: "Ready",
              detail: "Interval 30m",
              fields: { Interval: "30m" },
            },
            {
              name: "large",
              namespace: "lab",
              kind: "Widget",
              status: "Not ready",
              detail: "Interval 5m",
              fields: { Interval: "5m" },
            },
          ],
          warnings: [],
        },
      }),
    );
    await page.goto(base + "/#/module/custom-widget");
    const table = page.getByRole("table", { name: "resources" });
    await table.getByText("30m", { exact: true }).waitFor({ timeout: 5000 });
    await page.getByLabel("Filter status").selectOption("Ready");
    assert.equal(await table.getByRole("button", { name: "large" }).count(), 0);
    await table.getByRole("button", { name: "small" }).click();
    await page.getByRole("article").waitFor({ timeout: 5000 });
  });

  test("RC39 repository filters, signed details and publisher grants fit mobile", async (t) => {
    const { page } = await fixture(t);
    const fingerprint = "b".repeat(64);
    const packages = ["ubuntu-server", "pi-hole"].map((name, i) => ({
      title: name,
      id: name,
      kind: i ? "application" : "vm-image",
      architectures: ["arm64"],
      repository: "examples",
      source: "Snapshot",
      signer: fingerprint,
      publisher: "lab",
      version: "1.0.0",
      revision: 2,
      minHost: "1.5.0",
      digest: "sha256:" + fingerprint,
      permissions: ["create:deployments"],
      dependencies: [],
      artifact: "oci://example.invalid/charts/" + name,
      memoryMiB: 128,
      cpuM: 100,
    }));
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({
        json: {
          ...extensionInventory,
          packages,
          publishers: [
            {
              publisher: "lab",
              repository: "examples",
              fingerprint,
              minimumRevision: 1,
              revoked: true,
              viewers: [],
              kinds: ["viewer"],
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/marketplace");
    await page.getByRole("button", { name: "Repositories", exact: true }).click();
    await page.getByLabel("Search registry packages").fill("ubuntu");
    await page.getByRole("button", { name: "ubuntu-server" }).click();
    await page.getByText("create:deployments", { exact: true }).waitFor();
    assert.equal(
      await page.evaluate(() =>
        document.activeElement.getAttribute("aria-label"),
      ),
      "Package details",
    );
    await page.keyboard.press("Escape");
    assert.equal(
      await page.evaluate(() => document.activeElement.textContent),
      "ubuntu-server",
    );
    await page.keyboard.press("Enter");
    assert.equal(await page.getByRole("button", { name: "pi-hole" }).count(), 0);
    await page.getByText("Publisher grants (1)").click();
    await page.getByText("lab · examples · Revoked").waitFor();
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
      if (process.env.DESK_CAPTURE)
        await page.screenshot({
          path: process.env.DESK_CAPTURE + "/market-" + width + ".png",
          fullPage: true,
        });
    }
  });

  test("RC40 custom viewers fetch a bounded batch and return to the first", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/modules/custom-widget**", (r) => {
      const q = new URL(r.request().url()).searchParams;
      assert.equal(q.get("page"), "viewer");
      const second = q.get("cursor") === "token";
      return r.fulfill({
        json: {
          module: "custom-widget",
          warnings: [],
          items: [
            {
              name: second ? "second-row" : "first-row",
              uid: "uid",
              namespace: "lab",
              kind: "Widget",
              status: "Ready",
              fields: {},
              detail: "",
            },
          ],
          next: second ? undefined : "token",
        },
      });
    });
    await page.goto(base + "/#/module/custom-widget");
    await page
      .getByRole("button", { name: "Next batch" })
      .click({ timeout: 5000 });
    await page
      .getByRole("button", { name: "second-row" })
      .waitFor({ timeout: 5000 });
    await page.getByRole("button", { name: "First batch" }).click();
    await page
      .getByRole("button", { name: "first-row" })
      .waitFor({ timeout: 5000 });
  });

  test("review scopes the signed viewer grant separately from installation", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/extensions", (r) =>
      r.fulfill({ json: extensionInventory }),
    );
    await page.route("**/api/v1/extensions/review", (r) => {
      assert.equal(r.request().postDataJSON().accessNamespace, "lab");
      return r.fulfill({
        json: {
          ...extensionPlan,
          accessNamespace: "lab",
          accessSubject: "system:serviceaccount:cluster-desk:desk",
          accessRisk: "Elevated · namespace read",
          rbacYaml: "kind: Role\n---\nkind: RoleBinding\n",
        },
      });
    });
    await page.goto(base + "/#/marketplace");
    await page.getByRole("button", { name: "Resource viewers" }).click();
    await page.getByRole("button", { name: "Review signed viewer" }).click();
    await chooseSignedFiles(page);
    await page.getByLabel("Permission review namespace").fill("lab");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Review change" })
      .click();
    await page
      .getByText("system:serviceaccount:cluster-desk:desk")
      .waitFor({ timeout: 5000 });
    const download = page.waitForEvent("download", { timeout: 5000 });
    await page.getByRole("button", { name: "Download RBAC proposal" }).click();
    assert.equal((await download).suggestedFilename(), "viewer-access.yaml");
  });
}
