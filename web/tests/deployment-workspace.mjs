import assert from "node:assert/strict";
import { test } from "node:test";

const item = {
  namespace: "lab", kind: "Deployment", name: "fieldnotes", uid: "original",
  status: "Ready", detail: "", fields: {},
};
const target = { kind: item.kind, name: item.name, uid: item.uid, resourceVersion: "5" };
const image = version => "registry.example/garden/fieldnotes:1." + version + "@sha256:" + version.repeat(64);
const source = {
  name: item.name, namespace: item.namespace, uid: item.uid, state: "inspect", container: "web",
  containers: ["web", "worker"], ready: 3, desired: 3, before: image("7"),
  repository: "example/garden-config", branch: "main", base: "a".repeat(40),
  file: "apps/garden/fieldnotes.yaml", sourceUrl: "https://github.com/example/garden-config/blob/main/apps/garden/fieldnotes.yaml",
  kustomization: "garden", appliedRevision: "a".repeat(40),
};
const policy = {
  identity: { kind: "HorizontalPodAutoscaler", name: item.name, resourceVersion: "7", uid: "hpa" },
  minReplicas: 2, maxReplicas: 8, targetCPU: 70, currentCPU: 64, currentReplicas: 3, desiredReplicas: 3,
  conditions: ["ScalingLimited False"], metrics: ["CPU"], events: ["SuccessfulRescale"],
};
const report = {
  target, replicas: 3, metricsState: "available", eventsState: "available",
  observedAt: "2026-12-27T05:01:00Z", policies: [], actions: ["create"], warnings: [],
};
const button = (page, name) => page.getByRole("button", { name, exact: true });
const click = (page, name) => button(page, name).click();

async function checkLayout(page, name) {
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name);
  if (process.env.DESK_SCREENSHOTS) {
    await page.screenshot({ path: process.env.DESK_SCREENSHOTS + "/" + name + ".png", fullPage: true });
  }
}

