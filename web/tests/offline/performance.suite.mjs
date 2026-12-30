import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base, directory } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdir, readFile, stat } from "node:fs/promises";
import { join } from "node:path";

// Use the production assets and the same in-memory API as the navigation suite.
function performanceTests(test, fixture, base, directory) {
  if (process.env.DESK_TABLE_PROFILE === "1") tableProfile(test, fixture, base);
  const captures = process.env.DESK_PERF_CAPTURES;
  for (const [width, colorScheme] of [[1440, "light"], [390, "dark"]]) {
    test("resource checks only mount detailed rows while open at " + width, async (t) => {
      const { page, nodes } = await fixture(t);
      await page.setViewportSize({ width, height: 900 });
      await page.emulateMedia({ colorScheme });
      for (let i = 1; i <= 100; i++)
        nodes.push({ ...nodes[0], name: "busy-" + i, cpuUsedCores: 4 });
      await page.goto(base());
      const panel = page.locator("details.resource-watch");
      const summary = panel.locator("summary");
      const rows = panel.locator(".watch-row");
      await summary.getByText(/101 nodes to review/).waitFor();
      assert.equal(await rows.count(), 0);
      assert.equal(await page.locator(".dashboard-alerts button").count(), 3);
      await summary.press("Enter");
      await rows.getByText("busy-100", { exact: true }).waitFor();
      assert.equal(await rows.count(), 101);
      const threshold = panel.getByRole("combobox");
      await threshold.selectOption("90");
      await summary.press("Space");
      await rows.first().waitFor({ state: "detached" });
      if (width === 1440) {
        nodes.pop();
        await page.getByRole("button", { name: "Refresh", exact: true }).click();
        await summary.getByText(/100 nodes to review/).waitFor();
        assert.equal(await rows.count(), 0);
      }
      await summary.press("Enter");
      await rows.last().waitFor();
      assert.equal(await rows.count(), nodes.length);
      assert.equal(await threshold.inputValue(), "90");
    });
  }
  test("standalone console never preloads the main application", async () => {
    const html = await readFile(join(directory, "console.html"), "utf8");
    assert.doesNotMatch(html, /\/assets\/(app|shell|workspace-bindings)-/);
  });

  const routes = immutable([
    ["dashboard", "", 150000],
    ["fallback", "marketplace", 205000],
    ["signed", "marketplace", 215000],
    ["installed", "marketplace?view=directory", 225000],
  ]);
  for (const [name, path, budget] of routes) {
    test("performance budget " + name, async (t) => {
      const { page } = await fixture(t);
      const signed = name === "signed" || name === "installed";
      if (signed) {
        await page.route("**/api/v1/session", (r) =>
          r.fulfill({
            json: {
              authenticated: true,
              mode: "local",
              writable: true,
              clusterName: "Test",
              applicationCatalog: true,
              applicationAdmin: true,
              persistentState: true,
              loginURL: "",
              uploadConfigured: false,
            },
          }),
        );
        await page.route("**/api/v1/marketplace/applications?*", (r) =>
          r.fulfill({
            json: {
              items: Array.from({ length: 25 }, (_, i) => ({
                id: "item-" + i,
                title: "Tool " + i,
                version: "1.0.0",
                digest: "sha256:" + i.toString(16).padStart(64, "0"),
                publisher: "lab",
                repository: "pilot",
                architectures: ["arm64", "amd64"],
                categories: ["Home"],
                website: "https://example.com/",
                description: "A test application.",
              })),
              warnings: [],
              categories: ["Home"],
            },
          }),
        );
        await page.route("**/api/v1/management/app-installs", (r) =>
          r.fulfill({ json: { items: [], partial: false } }),
        );
      }
      const failed = [];
      page.on("response", (r) => {
        if (/\.(css|js)$/.test(r.url()) && !r.ok()) failed.push(r.url());
      });
      await page.goto(base() + "/#/" + path);
      if (name === "dashboard")
        await page
          .getByRole("heading", { name: "Dashboard", exact: true })
          .waitFor();
      if (name === "signed")
        await page.getByRole("button", { name: "View Tool 24" }).waitFor();
      if (name === "fallback")
        await page.getByText(/No signed applications/).waitFor();
      if (name === "installed")
        await page.getByText("Cluster controllers", { exact: true }).waitFor();
      await page.waitForLoadState("networkidle");
      assert.deepEqual(failed, []);
      // Shared toolbar styles must work even if no VM workspace has loaded.
      if (name === "signed") {
        const icon = page.locator(".market-actions .vm-tool svg").first();
        assert.equal(await icon.evaluate(el => getComputedStyle(el).flexShrink), "0");
      }
      const paths = await page.evaluate(() =>
        performance
          .getEntriesByType("resource")
          .map((r) => new URL(r.name))
          .filter(
            (u) =>
              u.origin === location.origin && /\.(js|css)$/.test(u.pathname),
          )
          .map((u) => u.pathname),
      );
      const files = [...new Set(paths)];
      assert.ok(
        files.some((p) => p.startsWith("/assets/app-") && p.endsWith(".js")),
      );
      const sizes = await Promise.all(
        files.map((p) => stat(join(directory, p + ".gz"))),
      );
      const bytes = sizes.reduce((sum, f) => sum + f.size, 0);
      t.diagnostic(name + " gzip bytes " + bytes + " requests " + paths.length);
      if (process.env.DESK_QUALITY_PROFILE === "1")
        t.diagnostic("desk-profile " + JSON.stringify({ name, bytes, requests: paths.length }));
      if (captures && (name === "signed" || name === "fallback")) {
        await mkdir(captures, { recursive: true });
        for (const width of [390, 1440, 2880]) {
          await page.setViewportSize({ width, height: 1000 });
          for (const colorScheme of ["light", "dark"]) {
            await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
            await page.evaluate(() =>
              document.fonts.ready.then(
                () =>
                  new Promise((resolve) =>
                    requestAnimationFrame(() =>
                      requestAnimationFrame(() => resolve()),
                    ),
                  ),
              ),
            );
            await page.locator("main").screenshot({
              path: join(
                captures,
                name + "-" + width + "-" + colorScheme + ".png",
              ),
              animations: "disabled",
            });
          }
        }
      }
      assert.deepEqual(files.filter(path =>
        /\/(workspace-bindings|sign-in|vm-toolbar|vm-delete|module-access)-/.test(path)), []);
      assert.ok(bytes <= budget, name + " exceeded " + budget + " bytes");
      assert.deepEqual(
        files.filter((p) => /\/market-(helm|setup|operation)-/.test(p)),
        [],
      );
    });
  }
}

