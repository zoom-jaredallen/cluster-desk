import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { createServer } from "node:http";
import { mkdtemp, mkdir, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { discoverSuites } from "./discovery.mjs";
import { base, newContext, newPage, startBrowser, stopBrowser } from "./runtime.mjs";
import { fixture } from "./inventory.mjs";
import { adminReport } from "./access.mjs";

test("discovery admits only designated regular files and supports repeatable order", async t => {
  const root = await mkdtemp(join(tmpdir(), "desk-discovery-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = join(root, "offline");
  await mkdir(dir);
  const expected = ["a", "b", "c", "d", "e"].map(name => name + ".suite.mjs");
  for (const name of [...expected.toReversed(), "live-console.mjs", "developer.test.mjs", "helper.mjs"])
    await writeFile(join(dir, name), "");
  await mkdir(join(dir, "nested.suite.mjs"));
  await writeFile(join(root, "outside.suite.mjs"), "");
  await symlink(join(root, "outside.suite.mjs"), join(dir, "link.suite.mjs"));
  const url = pathToFileURL(dir + "/");
  assert.deepEqual(await discoverSuites(url), expected);
  const shuffled = await discoverSuites(url, "phase12");
  assert.notDeepEqual(shuffled, expected);
  assert.deepEqual(shuffled, await discoverSuites(url, "phase12"));
  assert.deepEqual([...shuffled].sort(), expected);
  await writeFile(join(dir, "new.suite.mjs"), "");
  assert.ok((await discoverSuites(url)).includes("new.suite.mjs"));
});

before(startBrowser);
after(stopBrowser);

test("case inventory, cookies and page routes are independent", async t => {
  const first = await fixture(t);
  first.vms[0].name = "changed";
  first.disks.length = 0;
  first.nodes[0].arch = "changed";
  first.calls.push("changed");
  assert.throws(() => adminReport.ownedDisks.push("changed"), TypeError);
  await first.page.context().addCookies([{ url: base, name: "test", value: "fixture" }]);
  const second = await fixture(t);
  assert.equal(second.vms[0].name, "pi-vm");
  assert.equal(second.disks.length, 1);
  assert.equal(second.nodes[0].arch, "arm64");
  assert.deepEqual(second.calls, []);
  assert.deepEqual(await second.page.context().cookies(), []);
});

test("all pages deny unmocked traffic while retaining later mocks and fallback order", async t => {
  let requests = 0;
  const other = createServer((req, res) => { requests++; res.end("escaped"); });
  other.on("upgrade", (_req, socket) => { requests++; socket.destroy(); });
  await new Promise(resolve => other.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise(resolve => other.close(resolve)));
  const origin = "http://127.0.0.1:" + other.address().port;
  const context = await newContext(t);
  for (const page of [(await fixture(t)).page, await newPage(t), await context.newPage(), await context.newPage()]) {
    await page.route(base + "/fixture", route => route.fulfill({ contentType: "text/html", body: "fixture" }));
    await page.goto(base + "/fixture");
    const request = url => page.evaluate(async url => {
      try {
        await fetch(url, { mode: "no-cors" });
        return "sent";
      } catch {
        return "denied";
      }
    }, url);
    assert.equal(await request(origin + "/unexpected"), "denied");
    assert.equal(await request(origin + "/api/v1/session"), "denied");
    const order = [];
    await page.context().route(origin + "/explicit", route => {
      order.push("context");
      return route.fulfill({ body: "mocked" });
    });
    await page.route(origin + "/explicit", route => {
      order.push("page");
      return route.fallback();
    });
    assert.equal(await (await page.goto(origin + "/explicit")).text(), "mocked");
    assert.deepEqual(order, ["page", "context"]);
    // A broad route.continue() bypasses all other Playwright handlers.
    await page.route(origin + "/continue", route => route.continue());
    await request(origin + "/continue");
  }
  const page = await context.newPage();
  await page.evaluate(url => new Promise((resolve, reject) => {
    const socket = new WebSocket(url);
    socket.onclose = resolve;
    socket.onmessage = () => reject(Error("unexpected socket data"));
  }).then(() => undefined), origin.replace("http:", "ws:"));
  await assert.rejects(context.request.get(origin + "/api"), /proxy|socket|connect/i);
  assert.equal(requests, 0);
});

test("cancellation closes all pages and later cleanup can safely run again", async () => {
  const controller = new AbortController();
  const cleanup = [];
  const t = { signal: controller.signal, after: fn => cleanup.push(fn) };
  const context = await newContext(t);
  const pages = [await context.newPage(), await context.newPage(), await newPage(t)];
  const closed = Promise.all(pages.map(page => page.waitForEvent("close", { timeout: 3000 })));
  controller.abort();
  await closed;
  for (const fn of cleanup) await fn();
  await assert.rejects(newContext(t), /abort/i);
});

test("normal cleanup closes pages even when setup stops before navigation", async () => {
  const cleanup = [];
  const t = { signal: new AbortController().signal, after: fn => cleanup.push(fn) };
  const page = await newPage(t);
  for (const fn of cleanup) await fn();
  assert.ok(page.isClosed());
});

test("cancelling pending context creation still releases it", async t => {
  const browser = (await newPage(t)).context().browser();
  const initial = browser.contexts().length;
  const controller = new AbortController();
  const cleanup = [];
  const pending = newContext({ signal: controller.signal, after: fn => cleanup.push(fn) });
  controller.abort();
  await assert.rejects(pending, /abort/i);
  assert.equal(cleanup.length, 1);
  await cleanup[0]();
  assert.equal(browser.contexts().length, initial);
});

test("custom context and page options cannot replace the offline proxy", async t => {
  let requests = 0;
  const other = createServer((_req, res) => { requests++; res.end("unexpected"); });
  other.on("connect", (_req, socket) => { requests++; socket.destroy(); });
  await new Promise(resolve => other.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise(resolve => other.close(resolve)));
  const origin = "http://127.0.0.1:" + other.address().port;
  const options = { proxy: { server: origin, bypass: "<-loopback>" } };
  const context = await newContext(t, options);
  const page = await newPage(t, options);
  await assert.rejects(context.request.get(origin + "/request"), /proxy|socket|connect/i);
  await page.route(origin + "/continued", route => route.continue());
  await page.goto(origin + "/continued").catch(() => {});
  assert.equal(requests, 0);
});
