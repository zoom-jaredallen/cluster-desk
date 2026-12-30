import { immutable } from "../fixtures/immutable.mjs";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { checkViewport } from "../fixtures/viewport.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
const development = immutable({
  id: "development", name: "Development", version: "v3",
  quota: { "requests.cpu": "2", "requests.memory": "4Gi", "requests.storage": "20Gi", "services.loadbalancers": "0" },
  defaultRequest: { cpu: "100m", memory: "128Mi" },
});
const quotaOnly = immutable({ ...development, id: "quota-only", name: "Development · quota only", defaultRequest: undefined });
const policies = immutable([
  ...Object.entries(development.quota), ["defaultRequest.cpu", "100m"], ["defaultRequest.memory", "128Mi"],
].map(([key, proposed], index) => ({
  key, proposed, configured: ["1", "2Gi", "10Gi", "1"][index],
  enforced: ["1", "2Gi", "8Gi", "1"][index], used: ["650m", "1280Mi", "6Gi", "0"][index],
})));
const button = (page, name) => page.getByRole("button", { name, exact: true });
const tab = (page, name) => page.getByRole("tab", { name, exact: true });
const click = (page, name) => button(page, name).click();
const requestId = "a".repeat(32);
const token = "b".repeat(64);
const expires = 2000000000;
const target = immutable({ name: "sandbox", status: "Active", owner: "Cluster Desk", actions: ["update"], uid: "original" });

