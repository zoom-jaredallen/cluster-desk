import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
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

function registerStackRegressions({ fixture, base }) {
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
      if (op === "import") {
        const name = body.compose?.match(/^name: ([a-z]+)/)?.[1];
        return send({ phase: "draft", draft: name ? draft(name) : body.draft });
      }
      if (op === "review") {
        const target = body.draft ?? inventory.find(row => row.requestId === body.operationId).draft;
        if (delay && calls.filter(c => c.op === "review").length === 1) {
          await gate.promise;
          if (reject) return route.fulfill({status: 409, json: {message: "Obsolete review"}});
        }
        return send({
          phase: "reviewed", draft: target, confirmation: "lab/" + target.name, reviewId: "r-" + calls.length,
          expiresAt: new Date(Date.now() + 120000).toISOString(),
          steps: retirement ? [{ kind: "Deployment", name: "db", state: "awaiting-removal" }] : [],
        });
      }
      if (op === "apply" && calls.filter(c => c.op === "apply").length > 1) {
        const row = { ...record("north"), requestId: body.requestId };
        inventory.unshift(row);
        return send(row);
      }
      return route.fulfill({ status: 409, json: { message: "Stack ownership changed" } });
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

  const compose = name => "name: " + name + "\nservices:\n  web:\n    image: " + image + "\n";
  for (const [field, value] of [["Stack name", "south"], ["Replicas", "3"]])
    test("CD-BUG-0069 editing " + field + " invalidates a pending deployment review", async t => {
      const { page, calls, gate } = await open(t, { delay: true });
      await button(page, "Import Compose").click();
      await page.getByLabel("Compose source").fill(compose("north"));
      await button(page, "Convert Compose").click();
      const review = button(page, "Review deployment");
      await Promise.all([page.waitForRequest("**/stacks/review"), review.click()]);
      await page.getByLabel(field, { exact: true }).fill(value);
      gate.resolve();
      await page.getByText("Working on the stack draft…").waitFor({ state: "hidden" });
      assert.equal(await page.getByRole("dialog").count(), 0);
      await review.click();
      const name = field === "Stack name" ? "south" : "north";
      await page.getByLabel("Confirmation phrase").fill("lab/" + name);
      assert.ok(await button(page, "Deploy stack").isEnabled());
      assert.match(await page.getByRole("dialog").innerText(), new RegExp(name + " in namespace lab"));
      const submitted = calls.filter(c => c.op === "review").map(c => c.body.draft);
      assert.deepEqual(submitted.map(row => row.name), ["north", name]);
      assert.deepEqual(submitted.map(row => row.components[0].deployment.replicas), [1, field === "Replicas" ? 3 : 1]);
      assert.equal(calls.some(c => c.op === "apply"), false);
    });

  for (const replace of ["paste", "file", "paste after failed read"])
    test("CD-BUG-0070 a delayed file cannot undo a newer " + replace, async t => {
      const { page, calls } = await open(t);
      await button(page, "Import Compose").click();
      await page.evaluate(() => {
        const original = File.prototype.text;
        const gate = Promise.withResolvers();
        File.prototype.text = function () {
          File.prototype.text = original;
          window.finishFile = fail => fail ? gate.reject(Error("Unreadable")) : gate.resolve(original.call(this));
          return gate.promise;
        };
      });
      const field = page.getByLabel("Compose source");
      const choose = name => page.locator('input[type=file][accept*="yaml"]').setInputFiles({
        name: name + ".yaml", mimeType: "text/yaml", buffer: Buffer.from(compose(name)),
      });
      await choose("north");
      if (replace === "file") await choose("south");
      else await field.fill(compose("south"));
      await page.waitForFunction(value => document.querySelector("textarea").value === value, compose("south"));
      await page.evaluate(fail => window.finishFile(fail), replace.includes("failed"));
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
      assert.equal(await field.inputValue(), compose("south"));
      assert.equal(await page.getByText(/file could not be read/i).count(), 0);
      await button(page, "Convert Compose").click();
      assert.equal(await page.getByLabel("Stack name").inputValue(), "south");
      assert.equal(calls.find(c => c.op === "import").body.compose, compose("south"));
    });

  test("CD-BUG-0071 a conflicting resume refreshes the operation and requires new consent", async t => {
    const { page, calls } = await open(t, { inventory: [record("north", "failed")] });
    const review = button(page, "Review resume"), apply = button(page, "Resume stack");
    const confirmation = page.getByLabel("Confirmation phrase");
    await review.click();
    await confirmation.fill("lab/north");
    await apply.click();
    await page.getByText("Stack ownership changed").waitFor();
    assert.equal(await apply.count(), 0);
    await review.click();
    assert.equal(await confirmation.inputValue(), "");
    assert.ok(await apply.isDisabled());
    assert.deepEqual(calls.slice(calls.findIndex(c => c.op === "apply")).map(c => c.op), ["apply", "op-north", "review"]);
    await confirmation.fill("lab/north");
    await apply.click();
    await page.getByRole("heading", { name: "Stack operation", exact: true }).waitFor();
    const writes = calls.filter(c => c.op === "apply").map(c => c.body);
    assert.equal(writes.length, 2);
    assert.notEqual(writes[0].reviewId, writes[1].reviewId);
    assert.notEqual(writes[0].requestId, writes[1].requestId);
  });
}

export default function register() {
  registerStackRegressions({ fixture, base: () => base });
}
