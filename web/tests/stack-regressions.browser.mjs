import assert from "node:assert/strict";
import { test } from "node:test";

const button = (p, name) => p.getByRole("button", { name, exact: true });
const image = "registry.example.test/web@sha256:" + "a".repeat(64);
const draft = name => ({
  version: 1, name, namespace: "lab", volumes: [],
  components: [{
    id: "web", name: name + "-web", container: "main", kind: "Deployment", image, dependsOn: [],
    deployment: { name: name + "-web", namespace: "lab", image, replicas: 1, environment: [], ports: [], mounts: [] },
  }],
});
const record = (name, phase = "complete") => ({
  requestId: "op-" + name, draft: draft(name), phase, steps: [], namespace: "lab", writable: true,
});

export function registerStackRegressions({ fixture, base }) {
  async function open(t, { inventory = [], delay = false, reject = false, retirement = false } = {}) {
    const { page } = await fixture(t);
    const calls = [], gate = Promise.withResolvers();
    t.after(() => gate.resolve());
    await page.route("**/api/v1/namespaces/lab/stacks**", async route => {
      const req = route.request(), path = new URL(req.url()).pathname;
      const op = path.split("/").at(-1), body = req.postDataJSON();
      calls.push({ op, body });
      const send = data => route.fulfill({ json: { namespace: "lab", writable: true, ...data } });
      if (op === "stacks") return send({ items: inventory });
      if (path.includes("/operations/")) return send(inventory.find(row => row.requestId === op));
      if (op === "review") {
        const target = body.draft ?? inventory.find(row => row.requestId === body.operationId).draft;
        if (delay && calls.filter(c => c.op === "review").length === 1) {
          await gate.promise;
          if (reject) return route.fulfill({status: 409, json: {message: "Obsolete review"}});
        }
        return send({
          phase: "reviewed", draft: target, confirmation: "lab/" + target.name, reviewId: "r-" + target.name,
          expiresAt: new Date(Date.now() + 120000).toISOString(),
          steps: retirement ? [{ kind: "Deployment", name: "db", state: "awaiting-removal" }] : [],
        });
      }
      return route.fulfill({status: 409, json: {message: "Stack ownership changed"}});
    });
    await page.goto(base() + "/#/stacks?namespace=lab");
    await button(page, "Import Compose").waitFor();
    return { page, calls, gate };
  }

  for (const reject of [false, true]) test("CD-BUG-0067 switching stacks discards a late " + (reject ? "failure" : "retirement"), async t => {
    const { page, calls, gate } = await open(t, {
      inventory: [record("north"), record("south")], delay: true, reject,
    });
    const review = button(page, "Review retirement");
    await Promise.all([page.waitForRequest("**/stacks/review"), review.click()]);
    await page.locator(".lifecycle-inventory").getByRole("button", { name: /south/ }).press("Enter");
    await page.getByRole("heading", { name: "south", exact: true }).waitFor();
    gate.resolve();
    await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Review retirement" && !b.disabled));
    const dialog = page.getByRole("dialog");
    assert.equal(await dialog.count(), 0);
    assert.equal(await page.getByText("Obsolete review").count(), 0);
    await review.click();
    await dialog.getByLabel("Confirmation phrase").fill("lab/north");
    assert.ok(await button(dialog, "Retire stack").isDisabled());
    await dialog.getByLabel("Confirmation phrase").fill("lab/south");
    assert.ok(await button(dialog, "Retire stack").isEnabled());
    assert.match(await dialog.innerText(), /south in namespace lab/);
    assert.deepEqual(calls.filter(c => c.op === "review").map(c => c.body.operationId), ["op-north", "op-south"]);
    assert.equal(calls.some(c => c.op === "apply"), false);
  });

  test("CD-BUG-0068 a pending retirement step is explicit in the confirmation", async t => {
    const { page } = await open(t, { inventory: [record("north", "pending")], retirement: true });
    await button(page, "Review resume").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Confirmation phrase").waitFor();
    assert.match(await dialog.innerText(), /retirement/i);
    assert.match(await dialog.innerText(), /db[\s\S]*awaiting removal/i);
  });
}
