import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { candidate, capture, current, local, openFleet, respond, west } from "./fleet.suite.mjs";

const pin = letter => "registry.example.test/fieldnotes@sha256:" + letter.repeat(64);
// Generate timestamps on response. The full browser suite can run longer than a review.
const expiry = () => new Date(Date.now() + 120_000).toISOString();
const origin = immutable({
  sourceId: west.id, namespace: candidate.namespace, name: candidate.name, uid: candidate.uid,
  resourceVersion: "42", container: candidate.container, image: pin("b"),
  indexDigest: "sha256:" + "b".repeat(64), platforms: ["linux/arm64", "linux/amd64"],
  destinationId: local.id, get expiresAt() { return expiry(); }, proof: "sensitive-attestation-fixture",
});
export const report = immutable({
  destinationId: local.id, namespace: current.namespace, name: current.name, uid: current.uid,
  container: current.container, currentImage: current.image, proposedImage: origin.image,
  owner: "Standalone", retained: ["Destination replicas and PVCs remain in place."],
  checks: ["ARM64 image verified."],
});
export const reviewed = immutable({
  ...report, source: origin, phase: "reviewed", reviewId: "review-fixed", confirmation: "ea-73/lab",
  get expiresAt() { return expiry(); },
});

export async function prepare(page) {
  await page.getByRole("button", { name: "Compare fieldnotes · web", exact: true }).click();
  await page.getByRole("button", { name: "Choose source release" }).click();
  await page.getByRole("button", { name: "Choose fieldnotes · lab · web · Harbour · we-41" }).click();
  await page.getByRole("button", { name: "Review promotion", exact: true }).click();
}

