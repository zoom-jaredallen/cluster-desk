import { immutable } from "../fixtures/immutable.mjs";
import { base, newContext } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

function registerUpdateRegressions({ base, newContext }) {
  const width = 1440,
    theme = "light";
  const button = (p, name) => p.getByRole("button", { name, exact: true });

  const operation = "a".repeat(64),
    replacement = "b".repeat(64);
  const initial = immutable({
    current: "1.4.0",
    target: "1.5.0",
    channel: "stable",
    state: "available",
    owner: "helm",
    lastCheck: new Date().toISOString(),
    release: "desk",
    namespace: "lab",
  });
  const installed = immutable({ id: "longhorn", state: "bundled", version: "1.5.0-rc.98", revision: "one" });
  const offer = immutable({
    id: installed.id,
    release: installed.version + ".7",
    digest: "b".repeat(64),
    source: "a".repeat(40),
    notes: "Updated history.",
  });
  async function open(t, mode = "settings") {
    const context = await newContext(t, {
      viewport: { width, height: 900 },
      colorScheme: theme,
      serviceWorkers: "block",
    });
    const page = await context.newPage(),
      errors = [];
    page.setDefaultTimeout(10000);
    const s = {
      page,
      posts: [],
      polls: [],
      status: { ...initial },
      row: { ...installed },
      workspaceReads: 0,
      offerReads: 0,
    };
    t.after(async () => {
      assert.deepEqual(errors, []);
    });
    page.on("pageerror", (e) => errors.push(e.message));
    await context.route("**/*", (route) => {
      const req = route.request(),
        url = new URL(req.url()),
        path = url.pathname;
      if (url.origin !== base()) {
        errors.push(url.origin);
        return route.abort();
      }
      const send = (json, status = 200) => route.fulfill({ json, status });
      if (req.method() === "GET") {
        if (path.endsWith("/session"))
          return send({
            authenticated: true,
            username: "qa-admin",
            mode: "managed",
            role: "administrator",
            clusterName: "QA fixture",
            writable: true,
            applicationAdmin: true,
            allNamespaceAdmin: true,
            preferences: true,
            persistentState: true,
          });
        if (path.endsWith("/desk/profile"))
          return send({ revision: "1", columns: [], views: [], favourites: [] });
        if (path.endsWith("/desk/updates")) return send(s.status);
        if (path.includes("/desk/updates/operations/")) {
          const id = path.split("/").pop();
          s.polls.push(id);
          if (id !== s.status.operationId) return send({ message: "Upgrade operation not found." }, 404);
          return send({ ...s.status, phase: s.phase || "queued", revision: "3" });
        }
        if (path.endsWith("/desk/workspaces")) {
          s.workspaceReads++;
          return send({ publisher: "f".repeat(64), canManage: true, items: [s.row] });
        }
        if (path.endsWith("/desk/workspace-updates")) {
          s.offerReads++;
          return send({ items: [offer] });
        }
        if (path.endsWith("/catalog")) return send({ entries: [] });
        if (path.endsWith("/extensions")) return send({ revision: "none", canReview: false, items: [] });
        if (path.endsWith("/events")) return route.fulfill({ status: 204 });
        if (path.startsWith("/api/")) return send({ items: [], nodes: [], vms: [], disks: [], warnings: [] });
        return route.continue();
      }
      if (req.method() === "POST" && path.includes("/desk/")) {
        const body = req.postData() ? req.postDataJSON() : {};
        if (path.endsWith("/workspaces")) {
          s.posts.push({ action: body.action, revision: body.revision });
          if (body.action === "review") return send({ ...s.row, version: offer.release, bytes: 20000 });
          return send({ message: "Release changed. Check for updates again." }, 409);
        }
        if (path.endsWith("/updates/check")) return send(s.status);
        if (path.endsWith("/updates/review"))
          return send({ ...initial, reviewId: "d".repeat(64), revision: "3" });
        if (path.endsWith("/updates/apply")) {
          s.posts.push({ action: "apply", review: body.reviewId, key: body.idempotencyKey });
          if (s.reject) return send({ message: "Review expired or installation changed. Review again." }, 409);
          s.status = { ...initial, operationId: operation };
          return send(s.status, 202);
        }
      }
      errors.push(req.method() + " " + path);
      return route.abort();
    });
    await page.goto(base() + (mode === "settings" ? "/#/settings?section=updates" : "/#/marketplace"));
    await page.waitForFunction(
      (dark) => document.documentElement.classList.contains("vm-dark") === dark,
      theme === "dark",
    );
    if (mode === "settings") {
      await button(page, "Review update").waitFor();
    } else {
      await button(page, "Updates").click();
      s.region = page.getByRole("region", { name: "Workspace updates" });
      await button(s.region, "Check for updates").click();
      await button(s.region, "Review Longhorn update").click();
      await s.region.getByText("Signature verified").waitFor();
    }
    return s;
  }
  test("CD-BUG-0079 a newly available console version has its own reminder", async (t) => {
    const s = await open(t),
      p = s.page,
      remind = button(p, "Remind me in 7 days");
    await remind.click();
    await remind.waitFor({ state: "hidden" });
    s.status = { ...initial, target: "1.5.1" };
    await button(p, "Check now").click();
    await p.getByText("1.5.1", { exact: true }).waitFor();
    const offered = await remind.isVisible();

    await p.reload();
    await p.getByText("1.5.1", { exact: true }).waitFor();

    assert.ok(offered);
  });
  test("CD-BUG-0077 an expired console review retires the old upgrade action", async (t) => {
    const s = await open(t),
      p = s.page;
    s.reject = true;
    await button(p, "Review update").click();
    const apply = button(p, "Upgrade to 1.5.0");
    await apply.click();
    await p.getByRole("alert").filter({ hasText: "Review expired" }).waitFor();

    if ((await apply.isVisible()) && (await apply.isEnabled()))
      await Promise.all([p.waitForResponse("**/updates/apply"), apply.click()]);

    assert.equal(s.posts.length, 1);
    await button(p, "Refresh status").click();
    await button(p, "Review update").waitFor();
    assert.equal(await apply.count(), 0);
  });
  test("CD-BUG-0078 superseded console operation recovers the latest status", async (t) => {
    const s = await open(t),
      p = s.page;
    await button(p, "Review update").click();
    await Promise.all([p.waitForResponse("**/updates/operations/*"), button(p, "Upgrade to 1.5.0").click()]);
    await p.getByRole("heading", { name: "Checking the Helm release" }).waitFor();
    assert.ok(s.polls.includes(operation));
    s.status = { ...initial, operationId: replacement };
    s.phase = "verifying";
    await p.reload();
    const waiting = p.getByText(/Waiting for Cluster Desk to reconnect/);
    await p
      .locator(".console-update")
      .getByRole("alert")
      .or(p.getByRole("heading", { name: "Verifying startup" }))
      .first()
      .waitFor();
    if (await waiting.isVisible()) {
      await Promise.all([p.waitForResponse("**/updates/operations/*"), button(p, "Refresh status").click()]);
      await waiting.waitFor();
    }
    const automatic = s.polls.includes(replacement),
      misleading = await waiting.isVisible();

    assert.ok(automatic);
    await p.getByRole("heading", { name: "Verifying startup" }).waitFor();

    assert.equal(s.posts.length, 1);
    assert.equal(misleading, false);
  });
  test("CD-BUG-0080 rejected workspace update needs a new check and review", async (t) => {
    const s = await open(t, "market"),
      apply = button(s.region, "Apply update");
    await apply.click();
    await s.region.getByRole("alert").filter({ hasText: "Release changed" }).waitFor();

    if ((await apply.isVisible()) && (await apply.isEnabled()))
      await Promise.all([s.page.waitForResponse("**/desk/workspaces"), apply.click()]);

    assert.equal(s.posts.filter((b) => b.action === "upgrade").length, 1);
    await button(s.region, "Check for updates").waitFor();
    assert.equal(await apply.count(), 0);
  });
  test("CD-BUG-0080 workspace review retires when a refreshed inventory reports a new revision", async (t) => {
    const s = await open(t, "market"),
      p = s.page;
    const before = s.workspaceReads;
    s.row = { ...s.row, version: offer.release, revision: "two", state: "installed" };
    await Promise.all([p.waitForResponse("**/desk/workspaces"), button(p, "Refresh").click()]);
    await p.waitForFunction(() => !document.querySelector(".workspace-updates [role=status]"));
    await p.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    const apply = button(s.region, "Apply update");

    const armed = (await apply.isVisible()) && (await apply.isEnabled());

    assert.ok(s.workspaceReads > before);
    assert.equal(armed, false);
  });
  test("Cancelling the console and workspace reviews submits neither change", async (t) => {
    const c = await open(t);
    await button(c.page, "Review update").click();
    await button(c.page, "Cancel").click();
    await button(c.page, "Review update").waitFor();
    assert.deepEqual(c.posts, []);
    const w = await open(t, "market");
    await button(w.region, "Cancel").click();
    await button(w.region, "Check for updates").waitFor();
    assert.deepEqual(
      w.posts.map((x) => x.action),
      ["review"],
    );
  });
}

export default function register() {
  registerUpdateRegressions({ base: () => base, newContext });
}
