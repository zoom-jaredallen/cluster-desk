import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
const target = immutable({ namespace: "lab", kind: "Deployment", name: "fieldnotes", uid: "app", resourceVersion: "42" });
const reference = immutable({
  kind: "Secret",
  name: "db-access",
  state: "present",
  changedAt: "2026-12-26T14:32:00Z",
  uid: "secret",
  resourceVersion: "18",
});
const observedAt = "2026-12-26T14:35:00Z";
const button = (p, name) => p.getByRole("button", { name, exact: true });
const tab = (p, name) => p.getByRole("tab", { name, exact: true });
const consumers = immutable(["web", "fieldnotes", "worker", "archive", "scheduler"].map((name, i) => ({
  kind: i === 4 ? "CronJob" : "Deployment",
  name,
  uid: i === 1 ? "app" : name,
  resourceVersion: "42",
  state: ["updated", "restart", "restart", "manual", "future"][i],
  eligible: i === 1 || i === 2,
  startedAt: i === 0 ? "2026-12-26T14:33:00Z" : i < 3 ? "2026-12-26T14:09:00Z" : undefined,
  replicas: i === 3 ? 0 : 2,
  readyReplicas: i === 0 ? 2 : 0,
  uses: [
    {
      configuration: reference,
      source: i === 2 ? "subPath" : "envFrom",
      optional: false,
      effect: i === 4 ? "future" : "restart",
    },
  ],
})));
const paths = immutable(["api", "web"].map((id, i) => ({
  id,
  label: id + ".example.test",
  protocol: "HTTPS",
  health: i ? "ready" : "failed",
  reason: i ? "Endpoints ready" : "Port 8081 has no matching container",
  firstFailure: i ? undefined : "service",
  hops: [
    {
      kind: "dns",
      state: "unknown",
      evidence: "inferred",
      detail: "Expected address for " + id + ".example.test",
    },
    { kind: "tls", state: "observed", evidence: "observed", detail: "Certificate reference · wildcard-example" },
    { kind: "ingress", state: "ready", evidence: "observed", detail: "Traefik · /" },
    {
      kind: "service",
      state: i ? "ready" : "failed",
      evidence: "observed",
      detail: i ? "2 endpoints" : "Port mismatch",
    },
    {
      kind: "endpoint",
      state: i ? "ready" : "failed",
      evidence: "observed",
      detail: i ? "Two ready targets" : "No ready targets",
    },
    { kind: "policy", state: "unknown", evidence: "unknown", detail: "Client policy has not been verified" },
  ],
  checks: ["internal", "external"].map((location) => ({
    location,
    label: location === "internal" ? "ClusterIP · /health" : "HTTPS · /health",
    id: location,
    selection: id + "-approved",
  })),
})));
function intelligenceTests({ fixture, base }) {
  async function open(t, width = 1440, theme = "light") {
    const { page: p } = await fixture(t);
    const state = { p, posts: [], attempt: 0, windows: [], uid: "app", partial: false };
    await p.setViewportSize({ width, height: 900 });
    await p.emulateMedia({ colorScheme: theme });
    const respond = (url, json) => p.route("**/" + url, (r) => r.fulfill({ json }));
    await respond("workloads/deployments/fieldnotes", {
      ...target,
      containers: [{ name: "api", image: "web:1.8" }],
      actions: ["scale"],
      replicas: 2,
      revisions: [],
    });
    await respond("api/v1/session", {
      authenticated: true,
      mode: "managed",
      role: "administrator",
      username: "owner",
      allNamespaceAdmin: true,
      writable: true,
    });
    await respond("api/v1/capabilities*", { modules: ["workloads", "gitops"] });
    await respond("modules/workloads*", {
      module: "workloads",
      warnings: [],
      items: [{ ...target, fields: {}, status: "Failed", detail: "" }],
    });
    await p.route("**/lab/operations/**", (r) => {
      const req = r.request(),
        url = new URL(req.url()),
        q = url.searchParams,
        action = url.pathname.split("/").pop();
      const body = req.postDataJSON();
      if (body) state.posts.push(body);
      const send = (json) => r.fulfill({ json });
      if (action === "timeline") {
        state.windows.push(q.get("window"));
        return send({
          target: { ...target, uid: state.uid },
          health: "degraded",
          observedAt,
          reason: "Both API Pods failed readiness.",
          sources: [{ source: "Activity", state: "denied" }],
          window: q.get("window"),
          links: [{ view: "rollout", target }],
          firstFailure: { view: "logs", target: { ...target, name: "api-one", kind: "Pod", uid: "pod-one" } },
          observations: [
            "Readiness failed",
            "Image changed",
            "Secret changed in Cluster Desk",
            "Previous rollout ready",
          ].map((summary, i) => ({
            id: String(i),
            source: i === 2 ? "Configuration" : "Deployment",
            summary,
            target: i === 2 ? reference : target,
            observedAt,
            state: i === 3 ? "healthy" : i ? "change" : "failed",
            occurredAt: [observedAt, "2026-12-26T14:34:00Z", reference.changedAt, "2026-12-26T14:09:00Z"][i],
            links: i === 2 ? [{ view: "configuration", target: reference }] : [],
            changes: i === 1 ? [{ field: "image", before: "web:1.7", after: "web:1.8" }] : [],
          })),
        });
      }
      if (action === "config-consumers")
        return send({
          references: state.multi ? [{ ...reference, uid: "first", name: "another" }, reference] : [reference],
          reference:
            q.get("kind") === "Secret" ? { ...reference, uid: q.get("uid"), name: q.get("name") } : undefined,
          coverage: state.partial ? "partial" : "complete",
          warnings: [],
          observedAt,
          consumers: q.get("kind") === "Secret" ? consumers : [],
        });
      if (action === state.receipt?.requestId) return send(state.receipt);
      if (action === "review" || action === "apply") {
        if (action === "review") state.targets = body.targets;
        else state.attempt++;
        return send(
          (state.receipt = {
            reference,
            requestId: body.requestId,
            reviewId: action === "review" ? "review-key" : undefined,
            confirm: state.targets.length > 1 ? "lab" : state.targets[0].name,
            state: action === "review" ? "review" : state.attempt === 1 ? "partial" : "verified",
            steps: state.targets.map((target, i) => ({
              target,
              state: action === "review" ? "pending" : i === 0 || state.attempt > 1 ? "verified" : "pending",
            })),
          }),
        );
      }
      if (action === "route-diagnosis")
        return send({ root: target, observedAt, state: "complete", warnings: [], paths });
      if (action === "route-checks")
        return send({
          pathId: "api",
          location: body.vantage,
          vantage: body.vantage,
          observedAt,
          elapsedMs: 15,
          status: body.vantage === "external" ? "failed" : "passed",
          outcome: body.vantage === "external" ? "tls" : "response",
        });
      return r.fallback();
    });
    await respond("workload-publishing/fieldnotes?uid=app", {
      target,
      services: [
        {
          name: "api",
          namespace: "lab",
          uid: "svc",
          type: "ClusterIP",
          version: "5",
          clusterIP: "10.43.2.10",
          ready: 0,
          total: 2,
          known: true,
          warnings: [],
          ports: [{ name: "http", port: 80, target: "8081", protocol: "TCP" }],
          addresses: [],
        },
      ],
      ports: [{ name: "http", port: 80, target: "8080", protocol: "TCP" }],
      ingresses: [],
      warnings: [],
    });
    await p.goto(base() + "/#/workloads?namespace=lab&kind=Deployment");
    await button(p, "fieldnotes").click();
    await tab(p, "Health").waitFor();
    return state;
  }
  async function capture(p, name) {
    await p.mouse.move(1, 1);
    assert.equal(await p.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    if (process.env.DESK_SCREENSHOTS)
      await p.screenshot({ path: process.env.DESK_SCREENSHOTS + "/app-" + name + ".png", fullPage: true });
  }
  for (const [width, theme] of [
    [320, "light"],
    [390, "dark"],
    [1440, "light"],
    [2560, "dark"],
    [5120, "light"],
  ])
    test("M5-F11 health, timeline, identity " + width, async (t) => {
      const s = await open(t, width, theme),
        p = s.p;
      await p.getByText("Both API Pods failed readiness.").waitFor();
      await p.locator(".ai-reference").getByText("db-access", { exact: true }).waitFor();
      await capture(p, "health-" + width);
      if (width < 500) {
        const rows = await p.locator(".deployment-tabs [role=tab]").evaluateAll((buttons) => {
          const counts = new Map();
          for (const el of buttons) counts.set(el.offsetTop, (counts.get(el.offsetTop) || 0) + 1);
          return [...counts.values()];
        });
        assert.deepEqual(rows, [4, 4, 2]);
        for (const name of ["Recovery", "Resources"]) assert(await tab(p, name).isVisible());
        assert.equal(await p.locator(".deployment-tools").evaluate((el) => el.offsetHeight < 65), true);
      }
      assert.match(
        await p.getByRole("link", { name: "Read Pod logs" }).first().getAttribute("href"),
        /uid=pod-one/,
      );
      await p.getByLabel("Timeline window").selectOption("24h");
      await p.getByRole("button", { name: /Image changed/ }).click();
      await p.getByText("web:1.7").waitFor();
      await p.keyboard.press("Escape");
      await tab(p, "Timeline").click();
      await p
        .getByText(/Activity.*denied/)
        .first()
        .waitFor();
      s.uid = "replacement";
      await button(p, "Refresh health").click();
      await p
        .getByText(/identity changed/i)
        .first()
        .waitFor();
      assert.equal(s.windows.at(-1), "24h");
      assert.equal(s.posts.length, 0);
    });
  test("M5-F11-A Alerts to Deployment to UID-bound logs and back", async (t) => {
    const { p } = await open(t);
    await p.route("**/operations/incidents*", (r) =>
      r.fulfill({
        json: {
          observedAt,
          providerCoverage: "snapshot",
          items: [
            {
              fingerprint: "failure",
              source: "Workloads",
              rule: "readiness",
              severity: "warning",
              state: "active",
              lastObservedAt: observedAt,
              affected: target,
              reason: "Readiness failure",
              nextAction: "Inspect workload",
              recoveryLink: "",
            },
          ],
          sources: [{ source: "Workloads", state: "available" }],
        },
      }),
    );
    await p.route("**/operations/alerts/delivery*", (r) =>
      r.fulfill({ json: { state: "restricted", items: [], canSilence: false, truncated: false } }),
    );
    await p.route("**/logbook/targets?*", (r) => {
      const q = new URL(r.request().url()).searchParams;
      assert.deepEqual([q.get("namespace"), q.get("pod"), q.get("uid")], ["lab", "api-one", "pod-one"]);
      return r.fulfill({ json: { state: "stale", archive: "unavailable", pods: [] } });
    });
    await p.goto(base() + "/#/alerts?namespace=lab");
    await p.getByRole("link", { name: "Application health" }).first().click();
    await p.getByRole("link", { name: "Read Pod logs" }).click();
    await p.getByText("The linked Pod was replaced or removed.").waitFor();
    await p.goBack();
    await tab(p, "Health").waitFor();
    await p.goBack();
    await p.getByText("Readiness failure", { exact: true }).first().waitFor();
    assert.equal(new URL(p.url()).hash, "#/alerts?namespace=lab");
  });
  test("M5-F18 review, cancel and resume only the remaining consumers", async (t) => {
    const s = await open(t, 390, "dark"),
      p = s.p;
    await tab(p, "Configuration").click();
    await p
      .getByText(/Future Jobs/)
      .first()
      .waitFor();
    await p
      .getByText(/subPath/)
      .first()
      .waitFor();
    await p.getByLabel("Restart fieldnotes", { exact: true }).check();
    await p.getByLabel("Restart worker", { exact: true }).check();
    await capture(p, "config");
    await button(p, "Review restart").click();
    await button(p, "Cancel restart").click();
    assert.equal(s.attempt, 0);
    await button(p, "Review restart").click();
    await p.getByRole("textbox", { name: "Type lab to confirm the namespace" }).fill("lab");
    await button(p, "Restart selected").click();
    await button(p, "Retry remaining").click();
    await p.getByText(/All selected.*verified/).waitFor();
    assert.equal(s.posts.at(-1).requestId, s.posts.at(-2).requestId);
    assert.deepEqual(
      s.targets.map((x) => x.name),
      ["fieldnotes", "worker"],
    );
  });
  test("M5-F18-B follow a confirmed edit to the second reference and show partial visibility", async (t) => {
    const s = await open(t),
      p = s.p;
    s.multi = true;
    s.partial = true;
    await p.getByRole("button", { name: /Secret changed in Cluster Desk/ }).click();
    await button(p, "Review consumers · db-access").click();
    await p.getByText(/Partial visibility/).waitFor();
    assert.equal(await p.getByLabel("Configuration reference").inputValue(), "Secret/db-access");
    await p.getByText(/Changed in Cluster Desk ·/).waitFor();
    assert.ok(await p.getByText(/Latest Pod start/).count());
  });
  test("M5-F18-C reopen a partial receipt and request a fresh review for pending targets only", async (t) => {
    const s = await open(t),
      p = s.p;
    await tab(p, "Configuration").click();
    await p.getByLabel("Restart fieldnotes", { exact: true }).check();
    await p.getByLabel("Restart worker", { exact: true }).check();
    await button(p, "Review restart").click();
    await p.getByRole("textbox", { name: "Type lab to confirm the namespace" }).fill("lab");
    await button(p, "Restart selected").click();
    await button(p, "Retry remaining").waitFor();
    const requestId = s.receipt.requestId;
    await p.reload();
    await tab(p, "Configuration").click();
    await p.getByText("Find a restart receipt").click();
    await p.getByLabel("Request ID", { exact: true }).fill(requestId);
    await button(p, "Read receipt").click();
    await button(p, "Review remaining").click();
    await p.getByRole("textbox", { name: "Type worker to confirm the Deployment" }).fill("worker");
    assert.deepEqual(
      s.targets.map((t) => t.name),
      ["worker"],
    );
    assert.notEqual(s.receipt.requestId, requestId);
    await button(p, "Restart selected").click();
    await p.getByText(/All selected.*verified/).waitFor();
  });
  test("M5-F11-C preserves the interval across diagnosis and refresh after repair", async (t) => {
    const { p, windows } = await open(t);
    await p.getByLabel("Timeline window").selectOption("24h");
    await tab(p, "Network").click();
    await p.getByLabel("Request path").waitFor();
    await tab(p, "Health").click();
    await p.getByText("Both API Pods failed readiness.").waitFor();
    await button(p, "Refresh health").click();
    assert.equal(await p.getByLabel("Timeline window").inputValue(), "24h");
    assert.equal(windows.at(-1), "24h");
  });
  test("CD-BUG-0038 a missing selected path cannot redirect a check to its sibling", async (t) => {
    const { p, posts } = await open(t);
    await tab(p, "Network").click();
    const path = p.getByLabel("Request path");
    await path.selectOption("web");
    await path.selectOption("api");
    await p.getByText(paths[0].reason).waitFor();
    await p.route("**/lab/operations/route-diagnosis?*", r => r.fulfill({ json: {
      root: target, observedAt, state: "partial", warnings: [], paths: [paths[1]],
    } }));
    await button(p, "Refresh paths").click();
    await p.getByText(/Partial visibility/).waitFor();
    assert.equal(await path.inputValue(), "");
    await p.getByRole("status").filter({ hasText: /selected path is unavailable/ }).waitFor();
    assert.equal(await button(p, "Test internal").count(), 0);
    await capture(p, "missing-path");
    await path.selectOption("web");
    await p.getByText(paths[1].reason).waitFor();
    await button(p, "Test internal").waitFor();
    assert.deepEqual(posts, []);
  });
  test("CD-BUG-0039 header Refresh rereads Network and retires checks without replaying them", async (t) => {
    const { p, posts } = await open(t);
    await tab(p, "Network").click();
    await p.getByText("10.43.2.10", { exact: true }).waitFor();
    await p.getByLabel("Request path").selectOption("api");
    await button(p, "Test internal").click();
    await p.getByText(/Passed.*15 ms/).waitFor();
    await p.route("**/lab/operations/route-diagnosis?*", r => r.fulfill({ json: {
      root: target, observedAt, state: "complete", warnings: [],
      paths: [paths[1], { ...paths[0], reason: "No endpoints remain" }],
    } }));
    await p.route("**/workload-publishing/fieldnotes?uid=app", r => r.fulfill({ json: {
      target, services: [], ports: [], ingresses: [], warnings: ["No matching Services"],
    } }));
    const inventory = p.waitForResponse("**/modules/workloads*");
    await button(p.locator(".topbar"), "Refresh").click();
    await inventory;
    await p.getByText("No endpoints remain").waitFor({ timeout: 4000 });
    await p.getByText("No matches in the available results.").waitFor();
    assert.equal(await p.getByText(/Passed.*15 ms/).count(), 0);
    assert.equal(await p.getByLabel("Request path").inputValue(), "api");
    assert.equal(posts.length, 1);
    await capture(p, "refreshed-network");
  });
  async function timeline(t) {
    const { p } = await open(t);
    await p.getByText("Both API Pods failed readiness.").waitFor();
    await p.route("**/lab/operations/timeline?*", r => {
      const q = new URL(r.request().url()).searchParams;
      const older = q.has("continue");
      const pod = { ...target, name: "api-one", kind: "Pod", uid: "pod-one" };
      return r.fulfill({ json: {
        target, observedAt, health: "degraded", window: q.get("window"), reason: "Readiness failed",
        continue: older ? undefined : "page-two", sources: [],
        links: [
          { view: "certificate", target: { ...target, kind: "Certificate", name: "site-cert", uid: "cert-one" } },
          { view: "storage", target: { ...target, kind: "PersistentVolumeClaim", name: "site-data", uid: "claim-one" } },
        ],
        observations: [{
          id: older ? "first" : "last", target: pod, source: "Deployment", state: "failed",
          summary: older ? "Earlier failure" : "Latest failure", observedAt, occurredAt: observedAt,
          links: [{ view: "logs", target: pod, container: "api" }],
        }],
      } });
    });
    await tab(p, "Timeline").click();
    await button(p, "Refresh health").click();
    await p.getByText("Latest failure").waitFor();
    return p;
  }
  test("CD-BUG-0040 Timeline links name the certificate and claim in their scoped detail routes", async (t) => {
    const p = await timeline(t);
    const panel = p.locator(".ai-history");
    for (const [name, route, key, item, uid] of [
      ["Certificates", "certificates", "certificate", "site-cert", "cert-one"],
      ["Volumes and claims", "storage", "claim", "site-data", "claim-one"],
    ]) {
      const href = await panel.getByRole("link", { name, exact: true }).getAttribute("href");
      const [path, q] = href.split("?");
      assert.equal(path, "#/" + route);
      assert.deepEqual(Object.fromEntries(new URLSearchParams(q)), { namespace: "lab", scope: "lab", [key]: item, uid });
    }
    await capture(p, "timeline-links");
  });
  test("CD-A11Y-0003 keyboard paging announces the batch and focuses the timeline", async (t) => {
    const p = await timeline(t);
    const panel = p.locator(".ai-history");
    for (const [action, loaded, label] of [
      ["Older observations", "Earlier failure", "Older observations"],
      ["Latest observations", "Latest failure", "Latest observations"],
    ]) {
      await button(panel, action).press("Enter");
      await panel.getByText(loaded).waitFor();
      assert.equal(await panel.evaluate(el => el.contains(document.activeElement)), true);
      assert.match(await panel.getByRole("status").innerText(), new RegExp(label));
      await capture(p, loaded);
    }
  });
  test("CD-BUG-0041 Back from Pod logs returns to the same Timeline interval", async (t) => {
    const p = await timeline(t);
    await p.route("**/logbook/targets?*", r => r.fulfill({
      json: { state: "stale", archive: "unavailable", pods: [] },
    }));
    const interval = p.getByLabel("Timeline window");
    await interval.selectOption("24h");
    await p.getByText("Latest failure").click();
    await p.getByRole("link", { name: "Read Pod logs" }).click();
    await p.getByText("The linked Pod was replaced or removed.").waitFor();
    await p.goBack();
    await p.getByText("Latest failure").waitFor();
    assert.equal(await tab(p, "Timeline").getAttribute("aria-selected"), "true");
    assert.equal(await interval.inputValue(), "24h");
    await capture(p, "timeline-after-back");
  });
  test("CD-PERF-0001 leaving Network aborts a pending diagnostic", { timeout: 20000 }, async (t) => {
    const { p } = await open(t);
    await tab(p, "Network").click();
    const pending = Promise.withResolvers();
    await p.route("**/lab/operations/route-checks", r => pending.resolve(r));
    await button(p, "Test internal").click();
    const route = await pending.promise;
    try {
      await Promise.all([
        p.waitForEvent("requestfailed", { predicate: req => req === route.request(), timeout: 4000 }),
        tab(p, "Health").click(),
      ]);
      await p.getByText("Both API Pods failed readiness.").waitFor();
      await capture(p, "departed-network");
    } finally {
      await route.abort();
    }
  });
  test("M5-F12 inspect siblings and separate the two check locations", async (t) => {
    const s = await open(t),
      p = s.p;
    await tab(p, "Network").click();
    await p.getByText(/Port mismatch/).waitFor();
    await p.getByLabel("Request path").selectOption("web");
    await p
      .getByText(/2 endpoints/)
      .first()
      .waitFor();
    await p.getByLabel("Request path").selectOption("api");
    await capture(p, "route");
    assert.equal(s.posts.length, 0);
    await button(p, "Test internal").click();
    await p.getByText(/Passed.*15 ms/).waitFor();
    await button(p, "Test Ingress").click();
    await p.getByText(/Failed.*TLS/).waitFor();
    await p.getByText(/Passed.*15 ms/).waitFor();
    await p.getByText(/Test from outside the cluster/).waitFor();
    assert.deepEqual(
      s.posts.map((x) => x.selection),
      ["api-approved", "api-approved"],
    );
    await button(p, "Refresh paths").click();
    await button(p, "Test internal").waitFor();
    assert.equal(s.posts.length, 2);
  });
}

export default function register() {
  intelligenceTests({ fixture, base: () => base });
}
