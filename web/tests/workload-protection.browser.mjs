import assert from "node:assert/strict";
import { test } from "node:test";

const now = "2026-12-28T04:30:00Z";
const workload = {
  namespace: "lab",
  kind: "Deployment",
  name: "fieldnotes",
  uid: "app",
  resourceVersion: "42",
  state: "included",
};
const point = {
  sourceClaim: "fieldnotes-data",
  startupEligible: true,
  id: "a".repeat(32),
  action: "backup",
  state: "complete",
  detail: "Off-cluster snapshot recorded.",
  snapshot: "b".repeat(64),
  checksum: "c".repeat(64),
  createdAt: now,
  completedAt: now,
};
const button = (p, name) => p.getByRole("button", { name, exact: true });

export function protectionTests({ fixture, base }) {
  async function open(t, { writable = true, width = 1440, colorScheme = "light", archived = false } = {}) {
    const { page } = await fixture(t);
    const state = { page, writable, policy: "none", partial: !writable, operations: [point], posts: [], reads: 0 };
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme });
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          authenticated: true,
          mode: "managed",
          role: "administrator",
          username: "owner",
          writable: true,
          allNamespaceAdmin: true,
        },
      }),
    );
    await page.route("**/api/v1/capabilities*", (r) => r.fulfill({ json: { modules: ["workloads"] } }));
    await page.route("**/modules/workloads*", (r) =>
      r.fulfill({
        json: {
          module: "workloads",
          warnings: [],
          items: archived ? [] : [{ ...workload, fields: {}, status: "Ready", detail: "" }],
        },
      }),
    );
    await page.route("**/workloads/deployments/fieldnotes", (r) =>
      r.fulfill({
        json: {
          ...workload,
          containers: [{ name: "api", image: "fixture" }],
          actions: ["scale"],
          replicas: 1,
          revisions: [],
        },
      }),
    );
    const verifyFixture = {
      ...point,
      id: "d".repeat(32),
      action: "verify",
      detail: "Archived bytes verified on fresh storage.",
      destinationNamespace: "garden-drill",
      destinationName: "notes-reader-v2",
      claim: "notes-reader-v2-data",
    };
    await page.route("**/lab/protection**", async (route) => {
      const req = route.request();
      const path = new URL(req.url()).pathname;
      if (path.endsWith("/protection")) {
        state.reads++;
        if (archived && !new URL(req.url()).search)
          return route.fulfill({
            json: { workloads: [{ ...workload, state: "archived" }], warnings: [], writable: true },
          });
        return route.fulfill({
          json: {
            workload,
            workloads: [],
            state: state.partial ? "partial" : "protected",
            observedAt: now,
            consistency: "live filesystem copy",
            covered: [workload, { kind: "PersistentVolumeClaim", name: "fieldnotes-data", state: "included" }],
            excluded: [{ kind: "Secret", name: "db-access", state: "reference", detail: "Supply independently." }],
            warnings: state.partial ? ["Service discovery is incomplete."] : [],
            backupBlockers: [],
            restoreBlockers: [],
            writable: state.writable,
            policy: { state: state.policy, detail: "Repository retention stays with its owner." },
            latestBackup: point,
            operations: state.operations,
          },
        });
      }
      if (req.method() === "GET") {
        return route.fulfill({ json: state.operations.find((op) => path.endsWith(op.id)) ?? verifyFixture });
      }
      const body = req.postDataJSON();
      state.posts.push(body);
      assert.equal(req.headers()["x-clusterdesk-request"], "1");
      if (path.endsWith("/review")) {
        state.last = body;
        const confirm = body.destinationNamespace
          ? `${body.destinationNamespace}/${body.destinationName}`
          : "fieldnotes";
        return route.fulfill({
          json: {
            operation: { id: body.requestId, action: body.action, state: "review", detail: "", createdAt: now },
            confirm,
            reviewId: "review-1",
            expiresAt: now,
            changes: ["Inspect the reviewed destination and repository."],
            recovery: "Keep the source and all recovery points.",
          },
        });
      }
      assert.equal(body.reviewId, "review-1");
      const inReview = state.last;
      assert.equal(body.requestId, inReview.requestId);
      if (inReview.action === "schedule") state.policy = "active";
      if (inReview.action === "suspend") state.policy = "suspended";
      const result = {
        ...verifyFixture,
        id: body.requestId,
        action: inReview.action,
        detail:
          inReview.action === "restore"
            ? "Archive integrity passed. The private application failed readiness."
            : verifyFixture.detail,
        state: inReview.action === "restore" ? "failed" : "complete",
      };
      state.operations.unshift(result);
      return route.fulfill({ json: result });
    });
    await page.goto(base() + "/#/workloads?namespace=lab&kind=Deployment");
    if (archived) {
      const archives = button(page, "Archived Deployments");
      await archives.waitFor({ timeout: 5000 });
      assert.equal(state.reads, 0);
      await archives.click();
      await button(page, "fieldnotes").click({ timeout: 4000 });
      await page.getByRole("heading", { name: "Recovery points" }).waitFor({ timeout: 4000 });
      return state;
    }
    await button(page, "fieldnotes").click();
    await page.getByRole("tab", { name: "Health", exact: true }).waitFor();
    assert.equal(state.reads, 0);
    await page.getByRole("tab", { name: "Recovery", exact: true }).click();
    await page.getByRole("heading", { name: "Recovery points" }).waitFor();
    return state;
  }
  async function confirm(page, value, label) {
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(`Type ${value} to confirm`).fill(value);
    await button(dialog, label).click();
    await dialog.waitFor({ state: "hidden" });
  }
  test("M6-F13-B reopens a retained point after the Deployment is gone", async (t) => {
    const { page, reads, posts } = await open(t, { archived: true, width: 390, colorScheme: "dark" });
    assert.equal(reads, 2);
    await button(page, "Verify fresh restore").click({ timeout: 4000 });
    await page.getByLabel("Rehearsal namespace", { exact: true }).waitFor({ timeout: 4000 });
    await page.keyboard.press("Escape");
    await button(page, "Verify fresh restore").waitFor({ timeout: 4000 });
    assert.deepEqual(posts, []);
  });
  test("M6-F13-A shows partial recovery coverage and independently supplied Secrets on mobile", async (t) => {
    const { page, posts } = await open(t, { writable: false, width: 390, colorScheme: "dark" });
    await page.getByText("Partial coverage", { exact: true }).waitFor();
    await page.getByText("Service discovery is incomplete.", { exact: true }).waitFor();
    await page.getByText("db-access", { exact: true }).waitFor();
    assert.equal(await button(page, "Back up now").count(), 0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    assert.deepEqual(posts, []);
  });
  test("M6-F13-B separates byte verification from private HTTP startup and supports review cancellation", async (t) => {
    const { page, posts } = await open(t);
    const trigger = button(page, "Verify fresh restore");
    await trigger.click();
    await page.keyboard.press("Escape");
    assert.equal(await trigger.evaluate((el) => el === document.activeElement), true);
    assert.deepEqual(posts, []);
    await trigger.click();
    const form = page.getByRole("dialog");
    await form.getByLabel("Repository Secret").fill("desk-repo-drill");
    await form.getByLabel("Rehearsal namespace").fill("garden-drill");
    await form.getByLabel("Rehearsal name", { exact: true }).fill("notes-reader-v2");
    await form.getByLabel("Fresh claim storage class").fill("local-path");
    await button(form, "Review verify").click();
    await confirm(page, "garden-drill/notes-reader-v2", "Apply verify");
    await button(page, "Start private application").click();
    await button(form, "Review private startup").click();
    await confirm(page, "garden-drill/notes-reader-v2", "Apply private startup");
    await page.getByRole("status").filter({ hasText: "private application failed readiness" }).waitFor();
    assert.deepEqual(
      posts.filter((v) => v.action).map((v) => v.action),
      ["verify", "restore"],
    );
  });
  test("M6-F13-C reviews schedule and suspend while retaining the last point", async (t) => {
    const { page, posts } = await open(t);
    await button(page, "Schedule backups").click();
    const form = page.getByRole("dialog");
    await form.getByLabel("Repository Secret").fill("desk-repo-default");
    await form.getByLabel("Backup frequency").selectOption("0 2 * * *");
    await button(form, "Review schedule").click();
    await confirm(page, "fieldnotes", "Apply schedule");
    await button(page, "Suspend schedule").click();
    await button(form, "Review suspend").click();
    await confirm(page, "fieldnotes", "Apply suspend");
    await page.getByText("Suspended", { exact: false }).first().waitFor();
    await page.getByText("Off-cluster snapshot recorded.", { exact: true }).waitFor();
    assert.deepEqual(
      posts.filter((v) => v.action).map((v) => v.action),
      ["schedule", "suspend"],
    );
  });
}
