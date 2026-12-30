import { immutable } from "../fixtures/immutable.mjs";
import { networkFixture } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (scope, name) => scope.getByRole("button", { name, exact: true });
const crlURL = "https://example.test/first";
const issuer = immutable({ name: "bootstrap", kind: "Issuer", namespace: "lab", provider: "selfSigned", owner: "Direct", state: "pending" });

async function setup(t, { networkFixture, base }, { hold, decision = false } = {}) {
  const { page, reply } = await networkFixture(t);
  const gate = Promise.withResolvers();
  t.after(() => gate.resolve());
  const state = { unavailable: false, posts: [] };
  await page.route("**/api/v1/pki/issuers?*", route => state.unavailable
    ? route.fulfill({ status: 503, json: { message: "Directory unavailable" } })
    : route.fulfill({ json: { items: [], issuerState: "available", clusterState: "available",
      dependencyState: "available", options: { namespaced: true, cluster: true, credentials: false } } }));
  await reply("namespaces/lab/pki/issuers/bootstrap", {
    issuer: { ...issuer, state: "ready" }, options: { namespaced: true, cluster: true },
    config: { provider: "selfSigned", settings: {} }, dependentCertificates: [], dependencyState: "available", credentials: [], warnings: [],
  });
  await reply("pki/requests?*", { items: [{
    kind: "CertificateRequest", name: "test-signer", namespace: "lab", uid: "csr-1",
    resourceVersion: "7", issuer: "private", issuerKind: "Issuer", detail: "Requester operator",
    state: "Pending", canDecide: true,
  }], warnings: [] });
  await page.route("**/api/v1/namespaces/lab/pki/" + (decision ? "change" : "issuers"), async route => {
    const body = route.request().postDataJSON();
    state.posts.push(body);
    if (hold === (body.confirm ? "apply" : "preview")) await gate.promise;
    if (body.confirm && state.outcome === "lost") return route.abort("failed");
    if (body.confirm && state.outcome === "accepted")
      return route.fulfill({ json: { issuer, config: body.config, warnings: [], state: "accepted" } });
    if (body.confirm) return route.fulfill({ status: 409, json: { message: "Issuer changed. Review again." } });
    return route.fulfill({ json: {
      warnings: [], state: "review", token: "fixture-review", expires: Math.floor(Date.now() / 1000) + 300,
      ...(decision ? { summary: "Approve the signing request" } : { issuer, config: body.config }),
    } });
  });
  await page.clock.install({ time: new Date() });
  await page.goto(base() + "/#/certificates?namespace=lab&tab=" + (decision ? "requests" : "issuers"));
  if (decision) {
    await page.getByRole("link", { name: "test-signer", exact: true }).click();
    await button(page, "Approve request").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Decision reason").fill("Approved workload identity");
    return { page, scope: dialog, state };
  }
  await button(page, "Create issuer").click();
  await page.getByLabel("Issuer name").fill(issuer.name);
  await page.getByLabel("Provider", { exact: true }).selectOption("selfSigned");
  await button(page, "Continue").click();
  await page.getByText("Advanced provider settings", { exact: true }).click();
  const crl = page.getByLabel("CRL distribution point URLs");
  await crl.fill(crlURL);
  return { page, scope: page, crl, state, gate };
}

