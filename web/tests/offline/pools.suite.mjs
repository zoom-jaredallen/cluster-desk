import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab, samplePool } from "../fixtures/vm.mjs";

export default function register() {
  test("resource checks expose thresholds and scope the Prometheus download", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/dashboard?namespace=lab");
    await page.getByText("Resource checks", { exact: false }).first().click();
    await page.getByLabel("Highlight CPU or memory at").selectOption("90");
    assert.equal(
      await page
        .getByRole("link", { name: "Download Prometheus samples" })
        .getAttribute("href"),
      "/api/v1/metrics?namespace=lab",
    );
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        animations: "disabled",
        path: process.env.DESK_CAPTURE + "/monitoring.png",
      });
  });

  test("pool review preserves the exact namespace and revision before scaling to zero", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = [];
    await page.route("**/namespaces/lab/pools", (r) =>
      r.fulfill({ json: { available: true, items: [samplePool] } }),
    );
    await page.route("**/namespaces/lab/pools/workers", (r) => {
      writes.push([r.request().method(), r.request().postDataJSON()]);
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "VM pools" }).click();
    await page.getByRole("button", { name: /workers/ }).click();
    await page.getByText("workers-0", { exact: true }).waitFor();
    if (process.env.DESK_POOL_SCREENSHOTS)
      await page.screenshot({ path: "/tmp/pool09-desktop.png" });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByLabel("Desired replicas").fill("0");
    await page.getByRole("button", { name: "Review scale" }).click();
    const submit = page.getByRole("button", { name: "Scale pool" });
    assert.equal(await submit.isDisabled(), true);
    await page.getByLabel("Confirm pool name").fill("workers");
    if (process.env.DESK_POOL_SCREENSHOTS)
      await page.screenshot({ path: "/tmp/pool09-mobile.png" });
    await submit.click();
    await page.getByText(/Request accepted/).waitFor();
    assert.deepEqual(writes, [
      [
        "PATCH",
        {
          uid: "pool",
          resourceVersion: "5",
          confirmName: "workers",
          replicas: 0,
        },
      ],
    ]);
  });
  test("pools support empty creation and unavailable APIs without blocking VM inventory", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = [];
    await page.route("**/namespaces/lab/pools", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({ json: { available: true, items: [] } });
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 201 });
    });
    await page.route("**/namespaces/other/pools", (r) =>
      r.fulfill({ json: { available: false, items: [] } }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "VM pools" }).click();
    await page.getByRole("button", { name: "New pool" }).click();
    await page.getByLabel("Pool name").fill("workers");
    await page.getByLabel("Container disk image").fill(samplePool.image);
    await page
      .getByRole("combobox", { name: "Guest architecture" })
      .selectOption("amd64");
    const placement = {
      node: "intel",
      expectedNodeUID: "node-id",
      architecture: "amd64",
      tolerations: [
        {
          key: "dedicated",
          value: "lab",
          effect: "NoSchedule",
          operator: "Equal",
        },
      ],
    };
    await page.route("**/placement/nodes/intel", (r) =>
      r.fulfill({ json: placement }),
    );
    await page.getByLabel(/Target node/).fill("intel");
    await page.getByRole("button", { name: "Review node" }).click();
    assert.equal(
      await page.getByRole("button", { name: "Review pool" }).isDisabled(),
      true,
    );
    await page.getByRole("checkbox", { name: /Use this node/ }).check();
    await page.getByRole("button", { name: "Review pool" }).click();
    await page.getByText("dedicated=lab · NoSchedule").waitFor();
    assert.equal(writes.length, 0);
    await page.getByRole("button", { name: "Create pool" }).click();
    await page.getByText(/Request accepted/).waitFor();
    assert.equal(writes[0].replicas, 0);
    assert.equal(writes[0].architecture, "amd64");
    assert.deepEqual(writes[0].placement, placement);
    await page.getByLabel("Pool namespace").fill("other");
    await page.getByText(/pool API is unavailable/).waitFor();
    assert.equal(await page.getByRole("button", { name: "New pool" }).count(), 0);
  });
  test("pool inspection stays read-only for operators", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    await page.route("**/namespaces/lab/pools", (r) =>
      r.fulfill({ json: { available: true, items: [samplePool] } }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "VM pools" }).click();
    await page.getByRole("button", { name: /workers/ }).click();
    await page.getByText("workers-1", { exact: true }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Review scale" }).count(),
      0,
    );
  });
  test("migration cancellation binds the reviewed transfer and instance", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = [];
    await page.route("**/vms/pi-vm/runtime", (r) =>
      r.fulfill({
        json: {
          resourceVersion: "1",
          instanceUID: "live",
          instanceVersion: "2",
          node: "pi5",
          architecture: "arm64",
          targets: [],
          disks: [],
          volumeStatus: [],
          migration: {
            name: "move",
            uid: "move-id",
            resourceVersion: "3",
            phase: "Running",
            mode: "PreCopy",
            source: "pi5",
            target: "other-arm",
            started: "",
            active: true,
            cancelReason: "",
          },
        },
      }),
    );
    await page.route("**/vms/pi-vm/migration", (r) => {
      writes.push([r.request().method(), r.request().postDataJSON()]);
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Hardware");
    await page.getByText("Live operations", { exact: true }).click();
    await page.getByRole("button", { name: "Cancel migration" }).click();
    assert.equal(writes.length, 0);
    await page.getByRole("button", { name: "Request cancellation" }).click();
    await page
      .getByText(/Cancellation requested/)
      .first()
      .waitFor();
    assert.deepEqual(writes, [
      [
        "DELETE",
        {
          name: "move",
          uid: "move-id",
          resourceVersion: "3",
          instanceUID: "live",
        },
      ],
    ]);
  });

  for (const outcome of ["completed", "ready for retry", "replaced"]) {
    test(
      "interrupted upload checks identity before retry when " + outcome,
      async (t) => {
        const { page, calls } = await fixture(t);
        await page.setViewportSize({ width: 390, height: 844 });
        let transfers = 0;
        await page.route("**/uploads/live", (r) =>
          r.fulfill({
            json: {
              uid:
                transfers && outcome === "replaced"
                  ? "replacement"
                  : "disk-uploaded",
              phase:
                transfers > 1 || (transfers && outcome === "completed")
                  ? "Succeeded"
                  : "UploadReady",
              format: "ISO",
            },
          }),
        );
        await page.route("**/uploads/live/content", (r) => {
          transfers++;
          assert.equal(
            r.request().headers()["x-clusterdesk-disk-uid"],
            "disk-uploaded",
          );
          return transfers === 1 ? r.abort("failed") : r.fulfill({ status: 202 });
        });
        await page.goto(base + "/#/disks?namespace=lab");
        await page
          .getByRole("button", { name: "Upload image", exact: true })
          .click();
        await page.locator("input[type=file]").setInputFiles({
          name: "live.iso",
          mimeType: "application/octet-stream",
          buffer: Buffer.alloc(72),
        });
        await page.getByRole("button", { name: "Start upload" }).click();
        await page.getByText("Interrupted", { exact: true }).waitFor();
        const check = page.getByRole("button", { name: "Check disk status" });
        assert.equal(await check.count(), 1);
        await check.click();
        if (outcome === "replaced") {
          await page.getByText(/Disk identity changed/).waitFor();
          assert.equal(
            await page.getByRole("button", { name: "Retry entire file" }).count(),
            0,
          );
        } else {
          if (outcome === "ready for retry") {
            await page.getByText(/starts from the beginning/).waitFor();
            await page.setViewportSize({ width: 320, height: 844 });
            const footer = page.locator(".drawer footer");
            assert.ok(
              await footer.evaluate((el) => el.scrollWidth <= el.clientWidth),
            );
            assert.equal(transfers, 1);
            await page.getByRole("button", { name: "Retry entire file" }).click();
          }
          await page.getByRole("button", { name: "View ready disk" }).waitFor();
        }
        assert.equal(transfers, outcome === "ready for retry" ? 2 : 1);
        assert.equal(
          calls.filter((c) => c.path.endsWith("/uploads") && c.method === "POST")
            .length,
          1,
        );
      },
    );
  }

  test("pool placement inspects one UID on demand and handles replacement", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 1440, height: 900 });
    const placementPool = { ...samplePool, members: ["pi-vm", "workers-1"] };
    await page.route("**/namespaces/lab/pools", (route) =>
      route.fulfill({ json: { available: true, items: [placementPool] } }),
    );
    const requests = [];
    let replaced = false;
    await page.route("**/namespaces/lab/pools/workers/placement?*", (route) => {
      requests.push(new URL(route.request().url()).searchParams.get("uid"));
      if (replaced)
        return route.fulfill({ status: 409, json: { message: "Replaced" } });
      return route.fulfill({
        json: {
          namespace: "lab",
          name: "workers",
          uid: "pool",
          resourceVersion: "5",
          observedAt: "2026-12-05T04:05:00Z",
          desired: 2,
          current: 2,
          ready: 1,
          memberState: "available",
          instanceState: "available",
          launcherState: "available",
          nodeState: "available",
          usageState: "denied",
          template: {
            architecture: "arm64",
            vcpus: 2,
            guestMemory: "512Mi",
            dedicatedCPU: true,
            requests: [{ name: "cpu", quantity: "2", source: "dedicated-cpu" }],
            unknowns: ["Free pinned cores are unknown."],
          },
          issues: [],
          members: [
            {
              name: "pi-vm",
              uid: "vm-running",
              instanceUID: "live",
              node: "pi5",
              phase: "Running",
              readiness: "ready",
              issues: [],
            },
            {
              name: "workers-1",
              uid: "vm-next",
              instanceUID: "pending",
              phase: "Scheduling",
              readiness: "not-ready",
              issues: ["The launcher is unschedulable."],
            },
          ],
          nodes: [
            {
              name: "pi5",
              uid: "node-1",
              architecture: "arm64",
              state: "unknown",
              members: 1,
              ready: 1,
              issues: [],
              resources: [{ name: "cpu", allocatable: "4" }],
            },
            {
              name: "pi4",
              uid: "node-2",
              architecture: "arm64",
              state: "excluded",
              members: 0,
              ready: 0,
              issues: [
                "Dedicated CPU requires a node marked for KubeVirt CPU Manager.",
              ],
              resources: [],
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "VM pools" }).click();
    await page.getByRole("button", { name: /^workers/ }).click();
    assert.deepEqual(requests, []);
    await page.getByRole("button", { name: "Inspect placement" }).press("Enter");
    const members = page.getByRole("table", { name: "Pool members" });
    await members.getByText("The launcher is unschedulable.").waitFor();
    await page
      .getByText("Bound Pod requests: access denied.", { exact: true })
      .waitFor();
    assert.deepEqual(requests, ["pool"]);
    assert.equal(
      await members
        .getByRole("link", { name: "pi-vm", exact: true })
        .getAttribute("href"),
      "#/vms?namespace=lab&vm=pi-vm&uid=vm-running",
    );
    await page
      .getByText("Dedicated CPU requires a node marked for KubeVirt CPU Manager.")
      .waitFor();
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/pool-placement-desktop.png",
        animations: "disabled",
      });
    await page.setViewportSize({ width: 390, height: 844 });
    await page
      .getByRole("heading", { name: "Node headroom" })
      .scrollIntoViewIfNeeded();
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/pool-placement-mobile.png",
        animations: "disabled",
      });
    const drawer = page.getByRole("dialog", { name: "VM pools" });
    // Compact table headings must stay inside the scrolling body. Otherwise
    // keyboard navigation can move the entire drawer and hide its close button.
    assert.equal(
      await drawer.evaluate((element) => {
        element.scrollTop = element.scrollHeight;
        return element.scrollTop;
      }),
      0,
    );
    assert.equal(
      await drawer.evaluate(
        (element) => element.scrollWidth <= element.clientWidth,
      ),
      true,
    );
    replaced = true;
    await page.getByRole("button", { name: "Refresh placement" }).press("Enter");
    await page
      .getByText(
        "The selected pool changed. Return to All pools to select it again.",
        { exact: true },
      )
      .waitFor();
    assert.equal(await members.count(), 0);
    assert.deepEqual(requests, ["pool", "pool"]);
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/pool-placement-mobile-error.png",
        animations: "disabled",
      });
    replaced = false;
    await page.getByRole("button", { name: "Refresh placement" }).press("Enter");
    await members
      .getByRole("link", { name: "pi-vm", exact: true })
      .press("Enter");
    const guest = page.locator(".vm-detail");
    await guest.getByRole("button", { name: "pi5", exact: true }).waitFor();
    assert.equal(await drawer.count(), 0);
  });
  test("RC15 migration review shows destination evidence and a failed handoff", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    let attempted = false;
    const runtime = {
      resourceVersion: "5",
      instanceUID: "live",
      instanceVersion: "9",
      node: "pi5",
      architecture: "arm64",
      observedAt: "2026-12-05T01:00:00Z",
      migrationMethod: "LiveMigration",
      migrationChecks: [
        {
          name: "Claim boot",
          state: "observed",
          detail: "The boot claim is bound.",
        },
      ],
      disks: [],
      volumeStatus: [],
      targets: [
        {
          name: "other-arm",
          architecture: "arm64",
          uid: "two",
          checks: [
            {
              name: "Requested capacity",
              state: "unknown",
              detail: "Destination pod requests are unavailable.",
            },
          ],
        },
        {
          name: "small-arm",
          architecture: "arm64",
          uid: "three",
          reason: "Dedicated CPU placement requires CPU Manager.",
        },
      ],
    };
    await page.route("**/vms/pi-vm/runtime", (r) =>
      r.fulfill({
        json: attempted
          ? {
              ...runtime,
              migration: {
                name: "transfer-rc15",
                uid: "transfer-uid",
                resourceVersion: "10",
                phase: "Failed",
                source: "pi5",
                target: "other-arm",
                mode: "",
                started: "",
                finished: "2026-12-05T01:01:00Z",
                active: false,
                cancelReason: "",
                stage: "Transfer failed",
                detail: "KVM could not initialize guest CPU registers.",
                nextStep:
                  "Verify the current host and guest connectivity before retrying.",
              },
            }
          : runtime,
      }),
    );
    await page.route("**/vms/pi-vm/migrate", (r) => {
      writes.push(r.request().postDataJSON());
      attempted = true;
      return r.fulfill({ status: 202 });
    });

    await page.setViewportSize({ width: 390, height: 900 });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Hardware");
    const live = page.locator(".runtime");
    await live.getByText("Live operations", { exact: true }).press("Enter");
    await live.getByText("The boot claim is bound.").waitFor();
    assert.equal(
      await live.locator("time").first().getAttribute("datetime"),
      runtime.observedAt,
    );
    await live.getByText("Excluded nodes (1)", { exact: true }).press("Enter");
    await live
      .getByText("Dedicated CPU placement requires CPU Manager.")
      .waitFor();
    assert.equal(
      await live
        .getByLabel("Destination node")
        .locator('option[value="three"]')
        .count(),
      0,
    );
    await live.getByLabel("Destination node").selectOption("two");
    await live.getByText("Destination pod requests are unavailable.").waitFor();
    assert.equal(
      await live.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    await page.setViewportSize({ width: 1440, height: 900 });
    assert.equal(
      await live.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );

    await live.getByRole("button", { name: "Migrate live" }).press("Enter");
    assert.equal(writes.length, 0);
    await live.getByRole("button", { name: "Confirm migration" }).press("Enter");
    const progress = live.getByRole("region", { name: "Migration progress" });
    await progress.getByText("Transfer failed", { exact: true }).waitFor();
    await progress
      .getByText("KVM could not initialize guest CPU registers.")
      .waitFor();
    await progress
      .getByText(
        "Verify the current host and guest connectivity before retrying.",
      )
      .waitFor();
    assert.equal(
      await progress.locator("time").getAttribute("datetime"),
      "2026-12-05T01:01:00Z",
    );
    assert.deepEqual(writes, [
      {
        resourceVersion: "5",
        instanceUID: "live",
        instanceVersion: "9",
        node: "other-arm",
        nodeUID: "two",
      },
    ]);
  });
}