function registerPromotionBrowserTests(helpers) {
  test("M8-F16 independent sessions and Back never recover a previous promotion draft", async t => {
    let writes = 0;
    let leavingStream;
    const [first, other] = await Promise.all([
      openFleet(t, helpers, {
        // Firefox reports a deliberate EventSource.close() as NS_ERROR_ABORT.
        expectedAbort: request => request === leavingStream,
        async configure(page) {
          await page.route("**/api/v1/namespaces/lab/promotions/**", route => {
            if (!route.request().url().endsWith("/review")) writes++;
            return respond(route, reviewed);
          });
        },
      }),
      openFleet(t, helpers, { localOnly: true }),
    ]);
    const { page } = first;
    await prepare(page);
    const input = page.getByRole("textbox", { name: "Destination confirmation" });
    await input.fill("ea-73/lab");
    await other.page.getByText("Only this installation is configured.").waitFor();
    assert.equal(await other.page.getByText("we-41", { exact: true }).count(), 0);
    assert.equal(await other.page.getByRole("dialog").count(), 0);
    const streamURL = helpers.base() + "/api/v1/events";
    await page.route(streamURL, route => route.continue());
    const stream = page.waitForResponse(streamURL);
    await page.goto(helpers.base() + "/#/dashboard");
    assert.equal((await stream).status(), 200);
    await input.waitFor({ state: "detached" });
    const idle = first.calls.length;
    await page.getByRole("heading", { name: "Dashboard", exact: true }).first().waitFor();
    assert.equal(first.calls.length, idle);
    leavingStream = (await stream).request();
    await page.goBack();
    await page.getByRole("tab", { name: "Clusters" }).waitFor();
    assert.equal(await input.count(), 0);
    await prepare(page);
    await input.fill("ea-73/lab");
    await page.route("**/api/v1/session", route => respond(route,
      { authenticated: false, mode: "cluster", loginURL: "/auth/login" }));
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await input.waitFor({ state: "detached" });
    assert.equal(await page.getByRole("tab", { name: "Clusters" }).count(), 0);
    assert.equal(writes, 0);
    assert.equal(await other.page.getByRole("tab", { name: "Clusters" }).count(), 1);
  });

  test("M8-F20 Git stacks export only a reviewed comparison without credentials or submission", async t => {
    const { page } = await openFleet(t, helpers, {
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/**", route => {
          assert.ok(route.request().url().endsWith("/review"));
          return respond(route, { ...reviewed, phase: "blocked", owner: "flux-stack", reviewId: undefined,
            blockers: ["Review the image in Git."] });
        });
      },
    });
    await prepare(page);
    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export comparison" }).click({ timeout: 6000 });
    const content = await readFile(await (await download).path(), "utf8");
    const review = JSON.parse(content);
    assert.equal(review.proposedImage, origin.image);
    assert.equal(review.destination.uid, current.uid);
    assert.doesNotMatch(content, /sensitive-attestation-fixture|confirmation|reviewId|proof/);
    assert.equal(await page.getByRole("button", { name: "Confirm promotion" }).count(), 0);
  });

  test("M8-F20 a lost acknowledgement is read back and a restore needs a separate review", async t => {
    const applies = [];
    const reviews = [];
    const receipts = new Map();
    const { page } = await openFleet(t, helpers, {
      width: 320, theme: "dark",
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/**", async route => {
          const path = new URL(route.request().url()).pathname;
          const part = path.split("/").at(-1);
          if (route.request().method() === "GET") {
            return receipts.has(part)
              ? respond(route, receipts.get(part))
              : respond(route, { message: "Receipt unavailable" }, 404);
          }
          assert.equal(route.request().headers()["x-clusterdesk-request"], "1");
          const body = route.request().postDataJSON();
          assert.equal(body.uid, current.uid);
          assert.equal(body.destinationId, local.id);
          assert.equal(body.sourceUid, body.reverseOf ? undefined : candidate.uid);
          assert.equal(body.proof, undefined);
          if (part === "review") {
            reviews.push(body);
            return respond(route, body.reverseOf
              ? { ...reviewed, source: undefined, currentImage: pin("b"), proposedImage: pin("a"), reviewId: "restore-review" }
              : reviewed);
          }
          applies.push(body);
          assert.equal(body.confirmation, "ea-73/lab");
          assert.equal(body.reviewId, body.reverseOf ? "restore-review" : "review-fixed");
          const receipt = {
            ...report, source: undefined, requestId: body.requestId,
            phase: body.reverseOf ? "verified" : "failed", canReverse: !body.reverseOf,
            proposedImage: body.reverseOf ? pin("a") : pin("b"),
            checks: body.reverseOf ? ["HTTP 200 · Expected image observed"] : ["HTTP 503 after rollout"],
          };
          receipts.set(body.requestId, receipt);
          return body.reverseOf ? respond(route, receipt, 202) : route.abort("failed");
        });
      },
    });
    await prepare(page);
    const dialog = page.getByRole("dialog");
    const confirm = dialog.getByRole("textbox", { name: "Destination confirmation" });
    await confirm.fill("we-41/lab");
    assert.equal(await dialog.getByRole("button", { name: "Confirm promotion" }).isEnabled(), false);
    await confirm.fill("ea-73/lab");
    await capture(page, "promotion-confirm-mobile-dark");
    await confirm.press("Enter");
    await page.getByRole("heading", { name: "Acknowledgement lost" }).waitFor();
    assert.equal(applies.length, 1);
    await page.getByRole("button", { name: "Check receipt", exact: true }).first().click();
    await page.getByText("HTTP 503 after rollout", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Review restore", exact: true }).click();
    await confirm.fill("ea-73/lab");
    await dialog.getByRole("button", { name: "Confirm restore" }).click();
    await page.getByText("HTTP 200 · Expected image observed", { exact: true }).waitFor();
    assert.equal(applies.length, 2);
    assert.notEqual(applies[0].requestId, applies[1].requestId);
    assert.equal(reviews[1].reverseOf, applies[0].requestId);
    await page.getByRole("tab", { name: "History", exact: true }).click();
    await page.getByRole("button", { name: applies[0].requestId, exact: true }).click();
    await page.getByText("HTTP 503 after rollout", { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => Object.values(sessionStorage).join(" ").includes("sensitive-attestation-fixture")), false);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 320);
    await capture(page, "promotion-history-mobile-dark");
  });

  test("M8-F20 compatibility blockers cannot submit and changing installation clears the draft", async t => {
    let applyCount = 0;
    const { page } = await openFleet(t, helpers, {
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/**", route => {
          if (route.request().url().endsWith("/apply")) applyCount++;
          return respond(route, { ...reviewed, phase: "blocked", reviewId: undefined, checks: [], blockers: ["ARM64 unavailable for this image."] });
        });
      },
    });
    await prepare(page);
    await page.getByText("ARM64 unavailable for this image.", { exact: true }).waitFor();
    assert.equal(await page.getByRole("button", { name: "Confirm promotion" }).count(), 0);
    await capture(page, "promotion-blocked-desktop-light");
    await page.getByRole("combobox", { name: "Installation view" }).selectOption(west.id);
    assert.equal(await page.getByText("ARM64 unavailable for this image.").count(), 0);
    assert.equal(applyCount, 0);
  });

  test("M8-F20 retries an unconfirmed same-installation request and reopens restore after reload", async t => {
    const source = { ...candidate, namespace: "stage", uid: "stage-fieldnotes", namespaceUid: "ns-stage" };
    let sent;
    let currentReceipt;
    let count = 0;
    const { page } = await openFleet(t, helpers, {
      localOnly: true, apps: () => [source],
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/**", async route => {
          const url = new URL(route.request().url());
          const part = url.pathname.split("/").at(-1);
          if (route.request().method() === "GET") {
            assert.equal(part, sent.requestId);
            return respond(route, currentReceipt);
          }
          const body = route.request().postDataJSON();
          if (part === "review") {
            assert.equal(body.sourceNamespace, "stage");
            assert.equal(body.sourceId, local.id);
            return respond(route, {
              ...reviewed, source: { ...origin, sourceId: local.id, namespace: "stage", uid: source.uid },
            });
          }
          count++;
          if (sent) assert.deepEqual(body, sent);
          sent = body;
          currentReceipt = {
            ...report, requestId: body.requestId,
            phase: count === 1 ? "unconfirmed" : "verified", canReverse: count > 1,
          };
          return respond(route, currentReceipt);
        });
      },
    });
    await page.getByRole("button", { name: "Compare fieldnotes · web", exact: true }).click();
    await page.getByRole("button", { name: "Choose source release", exact: true }).click();
    await page.getByRole("button", { name: "Choose fieldnotes · stage · web · Harbour · ea-73" }).click();
    await page.getByRole("button", { name: "Review promotion", exact: true }).click();
    await page.getByRole("textbox", { name: "Destination confirmation" }).fill("ea-73/lab");
    await page.getByRole("button", { name: "Confirm promotion", exact: true }).click();
    await page.getByRole("heading", { name: "Outcome unconfirmed" }).waitFor();
    assert.equal(await page.getByRole("button", { name: "Retry original request", exact: true }).count(), 0);
    await page.getByRole("button", { name: "Check receipt", exact: true }).click();
    await page.getByRole("button", { name: "Retry original request", exact: true }).click();
    await page.getByRole("heading", { name: "Verified", exact: true }).waitFor();
    await page.reload();
    await page.getByRole("tab", { name: "History", exact: true }).click();
    await page.getByRole("button", { name: sent.requestId, exact: true }).click();
    await page.getByRole("button", { name: "Open restore workspace" }).click();
    await page.getByRole("button", { name: "Review restore", exact: true }).waitFor();
    assert.equal(count, 2);
    await capture(page, "promotion-recovery-desktop");
  });

  test("M8-F20 abandons a delayed review when the installation scope changes", async t => {
    let release;
    const pending = new Promise(resolve => { release = resolve; });
    const { page } = await openFleet(t, helpers, {
      width: 390, theme: "light",
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/review", async route => {
          await pending;
          await respond(route, reviewed).catch(() => {});
        });
      },
    });
    try {
      const request = page.waitForRequest("**/api/v1/namespaces/lab/promotions/review");
      await prepare(page);
      await request;
      await page.getByRole("combobox", { name: "Installation view" }).selectOption(west.id);
    } finally {
      release();
    }
    await page.getByRole("heading", { name: "Installations", exact: true }).waitFor();
    await page.getByRole("button", { name: "Inspect Harbour · we-41" }).waitFor();
    assert.equal(await page.getByRole("dialog").count(), 0);
    assert.equal(await page.getByRole("button", { name: "Confirm promotion", exact: true }).count(), 0);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), 390);
    await capture(page, "fleet-mobile-light");
  });

  test("M8-F20 opens Network on the exact destination Deployment", async t => {
    const { page } = await openFleet(t, helpers, {
      localOnly: true,
      async configure(page) {
        await page.route("**/api/v1/modules/workloads?*", route => respond(route, {
          items: [{ ...current, kind: "Deployment", status: "Degraded", detail: "One ready Pod" }], warnings: [],
        }));
        await page.route("**/api/v1/namespaces/lab/workload-publishing/**", route => respond(route, { message: "Publishing is unavailable" }, 403));
      },
    });
    await page.getByRole("button", { name: "Compare fieldnotes · web", exact: true }).click();
    await page.getByRole("link", { name: "Inspect route", exact: true }).click();
    const network = page.getByRole("tab", { name: "Network", exact: true });
    await network.waitFor();
    assert.equal(await network.getAttribute("aria-selected"), "true");
    assert.equal(new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("uid"), current.uid);
  });

  test("M8-F20 finds a receipt destination on the second search page and rejects a replacement UID", async t => {
    const requestId = "saved-promotion";
    const lookupPages = [];
    let replaced = true;
    const { page } = await openFleet(t, helpers, {
      localOnly: true,
      async read(url, route) {
        if (!url.pathname.endsWith("/search") || url.searchParams.get("q") !== current.uid) return;
        assert.equal(url.searchParams.get("peers"), local.id);
        assert.equal(url.searchParams.get("namespace"), current.namespace);
        const cursor = url.searchParams.get("cursor");
        lookupPages.push(cursor);
        const applications = cursor ? [{ ...current, uid: replaced ? "replacement-uid" : current.uid }] : [];
        await respond(route, {
          localId: local.id, partial: !cursor,
          sites: [{ ...local, applications, cursor: cursor ? undefined : "receipt-page-2" }],
        });
        return false;
      },
      async configure(page) {
        await page.route("**/api/v1/namespaces/lab/promotions/operations/" + requestId, route => respond(route, {
          ...report, phase: "verified", canReverse: true, requestId,
        }));
      },
    });
    await page.getByRole("tab", { name: "History", exact: true }).click();
    await page.getByRole("textbox", { name: "Request ID", exact: true }).fill(requestId);
    await page.getByRole("button", { name: "Look up receipt", exact: true }).click();
    await page.getByRole("button", { name: "Open restore workspace" }).click();
    const next = page.getByRole("button", { name: "Next results", exact: true });
    await next.click();
    await page.getByRole("alert").filter({ hasText: "The Deployment in this receipt is unavailable." }).waitFor();
    assert.equal(await page.getByRole("button", { name: "Review restore", exact: true }).count(), 0);
    replaced = false;
    await page.getByRole("button", { name: "Restart lookup", exact: true }).click();
    await next.click();
    await page.getByRole("button", { name: "Review restore", exact: true }).waitFor();
    assert.deepEqual(lookupPages, [null, "receipt-page-2", null, "receipt-page-2"]);
  });
}

export default function register() {
  registerPromotionBrowserTests({ fixture, base: () => base });
}
