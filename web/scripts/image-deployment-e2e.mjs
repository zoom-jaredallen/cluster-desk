import { chromium } from "playwright-core";
import yaml from "yaml";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
const {
  draft: d,
  id,
  action,
  imported,
  port,
  storage,
} = JSON.parse(readFileSync(0, "utf8"));
assert(Number.isInteger(port) && port > 0 && port < 65536);
assert(/^desk-image-arm64-[a-f0-9]{12}$/.test(d.namespace));
assert.equal(d.name, "fixture-http");
const browser = await chromium.launch({ channel: "chrome", headless: true });
const page = await browser.newPage({ viewport: { width: 1500, height: 1030 } });
page.setDefaultTimeout(15000);
const errors = [];
page.on("pageerror", (e) => errors.push(e.name));
page.on("response", async (r) => {
  if (!r.ok() && r.status() !== 304)
    console.error(
      "HTTP",
      r.status(),
      new URL(r.url()).pathname.split("/").at(-1),
    );
});
const ui = page.locator(".image-studio");
const click = (name) =>
  ui.getByRole("button", { name, exact: true }).first().click();
const field = (name) =>
  ui
    .getByLabel(name, {
      exact: !["Architecture", "Storage class"].includes(name),
    })
    .first();
const open = async (label) => {
  const el = ui
    .locator("details.deploy-section")
    .filter({ hasText: label })
    .first();
  if (!(await el.evaluate((e) => e.open))) await el.locator("summary").click();
};
let submitted, success, file;
const url = "http://127.0.0.1:" + port + "/#/deploy?namespace=" + d.namespace;
const endpoint =
  "**/api/v1/namespaces/" + d.namespace + "/image-deployments/apply";
try {
  await page.route(endpoint, async (r) => {
    const body = r.request().postDataJSON();
    assert(!submitted);
    if (action === "resume") assert.equal(body.requestId, id);
    assert.equal(body.action, action);
    assert.equal(body.draft.namespace, d.namespace);
    assert.equal(body.draft.name, d.name);
    if (action === "create") {
      assert.equal(body.draft.architecture, "arm64");
      assert.equal(body.draft.replicas, 2);
      assert.equal(body.draft.workersOnly, true);
      assert.equal(body.draft.image, d.image);
      assert.deepEqual(body.draft.mounts, d.mounts);
      assert.deepEqual(body.draft.args, d.args);
      assert.deepEqual(body.draft.command, d.command);
      assert.deepEqual(body.draft.environment, d.environment);
      assert.equal(body.draft.servicePort, 80);
    }
    submitted = body;
    const resp = await r.fetch({ maxRetries: 0, timeout: 36000 });
    success = resp.ok();
    if (!success) console.error("apply failed", resp.status());
    await resp.dispose();
    await r.abort("connectionclosed");
  });
  await page.goto(url + (action === "resume" ? "&request=" + id : ""));
  if (action === "create") {
    if (imported) {
      await click("Private templates");
      await field("Import template file").setInputFiles({
        name: "safe.json",
        mimeType: "application/json",
        buffer: Buffer.from(imported),
      });
      await ui.getByText(/Fresh draft/).waitFor();
      assert.equal(await field("Existing claim").inputValue(), "");
      assert.equal(await field("ConfigMap name").inputValue(), "");
      assert.equal(await field("Secret name").inputValue(), "");
    } else {
      await field("Container image").fill(d.image);
      await open("Resources and placement");
      await field("Replicas").fill("2");
      await field("Architecture").selectOption("arm64");
      await field("Keep replicas off control-plane nodes").check();
      await open("Configuration");
      await click("Add environment reference");
      await field("Variable name").fill("FIXTURE_MARKER");
      await click("Add environment reference");
      await ui
        .getByLabel("Variable name", { exact: true })
        .last()
        .fill("FIXTURE_BINDING");
      await ui
        .getByRole("combobox", { name: "Reference" })
        .last()
        .selectOption("Secret");
      await open("Storage");
      await field("Storage class").selectOption(storage);
      await click("Mount existing claim");
      await open("Networking and health");
      await field("Create a private ClusterIP Service").check();
      await field("Readiness probe").check();
    }
    await field("Workload name").fill(d.name);
    await field("Existing claim").fill(d.mounts[0].claim);
    await field("ConfigMap name").fill(d.environment[0].source);
    await field("Secret name").fill(d.environment[1].source);
    await ui.getByLabel("Key", { exact: true }).first().fill("marker");
    await ui.getByLabel("Key", { exact: true }).last().fill("binding");
    await click("Advanced YAML");
    const ed = ui.getByRole("textbox", { name: "Deployment YAML" });
    const docs = yaml.parseAllDocuments(await ed.inputValue());
    const container = docs[0].getIn([
      "spec",
      "template",
      "spec",
      "containers",
      0,
    ]);
    container.set("command", d.command);
    container.set("args", d.args);
    await ed.fill(docs.map((doc) => doc.toString({ lineWidth: 0 })).join(""));
    await click("Format YAML");
    await click("Guided");
    if (!imported) {
      await click("Save as private template");
      const download = page.waitForEvent("download");
      await click("Export template");
      file = readFileSync(await (await download).path(), "utf8");
      for (const key of [
        d.namespace,
        d.mounts[0].claim,
        d.environment[0].source,
        d.environment[1].source,
        "httpd",
      ])
        assert(!file.includes(key));

      await click("Back to draft");
    }
    await click("Review deployment");
    await click("Deploy to " + d.namespace);
  } else {
    await click("Review next step");
    await click("Continue deployment");
  }
  await ui.getByText(/Verify the receipt before retrying/).waitFor();
  assert(success);
  await page.goto(url + "&request=" + submitted.requestId);
  await ui.getByText("Request " + submitted.requestId).waitFor();
  assert.deepEqual(errors, []);
  console.log(JSON.stringify({ submitted, file }));
} catch (e) {
  console.error("Browser step failed during", action, e.name);
  process.exitCode = 1;
} finally {
  await browser.close();
}
