import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base, newPage } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("Connect scopes native commands and separate browser gateways to the selected VM", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].sshGateway = "https://access.example.org/#/client/ssh";
    vms[0].rdpGateway = "https://access.example.org/#/client/rdp";
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Console");
    const trigger = page.getByRole("button", { name: "Connect", exact: true });
    await trigger.click();
    for (const [name, suffix] of [
      [/SSH terminal/, "ssh"],
      [/Remote Desktop/, "rdp"],
    ]) {
      const link = page.getByRole("link", { name });
      assert.equal(
        await link.getAttribute("href"),
        "https://access.example.org/#/client/" + suffix,
      );
      assert.equal(await link.getAttribute("rel"), "noreferrer");
    }
    assert.match(
      await page
        .getByRole("link", { name: "Serial console" })
        .getAttribute("href"),
      /namespace=lab&vm=pi-vm&mode=serial/,
    );
    if (process.env.DESK_SCREENSHOTS) {
      await trigger.scrollIntoViewIfNeeded();
      await page.screenshot({
        path: process.env.DESK_SCREENSHOTS + "/connect.png",
      });
    }
    const native = page.getByRole("button", {
      name: "Native viewer and virtctl",
    });
    await native.click();
    const drawer = page.getByRole("dialog", {
      name: "Native viewer and virtctl",
    });
    assert.equal(
      await drawer
        .getByRole("link", { name: "Open native viewer" })
        .getAttribute("href"),
      "clusterdesk://vnc?namespace=lab&vm=pi-vm&uid=vm-running",
    );
    await drawer.getByRole("button", { name: "Copy Local VNC proxy" }).click();
    await drawer.getByText("Local VNC proxy command copied.").waitFor();
    assert.equal(
      await page.evaluate(() => navigator.clipboard.readText()),
      "virtctl vnc --proxy-only -n lab pi-vm",
    );
    await page.keyboard.press("Escape");
    await drawer.waitFor({ state: "hidden" });
    assert.ok(await native.evaluate((e) => document.activeElement === e));
    await page.keyboard.press("Escape");
    assert.equal(await trigger.getAttribute("aria-expanded"), "false");
  });
  test("mobile connection preferences persist and invalid gateway destinations stay hidden", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].sshGateway = "http://example.org/";
    await page.setViewportSize({ width: 375, height: 740 });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Console");
    await page.getByRole("button", { name: "Connect", exact: true }).click();
    assert.equal(
      await page
        .getByRole("link", { name: /SSH terminal|Remote Desktop/ })
        .count(),
      0,
    );
    const open = page.getByRole("button", { name: "Connection settings" });
    await open.click();
    const drawer = page.getByRole("dialog", { name: "Connection settings" });
    await drawer.getByRole("slider").first().fill("3");
    await drawer.getByRole("checkbox").uncheck();
    if (process.env.DESK_SCREENSHOTS)
      await page.screenshot({
        path: process.env.DESK_SCREENSHOTS + "/preferences.png",
      });
    assert.ok(await drawer.evaluate((e) => e.scrollWidth <= e.clientWidth));
    await drawer.getByRole("button", { name: "Close drawer" }).click();
    await open.click();
    assert.equal(await drawer.getByRole("slider").first().inputValue(), "3");
    assert.equal(await drawer.getByRole("checkbox").isChecked(), false);
    await drawer.getByRole("button", { name: "Restore defaults" }).click();
    assert.equal(await drawer.getByRole("slider").first().inputValue(), "6");
  });
  test("console denial offers a fresh connection and no guest input", async (t) => {
    const page = await newPage(t);
    let requests = 0;
    await page.route("**/tickets", (r) => {
      requests++;
      return r.fulfill({
        status: 403,
        json: { message: "Console access denied" },
      });
    });
    await page.goto(base + "/console.html?namespace=lab&vm=pi-vm&mode=vnc");
    await page.getByText("Console access denied").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Send Ctrl+Alt+Del" }).count(),
      0,
    );
    await page.getByRole("button", { name: "Reconnect" }).click();
    await page.getByText("Console access denied").waitFor();
    assert.equal(requests, 2);
  });

  test("a replacement guest requires a fresh inventory selection before console access", async (t) => {
    const page = await newPage(t);
    const seen = [];
    await page.route("**/tickets", (r) => {
      const h = r.request().headers();
      seen.push([h["x-clusterdesk-vm-uid"], h["x-clusterdesk-instance-uid"]]);
      return r.fulfill({
        status: 409,
        json: { message: "The running instance changed." },
      });
    });
    await page.goto(
      base +
        "/console.html?namespace=lab&vm=pi-vm&mode=serial&uid=vm1&instanceUID=boot1",
    );
    await page.getByText("The running instance changed.").waitFor();
    assert.deepEqual(seen, [["vm1", "boot1"]]);
    assert.equal(
      await page
        .getByRole("link", { name: "Return to virtual machines" })
        .getAttribute("href"),
      "/#/vms?namespace=lab",
    );
    assert.equal(
      await page.getByRole("button", { name: "Disconnect" }).count(),
      0,
    );
  });

  test("VM links open only the named identity and reject replacements", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/vms?namespace=lab&vm=pi-vm&uid=vm-running");
    await vmTab(page, "Console");
    await page
      .locator(".vm-detail")
      .getByRole("button", { name: "Connect", exact: true })
      .waitFor();
    await page.keyboard.press("Escape");
    await page.goto(base + "/#/vms?namespace=lab&vm=pi-vm&uid=replaced");
    await page.getByText(/selected VM is no longer available/).waitFor();
    assert.equal(await page.getByRole("dialog").count(), 0);
  });
  test("name-only console bookmarks pin both identities across reconnects", async (t) => {
    const page = await newPage(t);
    const seen = [];
    await page.route("**/tickets", (r) => {
      const h = r.request().headers();
      seen.push([h["x-clusterdesk-vm-uid"], h["x-clusterdesk-instance-uid"]]);
      return seen.length === 1
        ? r.fulfill({
            status: 201,
            json: {
              ticket: "unused-test-ticket",
              uid: "vm1",
              instanceUID: "boot1",
              node: "pi5",
              architecture: "arm64",
            },
          })
        : r.fulfill({ status: 409, json: { message: "Guest changed" } });
    });
    await page.routeWebSocket(/\/stream\?ticket=/, (socket) => socket.close());
    await page.goto(base + "/console.html?namespace=lab&vm=pi-vm&mode=serial");
    await page.getByText(/pi5.*arm64/i).waitFor();
    assert(!page.url().includes("unused-test-ticket"));
    await page.getByRole("button", { name: "Reconnect" }).click();
    await page.getByText("Guest changed").waitFor();
    assert.deepEqual(seen, [
      [undefined, undefined],
      ["vm1", "boot1"],
    ]);
  });
}
