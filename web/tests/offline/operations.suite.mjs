import { immutable } from "../fixtures/immutable.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { opButton } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("operations navigation respects the Workloads feature and proxy boundary", async (t) => {
    const { page, reply } = await storageFixture(t, "viewer", false);
    await reply("session", {
      mode: "proxy-viewer",
      authenticated: true,
      role: "viewer",
      writable: false,
    });
    const reads = [];
    page.on("request", (r) => {
      if (r.url().includes("/api/v1/operations/")) reads.push(r.url());
    });
    await page.goto(base + "/#/diagnostics");
    await page
      .getByText(/Enable Workloads in a full console session/)
      .waitFor({ timeout: 4000 });
    for (const name of ["Scheduling and events", "Quotas and limits", "Rollouts"])
      assert.equal(
        await page.getByRole("link", { name, exact: true }).count(),
        0,
      );
    assert.deepEqual(reads, []);
  });

  const opsNode = immutable({
    name: "arm-499",
    uid: "node-id",
    architecture: "arm64",
    ready: "Ready",
    unschedulable: false,
  });
  const opsDetail = immutable({
    node: opsNode,
    conditions: [],
    taints: [],
    capacity: [],
    podsState: "available",
    podCoverage: "cluster",
    pods: [],
    budgetsState: "available",
  });

  test("operations searches large node inventories and requires a fresh typed review after conflict", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("session", {
      mode: "managed",
      authenticated: true,
      role: "administrator",
      writable: true,
      nodeMaintenance: true,
    });
    await reply("operations/nodes", {
      state: "available",
      items: Array.from({ length: 500 }, (_, i) => ({
        ...opsNode,
        name: "arm-" + i,
        uid: i === 499 ? opsNode.uid : "n" + i,
      })),
    });
    await reply("operations/nodes/arm-499*", opsDetail);
    const writes = [];
    await page.route("**/operations/node-scheduling", (r) => {
      const body = r.request().postDataJSON();
      writes.push(body);
      return body.confirm
        ? r.fulfill({
            status: 409,
            json: { message: "Node changed. Review again." },
          })
        : r.fulfill({
            json: {
              state: "review",
              name: opsNode.name,
              operation: "cordon",
              impact: "Existing pods stay in place.",
              token: "reviewed",
              expires: Math.floor(Date.now() / 1000) + 300,
            },
          });
    });
    await page.goto(base + "/#/diagnostics?view=nodes");
    await page.getByLabel(/Search nodes/i).fill("arm-499");
    await page.getByRole("link", { name: "arm-499", exact: true }).press("Enter");
    await opButton(page, "Cordon node").click();
    await opButton(page, "Review change").click();
    const input = page.getByLabel("Type arm-499 to confirm");
    await input.waitFor();
    assert.equal(await input.evaluate((e) => e === document.activeElement), true);
    await input.press("Escape");
    await input.waitFor({ state: "hidden" });
    assert.equal(writes.length, 1);
    await opButton(page, "Cordon node").click();
    await opButton(page, "Review change").click();
    await input.fill("wrong");
    assert.equal(
      await opButton(page.getByRole("dialog"), "Cordon node").isDisabled(),
      true,
    );
    await input.fill("arm-499");
    await input.press("Enter");
    await page.getByText(/Node changed. Review again/).waitFor();
    assert.equal(writes[2].targetUid, opsNode.uid);
    assert.equal(writes[2].confirm.token, "reviewed");
    await opButton(page, "Review change").waitFor();
    assert.equal(await input.count(), 0);
  });

  test("operations exposes scheduling evidence on phones without maintenance grants", async (t) => {
    const { page, reply } = await storageFixture(t, "viewer", false);
    await page.setViewportSize({ width: 390, height: 844 });
    await reply("operations/pods/queued*", {
      pod: {
        name: "queued",
        uid: "p",
        namespace: "lab",
        phase: "Pending",
        scheduling: "Unschedulable",
      },
      conditions: [],
      requests: [],
      findings: [],
      nodesState: "available",
      capacityState: "available",
      podCoverage: "cluster",
      candidates: [
        {
          node: opsNode.name,
          uid: opsNode.uid,
          architecture: "arm64",
          findings: [
            {
              code: "insufficient-cpu",
              state: "blocker",
              message: "CPU requests exceed available capacity.",
              nextStep: "Inspect requests.",
            },
          ],
        },
      ],
      eventsState: "denied",
      events: [],
    });
    await reply("operations/nodes/arm-499*", opsDetail);
    await page.goto(base + "/#/diagnostics?view=pods&scope=lab&pod=queued&uid=p");
    await page
      .getByText(/CPU requests exceed/)
      .first()
      .waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
    await page
      .getByRole("link", { name: opsNode.name, exact: true })
      .first()
      .click();
    await page.getByText("Eviction impact", { exact: true }).first().waitFor();
    assert.equal(await opButton(page, "Cordon node").count(), 0);
  });

  test("operations rolls back only the selected revision after admission and typed confirmation", async (t) => {
    const { page, reply } = await storageFixture(t);
    const workload = {
      namespace: "lab",
      kind: "Deployment",
      name: "web",
      uid: "deployment-id",
      health: "Failed",
      strategy: "RollingUpdate",
      desired: 1,
      updated: 1,
      ready: 0,
      available: 0,
      generation: 2,
      observedGeneration: 2,
    };
    await reply("operations/rollouts/lab/Deployment/web*", {
      workload,
      historyState: "available",
      podState: "available",
      revisions: [
        {
          name: "web-old",
          uid: "rs-id",
          resourceVersion: "17",
          revision: "1",
          ready: 0,
          current: false,
          rollback: true,
        },
      ],
      pods: [
        {
          name: "web-0",
          uid: "original-pod",
          phase: "Pending",
          signal: "Unschedulable",
          restarts: 0,
        },
      ],
      restart: true,
      rollback: true,
      actionsReason: "",
      condition: "Progress deadline exceeded",
    });
    const writes = [];
    let release;
    const pending = new Promise((resolve) => { release = resolve; });
    await page.route(
      "**/namespaces/lab/operations/rollouts/Deployment/web",
      async (r) => {
        const body = r.request().postDataJSON();
        writes.push(body);
        if (body.confirm) await pending;
        const result = {
          ...workload,
          operation: "rollback",
          impact: ["Restore the selected Pod template."],
        };
        return body.confirm
          ? r.fulfill({ status: 202, json: { ...result, state: "accepted" } })
          : r.fulfill({
              json: {
                ...result,
                state: "review",
                token: "signed",
                expires: Math.floor(Date.now() / 1000) + 300,
              },
            });
      },
    );
    await page.goto(base + "/#/rollouts?scope=lab&kind=Deployment&workload=web");
    await page.getByText("Progress deadline exceeded").waitFor();
    assert.equal(await page.locator("main h1").innerText(), "web");
    await page.getByText("Unschedulable", { exact: true }).waitFor();
    assert.equal(await page.getByRole("link", { name: "All rollouts", exact: true }).count(), 0);
    await page.getByRole("link", { name: "Problem Pods", exact: true }).click();
    const placement = await page
      .getByRole("link", { name: "web-0", exact: true })
      .getAttribute("href");
    for (const [label, pageName] of [
      ["Logs", "logs"],
      ["History", "monitoring"],
    ]) {
      const href = await page
        .getByRole("link", { name: label + " for web-0", exact: true })
        .getAttribute("href");
      const [path, query] = href.split("?");
      assert.equal(path, "#/" + pageName);
      assert.deepEqual(Object.fromEntries(new URLSearchParams(query)), {
        scope: "lab",
        pod: "web-0",
        uid: "original-pod",
      });
    }
    assert.equal(
      new URLSearchParams(placement.split("?")[1]).get("uid"),
      "original-pod",
    );
    await page.getByRole("link", { name: "Revision history" }).click();
    await opButton(page, "Review rollback to revision 1").click();
    await opButton(page, "Run admission review").click();
    await page.getByLabel("Type web to confirm").fill("web");
    assert.deepEqual(writes, [
      {
        operation: "rollback",
        targetUid: "deployment-id",
        revisionName: "web-old",
        revisionUid: "rs-id",
        revisionVersion: "17",
        targetGeneration: 2,
      },
    ]);
    await opButton(page, "Confirm rollback").click();
    const dialog = page.getByRole("dialog");
    try {
      await page.getByText("Applying…").waitFor();
      await page.keyboard.press("Escape");
      assert.ok(await dialog.isVisible(), "Tracking must survive Escape after confirmation");
      assert.ok(await dialog.getByRole("button", { name: "Cancel" }).isDisabled());
      assert.ok(await dialog.getByRole("button", { name: "Close drawer" }).isDisabled());
    } finally {
      release();
    }
    await page.getByText(/Kubernetes accepted the rollback/).waitFor();
    assert.equal(writes.length, 2);
    assert.equal(await page.locator("main h1").innerText(), "web");
    assert.match(await page.locator("main .resource-subtitle").innerText(), /lab/);
    assert.equal(writes[1].confirm.token, "signed");
    assert.equal(writes[1].revisionUid, "rs-id");
  });

  test("operations reviews a namespace quota before applying and handles denied peers", async (t) => {
    const { page, reply } = await storageFixture(t);
    await reply("operations/limits*", {
      quotaState: "available",
      limitRangeState: "denied",
      items: [],
      writable: true,
    });
    const writes = [];
    await page.route("**/namespaces/lab/operations/limits/change", (route) => {
      const body = route.request().postDataJSON();
      writes.push(body);
      const reviewed = {
        ...body,
        namespace: "lab",
        impact: ["Future pod admissions are limited."],
        previous: [],
      };
      return body.confirm
        ? route.fulfill({ status: 202, json: { ...reviewed, state: "accepted" } })
        : route.fulfill({
            json: {
              ...reviewed,
              state: "review",
              token: "review-token",
              expires: Math.floor(Date.now() / 1000) + 300,
            },
          });
    });
    await page.goto(base + "/#/limits?scope=lab");
    await opButton(page, "Create policy").click();
    await page.getByLabel(/Policy name/i).fill("pod-budget");
    await page.getByLabel(/Quantity/i).fill("12");
    await opButton(page, "Review change").click();
    await page.getByText("Future pod admissions are limited.").waitFor();
    assert.equal(writes.length, 1);
    assert.equal(writes[0].kind, "ResourceQuota");
    assert.equal(writes[0].entries[0].value, "12");
    await page.getByLabel(/Confirm policy name/).fill("pod-budget");
    await opButton(page, "Apply change").click();
    await page.getByText(/Kubernetes accepted pod-budget/).waitFor();
    assert.equal(writes[1].confirm.token, "review-token");
  });
}
