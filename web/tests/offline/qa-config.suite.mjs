import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (page, name) => page.getByRole("button", { name, exact: true });
const field = (page, name) => page.getByLabel(name, { exact: true });

function configRegressionTests({ fixture, access, base }) {
  async function open(t, kind, width, colorScheme) {
    const { page } = await fixture(t, { touch: width === 320 });
    await page.setViewportSize({ width, height: width === 320 ? 720 : 900 });
    await page.emulateMedia({ colorScheme });
    await access(page, "administrator");
    const item = {
      name: "settings", uid: "a", resourceVersion: "8", status: "Managed",
      detail: "", actions: ["update", "delete"],
    };
    const writes = [];
    await page.route("**/management/" + kind + "*", (route) => {
      if (route.request().method() === "POST") {
        writes.push(route.request().postDataJSON());
        return route.fulfill({ status: 202, json: { name: item.name, uid: item.uid } });
      }
      return route.fulfill({ json: { canCreate: true, items: [item] } });
    });
    await page.goto(base() + "/#/" + kind + "?namespace=lab");
    return { page, writes };
  }

  async function restartPanel(t, width, theme, extra = []) {
    const { page } = await open(t, "secrets", width, theme);
    const target = { name: "worker", uid: "worker-id", resourceVersion: "12" };
    const reference = { kind: "Secret", name: "settings", uid: "a", resourceVersion: "19", state: "present" };
    const consumers = [{ ...target, name: "first", uid: "first-id" }, target].map(row => ({
      ...row, kind: "Deployment", state: "restart", eligible: true, uses: [],
    }));
    await page.route("**/operations/config-consumers?*", r => r.fulfill({ json: {
      reference, references: [], consumers: [...consumers, ...extra], coverage: "complete", warnings: [],
    }}));
    await button(page, "settings").click();
    await button(page, "Replace keys").click();
    await field(page, "Key 1").fill("mode");
    await field(page, "Value 1").fill("disposable");
    await button(page, "Review change").click();
    await field(page, "Confirm name").fill("settings");
    await button(page, "Apply change").click();
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    return { page, target, reference };
  }

  for (const width of [320, 1440]) for (const theme of ["light", "dark"]) {
    test("CD-BUG-0005 Secret values retain exact line breaks at " + width + " " + theme, async (t) => {
      const { page, writes } = await open(t, "secrets", width, theme);
      const value = field(page, "Value 1");
      const multiline = "disposable 東京\n second café\n";
      for (const action of ["create", "update"]) {
        if (action === "create") {
          await button(page, "Create Secret").click();
          await page.getByPlaceholder("settings", { exact: true }).fill("new-settings");
        } else {
          await button(page, "settings").click();
          await button(page, "Replace keys").click();
        }
        await field(page, "Key 1").fill("mode");
        assert.equal(await value.inputValue(), "");
        if (action === "create") await value.fill(multiline);
        else {
          await value.focus();
          await page.keyboard.insertText(multiline);
        }
        assert.ok(await value.inputValue() === multiline, "Multiline input changed before review");
        assert.ok(await value.evaluate((el) => getComputedStyle(el).webkitTextSecurity === "disc"));
        await button(page, "Review change").click();
        await page.getByText("Value hidden", { exact: true }).waitFor();
        assert.ok(!(await page.getByRole("dialog").innerText()).includes("disposable"));
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
        await field(page, "Confirm name").fill(action === "create" ? "new-settings" : "settings");
        await button(page, "Apply change").click();
        await page.getByRole("dialog").waitFor({ state: "hidden" });
        assert.equal(writes.at(-1).action, action);
        assert.ok(writes.at(-1).data.mode === multiline, "Submitted text differs from the original");
      }

      await button(page, "Create Secret").click();
      await page.getByPlaceholder("settings", { exact: true }).fill("cancelled");
      await field(page, "Key 1").fill("mode");
      await value.focus();
      await page.keyboard.insertText("discard\r\nme");
      await page.getByRole("alert").filter({ hasText: /carriage return/i }).waitFor();
      assert.ok(await button(page, "Review change").isDisabled());
      await button(page, "Clear value").click();
      assert.equal(await value.inputValue(), "");
      await value.evaluate((el) => {
        const event = new Event("paste", { bubbles: true, cancelable: true });
        Object.defineProperty(event, "clipboardData", { value: { getData: () => "fixture\r\n" } });
        el.dispatchEvent(event);
      });
      assert.ok(await button(page, "Review change").isDisabled());
      await button(page, "Close").click();
      await page.reload();
      await button(page, "Create Secret").click();
      assert.equal(await value.inputValue(), "");
      assert.equal(writes.length, 2);
    });

    test("CD-UI-0001 ConfigMap review preserves whitespace at " + width + " " + theme, async (t) => {
      const { page, writes } = await open(t, "configmaps", width, theme);
      for (const action of ["create", "update"]) {
        if (action === "create") {
          await button(page, "Create ConfigMap").click();
          await page.getByPlaceholder("settings", { exact: true }).fill("new-settings");
        } else {
          await button(page, "settings").click();
          await button(page, "Edit").click();
        }
        await field(page, "Key 1").fill("config.yaml");
        const values = ["tier:\n  region: west", "tier: region: west", "A".repeat(200) + "  \n"];
        for (const value of values) {
          await page.getByRole("textbox", { name: /^Value 1/ }).fill(value);
          await button(page, "Review change").click();
          const preview = page.locator(".pair").filter({ hasText: "config.yaml" }).locator("strong");
          assert.equal(await preview.innerText(), value);
          assert.ok(await preview.evaluate(el => el.scrollWidth <= el.clientWidth + 1));
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
          if (value !== values.at(-1)) await button(page, "Back").click();
        }
        await field(page, "Confirm name").fill(action === "create" ? "new-settings" : "settings");
        await button(page, "Apply change").click();
        await page.getByRole("dialog").waitFor({ state: "hidden" });
        assert.equal(writes.at(-1).data["config.yaml"], values.at(-1));
      }
    });

    test("CD-UI-0003 consumer labels distinguish future replicas, Jobs and pulls at " + width + " " + theme, async t => {
      const extra = [
        { name: "idle", kind: "Deployment", replicas: 0, readyReplicas: 0 },
        { name: "scheduled", kind: "CronJob" },
        { name: "pulls", kind: "Deployment", replicas: 2, readyReplicas: 2 },
      ].map(row => ({
        ...row, uid: row.name, resourceVersion: "2", state: "future", eligible: false,
        uses: [{ source: row.kind === "CronJob" ? "envFrom" : "imagePull", effect: "future", optional: false }],
      }));
      const { page } = await restartPanel(t, width, theme, extra);
      const row = name => page.locator(".ai-consumer").filter({ has: page.getByText(name, { exact: true }) });
      assert.match(await row("idle").innerText(), /Future replicas/);
      assert.doesNotMatch(await row("idle").innerText(), /Jobs/);
      assert.match(await row("scheduled").innerText(), /envFrom · Required · Future Jobs/);
      assert.match(await row("pulls").innerText(), /Future image pulls/);
      assert.doesNotMatch(await row("pulls").innerText(), /Jobs/);
    });

    test("CD-BUG-0036 historical receipt is visible and read-only at " + width + " " + theme, async (t) => {
      const { page, target, reference } = await restartPanel(t, width, theme);
      const id = "1".repeat(32);
      let historical = { ...reference, resourceVersion: "18" };
      let returnedId = "2".repeat(32);
      await page.route("**/config-rollouts/" + id, (r) => r.fulfill({ json: {
        requestId: returnedId, reference: historical, state: "partial",
        steps: [{ target, state: "pending" }],
      }}));
      await page.getByText("Find a restart receipt").click();
      await field(page, "Request ID").fill(id);
      const read = button(page, "Read receipt");
      const error = page.getByText(/Receipt is for a different request/);
      await read.click();
      await error.waitFor();
      returnedId = id;
      historical = { ...historical, uid: "replacement" };
      await read.click();
      await error.waitFor();
      historical = { ...historical, uid: reference.uid };
      await read.click();
      const receipt = page.locator(".ai-receipt");
      await Promise.race([receipt.waitFor(), error.waitFor()]);
      assert.ok(await receipt.isVisible(), "Earlier revision was rejected");
      await receipt.getByText(/revision 18.*current revision 19/i).waitFor();
      assert.equal(await page.getByRole("button", { name: /remaining/ }).count(), 0);
      await button(page, "Close receipt").click();
    });

    test("CD-BUG-0037 restart blocked group re-reviews only eligible pending targets at " + width + " " + theme, async (t) => {
      const { page, target, reference } = await restartPanel(t, width, theme);
      const requests = [];
      let group;
      await page.route("**/config-rollouts/*", (r) => {
        const body = r.request().postDataJSON();
        const action = r.request().url().split("/").at(-1);
        requests.push({ action, body });
        if (action === "review") group = body.targets;
        return r.fulfill({ json: {
          reference, requestId: body.requestId, reviewId: "test", confirm: group.length > 1 ? "lab" : group[0].name,
          state: action === "review" ? "review" : "partial",
          steps: group.map((item, i) => ({ target: item, state: action === "apply" && i === 0 ? "blocked" : "pending" })),
        }});
      });
      await field(page, "Restart first").check();
      await field(page, "Restart worker").check();
      await button(page, "Review restart").click();
      await field(page, "Type lab to confirm the namespace").fill("lab");
      await button(page, "Restart selected").click();
      await page.getByText("first · blocked", { exact: true }).waitFor();
      assert.equal(await button(page, "Retry remaining").count(), 0, "Retry would replay the same blocked request");
      await button(page, "Review remaining").click();
      await field(page, "Type worker to confirm the Deployment").waitFor();
      assert.deepEqual(requests.map(r => r.action), ["review", "apply", "review"]);
      assert.deepEqual(requests[2].body.targets, [target]);
      assert.notEqual(requests[0].body.requestId, requests[2].body.requestId);
      await button(page, "Cancel restart").click();
    });
  }
}

export default function register() {
  configRegressionTests({ fixture, access, base: () => base });
}
