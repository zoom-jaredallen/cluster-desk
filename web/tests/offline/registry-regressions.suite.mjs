import { base, newContext } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

function registerRegistryRegressions({ base, newContext }) {
  const width = 1440,
    theme = "light";
  const button = (p, name) => p.getByRole("button", { name, exact: true });

  async function open(t) {
    const context = await newContext(t, {
      viewport: { width, height: 900 },
      colorScheme: theme,
      serviceWorkers: "block",
    });
    const page = await context.newPage(),
      errors = [];
    page.setDefaultTimeout(10000);
    const state = {
      page,
      packages: ["QA Notes", "Task Tracker"].map((title, i) => ({
        id: i ? "tasks" : "qa-notes",
        kind: "application",
        title,
        architectures: ["arm64"],
        repository: "examples",
        source: "Snapshot",
        signer: "d".repeat(64),
        publisher: "Lab",
        version: "1.0.0",
        revision: 2,
        minHost: "1.5.0",
        digest: "sha256:" + (i ? "c" : "b").repeat(64),
        permissions: ["create:deployments"],
        dependencies: [],
        artifact: "oci://example.invalid/charts/app",
        memoryMiB: 128,
        cpuM: 100,
      })),
    };
    t.after(async () => {
      assert.deepEqual(errors, []);
    });
    page.on("pageerror", (e) => errors.push(e.message));
    await context.route("**/*", (route) => {
      const req = route.request(),
        url = new URL(req.url()),
        path = url.pathname;
      if (url.origin !== base()) {
        errors.push(url.origin);
        return route.abort();
      }
      const send = (json, status = 200) => route.fulfill({ json, status });
      if (req.method() !== "GET") {
        errors.push(path);
        return route.abort();
      }
      if (path === "/api/v1/session")
        return send({ authenticated: true, mode: "local", writable: true, clusterName: "QA console" });
      if (path === "/api/v1/extensions")
        return send({
          revision: "a".repeat(64),
          canReview: true,
          signer: "f".repeat(64),
          items: [],
          packages: state.packages,
        });
      if (path === "/api/v1/catalog") return send({ entries: [] });
      if (path.endsWith("/events")) return route.fulfill({ status: 204 });
      if (path.startsWith("/api/")) return send({ items: [], nodes: [], vms: [], disks: [], warnings: [] });
      return route.continue();
    });
    await page.goto(base() + "/#/marketplace?view=repositories");
    await button(page, "QA Notes").waitFor();
    assert.equal(
      await page.evaluate(() => document.documentElement.classList.contains("vm-dark")),
      theme === "dark",
    );
    await button(page, "QA Notes").click();
    await panel(page).waitFor();
    return state;
  }

  const panel = (p) => p.getByRole("region", { name: "Package details" });
  for (const mode of ["normal", "filtered", "reload"])
    test("CD-A11Y-0012 close details restores focus " + mode, async (t) => {
      const { page: p } = await open(t);
      if (mode === "filtered") {
        await p.getByLabel("Search registry packages").fill("Task Tracker");
        await button(p, "QA Notes").waitFor({ state: "hidden" });
      }
      if (mode === "reload") {
        await p.reload();
        await panel(p).waitFor();
      }
      if (await panel(p).isVisible()) await button(p, "Close details").press("Enter");
      await panel(p).waitFor({ state: "hidden" });
      const focus = await p.evaluate(() => [
        document.activeElement.tagName,
        document.activeElement.getAttribute("aria-label"),
        document.activeElement.innerText?.slice(0, 20),
        location.hash,
      ]);
      assert.notEqual(focus[0], "BODY");
      if (mode === "normal") assert.equal(focus[2], "QA Notes");
    });

  test("CD-BUG-0091 old package links identify removed revisions after refresh", async (t) => {
    const s = await open(t),
      p = s.page;
    s.packages[0].digest = "sha256:" + "e".repeat(64);
    s.packages[0].version = "2.0.0";
    await p.reload();
    await button(p, "QA Notes").waitFor();
    assert.equal(await panel(p).count(), 0);

    assert.ok(p.url().includes("package=qa-notes"));
    await p.getByText(/requested package revision is unavailable/i).waitFor();
    await button(p, "QA Notes").click();
    await panel(p).waitFor();
    assert.match(await panel(p).innerText(), /2\.0\.0/);
    assert.equal(await p.getByText(/requested package revision is unavailable/i).count(), 0);
  });
}

export default function register() {
  registerRegistryRegressions({ base: () => base, newContext });
}
