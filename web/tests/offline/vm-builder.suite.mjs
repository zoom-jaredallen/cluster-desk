import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { nextVM } from "../fixtures/vm.mjs";

export default function register() {
  for (const [stage, scenario] of [
    ["before", "unconfirmed evidence if the host disappears before selection"],
    ["review", "confirmed placement if the host disappears during review"],
    ["restore", "old evidence if the host returns before the next lookup"],
  ]) {
    test("VM builder invalidates " + scenario, async t => {
      const { page, calls, disks, nodes, vms } = await fixture(t);
      vms.length = 0;
      disks[0].provisioningNode = "pi5";
      await page.route("**/placement/nodes/pi5", r => r.fulfill({json: {
        node: "pi5", expectedNodeUID: "n1", architecture: "arm64", tolerations: [],
      }}));
      await page.goto(base + "/#/disks?namespace=lab");
      await page.getByRole("button", { name: "root", exact: true }).click();
      await page.getByRole("button", { name: "Create VM from disk" }).click();
      const dialog = page.getByRole("dialog");
      await dialog.getByLabel("VM name").fill("pinned");
      const submit = dialog.getByRole("button", { name: "Create VM", exact: true });
      const useNode = dialog.getByLabel(/Use this node/);
      await useNode.waitFor();
      if (stage === "review") {
        await useNode.check();
        await nextVM(page);
        assert.equal(await submit.isEnabled(), true);
      }
      // Hold the next placement debounce across two inventory updates so the
      // assertion is independent of rendering speed and network latency.
      if (stage === "restore") await page.evaluate(() => {
        const schedule = window.setTimeout.bind(window);
        window.setTimeout = (callback, delay, ...args) => {
          if (delay !== 350) return schedule(callback, delay, ...args);
          window.releasePlacement = callback;
          return schedule(() => {}, 60000);
        };
      });
      const removed = nodes[0];
      let retries = 0;
      const reply = Promise.withResolvers();
      t.after(() => reply.resolve());
      await page.route("**/placement/nodes/pi5", async r => {
        retries++;
        if (stage !== "restore")
          return r.fulfill({status:404,json:{message:"Placement no longer available"}});
        await reply.promise;
        return r.fulfill({ json: {
          node: "pi5", expectedNodeUID: "replacement", architecture: "arm64", tolerations: [],
        } });
      });
      async function refresh() {
        const inventory = page.waitForResponse("**/api/v1/inventory*");
        await page.locator(".topbar .refresh").evaluate(button => button.click());
        await (await inventory).finished();
      }
      nodes.length = 0;
      await refresh();
      if (stage === "restore") {
        await useNode.waitFor({state:"detached", timeout:3000});
        await page.waitForFunction(() => !!window.releasePlacement);
        await page.evaluate(() => { delete window.releasePlacement; });
        nodes.push(removed);
        await refresh();
        await page.waitForFunction(() => !!window.releasePlacement, null, {timeout:3000});
        assert.equal(await useNode.count(), 0);
        assert.equal(retries, 0);
        const lookup = page.waitForRequest("**/placement/nodes/pi5");
        await page.evaluate(() => window.releasePlacement());
        await lookup;
        assert.equal(await useNode.count(), 0);
        reply.resolve();
        await useNode.check();
        await nextVM(page);
        await submit.click();
        await page.waitForURL(/#\/vms\?namespace=lab/);
        const writes = calls.filter(c => c.method === "POST");
        assert.equal(writes.length, 1);
        assert.equal(writes[0].body.placement.expectedNodeUID, "replacement");
        assert.equal(retries, 1);
        return;
      }
      if (stage === "review") {
        await dialog.getByText(/The configuration changed/).waitFor({timeout: 3000});
        assert.equal(await submit.isEnabled(), false);
        await dialog.getByRole("button", { name: "Back", exact: true }).click();
      }
      await dialog.getByText("Placement no longer available").waitFor({ timeout: 3000 });
      assert.equal(await useNode.count(), 0);
      assert.equal(retries, 1);
      assert.equal(calls.filter(c => c.method === "POST").length, 0);
    });
  }

  test("create a stopped VM directly from a ready imported disk with reviewed placement", async (t) => {
    const { page, calls, disks, nodes, vms } = await fixture(t, { touch: true });
    vms.length = 0;
    nodes.push({ ...nodes[0], name: "worker", arch: "amd64" });
    Object.assign(disks[0], {
      format: undefined,
      fluxOwner: "flux-system/root",
      provisioningNode: "worker",
    });
    const placement = {
      node: "worker",
      expectedNodeUID: "n1",
      architecture: "amd64",
      tolerations: [
        {
          key: "dedicated",
          value: "virt",
          operator: "Equal",
          effect: "NoSchedule",
        },
      ],
    };
    await page.route("**/placement/nodes/worker", (r) =>
      r.fulfill({ json: placement }),
    );
    await page.goto(base + "/#/disks");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const d = page.getByRole("dialog");
    const action = page.getByRole("button", { name: "Create VM from disk" });
    await action.click();
    await d.getByRole("button", { name: "Cancel" }).click();
    await action.click();
    assert.equal(
      await d.getByLabel("Namespace", { exact: true }).inputValue(),
      "lab",
    );
    await d.getByLabel(/Use this node/).waitFor();
    assert.equal(
      await page
        .getByRole("button", { name: "AMD64", exact: true })
        .getAttribute("aria-pressed"),
      "true",
    );
    await d.getByLabel("VM name").fill("from-upload");

    assert.equal(await d.getByLabel(/Target node/).inputValue(), "worker");
    assert.ok(await d.getByRole("button", { name: "Review VM" }).isDisabled());
    await d.getByLabel(/Use this node/).check();
    assert.ok(await d.evaluate((e) => e.scrollWidth <= e.clientWidth + 1));
    if (process.env.DISK_VM_PREVIEW)
      await page.screenshot({ path: process.env.DISK_VM_PREVIEW });

    await d
      .getByRole("group", { name: "Boot disk" })
      .getByText("root", { exact: true })
      .waitFor();
    await nextVM(page);
    await d
      .locator(".vm-review")
      .getByText(/writes to the existing disk/)
      .waitFor();
    assert.equal(calls.filter((c) => c.method === "POST").length, 0);
    await d.getByRole("button", { name: "Create VM", exact: true }).click();
    await page.waitForURL(/#\/vms\?namespace=lab/);
    const writes = calls.filter((c) => c.method === "POST");
    assert.equal(writes.length, 1);
    assert.equal(writes[0].path, "/api/v1/namespaces/lab/vms");
    assert.deepEqual(writes[0].body, {
      name: "from-upload",
      architecture: "amd64",
      cpu: 2,
      memoryGiB: 2,
      disk: "root",
      expectedDiskUID: "disk-root",
      placement,
    });
  });

  test("disk shortcut respects access, readiness, identity and existing references", async (t) => {
    for (const scenario of [
      "viewer",
      "pending",
      "missing",
      "used",
      "iso",
      "blank",
      "ready",
    ]) {
      const { page, disks, vms } = await fixture(t, {
        writable: scenario !== "viewer",
      });
      if (scenario !== "used") vms.length = 0;
      if (scenario === "pending") disks[0].phase = "Pending";
      if (scenario === "missing") disks[0].uid = "";
      if (scenario === "iso") disks[0].format = "ISO";
      if (scenario === "blank") disks[0].blank = true;
      await page.goto(base + "/#/disks?namespace=lab");
      await page.getByRole("button", { name: "root", exact: true }).click();
      const d = page.getByRole("dialog");
      await page.getByRole("article").waitFor();
      const action = page.getByRole("button", { name: "Create VM from disk" });
      if (scenario === "ready") {
        await action.click();
        await d.getByLabel("VM name").fill("guest");

        await d
          .getByRole("group", { name: "Boot disk" })
          .getByText("root", { exact: true })
          .waitFor();
      } else if (scenario === "used" || scenario === "missing")
        assert.ok(await action.isDisabled(), scenario);
      else assert.equal(await action.count(), 0, scenario);
    }
  });

  test("a replaced boot disk keeps the review open and never retries by name", async (t) => {
    const { page, disks, vms } = await fixture(t);
    vms.length = 0;
    const writes = [];
    await page.route("**/namespaces/lab/vms", (r) => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({
        status: 409,
        json: { message: "Boot disk changed. Select it again." },
      });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await page.getByRole("button", { name: "Create VM from disk" }).click();
    await dialog.getByLabel("VM name").fill("review");

    await nextVM(page);
    disks[0].uid = "replacement";
    await dialog.getByRole("button", { name: "Create VM", exact: true }).click();
    await dialog.getByText("Boot disk changed. Select it again.").waitFor();
    assert.deepEqual(
      writes.map((w) => w.expectedDiskUID),
      ["disk-root"],
    );
  });

  test("VM builder searches a large inventory, checks affinity and opens the exact guest", async (t) => {
    const { page, disks, vms } = await fixture(t);
    for (let i = 0; i < 505; i++)
      disks.push({
        ...disks[0],
        name: "image-" + i,
        uid: "id-" + i,
        format: undefined,
        storageClass: "local",
        provisioningNode: "old",
      });
    await page.route("**/image-504/boot-placement", (r) =>
      r.fulfill({
        json: {
          uid: "id-504",
          state: "restricted",
          nodes: [
            { name: "host-a", architecture: "amd64" },
            { name: "host-b", architecture: "amd64" },
          ],
        },
      }),
    );
    await page.route("**/namespaces/lab/vms", (r) => {
      const vm = r.request().postDataJSON();
      assert.equal(vm.expectedDiskUID, "id-504");
      vms.push({ ...vms[1], name: vm.name, uid: "new-id" });
      return r.fulfill({
        status: 201,
        json: { name: vm.name, namespace: "lab", uid: "new-id" },
      });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    const d = page.getByRole("dialog");
    await d.getByLabel("VM name").fill("new-guest");
    assert.ok(
      await d
        .getByRole("button", { name: "Select root", exact: true })
        .isDisabled(),
    );
    await d.getByPlaceholder("Search by name, class or node").fill("504");
    await d.getByRole("button", { name: "Select image-504" }).press("Enter");
    await d
      .getByText(/2 matching storage nodes/)
      .first()
      .waitFor();
    await d.getByRole("button", { name: "ARM64", exact: true }).click();
    assert.ok(await d.getByRole("button", { name: "Review VM" }).isDisabled());
    await d.getByRole("button", { name: "AMD64", exact: true }).click();
    await d.locator(".builder-pane").evaluate((e) => (e.scrollTop = 0));
    if (process.env.BUILDER_SHOT)
      await page.screenshot({ path: process.env.BUILDER_SHOT + ".png" });
    await page.setViewportSize({ width: 320, height: 710 });
    await d.getByRole("button", { name: "VM summary" }).click();
    assert.ok(
      await d.evaluate((e) =>
        [e, ...e.querySelectorAll(".builder-pane,.builder-side")].every(
          (x) => x.scrollWidth <= x.clientWidth + 1,
        ),
      ),
    );
    await d.getByRole("button", { name: "VM summary" }).click();
    if (process.env.BUILDER_SHOT)
      await page.screenshot({ path: process.env.BUILDER_SHOT + "-mobile.png" });
    await nextVM(page);
    await d.getByRole("button", { name: "Edit compute" }).click();
    await d.getByLabel("Virtual CPUs", { exact: true }).fill("4");
    await nextVM(page);
    await d.getByRole("button", { name: "Create VM", exact: true }).click();
    await page.waitForURL(/uid=new-id/);
  });

  test("denied VM creation preserves edits and reports incomplete placement evidence", async (t) => {
    const { page, vms } = await fixture(t);
    vms.length = 0;
    await page.route("**/root/boot-placement", (r) =>
      r.fulfill({ status: 403, json: { message: "Hidden" } }),
    );
    await page.route("**/namespaces/lab/vms", (r) =>
      r.fulfill({ status: 403, json: { message: "VM creation denied" } }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    const d = page.getByRole("dialog");
    await d.getByLabel("VM name").fill("keep-settings");
    await d.getByRole("button", { name: "Select root" }).click();
    await d.getByText(/Storage placement unknown/).waitFor();
    await nextVM(page);
    await d.getByRole("button", { name: "Create VM" }).click();
    await d
      .getByRole("alert")
      .filter({ hasText: "VM creation denied" })
      .waitFor();
    await d.getByRole("button", { name: "Back", exact: true }).click();
    assert.equal(await d.getByLabel("VM name").inputValue(), "keep-settings");
    await d.getByRole("button", { name: "Change boot disk" }).waitFor();
  });
}
