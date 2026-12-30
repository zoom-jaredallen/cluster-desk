import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdir, readFile } from "node:fs/promises";
import { join } from "node:path";

const pin = (name, letter) => "registry.example.test/lab/" + name + "@sha256:" + letter.repeat(64);
const components = immutable(["database", "api", "web"].map((name, i) => {
  const image = pin(name, "a");
  return {
    id: name,
    name,
    kind: "Deployment",
    container: name,
    uid: "uid-" + name,
    image,
    dependsOn: i ? [i === 1 ? "database" : "api"] : [],
    deployment: {
      name,
      namespace: "lab",
      image,
      replicas: 1,
      cpuRequest: "100m",
      memoryRequest: "64Mi",
      ports: [8080],
      servicePort: 80,
      targetPort: 8080,
      environment: [],
      mounts: [],
    },
  };
}));
const draft = immutable({
  version: 1,
  name: "fieldnotes",
  namespace: "lab",
  components,
  volumes: [{ slot: "database-data", claim: "garden-data", create: false }],
});
const yaml = "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n";
const redacted = "---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n";
const rebound = immutable({...draft, volumes: [{ slot: "database-data", create: false }]});
const compose = "name: fieldnotes\nservices:\n  web:\n    image: registry.example.test/lab/web:1.7.9\n";
const expired = () => new Date(Date.now() + 300_000).toISOString();
const btn = (page, name) => page.getByRole("button", { name, exact: true });
const tab = (page, name) => page.getByRole("tab", { name, exact: true });
async function capture(page, name) {
  const directory = process.env.CLUSTERDESK_M7_CAPTURES;
  if (!directory) return;
  await mkdir(directory, { recursive: true });
  await page.screenshot({ path: join(directory, name + ".png"), animations: "disabled" });
}
const focused = (page, name) => page.waitForFunction(text => document.activeElement?.textContent?.trim() === text, name);

function images(extra = 0) {
  return [...components, ...Array.from({length: extra}, (_, i) => {
    const name = "worker-" + String(i).padStart(3, "0");
    return {...components[0], name, id: name, uid: "uid-" + name};
  })].map(component => ({
    component,
    target: {
      name: component.name,
      uid: component.uid,
      container: component.container,
      profile: "lab-images",
      repository: "lab/" + component.name,
    },
    currentTag: "1.7.9",
    currentDigest: "sha256:" + "a".repeat(64),
    change: "none",
    state: "unchecked",
  }));
}

