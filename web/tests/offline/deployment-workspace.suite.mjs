import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const item = immutable({
  namespace: "lab", kind: "Deployment", name: "fieldnotes", uid: "original",
  status: "Ready", detail: "", fields: {},
});
const target = immutable({ kind: item.kind, name: item.name, uid: item.uid, resourceVersion: "5" });
const image = version => "registry.example/garden/fieldnotes:1." + version + "@sha256:" + version.repeat(64);
const source = immutable({
  name: item.name, namespace: item.namespace, uid: item.uid, state: "inspect", container: "web",
  containers: ["web", "worker"], ready: 3, desired: 3, before: image("7"),
  repository: "example/garden-config", branch: "main", base: "a".repeat(40),
  file: "apps/garden/fieldnotes.yaml", sourceUrl: "https://github.com/example/garden-config/blob/main/apps/garden/fieldnotes.yaml",
  kustomization: "garden", appliedRevision: "a".repeat(40),
});
const policy = immutable({
  identity: { kind: "HorizontalPodAutoscaler", name: item.name, resourceVersion: "7", uid: "hpa" },
  minReplicas: 2, maxReplicas: 8, targetCPU: 70, currentCPU: 64, currentReplicas: 3, desiredReplicas: 3,
  conditions: ["ScalingLimited False"], metrics: ["CPU"], events: ["SuccessfulRescale"],
});
const report = immutable({
  target, replicas: 3, metricsState: "available", eventsState: "available",
  observedAt: "2026-12-27T05:01:00Z", policies: [], actions: ["create"], warnings: [],
});
const button = (page, name) => page.getByRole("button", { name, exact: true });
const click = (page, name) => button(page, name).click();

async function checkLayout(page, name) {
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name);
  if (process.env.DESK_SCREENSHOTS) {
    await page.mouse.move(1, 1);
    await page.locator(".vm-tooltip").first().waitFor({ state: "hidden" });
    await page.screenshot({ path: process.env.DESK_SCREENSHOTS + "/" + name + ".png", fullPage: true });
  }
}

