import { immutable } from "../fixtures/immutable.mjs";
import { base, newContext } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

function activityTests(newContext, base) {
  const activity = "/api/v1/activity";
  const activityPage = "/#/activity?namespace=lab";
  const account = immutable({
    mode: "local", authenticated: true, writable: true, actor: "qa", clusterName: "QA synthetic only",
  });
  const stamp = "2026-12-28T06:10:00.123456000Z";
  const resource = (i) => "qa-record-" + String(i).padStart(3, "0");
  const button = (page, name) => page.getByRole("button", { name, exact: true });
  const seen = (page, text) => page.getByText(text, { exact: true });
  const filter = (page) => page.getByRole("textbox", { name: "Search activity", exact: true });
  const rows = (page) => page.locator(".activity-list > li");
  const field = "/api/v1/namespaces/{ns}/workloads/deployments";
  const item = (i, overrides = {}) => ({
    time: stamp, actor: "qa", resource: resource(i), action: "POST " + field,
    namespace: "lab", requestId: "qa-request-" + i, status: i === 101 ? 403 : 200,
    ...overrides,
  });
  const records = immutable(Array.from({ length: 102 }, (_, i) => item(i)));
  const cursor = "qa-next-page";
  const first = immutable({ items: records.slice(0, 100), next: cursor });
  async function fixture(t, reply) {
    const context = await newContext(t, { viewport: { width: 1440, height: 900 }, serviceWorkers: "block" });
    const calls = [];
    const errors = [];
    t.after(async () => {
      assert.deepEqual(errors, []);
    });
    await context.route("**/*", (route) => {
      const req = route.request(), url = new URL(req.url());
      if (url.origin !== base() || req.method() !== "GET") {
        errors.push("Unexpected request " + req.method() + " " + url.origin);
        return route.abort();
      }
      const send = (json, status = 200) => route.fulfill({ status, json });
      if (url.pathname === "/api/v1/session") return send(account);
      if (url.pathname === "/api/v1/capabilities") return send({ modules: ["workloads"] });
      if (url.pathname !== activity) return route.continue();
      const query = Object.fromEntries(url.searchParams);
      assert.equal(query.namespace, "lab");
      calls.push(query);
      return reply({ route, query, calls, send });
    });
    const page = await context.newPage();
    page.on("pageerror", (error) => errors.push(error.message));
    page.setDefaultTimeout(3500);
    await page.goto(base() + activityPage);
    await rows(page).first().waitFor();
    return { page, calls };
  }

  test("CD-BUG-0051 time ascending preserves the ordering of distinct recorded submillisecond events", async (t) => {
    const stamps = ["2026-12-28T06:10:00.123789000Z", stamp, "2026-12-28T06:10:00.121200000Z"];
    const { page, calls } = await fixture(t, ({ send }) =>
      send({ items: stamps.map((time, i) => item(i, { time })) }));
    const times = () => rows(page).locator("time").evaluateAll((els) => els.map((el) => el.dateTime));
    assert.deepEqual(await times(), stamps);
    await page.getByRole("combobox", { name: "Order activity", exact: true }).selectOption("time:asc");
    const actual = await times();
    assert.deepEqual(actual, [...stamps].reverse(), "The displayed order must follow the recorded timestamps");
  });

  test("CD-BUG-0049 retrying an interrupted full-history search preserves its filter", async (t) => {
    let failed = false;
    const { page, calls } = await fixture(t, ({ query, send }) => {
      if (query.limit) return send(first);
      if (!failed) {
        failed = true;
        return send({ message: "QA Activity temporarily unavailable." }, 503);
      }
      return send({ items: records });
    });
    const wanted = resource(101);
    await filter(page).fill(wanted);
    await page.getByRole("alert").filter({ hasText: "QA Activity temporarily unavailable." }).waitFor();
    await button(page, "Retry").click();
    await rows(page).first().waitFor();
    const actual = await filter(page).inputValue();
    const matching = await seen(page, wanted + " · lab").count();
    assert.equal(calls.length, 3);
    assert.equal(actual, wanted, "A transient history read should preserve the operator's same-scope search");
    assert.equal(matching, 1);
  });

  test("CD-BUG-0050 an unavailable full search can return to the preview", async (t) => {
    const { page, calls } = await fixture(t, ({ query, send }) =>
      query.limit ? send(first) : send({ message: "History interrupted" }, 503));
    await filter(page).fill(resource(101));
    await page.getByRole("alert").filter({ hasText: "History interrupted" }).waitFor();
    await button(page, "Clear filters").click();
    await rows(page).first().waitFor();
    assert.deepEqual(calls.map(q => q.limit), ["100", undefined, "100"]);
  });

  test("CD-BUG-0050 clearing a pending global filter restores usable preview rows without waiting for full history", { timeout: 15_000 }, async (t) => {
    const held = Promise.withResolvers();
    const release = Promise.withResolvers();
    const finished = Promise.withResolvers();
    const { page, calls } = await fixture(t, ({ query, route, send }) => {
      if (query.limit) return send(first);
      held.resolve();
      return release.promise.then(() => route.fulfill({ json: { items: records } })).catch((error) => {
        if (!/abort|cancel|closed|handled|interception/i.test(error.message)) throw error;
      }).finally(() => finished.resolve());
    });
    try {
      await filter(page).fill(resource(101));
      await held.promise;
      await button(page, "Clear filters").click();
      await rows(page).first().waitFor({ timeout: 1200 }).catch(() => {});
      const visible = await rows(page).first().isVisible();
      const loading = await seen(page, "Loading activity…").isVisible();
      release.resolve();
      await finished.promise;
      await rows(page).first().waitFor();
      assert.equal(visible, true, "Clearing a filter should expose the available preview without depending on the obsolete full read");
    } finally {
      release.resolve();
    }
  });
}

export default function register() {
  activityTests(newContext, () => base);
}