function lifecycleTests({ fixture, base }) {
  async function open(t, options = {}) {
    const { width = 1440, theme = "light", writable = true, extra = 0 } = options;
    const { page } = await fixture(t, { writable });
    await page.setViewportSize({ width, height: 880 });
    await page.emulateMedia({ colorScheme: theme, reducedMotion: "reduce" });
    const failures = [];
    page.on("requestfailed", req => {
      if (req.isNavigationRequest() || !req.url().startsWith(base()) || req.failure()?.errorText === "net::ERR_ABORTED") return;
      if (!req.url().endsWith("/image-updates/apply")) failures.push(req.url() + " " + req.failure()?.errorText);
    });
    page.on("console", message => {
      if (message.type() === "error" && !message.text().startsWith("Failed to load resource")) failures.push(message.text());
    });
    t.after(() => assert.deepEqual(failures, []));
    const state = { requests: [], stack: undefined, operation: undefined, extra, lost: false, deny: false };
    await page.route("**/api/v1/namespaces/lab/image-registries*", r => r.fulfill({
      json: { items: [{ id: "lab-images", host: "registry.example.test", repository: "lab" }] },
    }));
    await page.route(/\/api\/v1\/namespaces\/lab\/(stacks|image-updates)(?:\/|\?|$)/, async route => {
      const req = route.request();
      const path = new URL(req.url()).pathname.split("/").slice(5);
      const [group, verb] = path;
      const body = req.postDataJSON();
      const common = { namespace: "lab", writable };
      const send = (json) => route.fulfill({ json: { ...common, ...json } });
      state.requests.push({ group, verb, method: req.method(), body });
      if (req.method() === "POST") assert.equal((await req.allHeaders())["x-clusterdesk-request"], "1");
      if (group === "image-updates") {
        const rows = state.rows ?? images(state.extra);
        if (state.deny) return route.fulfill({ status: 403, json: { message: "Deployment list denied" } });
        if (verb === "operations") return send(state.operation ?? { phase: "pending", items: [] });
        if (!verb) {
          const more = new URL(req.url()).searchParams.get("continue");
          if (more) await state.nextPage;
          return send({ phase: "inventory", items: more ? rows.slice(40) : rows.slice(0, 40), continuation: !more && rows.length > 40 ? "next" : undefined });
        }
        if (verb === "check") {
          return send({ phase: "checked", items: body.targets.map(target => {
            const row = rows.find(r => r.target.uid === target.uid);
            return { ...row, target, state: target.name === "database" ? "blocked" : "available",
              blockers: target.name === "database" ? ["Linux ARM64 is absent"] : [],
              change: "patch", candidateTag: "1.7.10", candidateImage: pin(target.name, "b"),
              candidateDigest: "sha256:" + "b".repeat(64), platforms: ["amd64"], checkedAt: "2026-12-28T13:00:00Z", requiredPlatforms: ["arm64", "amd64"] };
          }) });
        }
        if (verb === "review") {
          const items = body.action === "reverse" ? state.operation.items.filter(row =>
            !body.targets?.length || body.targets.some(target => target.uid === row.target.uid)) :
            body.targets.map(target => ({
              ...rows.find(r => r.target.uid === target.uid), target, state: "available", change: "patch",
              candidateImage: pin(target.name, "b"), recoveryDigest: "sha256:" + "a".repeat(64),
            }));
          return send({ phase: "reviewed", items, confirmation: body.action === "reverse" ? "restore image" : "update images", reviewId: "image-review", expiresAt: expired() });
        }
        if (verb === "apply") {
          if (body.action === "reverse") {
            state.operation = { requestId: body.requestId, phase: "completed", items: [
              { ...rows[2], state: "verified", admitted: true, change: "restore", previousImage: pin("web", "b"),
                currentDigest: "sha256:" + "b".repeat(64), candidateImage: pin("web", "a"), owner: "standalone",
                platforms: ["arm64", "amd64"], checkedAt: "2026-12-28T09:38:00Z" },
            ] };
            return send(state.operation);
          }
          state.operation = { requestId: body.requestId, phase: "blocked", items: [
            { ...rows[2], state: "verified", recoveryDigest: "sha256:" + "a".repeat(64) },
            { ...rows[1], state: "blocked", admitted: true, recoveryDigest: "sha256:" + "a".repeat(64), reason: "Readiness failed" },
            { ...rows[3], state: "pending", reason: "Waiting for earlier rollout" },
          ], recovery: "Review a verified digest or retry the blocked rollout." };
          if (state.lost) {
            state.lost = false;
            return route.abort("failed");
          }
          return send(state.operation);
        }
      }
      if (!verb) return send({ items: state.stack ? [state.stack] : [] });
      if (verb === "import") {
        if (body.action === "template") return send({ phase: "draft", draft: rebound, yaml: redacted });
        if (body.yaml === redacted) return send({ phase: "draft", draft: rebound, yaml: redacted });
        if (body.yaml === "broken") return route.fulfill({ status: 400, json: { message: "Invalid YAML" } });
        const findings = body.compose ? [{ line: 4, field: "services.web.image", blocking: false,
          message: "Mutable tag", resolution: "Pin the image before reviewing." }] : [];
        return send({ phase: "draft", draft: body.draft ?? draft, yaml, findings });
      }
      if (verb === "review") {
        const pods = (body.draft ?? draft).components.reduce((n, c) => n + c.deployment.replicas, 0);
        return send({
          message: `Admission dry run passed for the pending changes. Pending requests cover ${pods} Pods, ${pods * 100}m CPU and ${pods * 64}Mi memory. Unscoped namespace quotas were checked.`,
          phase: "reviewed", reviewId: "stack-review", expiresAt: expired(), confirmation: "lab/fieldnotes",
          draft: body.draft ?? draft, order: ["database", "api", "web"],
          steps: [{ kind: "PersistentVolumeClaim", name: "garden-data", state: "planned", retained: true }],
        });
      }
      if (verb === "apply") {
        state.stack = { ...common, requestId: body.requestId, draft,
          phase: state.stack ? "complete" : "failed",
          order: ["database", "api", "web"],
          steps: [
            { kind: "PersistentVolumeClaim", name: "garden-data", state: "ready", retained: true },
            { kind: "Deployment", name: "database", componentId: "database", uid: "uid-database", state: "ready" },
            { kind: "Service", name: "api", componentId: "api", uid: "uid-api-service", state: "ready" },
            { kind: "Deployment", name: "api", componentId: "api", uid: "uid-api", state: state.stack ? "ready" : "failed",
              message: state.stack ? undefined : "Admission denied" },
          ],
        };
        return send(state.stack);
      }
      if (verb === "operations" && state.stack) return send(state.stack);
      throw Error("Unexpected lifecycle route " + req.url());
    });
    return { page, state, go: (view = "") => page.goto(base() + "/#/stacks?namespace=lab" + view) };
  }

  test("M7-F17 import preserves a valid visual draft after invalid YAML and reviews retention", async t => {
    const { page, state, go } = await open(t, { width: 390, theme: "dark" });
    await go();
    await btn(page, "Import Compose").click();
    await page.getByLabel("Compose source").fill(compose);
    await btn(page, "Convert Compose").click();
    await page.getByText("Line 4", { exact: false }).waitFor();
    await page.getByLabel("Replicas", { exact: true }).fill("3");
    await btn(page, "YAML").click();
    await page.getByLabel("Stack YAML").fill("broken");
    await btn(page, "Visual").click();
    await page.getByRole("alert").getByText("Invalid YAML").waitFor();
    await btn(page, "Discard YAML edits").click();
    assert.equal(await page.getByLabel("Replicas", { exact: true }).inputValue(), "3");
    await btn(page, "Review deployment").click();
    const review = page.getByRole("dialog", { name: "Review deployment" });
    await review.getByText(/5 Pods, 500m CPU and 320Mi memory/).waitFor();
    await review.getByText("garden-data", { exact: true }).waitFor();
    await review.getByText("Retained", { exact: true }).waitFor();
    assert.equal(state.requests.filter(r => r.verb === "apply").length, 0);
    await capture(page, "stack-review-dark-390");
    await page.keyboard.press("Escape");
    await review.waitFor({ state: "hidden" });
    await focused(page, "Review deployment");
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  });

  test("M7-F17 failed operation can be reopened and resumed after fresh review", async t => {
    const { page, state, go } = await open(t);
    await go();
    await btn(page, "Import Compose").click();
    await page.getByLabel("Compose source").fill(compose);
    await btn(page, "Convert Compose").click();
    await btn(page, "Review deployment").click();
    await page.getByLabel("Confirmation phrase").fill("lab/fieldnotes");
    await btn(page, "Deploy stack").click();
    await page.getByText("Admission denied").waitFor();
    await capture(page, "stack-failed-light-1440");
    const original = state.stack.requestId;
    await page.reload();
    await btn(page, "Review resume").click();
    await page.getByLabel("Confirmation phrase").fill("lab/fieldnotes");
    await btn(page, "Resume stack").click();
    await page.getByText("Complete", { exact: true }).first().waitFor();
    assert.equal(state.requests.filter(r => r.verb === "review").at(-1).body.operationId, original);
    assert.equal(state.requests.filter(r => r.verb === "apply").at(-1).body.operationId, original);
    await tab(page, "Service path").click();
    await page.getByRole("heading", { name: "Service dependencies" }).waitFor();
    await page.getByRole("button", { name: /api ClusterIP/ }).click();
    assert.match(await page.getByRole("link", { name: "Inspect live Service path" }).getAttribute("href"), /kind=Service&name=api&uid=uid-api-service$/);
    await capture(page, "service-path-light-1440");
    await page.setViewportSize({ width: 720, height: 720 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    await capture(page, "service-path-light-720");
  });

  test("M7-F15 keyboard tabs, update selection, platform blocker and lost response recovery", async t => {
    const { page, state, go } = await open(t, { extra: 47, width: 5120, theme: "dark" });
    await go();
    await tab(page, "Overview").focus();
    await page.keyboard.press("ArrowRight");
    assert.equal(await tab(page, "Updates").getAttribute("aria-selected"), "true");
    await page.getByLabel("Select web / web", { exact: true }).check();
    await page.getByLabel("Select api / api", { exact: true }).check();
    await page.getByLabel("Select worker-000 / database", { exact: true }).check();
    await page.getByLabel("Select database / database", { exact: true }).check();
    await btn(page, "Check selected images").click();
    await page.getByRole("cell", { name: "Blocked Linux ARM64 is absent" }).waitFor();
    await capture(page, "image-queue-dark-5120");
    await btn(page, "Review selected updates").click();
    assert.deepEqual(state.requests.filter(r => r.verb === "review").at(-1).body.targets.map(r => r.name), ["web", "api", "worker-000"]);
    state.lost = true;
    await page.getByLabel("Confirmation phrase").fill("update images");
    await btn(page, "Apply image updates").click();
    await page.getByRole("button", { name: /api \/ api Readiness failed/ }).waitFor();
    await page.getByText("Waiting for earlier rollout", { exact: true }).waitFor();
    const operation = state.operation.requestId;
    assert.equal(state.requests.filter(r => r.verb === "apply").length, 1);
    await page.reload();
    await page.getByRole("checkbox", { name: "api / api", exact: true }).waitFor();
    await page.getByRole("checkbox", { name: "web / web", exact: true }).check();
    await btn(page, "Review image restoration").click();
    assert.equal(state.requests.filter(r => r.verb === "review").at(-1).body.operationId, operation);
    const reversal = state.requests.filter(r => r.verb === "review").at(-1);
    assert.equal(reversal.body.action, "reverse");
    assert.deepEqual(reversal.body.targets.map(row => row.name), ["web"]);
    await page.getByLabel("Confirmation phrase").fill("restore image");
    await btn(page, "Restore previous images").click();
    await page.getByRole("button", { name: /web \/ web Verified/ }).waitFor();
    assert.equal(state.requests.filter(r => r.verb === "apply").at(-1).body.operationId, operation);
    await page.setViewportSize({ width: 1440, height: 880 });
    assert.equal(await page.locator("dt").filter({ hasText: "Verified image" }).locator("+ dd").textContent(), pin("web", "a"));
    assert.equal(await page.locator("dt").filter({ hasText: "Previous image" }).locator("+ dd").textContent(), pin("web", "b"));
    await capture(page, "image-restored-dark-1440");
  });

  test("M7-F15 long inventory paging and denied reads are explicit on a phone", async t => {
    const { page, state, go } = await open(t, { extra: 74, width: 320, theme: "light", writable: false });
    await go("&view=updates");
    await btn(page, "Load more images").click();
    await page.getByLabel("Find an image").fill("worker-073");
    await page.getByLabel("Select worker-073 / database", { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
    await capture(page, "image-inventory-light-320");
    state.deny = true;
    await btn(page, "Refresh image inventory").click();
    await page.getByRole("alert").getByText("Deployment list denied", { exact: false }).waitFor();
    assert.equal(state.requests.filter(r => r.method === "POST").length, 0);
  });

  test("M7-F17 redacted template reuse requires fresh bindings and drafts survive tab navigation", async t => {
    const { page, go, state } = await open(t, { width: 390, theme: "light" });
    await go();
    await btn(page, "Import Compose").click();
    await page.getByLabel("Compose source").fill(compose);
    await btn(page, "Convert Compose").click();
    await page.getByLabel("Claim name").fill("private-old-claim");
    const pendingDownload = page.waitForEvent("download");
    await btn(page, "Download redacted template").click();
    const download = await pendingDownload;
    assert.match(download.suggestedFilename(), /-template\.yaml$/);
    const template = await readFile(await download.path(), "utf8");
    assert.equal(template.includes("private-old-claim"), false);
    assert.equal(state.requests.filter(row => row.body?.action === "template").at(-1).body.draft.volumes[0].claim, "private-old-claim");
    await tab(page, "History").click();
    await tab(page, "Overview").click();
    await page.getByRole("tabpanel", { name: "Overview" }).waitFor();
    await page.getByLabel("Claim name").waitFor();
    assert.equal(await page.getByLabel("Claim name").inputValue(), "private-old-claim");
    const discardExit = page.waitForEvent("dialog");
    await page.evaluate(() => { location.hash = "#/workloads?namespace=lab"; });
    const confirmation = await discardExit;
    assert.match(confirmation.message(), /Discard unsaved stack changes/);
    await confirmation.dismiss();
    await page.waitForFunction(() => location.hash.startsWith("#/stacks") &&
      new URLSearchParams(location.hash.split("?")[1]).get("view") === "overview");
    await page.getByLabel("Claim name").waitFor();
    await btn(page, "Back to stacks").click();
    await btn(page, "Discard draft").click();
    await btn(page, "Import YAML").click();
    await page.getByLabel("Stack YAML").fill(template);
    await btn(page, "Open YAML draft").click();
    assert.equal(await page.getByLabel("Claim name").inputValue(), "");
    await page.getByLabel("Claim name").fill("new-namespace-claim");
    await capture(page, "template-rebind-light-390");
    assert.equal(state.requests.filter(r => r.verb === "apply").length, 0);
  });

  test("M7-F17 Compose image pinning contacts an approved registry only on demand", async t => {
    const { page, go, state } = await open(t, { width: 390, theme: "dark" });
    const tagged = "registry.example.test/lab/web:1.7.9";
    const pinned = pin("web", "b");
    const requests = [];
    await page.route("**/api/v1/namespaces/lab/stacks/import", route => route.fulfill({
      json: {
        namespace: "lab", phase: "draft", writable: true,
        draft: { ...draft, components: [{ ...components[2], image: tagged, deployment: { ...components[2].deployment, image: tagged } }] },
      },
    }));
    await page.route("**/api/v1/namespaces/lab/image-registries*", route => {
      requests.push("profiles");
      return route.fulfill({ json: { items: [
        { id: "other", host: "registry.example.test", repository: "unrelated" },
        { id: "lab-images", host: "registry.example.test", repository: "lab" },
      ] } });
    });
    await page.route("**/api/v1/namespaces/lab/images/resolve", async route => {
      requests.push("resolve");
      assert.deepEqual(route.request().postDataJSON(), { profile: "lab-images", repository: "lab/web", reference: "1.7.9" });
      return route.fulfill({ json: {
        image: pinned, digest: "sha256:" + "b".repeat(64), platforms: ["amd64", "arm64"], state: "complete", warnings: [],
      } });
    });
    await go();
    await btn(page, "Import Compose").click();
    await page.getByLabel("Compose source").fill(compose);
    await btn(page, "Convert Compose").click();
    const image = page.getByLabel("Image", { exact: true });
    assert.equal(await image.inputValue(), tagged);
    assert.deepEqual(requests, []);
    await btn(page, "Find approved registries").click();
    const profile = page.getByLabel("Registry profile");
    assert.equal(await profile.inputValue(), "lab-images");
    assert.deepEqual(requests, ["profiles"]);
    await btn(page, "Resolve and pin image").click();
    await page.getByText("Image pinned. Linux platforms reported: AMD64, ARM64.").waitFor();
    assert.equal(await image.inputValue(), pinned);
    assert.deepEqual(requests, ["profiles", "resolve"]);
    assert.equal(state.requests.filter(row => row.verb === "review" || row.verb === "apply").length, 0);
    await image.fill("registry.example.test/lab/web:1.7.10");
    assert.equal(await page.getByText("Image pinned. Linux platforms reported: AMD64, ARM64.").count(), 0);
    await btn(page, "Find approved registries").waitFor();
    assert.deepEqual(requests, ["profiles", "resolve"]);
    await image.fill(pin("web", "c"));
    await btn(page, "Review deployment").click();
    await page.getByRole("dialog", { name: "Review deployment" }).waitFor();
    const review = state.requests.find(row => row.verb === "review");
    assert.equal(review.body.draft.components[0].image, pin("web", "c"));
    assert.equal(review.body.draft.components[0].deployment.selection, undefined);
    assert.deepEqual(requests, ["profiles", "resolve"]);
  });


  function receipt(requestId, rows) {
    return { requestId, phase: "completed", items: rows.map(row => ({
      ...row, admitted: true, state: "verified", recoveryDigest: row.currentDigest,
    })) };
  }
  async function lookup(page, id) {
    const input = page.getByLabel("Image request ID");
    await input.fill(id);
    await input.press("Enter");
    await page.getByRole("heading", { name: "Image update operation" }).waitFor();
  }

  test("CD-BUG-0072 restoration only submits explicit, still eligible targets from this receipt", async t => {
    const { page, state, go } = await open(t);
    const [database, api, web] = images();
    state.operation = receipt("first", [database, api]);
    await go("&view=history");
    await lookup(page, "first");
    await page.getByLabel("database / database", { exact: true }).check();
    const review = btn(page, "Review image restoration");
    assert.ok(await review.isEnabled());
    await tab(page, "History").click();
    state.operation = receipt("second", [api, web]);
    await lookup(page, "second");
    const pick = page.getByLabel("web / web", { exact: true });
    await pick.waitFor();
    assert.ok(await review.isDisabled());
    await pick.check();
    state.operation = receipt("second", [database, api]);
    await btn(page, "Refresh operation").click();
    await pick.waitFor({ state: "hidden" });
    assert.ok(await review.isDisabled());
    await page.getByLabel("api / api", { exact: true }).check();
    await review.press("Enter");
    await page.getByRole("dialog").waitFor();
    const reviews = state.requests.filter(row => row.verb === "review");
    assert.deepEqual(reviews.map(row => [row.body.operationId, row.body.targets.map(item => item.name)]), [["second", ["api"]]]);
  });

  for (const delayed of [false, true])
    test("CD-BUG-0073 discard " + (delayed ? "late" : "loaded") + " continuation rows after leaving Updates", async t => {
      const { page, state, go } = await open(t, { extra: 41 });
      const gate = Promise.withResolvers();
      t.after(() => gate.resolve());
      state.nextPage = delayed ? gate.promise : undefined;
      await go("&view=updates");
      const row = page.getByLabel("Select worker-040 / database", { exact: true });
      const search = page.getByLabel("Find an image");
      await Promise.all([page.waitForRequest("**/image-updates?continue=*"), btn(page, "Load more images").click()]);
      if (!delayed) {
        await search.fill("worker-040");
        await row.waitFor();
      }
      await tab(page, "History").click();
      state.extra = 0;
      await tab(page, "Updates").click();
      await search.fill("worker-040");
      gate.resolve();
      await page.waitForFunction(() => Array.from(document.querySelectorAll("button")).some(
        b => b.textContent.trim() === "Refresh image inventory" && !b.disabled));
      assert.equal(await row.count(), 0);
    });

  test("CD-BUG-0073 a rollout supersedes the earlier check on the same container", async t => {
    const { page, state, go } = await open(t);
    await go("&view=updates");
    await page.getByLabel("Select api / api", { exact: true }).check();
    await btn(page, "Check selected images").click();
    await page.getByText("1 selected · 1 available").waitFor();
    await tab(page, "History").click();
    state.rows = [images()[1]];
    state.rows[0].component = { ...state.rows[0].component, image: pin("api", "c") };
    state.rows[0].currentDigest = "sha256:" + "c".repeat(64);
    await tab(page, "Updates").click();
    await page.getByLabel("Select api / api", { exact: true }).waitFor();
    assert.equal(await page.locator(".lifecycle-facts code").first().innerText(), pin("api", "c"));
    assert.ok(await btn(page, "Review selected updates").isDisabled());
  });

  for (const deny of [false, true]) test("CD-A11Y-0008 keyboard focus follows receipt lookup and return, denied=" + deny, async t => {
    const { page, state, go } = await open(t);
    state.operation = receipt("first", images());
    state.deny = deny;
    await go("&view=history");
    await lookup(page, "first");
    if (deny) await page.getByText("Deployment list denied").waitFor();
    else await btn(page, "Review image restoration").waitFor();
    assert.equal(await page.evaluate(() => document.activeElement.tagName), "H2");
    await page.keyboard.press("Tab");
    assert.ok(await btn(page, "Back to image inventory").evaluate(el => document.activeElement === el));
    state.deny = false;
    await page.keyboard.press("Enter");
    await page.getByLabel("Find an image").waitFor();
    await focused(page, "Image updates");
  });

  test("CD-UI-0008 History deep links and resizes reveal the selected tab without stealing focus", async t => {
    const { page, go } = await open(t, { width: 320 });
    await go("&view=history");
    await page.getByLabel("Image request ID").focus();
    for (const width of [320, 768, 390]) {
      await page.setViewportSize({ width, height: 844 });
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
      assert.ok(await tab(page, "History").evaluate(el => {
        const rect = el.getBoundingClientRect(), strip = el.parentElement.getBoundingClientRect();
        return rect.left >= strip.left - 1 && rect.right <= strip.right + 1;
      }));
      assert.equal(await page.evaluate(() => document.activeElement.tagName), "INPUT");
    }
  });
}

export default function register() {
  lifecycleTests({ fixture, base: () => base });
}
