import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { fixture } from "../fixtures/inventory.mjs";
import { settleLayout } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("Apps groups and recent launches follow live identities across reload", async (t) => {
    const { page, calls } = await fixture(t);
    let uid = "first";
    await page.route("**/api/v1/launcher*", (r) =>
      r.fulfill({
        json: {
          partial: false,
          items: ["nginx", "pihole", "home-assistant"].map((chart, j) => ({
            chart,
            namespace: "lab",
            name: "desk-" + chart,
            status: "Ready",
            uid: j ? chart : uid,
            address: "https://" + chart + ".example.test/",
          })),
        },
      }),
    );
    await page
      .context()
      .route("https://*.example.test/**", (r) => r.fulfill({ body: "Ready" }));
    await page.goto(base + "/#/apps");
    const button = (name) => page.getByRole("button", { name, exact: true });
    const dialog = page.getByRole("dialog");
    await page.locator(".launch-item").first().waitFor();
    assert.equal(await button("New group").count(), 1);
    for (const name of ["Home", "Network"]) {
      await button("New group").click();
      await dialog.getByLabel("Group name").fill(name);
      await dialog.getByRole("checkbox", { name: /NGINX/ }).check();
      await button("Create group").click();
    }
    const tabs = page.getByRole("tablist", { name: "App views" });
    assert.equal(await tabs.getByRole("tab").count(), 3);
    await tabs.getByRole("tab", { name: "My groups" }).focus();
    for (const [key, name] of [
      ["End", "Pinned"],
      ["ArrowRight", "My groups"],
      ["ArrowLeft", "Pinned"],
      ["Home", "My groups"],
      ["ArrowRight", "All apps"],
    ]) {
      await page.keyboard.press(key);
      const selected = tabs.getByRole("tab", { selected: true, name });
      assert(await selected.evaluate((el) => el === document.activeElement));
      assert.equal(await page.getByRole("tabpanel", { name }).count(), 1);
    }
    assert.equal(await page.locator(".launch-item").count(), 3);
    const [tab] = await Promise.all([
      page.waitForEvent("popup"),
      page.getByRole("link", { name: /Open NGINX/ }).click(),
    ]);
    await tab.close();
    await page.reload();
    const recent = page.getByRole("region", { name: "Recently used" });
    await recent.getByText("NGINX").waitFor();
    assert.equal(
      await page.locator(".launch-item").filter({ hasText: "NGINX" }).count(),
      2,
    );
    await button("View all").click();
    await button("Clear recent apps").click();
    assert.equal(await recent.count(), 0);
    await button("Edit Home").click();
    await dialog.getByLabel("Group name").fill("Home lab");
    await button("Save changes").click();
    await button("Edit Home lab").click();
    await button("Delete group").click();
    await button("Confirm deletion").click();
    assert.equal(await page.locator(".launch-item").count(), 3);
    uid = "replacement";
    await page.reload();
    await page.getByText("Ungrouped", { exact: true }).waitFor();
    assert.equal(
      await page
        .locator(".launch-group")
        .filter({ hasText: "Network" })
        .locator(".launch-item")
        .count(),
      0,
    );
    assert.equal(await page.locator(".launch-item").count(), 3);
    assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
  });

  test("Apps and Discover contain every catalog icon in both themes", async (t) => {
    const { page } = await fixture(t);
    const root = process.env.CLUSTER_DESK_ARTWORK;
    const json = async (name) =>
      JSON.parse(await readFile(resolve(root, name), "utf8"));
    // The normal fixture is deliberately wide. Point at cluster-desk-apps/preview
    // to exercise every real offer with its pinned PNG, including pending entries.
    const offers = root
      ? await json("offers.json")
      : { sample: { description: "Sample app" } };
    const artwork = root ? await json("artwork.json") : {};
    const assets = new Map(),
      cards = [];
    for (const [id, offer] of Object.entries(offers)) {
      const meta = root
        ? (await json("packages/" + id + ".json")).template.metadata
        : { title: "Sample", website: "https://example.test/" };
      const png = root
        ? await readFile(resolve(root, "icons", id + ".png"))
        : Buffer.from(
            await page.evaluate(() => {
              const c = document.createElement("canvas");
              c.width = 120;
              c.height = 60;
              c.getContext("2d").fillRect(0, 0, 120, 60);
              return c.toDataURL().split(",")[1];
            }),
            "base64",
          );
      const iconDigest =
        "sha256:" + createHash("sha256").update(png).digest("hex");
      if (root) assert.equal(artwork[id].digest, iconDigest);
      assets.set(iconDigest, png);
      cards.push({
        id,
        title: meta.title,
        website: meta.website,
        description: offer.description,
        blocked: offer.blocked,
        iconDigest,
        version: "1.0.0",
        publisher: "cluster-desk",
        repository: "preview",
        categories: offer.tags ?? ["Media"],
        digest: "sha256:" + createHash("sha256").update(id).digest("hex"),
        architectures: ["amd64", "arm64"],
      });
    }
    const installs = cards
      .filter((c) => !c.blocked)
      .map(({ id, title, iconDigest }, i) => ({
        name: id,
        namespace: id,
        uid: "uid-" + i,
        id: (i + 1).toString(16).padStart(32, "0"),
        delivery: "k3s",
        state: "endpointsReady",
        package: { id },
        title,
        iconDigest,
      }));
    const route = (url, json) =>
      page.route("**/api/v1/" + url, (r) => r.fulfill({ json }));
    await route("session", {
      authenticated: true,
      writable: true,
      mode: "local",
      clusterName: "Kubelab",
      applicationCatalog: true,
      applicationAdmin: true,
      persistentState: true,
    });
    await route("marketplace/applications**", {
      items: cards,
      categories: [...new Set(cards.flatMap((c) => c.categories))],
      warnings: [],
    });
    await route("management/app-installs", { items: installs });
    await route("launcher*", {
      partial: false,
      items: installs.map((a) => ({
        ...a,
        chart: a.name,
        status: "Ready",
        address: "https://" + a.name + ".example.test/",
      })),
    });
    await page.route("**/api/v1/marketplace/icons/*", (r) =>
      r.fulfill({
        contentType: "image/png",
        body: assets.get(r.request().url().split("/").pop()),
      }),
    );
    const shots = process.env.DESK_APPS_SHOTS;
    async function verify(selector, expected) {
      const imgs = page.locator(selector + " .market-mark img");
      await imgs.first().waitFor();
      const bad = await imgs.evaluateAll(async (els) => {
        await Promise.all(
          els.map((e) => {
            e.loading = "eager";
            return e.decode();
          }),
        );
        return els
          .filter((e) => {
            const image = e.getBoundingClientRect(),
              frame = e.parentElement.getBoundingClientRect();
            return (
              !e.naturalWidth ||
              !e.naturalHeight ||
              Math.abs(frame.width - frame.height) > 1 ||
              image.width < 24 ||
              image.height < 24 ||
              image.left < frame.left + 1 ||
              image.top < frame.top + 1 ||
              image.right > frame.right - 1 ||
              image.bottom > frame.bottom - 1 ||
              getComputedStyle(e).objectFit !== "contain"
            );
          })
          .map((e) => e.src);
      });
      assert.deepEqual(bad, []);
      assert.equal(await imgs.count(), expected);
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
    await page
      .context()
      .route("https://*.example.test/**", (r) => r.fulfill({ body: "Ready" }));
    for (const view of ["marketplace", "apps"]) {
      await page.setViewportSize({ width: 1440, height: 1000 });
      await page.goto(base + "/#/" + view);
      const apps = view === "apps";
      if (apps) {
        await page.locator(".launch-item").first().waitFor();
        const launches = (await page.locator(".launch-item").all()).slice(0, 6);
        for (const link of launches) {
          const [tab] = await Promise.all([
            page.waitForEvent("popup"),
            link.click(),
          ]);
          await tab.close();
        }
        assert.deepEqual(
          await page.locator(".launch-strip strong").allTextContents(),
          (await page.locator(".launch-item strong").allTextContents())
            .slice(0, 6)
            .reverse(),
        );
        await page.getByRole("button", { name: "New group" }).click();
        const dialog = page.getByRole("dialog");
        await dialog.getByLabel("Group name").fill("Daily tools");
        for (const checkbox of (await dialog.getByRole("checkbox").all()).slice(
          0,
          6,
        ))
          await checkbox.check();
        if (shots) await page.screenshot({ path: shots + "/group-editor.png" });
        await dialog.getByRole("button", { name: "Create group" }).click();
        await verify(".launch-strip", launches.length);
      }
      for (const theme of ["light", "dark"]) {
        await page.emulateMedia({ colorScheme: theme });
        await page.waitForFunction(
          (t) => document.documentElement.style.colorScheme === t,
          theme,
        );
        for (const width of [1440, 320]) {
          await page.setViewportSize({ width, height: 1000 });
          await page.evaluate(() => document.fonts.ready);
          await verify(
            apps ? ".launch-grid" : ".market-shelf",
            apps ? installs.length : cards.length,
          );
          if (shots)
            await page.screenshot({
              path: shots + "/catalog-" + view + "-" + theme + width + ".png",
              fullPage: true,
            });
        }
      }
      if (apps) {
        await page.getByRole("button", { name: "List view" }).click();
        await verify(".launch-list", installs.length);
      }
    }
  });

  test("Apps counts every installation, guides private access and keeps blocked tiles out of recents", async (t) => {
    const { page } = await fixture(t);
    const ops = ["Jellyfin", "Valkey", "Renovate", "Memos"].map((title, i) => ({
      id: String(i + 1).repeat(32),
      namespace: "lab",
      name: title.toLowerCase(),
      uid: "owner-" + i,
      title,
      package: { id: title.toLowerCase(), digest: "pinned" },
      profile: "private",
      planDigest: "approved",
      accessKind: ["web", "client"][i],
      state: ["endpointsReady", "endpointsReady", "suspended", "failed"][i],
    }));
    const artwork = process.env.CLUSTER_DESK_ARTWORK;
    if (artwork) {
      for (const op of ops) {
        const body = await readFile(resolve(artwork, "icons", op.name + ".png"));
        op.iconDigest = "sha256:" + createHash("sha256").update(body).digest("hex");
        await page.route("**/api/v1/marketplace/icons/" + op.iconDigest, (r) =>
          r.fulfill({ contentType: "image/png", body }),
        );
      }
    }
    let policy = "restrictedSources";
    let policySources = [];
    const changes = [];
    await page.route("**/management/app-installs/operations/*/network-policy", (r) => {
      const body = r.request().postDataJSON();
      changes.push(body);
      if (body.source === "traefik")
        return r.fulfill({ status: 403, json: { message: "Kubernetes denied the rule." } });
      if (body.token)
        policySources = body.action === "create" ? ["192.0.2.25/32"] : [];
      return r.fulfill({ json: {
        token: "reviewed", expires: 1234, applied: !!body.token,
        name: "cd-access-test", source: "192.0.2.25/32", yaml: "kind: NetworkPolicy",
      } });
    });
    let mismatch = false,
      reads = 0;
    const writes = [];
    page.on("request", (r) => {
      if (r.method() !== "GET" && r.url().includes("/api/")) writes.push(r.url());
    });
    const root = "**/api/v1/namespaces/lab/";
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          authenticated: true,
          mode: "local",
          writable: true,
          persistentState: true,
          clusterName: "Home lab",
        },
      }),
    );
    await page.route("**/api/v1/launcher*", (r) =>
      r.fulfill({ json: { items: [], partial: false } }),
    );
    await page.route(root + "management/app-installs", (r) =>
      r.fulfill({ json: { items: ops } }),
    );
    await page.route(root + "management/app-installs/operations/*", (r) => {
      reads++;
      const url = new URL(r.request().url());
      const op = ops.find((o) => url.pathname.endsWith(o.id));
      return r.fulfill({
        json: {
          ...op,
          ...(mismatch ? { uid: "changed" } : {}),
          ...(op.name === "jellyfin"
            ? {
                privateService: "media-web",
                privatePort: 80,
                webBackend: {
                  serviceUID: "svc",
                  kind: "Deployment",
                  name: "media",
                  uid: "d",
                  version: "17",
                  targetPort: 8096,
                  ...(url.searchParams.get("checkNetworkPolicy") === "true"
                    ? {
                        networkPolicy: policy,
                        policySources,
                        policyExample: ["restrictedSources", "noMatchingRule"].includes(policy)
                          ? "private-lab"
                          : undefined,
                      }
                    : {}),
                },
              }
            : { nextCheck: "Connect to valkey on TCP port 6379." }),
        },
      });
    });
    await page.route(root + "ingress-options", (r) =>
      r.fulfill({
        json: {
          classes: [{ name: "test", default: true }],
          services: [{ name: "media-web", ports: [{ port: 80 }] }],
          warnings: [],
          certificateEnabled: true,
        },
      }),
    );
    let genericReads = 0;
    await page.route(root + "load-balancer-targets", (r) => {
      genericReads++;
      return r.fulfill({ json: { items: [], warnings: [] } });
    });
    const reviews = [];
    for (const path of ["ingresses", "load-balancers"]) {
      await page.route(root + path, (r) => {
        const body = r.request().postDataJSON();
        reviews.push(body);
        if (body.type === "LoadBalancer")
          return r.fulfill({
            json: {
              token: "review-only",
              expires: Math.floor(Date.now() / 1000) + 300,
              warnings: ["Creates a separate Service."],
              manifest: "kind: Service",
            },
          });
        return r.fulfill({
          status: 409,
          json: { message: "The backend changed. Review again." },
        });
      });
    }
    await page.goto(base + "/#/apps?namespace=lab");
    const button = (name) => page.getByRole("button", { name, exact: true });
    const search = page.getByRole("searchbox", { name: "Search installed apps" });
    await page.getByText("Jellyfin", { exact: true }).waitFor();
    assert.equal(await page.locator(".launch-item").count(), 4);
    assert.equal(reads, 0);
    await button("Set up access for Jellyfin · lab").waitFor();
    await button("Connection details for Valkey · lab").waitFor();
    for (const [name, action] of [
      ["Renovate", "Schedule suspended"],
      ["Memos", "Installation failed"],
    ]) {
      const row = page.locator(".launch-item").filter({ hasText: name });
      assert.match(await row.innerText(), new RegExp(action, "i"));
      assert.match(await row.getAttribute("href"), /view=history.*operation=/);
    }
    if (process.env.DESK_APPS_SHOTS) {
      for (const colorScheme of ["light", "dark"]) {
        await page.emulateMedia({ colorScheme });
        await settleLayout(page);
        await page.screenshot({
          animations: "disabled",
          path: resolve(
            process.env.DESK_APPS_SHOTS,
            "tiles-" + colorScheme + ".png",
          ),
        });
      }
    }
    await search.fill("jellyfin");
    await page.getByRole("heading", { name: "Results 1" }).waitFor();
    await search.press("Enter");
    const dialog = page.getByRole("dialog");
    await button("Port forwarding").waitFor();
    assert.equal(reads, 1);
    const policyWarning = async () => {
      const notice = dialog.getByRole("status").filter({ hasText: "private-lab" });
      assert.equal(await notice.count(), 1);
      assert.match(await notice.innerText(), /TCP 8096/);
    };
    await policyWarning();
    await button("Configure NetworkPolicy").waitFor();
    if (process.env.DESK_APPS_SHOTS) {
      for (const width of [1280, 390]) {
        await page.setViewportSize({ width, height: 850 });
        await settleLayout(page);
        await page.screenshot({
          animations: "disabled",
          path: resolve(process.env.DESK_APPS_SHOTS, "access-" + width + ".png"),
        });
      }
      await page.setViewportSize({ width: 1280, height: 850 });
    }
    await button("Port forwarding").click();
    await dialog.getByText(/service\/media-web :80/).waitFor();
    assert.deepEqual(writes, []);
    await button("Ingress").click();
    await dialog.getByText("media-web:80").waitFor();
    await policyWarning();
    await dialog.getByLabel("Hostname", { exact: true }).fill("media.example.test");
    await dialog.getByRole("combobox", { name: "TLS", exact: true }).selectOption("http");
    await button("Review creation").click();
    await dialog.getByText("The backend changed. Review again.").waitFor();
    assert.equal(reviews[0].serviceUID, "svc");
    assert.equal(reviews[0].service, "media-web");
    assert.equal(reviews[0].port, 80);
    await button("Cancel").click();
    await button("NodePort").click();
    await dialog
      .getByText(/Deployment.*media/)
      .first()
      .waitFor();
    assert.equal(await dialog.getByLabel("Exposure").inputValue(), "NodePort");
    assert.ok(await dialog.getByLabel("Service port").isDisabled());
    await policyWarning();
    await button("Review publication").click();
    await dialog.getByText("The backend changed. Review again.").waitFor();
    assert.equal(reviews.at(-1).target.uid, "d");
    assert.equal(reviews.at(-1).target.version, "17");
    assert.equal(reviews.at(-1).applicationId, ops[0].id);
    assert.equal(reviews.at(-1).serviceUID, "svc");
    assert.equal(reviews.at(-1).type, "NodePort");
    assert.equal(reviews.at(-1).ports[0].target, "8096");
    assert.equal(await dialog.getByLabel("Target port").inputValue(), "8096");
    await button("Cancel").click();
    await button("LoadBalancer").click();
    assert.equal(
      await dialog.getByLabel("Exposure").inputValue(),
      "LoadBalancer",
    );
    const listener = dialog.getByLabel("Service port");
    assert.equal(await listener.inputValue(), "80");
    assert.ok(await listener.isEditable());
    assert.ok(await dialog.getByLabel("Target port").isDisabled());
    assert.ok(await dialog.getByLabel("Protocol").isDisabled());
    await listener.fill("18080");
    await button("Review publication").click();
    await dialog.getByLabel("Confirm Service name").waitFor();
    await policyWarning();
    assert.equal(reviews.at(-1).ports[0].port, 18080);
    assert.equal(await dialog.getByText(/Some cluster data is unavailable/).count(), 0);
    await dialog.getByText(/May expose this app outside the cluster/).click();
    await dialog.getByText("Creates a separate Service.").waitFor();
    assert.ok(await button("Apply publication").isDisabled());
    await button("Back").click();
    assert.equal(reviews.at(-1).target.uid, "d");
    assert.equal(reviews.at(-1).target.version, "17");
    assert.equal(reviews.at(-1).applicationId, ops[0].id);
    assert.equal(reviews.at(-1).serviceUID, "svc");
    assert.equal(reviews.at(-1).type, "LoadBalancer");
    assert.equal(reviews.at(-1).ports[0].target, "8096");
    await button("Cancel").click();
    await button("Configure NetworkPolicy").click();
    assert.ok(await button("Review rule").isDisabled());
    await dialog.getByLabel("Allow traffic from").selectOption("traefik");
    await button("Review rule").click();
    await dialog.getByText("Kubernetes denied the rule.").waitFor();
    await dialog.getByLabel("Allow traffic from").selectOption("ip");
    await dialog.getByLabel("IP address").fill("192.0.2.25");
    await button("Review rule").click();
    await button("NetworkPolicy YAML").click();
    await dialog.getByText("Read-only").first().waitFor();
    const preview = dialog.locator(".helm-surface pre");
    await preview.waitFor();
    assert.ok(await preview.evaluate((pre) => {
      const rect = pre.getBoundingClientRect();
      const panel = pre.parentElement.getBoundingClientRect();
      return rect.width > 150 && rect.top >= panel.top && rect.bottom <= panel.bottom + 1;
    }));
    assert.equal(changes.length, 2);
    assert.deepEqual(changes[1], { action: "create", source: "192.0.2.25", serviceUID: "svc", uid: "d", version: "17" });
    await button("Apply rule").click();
    await dialog.getByText(/Rule added/).waitFor();
    assert.equal(changes[2].confirmName, "cd-access-test");
    assert.equal(changes[2].token, "reviewed");
    await button("Configure NetworkPolicy").click();
    await button("Review removal of 192.0.2.25/32").click();
    await button("Back").click();
    assert.equal(changes.length, 4);
    await button("Review removal of 192.0.2.25/32").click();
    await button("Remove rule").click();
    await dialog.getByText(/Rule removed/).waitFor();
    assert.equal(changes.at(-1).action, "delete");
    assert.equal(changes.at(-1).token, "reviewed");
    for (policy of ["noMatchingRule", "unknown", "unrestricted", undefined]) {
      await button("Close").click();
      await button("Set up access for Jellyfin · lab").click();
      await button("LoadBalancer").waitFor();
      const text = await dialog.innerText();
      assert.equal(await button("Configure NetworkPolicy").count(), policy === "noMatchingRule" ? 1 : 0);
      if (policy === "noMatchingRule") assert.match(text, /No ingress rule allows TCP 8096/);
      else if (policy === "unknown") assert.match(text, /Couldn’t verify NetworkPolicies/);
      else assert.doesNotMatch(text, /NetworkPolicy|NetworkPolicies/);
      assert.ok(await button("Port forwarding").isEnabled());
    }
    await button("Use existing URL").click();
    await dialog
      .getByLabel("Existing web address")
      .fill("https://jellyfin.example.test/");
    await button("Review link").click();
    await button("Confirm link").click();
    await page.getByRole("link", { name: /Open Jellyfin/ }).waitFor();
    policy = "restrictedSources";
    await button("Options for Jellyfin · lab").click();
    await button("Manage access").click();
    await button("Configure NetworkPolicy").waitFor();
    await button("Close").click();
    await page.getByRole("link", { name: /Open Jellyfin/ }).waitFor();
    await search.fill("valkey");
    await search.press("Enter");
    await dialog.getByText(/TCP port 6379/).waitFor();
    assert.equal(await button("Ingress").count(), 0);
    assert.equal(await button("Use existing URL").count(), 0);
    await button("Close").click();
    mismatch = true;
    await search.press("Enter");
    await dialog.getByRole("alert").waitFor();
    assert.equal(await dialog.getByText(/6379/).count(), 0);
    await button("Close").click();
    await search.fill("");
    assert.equal(await page.locator(".launch-recent").count(), 0);
    assert.equal(genericReads, 0);
    assert.equal(writes.length, 3 + changes.length);
    assert.ok(reviews.every((review) => !review.token && !review.confirmName));
  });
}
