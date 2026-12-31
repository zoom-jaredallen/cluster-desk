import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { test } from "node:test";
// Real application shell, isolated catalog and controller responses.
import assert from "node:assert/strict";
// Layout, artwork, text and styles must match exactly. Chrome can round
// gradient and antialiasing samples differently under load. Limit both
// per-channel and mean error when comparing those decoded samples.
async function sameHome(page, first, second) {
  if (first.equals(second)) return true;
  return page.evaluate(
    async (sources) => {
      const [a, b] = await Promise.all(
        sources.map(async (src) => {
          const image = new Image();
          image.src = src;
          await image.decode();
          const canvas = document.createElement("canvas");
          canvas.width = image.width;
          canvas.height = image.height;
          const context = canvas.getContext("2d");
          context.drawImage(image, 0, 0);
          return context.getImageData(0, 0, image.width, image.height);
        }),
      );
      if (a.width !== b.width || a.height !== b.height) return false;
      let total = 0;
      for (let i = 0; i < a.data.length; i += 4) {
        let delta = 0;
        for (let channel = 0; channel < 4; channel++)
          delta = Math.max(
            delta,
            Math.abs(a.data[i + channel] - b.data[i + channel]),
          );
        if (delta > 14) return false;
        total += delta;
      }
      return total <= 0.1 * a.width * a.height;
    },
    [first, second].map(
      (buffer) => "data:image/png;base64," + buffer.toString("base64"),
    ),
  );
}
function guidedTests(test, fixture, base) {
  test("Marketplace and Apps show installations across authorized namespaces after reload", async (t) => {
    const { page } = await fixture(t);
    const items = [
      {
        name: "seerr",
        namespace: "media",
        state: "endpointsReady",
        uid: "live",
      },
      {
        name: "memos",
        namespace: "notes",
        state: "endpointsReady",
        uid: "private",
      },
      {
        name: "memos",
        namespace: "work",
        state: "reconciling",
        uid: "pending",
      },
    ].map((a, i) => ({
      ...a,
      id: String(i + 1).repeat(32),
      delivery: "k3s",
      title: i === 0 ? "Seerr" : "Memos",
      package: { id: a.name },
    }));
    let mounted = true;
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          authenticated: true,
          mode: "local",
          writable: true,
          clusterName: "Home lab",
          applicationCatalog: mounted,
          applicationAdmin: true,
          persistentState: true,
          loginURL: "",
          uploadConfigured: false,
        },
      }),
    );
    let partial = false;
    await page.route("**/api/v1/management/app-installs", (r) =>
      r.fulfill({ json: { items, partial } }),
    );
    await page.route(
      "**/api/v1/namespaces/notes/management/app-installs",
      (r) => r.fulfill({ json: { items: [items[1]] } }),
    );
    await page.route("**/api/v1/launcher*", (r) =>
      r.fulfill({
        json: {
          partial: false,
          items: [
            {
              ...items[0],
              chart: "seerr",
              status: "Ready",
              address: "https://media.example.test/",
            },
          ],
        },
      }),
    );
    const check = async (stage) => {
      for (const width of [320, 1280]) {
        await page.setViewportSize({ width, height: 800 });
        for (const dark of [true, false]) {
          await page.emulateMedia({ colorScheme: dark ? "dark" : "light" });
          await page.waitForFunction(
            (d) =>
              document.documentElement.style.colorScheme ===
              (d ? "dark" : "light"),
            dark,
            { timeout: 3000 },
          );
          await page.evaluate(() => document.fonts.ready);
          assert(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          if (process.env.INVENTORY_SHOTS)
            await page.screenshot({
              path:
                process.env.INVENTORY_SHOTS +
                "/" +
                stage +
                width +
                dark +
                ".png",
            });
        }
      }
    };
    await page.goto(base() + "/#/marketplace?view=directory");
    const journal = page.getByRole("region", {
      name: "Application installations",
    });
    await journal
      .getByRole("button", { name: /seerr.*media/i })
      .waitFor({ timeout: 5000 });
    assert.equal(await journal.getByRole("button").count(), 3);
    await check("installed");
    partial = true;
    await page.reload();
    await journal.getByText(/Some namespaces/).waitFor();
    await journal.getByRole("button", { name: /memos.*work/i }).waitFor();
    partial = false;
    await page.goto(base() + "/#/apps");
    await page.reload();
    await page.getByRole("link", { name: /Open seerr.*media/i }).waitFor();
    const grid = page.locator(".launch-grid");
    const link = grid.getByRole("button", { name: /Check access for memos.*notes/i });
    await link.waitFor();
    assert.equal(await grid.locator(".launch-item").count(),3);
    await grid.getByText(/Waiting for the controller/).waitFor();
    await grid.getByRole("button",{name:/Options for Memos.*notes/i}).click();
    const manage = page.getByRole("link",{name:"Manage installation"});
    assert.match(await manage.getAttribute("href"), /namespace=notes.*operation=2222/);
    await page.getByRole("button",{name:"Close",exact:true}).click();
    await check("apps");
    mounted = false;
    await page.reload();
    await link.waitFor();
    await page.goto(base() + "/#/marketplace?view=directory");
    await journal.getByRole("button", { name: /seerr.*media/i }).waitFor();
    await page.goto(base() + "/#/marketplace?view=directory&namespace=notes");
    await journal.getByRole("heading", { name: /in notes/ }).waitFor();
    await journal.getByRole("button", { name: /memos/i }).waitFor();
    assert.equal(await journal.getByRole("button").count(), 1);
  });

  test("Guided catalog · preserves illustrated Discover in both themes", async (t) => {
    const { page } = await fixture(t);
    let dnsRequests = 0;
    await page.route("**/api/v1/marketplace/external-dns", (r) => {
      dnsRequests++;
      return r.fulfill({ json: { digest: "sha256:" + "b".repeat(64), version: "1.4.0" } });
    });
    let scope = {},
      mounted = false,
      requests = 0;
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          authenticated: true,
          mode: "local",
          writable: true,
          clusterName: "Home lab",
          applicationCatalog: mounted,
          applicationAdmin: true,
          dnsAdmin: true,
          ...scope,
          persistentState: true,
          loginURL: "",
          uploadConfigured: false,
        },
      }),
    );
    await page.route("**/api/v1/marketplace/applications**", (r) => {
      requests++;
      if (r.request().url().includes("/versions/"))
        return r.fulfill({
          status: 404,
          json: { error: "Package withdrawn." },
        });
      assert.equal(
        new URL(r.request().url()).searchParams.get("signed"),
        "true",
      );
      const filter = new URL(r.request().url()).searchParams.get("category");
      const row = {
        publisher: "lab",
        repository: "lab",
        id: "jellyfin",
        title: "Jellyfin",
        version: "1.0.0",
        digest: "sha256:" + "a".repeat(64),
        architectures: ["amd64", "arm64"],
        categories: ["Media"],
        website: "https://jellyfin.org/",
        description: "Stream your own media library.",
      };
      return r.fulfill({
        json: {
          items:
            filter === "AI"
              ? []
              : [
                  row,
                  {
                    ...row,
                    id: "plex",
                    title: "Plex",
                    digest: "sha256:" + "b".repeat(64),
                    website: "javascript:alert(1)",
                    blocked: "Playback tests pending.",
                  },
                ],
          categories: ["AI", "Media"],
          warnings: [],
        },
      });
    });
    await page.route("**/api/v1/extensions", (r) =>
      r.fulfill({
        json: {
          revision: "home",
          items: [
            {
              name: "flux-sources",
              version: "1.1.0",
              enabled: true,
              verified: true,
            },
          ],
          packages: ["1.1.0", "1.0.0"].map((version) => ({
            id: "flux-sources",
            version,
            title: "Flux Sources",
            publisher: "Cluster Desk",
            kind: "viewer",
            repository: "viewers",
            source: "Bundled",
            architectures: [],
            digest: version,
          })),
        },
      }),
    );
    await page.route("**/api/v1/catalog", (r) =>
      r.fulfill({
        json: {
          entries: [
            {
              id: "cert-manager",
              name: "cert-manager",
              version: "v1.21.3",
              moduleId: "certificates",
              description:
                "Issue and renew TLS certificates through Kubernetes resources.",
              state: "detected",
              checks: [],
            },
            {
              id: "flux",
              name: "Flux",
              version: "v2.10.1",
              moduleId: "gitops",
              description:
                "Reconcile Kubernetes configuration and Helm releases from Git.",
              state: "detected",
              checks: [],
            },
          ],
        },
      }),
    );
    const home = page.locator("main");
    const button = (name) => home.getByRole("button", { name, exact: true });
    const baseline = new Map();
    for (const enabled of [false, true]) {
      mounted = enabled;
      if (enabled) await page.reload();
      else await page.goto(base() + "/#/marketplace?namespace=lab");
      await home.getByText("Lights on at sunset.").waitFor();
      await home.getByText("Flux Sources", { exact: true }).first().waitFor();
      await home.getByText("Controller catalog").waitFor();
      if (enabled) await button("Install Jellyfin").waitFor();
      assert.deepEqual(
        await home.locator(".market-shelf strong").allTextContents(),
        enabled ? ["Jellyfin", "Plex"] : [],
      );
      await button("Infrastructure").waitFor();
      assert.equal(await home.locator(".dns-offer").count(), 0);
      await page.addStyleTag({
        content:
          "* { transition: none !important; animation: none !important; }",
      });
      for (const width of [390, 1440, 2880]) {
        await page.setViewportSize({
          width,
          height: width === 390 ? 844 : 1150,
        });
        for (const dark of [false, true]) {
          const key = "home-" + width + "-" + (dark ? "dark" : "light");
          await page.evaluate(async (dark) => {
            document.documentElement.classList.toggle("vm-dark", dark);
            await document.fonts.ready;
            await Promise.all(
              Array.from(
                document.querySelectorAll(".market-feature"),
                async (el) => {
                  const url =
                    getComputedStyle(el).backgroundImage.match(
                      /url\("([^"]+)"\)/,
                    )?.[1];
                  if (url) {
                    const image = new Image();
                    image.src = url;
                    await image.decode();
                  }
                },
              ),
            );
            await new Promise((resolve) =>
              requestAnimationFrame(() => requestAnimationFrame(resolve)),
            );
          }, dark);
          if (enabled) {
            const offset = await home
              .locator(".market-offer")
              .first()
              .evaluate(
                (row) =>
                  row.querySelector("strong").getBoundingClientRect().left -
                  row.querySelector("p").getBoundingClientRect().left,
              );
            assert.ok(Math.abs(offset) < 1, key + " misaligned app name");
            assert.ok(
              await page.evaluate(
                () => document.documentElement.scrollWidth <= innerWidth,
              ),
            );
          }
          const hero = home.locator(".market-features");
          const layout = await hero.evaluate((root) => {
            const origin = root.getBoundingClientRect();
            return [
              root.innerText,
              ...Array.from(root.querySelectorAll("*"), (el) => {
                const rect = el.getBoundingClientRect();
                const style = getComputedStyle(el);
                return [
                  el.tagName,
                  rect.x - origin.x,
                  rect.y - origin.y,
                  rect.width,
                  rect.height,
                  style.font,
                  style.color,
                  style.background,
                  style.border,
                  style.borderRadius,
                ];
              }),
            ];
          });
          const captureHome = () =>
            hero.screenshot({
              animations: "disabled",
              caret: "hide",
              path: process.env.GUIDE_CAPTURE
                ? process.env.GUIDE_CAPTURE +
                  "/" +
                  (enabled ? "" : "base-") +
                  key +
                  ".png"
                : undefined,
            });
          const pixels = await captureHome();
          if (enabled) {
            const original = baseline.get(key);
            assert.ok(
              JSON.stringify(layout) === original.layout,
              key + " layout changed on mount",
            );
            // Large SVG gradients can still be rasterizing at the first
            // capture. Recheck after paint without relaxing the pixel bounds.
            let matches = await sameHome(page, original.pixels, pixels);
            if (!matches) {
              await page.evaluate(
                () =>
                  new Promise((done) =>
                    requestAnimationFrame(() => requestAnimationFrame(done)),
                  ),
              );
              matches = await sameHome(
                page,
                original.pixels,
                await captureHome(),
              );
            }
            assert.ok(matches, key + " changed on mount");
          } else baseline.set(key, { layout: JSON.stringify(layout), pixels });
        }
      }
    }
    assert.equal(dnsRequests, 0, "Discover should not query the DNS installer");
    assert.ok(requests > 0);
    assert.equal(await home.locator(".market-shelf a").count(), 1);
    assert.equal(
      await home.locator(".market-shelf a").getAttribute("href"),
      "https://jellyfin.org/",
    );
    assert.equal(await button("Install Plex").count(), 0);
    await home.getByText("Playback tests pending.").waitFor();
    await home.getByRole("combobox", { name: "Category" }).selectOption("AI");
    await home
      .getByText(/No matching applications/)
      .first()
      .waitFor();
    await button("Clear filters").click();
    await button("Install Jellyfin").click();
    await button("Return to results").waitFor();
    await button("Return to results").click();
    await button("Applications").click();
    await home.getByRole("region", { name: "Application catalog" }).waitFor();
    await button("Discover").click();
    await home.getByText("Lights on at sunset.").waitFor();
    const search = page.getByRole("searchbox", { name: "Search apps" });
    await search.fill("jellyfin");
    await home.getByRole("region", { name: "Application catalog" }).waitFor();
    await search.fill("");
    await home.getByText("Apps for your cluster").waitFor();
    await button("Infrastructure").click();
    await page.waitForURL(/view=infrastructure/);

    // The installer uses namespace grants, independently of Desk settings.
    for (const [role, writeNamespaces, install] of [
      ["administrator", ["media"], true],
      ["administrator", [], false],
      ["operator", ["media"], false],
    ]) {
      scope = { mode: "managed", role, writeNamespaces, applicationAdmin: false };
      await page.goto(base() + "/#/marketplace");
      await page.reload();
      await button("View Jellyfin").waitFor();
      const action = install ? "Install Jellyfin" : "Details for Jellyfin";
      assert.equal(await button(action).count(), 1, role + " " + writeNamespaces);
      assert.equal(await button("Install Plex").count(), 0);
    }
  });
  for (const [id, title, chartDefault] of [
    ["jellyfin", "Jellyfin", ""],
    ["plex", "Plex", ""],
    ["stirling-pdf", "Stirling PDF", ""],
    ["my-app", "My App", "docs-home"],
    ["grafana", "Grafana", ""],
    ["stateless", "Stateless demo", ""],
  ]) {
    test("Guided catalog · " + id, async (t) => {
      const { page } = await fixture(t, {
        touch: id === "plex",
        deviceScaleFactor: id === "stirling-pdf" ? 2 : 1,
      });
      async function capture(stage) {
        if (
          !process.env.GUIDE_CAPTURE ||
          (id !== "jellyfin" && id !== "grafana")
        )
          return;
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
            const scheme = dark ? "dark" : "light";
            await page.emulateMedia({ colorScheme: scheme });
            await page.waitForFunction(
              (s) =>
                getComputedStyle(document.documentElement).colorScheme === s,
              scheme,
              { timeout: 3000 },
            );
            await page.evaluate(() => window.scrollTo(0, 0));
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
              assert.deepEqual(
                problems,
                [],
                stage + " " + width + " " + dark + JSON.stringify(problems),
              );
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
      const library = ["jellyfin", "plex"].includes(id);
      const denied = id === "my-app";
      const wrongProfile = id === "plex";
      const lost = id === "stirling-pdf";
      if (lost)
        await page.addInitScript(() =>
          Object.defineProperty(crypto, "randomUUID", { value: undefined }),
        );
      let previous,
        recovered = false,
        empty = denied;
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
        manifestPreview:
          "apiVersion: v1\nkind: Service\nmetadata:\n  name: media\n",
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
        uid: denied ? "" : "controller",
        delivery: "k3s",
        planDigest: assessment.planDigest,
      };
      let confirms = 0,
        plans = 0,
        reads = 0,
        stale = true;
      await page.route("**/api/v1/activity?*", (r) => {
        const query = new URL(r.request().url()).searchParams;
        assert.equal(query.get("category"), "marketplace");
        assert.equal(query.get("limit"), "100");
        if (denied) assert.equal(query.get("namespace"), ns);
        return r.fulfill({ json: { items: [] } });
      });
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
      const current = {
        summary,
        description: "Private application.",
        website: "https://jellyfin.org/",
        appVersion: "10.11.0",
        profiles: ["private"],
        fields: [
          {
            profile: "private",
            id: "quality",
            helmPath: ["playback", "quality"],
            chartDefaultJson: '"Low"',
            label: "Playback quality",
            type: "enum",
            help: "",
            choices: ["Original", "Low"],
            required: true,
            defaultJson: '"Original"',
          },
          ...(library
            ? [
                {
                  profile: "private",
                  id: "media",
                  type: "existingFilesystemClaim",
                  required: true,
                  label: "Media volume",
                  help: "Existing library.",
                },
              ]
            : []),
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
        versions: [
          { version: "1.1.0", digest: "sha256:" + "c".repeat(64) },
          pin,
        ],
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
              retainExistingClaims: ["media", "config"],
              backupInputs: ["config"],
              migration: "Settings format 1",
              recovery: "Restore settings to a new volume.",
              dependencies: [],
              storage: [
                ...(library
                  ? [
                      {
                        input: "media",
                        purpose: "library",
                        mount: "/media",
                        readOnly: true,
                      },
                    ]
                  : []),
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
                      termination: "none",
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
      };
      if (id === "my-app") {
        current.guidance.chartDigest = pin.digest;
        current.upstreamStable = "3.9.0";
        current.chartChoices = [pin, current.versions[0]].map((p, i) => ({
          ...p,
          chartVersion: i ? "3.8.0" : "3.7.0",
          chartDigest: p.digest,
          appVersion: i ? "10.12.0" : "10.11.0",
        }));
      }
      const candidate = structuredClone(current);
      if (id === "my-app") {
        candidate.guidance.chartDigest = current.versions[0].digest;
        candidate.appVersion = "10.12.0";
      }
      Object.assign(candidate.summary, current.versions[0]);
      candidate.guidance.chartVersion = "3.8.0";
      const changes = candidate.guidance.profiles[0];
      changes.migration = "Settings format 2 requires migration.";
      changes.storage[0].readOnly = false;
      changes.endpoints[0].options[0].audience = "lan";
      changes.endpoints[0].options[0].serviceType = "LoadBalancer";
      changes.runtimeApiAccess = true;
      let created = 0,
        credential = false;
      const scalable = id === "stateless";
      const releaseInitialPlan = Promise.withResolvers();
      if (scalable) {
        stale = false;
        current.fields = [
          {
            id: "replicas",
            profile: "private",
            label: "Replicas",
            type: "integer",
            minimum: 1,
            maximum: 3,
            helmPath: ["replicaCount"],
            defaultJson: "1",
            required: true,
            help: "Up to three copies.",
          },
        ];
        current.guidance.profiles[0].storage = [];
      }
      const provision = id === "grafana";
      if (provision) {
        stale = false;
        empty = true;
        current.website = "https://grafana.com/";
        current.guidance.chartVersion = "15.4.0";
        current.appVersion = "13.4.0";
        current.fields[0] = {
          ...current.fields[0],
          id: "theme",
          helmPath: ["env", "GF_USERS_DEFAULT_THEME"],
          label: "Default theme",
          choices: ["light", "dark"],
          chartDefaultJson: '"dark"',
          defaultJson: '"light"',
        };
        current.fields.find((f) => f.id === "config").helmPath = [
          "persistence",
          "existingClaim",
        ];
        current.fields.push({
          id: "keys",
          profile: "private",
          label: "Admin account",
          type: "existingSecret",
          required: true,
          help: "",
        });
        current.fields.push({
          id: "replicas",
          profile: "private",
          label: "Replicas",
          type: "integer",
          minimum: 1,
          maximum: 1,
          helmPath: ["replicas"],
          defaultJson: "1",
          required: true,
          help: "SQLite requires one replica.",
        });
      }
      let updateReads = 0;
      await page.route("**/api/v1/marketplace/applications**", (r) =>
        r.fulfill({
          json: r.request().url().includes("/versions/")
            ? id === "my-app" && r.request().url().includes("/versions/1.1.0?")
              ? candidate
              : current
            : {
                items: [summary],
                categories: ["Home", "Files"],
                warnings: [],
                revision: "one",
              },
        }),
      );
      await page.route("**/api/v1/storage/claims?*", (r) =>
        r.fulfill({
          json: {
            state: "available",
            items: empty
              ? []
              : [
                  ...(library
                    ? [
                        {
                          namespace: ns,
                          name: "library",
                          phase: "Bound",
                          uid: "library",
                          capacity: "500Gi",
                          volumeMode: "Filesystem",
                        },
                      ]
                    : []),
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
                uid: id === "plex" ? "replaced" : "controller",
                chart: id,
                status: "Ready",
                address: "https://example.test/",
              },
            ],
            partial: false,
          },
        }),
      );
      await page.route("**/management/app-installs**", async (r) => {
        const path = new URL(r.request().url()).pathname;
        if (r.request().method() === "GET") {
          if (path.endsWith("app-installs"))
            return r.fulfill({ json: { items: confirms ? [op] : [] } });
          if (path.endsWith("/update-plan")) {
            assert.equal(
              path,
              "/api/v1/namespaces/" +
                ns +
                "/management/app-installs/operations/" +
                op.id +
                "/update-plan",
            );
            assert.equal(
              new URL(r.request().url()).searchParams.get("uid"),
              op.uid,
            );
            updateReads++;
            if (updateReads === 4)
              return r.fulfill({
                status: 409,
                json: { message: "Release identity changed" },
              });
            return r.fulfill({
              json: {
                operation: {
                  ...op,
                  state: "endpointsReady",
                  privateService: "owned-web",
                  privatePort: 8096,
                },
                current:
                  updateReads === 3 ? { ...current, versions: [pin] } : current,
                candidate: updateReads === 1 ? candidate : undefined,
                sourceRevision: 42,
                sourceDigest: "sha256:" + "e".repeat(64),
                blockers: ["Verify the backup before updating."],
              },
            });
          }
          reads++;
          return r.fulfill({
            json: {
              ...op,
              state:
                denied && !recovered
                  ? "denied"
                  : reads > 1
                    ? "endpointsReady"
                    : "failed",
              ...(reads > 1
                ? { privateService: "owned-web", privatePort: 8096 }
                : {}),
              nextCheck: reads > 1 ? "Check access." : op.nextCheck,
            },
          });
        }
        const b = r.request().postDataJSON();
        if (path.endsWith("/resources")) {
          if (!provision)
            return r.fulfill({ json: { resources: [], volumes: [] } });
          const options = [
            { id: "config", storageClass: "ssd", sizeGi: 8 },
            { id: "config", storageClass: "ssd", sizeGi: 12 },
          ];
          const volumes = b.volumes.length
            ? b.volumes
            : [options[created ? 1 : 0]];
          if (b.reviewToken) {
            assert.equal(b.reviewToken, credential ? "retry12" : "ticket12");
            // A Secret was created before a failed claim creation. The next
            // request has to read it again and review only the missing claim.
            if (!credential) {
              credential = true;
              return r.fulfill({
                status: 409,
                json: { message: "The volume could not be created." },
              });
            }
            assert.equal(volumes[0].sizeGi, 12);
            assert.equal(++created, 1);
            empty = false;
          }
          return r.fulfill({
            json: {
              resources: [
                {
                  id: "keys",
                  name: "admin",
                  kind: "Secret",
                  options: [],
                  uid: credential ? "secret-uid" : "",
                },
                {
                  id: "config",
                  kind: "PersistentVolumeClaim",
                  name: "settings",
                  uid: created ? "new" : "",
                  options,
                },
              ],
              volumes,
              reviewToken: !b.reviewToken
                ? (credential ? "retry" : "ticket") + volumes[0].sizeGi
                : undefined,
            },
          });
        }
        assert.ok(path.includes("/namespaces/" + ns + "/"));
        if (path.endsWith("/plan")) {
          plans++;
          if (scalable && plans === 1) {
            await releaseInitialPlan.promise;
            return r.fulfill({ json: { ...assessment, state: "blocked" } });
          }
          if (scalable)
            assessment.helmValuesJson = JSON.stringify({
              replicaCount: Number(b.answers.replicas.value),
              service: { type: "ClusterIP" },
            });
          if (provision) {
            assert.equal(created, 1);
            assessment.helmValuesJson = JSON.stringify({
              admin: { existingSecret: "admin" },
              persistence: { existingClaim: "settings" },
              env: {
                GF_USERS_DEFAULT_THEME: b.answers.theme.value,
              },
              replicas: 1,
              rbac: { create: false },
            });
          }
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
              retainClaims: library ? ["settings", "library"] : ["settings"],
              recoverOperation: b.recoverOperation,
              reviewToken: "a".repeat(64),
              expiresAt: new Date(Date.now() + 60000).toISOString(),
              chartDigest: pin.digest,
              valuesDigest: pin.digest,
              renderDigest: pin.digest,
              installerImage: "installer",
            },
          });
        }
        if (scalable)
          assert.deepEqual(b.intent.answers, { replicas: { value: "3" } });
        else assert.equal(b.intent.answers.config.uid, "new");
        assert.equal(b.confirmationName, id);
        assert.deepEqual(b.intent.package, pin);
        assert.equal(b.intent.name, id);
        assert.equal(b.idempotencyKey.length, 32);
        if (library) assert.equal(b.intent.answers.media.uid, "library");
        if ((lost || wrongProfile) && !previous) {
          previous = b;
          if (wrongProfile)
            return r.fulfill({ status: 202, json: { ...op, profile: "different", state: "reconciling" } });
          return r.abort("failed");
        }
        if (lost || wrongProfile) assert.deepEqual(b, previous);
        if (denied && confirms) {
          assert.equal(b.recoverOperation, op.id);
          recovered = true;
        }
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
      assert.equal(
        await page
          .locator(".guide-filters option")
          .getByText("Files", { exact: true })
          .count(),
        1,
      );
      await capture("discover");
      await button("View " + title).click();
      assert.equal(plans, 0);
      await button("Configure " + title).waitFor();
      await capture("details");
      if (id === "my-app") {
        const chart = page.getByRole("combobox", { name: "Chart version" });
        assert.equal(await chart.inputValue(), current.versions[0].digest);
        await page
          .getByText("Upstream 3.9.0 · Awaiting verification")
          .waitFor();
        assert.equal(await chart.locator("option").count(), 2);
        await chart.selectOption(pin.digest);
        await page
          .getByText("10.11.0", { exact: true })
          .waitFor({ timeout: 3000 });
        assert.equal(await chart.inputValue(), pin.digest);
        assert.equal(plans, 0);
      }
      const initialPlan = scalable && page.waitForRequest("**/plan");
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
      if (scalable) {
        // Keep the first request in flight as typing starts.
        const delayed = await initialPlan;
        const aborted = page.waitForEvent("requestfailed", {
          predicate: (request) => request === delayed,
          timeout: 5000,
        });
        const replicas = region.getByRole("spinbutton");
        for (const value of ["3", "1", "3", "2"]) {
          await replicas.fill(value);
          assert(await button("Review installation").isDisabled());
          await page.waitForTimeout(275);
        }
        await region.getByText("Ready for review").waitFor();
        assert.equal(plans, 2, "one initial plan and one for the final draft");
        releaseInitialPlan.resolve();
        await aborted;
        assert(await button("Review installation").isEnabled());
        await button("Edit Helm values").click();
        const editor = page.getByLabel("Helm values (YAML)");
        const yaml = await editor.inputValue();
        assert.match(yaml, /replicaCount: 2/);
        await editor.fill(yaml.replace("2", "4"));
        assert(await button("Apply values").isDisabled());
        await editor.fill(yaml.replace("2", "3"));
        assert.equal(await region.getByRole("spinbutton").inputValue(), "3");
        await button("Apply values").click();
        await button("Review installation").click();
        await button("Install " + title).click();
        await region.waitFor({ state: "hidden" });
        assert.equal(confirms, 1);
        return;
      }
      if (provision) {
        await button("Review resources").waitFor({ timeout: 4000 });
        await capture("storage");
        await button("Edit storage").click();
        await region.getByLabel("Size (GiB)").selectOption("12");
        await button("Review resources").click();
        assert.equal(created, 0);
        await region
          .getByText(/12 GiB on ssd/)
          .first()
          .waitFor();
        await button("Back").click();
        assert.equal(credential, false);
        await button("Review resources").click();
        await button("Create resources").click();
        await region.getByText("The volume could not be created.").waitFor();
        await region.getByText("Created", { exact: true }).waitFor();
        assert.equal(created, 0);
        await button("Review resources").click();
        await button("Create resources").click();
        await region.getByText(/12 GiB on ssd/).waitFor();
        await button("Review installation").waitFor();
        await region.getByText("Ready for review").waitFor();
        await button("Edit Helm values").click();
        const editor = page.getByLabel("Helm values (YAML)");
        await capture("synchronized");
        const full = await editor.inputValue();
        assert.match(full, /existingSecret: admin/);
        assert.match(full, /create: false/);
        await editor.fill(full.replace("create: false", "create: true"));
        assert(await button("Apply values").isDisabled());
        await editor.fill(full.replace("light", "dark"));
        const select = region.getByRole("combobox", {
          name: "Default theme",
          exact: true,
        });
        assert.equal(await select.inputValue(), "dark");
        await select.selectOption("light");
        assert.match(
          await editor.inputValue(),
          /GF_USERS_DEFAULT_THEME: light/,
        );
        await button("Apply values").click();
        await button("Review installation").click();
        await button("Install Grafana").click();
        await region.waitFor({ state: "hidden" });
        assert.equal(confirms, 1);
        assert.equal(created, 1);
        return;
      }
      if (empty) {
        await page.getByRole("link", { name: "View storage claims" }).waitFor();
        assert.equal(plans, 0);
        empty = false;
        await button("Recheck settings").click();
      }
      await volume.locator("option").nth(1).waitFor({ state: "attached" });
      await capture("setup");
      if (id === "jellyfin") {
        await button("Edit Helm values").click({ timeout: 2000 });
        const editor = page.getByLabel("Helm values (YAML)", { exact: true });
        assert.match(await editor.inputValue(), /Original/);
        assert.equal(
          await editor.evaluate((el) => getComputedStyle(el).backgroundColor),
          "rgba(0, 0, 0, 0)",
        );
        await capture("values");
        await button("Expand editor").click();
        const dialog = page.getByRole("dialog", { name: "Helm editor" });
        await dialog.waitFor({ timeout: 2000 });
        await button("Back to settings").focus();
        await page.keyboard.press("Tab");
        assert(
          await dialog.evaluate((el) => el.contains(document.activeElement)),
        );
        await page.keyboard.press("Escape");
        assert.equal(await dialog.count(), 0);
        await page.waitForFunction(
          () =>
            document.activeElement?.getAttribute("aria-label") ===
            "Expand editor",
          undefined,
          { timeout: 1500 },
        );
        await editor.fill("playback:\n  quality: Invalid");
        assert.equal(await button("Review installation").count(), 0);
        await region
          .getByText(/Line 2/)
          .first()
          .waitFor();
        await page.keyboard.press("Escape");
        assert(await editor.isVisible());
        await capture("invalid");
        await editor.fill("playback:\n  quality: Low # personal");
        await button("Apply values").click();
        assert.equal(
          await region
            .getByRole("combobox", { name: "Playback quality", exact: true })
            .inputValue(),
          "Low",
        );
        await region
          .getByRole("combobox", { name: "Playback quality", exact: true })
          .selectOption("Original");
        const nsField = region.getByLabel("Namespace", { exact: true });
        await nsField.fill("second");
        await nsField.fill(ns);
        await button("Edit Helm values").click();
        assert.match(await editor.inputValue(), /Original # personal/);
        await button("Back to settings").click();
        await volume.locator("option").nth(1).waitFor({ state: "attached" });
      }
      if (library)
        await region
          .getByRole("combobox", { name: "Media volume" })
          .selectOption("library");
      assert.ok(await region.locator('option[value="lan"]').isDisabled());
      await volume.selectOption({ label: "settings · 5Gi" });
      await button("Back").click();
      await button("Configure " + title).click();
      await volume.locator("option").nth(1).waitFor({ state: "attached" });
      assert.equal(await volume.inputValue(), "old");
      await button("Review installation").click();
      await page
        .getByText(/Settings volume replaced/)
        .first()
        .waitFor();
      // The conflict appears before the refreshed claim list. Check the
      // cleared selection against the replacement UID, never the old list.
      await volume
        .locator('option[value="new"]')
        .waitFor({ state: "attached" });
      assert.equal(await volume.locator('option[value="old"]').count(), 0);
      assert.equal(await volume.inputValue(), "");
      await volume.selectOption({ label: "settings · 5Gi" });
      await button("Review installation").click();
      await button("Install " + title).waitFor();
      assert.equal(await region.locator("input").count(), 0);
      await region
        .getByText(/lab \/ pilot/)
        .first()
        .waitFor();
      await region.getByText("Original", { exact: true }).waitFor();
      if (id === "jellyfin") {
        await region.getByText("Manifest preview", { exact: true }).click();
        assert.match(
          await region.locator("pre").textContent(),
          /kind: Service/,
        );
      }
      await capture("review");
      await button("Install " + title).click();
      if (lost || wrongProfile) await button("Check same request").click({timeout:3000});
      if (denied) {
        await button("Review recovery").waitFor();
        await page.goto(
          base() + "/#/marketplace?namespace=" + ns + "&view=history",
        );
        await page.getByRole("button", { name: /my-app.*K3s/ }).click();
        await button("Review recovery").click();
        assert.equal(
          await region.getByLabel("Namespace", { exact: true }).inputValue(),
          ns,
        );
        await volume.selectOption({ label: "settings · 5Gi" });
        await button("Review installation").click();
        await button("Install " + title).click();
        await page
          .getByText("Service endpoints ready", { exact: true })
          .waitFor();
        assert.equal(confirms, 2);
        return;
      }
      await page
        .getByText("The image pull timed out.", { exact: true })
        .waitFor();
      assert.equal(
        await page.getByRole("link", { name: "Open " + title }).count(),
        0,
      );
      await capture("failed");
      await button("Recheck installation").click();
      if (id === "plex") {
        await page.getByText(/kubectl .*service\/owned-web :8096/).waitFor();
        assert.equal(
          await page.getByRole("link", { name: "Open Plex" }).count(),
          0,
        );
        await page
          .getByRole("link", { name: "Apps", exact: true })
          .last()
          .click();
        await page.getByRole("link", { name: /Installation failed for plex/ }).click();
        await page.getByText(/kubectl .*service\/owned-web :8096/).waitFor();
        assert.equal(confirms, 1);
        return;
      }
      await page
        .getByRole("link", { name: "Open " + title, exact: true })
        .waitFor();
      await capture("ready");
      if (id === "jellyfin") {
        await button("Plan update").click();
        await page
          .getByText("Settings format 2 requires migration.", { exact: true })
          .waitFor();
        const panel = page.getByRole("region", { name: "Update review" });
        const text = await panel.innerText();
        for (const term of [
          "Home lab",
          "3.7.0",
          "3.8.0",
          "/media",
          "read-only",
          "writable",
          "LoadBalancer",
          "8096",
          "Runtime API",
          "Verify the backup",
        ])
          assert.ok(text.includes(term), term);
        assert.ok(await button("Apply update").isDisabled());
        await capture("update");
        await button("Check again").click();
        await panel.getByRole("alert").waitFor();
        assert.equal(await panel.getByText(/Settings format 2/).count(), 0);
        await button("Check again").click();
        await page.getByText(/No newer package/).waitFor();
        assert.equal(await button("Apply update").count(), 0);
        await button("Check again").click();
        await panel.getByRole("alert").waitFor();
        assert.equal(await panel.getByText(/Settings format 2/).count(), 0);
        await page.keyboard.press("Escape");
        await button("Plan update").waitFor();
        assert.equal(updateReads, 4);
      }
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

export default function register() {
  guidedTests(test, fixture, () => base);
}
