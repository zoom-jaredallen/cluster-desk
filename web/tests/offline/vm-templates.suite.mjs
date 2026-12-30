import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab, nextVM } from "../fixtures/vm.mjs";

export default function register() {
  test("a read-only operator can investigate a failed launch and export the report on mobile", async (t) => {
    const { page, vms } = await fixture(t, { writable: false });
    vms[0].status = "CrashLoopBackOff";
    await page.setViewportSize({ width: 375, height: 812 });
    const report = {
      lastFailedInstanceUID: "failed-instance",
      findings: [
        {
          code: "kvm-register",
          title: "CPU register initialization failed",
          source: "Previous launch",
          time: "2026-01-01T02:00:00Z",
          nextStep: "Check KVM on the affected host.",
        },
      ],
      ...vms[0],
      failures: 2,
      addresses: [],
      conditions: [],
      launchers: [],
      warnings: ["Launcher metrics unavailable"],
      events: [
        {
          type: "Warning",
          reason: "SyncFailed",
          message: "Could not set register",
          source: "Previous launch",
          time: "2026-01-01T02:00:00Z",
          count: 2,
        },
      ],
    };
    await page.route("**/diagnostics?uid=vm-running", (r) =>
      r.fulfill({ json: report }),
    );
    await page.goto(base);
    await page.getByRole("button", { name: /Investigate pi-vm/ }).click();
    await vmTab(page, "Events");
    await page
      .getByText(/Previous launch/)
      .first()
      .waitFor();
    await page.getByText("CPU register initialization failed").waitFor();
    await page.getByText(/failed-instance/).waitFor();
    await page.getByText(/Check KVM/).waitFor();
    await page
      .getByText("CPU register initialization failed")
      .scrollIntoViewIfNeeded();
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        animations: "disabled",
        path: process.env.DESK_CAPTURE + "/diagnostics.png",
      });
    await page.locator(".diagnostics .warnings summary").click();
    await page
      .getByText("Launcher metrics unavailable", { exact: true })
      .waitFor();
    const pending = page.waitForEvent("download");
    await page.getByRole("button", { name: "Download report" }).click();
    const download = await pending;
    assert.deepEqual(
      JSON.parse(await readFile(await download.path(), "utf8")),
      report,
    );
    assert.equal(
      await page
        .locator(".diagnostics")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
  });

  test("VM templates travel as settings only and require fresh install consent on mobile", async (t) => {
    const { page, calls, disks } = await fixture(t);
    disks.push(
      { ...disks[0], name: "installer", uid: "iso", format: "ISO" },
      {
        ...disks[0],
        name: "target",
        uid: "blank",
        blank: true,
        format: undefined,
      },
    );
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(base + "/#/vms?namespace=lab");
    const open = async () => {
      await page.getByRole("button", { name: "Create VM" }).click();
      await page.getByText("VM templates", { exact: true }).click();
    };
    await open();
    await page.getByLabel("VM name").fill("private-name");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Install ISO", exact: true })
      .click();

    await page.getByLabel("Virtual CPUs", { exact: true }).fill("6");
    await page.getByLabel("Memory (GiB)", { exact: true }).fill("12");
    await page.getByLabel("Template name").fill("Lab installer");
    await page.getByRole("button", { name: "Save template" }).click();

    const pending = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export JSON" }).click();
    const file = await (await pending).path();
    assert.deepEqual(JSON.parse(await readFile(file, "utf8")), {
      version: 1,
      name: "Lab installer",
      architecture: "arm64",
      cpu: 6,
      memoryGiB: 12,
      bootMethod: "install",
    });

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select installer", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select target", exact: true })
      .click();
    const consent = page.getByRole("checkbox", { name: /can be overwritten/ });
    await consent.check();

    await page.getByLabel("Target node").fill("pi5");
    const apply = page.getByRole("button", { name: "Apply", exact: true });
    await apply.click();

    assert.equal(await page.getByLabel("Target node").inputValue(), "");

    await page.getByRole("button", { name: "Select installer" }).waitFor();
    await page.getByRole("button", { name: "Select target" }).waitFor();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select installer", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select target", exact: true })
      .click();
    assert.equal(await consent.isChecked(), false);
    assert.ok(
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Review VM" })
        .isDisabled(),
    );

    // Wait for the new document. The controls below check application readiness
    // independently of fonts and other late-loading assets on hosted runners.
    await page.reload({ waitUntil: "domcontentloaded", timeout: 15000 });
    await open();
    await page.getByLabel("Saved template").selectOption("Lab installer");
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await page.getByRole("button", { name: "Confirm delete" }).click();
    const upload = page.getByLabel("Import template (JSON)");
    await upload.setInputFiles({
      name: "invalid.json",
      mimeType: "application/json",
      buffer: Buffer.from('{"version":2}'),
    });
    await page.getByText(/missing or unexpected/).waitFor();
    await upload.setInputFiles(file);
    await apply.click();
    assert.equal(await page.getByLabel("VM name").inputValue(), "");
    assert.equal(
      await page
        .getByRole("button", { name: "Install ISO" })
        .getAttribute("aria-pressed"),
      "true",
    );
    await page.getByLabel("VM name").fill("fresh");

    assert.equal(
      await page.getByLabel("Virtual CPUs", { exact: true }).inputValue(),
      "6",
    );
    assert.equal(
      await page.getByLabel("Memory (GiB)", { exact: true }).inputValue(),
      "12",
    );

    await page.getByRole("button", { name: "Select installer" }).waitFor();
    assert.ok(
      await page
        .locator(".vm-templates")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
    assert.ok(!calls.some((c) => c.method === "POST" && c.path.endsWith("/vms")));
  });

  test("VM builder reviews a scoped live instance type and saves only its portable name", async (t) => {
    const { vms, page, calls } = await fixture(t);
    vms[0].diskNames = [];
    const type = {
      name: "small",
      scope: "cluster",
      uid: "live",
      resourceVersion: "12",
      cpu: 3,
      memory: "1536Mi",
    };
    await page.route("**/instance-types", (route) =>
      route.fulfill({
        json: {
          items: [
            type,
            { ...type, scope: "namespace", uid: "other", architecture: "amd64" },
          ],
          warnings: [],
        },
      }),
    );
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("VM name").fill("typed");

    const size = page.getByLabel("Compute profile");
    await size.selectOption("cluster/small");
    assert.ok(await size.locator('option[value="namespace/small"]').isDisabled());
    assert.equal(
      await page.getByLabel("Virtual CPUs", { exact: true }).count(),
      0,
    );
    await page.getByText("VM templates", { exact: true }).click();
    await page.getByLabel("Template name").fill("Reusable");
    await page.getByRole("button", { name: "Save template" }).click();
    const pending = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export JSON" }).click();
    assert.deepEqual(
      JSON.parse(await readFile(await (await pending).path(), "utf8")),
      {
        version: 2,
        name: "Reusable",
        architecture: "arm64",
        bootMethod: "boot",
        instanceType: { scope: "cluster", name: "small" },
      },
    );
    await page.getByRole("button", { name: "Apply", exact: true }).click();

    assert.equal(await size.inputValue(), "cluster/small");

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select root", exact: true })
      .click();
    await nextVM(page);
    const review = page.locator(".vm-review");
    await review.getByText(/1536Mi/).waitFor();
    await review.getByText(/Reusable/).waitFor();
    assert.ok(
      await page
        .locator(".drawer-body")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
    assert.ok(!calls.some((c) => c.method === "POST" && c.path.endsWith("/vms")));
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create VM" })
      .click();
    await page.getByText("typed created in lab.").waitFor();
    assert.deepEqual(
      calls.find((c) => c.method === "POST" && c.path.endsWith("/vms")).body,
      {
        name: "typed",
        architecture: "arm64",
        disk: "root",
        expectedDiskUID: "disk-root",
        cpu: 0,
        memoryGiB: 0,
        instanceType: {
          name: "small",
          scope: "cluster",
          uid: "live",
          resourceVersion: "12",
        },
      },
    );
  });

  test("an unavailable template type requires an explicit replacement on an AMD64 cluster", async (t) => {
    const { page, nodes } = await fixture(t);
    nodes[0].arch = "amd64";
    await page.route("**/instance-types", (route) =>
      route.fulfill({
        json: { items: [], warnings: ["Cluster types unavailable"] },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    assert.equal(
      await page
        .getByRole("button", { name: "AMD64", exact: true })
        .getAttribute("aria-pressed"),
      "true",
    );

    await page.getByLabel("VM name").fill("fresh");
    await page.getByText("VM templates", { exact: true }).click();
    await page.getByLabel("Import template (JSON)").setInputFiles({
      name: "shared.json",
      mimeType: "application/json",
      buffer: Buffer.from(
        JSON.stringify({
          version: 2,
          name: "Portable",
          architecture: "amd64",
          bootMethod: "boot",
          instanceType: { scope: "cluster", name: "gone" },
        }),
      ),
    });
    await page.getByRole("button", { name: "Apply", exact: true }).click();

    await page.getByText("Cluster types unavailable").waitFor();
    await page.getByText(/cluster\/gone is unavailable/).waitFor();
    assert.ok(
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Review VM" })
        .isDisabled(),
    );
    await page.getByLabel("Compute profile").selectOption("");

    await page.getByRole("button", { name: "Select root" }).waitFor();
  });
  test("template YAML requires an admission preview and invalidates it after edits", async (t) => {
    const { page } = await fixture(t);
    const changes = [];
    await page.route("**/vms/debian-test/template-yaml", (route) => {
      const r = route.request();
      assert.equal(r.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
      if (r.method() === "GET")
        return route.fulfill({
          json: { resourceVersion: "7", document: "domain: {}\n" },
        });
      const body = r.postDataJSON();
      assert.equal(body.resourceVersion, "7");
      if (r.method() === "POST")
        return route.fulfill({
          json: {
            review: "verified",
            changes: [{ path: "/domain/cpu/cores", before: "1", after: "2" }],
          },
        });
      changes.push(body);
      return route.fulfill({ status: 204 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "View template YAML" }).click();
    const input = page.getByLabel("Guest template YAML");
    const preview = page.getByRole("button", { name: "Preview changes" });
    const apply = page.getByRole("button", { name: "Apply reviewed changes" });
    await input.fill("domain: {cpu: {cores: 2}}");
    await preview.click();
    await page.getByText("/domain/cpu/cores").waitFor();
    await input.fill("domain: {cpu: {cores: 2}}\n");
    assert.equal(await apply.count(), 0);
    await preview.click();
    await apply.click();
    await page.getByText(/Template saved for debian-test/).waitFor();
    assert.equal(changes.length, 1);
    assert.equal(changes[0].review, "verified");
  });
}
