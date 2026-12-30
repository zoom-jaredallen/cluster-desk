import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("running VM reports guest networking and confirms a same-architecture migration", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    const writes = [];
    await page.route("**/vms/pi-vm/guest", (r) =>
      r.fulfill({
        json: {
          agent: "connected",
          os: "Alpine guest",
          interfaces: [{ name: "pod", addresses: ["192.0.2.7"] }],
        },
      }),
    );
    await page.route("**/vms/pi-vm/runtime", (r) =>
      r.fulfill({
        json: {
          resourceVersion: "5",
          instanceUID: "live",
          instanceVersion: "9",
          node: "pi5",
          architecture: "arm64",
          targets: [
            {
              name: "other-arm",
              architecture: "arm64",
              uid: "two",
              warnings: ["The previous migration to this host failed."],
            },
            {
              name: "intel",
              architecture: "amd64",
              uid: "three",
              reason: "Incompatible architecture",
            },
          ],
          disks: [],
          volumeStatus: [],
        },
      }),
    );
    await page.route("**/vms/pi-vm/migrate", (r) => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await page.getByText("Guest details", { exact: true }).click();
    await page.getByText("Alpine guest").waitFor();
    await page.getByText(/192\.0\.2\.7/).waitFor();
    await vmTab(page, "Hardware");
    await page.getByText("Live operations", { exact: true }).click();
    const select = page.getByLabel("Destination node");
    await select.selectOption("two");
    assert.equal(
      await page.getByText("The previous migration to this host failed.").count(),
      1,
    );
    assert.equal(await select.locator('option[value="three"]').count(), 0);
    await page.getByRole("button", { name: "Migrate live" }).click();
    assert.equal(writes.length, 0);
    await page.getByRole("button", { name: "Confirm migration" }).click();
    await page.waitForFunction(
      () => !document.querySelector(".runtime .primary"),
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
  test("reviewed hot removal requires guest unmount acknowledgement", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    await page.route("**/vms/pi-vm/runtime", (r) =>
      r.fulfill({
        json: {
          resourceVersion: "5",
          instanceUID: "live",
          instanceVersion: "9",
          node: "pi5",
          architecture: "arm64",
          targets: [],
          disks: [
            {
              name: "scratch",
              uid: "data",
              claimUID: "pvc",
              action: "detach",
              target: "sdb",
            },
          ],
          volumeStatus: [],
        },
      }),
    );
    await page.route("**/vms/pi-vm/hotplug", (r) => {
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Hardware");
    await page.getByText("Live operations", { exact: true }).click();
    await page.locator(".runtime select").selectOption("data");
    await page.getByRole("button", { name: "Detach live" }).click();
    const confirm = page.getByRole("button", { name: "Confirm detach" });
    assert.equal(await confirm.isDisabled(), true);
    await page.locator('.runtime input[type="checkbox"]').check();
    await confirm.click();
    await page.waitForFunction(
      () => !document.querySelector(".runtime .primary"),
    );
    assert.equal(writes[0].unmounted, true);
    assert.equal(writes[0].claimUID, "pvc");
  });

  test("advanced hardware sends the reviewed topology and firmware together", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    await page.route("**/vms/debian-test/settings", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({
          json: {
            resourceVersion: "8",
            architecture: "amd64",
            cpu: 1,
            topology: { cores: 1, sockets: 1, threads: 1 },
            memoryMiB: 1024,
            firmware: "bios",
            firmwareOptions: ["bios", "uefi", "uefi-secure"],
            bootOrder: {},
          },
        });
      writes.push(r.request().postDataJSON());
      return r.fulfill({ status: 204 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Edit VM settings" }).click();
    await page.getByLabel("Sockets").fill("2");
    await page.getByLabel("Threads per core").fill("2");
    await page.getByLabel("Boot firmware").selectOption("uefi");
    await page.getByLabel(/Keep UEFI variables/).check();
    await page.getByRole("button", { name: "Save settings" }).click();
    await page.getByText(/Settings saved for debian-test/).waitFor();
    assert.deepEqual(writes, [
      {
        resourceVersion: "8",
        topology: { cores: 1, sockets: 2, threads: 2 },
        firmware: "uefi",
        persistentEFI: true,
      },
    ]);
  });

  test("RC31 reviews persistent firmware, swaps priorities and resets incompatible architecture choices", async (t) => {
    const { page, vms, calls } = await fixture(t);
    vms.length = 0;
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    const d = page.getByRole("dialog"),
      btn = (name) => d.getByRole("button", { name, exact: true });
    await d.getByLabel("VM name").fill("efi-test");
    await btn("Select root").click();
    const firmware = d.getByLabel("Boot firmware", { exact: true });
    await btn("ARM64").click();
    assert.deepEqual(
      await firmware
        .locator("option")
        .evaluateAll((nodes) => nodes.map((n) => n.value)),
      ["", "uefi"],
    );
    await firmware.selectOption("uefi");
    await d.getByLabel(/Keep UEFI variables/).check();
    await d.getByText(/64 MiB variable file/).waitFor();
    await btn("AMD64").click();
    assert.equal(await d.getByText(/64 MiB variable file/).count(), 0);
    await firmware.selectOption("uefi-secure");
    await d.getByLabel(/Keep UEFI variables/).check();
    await btn("ARM64").click();
    assert.equal(await firmware.inputValue(), "");
    await btn("AMD64").click();
    await firmware.selectOption("uefi-secure");
    assert.ok(!(await d.getByLabel(/Keep UEFI variables/).isChecked()));
    await d.getByLabel(/Keep UEFI variables/).check();
    await d.getByLabel("Priority for interface/default").selectOption("1");
    assert.equal(await d.getByLabel("Priority for disk/boot").inputValue(), "0");
    await d.getByLabel("Priority for disk/boot").selectOption("2");
    await d
      .locator("#build-firmware")
      .evaluate((e) => e.scrollIntoView({ block: "start" }));
    if (process.env.BOOT_SHOT)
      await page.screenshot({ path: process.env.BOOT_SHOT + "-desktop.png" });
    await page.setViewportSize({ width: 360, height: 800 });
    await d
      .locator("#build-firmware")
      .evaluate((e) => e.scrollIntoView({ block: "start" }));
    assert.ok(
      await d
        .locator(".builder-pane")
        .evaluate((e) => e.scrollWidth <= e.clientWidth + 1),
    );
    if (process.env.BOOT_SHOT)
      await page.screenshot({ path: process.env.BOOT_SHOT + "-phone.png" });
    await btn("Review VM").click();
    await btn("Edit firmware").click();
    assert.ok(await d.getByLabel(/Keep UEFI variables/).isChecked());
    await btn("Review VM").click();
    await btn("Create VM").click();
    await page.getByText("efi-test created in lab.").waitFor();
    const body = calls.find(
      (c) => c.method === "POST" && c.path.endsWith("/vms"),
    ).body;
    assert.equal(body.firmware, "uefi-secure");
    assert.equal(body.persistentEFI, true);
    assert.deepEqual(body.bootOrder, { "disk/boot": 2, "interface/default": 1 });
  });
  test("RC31 Hardware separates the current instance from next boot and protects saved variables", async (t) => {
    const { page, vms } = await fixture(t);
    const vm = vms.find((v) => v.name === "debian-test");
    vm.templateBoot = {
      firmware: "uefi",
      persistentEFI: true,
      bootOrder: { "disk/root": 1 },
    };
    vm.instanceBoot = { firmware: "bios", persistentEFI: false, bootOrder: {} };
    await page.route("**/vms/debian-test/settings", (r) =>
      r.fulfill({
        json: {
          resourceVersion: "8",
          architecture: "amd64",
          ...vm.templateBoot,
          firmwareOptions: ["uefi", "uefi-secure"],
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Hardware");
    const info = page.locator(".boot-hardware");
    await info.getByText("UEFI without Secure Boot", { exact: true }).waitFor();
    await info.getByText("BIOS", { exact: true }).waitFor();
    await info.getByText("Persistent", { exact: true }).waitFor();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Edit VM settings" }).click();
    const toggle = page.getByLabel(/Keep UEFI variables/);
    assert.ok(await toggle.isChecked());
    assert.ok(await toggle.isDisabled());
  });
  test("RC31 blocks unavailable state storage but permits temporary UEFI", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/firmware-storage?*", (r) =>
      r.fulfill({
        json: {
          state: "blocked",
          message: "Driver unavailable on the selected host",
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    const d = page.getByRole("dialog");
    await d.getByLabel("Boot firmware", { exact: true }).selectOption("uefi");
    await d.getByText("Driver unavailable on the selected host").waitFor();
    assert.ok(await d.getByLabel(/Keep UEFI variables/).isDisabled());
    assert.equal(
      await d.getByLabel("Boot firmware", { exact: true }).inputValue(),
      "uefi",
    );
  });
}