function registerIssuerRegressions(helpers) {
  test("CD-BUG-0084 a slow issuer review submits exactly the previewed settings", async t => {
    const { page, crl, gate, state } = await setup(t, helpers, { hold: "preview" });
    await Promise.all([page.waitForRequest("**/pki/issuers"), button(page, "Review issuer").click()]);
    try {
      if (await crl.isEditable()) await crl.fill("https://example.test/second");
    } finally {
      gate.resolve();
    }
    await page.getByText(crlURL, { exact: true }).waitFor();
    await page.getByLabel("Confirm issuer name").fill(issuer.name);
    await button(page, "Create issuer").click();
    await page.getByText("Issuer changed. Review again.").waitFor();
    assert.equal(state.posts[0].config.settings.crl, crlURL);
    assert.deepEqual(state.posts[1].config, state.posts[0].config);
  });

  test("CD-BUG-0085 directory failure preserves the issuer draft through recovery", async t => {
    const { page, crl, state } = await setup(t, helpers);
    async function refresh(unavailable) {
      state.unavailable = unavailable;
      await Promise.all([page.waitForResponse("**/pki/issuers?*"), page.locator("button.refresh").click()]);
    }
    await refresh(true);
    await page.getByText(/Directory unavailable/).first().waitFor();
    const blocked = await button(page, "Review issuer").isDisabled();
    await refresh(false);
    await crl.or(page.getByLabel("Issuer name")).first().waitFor();
    assert.equal(await crl.isVisible() && await crl.inputValue(), crlURL);
    assert.equal(blocked, true);
    await button(page, "Review issuer").click();
    await page.getByText(crlURL, { exact: true }).waitFor();
    assert.equal(state.posts.length, 1);
    await page.getByLabel("Confirm issuer name").fill(issuer.name);
    await refresh(true);
    await page.getByText(/Directory unavailable/).first().waitFor();
    await refresh(false);
    await button(page, "Review issuer").waitFor();
    assert.equal(await page.getByLabel("Confirm issuer name").count(), 0);
  });

  test("CD-BUG-0086 issuer confirmation cannot be dismissed as an unsent draft", async t => {
    const { page, gate, state } = await setup(t, helpers, { hold: "apply" });
    await button(page, "Review issuer").click();
    await page.getByLabel("Confirm issuer name").fill(issuer.name);
    await Promise.all([page.waitForRequest("**/pki/issuers"), button(page, "Create issuer").click()]);
    try {
      await button(page, "Checking…").waitFor();
      assert.equal(await page.getByRole("link", { name: "Cancel" }).count(), 0);
      assert.equal(await page.getByRole("link", { name: "Back to issuers" }).count(), 0);
    } finally {
      gate.resolve();
    }
    await page.getByText("Issuer changed. Review again.").waitFor();
    assert.equal(await page.getByRole("link", { name: "Cancel" }).count(), 1);
    assert.equal(state.posts.length, 2);
  });

  for (const outcome of ["accepted", "lost"]) {
    test("CD-BUG-0086 " + outcome + " issuer confirmation never replays automatically", async t => {
      const { page, gate, state } = await setup(t, helpers, { hold: "apply" });
      state.outcome = outcome;
      await button(page, "Review issuer").click();
      await page.getByLabel("Confirm issuer name").fill(issuer.name);
      await Promise.all([page.waitForRequest("**/pki/issuers"), button(page, "Create issuer").click()]);
      gate.resolve();
      if (outcome === "accepted") await page.getByText(/Issuer created/).waitFor();
      else await page.getByText(/issuer change may have completed/i).waitFor();
      assert.equal(state.posts.length, 2);
    });
  }

  for (const decision of [false, true]) {
    test("CD-BUG-0087 expired " + (decision ? "approval" : "issuer") + " reviews require renewal", async t => {
      const { page, scope, state } = await setup(t, helpers, { decision });
      const review = button(scope, decision ? "Review decision" : "Review issuer");
      const submit = button(scope, decision ? "Approve request" : "Create issuer");
      await review.click();
      await scope.getByLabel(decision ? "Confirm request name" : "Confirm issuer name").fill(decision ? "test-signer" : issuer.name);
      assert.ok(await submit.isEnabled());
      await page.clock.fastForward(305_000);
      assert.ok(await submit.isDisabled());
      await scope.getByText(/review expired/i).waitFor();
      await button(scope, "Back").click();
      await review.click();
      await scope.getByLabel(decision ? "Confirm request name" : "Confirm issuer name").waitFor();
      assert.equal(state.posts.length, 2);
      assert.ok(state.posts.every(body => !body.confirm));
    });
  }
}

export default function register() {
  registerIssuerRegressions({ networkFixture, base: () => base });
}