function namespaceProfileTests({ test, assert, fixture, access, base, checkViewport }) {
  async function setup(t, width = 1440) {
    const { page } = await fixture(t, { touch: width < 500 });
    await access(page, "administrator", ["sandbox", "relay-dev", "flux"]);
    await page.setViewportSize({ width, height: 844 });
    await page.emulateMedia({ colorScheme: width === 320 ? "dark" : "light" });
    const state = { reviews: [], writes: [], reads: 0, items: [
      { ...target }, { ...target, name: "flux", uid: "git", owner: "External", actions: [] },
      { ...target, name: "kube-system", uid: "system", owner: "Protected", actions: [], reason: "Protected namespace." },
    ] };
    await page.route("**/managed-namespaces*", r => {
      const name = new URL(r.request().url()).searchParams.get("name");
      return r.fulfill({ json: { canCreate: true, items: state.items.filter(i => !name || i.name === name) } });
    });
    await page.route("**/namespace-profiles", r => r.fulfill({ json: { items: [development, quotaOnly] } }));
    await page.route("**/namespace-setups/**", r => {
      const request = r.request();
      if (request.method() === "GET") {
        assert.ok(request.url().endsWith("/" + requestId));
        state.reads++;
        return r.fulfill({ json: state.record });
      }
      const body = request.postDataJSON();
      const { namespace, uid, profileId, version } = body;
      const steps = ["Namespace", "ResourceQuota", ...(profileId === "quota-only" ? [] : ["LimitRange"])]
        .map(kind => ({ kind, message: kind === "ResourceQuota" ? "The configured policy matches the reviewed values." : "", state: kind === "Namespace" && uid ? "verified" : "pending" }));
      const rows = policies.slice(0, profileId === "quota-only" ? 4 : 6)
        .map(row => ({ ...row, proposed: body.overrides?.[row.key] ?? row.proposed }));
      const response = { namespace, uid, profileId, version, steps, rows, requestId, token, expires,
        canRollback: false, state: uid ? "review" : "create", message: "Existing workloads and access stay unchanged." };
      if (request.url().endsWith("/review")) {
        state.reviews.push(body);
        if (namespace === "flux") Object.assign(response, {
          state: "export", token: undefined, manifest: "kind: ResourceQuota\nmetadata:\n  namespace: flux\n",
        });
        if (body.requestId && state.record?.state === "incomplete") {
          response.steps[1].state = "verified";
          response.rows = state.record.rows;
        }
        return r.fulfill({ json: response });
      }
      assert.ok(request.url().endsWith("/apply"));
      assert.deepEqual(body, { ...state.reviews.at(-1), confirm: { name: namespace, token, expires } });
      state.writes.push(body);
      if (!uid) {
        state.items.push({ ...target, name: namespace, uid: "created" });
        state.record = { ...response, uid: "created", state: "created", message: "Review policies in this namespace." };
        if (state.denied) {
          state.record.state = "incomplete";
          state.record.message = "Request workload enrolment and policy permissions before continuing.";
          steps[1].state = "blocked";
        }
        return r.fulfill({ json: state.record });
      }
      for (const step of steps) step.state = "verified";
      state.record = { ...response, state: "verified", canRollback: true };
      if (state.drop) {
        state.drop = false;
        steps[2].state = "blocked";
        Object.assign(state.record, { state: "incomplete", canRollback: false, message: "Only defaults are pending." });
        // A lost reply must prompt reconciliation, never a second automatic POST.
        return r.abort("connectionclosed");
      }
      return r.fulfill({ json: state.record });
    });
    return { page, state };
  }

  async function layout(page, name) {
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), name);
    if (process.env.DESK_SCREENSHOTS)
      await page.screenshot({ path: process.env.DESK_SCREENSHOTS + "/" + name + ".png", fullPage: true });
  }

  for (const width of [320, 390, 1440]) {
    test("namespace-profiles keyboard review, corrective edits and cancellation at " + width, async t => {
      const { page, state } = await setup(t, width);
      await page.goto(base() + "/#/namespaces?namespace=sandbox");
      await tab(page, "Overview").press("ArrowRight");
      await page.getByText("Enforced 8 GiB").waitFor();
      await page.getByText("New LoadBalancer Services will be blocked.").waitFor();
      await layout(page, "namespace-limits-" + width);
      await page.getByLabel("Edit storage limit").fill("invalid");
      assert.ok(await button(page, "Review 6 changes").isDisabled());
      await page.getByLabel("Edit storage limit").fill("18Gi");
      await page.getByText("12 GiB left").waitFor();
      await page.getByLabel("Edit load balancer limit").fill("1");
      assert.equal(await page.getByText("Blocked", { exact: true }).count(), 0);
      await button(page, "Review 5 changes").press("Enter");
      await button(page, "Apply to sandbox").waitFor();
      await layout(page, "namespace-review-" + width);
      if (width === 390) await checkViewport(page);
      await button(page, "Cancel").press("Enter");
      await page.getByText("12 GiB left").waitFor();
      assert.equal(await page.getByLabel("Edit storage limit").inputValue(), "18Gi");
      assert.equal(state.writes.length, 0);
    });
  }

  test("namespace-profiles creates separately, binds policy review to the new UID and excludes defaults", async t => {
    const { page, state } = await setup(t, 390);
    await page.goto(base() + "/#/namespaces");
    await click(page, "Create with profile");
    await page.getByLabel("Namespace name").fill("relay-dev");
    await page.getByLabel("Profile", { exact: true }).selectOption("quota-only");
    await page.getByText(/Quota only · Container defaults stay unchanged/).waitFor();
    await click(page, "Review creation");
    await page.getByText(/Create only the namespace/).waitFor();
    assert.equal(state.writes.length, 0);
    await click(page, "Create relay-dev");
    await click(page, "Review limits");
    assert.equal(state.writes.length, 1);
    assert.equal(state.writes[0].uid, undefined);
    await button(page, "Apply to relay-dev").press("Enter");
    await page.getByText("Setup verified", { exact: true }).waitFor();
    await page.setViewportSize({ width: 320, height: 720 });
    const label = page.locator(".np-steps dt").filter({ hasText: "ResourceQuota" });
    assert.ok(await label.evaluate(el => {
      const range = document.createRange();
      range.selectNodeContents(el);
      return range.getClientRects().length === 1;
    }), "ResourceQuota stays on one line");
    await layout(page, "namespace-receipt-320");
    assert.equal(state.writes.length, 2);
    assert.equal(state.writes[1].uid, "created");
    assert.equal(state.writes[1].profileId, "quota-only");
    assert.equal(state.writes[1].requestId, requestId);
    assert.equal(await page.getByText("LimitRange", { exact: true }).count(), 0);
  });

  test("namespace-profiles checks lost replies, resumes only defaults, reports drift and rejects replacement", async t => {
    const { page, state } = await setup(t, 390);
    state.drop = true;
    await page.goto(base() + "/#/namespaces?namespace=sandbox");
    await click(page, "Compare profile");
    await click(page, "Review 6 changes");
    await button(page, "Apply to sandbox").press("Enter");
    await button(page, "Review defaults").waitFor();
    assert.ok(state.reads > 0);
    assert.equal(state.writes.length, 1);
    await page.reload();
    await tab(page, "Activity").click();
    await click(page, "Review defaults");
    await click(page, "Apply to sandbox");
    await page.getByText("Setup verified", { exact: true }).waitFor();
    assert.equal(state.writes.length, 2);
    assert.equal(state.writes[1].requestId, requestId);
    assert.equal(state.writes[1].uid, target.uid);
    await click(page, "Review rollback");
    await button(page, "Restore limits in sandbox").waitFor();
    assert.equal(state.reviews.at(-1).rollback, true);
    await click(page, "Cancel");
    Object.assign(state.record, { state: "drift", canRollback: false, message: "Another writer changed the quota." });
    await click(page, "Check saved state");
    await page.getByText("Policies changed").waitFor();
    assert.equal(await button(page, "Review rollback").count(), 0);
    state.items[0].uid = "replacement";
    await page.reload();
    await tab(page, "Activity").click();
    await page.getByText("Review expired").waitFor();
    await click(page, "Compare replacement");
    await page.getByText("Enforced 8 GiB").waitFor();
    assert.equal(state.reviews.at(-1).uid, "replacement");
    assert.equal(state.writes.length, 2);
  });

  test("namespace-profiles opens a newly created namespace outside workload access and recovers a copied request", async t => {
    const { page, state } = await setup(t, 390);
    state.denied = true;
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      mode: "managed", authenticated: true, writable: true, role: "administrator",
      username: "operator", writeNamespaces: ["sandbox"],
    } }));
    await page.goto(base() + "/#/namespaces");
    await click(page, "Create with profile");
    await page.getByLabel("Namespace name").fill("relay-dev");
    await click(page, "Review creation");
    await click(page, "Create relay-dev");
    await page.getByText(/Request workload enrolment/).waitFor();
    assert.match(page.url(), /namespace=relay-dev&uid=created/);
    assert.equal(await button(page, "Review limits").count(), 0);
    await page.getByText("Setup request", { exact: true }).click();
    await page.context().grantPermissions(["clipboard-write", "clipboard-read"]);
    await click(page, "Copy request ID");
    await page.getByText("Request ID copied.").waitFor();
    const id = await page.evaluate(() => navigator.clipboard.readText());
    assert.equal(id, requestId);
    const direct = page.url();
    await page.evaluate(() => sessionStorage.clear());
    await page.goto(base() + "/#/namespaces");
    await page.goto(direct);
    await tab(page, "Activity").click();
    const field = page.getByLabel("Request ID", { exact: true });
    await field.fill("../not-an-id");
    assert.ok(await button(page, "Find setup").isDisabled());
    await field.fill(id);
    const expected = state.record;
    for (const mismatch of [{ namespace: "sandbox" }, { uid: "replacement" }, { requestId: "c".repeat(32) }]) {
      state.record = { ...expected, ...mismatch };
      const before = state.reads;
      await click(page, "Find setup");
      await page.getByText(/does not match this namespace/).waitFor();
      assert.equal(state.reads, before + 1);
      assert.equal(await button(page, "Review limits").count(), 0);
    }
    state.record = expected;
    await field.press("Enter");
    await page.getByText(/Request workload enrolment/).waitFor();
    await page.reload();
    await tab(page, "Activity").click();
    await page.getByText(/Request workload enrolment/).waitFor();
    assert.equal(await button(page, "Review limits").count(), 0);
    assert.equal(state.writes.length, 1);
  });

  test("namespace-profiles exports for Git review and keeps protected namespaces read only", async t => {
    const { page, state } = await setup(t);
    await page.goto(base() + "/#/namespaces?namespace=kube-system");
    await tab(page, "Limits").click();
    await page.getByText("Protected namespace.").waitFor();
    assert.equal(state.reviews.length, 0);
    await page.goto(base() + "/#/namespaces?namespace=flux");
    await click(page, "Compare profile");
    await click(page, "Review export");
    const link = page.getByRole("link", { name: "Download manifest" });
    assert.equal(await link.getAttribute("download"), "flux-limits.yaml");
    assert.match(decodeURIComponent(await link.getAttribute("href")), /namespace: flux/);
    assert.equal(await button(page, "Apply to flux").count(), 0);
    assert.equal(state.writes.length, 0);
  });
}

export default function register() {
  namespaceProfileTests({ test, assert, fixture, access, base: () => base, checkViewport });
}
