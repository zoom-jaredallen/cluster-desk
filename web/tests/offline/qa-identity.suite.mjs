import { immutable } from "../fixtures/immutable.mjs";
import { dnsFixture } from "../fixtures/dns.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";
import { readFile } from "node:fs/promises";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (page, name) => page.getByRole("button", { name, exact: true });
const link = (page, name) => page.getByRole("link", { name, exact: true });
const query = (page) => new URLSearchParams(page.url().split("?")[1]);
const alert = (page) => page.getByRole("alert").filter({ hasText: /replaced/i });

// Watch both paths so the pre-fix failure records an exposed action rather than a timeout.
async function expectReplacement(page, ...actions) {
  const warning = alert(page);
  await warning.or(button(page, actions[0])).first().waitFor();
  for (const action of actions) assert.equal(await button(page, action).count(), 0, action);
  await warning.waitFor();
}

const workload = immutable({
  name: "web", namespace: "lab", kind: "Deployment", uid: "live",
  generation: 4, observedGeneration: 4, health: "Failed", strategy: "RollingUpdate",
  desired: 1, updated: 1, ready: 0, available: 0,
});
const detail = (workload) => ({
  workload, restart: true, rollback: true, historyState: "available", podState: "available",
  pods: [], revisions: [{ name: "web-old", uid: "rs-id", resourceVersion: "17",
    revision: "1", ready: 0, current: false, rollback: true }],
});
const rolloutURL = "/#/rollouts?namespace=lab&scope=lab&kind=Deployment&workload=web";
const rolloutRead = "**/api/v1/operations/rollouts/lab/Deployment/web";
const rolloutWrite = "**/api/v1/namespaces/lab/operations/rollouts/Deployment/web";
const rollback = "Review rollback to revision 1";

