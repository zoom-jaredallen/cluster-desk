// Real application shell, isolated catalog and controller responses.
import assert from "node:assert/strict";
export function guidedTests(test, fixture, base) {
  for (const [id, title, chartDefault] of [
    ["jellyfin", "Jellyfin", ""],
    ["plex", "Plex", ""],
    ["stirling-pdf", "Stirling PDF", ""],
    ["my-app", "My App", "docs-home"],
  ]) {
    test("Guided catalog · " + id, async (t) => {
      const { page } = await fixture(t, {
        touch: id === "plex",
        deviceScaleFactor: id === "stirling-pdf" ? 2 : 1,
      });
      async function capture(stage) {
        if (!process.env.GUIDE_CAPTURE || id !== "jellyfin") return;
        const out = process.env.GUIDE_CAPTURE;
        for (const width of [
          320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840, 5120,
        ]) {
          await page.setViewportSize({
            width,
            height: width <= 430 ? 844 : 900,
          });
          await page.evaluate(() => document.fonts.ready);
          const overflow = await page.evaluate(
            () => document.documentElement.scrollWidth - innerWidth,
          );
          assert.ok(
            overflow <= 0,
            stage + " " + width + " overflow " + overflow,
          );
          if (width !== 390 && width !== 1440) continue;
          for (const dark of [true, false]) {
            await page.evaluate((dark) => {
              document.documentElement.classList.toggle("vm-dark", dark);
              window.scrollTo(0, 0);
            }, dark);
            if (process.env.GUIDE_AXE) {
              if (!(await page.evaluate(() => !!window.axe)))
                await page.addScriptTag({ path: process.env.GUIDE_AXE });
              const problems = await page.evaluate(async () =>
                (
                  await axe.run(document.querySelector(".guide"), {
                    runOnly: {
                      type: "tag",
                      values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"],
                    },
                  })
                ).violations.map((v) => [
                  v.id,
                  v.nodes[0].target,
                  v.nodes[0].failureSummary,
                ]),
              );
              if (problems.length)
                console.log(stage, width, dark, JSON.stringify(problems));
            }
            await page.screenshot({
              path:
                out +
                "/" +
                stage +
                "-" +
                width +
                "-" +
                (dark ? "dark" : "light") +
                ".png",
              fullPage: true,
            });
          }
        }
        await page.setViewportSize({ width: 1440, height: 900 });
      }
      const ns = chartDefault || id;
      const pin = {
        id,
        version: "1.0.0",
        digest: "sha256:" + "a".repeat(64),
        publisher: "lab",
        repository: "pilot",
      };
      const summary = {
        ...pin,
        title,
        architectures: ["arm64", "amd64"],
        categories: ["Home"],
        installable: false,
        reason: "Check the deployment plan.",
      };
      const method = {
        endpoint: "web",
        option: "private",
        audience: "cluster",
        route: "none",
        tls: "internal",
        serviceType: "ClusterIP",
      };
      const assessment = {
        state: "eligible",
        planDigest: "sha256:" + "b".repeat(64),
        selected: [method],
        alternatives: [],
        warnings: [],
        permissions: ["services"],
        evidence: [],
        pending: [],
        blockers: [],
      };
      const op = {
        id: "a".repeat(32),
        name: id,
        namespace: ns,
        package: pin,
        profile: "private",
        state: "failed",
        nextCheck: "The image pull timed out.",
        uid: "controller",
        delivery: "k3s",
        planDigest: assessment.planDigest,
      };
      let confirms = 0,
        plans = 0,
        reads = 0,
        stale = true;
      await page.route("**/api/v1/session", (r) =>
        r.fulfill({
          json: {
            authenticated: true,
            mode: "local",
            writable: true,
            clusterName: "Home lab",
            applicationCatalog: true,
            applicationAdmin: true,
            persistentState: true,
            loginURL: "",
            uploadConfigured: false,
          },
        }),
      );
      await page.route("**/api/v1/marketplace/applications**", (r) =>
        r.fulfill({
          json: r.request().url().includes("/versions/")
            ? {
                summary,
                description: "Private application.",
                profiles: ["private"],
                fields: [
                  {
                    profile: "private",
                    id: "config",
                    type: "existingFilesystemClaim",
                    required: true,
                    label: "Settings volume",
                    help: "Choose an existing volume.",
                  },
                ],
                evidence: [],
                versions: [],
                lifecycle: ["private: retain config"],
                reconcilers: ["k3s"],
                guidance: {
                  suggestedName: "ignore-me",
                  chartDefault,
                  chartVersion: "3.7.0",
                  preferredIsolation: "dedicated",
                  profiles: [
                    {
                      profile: "private",
                      workload: "Direct play",
                      dependencies: [],
                      storage: [
                        {
                          input: "config",
                          purpose: "settings",
                          mount: "/config",
                          readOnly: false,
                        },
                      ],
                      endpoints: [
                        {
                          endpoint: "web",
                          protocol: "http",
                          defaultAudience: "cluster",
                          ports: [
                            {
                              servicePort: 8096,
                              transport: "TCP",
                              name: "web",
                            },
                          ],
                          options: [
                            {
                              ...method,
                              preferred: true,
                              requirements: [],
                              certificateSources: [],
                            },
                          ],
                        },
                      ],
                      installerResources: ["services"],
                      hostReads: [],
                      elevatedAccess: [],
                      runtimeApiAccess: false,
                      exclusions: [],
                    },
                  ],
                },
              }
            : { items: [summary], warnings: [], revision: "one" },
        }),
      );
      await page.route("**/api/v1/storage/claims?*", (r) =>
        r.fulfill({
          json: {
            state: "available",
            items: [
              {
                namespace: ns,
                name: "settings",
                phase: "Bound",
                uid: stale ? "old" : "new",
                capacity: "5Gi",
                volumeMode: "Filesystem",
              },
            ],
          },
        }),
      );
      await page.route("**/api/v1/launcher**", (r) =>
        r.fulfill({
          json: {
            items: [
              {
                namespace: ns,
                name: id,
                uid: "controller",
                chart: id,
                status: "Ready",
                address: "https://example.test/",
              },
            ],
            partial: false,
          },
        }),
      );
      await page.route("**/management/app-installs**", (r) => {
        const path = new URL(r.request().url()).pathname;
        if (r.request().method() === "GET") {
          if (path.endsWith("app-installs"))
            return r.fulfill({ json: { items: confirms ? [op] : [] } });
          reads++;
          return r.fulfill({
            json: {
              ...op,
              state: reads > 1 ? "endpointsReady" : "failed",
              nextCheck: reads > 1 ? "Check access." : op.nextCheck,
            },
          });
        }
        const b = r.request().postDataJSON();
        assert.ok(path.includes("/namespaces/" + ns + "/"));
        if (path.endsWith("/plan")) {
          plans++;
          return r.fulfill({ json: assessment });
        }
        if (path.endsWith("/review")) {
          if (stale) {
            stale = false;
            return r.fulfill({
              status: 409,
              json: {
                message: "Settings volume replaced. Check settings again.",
              },
            });
          }
          return r.fulfill({
            json: {
              assessment,
              delivery: "k3s",
              objects: ["Service/media"],
              retainClaims: ["settings"],
              reviewToken: "a".repeat(64),
              expiresAt: new Date(Date.now() + 60000).toISOString(),
              chartDigest: pin.digest,
              valuesDigest: pin.digest,
              renderDigest: pin.digest,
              installerImage: "installer",
            },
          });
        }
        assert.equal(b.intent.answers.config.uid, "new");
        assert.equal(b.confirmationName, id);
        assert.deepEqual(b.intent.package, pin);
        assert.equal(b.intent.name, id);
        assert.equal(b.idempotencyKey.length, 32);
        confirms++;
        return r.fulfill({
          status: 202,
          json: { ...op, state: "reconciling" },
        });
      });
      await page.goto(base() + "/#/marketplace?namespace=lab");
      const button = (name) => page.getByRole("button", { name, exact: true });
      await page.getByRole("searchbox", { name: "Search apps" }).fill(title);
      await button("View " + title).waitFor();
      await capture("discover");
      await button("View " + title).click();
      assert.equal(plans, 0);
      await button("Configure " + title).waitFor();
      await capture("details");
      await button("Configure " + title).click();
      const region = page.getByRole("region", { name: "Application setup" });
      assert.equal(
        await region.getByLabel("Namespace", { exact: true }).inputValue(),
        ns,
      );
      const volume = region.getByRole("combobox", {
        name: "Settings volume",
        exact: true,
      });
      await volume.locator("option").nth(1).waitFor({ state: "attached" });
      await capture("setup");
      await volume.selectOption({ label: "settings · 5Gi" });
      await button("Review installation").click();
      await page
        .getByText(/Settings volume replaced/)
        .first()
        .waitFor();
      assert.equal(await volume.inputValue(), "");
      await volume.selectOption({ label: "settings · 5Gi" });
      await button("Review installation").click();
      await button("Install " + title).waitFor();
      assert.equal(await region.locator("input").count(), 0);
      await capture("review");
      await button("Install " + title).click();
      await page
        .getByText("The image pull timed out.", { exact: true })
        .waitFor();
      assert.equal(
        await page.getByRole("link", { name: "Open " + title }).count(),
        0,
      );
      await capture("failed");
      await button("Recheck installation").click();
      await page
        .getByRole("link", { name: "Open " + title, exact: true })
        .waitFor();
      await capture("ready");
      assert.equal(confirms, 1);
      await button("Return to results").click();
      await button("View " + title).waitFor();
      assert.equal(
        await page.getByRole("searchbox", { name: "Search apps" }).inputValue(),
        title,
      );
    });
  }
}
