import { immutable } from "../fixtures/immutable.mjs";
import { base, newContext } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

function inboxTests(newContext, base) {
  const scope = "qa";
  const alternateScope = "qa-alt";
  const observed = "2026-12-26T12:00:00Z";
  const alert = immutable({
    fingerprint: "qa-worker-one", namespace: scope, pod: "worker-one", uid: "one",
    rule: "DeskPodRestarts", severity: "warning", startsAt: observed,
    canSilence: true, silenced: false, receiver: "qa-inbox",
  });
  const other = immutable({ ...alert, fingerprint: "qa-worker-two", pod: "worker-two", uid: "two" });
  const otherNamespace = immutable({ ...alert, fingerprint: "qa-alt-worker", namespace: alternateScope, pod: "worker-alt", uid: "alt" });
  const requestBody = immutable({ reviewId: "qa-review", confirm: alert.rule });
  const silencePaths = immutable(["/api/v1/operations/alerts/silences/review", "/api/v1/operations/alerts/silences/apply", "/api/v1/operations/alerts/silences/receipt"]);
  const button = (root, name) => root.getByRole("button", { name, exact: true });
  const acceptedStatus = (page) => page.getByText(/Alertmanager accepted the silence/);
  const deliveries = (rows) => ({ state: "available", canSilence: true, items: rows, truncated: false });
  const confirmed = immutable({ ...alert, silenced: true, canSilence: false });
  const incidents = (namespace, reason) => ({
    observedAt: observed, providerCoverage: "snapshot", sources: [{ source: "Pods", state: "available", namespace }],
    items: reason ? [{
      fingerprint: namespace + "-pending", source: "Pods", rule: "pod-pending",
      severity: "warning", state: "active", lastObservedAt: observed,
      affected: { cluster: "local", group: "", version: "v1", kind: "Pod",
        name: "queued", namespace, uid: namespace + "-uid", resourceVersion: "1" },
      reason, nextAction: "Check pod diagnostics", recoveryLink: "",
    }] : [],
  });

  async function fixture(t, { apply, delivery, local = (route) => route.fulfill({ json: incidents(scope) }) }) {
    let accepted;
    const context = await newContext(t, {
      viewport: { width: 320, height: 640 }, colorScheme: "dark", hasTouch: true,
      reducedMotion: "reduce", serviceWorkers: "block",
    });
    const errors = [];
    const posted = [];
    let reads = 0;
    t.after(async () => {
      assert.deepEqual(errors, [], "Unexpected fixture request or page error");
    });
    await context.route("**/*", (route) => {
      const request = route.request();
      const url = new URL(request.url());
      if (url.origin !== base()) {
        errors.push("External request: " + url.origin);
        return route.abort();
      }
      if (!url.pathname.startsWith("/api/v1/")) return route.continue();
      const path = url.pathname;
      const send = (json) => route.fulfill({ json });
      if (request.method() === "POST" && silencePaths.includes(path)) {
        const body = request.postDataJSON();
        posted.push({ path, body });
        if (path.endsWith("/review")) {
          // A full run can take longer than the silence itself before reaching this test.
          const started = Date.now();
          const review = {
            state: "review", reviewId: requestBody.reviewId, rule: alert.rule, namespace: scope,
            pod: alert.pod, uid: alert.uid, expiresAt: new Date(started + 120_000).toISOString(),
            endsAt: new Date(started + body.minutes * 60_000).toISOString(),
          };
          accepted = { ...review, state: "accepted", silenceId: "qa-silence" };
          return send(review);
        }
        return apply(route, posted.length - 1, accepted);
      }
      if (request.method() === "GET") {
        switch (path) {
          case "/api/v1/session":
            return send({
              mode: "managed", authenticated: true, writable: true, username: "qa-admin",
              role: "administrator", allNamespaceAdmin: true, writeNamespaces: [scope, alternateScope],
            });
          case "/api/v1/capabilities":
            return send({ modules: ["workloads"], features: ["workloads"] });
          case "/api/v1/operations/incidents":
            return local(route, url.searchParams.get("namespace"));
          case "/api/v1/operations/alerts/delivery":
            return delivery(route, ++reads);
          case "/api/v1/events":
            return route.fulfill({ status: 204 });
          case "/api/v1/inventory":
            return send({ nodes: [], disks: [], vms: [], warnings: [] });
          case "/api/v1/desk/workspaces":
          case "/api/v1/managed-namespaces":
            return send({ items: [] });
        }
      }
      errors.push(request.method() + " " + path);
      return route.fulfill({ status: 404, json: { message: "Unmatched QA fixture request" } });
    });
    const page = await context.newPage();
    page.setDefaultTimeout(3500);
    page.on("pageerror", (error) => errors.push(error.message));
    await page.goto(base() + "/#/alerts?namespace=" + scope);
    const panel = page.getByRole("region", { name: "Notification delivery" });
    const row = (pod) => panel.locator(".alert-delivery-row").filter({ hasText: scope + "/" + pod });
    const launcher = (pod = alert.pod) => button(row(pod), "Silence");
    const dialog = page.getByRole("dialog", { name: "Silence pod alert" });
    const applies = () => posted.filter(({ path }) => path.endsWith("/apply")).map(({ body }) => body);
    await launcher().waitFor();
    return { page, panel, row, launcher, dialog, posted, applies };
  }

  async function prepare(f) {
    await f.launcher().press("Enter");
    await button(f.dialog, "Review silence").press("Enter");
    const confirm = button(f.dialog, "Confirm silence");
    await confirm.waitFor();
    assert.equal(await confirm.isDisabled(), true);
    assert.ok(await f.dialog.getByText(scope + "/" + alert.pod, { exact: true }).isVisible());
    await f.dialog.getByLabel("Type " + alert.rule + " to confirm").fill(alert.rule);
    assert.deepEqual(f.posted, [{
      path: silencePaths[0], body: { fingerprint: alert.fingerprint, reason: "maintenance", minutes: 5 },
    }]);
    assert.equal(await confirm.isEnabled(), true);
    return confirm;
  }

  test("CD-BUG-0024 a lost confirmation response tells the operator to check the existing receipt", async (t) => {
    let simulatedAcceptance;
    const f = await fixture(t, {
      delivery: (route, n) => route.fulfill({ json: deliveries(n === 1 ? [alert, other] : [confirmed, other]) }),
      apply: (route, n, accepted) => {
        if (n === 1) {
          simulatedAcceptance = accepted;
          return route.abort("failed");
        }
        return route.fulfill({ json: simulatedAcceptance });
      },
    });
    await (await prepare(f)).press("Enter");
    const alertMessage = f.dialog.getByRole("alert");
    await alertMessage.waitFor();

    const receipt = button(f.dialog, "Check receipt");
    const recoveryOffered = await receipt.isVisible();
    await alertMessage.scrollIntoViewIfNeeded();
    assert.ok(recoveryOffered);
    await receipt.press("Enter");
    await acceptedStatus(f.page).waitFor();
    assert.deepEqual(f.applies(), [requestBody]);
    assert.deepEqual(f.posted.at(-1), { path: silencePaths[2], body: requestBody });
  });

  const available = (route) => route.fulfill({json: deliveries([alert])});

  test("CD-BUG-0092 receipt inspection must never submit a lost request", async t => {
    const f = await fixture(t, {
      delivery: available,
      apply: (route, n, result) => n === 1 ? route.abort("failed")
        : route.fulfill({json: {...result, state: "not-submitted", silenceId: undefined}}),
    });
    await (await prepare(f)).click();
    await button(f.dialog, "Check receipt").click();
    assert.deepEqual(f.applies(), [requestBody]);
    assert.equal(f.posted.at(-1).path, silencePaths[2]);
    await f.dialog.getByText(/not submitted/i).waitFor();
    assert.equal(await button(f.dialog, "Confirm silence").count(), 0);
  });

  for (const lost of [false, true]) test("CD-BUG-0094 conflict retires " + (lost ? "receipt" : "confirmation"), async t => {
    const f = await fixture(t, {
      delivery: available,
      apply: (route, n) => lost && n === 1 ? route.abort("failed")
        : route.fulfill({status:409,json:{message:"The alert or review changed. Refresh before reviewing again."}}),
    });
    await (await prepare(f)).click();
    if (lost) await button(f.dialog, "Check receipt").click();
    await f.dialog.getByText(/The alert or review changed/).waitFor();
    assert.equal(await f.dialog.getByRole("button",{name:/Confirm silence|Check receipt/}).count(), 0);
    assert.deepEqual(f.applies(), [requestBody]);
  });

  test("CD-BUG-0095 expired silence retires before submission", async t => {
    const f = await fixture(t, {delivery:available, apply:route=>route.abort()});
    await f.page.clock.install({time:new Date()});
    const confirm = await prepare(f);
    await f.page.clock.fastForward(125000);
    if (await confirm.isVisible() && await confirm.isEnabled()) await confirm.click();
    assert.deepEqual(f.applies(), []);
    await f.dialog.getByText(/review expired/i).waitFor();
  });

  test("CD-BUG-0096 a pending confirmation cannot be dismissed", async t => {
    const gate = Promise.withResolvers();
    try {
      const f = await fixture(t, {delivery: available, apply: async (route, n, result) => {
        await gate.promise;
        await route.fulfill({json:result});
      }});
      const confirm = await prepare(f);
      await Promise.all([f.page.waitForRequest("**/silences/apply"), confirm.click()]);
      assert.ok(await button(f.dialog, "Cancel").isDisabled());
      await f.page.keyboard.press("Escape");
      assert.ok(await f.dialog.isVisible());
      gate.resolve();
      await acceptedStatus(f.page).waitFor();
    } finally {gate.resolve();}
  });

  test("CD-BUG-0093 Activity respects the provider outcome on HTTP 200", async t => {
    const f = await fixture(t, {delivery: available});
    const row = {actor:"local", resource:"worker", namespace:scope, status:200, time:observed};
    await f.page.route("**/api/v1/activity?*", route => route.fulfill({json:{items:
      ["uncertain","accepted","not-submitted"].map((state, i)=>({...row,requestId:state,
        action:"POST "+silencePaths[i===0?1:2]+"/"+state}))}}));
    await f.page.goto(base()+"/#/activity?namespace="+scope);
    await f.page.locator(".activity-list li").first().waitFor();
    assert.deepEqual(await f.page.locator(".activity-list .status").allTextContents(),["Interrupted","Accepted","Not submitted"]);
    await f.page.getByLabel("Filter outcome").selectOption("Interrupted");
    assert.equal(await f.page.locator(".activity-list li").count(),1);
  });

  test("CD-BUG-0025 accepted silence suppresses duplicate action while provider confirmation is pending", async (t) => {
    const release = Promise.withResolvers();
    let f;
    try {
      f = await fixture(t, {
        delivery: async (route, n) => {
          if (n > 1) {
            await release.promise;
          }
          return route.fulfill({ json: deliveries(n === 1 ? [alert, other] : [confirmed, other]) });
        },
        apply: (route, _n, accepted) => route.fulfill({ json: accepted }),
      });
      const confirm = await prepare(f);
      await Promise.all([
        f.page.waitForRequest("**/operations/alerts/delivery"),
        confirm.press("Enter"),
      ]);
      await acceptedStatus(f.page).waitFor();
      const canResubmit = await f.launcher().isVisible() && await f.launcher().isEnabled();
      const otherStillUsable = await f.launcher(other.pod).isEnabled();
      release.resolve();
      await f.row(alert.pod).getByText("Silenced", { exact: true }).waitFor();
      assert.ok(otherStillUsable, "Silencing one alert should not block unrelated rows");
      assert.deepEqual(f.applies(), [requestBody]);
      assert.ok(!canResubmit,
        "A row exposes another Silence action even after acceptance, while its follow-up provider read is unresolved");
    } finally {
      release.resolve();
    }
  });
}

export default function register() {
  inboxTests(newContext, () => base);
}