function identityTests({ storageFixture, dnsFixture, base }) {
  test("CD-BUG-0052 Rollouts guards both actions across replacement and reselection", async (t) => {
    const { page, reply } = await storageFixture(t);
    let live = workload;
    await reply("operations/rollouts?*", { state: "available", items: [workload], sources: [] });
    await page.route(rolloutRead, r => r.fulfill({ json: detail(live) }));
    const writes = [];
    await page.route(rolloutWrite, r => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 409, json: { message: "Changed." } });
    });
    await page.goto(base() + rolloutURL + "&uid=original&tab=history");
    await expectReplacement(page, rollback, "Review restart");
    assert.deepEqual(writes, []);
    await link(page, "Back to Rollouts").click();
    await link(page, "web").waitFor();
    assert.equal(query(page).has("uid"), false);
    await link(page, "web").click();
    await button(page, "Review restart").waitFor();
    assert.equal(query(page).get("uid"), workload.uid);
    await link(page, "Revision history").click();
    await button(page, rollback).waitFor();
    assert.equal(query(page).get("uid"), workload.uid);
    live = { ...workload, uid: "another" };
    await button(page, "Refresh").click();
    await alert(page).waitFor();
    await expectReplacement(page, rollback, "Review restart");
    assert.deepEqual(writes, []);
  });

  test("CD-BUG-0006 snapshot actions stay bound to the listed UID across Back and refresh", async (t) => {
    const { page } = await storageFixture(t);
    const snap = { name: "archive", namespace: "lab", uid: "original", sourceClaim: "data",
      kind: "snapshot", status: "ready", retentionPolicy: "Delete", managed: true,
      deletable: true, restorable: true, binding: "verified" };
    let live = snap;
    await page.route("**/api/v1/storage/snapshots?*", r =>
      r.fulfill({ json: { state: "available", items: [live] } }));
    await page.route("**/api/v1/namespaces/lab/storage/snapshots/archive", r =>
      r.fulfill({ json: live }));
    const writes = [];
    await page.route("**/api/v1/namespaces/lab/storage/snapshots", r => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 409, json: { message: "Changed." } });
    });
    const root = base() + "/#/snapshots?namespace=lab";
    await page.goto(root);
    const row = link(page, "archive");
    await row.waitFor();
    live = { ...snap, uid: "replacement" };
    await row.click();
    await expectReplacement(page, "Delete snapshot", "Restore to new claim");
    assert.equal(query(page).get("uid"), snap.uid);
    await link(page, "Back to Volume snapshots").click();
    await row.waitFor();
    assert.equal(query(page).has("uid"), false);
    await page.goBack();
    await expectReplacement(page, "Delete snapshot", "Restore to new claim");
    await link(page, "Back to Volume snapshots").click();
    await row.click();
    await button(page, "Delete snapshot").waitFor();
    assert.equal(query(page).get("uid"), live.uid);
    await button(page, "Restore to new claim").waitFor();
    // A legacy name-only bookmark initially binds to the first observed snapshot.
    await page.goto(root + "&scope=lab&snapshot=archive");
    await button(page, "Delete snapshot").waitFor();
    live = { ...snap, uid: "third" };
    await button(page, "Refresh snapshot").click();
    await alert(page).waitFor();
    await expectReplacement(page, "Delete snapshot", "Restore to new claim");
    assert.deepEqual(writes, []);
  });

  test("CD-BUG-0053 policy links detect replaced quotas and limit ranges before editing", async (t) => {
    const { page } = await storageFixture(t);
    let items = [
      { name: "budget", kind: "ResourceQuota", quota: [{ resource: "pods", hard: "12", editable: true }] },
      { name: "limits", kind: "LimitRange", entries: [{ type: "Container", field: "min", resource: "cpu", value: "10m" }] },
    ].map(p => ({ ...p, uid: p.name, namespace: "lab", managed: true, resourceVersion: "5" }));
    await page.route("**/api/v1/operations/limits?*", r => r.fulfill({
      json: { items, quotaState: "available", limitRangeState: "available", writable: true },
    }));
    const writes = [];
    await page.route("**/api/v1/namespaces/lab/operations/limits/change", r => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 409, json: { message: "Changed." } });
    });
    const root = base() + "/#/limits?namespace=lab&scope=lab";
    for (const name of ["budget", "limits"]) {
      await page.goto(root);
      const row = link(page, name);
      await row.waitFor();
      items = items.map(p => p.name === name ? { ...p, uid: p.uid + "-new" } : p);
      await row.click();
      await expectReplacement(page, "Edit policy", "Remove policy");
      assert.equal(query(page).get("uid"), name);
      await link(page, "Policies in lab").click();
      await row.waitFor();
      assert.equal(query(page).has("uid"), false);
      items = items.map(p => ({ ...p, resourceVersion: "6" }));
      await row.click();
      await button(page, "Edit policy").waitFor();
      await button(page, "Remove policy").waitFor();
      assert.equal(query(page).get("uid"), name + "-new");
    }
    assert.deepEqual(writes, []);
  });

  test("CD-BUG-0054 a rollout conflict requires fresh details before re-review", async (t) => {
    const { page } = await storageFixture(t);
    let live = workload;
    const reads = [], writes = [];
    await page.route(rolloutRead, r => {
      reads.push(live.generation);
      return r.fulfill({ json: detail(live) });
    });
    await page.route(rolloutWrite, r => {
      const body = r.request().postDataJSON();
      writes.push(body);
      if (body.targetGeneration !== live.generation)
        return r.fulfill({ status: 409, json: { message: "Workload changed. Refresh and review again." } });
      return r.fulfill({ json: {
        ...live, operation: "rollback", state: "review", token: "reviewed",
        expires: Math.floor(Date.now() / 1000) + 300, impact: ["Replace Pods"],
      } });
    });
    await page.goto(base() + rolloutURL + "&uid=live&tab=history");
    const admission = button(page, "Run admission review");
    const confirm = page.getByLabel("Type web to confirm");
    await button(page, rollback).click();
    await admission.click();
    await confirm.fill("web");
    live = { ...workload, generation: 5, observedGeneration: 5 };
    await button(page, "Confirm rollback").click();
    await page.getByRole("alert").filter({ hasText: "Workload changed." }).waitFor();
    assert.equal(await confirm.count(), 0);
    assert.equal(await admission.count(), 0, "Retry would reuse the stale selection");
    await button(page, "Refresh workload").click();
    await button(page, rollback).click();
    await admission.click();
    await confirm.waitFor();
    assert.equal(await confirm.inputValue(), "");
    assert.deepEqual(reads, [4, 5]);
    assert.deepEqual(writes.map(w => [w.targetGeneration, !!w.confirm]), [[4, false], [4, true], [5, false]]);
  });

  const path = "**/lab/vms/debian-test/recovery";
  const snapshot = immutable({ action: "snapshot", name: "before", uid: "snap", phase: "Ready", restorable: true });
  async function recovery(t, handle) {
    const { page, reply } = await storageFixture(t);
    await reply("capabilities*", { modules: [], features: ["vms", "disks"] });
    await page.route(path, handle);
    await page.goto(base() + "/#/vms?namespace=lab");
    await button(page, "debian-test").click();
    await link(page.getByRole("navigation", { name: "VM sections" }), "Recovery").click();
    await page.getByText("Snapshots and clones", { exact: true }).click();
    return page.locator(".vm-recovery");
  }

  test("CD-BUG-0015 pending copies block a repeated VM restore after an interrupted response", async (t) => {
    let pending;
    const writes = [];
    const panel = await recovery(t, r => {
      if (r.request().method() === "GET")
        return r.fulfill({ json: { operations: pending ? [pending, snapshot] : [snapshot] } });
      writes.push(r.request().postDataJSON());
      pending = { action: "restore", name: "copy-request", target: "copy", uid: "job",
        snapshot: snapshot.name, phase: "RestoreInProgress", restorable: false };
      return r.abort("connectionreset");
    });
    await panel.page().route(path + "/before/disks?*", r => r.fulfill({ json: {
      snapshot: "before", snapshotUID: "snap", coverage: "complete",
      observedAt: "2026-12-28T00:00:00Z", volumes: [{ name: "boot", state: "ready" }],
    } }));
    await button(panel, "Restore to new VM from before").click();
    const target = panel.getByLabel("New VM name");
    await target.fill("copy");
    const submit = button(panel, "Restore snapshot");
    await submit.click();
    await panel.getByRole("alert").filter({ hasText: "Outcome unknown" }).waitFor();
    await button(panel, "Refresh status").click();
    await panel.getByText("RestoreInProgress", { exact: true }).waitFor();
    await panel.getByText("Disk coverage", { exact: true }).waitFor();
    assert.ok(await submit.isDisabled(), "A matching copy is in progress");
    await panel.getByText(/already in progress/).waitFor();
    await target.fill("other");
    assert.ok(await submit.isEnabled());
    await target.fill("copy");
    assert.ok(await submit.isDisabled());
    pending.phase = "Failed";
    await button(panel, "Refresh status").click();
    await panel.getByText("Failed", { exact: true }).waitFor();
    await panel.getByText("Disk coverage", { exact: true }).waitFor();
    assert.ok(await submit.isEnabled());
    assert.equal(writes.length, 1);
  });

  test("CD-BUG-0016 withdrawing snapshot readiness disarms VM rollback", async (t) => {
    let current = snapshot;
    const writes = [];
    const panel = await recovery(t, r => r.fulfill({ json: { operations: [current] } }));
    await panel.page().route(path + "/before", r => {
      if (r.request().method() !== "GET") writes.push(r.request().method());
      return r.fulfill({ json: { vmVersion: "1", snapshotUID: "snap", snapshotVersion: "4",
        policy: "Delete", restores: [], currentDisks: ["boot"] } });
    });
    const review = button(panel, "Review snapshot before");
    const start = button(panel, "Roll back VM");
    await review.click();
    await start.click();
    const name = panel.getByLabel("Type debian-test", { exact: true });
    const consent = panel.getByLabel(/I have verified a separate backup/);
    const confirm = button(panel, "Confirm rollback");
    await name.fill("debian-test");
    await consent.check();
    assert.ok(await confirm.isEnabled());
    current = { ...snapshot, phase: "Deleting", restorable: false };
    await button(panel, "Refresh status").click();
    await panel.getByText("Deleting", { exact: true }).waitFor();
    assert.equal(await confirm.count(), 0);
    current = snapshot;
    await button(panel, "Refresh status").click();
    await panel.getByText("Ready", { exact: true }).waitFor();
    assert.equal(await start.count(), 0);
    await review.click();
    await start.click();
    assert.equal(await name.inputValue(), "");
    assert.equal(await consent.isChecked(), false);
    assert.deepEqual(writes, []);
  });

  for (const source of ["pods", "archive"]) {
    test("CD-BUG-0021 invalidate " + source + " log queries when discovery changes", { timeout: 20000 }, async (t) => {
      const { page } = await storageFixture(t);
      await page.clock.install();
      let changed = false;
      const queries = [];
      const held = Promise.withResolvers();
      await page.route("**/logbook/targets?*", r => r.fulfill({ json: {
        state: "available", archive: changed ? "disabled" : "available",
        pods: [{ namespace: "lab", pod: "alpha", uid: changed ? "new" : "old", containers: ["app"] }],
      } }));
      const result = text => ({
        state: "available", streams: [], observedAt: "2026-12-26T14:35:00Z",
        lines: [{ namespace: "lab", pod: "alpha", container: "app", text, timestamp: "2026-12-26T14:34:00Z" }],
      });
      await page.route("**/logbook/search", r => {
        queries.push(r.request().postDataJSON());
        if (queries.length === 2 && source === "pods") return held.resolve(r);
        return r.fulfill({ json: result(changed ? "Replacement" : "Original") });
      });
      await page.goto(base() + "/#/logs?namespace=lab");
      const pick = page.getByRole("checkbox", { name: "Select lab/alpha/app" });
      const search = button(page, source === "pods" ? "Search Pod logs" : "Search archive");
      if (source === "archive") await button(page, "Loki archive").click();
      else await pick.check();
      await page.getByLabel("Text contains").fill("signal");
      await search.click();
      await page.getByText("Original", { exact: true }).waitFor();
      if (source === "pods") {
        await button(page, "Start auto-refresh").click();
        await page.clock.fastForward(11000);
        await held.promise;
      }
      changed = true;
      await button(page.locator(".topbar"), "Refresh").click();
      if (source === "archive") {
        await page.getByText("The Loki archive is disabled.").waitFor();
      } else {
        await page.getByText(/A selected stream is no longer in the inventory/).waitFor();
        await (await held.promise).fulfill({ json: result("Obsolete stream") });
        await page.clock.fastForward(11000);
      }
      assert.equal(await button(page, "Refresh results").count(), 0);
      assert.equal(await page.getByText("Obsolete stream").count(), 0);
      assert.equal(queries.length, source === "pods" ? 2 : 1);
      if (source === "pods") {
        await button(page, "Clear selection").click();
        await pick.check();
        await search.click();
        await page.getByText("Replacement", { exact: true }).waitFor();
        assert.equal(queries.at(-1).targets[0].uid, "new");
      }
    });
  }

  async function maintenance(t, unavailable = "") {
    const { page, reply } = await storageFixture(t);
    await reply("session", { mode: "cluster", authenticated: true, writable: true });
    await reply("catalog", { entries: [{
      id: "cert-manager", moduleId: "certificates", name: "cert-manager", description: "Issue certificates",
      version: "v1.21.3", state: "detected", checks: [],
    }] });
    await page.route("**/catalog/cert-manager/plan*", r => {
      const action = new URL(r.request().url()).searchParams.get("action");
      return r.fulfill({ json: {
        package: "cert-manager", state: "installed", revision: "4", version: "v1.21.3",
        owner: "Standalone Helm release cert-manager/cert-manager", checks: [], effects: [], recovery: [],
        maintenanceAvailable: !(action && unavailable), change: "upgrade",
        installation: !action ? undefined : unavailable ? { state: "unavailable", message: unavailable } : {
          state: "review", action, review: "review-" + action, clusterUID: "cluster",
          message: "Review before proceeding", expiresAt: new Date(Date.now() + 300000).toISOString(),
        },
      } });
    });
    await page.goto(base() + "/#/marketplace");
    await button(page, "Updates").click();
    await button(page, "Check versions of cert-manager").click();
    const dialog = page.getByRole("dialog");
    await button(dialog, "Review upgrade").click();
    return dialog;
  }

  test("CD-BUG-0022 lifecycle refresh cannot discard a submitting upgrade", { timeout: 20000 }, async (t) => {
    const dialog = await maintenance(t);
    const held = Promise.withResolvers();
    const writes = [];
    await dialog.page().route("**/catalog/cert-manager/installation", r => {
      if (r.request().method() === "GET") return r.fulfill({ json: {
        state: "ready", action: "upgrade", id: "job", message: "Upgrade complete",
      } });
      writes.push(r.request().postDataJSON().action);
      return held.resolve(r);
    });
    await dialog.getByRole("checkbox", { name: /cluster-wide/ }).check();
    await dialog.getByRole("textbox", { name: /to confirm/ }).fill("cert-manager");
    await button(dialog, "Upgrade cert-manager").click();
    const submit = await held.promise;
    const refresh = button(dialog, "Refresh lifecycle report");
    try {
      await dialog.getByText(/Verifying the reviewed plan/).waitFor();
      if (await refresh.isEnabled()) {
        await refresh.click();
        await button(dialog, "Review controller removal").waitFor();
      }
      assert.equal(await button(dialog, "Review controller removal").count(), 0);
    } finally {
      await submit.fulfill({ status: 202, json: {
        state: "running", action: "upgrade", id: "job", message: "Checking ownership",
      } });
    }
    await dialog.getByText("Upgrade complete").waitFor();
    assert.ok(await refresh.isEnabled());
    assert.deepEqual(writes, ["upgrade"]);
  });

  test("CD-BUG-0023 unavailable maintenance displays the installer reason", async (t) => {
    const reason = "Another administrator is changing cert-manager.";
    const dialog = await maintenance(t, reason);
    const alert = dialog.getByRole("alert");
    await alert.waitFor();
    assert.ok((await alert.innerText()).includes(reason));
    assert.equal(await button(dialog, "Upgrade cert-manager").count(), 0);
    assert.equal(await dialog.getByRole("checkbox").count(), 0);
  });

  const dns = "/#/dns?destination=lab-dns";
  async function dnsDraft(page, name, type, value) {
    await page.goto(base() + dns);
    await button(page, "Create record").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox", { name: "Name", exact: true }).fill(name);
    await dialog.locator("select").filter({ has: page.locator("option", { hasText: /^AAAA$/ }) }).selectOption(type);
    await dialog.getByLabel("Targets", { exact: true }).fill(value);
    await button(dialog, "Review change").click();
    await button(dialog, "Apply record").click();
  }

  test("CD-BUG-0046 DNS verifies equivalent IPv6 answers and rejects different addresses", async (t) => {
    const { page, row, requests } = await dnsFixture(t);
    row.values = ["2001:db8::42"];
    await dnsDraft(page, "ipv6", "AAAA", "2001:0db8:0000:0000:0000:0000:0000:0042");
    await button(page, "Check answer").click();
    const verdict = page.getByRole("heading", { name: /The DNS answer/ });
    await verdict.waitFor();
    assert.equal(await verdict.innerText(), "The DNS answer matches");
    row.values = ["2001:db8::43"];
    await button(page, "Check again").click();
    await page.getByRole("heading", { name: "The DNS answer differs" }).waitFor();
    assert.deepEqual(requests.map(r => r.op), ["review", "apply", "lookup", "lookup"]);
  });

  test("CD-BUG-0047 DNS Diagnostics follows a new bookmark for the same destination", async (t) => {
    const { page, requests } = await dnsFixture(t);
    const url = base() + dns + "&tab=diagnostics&lookup=";
    const name = page.getByRole("textbox", { name: "Name", exact: true });
    await page.goto(url + "alpha.pods.home.arpa&type=A");
    assert.equal(await name.inputValue(), "alpha.pods.home.arpa");
    await page.goto(url + "beta.pods.home.arpa&type=AAAA");
    await page.waitForFunction(() => document.querySelector(".dns-query select")?.value === "AAAA", null, { timeout: 3000 });
    assert.equal(await name.inputValue(), "beta.pods.home.arpa");
    await button(page, "Check answer").click();
    await button(page, "Check again").waitFor();
    assert.deepEqual(requests, [{ op: "lookup", body: {
      destination: "lab-dns", name: "beta.pods.home.arpa", type: "AAAA",
    } }]);
  });

  test("CD-BUG-0048 a late DNS apply cannot redirect away from Dashboard", { timeout: 20000 }, async (t) => {
    const { page } = await dnsFixture(t);
    const held = Promise.withResolvers();
    let writes = 0;
    await page.route("**/api/v1/dns/apply", r => {
      writes++;
      held.resolve(r);
    });
    await page.goto(base() + "/#/dashboard");
    await page.locator('main[data-page="dashboard"]').waitFor();
    await dnsDraft(page, "alpha", "A", "192.0.2.9");
    const apply = await held.promise;
    await page.goBack();
    await page.locator('main[data-page="dashboard"]').waitFor();
    const finished = page.waitForEvent("requestfinished", req => req === apply.request());
    await apply.fulfill({ json: { message: "Source saved." } });
    await finished;
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    assert.equal(new URL(page.url()).hash, "#/dashboard");
    assert.equal(writes, 1);
  });

  async function certs(t) {
    const { page, reply } = await storageFixture(t);
    await reply("capabilities*", { modules: ["workloads", "certificates"], features: ["workloads", "certificates"] });
    const first = {
      name: "leaf", namespace: "lab", uid: "cert-one", resourceVersion: "3", revision: 2,
      status: "ready", conditions: [], source: "clusterDesk", owner: "Direct", renewal: "scheduled",
      issuer: { kind: "Issuer", name: "private", namespace: "lab", group: "cert-manager.io" },
      secretName: "leaf-tls", dnsNames: ["leaf.example.test"], renewalTime: "2031-02-15T10:00:00Z",
    };
    await reply("certificates?*", { state: "available", items: [
      first, { ...first, name: "second", uid: "cert-two", renewalTime: "2031-03-25T10:00:00Z" },
    ] });
    return { page, first };
  }

  test("CD-BUG-0030 a lost batch renewal response allows a status check without retrying the write", async (t) => {
    const { page, first } = await certs(t);
    const changes = [];
    let current = first;
    await page.route("**/namespaces/lab/certificates/leaf", r => r.fulfill({ json: current }));
    await page.route("**/namespaces/lab/pki/change", r => {
      const body = r.request().postDataJSON();
      changes.push(!!body.confirm);
      if (body.confirm) {
        current = { ...first, resourceVersion: "4", revision: 3 };
        return r.abort("connectionreset");
      }
      return r.fulfill({ json: {
        state: "review", summary: "Plan", warnings: [], token: "leaf-renew", expires: Math.floor(Date.now() / 1000) + 180,
      } });
    });
    await page.goto(base() + "/#/certificates?namespace=lab");
    await page.getByLabel("Select leaf in lab").check();
    await button(page, "Review batch renewal").click();
    const dialog = page.getByRole("dialog", { name: "Batch renewal" });
    await button(dialog, "Review selected certificates").click();
    await dialog.getByLabel(/Type renew 1/).fill("renew 1");
    await button(dialog, "Renew 1 certificate").click();
    await dialog.getByText(/Outcome unknown/).waitFor();
    assert.equal(await dialog.getByText("Failed", { exact: true }).count(), 0);
    assert.equal(await button(dialog, "Review remaining certificates").count(), 0);
    const check = button(dialog, "Check status");
    await check.click();
    await dialog.getByText(/Revision 3/).waitFor();
    current = { ...current, uid: "replacement", revision: 4 };
    await check.click();
    await dialog.getByText(/certificate identity changed/i).waitFor();
    assert.equal(await dialog.getByText(/Revision [34]/).count(), 0);
    assert.deepEqual(changes, [false, true]);
  });

  test("CD-BUG-0031 Next event in Month leaves Agenda on the subsequently selected month", async (t) => {
    const { page } = await certs(t);
    await page.clock.setFixedTime(new Date("2031-01-01T12:00:00Z"));
    await page.goto(base() + "/#/certificates?namespace=lab&tab=calendar&day=2031-01-01");
    await button(page, "Next event").click();
    await page.getByRole("heading", { name: "February 2031", exact: true }).waitFor();
    await button(page, "Next month").click();
    await page.getByRole("heading", { name: "March 2031", exact: true }).waitFor();
    await button(page, "Agenda").click();
    const date = label => page.getByLabel(label, { exact: true }).inputValue();
    assert.deepEqual([await date("From"), await date("Through")], ["2031-03-01", "2031-03-31"]);
    const download = page.waitForEvent("download");
    await button(page, "Download calendar snapshot").click();
    const data = await readFile(await (await download).path(), "utf8");
    assert.match(data, /cert-two-renewal/);
    assert.doesNotMatch(data, /cert-one-renewal/);
  });
}

export default function register() {
  identityTests({ storageFixture, dnsFixture, base: () => base });
}