export function deploymentWorkspaceTests({ fixture, access, base }) {
  async function open(t, width, { locked = false } = {}) {
    const { page } = await fixture(t);
    await access(page, "administrator");
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: width < 500 ? "dark" : "light" });
    const state = { failed: false, reads: 0 };
    await page.route("**/api/v1/modules/workloads*", r =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }));
    await page.route("**/workloads/deployments/fieldnotes", r =>
      r.fulfill({ json: {
        ...item, actions: locked ? ["pause"] : ["scale"], containers: [{ name: "web", image: image("7") }],
        replicas: 3, revisions: [], reason: locked ? "An autoscaler owns these replicas." : "",
      } }));
    await page.route("**/operations/rollouts/lab/Deployment/fieldnotes", r => r.fulfill({ json: {
      workload: { ...item, health: state.failed ? "Failed" : "Ready", ready: state.failed ? 1 : 3, desired: 3 },
      podState: "available", pods: state.failed
        ? [{ name: "fieldnotes-one", uid: "pod", signal: "Readiness failed", phase: "Running", restarts: 3 }]
        : [],
    } }));
    await page.route("**/namespaces/lab/autoscalers?deployment=fieldnotes", r => {
      state.reads++;
      return r.fulfill({ json: report });
    });
    await page.goto(base() + "/#/workloads?namespace=lab&kind=Deployment");
    await click(page, item.name);
    await button(page, "Propose change in Git").waitFor();
    assert.equal(state.reads, 0);
    return { page, state };
  }

  for (const width of [1440, 390]) test("workload-proposal compares, tracks, and reviews a failed rollout at " + width, async t => {
    const { page, state } = await open(t, width);
    let status = "draft";
    const requests = [];
    await page.route("**/namespaces/lab/workload-proposals/**", r => {
      const body = r.request().postDataJSON();
      if (body) requests.push(body);
      const review = { ...source, state: "reviewed", after: image("8"), field: "image", requestId: "one", reviewId: "abc" };
      if (r.request().url().endsWith("/review")) {
        if (body.reverseOf) return r.fulfill({ json: {
          ...review, before: review.after, after: review.before, requestId: "two", ready: 1,
        } });
        return r.fulfill({ json: body.image ? review : source });
      }
      return r.fulfill({ json: {
        ...review, state: status, canReverse: status !== "draft", checks: "success",
        merge: status === "draft" ? "open" : "merged", reconciliation: status === "draft" ? "pending" : "applied",
        rollout: state.failed ? "failed" : "ready", endpoints: state.failed ? "unknown" : "ready",
        pullUrl: "https://github.com/example/garden-config/pull/4",
      } });
    });
    await click(page, "Propose change in Git");
    await page.getByLabel("Proposed image").fill(image("8"));
    assert.equal(await page.getByRole("link", { name: source.file }).getAttribute("href"), source.sourceUrl);
    await checkLayout(page, "workload-proposal-" + width);
    await button(page, "Review change").press("Enter");
    await button(page, "Create draft PR").waitFor();
    await page.getByText("spec.template.spec.containers[web].image").waitFor();
    await checkLayout(page, "workload-proposal-review-" + width);
    await button(page, "Create draft PR").press("Enter");
    await button(page, "Refresh delivery").waitFor();
    assert.deepEqual(requests[2], { ...requests[1], reviewId: "abc", requestId: "one" });
    assert.deepEqual(requests[1], { name: item.name, uid: item.uid, container: "web", image: image("8") });
    state.failed = true;
    status = "merged";
    await click(page, "Refresh delivery");
    await button(page, "Propose revert").waitFor();
    await click(page, "Inspect failed Pods");
    await page.getByText("Readiness failed").waitFor();
    await click(page, "Propose revert");
    await page.getByText("Review revert").waitFor();
    assert.deepEqual(requests.at(-1), { name: item.name, uid: item.uid, reverseOf: "one" });
    await page.getByText("1 of 3 Pods ready").waitFor();
    await checkLayout(page, "workload-proposal-reverse-" + width);
    await click(page, "Back");
    state.failed = false;
    status = "ready";
    await click(page, "Refresh delivery");
    await page.getByText("Rollout verified").waitFor();
    assert.equal(await button(page, "Propose revert").count(), 0);
    await click(page, "View Deployment");
    await button(page, "Autoscaling").waitFor();
    assert.equal(new URLSearchParams(page.url().split("?")[1]).get("kind"), "Deployment");
  });

  test("workload-proposal expires a stale review and checks GitHub before resuming the same request", async t => {
    const { page } = await open(t, 1024);
    let reviews = 0;
    const attempts = [];
    await page.route("**/namespaces/lab/workload-proposals/**", r => {
      const request = r.request(), body = request.postDataJSON();
      if (request.url().endsWith("/review")) return r.fulfill({ json: body.image ? {
        ...source, state: "reviewed", after: body.image, field: "image", requestId: "request" + ++reviews, reviewId: "abc",
      } : source });
      if (request.method() === "GET") {
        attempts.push("lookup");
        return r.fulfill({ status: 404, json: { message: "No PR yet." } });
      }
      attempts.push(body);
      if (attempts.length === 1) return r.fulfill({ status: 409, json: { message: "Branch moved." } });
      if (attempts.length === 2) return r.fulfill({ status: 502, json: { message: "Outcome unknown." } });
      return r.fulfill({ json: { ...source, requestId: body.requestId, state: "draft" } });
    });
    await click(page, "Propose change in Git");
    await page.getByLabel("Proposed image").fill(image("8"));
    await click(page, "Review change");
    await click(page, "Create draft PR");
    await page.getByText("Review expired").waitFor();
    assert.equal(await button(page, "Create draft PR").count(), 0);
    await click(page, "Refresh source");
    assert.equal(await page.getByLabel("Proposed image").inputValue(), image("8"));
    await click(page, "Review change");
    await click(page, "Create draft PR");
    await button(page, "Retry same request").waitFor();
    assert.equal(attempts[2], "lookup");
    await click(page, "Retry same request");
    await button(page, "Refresh delivery").waitFor();
    assert.deepEqual(attempts[1], attempts[3]);
    assert.notEqual(attempts[0].requestId, attempts[1].requestId);
  });

  for (const width of [1440, 320]) test("horizontal-scaling reviews independent CPU changes, removal and recovery at " + width, async t => {
    const { page } = await open(t, width);
    let current;
    const writes = [];
    const observations = () => current ? {
      ...report, actions: ["edit", "remove"], policies: [current], estimatedReplicas: 6,
      warnings: ["Manual scaling is locked while an autoscaler owns replicas."],
    } : report;
    await page.route("**/namespaces/lab/autoscalers**", r => {
      const request = r.request();
      if (request.method() === "GET") return r.fulfill({ json: observations() });
      const body = request.postDataJSON();
      writes.push(body);
      if (request.url().endsWith("/review")) return r.fulfill({ json: {
        ...observations(), reviewToken: "abc", estimatedReplicas: 6,
      } });
      const previous = current;
      current = body.action === "remove" ? undefined : { ...policy, targetCPU: body.targetCPU };
      return r.fulfill({ json: { ...observations(), previous } });
    });
    await click(page, "Autoscaling");
    await click(page, "Create autoscaler");
    await page.getByLabel("Minimum replicas").fill("2");
    await page.getByLabel("Maximum replicas").fill("1");
    await page.getByLabel("CPU target (%)").fill("70");
    await click(page, "Review policy");
    await page.getByText("Maximum replicas must be at least the minimum.").waitFor();
    assert.equal(writes.length, 0);
    await page.getByLabel("Maximum replicas").fill("8");
    await click(page, "Review policy");
    await page.getByRole("dialog").getByText("6 of 8 replicas fit").waitFor();
    await checkLayout(page, "horizontal-scaling-review-" + width);
    await click(page, "Confirm creation");
    await button(page, "Edit autoscaler").waitFor();
    assert.deepEqual(writes[0], { action: "create", target, minReplicas: 2, maxReplicas: 8, targetCPU: 70 });
    assert.deepEqual(writes[1], { ...writes[0], reviewToken: "abc" });
    await page.getByText("ScalingLimited False").waitFor();
    await checkLayout(page, "horizontal-scaling-" + width);
    await click(page, "Edit autoscaler");
    await page.getByLabel("CPU target (%)").fill("75");
    await click(page, "Review policy");
    await click(page, "Confirm changes");
    await page.getByText("64% / 75%").waitFor();
    assert.deepEqual(writes[3], { ...writes[1], action: "edit", policy: policy.identity, targetCPU: 75 });
    await click(page, "Remove autoscaler");
    await page.getByText(/keeps its replica count/).waitFor();
    await click(page, "Review policy");
    await click(page, "Confirm removal");
    await button(page, "Back to manual scaling").waitFor();
    assert.deepEqual(writes[5], { action: "remove", target, policy: policy.identity, reviewToken: "abc" });
    await click(page, "Review previous settings");
    assert.equal(await page.getByLabel("CPU target (%)").inputValue(), "75");
    assert.equal(writes.length, 6);
  });

  test("horizontal-scaling keeps unrelated actions available and refuses unverified ownership", async t => {
    const { page } = await open(t, 390, { locked: true });
    await page.getByText("An autoscaler owns these replicas.").waitFor();
    assert.equal(await button(page, "Scale").count(), 0);
    await button(page, "Pause rollout").waitFor();
    await page.route("**/namespaces/lab/autoscalers**", r =>
      r.fulfill({ status: 403, json: { message: "Policy access denied." } }));
    await click(page, "Autoscaling");
    await page.getByText(/Scaling ownership is unverified/).waitFor();
    assert.equal(await button(page, "Create autoscaler").count(), 0);
    assert.equal(await button(page, "Edit autoscaler").count(), 0);
  });

  test("workload-proposal drops replica editing when a policy takes ownership", async t => {
    const { page } = await open(t, 390);
    let allowed = true;
    await page.route("**/namespaces/lab/workload-proposals/review", r => {
      const body = r.request().postDataJSON();
      if (body.replicas != null) {
        assert.deepEqual(body, { name: item.name, uid: item.uid, replicas: 5 });
        allowed = false;
        return r.fulfill({ json: { ...source, state: "excluded", reason: "An autoscaler owns these replicas." } });
      }
      return r.fulfill({ json: { ...source, replicasAllowed: allowed } });
    });
    await click(page, "Propose change in Git");
    const change = page.getByRole("combobox", { name: "Change", exact: true });
    await change.selectOption("replicas");
    await page.getByLabel("Proposed replicas").fill("5");
    await click(page, "Review change");
    await page.getByText("An autoscaler owns these replicas.").waitFor();
    await click(page, "Refresh source");
    await page.getByLabel("Proposed image").waitFor();
    assert.equal(await change.count(), 0);
    assert.equal(await button(page, "Create draft PR").count(), 0);
  });

  test("horizontal-scaling requires a fresh read after a stale policy review", async t => {
    const { page } = await open(t, 390);
    let writes = 0;
    await page.route("**/namespaces/lab/autoscalers**", r => {
      const request = r.request();
      if (request.url().endsWith("/apply")) {
        writes++;
        return r.fulfill({ status: 409, json: { message: "Policy owner changed." } });
      }
      return r.fulfill({ json: {
        ...report, policies: [policy], actions: writes ? [] : ["edit"],
        warnings: writes ? ["Change this policy in Git."] : [],
        ...(request.method() === "POST" && { reviewToken: "abc" }),
      } });
    });
    await click(page, "Autoscaling");
    await click(page, "Edit autoscaler");
    await page.getByLabel("CPU target (%)").fill("75");
    await click(page, "Review policy");
    await click(page, "Confirm changes");
    const drawer = page.getByRole("dialog");
    await drawer.getByText("Policy owner changed.").waitFor();
    assert.equal(await button(drawer, "Confirm changes").count(), 0);
    await click(drawer, "Refresh policy");
    await page.getByText("Change this policy in Git.").waitFor();
    assert.equal(await button(page, "Edit autoscaler").count(), 0);
    assert.equal(writes, 1);
  });
}