function refreshTests(test, fixture, base) {
  async function mockStreams(page) {
    await page.addInitScript(() => {
      window.streams = [];
      window.EventSource = class extends EventTarget {
        constructor() {
          super();
          window.streams.push(this);
        }
        close() {
          this.closed = true;
        }
      };
      window.availability = (hidden, online) => {
        Object.defineProperty(document, "hidden", {
          configurable: true,
          value: hidden,
        });
        Object.defineProperty(navigator, "onLine", {
          configurable: true,
          value: online,
        });
        document.dispatchEvent(new Event("visibilitychange"));
        window.dispatchEvent(new Event(online ? "online" : "offline"));
        window.dispatchEvent(new Event("focus"));
      };
      window.invalidate = (resources) =>
        window.streams.at(-1).dispatchEvent(
          new MessageEvent("invalidate", {
            data: JSON.stringify({ resources }),
          }),
        );
    });
  }

  for (const [endpoint, parameter, key] of [
    ["inventory", "section", "disks"],
    ["modules/workloads", "kind", "Pod"],
  ]) {
    test("overlapping " + endpoint + " reads retain the pending " + parameter, async (t) => {
      const { page } = await fixture(t);
      await page.clock.install();
      await mockStreams(page);
      const workloads = parameter === "kind";
      const reads = [];
      let gate;
      const path = "/api/v1/" + endpoint;
      const matches = (r) => new URL(r.url()).pathname === path;
      await page.route("**" + path + "*", async (r) => {
        reads.push(new URL(r.request().url()).searchParams.get(parameter));
        if (gate) await gate.promise;
        const json = workloads
          ? { module: "workloads", items: [], warnings: [] }
          : { nodes: [], disks: [], vms: [], warnings: [] };
        await r.fulfill({ json });
      });
      const initial = page.waitForResponse(matches);
      await page.goto(base() + "/#/" + (workloads ? "workloads?namespace=lab" : ""));
      await (await initial).finished();
      const invalidate = async (resource) => {
        await page.evaluate((resource) => {
          if (resource) return window.invalidate([resource]);
          const source = window.streams.at(-1);
          source.onerror();
          source.onopen();
        }, resource);
        // Advance past the stream's debounce while the response is held.
        await page.clock.fastForward(workloads ? 5100 : 800);
      };
      async function overlap(...pending) {
        gate = Promise.withResolvers();
        const started = page.waitForRequest(matches);
        await invalidate(key);
        await started;
        for (const resource of pending) await invalidate(resource);
        const followUp = page.waitForRequest(matches);
        gate.resolve();
        gate = undefined;
        const response = await (await followUp).response();
        await response.finished();
      }
      await overlap(key);
      assert.deepEqual(reads, [null, key, key]);
      if (!workloads) {
        for (const resource of ["nodes", "vms"]) {
          const refreshed = page.waitForResponse(matches);
          await invalidate(resource);
          await (await refreshed).finished();
          assert.equal(reads.at(-1), resource);
        }
        await overlap("nodes", "vms");
        assert.deepEqual(reads.slice(-2), ["disks", "compute"]);
        await overlap("nodes", "disks");
        assert.deepEqual(reads.slice(-2), ["disks", null]);
        await overlap(null, "disks"); // Reconnect requires a full read.
        assert.deepEqual(reads.slice(-2), ["disks", null]);
      }
    });
  }

  for (const width of [390, 1440]) {
    test("VM overview keeps event freshness separate at " + width, async (t) => {
      const { page } = await fixture(t);
      await page.setViewportSize({ width, height: 900 });
      await page.emulateMedia({ colorScheme: width === 390 ? "dark" : "light" });
      await page.clock.install();
      await mockStreams(page);
      const reads = [];
      await page.route("**/vms/pi-vm/diagnostics?*", (r) => {
        const revision = new URL(r.request().url()).searchParams.get("eventRevision");
        reads.push(revision);
        return r.fulfill({ json: {
          name: "pi-vm", namespace: "lab", uid: "vm-running", status: "Running",
          eventRevision: "stable", eventsDeferred: !!revision,
          events: revision ? [] : [{ source: "VM", type: "Normal", message: "Guest ready" }],
          conditions: [], launchers: [], warnings: [], addresses: [],
          sampledAt: new Date(Date.UTC(2026, 1, 1, 0, reads.length)).toISOString(),
        } });
      });
      const route = base() + "/#/vms?target=lab&vm=pi-vm&uid=vm-running";
      await page.goto(route);
      await page.getByText("No launcher metrics reported.").waitFor();
      const update = async (action) => {
        const previous = await page.getByText(/^Observed /).first().innerText();
        const response = page.waitForResponse("**/vms/pi-vm/diagnostics?*");
        await action();
        await response;
        await page.getByText(previous, { exact: true }).waitFor({ state: "hidden" });
      };
      const tick = () => update(() => page.clock.runFor(15000));
      await tick();
      assert.deepEqual(reads, [null, "stable"]);
      const eventTime = page.getByText(/^Events checked /);
      const first = await eventTime.innerText();
      await tick();
      await tick();
      assert.equal(await eventTime.innerText(), first);
      await tick();
      assert.deepEqual(reads, [null, "stable", "stable", "stable", null]);
      assert.notEqual(await eventTime.innerText(), first);
      await page.evaluate(() => window.availability(true, false));
      await page.clock.runFor(15000);
      assert.equal(reads.length, 5);
      await update(() => page.evaluate(() => window.availability(false, true)));
      assert.deepEqual(reads.slice(5), [null]);
      if (width === 1440) {
        await update(() => page.getByRole("button", { name: "Refresh", exact: true }).click());
        assert.deepEqual(reads.slice(6), [null]);
      }
      const beforeEvents = reads.length;
      await page.goto(route + "&pane=Events");
      await page.getByRole("button", { name: "Download report" }).waitFor();
      const refresh = page.waitForResponse("**/vms/pi-vm/diagnostics?*");
      await page.clock.runFor(15000);
      await refresh;
      assert.deepEqual(reads.slice(beforeEvents), [null, null]);
      const file = page.waitForEvent("download");
      await page.getByRole("button", { name: "Download report" }).click();
      const stream = await (await file).createReadStream();
      let body = "";
      for await (const chunk of stream) body += chunk;
      assert.equal(JSON.parse(body).events[0].message, "Guest ready");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    });
  }

  test("managed workload detail narrows reads and restores all kinds on return", async (t) => {
    const { page } = await fixture(t);
    await mockStreams(page);
    await page.clock.install();
    const reads = [];
    await page.route("**/api/v1/session", (r) => r.fulfill({ json: {
      authenticated: true, mode: "managed", username: "reader",
      role: "viewer", writable: false, writeNamespaces: [],
    }}));
    await page.route("**/api/v1/modules/workloads*", r => {
      const params = new URL(r.request().url()).searchParams;
      reads.push(params.get("kind"));
      const items = ["Pod", "Job"].map(kind => ({
        namespace: "lab", kind, uid: kind, name: kind.toLowerCase() + "-demo",
        status: "Running", fields: {}, detail: "",
      })).filter(row => !params.has("kind") || row.kind === params.get("kind"));
      return r.fulfill({ json: { module: "workloads", items, warnings: [] } });
    });
    const detail = base() + "/#/workloads?item=pod-demo&target=lab&itemKind=Pod&uid=Pod";
    const read = () => page.waitForResponse("**/api/v1/modules/workloads*");
    await Promise.all([read(), page.goto(detail)]);
    assert.deepEqual(reads, ["Pod"]);
    await Promise.all([read(), page.clock.runFor(16000)]);
    assert.deepEqual(reads, ["Pod", "Pod"]);
    await page.keyboard.press("Control+k");
    await page.getByLabel("Search section").selectOption("workloads");
    await page.getByRole("combobox", { name: "Search resources and pages" }).fill("job-demo");
    await page.getByRole("option", { name: /job-demo/ }).waitFor();
    assert.equal(reads.at(-1), null);
    await page.keyboard.press("Escape");
    await Promise.all([
      read(),
      page.goto(base() + "/#/workloads?item=job-demo&target=lab&itemKind=Job&uid=Job"),
    ]);
    assert.equal(reads.at(-1), "Job");
    await page.goto(base() + "/#/workloads");
    await page.getByRole("button", { name: "job-demo", exact: true }).waitFor();
    await page.getByRole("button", { name: "pod-demo", exact: true }).waitFor();
    assert.equal(reads.at(-1), null);
  });

  test("managed workload polling slows only for unchanged healthy views and resumes promptly", async (t) => {
    const { page } = await fixture(t);
    await page.clock.install();
    await mockStreams(page);
    let name = "steady", reads = 0, sessions = 0;
    await page.route("**/api/v1/session", (r) => {
      sessions++;
      return r.fulfill({ json: {
        authenticated: true, mode: "managed", username: "operator",
        role: "viewer", writable: false, writeNamespaces: ["lab"],
      } });
    });
    await page.route("**/api/v1/modules/workloads*", (r) => {
      reads++;
      return r.fulfill({ json: {
        module: "workloads", warnings: [],
        items: [{ namespace: "lab", kind: "Pod", name, status: "Running", detail: "", fields: {} }],
      } });
    });
    await page.goto(base() + "/#/workloads");
    const visible = () => page.getByRole("button", { name, exact: true }).waitFor();
    await visible();
    async function advance(ms, expected) {
      await page.clock.runFor(ms);
      await page.waitForTimeout(100);
      assert.equal(reads, expected);
    }
    await advance(16000, 2);
    await advance(15000, 2);
    await advance(15000, 3);
    name = "changed";
    // At 60s the session refresh crosses the real Playwright routing boundary.
    // Let it finish before advancing through the browser's 12s GET deadline.
    const session = page.waitForResponse("**/api/v1/session");
    await advance(15000, 3);
    assert.equal(await (await session).finished(), null);
    assert.equal(sessions, 2);
    await advance(30000, 3);
    await advance(15000, 4);
    await visible();
    await advance(15000, 5);
    await page.evaluate(() => window.availability(true, true));
    const before = sessions;
    await advance(65000, 5);
    assert.equal(sessions, before);
    await page.evaluate(() => window.availability(false, true));
    await advance(1000, 6);
    assert.equal(sessions, before + 1);
  });

  test("workload refresh recovers fully from a changed role or mismatched kind", async (t) => {
    const { page } = await fixture(t);
    await mockStreams(page);
    let role = "administrator";
    const reads = [];
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({ json: {
        authenticated: true, mode: "managed", username: "operator",
        role, writable: role === "administrator", writeNamespaces: ["lab"],
      } }),
    );
    await page.route("**/api/v1/modules/workloads*", (r) => {
      const kind = new URL(r.request().url()).searchParams.get("kind");
      reads.push(kind);
      const name = role + "-" + reads.length;
      return r.fulfill({ json: {
        module: "workloads", warnings: [],
        items: [{ namespace: "lab", kind: "Pod", name, status: "Running", detail: "", fields: {} }],
      } });
    });
    await page.goto(base() + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "administrator-1" }).waitFor();
    role = "viewer";
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.getByRole("button", { name: "viewer-2" }).waitFor();
    await page.evaluate(() => window.invalidate(["Job"]));
    await page.getByRole("button", { name: "viewer-4" }).waitFor();
    assert.deepEqual(reads, [null, null, "Job", null]);
  });

  test("workload completion refreshes only the projection and action review", async (t) => {
    const { page } = await fixture(t);
    const item = {
      namespace: "lab", kind: "Deployment", name: "sample",
      uid: "original", status: "Ready", detail: "", fields: {},
    };
    const reads = [];
    page.on("request", (r) => {
      const path = new URL(r.url()).pathname;
      if (r.method() === "GET" && /\/(session|capabilities|modules\/workloads|deployments\/sample)$/.test(path))
        reads.push(path.split("/").at(-1));
    });
    await page.route("**/api/v1/modules/workloads*", (r) =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
    );
    await page.route("**/workloads/deployments/sample", (r) =>
      r.fulfill({ json: {
        ...item, resourceVersion: "1", actions: ["scale"], replicas: 1,
        containers: [{ name: "main", image: "nginx" }], revisions: [],
      } }),
    );
    await page.route("**/workloads/deployments/sample/actions", (r) =>
      r.fulfill({ json: { name: "sample" } }),
    );
    await page.goto(base() + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "sample" }).click();
    await page.getByRole("button", { name: "Scale", exact: true }).click();
    await page.getByLabel(/Desired replicas/).fill("2");
    reads.length = 0;
    const expectReads = (...paths) => Promise.all(paths.map(path =>
      page.waitForResponse(r => r.request().method() === "GET" &&
        new URL(r.url()).pathname.endsWith("/" + path))));
    const afterScale = expectReads("sample", "workloads");
    await page.getByRole("button", { name: "Confirm scale" }).click();
    await page.getByText(/accepted for lab\/sample/).waitFor();
    await afterScale;
    assert.deepEqual(reads.sort(), ["sample", "workloads"]);
    reads.length = 0;
    const afterRefresh = expectReads("capabilities", "session", "workloads");
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await afterRefresh;
    assert.deepEqual(reads.sort(), ["capabilities", "session", "workloads"]);
  });

  test("inventory refresh isolates metrics warnings, reconciles gaps and suspends hidden streams", async (t) => {
    const { page } = await fixture(t);
    await mockStreams(page);
    const reads = [];
    let deny = false;
    const message = "Node metrics: API is not installed";
    await page.route("**/api/v1/inventory*", async (r) => {
      const section = new URL(r.request().url()).searchParams.get("section");
      reads.push(section);
      if (deny && section)
        return r.fulfill({ status: 403, json: { message: "denied" } });
      return r.fulfill({
        json: {
          nodes: [],
          disks: [],
          vms: [],
          warnings: section ? [] : [message],
          warningDetails: section
            ? []
            : [{ section: "compute", cause: "missing", message }],
        },
      });
    });
    await page.goto(base() + "/#/");
    const warning = page.getByText(message, { exact: true });
    await warning.waitFor({ state: "attached" });
    const event = async (resources) => {
      const reply = page.waitForResponse((r) =>
        r.url().includes("/api/v1/inventory"),
      );
      await page.evaluate((keys) => window.invalidate(keys), resources);
      await (await reply).finished();
    };
    for (let i = 0; i < 3; i++) await event(["disks"]);
    assert.deepEqual(reads, [null, "disks", "disks", "disks"]);
    assert.equal(await warning.count(), 1);
    await event(["nodes", "disks"]);
    assert.equal(reads.at(-1), null);
    deny = true;
    const full = page.waitForResponse((r) =>
      r.url().endsWith("/api/v1/inventory"),
    );
    await event(["disks"]);
    await full;
    assert.deepEqual(reads.slice(-2), ["disks", null]);
    await page.evaluate(() => {
      window.invalidate(["disks"]);
      window.availability(true, false);
      window.availability(false, false);
      window.invalidate(["disks"]);
    });
    await page.waitForTimeout(900);
    assert.equal(reads.length, 7);
    const resumed = page.waitForResponse((r) =>
      r.url().endsWith("/api/v1/inventory"),
    );
    await page.evaluate(() => window.availability(false, true));
    await resumed;
    assert.equal(await page.evaluate(() => window.streams.length), 2);
    assert.equal(reads.length, 8);
    await page.goto(base() + "/#/marketplace");
    await page.waitForFunction(() => window.streams.every((s) => s.closed));
    assert.equal(await page.evaluate(() => window.streams.length), 2);
  });
}

