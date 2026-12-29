import assert from "node:assert/strict";
import { test } from "node:test";

const button = (scope, name) => scope.getByRole("button", { name, exact: true });
const workload = name => "#/workloads?namespace=lab&q=" + name;

export function navigationRecoveryTests(deskBrowser, base) {
  async function browser(t) {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await page.emulateMedia({ colorScheme: "dark" });
    return page;
  }

  async function workloads(t) {
    const page = await browser(t);
    await page.route("**/api/v1/modules/workloads*", r => r.fulfill({ json: {
      module: "workloads", warnings: [], items: ["alpha-worker", "beta-worker"].map(name => ({
        namespace: "lab", name, uid: name, kind: "Pod", status: "Running", fields: {}, detail: "1/1 Ready",
      })),
    } }));
    await page.goto(base() + "/" + workload("alpha-worker"));
    await button(page, "alpha-worker").waitFor();
    return page;
  }

  test("CD-BUG-0034 a mounted table follows bookmarks and history without saving preferences", async t => {
    const page = await workloads(t);
    const writes = [];
    page.on("request", req => {
      if (req.method() === "PUT" && req.url().endsWith("/desk/profile")) writes.push(req.url());
    });
    const search = page.getByLabel("Search resources", { exact: true });
    async function check(term) {
      await page.waitForURL(url => url.hash === workload(term));
      await button(page, term).waitFor({ timeout: 3000 });
      assert.equal(await search.inputValue(), term);
    }
    await page.evaluate(hash => {
      const a = document.createElement("a");
      a.href = hash;
      a.textContent = "Open beta bookmark";
      document.body.prepend(a);
    }, workload("beta-worker"));
    await page.getByText("Open beta bookmark").press("Enter");
    await check("beta-worker");
    await page.goBack();
    await check("alpha-worker");
    await page.goForward();
    await check("beta-worker");
    assert.deepEqual(writes, []);
  });
}
