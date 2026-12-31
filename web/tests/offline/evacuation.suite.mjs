import { immutable } from "../fixtures/immutable.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdir } from "node:fs/promises";

const node = immutable({ name: "worker-03", uid: "worker-uid", architecture: "arm64", ready: "Ready", unschedulable: false });
const button = (p, name) => p.getByRole("button", { name, exact: true });
const tab = (p, name) => p.getByRole("tab", { name, exact: true });
const observedAt = "2026-12-28T14:34:00Z";
const target = immutable({ node: node.name, uid: node.uid });
const pods = immutable(["fieldnotes-h2p", "fieldnotes-k6q"].map((name, i) => ({
  name,
  uid: "pod" + i,
  disposition: "evict",
  destination: "worker-0" + (i + 1),
  findings: [],
})));
const preview = immutable({
  ...target,
  revision: "712",
  observedAt,
  cordoned: false,
  coverage: "complete",
  eligible: true,
  writesEnabled: true,
  findings: [],
  groups: [{ namespace: "garden", kind: "Deployment", name: "fieldnotes", uid: "app", pods }],
  candidates: pods.map((p, i) => ({
    name: p.destination,
    uid: "dest" + i,
    eligible: true,
    architecture: "arm64",
    remaining: { cpu: "360m", memory: "1Gi" },
    findings: [],
  })),
});
const run = immutable({
  ...target,
  id: "run77",
  owner: "owner",
  originallyCordoned: false,
  cordonOwned: true,
  observedAt,
  updatedAt: observedAt,
  status: "paused",
  findings: [],
  nextAction: "Wait for storage on worker-01. Check readiness before resuming.",
  steps: pods.map((p, i) => ({
    ...p,
    namespace: "garden",
    kind: "Pod",
    controller: "fieldnotes",
    controllerUid: "app",
    status: i ? "pending" : "waiting-for-storage",
    replacement: i ? undefined : "fieldnotes-r7x",
    detail: i ? "Eviction held" : "Volume not mounted",
  })),
});
async function capture(p, name) {
  await p.evaluate(() => window.scrollTo(0, 0));
  assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
  if (process.env.M6_CAPTURES) {
    await mkdir(process.env.M6_CAPTURES, { recursive: true });
    await p.screenshot({ path: process.env.M6_CAPTURES + "/" + name + ".png", animations: "disabled" });
  }
}
function evacuationTests({ storageFixture, base }) {
  async function open(t, options = {}) {
    const { page: p, reply } = await storageFixture(t);
    const posts = [],
      reads = [];
    let active = options.run;
    if (options.clock) await p.clock.install({ time: new Date(options.clock) });
    await p.setViewportSize({ width: options.width || 1440, height: 900 });
    await p.emulateMedia({ colorScheme: options.theme || "light" });
    await reply("session", {
      authenticated: true,
      mode: "managed",
      role: "administrator",
      allNamespaceAdmin: true,
      writable: true,
      nodeMaintenance: true,
      username: "owner",
    });
    await reply("operations/nodes/worker-03*", {
      node,
      conditions: [],
      taints: [],
      capacity: [],
      podsState: "available",
      podCoverage: "cluster",
      pods:
        options.run?.status === "paused"
          ? [
              {
                pod: {
                  uid: "serving",
                  name: "fieldnotes-k6q",
                  namespace: "garden",
                  node: node.name,
                  phase: "Running",
                  scheduling: "Scheduled",
                },
                risks: [],
                evictionState: "blocked",
                budgets: [
                  {
                    name: "fieldnotes",
                    namespace: "garden",
                    uid: "budget",
                    state: "current",
                    disruptionsAllowed: 0,
                    currentHealthy: 1,
                    desiredHealthy: 1,
                    expectedPods: 2,
                    matchingNodePods: 1,
                    unhealthyPolicy: "IfHealthyBudget",
                  },
                ],
              },
            ]
          : [],
      budgetsState: "available",
    });
    await p.route("**/operations/evacuations/**", async (r) => {
      const url = new URL(r.request().url()),
        part = url.pathname.split("/").at(-1);
      if (r.request().method() === "GET") {
        reads.push(part);
        if (part === "preview")
          return r.fulfill({
            json: {
              ...preview,
              cordoned: !!active && active.status !== "returned",
              ...options.override,
              activeRunId: active?.status === "returned" ? undefined : active?.id,
            },
          });
        assert.equal(part, active.id);
        if (options.unavailable) return r.fulfill({ status: 503, json: { message: "Journal unavailable." } });
        return r.fulfill({ json: active });
      }
      const body = r.request().postDataJSON();
      posts.push({ part, body });
      assert.equal(r.request().headers()["x-clusterdesk-request"], "1");
      if (part === "review") {
        await options.holdReview;
        return r.fulfill({
          json: {
            ...body,
            eligible: true,
            findings: [],
            owner: "owner",
            impact: "One Pod at a time",
            recovery: "Keep the worker cordoned",
            confirm: { name: options.confirmName ?? body.node, token: "token", expires: Math.floor((options.clock ?? Date.now()) / 1000) + 300 },
          },
        });
      }
      if (body.action === "return-to-service") {
        active = { ...active, status: "returned", cordonOwned: false, nextAction: "The node accepts new scheduling assignments." };
        if (options.dropReturn) return r.abort("failed");
        return r.fulfill({ json: active });
      }
      if (options.conflict) return r.fulfill({ status: 409, json: { message: "Worker changed. Review again." } });
      active =
        body.action === "stop"
          ? { ...run, status: "stopped", nextAction: "Resume after verifying the mount." }
          : run;
      return r.fulfill({ json: active });
    });
    await p.goto(base() + "/#/diagnostics?view=nodes&node=worker-03&uid=worker-uid");
    const entry = p.getByRole("link", { name: "Plan maintenance", exact: true });
    await entry.waitFor({ timeout: 3500 });
    assert.deepEqual(reads, []);
    await entry.click();
    return { p, posts, reads };
  }
  test("M6-F14-A single worker blocks review, exposes placement and does not write", async (t) => {
    const { p, posts } = await open(t, {
      override: {
        eligible: false,
        candidates: [],
        findings: [
          {
            state: "blocker",
            code: "single",
            message: "No other worker is available.",
            nextStep: "Add a worker.",
          },
        ],
      },
    });
    await p.getByText("No other worker is available.", { exact: true }).first().waitFor();
    assert.equal(await button(p, "Review evacuation").count(), 0);
    await tab(p, "Preflight").focus();
    await p.keyboard.press("ArrowRight");
    assert.equal(await tab(p, "Recovery").getAttribute("aria-selected"), "true");
    await tab(p, "Placement").click();
    await p.getByText("No destinations reported.").waitFor();
    assert.deepEqual(posts, []);
  });
  for (const [section, label, route] of [
    ["Recovery", "Check recovery", "protection"],
    ["Resources", "Compare requests", "operations/resource-advice"],
  ]) {
    test("M6-F14-A opens the exact Deployment in " + section, async (t) => {
      const { p, posts } = await open(t);
      const app = {
        kind: "Deployment",
        name: "fieldnotes",
        uid: "app",
        namespace: "garden",
        resourceVersion: "42",
      };
      await p.route("**/modules/workloads*", (r) =>
        r.fulfill({
          json: {
            module: "workloads",
            warnings: [],
            items: [{ ...app, fields: {}, status: "Ready", detail: "" }],
          },
        }),
      );
      await p.route("**/workloads/deployments/fieldnotes", (r) =>
        r.fulfill({
          json: {
            ...app,
            containers: [{ name: "web", image: "fixture" }],
            actions: ["scale"],
            replicas: 2,
            revisions: [],
          },
        }),
      );
      const requested = [];
      for (const suffix of ["protection", "operations/resource-advice"]) {
        await p.route("**/garden/" + suffix + "?*", (r) => {
          const url = new URL(r.request().url());
          requested.push([suffix, url.searchParams.get("uid")]);
          return r.fulfill({ status: 403, json: { message: "Unavailable for this session." } });
        });
      }
      await tab(p, section).click({ timeout: 4000 });
      assert.deepEqual(requested, []);
      await p.getByRole("link", { name: label, exact: true }).click({ timeout: 4000 });
      await p.getByRole("tab", { name: section, selected: true }).waitFor({ timeout: 5000 });
      await p.getByText("Unavailable for this session.", { exact: false }).first().waitFor({ timeout: 5000 });
      assert.deepEqual(requested, [[route, "app"]]);
      assert.deepEqual(posts, []);
    });
  }
  test("M6-F14-C a stopped run can review releasing its own cordon", async (t) => {
    const { p, posts } = await open(t, {
      run: {
        ...run,
        status: "stopped",
        steps: run.steps.map((s) => ({ ...s, status: "pending" })),
        nextAction: "Review the remaining moves.",
      },
    });
    await button(p, "Review return to service").click({ timeout: 4000 });
    await p.getByRole("dialog").waitFor({ timeout: 3500 });
    assert.equal(posts[0].body.action, "return-to-service");
    assert.equal(posts[0].body.runId, run.id);
  });
  test("M6-F14-C recovered journal can only stop the original worker identity", async (t) => {
    const { p, posts } = await open(t, { run: { ...run, uid: "retired-uid", node: "worker-previous" } });
    await button(p, "Review previous run").click({ timeout: 4000 });
    const dialog = p.getByRole("dialog");
    await dialog.getByLabel("Type worker-previous to confirm").fill("worker-03", { timeout: 4000 });
    assert(await button(dialog, "Stop evacuation").isDisabled());
    assert.equal(posts.length, 1);
    assert.equal(posts[0].body.node, "worker-previous");
    assert.equal(posts[0].body.uid, "retired-uid");
    assert.equal(posts[0].body.runId, run.id);
    assert.equal(posts[0].body.action, "stop");
  });
  test("M6-F14-B typed approval, storage hold and no automatic follow-up eviction", async (t) => {
    const { p, posts } = await open(t);
    await button(p, "Review evacuation").click();
    const dialog = p.getByRole("dialog");
    const field = dialog.getByLabel("Type worker-03 to confirm");
    await field.fill("worker-02");
    assert(await button(dialog, "Cordon and evacuate").isDisabled());
    await field.press("Escape");
    assert.equal(posts.length, 1);
    await button(p, "Review evacuation").click();
    await field.fill("worker-03");
    await button(dialog, "Cordon and evacuate").click();
    await p.getByText("Keep worker-03 online", { exact: true }).waitFor();
    await p.getByText("fieldnotes-r7x", { exact: true }).first().waitFor();
    assert.equal(posts.length, 3);
    assert.equal(posts[1].body.requestId, posts[2].body.requestId);
    await button(p, "Recheck status").click();
    await p.getByText("Volume not mounted", { exact: true }).first().waitFor();
    assert.equal(posts.length, 3);
    assert.equal(await button(p, "Review return to service").count(), 0);
    await button(p, "Stop evacuation").click();
    await field.fill("worker-03");
    await button(dialog, "Stop evacuation").click();
    await p.getByText("Evacuation stopped", { exact: true }).first().waitFor();
    assert.equal(posts.at(-1).body.runId, run.id);
  });
  test("M6-F14-C restart reopens the original run at phone and desktop sizes in both themes", async (t) => {
    const { p, posts } = await open(t, { run });
    for (const width of [320, 390, 720, 1024, 1440, 2560, 5120])
      for (const theme of ["light", "dark"]) {
        await p.setViewportSize({ width, height: width > 2000 ? 1440 : 900 });
        await p.emulateMedia({ colorScheme: theme });
        await p.reload();
        await p.getByText("Keep worker-03 online", { exact: true }).waitFor();
        await p.getByText("fieldnotes-k6q", { exact: true }).first().waitFor();
        await p.getByText("Disruptions allowed", { exact: true }).waitFor({ timeout: 3000 });
        await p.getByText("1 of 2", { exact: true }).waitFor({ timeout: 3000 });
        await capture(p, "worker-" + width + "-" + theme);
        await tab(p, "Placement").click();
        await p.getByText("360m", { exact: true }).first().waitFor();
        await capture(p, "placement-" + width + "-" + theme);
      }
    assert.deepEqual(posts, []);
  });
  test("M6-F14-C conflict invalidates review and a prior cordon is preserved", async (t) => {
    const { p, posts } = await open(t, { conflict: true });
    await button(p, "Review evacuation").click();
    const dialog = p.getByRole("dialog");
    await dialog.getByLabel("Type worker-03 to confirm").fill("worker-03");
    await button(dialog, "Cordon and evacuate").click();
    await p
      .getByText(/Worker changed/)
      .first()
      .waitFor();
    assert.equal(await dialog.count(), 0);
    assert.equal(posts.length, 2);
    const prior = await open(t, {
      run: {
        ...run,
        status: "ready-for-maintenance",
        originallyCordoned: true,
        cordonOwned: false,
        steps: run.steps.map((step) => ({ ...step, status: "completed" })),
      },
    });
    await prior.p
      .getByText(/already cordoned/i)
      .first()
      .waitFor();
    assert.equal(await button(prior.p, "Review return to service").count(), 0);
  });

  test("CD-BUG-0074 history distinguishes a missing journal from an empty preflight", async t => {
    const options = { run, unavailable: true };
    const { p, posts } = await open(t, options);
    await p.getByText("Journal unavailable.").first().waitFor();
    await button(p, "Run history").click();
    const drawer = p.getByRole("dialog");
    assert.match(await drawer.innerText(), /run77/);
    assert.doesNotMatch(await drawer.innerText(), /No active run reported/);
    await p.keyboard.press("Escape");
    options.unavailable = false;
    await button(p, "Retry").click();
    await p.getByText("Volume not mounted", { exact: true }).waitFor();
    await button(p, "Run history").click();
    await drawer.getByText(run.id, { exact: true }).waitFor();
    assert.equal(posts.length, 0);
  });

  for (const width of [390, 1440])
    test("CD-BUG-0075 a later cordon supersedes a completed return at " + width, async t => {
      const options = { width, run: { ...run, status: "stopped", steps: run.steps.map(s => ({ ...s, status: "pending" })) } };
      const { p, posts } = await open(t, options);
      await button(p, "Review return to service").click();
      const dialog = p.getByRole("dialog");
      await dialog.getByLabel("Type worker-03 to confirm").fill(node.name);
      await button(dialog, "Return to service").click();
      const message = p.getByText("The node accepts new scheduling assignments.", { exact: true });
      await message.waitFor();
      options.override = { cordoned: true };
      const refresh = p.getByRole("button", { name: /^(Refresh evidence|Refresh|Recheck status)$/ }).first();
      assert.ok(await refresh.isVisible());
      await refresh.click();
      await p.getByText("ARM64 · All namespaces · Cordoned", { exact: true }).waitFor();
      await p.getByText(/Checking the worker and workload placement/).waitFor({ state: "hidden" });
      assert.equal(await message.count(), 0);
      await button(p, "Review evacuation").click();
      await dialog.getByLabel("Type worker-03 to confirm").waitFor();
      assert.deepEqual(posts.map(x => x.body.action), ["return-to-service", "return-to-service", "start"]);
      assert.equal(posts[2].body.runId, undefined);
    });

  test("CD-BUG-0075 recover a lost return acknowledgement without replaying it or reusing its run", async t => {
    const options = { dropReturn: true, run: { ...run, status: "stopped", steps: run.steps.map(s => ({ ...s, status: "pending" })) } };
    const { p, posts } = await open(t, options);
    await button(p, "Review return to service").click();
    const dialog = p.getByRole("dialog");
    await dialog.getByLabel("Type worker-03 to confirm").fill(node.name);
    await button(dialog, "Return to service").click();
    await p.getByText("ARM64 · All namespaces · Scheduling enabled", { exact: true }).waitFor();
    await p.getByText(/Checking the worker and workload placement/).waitFor({ state: "hidden" });
    await button(p, "Run history").click();
    assert.match(await dialog.innerText(), /run77/);
    await p.keyboard.press("Escape");
    await button(p, "Review evacuation").click();
    await dialog.getByLabel("Type worker-03 to confirm").waitFor();
    assert.deepEqual(posts.map(row => row.part), ["review", "apply", "review"]);
    assert.equal(posts[2].body.runId, undefined);
  });

  test("Worker review rejects a confirmation naming another worker", async t => {
    const { p, posts } = await open(t, { confirmName: "worker-04" });
    await button(p, "Review evacuation").click();
    await p.getByText(/Unexpected worker response/).waitFor({ timeout: 3000 });
    assert.equal(await p.getByRole("dialog").count(), 0);
    assert.deepEqual(posts.map(row => row.part), ["review"]);
  });

  for (const suspended of [false, true])
    test("CD-BUG-0076 worker approval expires even with suspended timers=" + suspended, async t => {
      const clock = Date.now();
      const { p, posts } = await open(t, { clock });
      await button(p, "Review evacuation").click();
      const dialog = p.getByRole("dialog"), apply = button(dialog, "Cordon and evacuate");
      await dialog.getByLabel("Type worker-03 to confirm").fill(node.name);
      assert.ok(await apply.isEnabled());
      if (suspended) {
        await p.clock.setFixedTime(new Date(clock + 305000));
        await apply.press("Enter");
      } else {
        await p.clock.fastForward(305000);
      }
      assert.ok(await apply.isDisabled());
      assert.match(await dialog.innerText(), /expired/i);
      assert.deepEqual(posts.map(row => row.part), ["review"]);
    });

  for (const cancel of ["Escape", "Cancel"])
    test("CD-A11Y-0009 " + cancel + " restores focus after delayed worker review", async t => {
      const gate = Promise.withResolvers();
      t.after(() => gate.resolve());
      const { p, posts } = await open(t, { holdReview: gate.promise });
      const opener = button(p, "Review evacuation");
      await Promise.all([p.waitForRequest("**/evacuations/review"), opener.press("Enter")]);
      await p.waitForFunction(() => document.activeElement.tagName !== "BUTTON");
      gate.resolve();
      const dialog = p.getByRole("dialog");
      const input = dialog.getByLabel("Type worker-03 to confirm");
      await input.waitFor();
      if (cancel === "Escape") await input.press("Escape");
      else await button(dialog, "Cancel").press("Enter");
      await dialog.waitFor({ state: "detached" });
      await p.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
      assert.ok(await opener.evaluate(el => el === document.activeElement));
      assert.equal(posts.length, 1);
    });
}

export default function register() {
  evacuationTests({ storageFixture, base: () => base });
}
