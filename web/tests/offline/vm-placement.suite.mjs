import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageReview } from "../fixtures/storage.mjs";
import { vmTab, inventoryBack, nextVM } from "../fixtures/vm.mjs";

export default function register() {
  test("named placement reviews exact tolerations before binding or creating a VM", async (t) => {
    const { vms, page, calls, disks } = await fixture(t);
    vms[0].diskNames = [];
    const placement = {
      node: "worker.example",
      architecture: "amd64",
      expectedNodeUID: "worker-1",
      tolerations: [
        { key: "worker", value: "lab", effect: "NoSchedule", operator: "Equal" },
      ],
    };
    disks.push({
      ...disks[0],
      name: "pending",
      uid: "pending-1",
      claimRequest: "2147483648",
      format: "QCOW2",
      phase: "WaitForFirstConsumer",
    });
    const guidance = "Choose a compatible storage node.";
    await page.route("**/disks/pending/management**", (r) =>
      r.fulfill({ json: { ...storageReview, uid: "pending-1", guidance } }),
    );
    await page.route("**/uploads/pending", (r) =>
      r.fulfill({ json: { uid: "pending-1", guidance } }),
    );
    // This host is absent from the visible inventory. A named read still works.
    await page.route("**/placement/nodes/*", (route) =>
      route.request().url().endsWith("/worker.example")
        ? route.fulfill({ json: placement })
        : route.fulfill({ status: 403, json: { message: "Node access denied" } }),
    );
    let binding;
    await page.route("**/uploads/pending/bind", (route) => {
      binding = route.request().postDataJSON();
      assert.equal(route.request().headers()["x-clusterdesk-request"], "1");
      return route.fulfill({
        status: 202,
        json: { job: "bind-fixture", state: "Pending" },
      });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "pending", exact: true }).click();
    const workspace = page.getByRole("article");
    await workspace
      .getByRole("button", { name: "Refresh storage review" })
      .waitFor();
    assert.equal(await workspace.getByText(guidance, { exact: true }).count(), 1);
    assert.match(await workspace.innerText(), /2 GiB/);
    assert.ok(await workspace.getByLabel(/Target node/).isVisible());
    const target = page.getByLabel(/Target node/);

    const accept = page.getByRole("checkbox", { name: /Use this node/ });
    const bind = page.getByRole("button", { name: "Bind pending claim" });
    await target.fill("denied");
    await page.getByText("Node access denied").waitFor();
    assert.ok(await bind.isDisabled());
    await target.fill(placement.node);
    await page.getByText("worker=lab · NoSchedule").waitFor();
    assert.ok(await bind.isDisabled());
    await accept.check();
    await bind.click();
    await page.getByText(/Job bind-fixture/).waitFor();
    assert.deepEqual(binding, { expectedDiskUID: "pending-1", placement });
    await page.keyboard.press("Escape");
    await page.getByRole("link", { name: "Virtual machines" }).click();
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("VM name").fill("placed");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select root", exact: true })
      .click();

    await target.fill(placement.node);

    await page
      .getByText(/Choose a node matching the guest architecture/)
      .waitFor();
    const create = page
      .getByRole("dialog")
      .getByRole("button", { name: "Review VM" });
    assert.ok(await create.isDisabled());

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "AMD64", exact: true })
      .click();

    await target.fill(placement.node);

    await accept.check();
    await target.fill("another");
    assert.ok(await create.isDisabled());
    await target.fill(placement.node);

    await accept.check();

    await nextVM(page);
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create VM" })
      .click();
    await page.getByText("placed created in lab.").waitFor();
    assert.deepEqual(
      calls.find((c) => c.path.endsWith("/vms") && c.method === "POST").body
        .placement,
      placement,
    );
  });

  test("stopped VM edits preserve identity, handle conflicts and set boot priority", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    await page.route(
      "**/api/v1/namespaces/lab/vms/debian-test/settings",
      (route) => {
        const request = route.request();
        assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
        if (request.method() === "GET")
          return route.fulfill({
            json: {
              resourceVersion: "82",
              cpu: 2,
              memoryMiB: 2048,
              bootOrder: {
                "disk/installer": 1,
                "disk/boot": 2,
                "interface/default": 0,
              },
            },
          });
        assert.equal(request.method(), "PATCH");
        assert.equal(request.headers()["x-clusterdesk-request"], "1");
        writes.push(request.postDataJSON());
        return writes.length === 1
          ? route.fulfill({ status: 409, json: { message: "Reopen settings" } })
          : route.fulfill({ status: 204 });
      },
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Settings");
    const panel = page.locator(".vm-detail");
    const edit = panel.getByRole("button", { name: "Edit VM settings" });
    assert.equal(await edit.count(), 0);
    await inventoryBack(page);
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await edit.click();
    const editor = page.getByRole("dialog");
    const save = editor.getByRole("button", { name: "Save settings" });
    await editor.getByLabel("CPU cores").fill("4");
    await editor.getByLabel("Memory (MiB)").fill("4096");
    await editor.getByLabel("Disk boot", { exact: true }).selectOption("1");
    assert.equal(await save.isDisabled(), true);
    await editor.getByLabel("Disk installer", { exact: true }).selectOption("0");
    await save.click();
    await editor.getByText("Reopen settings").waitFor();
    assert.deepEqual(writes, [
      {
        resourceVersion: "82",
        cpu: 4,
        memoryMiB: 4096,
        bootOrder: {
          "disk/installer": 0,
          "disk/boot": 1,
          "interface/default": 0,
        },
      },
    ]);
    await editor.getByRole("button", { name: "Cancel edits" }).click();
    await edit.click();
    await editor.getByLabel("CPU cores").fill("3");
    await save.click();
    await page.getByText(/Settings saved for debian-test/).waitFor();
    assert.deepEqual(writes[1], { resourceVersion: "82", cpu: 3 });
  });

  test("blank disk discovery, delayed binding and confirmed detach preserve storage", async (t) => {
    const { page, calls, disks, vms } = await fixture(t);
    const writes = [];
    await page.route("**/api/v1/storage-classes", (route) =>
      route.fulfill({
        json: {
          items: [
            {
              name: "local",
              isDefault: true,
              provisioner: "example.local",
              bindingMode: "WaitForFirstConsumer",
              allowExpansion: false,
            },
          ],
        },
      }),
    );
    await page.route("**/api/v1/namespaces/lab/disks", (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      writes.push([
        route.request().headers()["x-clusterdesk-request"],
        route.request().postDataJSON(),
      ]);
      const disk = {
        name: "scratch",
        namespace: "lab",
        uid: "blank-id",
        blank: true,
        volumeMode: "Filesystem",
        capacity: "12Gi",
        storageClass: "local",
        phase: "WaitForFirstConsumer",
      };
      disks.push(disk);
      return route.fulfill({ status: 201, json: disk });
    });
    await page.route(
      "**/api/v1/namespaces/lab/vms/debian-test/detachments",
      (route) => {
        writes.push([
          route.request().headers()["x-clusterdesk-request"],
          route.request().postDataJSON(),
        ]);
        vms[1].diskNames = [];
        return route.fulfill({ status: 204 });
      },
    );
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "Create blank disk" }).click();
    const panel = page.getByRole("dialog");
    await panel
      .locator("small")
      .filter({ hasText: /example.local/ })
      .waitFor();
    await panel.getByLabel("Disk name").fill("scratch");
    await panel.getByLabel(/Requested capacity/).fill("12");
    await panel.getByLabel("Storage class", { exact: true }).fill("local");
    await panel.getByLabel(/Volume mode/).selectOption("Filesystem");
    await panel.getByRole("button", { name: "Create disk" }).click();
    await page.getByRole("article").getByText("Created blank").waitFor();
    assert.deepEqual(writes, [
      [
        "1",
        {
          name: "scratch",
          capacityGiB: 12,
          storageClass: "local",
          volumeMode: "Filesystem",
        },
      ],
    ]);
    assert.equal(
      await page.getByRole("article")
        .getByText(/Delete unfinished upload|Choose a node for local storage/)
        .count(),
      0,
    );
    await page.getByRole("article").getByRole("button", { name: "Attach to VM" }).click();
    await panel.getByLabel("Stopped VM").selectOption({ label: "debian-test" });
    await panel.getByRole("button", { name: "Attach to VM" }).click();
    await vmTab(page, "Hardware");
    const detach = page
      .locator(".vm-detail")
      .getByRole("button", { name: "Detach scratch" });
    await detach.waitFor();
    assert.equal(
      calls.find((c) => c.path.endsWith("/attachments")).body.format,
      "Blank",
    );
    page.once("dialog", (d) => d.dismiss());
    await detach.click();
    assert.equal(writes.length, 1);
    page.once("dialog", (d) => d.accept());
    await detach.click();
    await detach.waitFor({ state: "hidden" });
    assert.deepEqual(writes[1], [
      "1",
      {
        disk: "scratch",
        expectedVmUID: "vm-stopped",
        expectedDiskUID: "blank-id",
      },
    ]);
    assert.equal(
      calls.some((c) => c.method === "DELETE"),
      false,
    );
  });

  test("storage class denial leaves manual entry available", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/storage-classes", (route) =>
      route.fulfill({ status: 403, json: { message: "List denied" } }),
    );
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "Create blank disk" }).click();
    await page.getByText(/Class list unavailable/).waitFor();
    await page.getByLabel("Storage class", { exact: true }).fill("known-class");
  });

  test("installing from ISO requires a separate reviewed target in this namespace", async (t) => {
    const { page, calls, disks } = await fixture(t);
    disks.push(
      { ...disks[0], name: "installer", uid: "iso", format: "ISO" },
      {
        ...disks[0],
        name: "target",
        uid: "blank",
        blank: true,
        format: undefined,
        phase: "WaitForFirstConsumer",
      },
      {
        ...disks[0],
        namespace: "other",
        name: "foreign",
        uid: "other",
        blank: true,
        format: undefined,
      },
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("VM name").fill("installed");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Install ISO", exact: true })
      .click();

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select installer", exact: true })
      .click();
    assert.equal(
      await page.getByRole("button", { name: "Select foreign" }).count(),
      0,
    );
    assert.ok(
      await page.getByRole("button", { name: "Select root" }).isDisabled(),
    );
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select target", exact: true })
      .click();

    const create = page
      .getByRole("dialog")
      .getByRole("button", { name: "Review VM" });
    assert.ok(await create.isDisabled());
    await page.getByRole("checkbox", { name: /can be overwritten/ }).check();
    await nextVM(page);
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create VM" })
      .click();
    await page.getByText("installed created in lab.").waitFor();
    assert.deepEqual(
      calls.find((c) => c.path.endsWith("/vms") && c.method === "POST").body,
      {
        name: "installed",
        architecture: "arm64",
        cpu: 2,
        memoryGiB: 2,
        disk: "installer",
        expectedDiskUID: "iso",
        installTarget: "target",
        expectedTargetUID: "blank",
      },
    );
  });

  test("first boot sends only the hostname and public key for a disk image", async (t) => {
    const { vms, page, calls } = await fixture(t);
    vms[0].diskNames = [];
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("VM name").fill("configured");

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select root", exact: true })
      .click();
    await page.getByText("First boot (optional)").click();
    await page.getByLabel("Guest hostname").fill("guest-1");
    const key =
      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f";
    const field = page.getByLabel("SSH public key");
    const create = page
      .getByRole("dialog")
      .getByRole("button", { name: "Create VM" });
    await field.fill("-----BEGIN PRIVATE KEY-----");
    await nextVM(page);
    await page
      .getByRole("alert")
      .filter({ hasText: /OpenSSH/ })
      .waitFor();
    assert.ok(!calls.some((c) => c.path.endsWith("/vms") && c.method === "POST"));
    await field.fill(key + " comment");
    await nextVM(page);
    await create.click();
    await page.getByText("configured created in lab.").waitFor();
    const body = calls.find(
      (c) => c.path.endsWith("/vms") && c.method === "POST",
    ).body;
    assert.equal(body.hostname, "guest-1");
    assert.equal(body.sshPublicKey, key);
  });
}
