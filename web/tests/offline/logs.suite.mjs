import { test } from "node:test";
import assert from "node:assert/strict";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("Logs combines selected Pod streams and keeps literal text in the request body", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("logbook/targets?*", {
      state: "available",
      archive: "disabled",
      pods: [
        {
          namespace: "lab",
          pod: "runner",
          uid: "runner-uid",
          containers: ["worker"],
        },
        {
          namespace: "lab",
          pod: "sidecar-test",
          uid: "sidecar-uid",
          containers: ["proxy"],
        },
      ],
    });
    const searches = [];
    await page.route("**/api/v1/logbook/search", async (r) => {
      const req = r.request();
      assert.equal(req.method(), "POST");
      assert.equal(req.headers()["x-clusterdesk-request"], "1");
      assert.equal(new URL(req.url()).search, "");
      searches.push(req.postDataJSON());
      await r.fulfill({
        json: {
          state: "partial",
          observedAt: "2026-12-03T13:00:00Z",
          truncated: false,
          lines: [
            {
              namespace: "lab",
              pod: "runner",
              container: "worker",
              timestamp: "2026-12-03T12:00:00Z",
              text: "fixture | marker",
            },
          ],
          streams: [
            {
              namespace: "lab",
              pod: "sidecar-test",
              container: "proxy",
              state: "missing",
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/logs?namespace=lab");
    const find = page.getByRole("textbox", {
      name: "Search Pods and containers",
    });
    await find.fill("worker");
    await page
      .getByRole("checkbox", { name: "Select lab/runner/worker" })
      .check();
    await find.fill("proxy");
    await page
      .getByRole("checkbox", { name: "Select lab/sidecar-test/proxy" })
      .check();
    await page.getByLabel("Container instance").selectOption("previous");
    await page.getByLabel("Text contains").fill("fixture | marker");
    await page.getByRole("button", { name: "Search Pod logs" }).click();
    await page.getByText("fixture | marker", { exact: true }).waitFor();
    await page.getByText("Stream missing", { exact: true }).waitFor();
    assert.deepEqual(searches[0], {
      source: "pods",
      namespace: "lab",
      previous: true,
      text: "fixture | marker",
      targets: [
        {
          namespace: "lab",
          pod: "runner",
          uid: "runner-uid",
          container: "worker",
        },
        {
          namespace: "lab",
          pod: "sidecar-test",
          uid: "sidecar-uid",
          container: "proxy",
        },
      ],
    });
    assert.equal(new URL(page.url()).hash, "#/logs?namespace=lab");
    await page.getByRole("button", { name: "Start auto-refresh" }).click();
    await page.getByRole("button", { name: "Pause auto-refresh" }).click();
    const refreshed = page.waitForResponse("**/api/v1/logbook/search");
    await page.getByRole("button", { name: "Refresh results" }).click();
    await refreshed;
    assert.equal(searches.length, 2);
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth > innerWidth,
      ),
      false,
    );
  });

  test("Logs deep link keeps archive attribution separate when the Pod UID is stale", async (t) => {
    const { page } = await storageFixture(t);
    await page.route("**/api/v1/logbook/targets?*", async (r) => {
      assert.deepEqual(
        Object.fromEntries(new URL(r.request().url()).searchParams),
        {
          namespace: "lab",
          pod: "runner",
          uid: "old-uid",
        },
      );
      await r.fulfill({
        json: { state: "stale", archive: "available", pods: [] },
      });
    });
    await page.route("**/api/v1/logbook/search", async (r) => {
      const body = r.request().postDataJSON();
      assert.deepEqual(body, {
        source: "archive",
        namespace: "lab",
        range: "1h",
        pod: "runner",
        container: "worker",
        text: "archive probe",
      });
      await r.fulfill({
        json: {
          state: "available",
          observedAt: "2026-12-03T13:00:00Z",
          truncated: false,
          streams: [],
          lines: [
            {
              namespace: "lab",
              pod: "runner",
              container: "worker",
              timestamp: "2026-12-03T12:32:00Z",
              text: "archive probe",
            },
          ],
        },
      });
    });
    await page.goto(
      base + "/#/logs?scope=lab&pod=runner&uid=old-uid&container=worker",
    );
    await page.getByText("The linked Pod was replaced or removed.").waitFor();
    await page.getByRole("button", { name: "Loki archive" }).click();
    await page
      .getByText("Archived records use Pod and container names.")
      .waitFor();
    await page.getByLabel("Text contains").fill("archive probe");
    await page.getByRole("button", { name: "Search archive" }).click();
    await page.getByText("archive probe", { exact: true }).waitFor();
    await page.getByRole("button", { name: "Pod logs", exact: true }).click();
    assert.equal(
      await page.getByText("archive probe", { exact: true }).count(),
      0,
    );
  });
}
