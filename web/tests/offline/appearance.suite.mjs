import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import { pages } from "../../src/model.ts";
const presets = immutable(JSON.parse(
  readFileSync(
    new URL("../../../internal/app/appearance-presets.json", import.meta.url),
  ),
));
const custom = immutable({
  ...presets[2],
  id: "custom-b94cbf0d-a558-4d46-b955-79e8f232d946",
  name: "Night watch",
  light: { ...presets[2].light, button: "#532567" },
  dark: { ...presets[2].dark, button: "#D9B1FF" },
});
const policy = immutable({
  revision: "1",
  name: "Atlas Lab",
  defaultId: "classic",
  approved: [...presets, custom].map((t) => t.id),
  themes: [custom],
});
const role = (page, kind, name) => page.getByRole(kind, { name, exact: true });
async function capture(page, name) {
  if (process.env.DESK_SCREENSHOTS)
    await page.screenshot({
      path: process.env.DESK_SCREENSHOTS + "/" + name + ".png",
    });
}
function registerAppearanceTests(fixture, getBase) {
  test("paired themes cover every registered page, Marketplace tab and module viewer", async (t) => {
    const { page } = await fixture(t);
    page.setDefaultTimeout(45000);
    const errors = [];
    page.on("console", (msg) => {
      if (
        msg.type() === "error" &&
        !msg.text().includes("Failed to load resource")
      )
        errors.push(msg.text());
    });
    // Use fresh local package bytes through the installed-workspace path.
    // The host still enforces subresource integrity on each script and sheet.
    const directory = new URL("../../dist/workspaces/", import.meta.url);
    const assets = new Map();
    const packages = readdirSync(directory, { withFileTypes: true })
      .filter((d) => d.isDirectory())
      .map(({ name: id }) => {
        const manifest = JSON.parse(
          readFileSync(new URL(id + "/manifest.json", directory)),
        );
        function asset(ext) {
          const entry = manifest[ext];
          if (!entry) return;
          const hash = Buffer.from(
            entry.integrity.slice("sha384-".length),
            "base64",
          ).toString("hex");
          assets.set("/workspace-assets/" + id + "/" + hash + "." + ext, {
            contentType: ext === "js" ? "text/javascript" : "text/css",
            body: readFileSync(
              new URL("../../dist" + entry.path, import.meta.url),
            ),
          });
          return hash;
        }
        return {
          id,
          name: manifest.name,
          component: manifest.component,
          state: "installed",
          script: asset("js"),
          style: asset("css"),
        };
      });
    await page.route("**/workspace-assets/**", (route) => {
      const asset = assets.get(new URL(route.request().url()).pathname);
      return asset ? route.fulfill(asset) : route.abort();
    });
    let reads = 0;
    await page.route("**/api/v1/**", (route) => {
      const resource = new URL(route.request().url()).pathname.slice(
        "/api/v1/".length,
      );
      const send = (json) => route.fulfill({ json });
      if (resource === "session")
        return send({
          mode: "managed",
          username: "lab",
          role: "administrator",
          authenticated: true,
          writable: true,
          uploadConfigured: true,
          allNamespaceAdmin: true,
          preferences: true,
          applicationAdmin: false,
          appearanceRevision: "1",
          dnsReader: true,
          persistentState: true,
        });
      if (resource === "desk/workspaces") return send({ items: packages });
      if (resource === "desk/profile")
        return send({ revision: "0", columns: [], views: [], favourites: [] });
      if (resource === "desk/appearance") {
        reads++;
        return send(policy);
      }
      if (
        /^(inventory|capabilities|events|catalog|extensions|ssh-keys)$/.test(
          resource,
        ) ||
        resource.startsWith("modules/") ||
        resource.includes("/permissions/")
      )
        return route.fallback();
      if (resource === "managed-namespaces")
        return send({
          items: [
            {
              name: "lab",
              uid: "ns-1",
              resourceVersion: "1",
              status: "Active",
              actions: [],
              detail: "",
            },
          ],
          canCreate: true,
        });
      // Exercise a restricted lab's missing provider and read-denial states.
      return route.fulfill({
        status: 403,
        json: { message: "Provider access denied in this fixture." },
      });
    });
    await page.goto(getBase() + "/#/settings");
    const choices = page.getByRole("group", { name: "Theme", exact: true });
    await choices.waitFor();
    assert.equal(await choices.getByRole("radio").count(), 13);
    assert.equal(await role(page, "link", "Appearance").count(), 0);
    await role(page, "radio", "Neon Circuit").check();
    await role(page, "radio", "Dark").check();
    await page.locator("html.vm-dark[data-theme=neon-circuit]").waitFor();
    await capture(page, "neon-preferences");
    const keys = await page.evaluate(() =>
      Object.keys(localStorage).filter(
        (k) => k.endsWith(".themeId") || k.endsWith(".theme"),
      ),
    );
    assert.equal(keys.length, 2);
    const routes = [
      ...new Set([
        "namespaces",
        "workloads",
        "module/custom-widget",
        "marketplace",
        ...Object.keys(pages),
      ]),
      "vms?namespace=lab&vm=pi-vm&uid=vm-running",
      "disks?upload-test",
      ...[
        "infrastructure",
        "applications",
        "directory",
        "sources",
        "updates",
        "repositories",
        "history",
      ].map((v) => "marketplace?view=" + v),
    ];
    for (const route of routes) {
      await page.evaluate((hash) => (location.hash = "#/" + hash), route);
      const id = route.split("?")[0];
      const main = page.locator('main[data-page="' + id + '"]');
      await main.waitFor();
      await page
        .waitForFunction(() => {
          const text = document.querySelector("main")?.innerText.trim();
          return (
            text &&
            !/Opening settings…|Loading (workspace|DNS|cluster operations|storage|inventory|applications|viewer directory|workspace versions|application catalog)…/.test(
              text,
            )
          );
        })
        .catch(async (error) => {
          throw Error(route + " " + (await main.innerText()).slice(0, 360), {
            cause: error,
          });
        });
      await page.waitForLoadState("domcontentloaded");
      let target = main;
      if (route.includes("vm=pi-vm")) target = page.locator(".vm-detail");
      if (route === "disks?upload-test") {
        await role(page, "button", "Upload image").click();
        target = page.getByRole("dialog");
      }
      await target.waitFor();
      const count = await target.evaluate(
        async (main, { keys, options }) => {
          const root = document.documentElement;
          const key = (name) => keys.find((k) => k.endsWith("." + name));
          let checked = 0;
          for (const item of options)
            for (const mode of ["light", "dark"]) {
              localStorage.setItem(key("themeId"), item.id);
              localStorage.setItem(key("theme"), mode);
              window.dispatchEvent(
                new StorageEvent("storage", { key: key("themeId") }),
              );
              await new Promise((resolve) => requestAnimationFrame(resolve));
              const style = getComputedStyle(main);
              if (
                !main.isConnected ||
                root.dataset.theme !== item.id ||
                style.colorScheme !== mode ||
                style.getPropertyValue("--panel").trim() !== item[mode].panel ||
                style.getPropertyValue("--primary-bg").trim() !==
                  item[mode].button ||
                style.getPropertyValue("--nav").trim() !== item[mode].nav ||
                document.querySelector(".brand .desk-name")?.textContent !==
                  "Atlas Lab"
              )
                throw Error(location.hash + " failed " + item.id + " " + mode);
              checked++;
            }
          return checked;
        },
        { keys, options: [...presets, custom] },
      );
      assert.equal(count, 24);
      if (route === "disks?upload-test") await page.keyboard.press("Escape");
      if (process.env.DESK_SCREENSHOTS)
        console.log(
          "Checked",
          route,
          (await main.innerText()).replace(/\s+/g, " ").slice(0, 105),
        );
      if (["marketplace", "vms", "module/custom-widget"].includes(route))
        await capture(page, "appearance-" + id.split("/")[0]);
    }
    for (const { name, component } of packages)
      assert.equal(
        await page.evaluate(
          ([n, c]) => typeof window[n]?.[c],
          [name, component],
        ),
        "function",
        name,
      );
    assert.equal(reads, 1);
    assert.deepEqual(errors, []);
    t.diagnostic(
      routes.length +
        " surfaces × 24 variants = " +
        routes.length * 24 +
        " mounted palette checks",
    );
  });
  test("serial console follows palette-only changes without reconnecting", async (t) => {
    const { page } = await fixture(t);
    page.setDefaultTimeout(45000);
    let tickets = 0;
    let choice = "forest";
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "local",
          authenticated: true,
          preferences: true,
          appearanceRevision: "1",
        },
      }),
    );
    await page.route("**/api/v1/desk/appearance", (r) =>
      r.fulfill({ json: policy }),
    );
    await page.route("**/api/v1/desk/profile", (r) =>
      r.fulfill({ json: { themeId: choice, theme: "dark" } }),
    );
    await page.route("**/tickets", (r) => {
      tickets++;
      return r.fulfill({
        status: 201,
        json: {
          ticket: "fixture",
          uid: "vm",
          instanceUID: "boot1",
          node: "pi5",
          architecture: "arm64",
        },
      });
    });
    await page.routeWebSocket(/\/stream\?ticket=/, (socket) =>
      socket.send("Connected"),
    );
    await page.goto(
      getBase() + "/console.html?namespace=lab&vm=pi-vm&mode=serial",
    );
    await page.locator("html.vm-dark[data-theme=forest] .xterm").waitFor();
    assert.match(await page.title(), /Atlas Lab$/);
    const status = await page
      .locator("#status[data-state=live]")
      .elementHandle();
    choice = "neon-circuit";
    await page.evaluate(() =>
      window.dispatchEvent(
        new StorageEvent("storage", { key: "clusterdesk-profile" }),
      ),
    );
    await page
      .locator("html.vm-dark[data-theme=neon-circuit] .xterm")
      .waitFor();
    assert.equal(await status.getAttribute("data-state"), "live");
    assert.equal(tickets, 1);
    await capture(page, "serial-console");
  });
  test("proxy viewer uses only approved palettes even with disabled browser storage", async (t) => {
    const { page } = await fixture(t);
    page.setDefaultTimeout(45000);
    await page.addInitScript(() =>
      Object.defineProperty(window, "localStorage", {
        get() {
          throw Error("blocked");
        },
      }),
    );
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "proxy-viewer",
          role: "viewer",
          authenticated: true,
          appearanceRevision: "1",
        },
      }),
    );
    await page.route("**/api/v1/desk/appearance", (r) =>
      r.fulfill({ json: { ...policy, approved: ["classic", "neon-circuit"] } }),
    );
    await page.goto(getBase() + "/#/nodes");
    const picker = role(page, "combobox", "Approved themes");
    await picker.selectOption("neon-circuit");
    await page.locator("html[data-theme=neon-circuit]").waitFor();
    assert.equal(await picker.locator("option").count(), 3);
    await page.setViewportSize({ width: 320, height: 820 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await capture(page, "proxy-phone");
  });
  test("withdrawal falls back, and a viewer cannot reach appearance administration", async (t) => {
    const { page } = await fixture(t);
    page.setDefaultTimeout(45000);
    let adminReads = 0;
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "local",
          authenticated: true,
          preferences: true,
          appearanceRevision: "1",
          applicationAdmin: false,
        },
      }),
    );
    await page.route("**/api/v1/desk/appearance/admin", (r) => {
      adminReads++;
      return r.abort();
    });
    await page.route("**/api/v1/desk/appearance", (r) =>
      r.fulfill({
        json: {
          ...policy,
          defaultId: "iris",
          approved: ["iris", "classic"],
          themes: [],
        },
      }),
    );
    await page.route("**/api/v1/desk/profile", (r) =>
      r.fulfill({
        json: {
          revision: "0",
          theme: "dark",
          themeId: "default",
          themeRetired: true,
          views: [],
          favourites: [],
          columns: [],
        },
      }),
    );
    await page.goto(getBase() + "/#/settings?section=appearance");
    await page.locator("html.vm-dark[data-theme=iris]").waitFor();
    await page.getByText(/previous theme is unavailable/).waitFor();
    await role(page, "radio", "Classic").waitFor();
    assert.equal(await role(page, "radio", "Neon Circuit").count(), 0);
    assert.equal(await role(page, "link", "Appearance").count(), 0);
    assert.equal(adminReads, 0);
  });
}

export default function register() {
  registerAppearanceTests(fixture, () => base);
}
