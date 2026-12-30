import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const target = immutable({ name: "fieldnotes", namespace: "lab", kind: "Deployment", uid: "advice-app", resourceVersion: "42" });
const observedAt = "2026-12-27T12:00:00Z";
const action = (page, name) => page.getByRole("button", { name, exact: true });

function adviceTests({ fixture, base }) {
  async function open(t, options = {}) {
    const { page } = await fixture(t, { writable: options.writable ?? true });
    const state = { page, posts: [], windows: [], ...options };
    await page.setViewportSize({ width: options.width ?? 1440, height: 880 });
    await page.emulateMedia({ colorScheme: options.theme ?? "light" });
    const failures = [];
    page.on("console", message => {
      if (options.reject && message.location().url.endsWith("/resource-advice/apply") &&
          /Failed to load resource.*409/.test(message.text())) return;
      if (message.type() === "error") failures.push(message.location().url + " " + message.text());
    });
    page.on("requestfailed", request => {
      if (!request.failure()?.errorText.includes("ERR_ABORTED")) failures.push(request.url());
    });
    t.after(() => assert.deepEqual(failures, []));
    const serve = (path, json) => page.route("**/" + path, route => route.fulfill({ json }));
    await serve("api/v1/session", {
      authenticated: true, mode: "managed", role: "administrator", username: "owner", allNamespaceAdmin: true,
      writable: options.writable ?? true,
    });
    await serve("api/v1/capabilities*", { modules: ["workloads", "gitops"] });
    await serve("operations/timeline*", {
      target, observedAt, health: "healthy", reason: "Ready", sources: [], observations: [], links: [],
    });
    await serve("operations/config-consumers*", { coverage: "complete", observedAt, references: [], consumers: [], warnings: [] });
    await serve("modules/workloads*", {
      module: "workloads", warnings: [], items: [{ ...target, fields: {}, status: "Ready", detail: "" }],
    });
    await serve("workloads/deployments/fieldnotes", {
      ...target, containers: [{ name: "api", image: "web:1.8" }], actions: [], replicas: 2, revisions: [],
    });
    await page.route("**/operations/resource-advice**", async route => {
      const request = route.request();
      const url = new URL(request.url());
      const change = request.postDataJSON();
      if (!change) {
        const lookback = url.searchParams.get("window");
        state.windows.push(lookback);
        assert.equal(url.searchParams.get("uid"), target.uid);
        assert.equal(url.searchParams.get("name"), target.name);
        const gap = state.gap && lookback === "7d";
        const available = !state.providerState;
        const proposed = available && !gap && !state.applied;
        const cpu = {
          request: state.applied ? "250m" : "500m", requestedTotal: state.applied ? "500m" : "1",
          coverage: available ? (gap ? 0.89 : 1) : 0, samples: available ? (gap ? 89 : 100) : 0,
          expected: available ? 100 : 0, p95: 0.2, peak: 0.3,
          proposed: proposed ? "250m" : undefined, projectedDelta: proposed ? "-500m" : undefined,
        };
        const memory = {
          request: "768Mi", requestedTotal: "1536Mi", coverage: cpu.coverage, samples: cpu.samples,
          expected: cpu.expected, p95: 256 * 2 ** 20, peak: 400 * 2 ** 20,
          proposed: proposed ? "400Mi" : undefined, projectedDelta: proposed ? "-736Mi" : undefined,
        };
        const reasons = {
          disabled: "Prometheus history is disabled. Current requests are shown.",
          denied: "This session cannot read the shared history or the required rollout inventory.",
        };
        return route.fulfill({ json: {
          namespace: "lab", namespaceUID: "lab-uid", target: state.applied ? { ...target, resourceVersion: "43" } : target,
          window: lookback, observedAt, start: "2026-12-20T12:00:00Z", end: observedAt, stepSeconds: 1800,
          policy: "p95 × 1.25, rounded up to 10m CPU and 16 MiB memory.", owner: state.owner ?? "direct",
          state: state.providerState ?? (gap ? "partial" : "available"), rollout: state.applied ? "pending" : "ready",
          canReview: proposed && !state.owner, replicas: 2, readyReplicas: state.applied ? 1 : 2,
          reasons: reasons[state.providerState] ? [reasons[state.providerState]] : [],
          containers: [{ name: "api", cpu, memory, oom: false, throttled: false, riskCovered: available && !gap,
            reasons: gap ? ["At least 90% CPU and memory sample coverage is required."] : [] }],
          claims: available ? [{ name: "notes", state: "estimated", samples: 7, usedBytes: 2 ** 30,
            capacityBytes: 4 * 2 ** 30, earliestDays: 14, latestDays: 24 }] : [],
        } });
      }
      assert.equal(request.headers()["x-clusterdesk-request"], "1");
      const type = url.pathname.split("/").pop();
      state.posts.push({ type, change });
      if (type === "review" && options.gate) await options.gate;
      if (type === "apply" && options.reject)
        return route.fulfill({ status: 409, json: { message: "Review changed. Refresh advice and review again." } });
      const blocked = type === "review" && state.blocked;
      if (type === "apply") state.applied = true;
      return route.fulfill({ json: {
        target: { ...target, resourceVersion: state.applied ? "43" : "42" }, requestId: change.requestId, owner: "direct",
        reviewId: type === "review" && !blocked ? "review-id" : undefined,
        expiresAt: "2026-12-27T12:05:00Z", readyReplicas: state.applied ? 1 : 2,
        confirm: "fieldnotes", observedAt, state: blocked ? "blocked" : type === "apply" ? "pending" : "review",
        diff: [{ container: "api", resource: "cpu", previous: "500m", proposed: "250m", admitted: "250m" }],
        blockers: blocked ? ["HorizontalPodAutoscaler fieldnotes targets this Deployment."] : [],
        placement: { currentFit: 2, proposedFit: 2, replicas: 2, surge: 1, surgeFit: 1, state: "estimated" },
        recovery: "Keep the previous request values.",
      } });
    });
    await page.goto(base() + "/#/workloads?namespace=lab&kind=Deployment");
    await action(page, "fieldnotes").click();
    const resources = page.getByRole("tab", { name: "Resources", exact: true });
    await resources.waitFor();
    assert.deepEqual(state.windows, []);
    await resources.click();
    await page.getByRole("heading", { name: "Container requests" }).waitFor();
    return state;
  }

  for (const [width, theme] of [[390, "dark"], [1440, "light"]])
    test("M6-F19-A compares requests, history and claim growth " + width, async t => {
      const { page, windows } = await open(t, { width, theme });
      await page.getByText("250m", { exact: true }).waitFor();
      await page.getByText("400 MiB", { exact: true }).waitFor();
      await page.getByText("200m p95", { exact: true }).waitFor();
      await page.getByText("Decrease 500m", { exact: true }).waitFor();
      await page.getByText("Decrease 736 MiB", { exact: true }).waitFor();
      await page.getByText("Estimated exhaustion in 14–24 days", { exact: true }).waitFor();
      assert.deepEqual(windows, ["7d"]);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    });

  test("M6-F19-B suppresses gapped advice and reads the selected window", async t => {
    const { page, windows } = await open(t, { gap: true });
    await page.getByText(/89% coverage/).first().waitFor();
    assert.equal(await action(page, "Review requests").count(), 0);
    await page.getByLabel("History window").selectOption("30d");
    await page.getByText("250m", { exact: true }).waitFor();
    assert.deepEqual(windows, ["7d", "30d"]);
  });

  for (const providerState of ["disabled", "denied"])
    test("M6-F19-B preserves current requests when history is " + providerState, async t => {
      const { page, posts } = await open(t, { providerState });
      await page.getByText("500m", { exact: true }).waitFor();
      assert.equal(await action(page, "Review requests").count(), 0);
      assert.equal(await action(page, "Export request diff").count(), 0);
      assert.deepEqual(posts, []);
    });

  test("M6-F19-C respects a controller blocker", async t => {
    const { page, posts } = await open(t, { blocked: true, width: 390 });
    await page.getByRole("checkbox", { name: "Select api CPU request" }).check();
    const opener = action(page, "Review requests");
    await opener.click();
    await page.getByRole("dialog").getByRole("alert").getByText(/HorizontalPodAutoscaler/).waitFor();
    assert.equal(await action(page, "Apply requests").count(), 0);
    await page.keyboard.press("Escape");
    await opener.and(page.locator(":focus")).waitFor({ timeout: 3000 });
    assert.equal(await opener.evaluate(el => el === document.activeElement), true);
    assert.deepEqual(posts.map(p => p.type), ["review"]);
  });

  test("M6-F19-C reviews and applies only selected fields after confirmation", async t => {
    const { page, posts } = await open(t);
    await page.getByRole("checkbox", { name: "Select api CPU request" }).check();
    await action(page, "Review requests").click();
    const dialog = page.getByRole("dialog", { name: "Review resource requests" });
    await dialog.getByText("500m → 250m", { exact: true }).waitFor();
    await dialog.getByText("Scheduling estimate").waitFor();
    const confirmation = dialog.getByRole("textbox", { name: "Type fieldnotes to confirm" });
    await confirmation.fill("fieldnote");
    const apply = action(dialog, "Apply requests");
    assert.equal(await apply.isDisabled(), true);
    await confirmation.fill("fieldnotes");
    await apply.click();
    await page.getByRole("heading", { name: "Resource rollout pending" }).waitFor();
    assert.deepEqual(posts.map(p => p.type), ["review", "apply"]);
    assert.deepEqual(posts[1].change.changes, [{ container: "api", cpu: "250m" }]);
    assert.equal(posts[1].change.requestId, posts[0].change.requestId);
    assert.equal(posts[1].change.reviewId, "review-id");
    assert.equal(posts[1].change.confirm, "fieldnotes");
  });

  test("CD-BUG-0063 resource selection stays bound to the pending review", async t => {
    const gate = Promise.withResolvers();
    const { page, posts } = await open(t, { gate: gate.promise });
    const cpu = page.getByLabel("Select api CPU request");
    const memory = page.getByLabel("Select api Memory request");
    await cpu.check();
    try {
      await Promise.all([page.waitForRequest("**/resource-advice/review"), action(page, "Review requests").click()]);
      assert.ok(await cpu.isDisabled());
      assert.ok(await memory.isDisabled());
    } finally {
      gate.resolve();
    }
    await page.getByRole("dialog").getByText("api · CPU").waitFor();
    await action(page.getByRole("dialog"), "Cancel").click();
    await cpu.uncheck();
    await memory.check();
    await Promise.all([page.waitForRequest("**/resource-advice/review"), action(page, "Review requests").click()]);
    await page.getByRole("dialog").waitFor();
    assert.deepEqual(posts.map(p => p.change.changes), [[{ container: "api", cpu: "250m" }], [{ container: "api", memory: "400Mi" }]]);
  });

  test("CD-BUG-0064 resource conflicts retire consent and reacquire advice", async t => {
    const { page, posts, windows } = await open(t, { reject: true });
    const cpu = page.getByLabel("Select api CPU request");
    const confirm = page.getByLabel("Type fieldnotes to confirm");
    const apply = action(page, "Apply requests");
    await cpu.check();
    await action(page, "Review requests").click();
    await confirm.fill("fieldnotes");
    await apply.click();
    await page.getByRole("alert").filter({ hasText: "Review changed" }).waitFor();
    assert.equal(await apply.count(), 0);
    await cpu.waitFor();
    assert.deepEqual(windows, ["7d", "7d"]);
    assert.equal(await cpu.isChecked(), false);
    await cpu.check();
    await action(page, "Review requests").click();
    assert.equal(await confirm.inputValue(), "");
    assert.ok(await apply.isDisabled());
    assert.deepEqual(posts.map(p => p.type), ["review", "apply", "review"]);
    assert.notEqual(posts[0].change.requestId, posts[2].change.requestId);
  });
}

export default function register() {
  adviceTests({ fixture, base: () => base });
}
