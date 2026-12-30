import { immutable } from "../fixtures/immutable.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  const labBridge = immutable({
    namespace: "lab",
    name: "lab-l2",
    uid: "lan-uid",
    resourceVersion: "7",
    bridge: "br0",
    fluxOwner: "flux-system/lab",
    managed: false,
    subnet: "192.168.50.0/23",
  });
  test("virtual networks browse Flux references and prepare a VLAN manifest without creating it", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].networkRefs = ["lab/lab-l2"];
    let posts = 0,
      preview;
    await page.route("**/bridge-networks", (r) => {
      if (r.request().method() === "POST") posts++;
      return r.fulfill({ json: { available: true, items: [labBridge] } });
    });
    await page.route("**/api/v1/git/connection", (r) =>
      r.fulfill({ json: { repository: "example/lab" } }),
    );
    await page.route("**/bridge-networks/manifest", (r) => {
      preview = r.request().postDataJSON();
      return r.fulfill({ json: { yaml: "kind: NetworkAttachmentDefinition" } });
    });
    await page.goto(base + "/#/virtual-networks?namespace=lab");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await button("lab-l2").click();
    const d = page.getByRole("dialog");
    await d.getByRole("link", { name: "lab/pi-vm" }).waitFor();
    assert.equal(await button("Remove network").count(), 0);
    await page.keyboard.press("Escape");
    if (process.env.VN_SHOT)
      await page.screenshot({ path: process.env.VN_SHOT + "-list.png" });
    await button("Create network").click();
    await d.getByLabel("Definition name").fill("staff");
    await d.getByLabel("Existing node bridge").fill("br0");
    await d.getByLabel(/VLAN ID/).fill("40");
    await d.getByLabel(/LAN subnet/).fill("10.40.0.0/24");
    await d.getByLabel(/Eligible hosts/).fill("host-a,host-b");
    await button("Review definition").click();
    await d.getByText("Manage through Flux", { exact: true }).click();
    await button("Prepare Git manifest").click();
    await button("Download YAML").waitFor();
    assert.equal(preview.vlan, 40);
    assert.deepEqual(preview.hosts, ["host-a", "host-b"]);
    assert.equal(posts, 0);
  });
  for (const mode of ["LAN only", "Pod + LAN"])
    test(
      "VM creation reviews " + mode + " and binds network identity",
      async (t) => {
        const { page, vms, calls } = await fixture(t);
        vms.length = 0;
        let version = "7";
        await page.route("**/lab/bridge-networks", (r) =>
          r.fulfill({
            json: {
              available: true,
              items: [{ ...labBridge, resourceVersion: version }],
            },
          }),
        );
        await page.goto(base + "/#/vms?namespace=lab");
        await page.getByRole("button", { name: "Create VM" }).click();
        const d = page.getByRole("dialog"),
          btn = (name) => d.getByRole("button", { name, exact: true });
        await d.getByLabel("VM name").fill("network-demo");
        await btn("Select root").click();
        await btn(mode).click();
        const pick = d.getByLabel("LAN network", { exact: true }),
          consent = d.getByLabel(/I verified the host bridges/);
        await pick.selectOption("lan-uid");
        const mac = d.getByLabel(/^MAC address/);
        assert.match(await mac.inputValue(), /^02:/);
        await consent.check();
        version = "8";
        await btn("Refresh networks").click();
        await d
          .getByText(/Network changed. Select the current definition/)
          .first()
          .waitFor();
        assert.ok(await btn("Review VM").isDisabled());
        await pick.selectOption("lan-uid");
        await mac.fill("02:11:22:33:44:55");
        if (mode === "LAN only") await d.getByLabel(/Request DHCPv4/).check();
        else {
          await btn("Add LAN adapter").click();
          await pick.last().selectOption("lan-uid");
          await mac.last().fill("02:11:22:33:44:55");
          await consent.check();
          assert.ok(await btn("Review VM").isDisabled());
          await mac.last().fill("02:11:22:33:44:56");
          assert.ok(!(await consent.isChecked()));
        }
        await consent.check();
        if (mode === "LAN only") {
          await d
            .locator("#build-network")
            .evaluate((e) => e.scrollIntoView({ block: "start" }));
          if (process.env.VN_SHOT)
            await page.screenshot({ path: process.env.VN_SHOT + "-create.png" });
          await page.setViewportSize({ width: 360, height: 800 });
          assert.ok(
            await d
              .locator(".builder-pane")
              .evaluate((e) => e.scrollWidth <= e.clientWidth + 1),
          );
          if (process.env.VN_SHOT)
            await page.screenshot({ path: process.env.VN_SHOT + "-phone.png" });
        }
        await btn("Review VM").click();
        await btn("Edit network").click();
        assert.ok(await consent.isChecked());
        await btn("Review VM").click();
        await d
          .locator(".vm-review")
          .getByText(/02:11:22:33:44:55/)
          .waitFor();
        await btn("Create VM").click();
        await page.getByText("network-demo created in lab.").waitFor();
        const plan = calls.find(
          (c) => c.method === "POST" && c.path.endsWith("/vms"),
        ).body.networkPlan;
        assert.equal(plan.mode, mode === "LAN only" ? "lan" : "dual");
        assert.equal(plan.adapters.length, mode === "LAN only" ? 1 : 2);
        assert.equal(plan.dhcp, mode === "LAN only");
        assert.equal(plan.adapters[0].resourceVersion, "8");
        assert.equal(plan.adapters[0].uid, "lan-uid");
        assert.equal(plan.acknowledge, true);
      },
    );
}
