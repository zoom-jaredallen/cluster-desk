import { base, newContext } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

function registerViewerRegressions({ base, newContext }) {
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
    const reads = [],
      state = { page, reads };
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
      if (path === "/api/v1/capabilities")
        return send({ modules: ["workloads", "custom-widget"], features: ["workloads"] });
      if (path === "/api/v1/modules/custom-widget") {
        const token = url.searchParams.get("cursor");
        reads.push(token);
        if (token && state.fail) {
          state.fail = false;
          return send({ message: "Temporary read failure" }, 503);
        }
        const row = token === "next+/=" ? "second" : "first";
        return send({
          module: "custom-widget",
          warnings: [],
          items: [
            {
              namespace: "lab",
              kind: "Widget",
              status: "Ready",
              name: row + "-row",
              uid: state.uid || row,
              fields: { Interval: "30m" },
              detail: "Interval 30m",
            },
          ],
          next: token ? undefined : "next+/=",
        });
      }
      if (path.endsWith("/events")) return route.fulfill({ status: 204 });
      if (path.startsWith("/api/")) return send({ items: [], nodes: [], vms: [], disks: [], warnings: [] });
      return route.continue();
    });
    await page.goto(base() + "/#/module/custom-widget?namespace=lab");
    await button(page, "first-row").waitFor();
    assert.equal(
      await page.evaluate(() => document.documentElement.classList.contains("vm-dark")),
      theme === "dark",
    );
    return state;
  }

  const missing = (p) => p.getByRole("heading", { name: "Resource unavailable" });
  for (const row of ["first", "second"])
    test("CD-BUG-0089 " + row + " batch identity survives reload", async (t) => {
      const { page: p, reads } = await open(t);
      if (row === "second") await button(p, "Next batch").click();
      await button(p, row + "-row").click();
      const article = p.getByRole("article");
      await article.waitFor();
      const link = p.url();
      assert.ok(link.includes("uid=" + row));
      await p.reload();
      const check = button(p, "Check next batch");
      await article.or(missing(p)).or(check).first().waitFor();
      if (await check.isVisible()) {
        assert.equal(row, "second");
        assert.equal(reads.at(-1), null);
        await check.click();
        await article.waitFor();
      }
      assert.equal(await missing(p).isVisible(), false);
      assert.ok(await article.isVisible());
      assert.equal(p.url(), link);
      assert.equal(reads.at(-1), row === "second" ? "next+/=" : null);
    });

  test("CD-BUG-0090 Retry replays a failed continuation while First batch resets", async (t) => {
    const s = await open(t),
      p = s.page;
    s.fail = true;
    await button(p, "Next batch").click();
    await button(p, "First batch").waitFor();
    await button(p, "Retry").waitFor();

    await button(p, "Retry").click();
    await button(p, "first-row").or(button(p, "second-row")).waitFor();
    const replay = s.reads.at(-1);
    assert.equal(replay, "next+/=");
    await button(p, "second-row").waitFor();
    await button(p, "First batch").click();
    await button(p, "first-row").waitFor();
    assert.equal(s.reads.at(-1), null);
  });

  test("CD-A11Y-0011 keyboard paging retains focus or announces the new batch", async (t) => {
    const { page: p } = await open(t);
    await button(p, "Next batch").press("Enter");
    await button(p, "second-row").waitFor();
    const focus = await p.evaluate(() => document.activeElement.tagName);
    const live = await p.locator("[aria-live],[role=status]").allTextContents();

    assert.ok(focus !== "BODY" || live.some((s) => /Batch 2|second-row/i.test(s)));
  });
  test("Viewer same name with a new UID does not resolve a stale link", async (t) => {
    const s = await open(t),
      p = s.page;
    await button(p, "first-row").click();
    await p.getByRole("article").waitFor();
    s.uid = "replacement";
    await p.reload();
    await missing(p).waitFor();
    assert.equal(await p.getByRole("article").count(), 0);
  });
}

export default function register() {
  registerViewerRegressions({ base: () => base, newContext });
}