function deploymentWorkspaceTests({ fixture, base }) {
  const owner = immutable({ mode: "managed", role: "administrator", username: "owner", allNamespaceAdmin: true, writable: true });
  const scoped = immutable({ mode: "managed", role: "administrator", username: "scoped", writeNamespaces: ["lab"],
    writable: true, fluxReconcile: true });
  async function permissions(page, session, modules) {
    await page.route("**/api/v1/session", r => r.fulfill({ json: { authenticated: true, ...session } }));
    await page.route("**/api/v1/capabilities*", r => r.fulfill({ json: { modules } }));
  }
  async function open(t, width, { locked = false, session = owner, modules = ["workloads", "gitops"] } = {}) {
    const { page } = await fixture(t);
    await permissions(page, session, modules);
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: width < 500 ? "dark" : "light" });
    const state = { failed: false, reads: 0, desired: 3 };
    await page.route("**/api/v1/modules/workloads*", r =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }));
    await page.route("**/workloads/deployments/fieldnotes", r =>
      r.fulfill({ json: {
        ...item, actions: locked ? ["pause"] : ["scale"], containers: [{ name: "web", image: image("7") }],
        replicas: 3, revisions: [], reason: locked ? "An autoscaler owns these replicas." : "",
      } }));
    await page.route("**/operations/rollouts/lab/Deployment/fieldnotes", r => r.fulfill({ json: {
      workload: { ...item, health: state.failed ? "Failed" : state.desired ? "Ready" : "Scaled down",
        ready: state.failed ? 1 : state.desired, desired: state.desired },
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
    await button(page, "Autoscaling").waitFor();
    assert.equal(state.reads, 0);
    return { page, state };
  }

  for (const [persona, session, modules] of [
    ["namespace administrator", scoped, ["workloads", "gitops"]],
    ["cluster token", { mode: "cluster", writable: true }, ["workloads", "gitops"]],
    ["disabled GitOps", owner, ["workloads"]],
    ["read-only local session", { mode: "local", writable: false }, ["workloads", "gitops"]],
  ]) test("workload-proposal hides Git controls and preserves other Deployment tools for " + persona, async t => {
    const { page } = await open(t, 390, { session, modules });
    assert.equal(await button(page, "Propose change in Git").count(), 0);
    await button(page, "Network").waitFor();
    await click(page, "Autoscaling");
    await page.getByRole("heading", { name: "Autoscaling" }).waitFor();
    assert.equal(await page.getByRole("tab", { name: "Image" }).count(), 0);
    assert.equal(await page.getByRole("tab", { name: "Delivery" }).count(), 0);
    for (const name of ["View Git source", "Inspect image field", "Delivery record"])
      assert.equal(await button(page, name).count(), 0);
    await page.getByRole("tab", { name: "Network" }).waitFor();
    if (session.writable) await button(page, "Create autoscaler").waitFor();
    else assert.equal(await button(page, "Create autoscaler").count(), 0);
  });

  for (const [persona, session, modules, allowed] of [
    ["Git administrator without manual reconcile", owner, ["workloads", "gitops"], true],
    ["namespace administrator with manual reconcile", scoped, ["workloads", "gitops"], false],
    ["disabled Workloads", { ...owner, fluxReconcile: true }, ["gitops"], false],
  ]) test("workload-proposal checks the GitOps link for " + persona, async t => {
    const { page } = await fixture(t);
    await permissions(page, session, modules);
    await page.route("**/namespaces/lab/delivery/Kustomization/garden*", r => r.fulfill({ json: {
      item: { name: "garden", namespace: "lab", kind: "Kustomization", health: "ready", generation: 2 },
      dependencies: [], requestState: "none", reconcileAllowed: true, targetNamespace: "garden",
    } }));
    await page.goto(base() + "/#/gitops?namespace=lab&scope=lab&kind=Kustomization&name=garden");
    await page.getByRole("heading", { name: "garden", exact: true }).waitFor();
    const link = page.getByRole("link", { name: "Select a Deployment for a Git proposal" });
    assert.equal(await link.count(), allowed ? 1 : 0);
    if (allowed) assert.equal(await link.getAttribute("href"), "#/workloads?namespace=garden&kind=Deployment");
    assert.equal(await button(page, "Review reconcile").count(), session.fluxReconcile ? 1 : 0);
  });

  test("workload-proposal keeps a local zero replica change and observed scale-down explicit", async t => {
    const { page, state } = await open(t, 390, { session: { mode: "local", writable: true } });
    const review = { ...source, field: "replicas", before: "3", after: "0", state: "reviewed",
      requestId: "scalezero", reviewId: "zero" };
    await page.route("**/namespaces/lab/workload-proposals/**", r => {
      const body = r.request().postDataJSON();
      if (!body) return r.fulfill({ json: { ...review, state: "ready", merge: "merged",
        reconciliation: "applied", rollout: "scaled down", desired: 0, ready: 0, endpoints: "not-applicable",
        reason: "Flux applied the change and the Deployment scaled down to zero replicas." } });
      if (body.replicas === undefined) return r.fulfill({ json: { ...source, replicasAllowed: true } });
      assert.equal(body.replicas, 0);
      return r.fulfill({ json: body.reviewId ? { ...review, state: "draft" } : review });
    });
    await click(page, "Propose change in Git");
    await page.getByRole("combobox", { name: "Change", exact: true }).selectOption("replicas");
    await page.getByLabel("Proposed replicas").fill("0");
    await click(page, "Review change");
    await page.getByText("This stops all replicas.").waitFor();
    await click(page, "Create draft PR");
    await button(page, "Refresh delivery").waitFor();
    state.desired = 0;
    await click(page, "Refresh delivery");
    await page.getByText("Rollout verified").waitFor();
    await page.getByText(/scaled down to zero replicas/).waitFor();
    await page.getByText("0 of 0 Pods ready").waitFor();
    await page.getByText("0", { exact: true }).waitFor();
    await page.getByText("Scaled down", { exact: true }).first().waitFor();
    await checkLayout(page, "workload-proposal-zero");
  });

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

  for (const width of [320, 1440]) for (const theme of ["light", "dark"]) {
    for (const conflict of [false, true]) test(
      `CD-BUG-0017 ${conflict ? "late conflict" : "lost reply"} retains the partial proposal at ${width} ${theme}`,
      async t => {
        const { page } = await open(t, width);
        await page.emulateMedia({ colorScheme: theme });
        const review = {
          ...source, state: "reviewed", after: image("8"), field: "image", requestId: "receipt",
          draftBranch: "clusterdesk/workload-example", reviewId: "temporary-confirmation",
        };
        const attempts = [];
        await page.route("**/namespaces/lab/workload-proposals/**", route => {
          const request = route.request(), body = request.postDataJSON();
          if (request.url().endsWith("/review")) return route.fulfill({ json: body.image ? review : source });
          if (request.method() === "GET") {
            assert.ok(new URL(request.url()).pathname.endsWith("/receipt"));
            if (!request.url().endsWith("?recover=true"))
              return route.fulfill({ status: 404, json: { message: "No PR yet." } });
            return route.fulfill({ json: conflict ? { ...review, reviewId: undefined, reason: "Branch changed." } : review });
          }
          attempts.push(body);
          if (conflict) return route.fulfill({ status: 409, json: { message: "Branch moved." } });
          if (attempts.length === 1) return route.fulfill({ status: 502, json: { message: "Outcome unknown." } });
          return route.fulfill({ json: { ...review, state: "draft", reviewId: undefined } });
        });
        await click(page, "Propose change in Git");
        await page.getByLabel("Proposed image").fill(image("8"));
        await click(page, "Review change");
        await click(page, "Create draft PR");
        if (conflict) {
          await page.getByText("Review expired").waitFor();
          assert.equal(await button(page, "View last proposal").count(), 1);
        } else {
          await button(page, "Retry same request").waitFor();
        }
        assert.equal(await page.evaluate(() => sessionStorage.getItem("deployment-proposal/original")), "receipt");
        await page.reload();
        await click(page, "Propose change in Git");
        await click(page, "View last proposal");
        await page.getByText(review.draftBranch, { exact: true }).waitFor({ timeout: 3000 });
        assert.equal(attempts.length, 1);
        if (conflict) {
          assert.equal(await button(page, "Retry same request").count(), 0);
        } else {
          await click(page, "Retry same request");
          await button(page, "Refresh delivery").waitFor();
          assert.deepEqual(attempts, [attempts[0], attempts[0]]);
        }
      },
    );
  }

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

  test("CD-BUG-0097 the reviewed maximum governs both capacity and placement", async t => {
    const { page } = await open(t, 1440);
    const gate = Promise.withResolvers();
    await page.route("**/lab/autoscalers/review", async r => {
      await gate.promise;
      return r.fulfill({ json: { ...report, reviewToken: "abc", estimatedReplicas: 6 } });
    });
    await click(page, "Autoscaling");
    await click(page, "Create autoscaler");
    const max = page.getByLabel("Maximum replicas");
    await page.getByLabel("Minimum replicas").fill("2");
    await max.fill("8");
    await page.getByLabel("CPU target (%)").fill("70");
    try {
      await Promise.all([page.waitForRequest("**/autoscalers/review"), click(page, "Review policy")]);
      if (await max.isEditable()) await max.fill("3");
    } finally {
      gate.resolve();
    }
    const drawer = page.getByRole("dialog");
    await button(drawer, "Confirm creation").waitFor();
    assert.match(await drawer.innerText(), /6 of 8 replicas fit/);
    const href = await drawer.getByRole("link", { name: "Estimate placement at maximum replicas" }).getAttribute("href");
    assert.equal(new URLSearchParams(href.split("?")[1]).get("replicas"), "8");
  });

  test("CD-BUG-0100 shell refresh rechecks the visible autoscaler owner", async t => {
    const { page, state } = await open(t, 390);
    await click(page, "Autoscaling");
    await button(page, "Create autoscaler").waitFor();
    await page.route("**/namespaces/lab/autoscalers**", r => {
      state.reads++;
      return r.fulfill({ json: { ...report, policies: [policy], actions: [], warnings: ["Change this policy in Git."] } });
    });
    await click(page, "Refresh");
    await page.getByText("Change this policy in Git.").waitFor();
    assert.equal(state.reads, 2);
    assert.equal(await button(page, "Create autoscaler").count(), 0);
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
  async function network(t, width, reason = "") {
    const { page } = await open(t, width);
    const port = { name: "http", protocol: "TCP", port: 8080, target: "8080" };
    const ingress = { name: "front", uid: "route", className: "traefik", managed: false,
      rules: [{ host: "demo.example.test", path: "/", service: "web", port: 8080, pathType: "Prefix" }], tls: [] };
    const requests = [];
    const root = "**/namespaces/lab/";
    await page.route(root + "workload-publishing/fieldnotes?uid=original", r => r.fulfill({ json: {
      target: { kind: item.kind, name: item.name, uid: item.uid, version: "5", reason }, ports: [port],
      services: [{ namespace: "lab", name: "web", uid: "svc", version: "7", type: "ClusterIP",
        clusterIP: "10.0.0.1", ready: 3, total: 3, known: true, warnings: [], ports: [port], addresses: [] }],
      ingresses: [ingress], warnings: [],
    }}));
    await page.route(root + "ingress-options", r => r.fulfill({ json: {
      classes: [{ name: "traefik", default: true, controller: "traefik.io/ingress-controller" }],
      services: [{ name: "web", ports: [port] }], warnings: [], certificateEnabled: true,
    }}));
    for (const path of ["load-balancers", "ingresses"]) await page.route(root + path, r => {
      const body = r.request().postDataJSON();
      requests.push(body);
      return r.fulfill({ json: { token: "review", expires: Math.floor(Date.now()/1000)+300,
        ingress: { ...ingress, name: body.name, rules: [body] }, applied: !!body.token,
        manifest: "kind: Service", warnings: [] } });
    });
    await click(page, "Network");
    await page.getByText("3 of 3 ready", { exact: true }).waitFor();
    await page.getByText("demo.example.test/").waitFor();
    assert.equal(await button(page, "Withdraw Ingress").count(), 0);
    return { page, requests };
  }

  for (const width of [1440, 390]) test("workload-publishing reviews ports and binds an Ingress at " + width, async t => {
    const { page, requests } = await network(t, width);
    await checkLayout(page, "workload-publishing-" + width);
    await page.getByRole("button", { name: /LoadBalancer/ }).click();
    await click(page, "Create Service");
    assert.equal(await page.getByLabel("Exposure").inputValue(), "LoadBalancer");
    await click(page, "Cancel");
    await page.getByRole("button", { name: /NodePort/ }).click();
    await click(page, "Create Service");
    assert.equal(await page.getByLabel("Backend target").count(), 0);
    await click(page, "Add port");
    const second = page.getByRole("group", { name: "Port 2" });
    await second.getByLabel("Name").fill("dns");
    await second.getByLabel("Protocol").selectOption("UDP");
    await second.getByLabel("Service port").fill("53");
    await second.getByLabel("Target port").fill("5353");
    await click(page, "Review publication");
    await click(page, "Back");
    await page.getByLabel("Service port").first().fill("80");
    await click(page, "Review publication");
    await page.getByLabel("Confirm Service name").fill("fieldnotes-node");
    await click(page, "Apply publication");
    await page.getByText(/Service change accepted/).waitFor();
    assert.equal(requests.length, 3);
    assert.equal(requests[2].target.uid, "original");
    assert.equal(requests[2].type, "NodePort");
    assert.equal(requests[2].token, "review");
    assert.deepEqual(requests[2].ports.map(p => [p.protocol, p.port, p.target]), [["TCP",80,"8080"],["UDP",53,"5353"]]);
    await page.getByRole("button", { name: /ClusterIP/ }).click();
    await click(page, "Add Ingress");
    await page.getByLabel("Hostname", { exact: true }).fill("books.example.test");
    await page.getByLabel("Path", { exact: true }).fill("/books");
    await page.getByRole("combobox", { name: "TLS", exact: true }).selectOption("http");
    await click(page, "Review creation");
    await page.getByLabel("Confirm Ingress name").waitFor();
    const route = requests.at(-1);
    assert.deepEqual([route.host, route.path, route.port, route.serviceUID], ["books.example.test", "/books", 8080, "svc"]);
    assert.deepEqual([route.deploymentName, route.deploymentUID, route.serviceVersion], ["fieldnotes","original","7"]);
    await page.getByLabel("Confirm Ingress name").fill(route.name);
    await click(page, "Create ingress");
    await page.getByText("Ingress accepted. Verify the host and route.").waitFor();
    assert.deepEqual(requests.at(-1), { ...route, token: "review", expires: requests.at(-1).expires, confirmName: route.name });
  });

  test("workload-publishing preserves the private Service after a rejected TLS route at 200% zoom equivalent", async t => {
    const { page, requests } = await network(t, 640);
    await page.setViewportSize({ width: 640, height: 450 });
    let checks = 0;
    await page.route("**/namespaces/lab/ingresses", r => {
      const body = r.request().postDataJSON();
      assert.equal(body.secret, "web-tls");
      assert.equal(body.className, "traefik");
      assert.equal(body.pathType, "Exact");
      assert.equal(body.serviceUID, "svc");
      checks++;
      return r.fulfill({ status: 409, json: {message: "The Service changed. Select it again."} });
    });
    await click(page, "Add Ingress");
    await page.getByLabel("Hostname", {exact:true}).fill("books.example.test");
    await page.getByRole("combobox", {name:"Path type"}).selectOption("Exact");
    await page.getByRole("combobox", {name:"TLS", exact:true}).selectOption("secret");
    await page.getByLabel("TLS Secret name").fill("web-tls");
    await checkLayout(page, "workload-publishing-zoom");
    await click(page, "Review creation");
    await page.getByText("The Service changed. Select it again.").waitFor();
    await click(page, "Cancel");
    await page.getByText("3 of 3 ready", {exact:true}).waitFor();
    assert.equal(checks, 1);
    assert.deepEqual(requests, []);
  });

  test("workload-publishing keeps source-managed Deployments inspectable at 320px", async t => {
    const { page, requests } = await network(t, 320, "Change networking at its source.");
    await page.getByText("Change networking at its source.").waitFor();
    await checkLayout(page, "workload-publishing-restricted");
    for (const name of ["Add Ingress","Create Service","Edit Service"]) assert.equal(await button(page,name).count(),0);
    assert.deepEqual(requests, []);
  });
}

export default function register() {
  deploymentWorkspaceTests({ fixture, base: () => base });
}