// Optional timing experiment. Keep noisy wall-clock observations out of CI.
// Two animation frames include a paint opportunity after the input handler.
// This measures the local table update and is not a field INP measurement.
function tableProfile(test, fixture, base) {
  for (const count of [100, 1000, 5000]) {
    test("table profile " + count, async (t) => {
      const { page, nodes } = await fixture(t);
      const instrument = process.env.DESK_QUALITY_PROFILE === "1";
      if (instrument)
        await page.addInitScript(() => {
          // Root commits include background updates. Count only this disposable page.
          let commits = 0;
          window.__REACT_DEVTOOLS_GLOBAL_HOOK__ = {
            supportsFiber: true,
            inject: () => 1,
            onCommitFiberRoot: () => commits++,
            onCommitFiberUnmount() {},
            checkDCE() {},
          };
          window.profileCommits = () => commits;
        });
      for (let i = 1; i < count; i++)
        nodes.push({ ...nodes[0], name: "host-" + i, cpuUsedCores: i });
      const cdp = await page.context().newCDPSession(page);
      await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
      await page.goto(base());
      const hosts = page.getByRole("table", { name: "dashboard hosts" });
      const sort = hosts.getByRole("button", {
        name: "Sort by CPU",
        exact: true,
      });
      await sort.press("Enter");
      await sort.press("Space");
      const search = page.getByLabel("Search dashboard hosts");
      const last = "host-" + (count - 1);
      assert.equal(
        await hosts.locator("tbody .resource-name").first().innerText(),
        last,
      );
      await cdp.send("HeapProfiler.collectGarbage");
      const { usedSize } = await cdp.send("Runtime.getHeapUsage");
      t.diagnostic(`elements=${await page.locator("*").count()} heapBytes=${usedSize}`);
      const samples = [];
      const before = instrument ? await page.evaluate(() => window.profileCommits()) : 0;
      for (let i = 0; i < 22; i++) {
        await search.evaluate((el) => {
          window.tableUpdated = new Promise((resolve) => {
            el.addEventListener(
              "input",
              () => {
                const start = performance.now();
                requestAnimationFrame(() =>
                  requestAnimationFrame(() =>
                    resolve(performance.now() - start),
                  ),
                );
              },
              { once: true },
            );
          });
        });
        await search.fill(i % 2 ? "" : last);
        const ms = await page.evaluate(() => window.tableUpdated);
        const rows = await hosts.locator("tbody tr").count();
        assert.ok(i % 2 ? rows > 1 && rows <= 100 : rows === 1);
        if (i >= 2) samples.push(ms);
      }
      samples.sort((a, b) => a - b);
      if (instrument) {
        const commits = (await page.evaluate(() => window.profileCommits())) - before;
        assert.ok(commits > 0, "React root instrumentation unavailable");
        t.diagnostic("desk-profile " + JSON.stringify({
          name: "hosts-" + count,
          commits,
          heapBytes: usedSize,
          p50: samples[9],
          p95: samples[18],
          chrome: page.context().browser().version(),
        }));
      }
      t.diagnostic(
        "4x CPU, 20 inputs, ms p50 " +
          samples[9].toFixed(1) +
          " p95 " +
          samples[18].toFixed(1),
      );
    });
  }
}

export default function register() {
  performanceTests(test, fixture, () => base, directory);
  refreshTests(test, fixture, () => base);
}
