import { immutable } from "../fixtures/immutable.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  const serviceFixture = immutable({
    name: "guest-ssh",
    uid: "svc-1",
    resourceVersion: "12",
    type: "ClusterIP",
    protocol: "TCP",
    port: 2222,
    targetPort: 22,
    clusterIP: "10.0.0.2",
    externalAddresses: [],
    lifetime: "instance",
    readyEndpoints: 1,
  });
  async function openAccess(page, guest = "pi-vm") {
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: guest, exact: true }).click();
    await vmTab(page, "Network");
    await page.getByRole("button", { name: "View service access" }).click();
    return page.locator(".vm-detail");
  }
  test("guest service publication and withdrawal bind both reviewed identities", async (t) => {
    const { page } = await fixture(t);
    const writes = [];
    await page.route("**/vms/pi-vm/services", (route) => {
      const req = route.request();
      assert.equal(req.headers()["x-clusterdesk-vm-uid"], "vm-running");
      if (req.method() === "GET")
        return route.fulfill({
          json: {
            resourceVersion: "42",
            instanceUID: "current",
            services: writes.length === 1 ? [serviceFixture] : [],
          },
        });
      assert.equal(req.headers()["x-clusterdesk-request"], "1");
      writes.push(req.postDataJSON());
      return route.fulfill({ status: req.method() === "POST" ? 201 : 202 });
    });
    const panel = await openAccess(page);
    const publish = panel.getByRole("button", { name: "Publish a port" });
    await publish.press("Enter");
    await panel.getByLabel("Service name", { exact: true }).fill("guest-ssh");
    await panel.getByLabel("Service port", { exact: true }).fill("2222");
    await panel.getByRole("button", { name: "Review access" }).click();
    await panel.getByRole("heading", { name: "Review service access" }).waitFor();
    assert.equal(writes.length, 0);
    await panel.getByLabel("Confirm VM name").fill("pi-vm");
    await panel
      .getByRole("button", { name: "Publish Service", exact: true })
      .click();
    await panel.getByText("1 ready endpoint", { exact: true }).waitFor();
    await panel.getByText("guest-ssh.lab.svc:2222", { exact: true }).waitFor();
    assert.deepEqual(writes[0], {
      name: "guest-ssh",
      type: "ClusterIP",
      protocol: "TCP",
      port: 2222,
      targetPort: 22,
      resourceVersion: "42",
      instanceUID: "current",
      confirmName: "pi-vm",
      allowExternal: false,
      allowTemplateLabel: false,
    });
    await panel.getByRole("button", { name: "Withdraw guest-ssh" }).click();
    await panel.getByLabel("Confirm Service name").fill("guest-ssh");
    await panel
      .getByRole("button", { name: "Withdraw Service", exact: true })
      .click();
    await panel.getByText(/Withdrawal requested/).waitFor();
    assert.deepEqual(writes[1], {
      resourceVersion: "42",
      name: "guest-ssh",
      serviceUID: "svc-1",
      serviceVersion: "12",
      confirmName: "guest-ssh",
    });
  });
  test("external and persistent access require review, keyboard return and fresh state after conflict", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    let count = 0;
    await page.route("**/vms/debian-test/services", (route) => {
      if (route.request().method() === "GET")
        return route.fulfill({
          json: { resourceVersion: "8", instanceUID: "", services: [] },
        });
      const change = route.request().postDataJSON();
      assert.ok(change.allowExternal && change.allowTemplateLabel);
      assert.equal(change.targetPort, 3389);
      count++;
      return route.fulfill({
        status: 409,
        json: { message: "The VM changed. Refresh service access." },
      });
    });
    const panel = await openAccess(page, "debian-test");
    const open = panel.getByRole("button", { name: "Publish a port" });
    await open.click();
    await panel.getByLabel("Guest application").selectOption("rdp");
    await panel.getByLabel("Service type").selectOption("LoadBalancer");
    await panel.getByRole("button", { name: "Review access" }).click();
    await panel.getByLabel("Confirm VM name").fill("debian-test");
    const save = panel.getByRole("button", {
      name: "Publish Service",
      exact: true,
    });
    assert.ok(await save.isDisabled());
    await panel.getByLabel(/Allow the VM template label/).check();
    assert.ok(await save.isDisabled());
    await panel.getByLabel(/Allow external access/).check();
    assert.ok(await panel.evaluate((e) => e.scrollWidth <= e.clientWidth));
    await save.click();
    await panel.getByText(/The VM changed/).waitFor();
    assert.equal(count, 1);
    assert.equal(await save.count(), 0);
    await panel.getByRole("button", { name: "Refresh access" }).click();
    await open.click();
    await page.keyboard.press("Escape");
    assert.ok(await open.evaluate((e) => document.activeElement === e));
  });
  test("operators can inspect endpoint warnings without service mutation controls", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    await page.route("**/vms/pi-vm/services", (route) =>
      route.fulfill({
        json: {
          resourceVersion: "42",
          instanceUID: "current",
          endpointWarning: "Endpoint readiness unavailable",
          services: [
            {
              ...serviceFixture,
              type: "LoadBalancer",
              externalAddresses: ["2001:db8::5"],
              readyEndpoints: undefined,
            },
          ],
        },
      }),
    );
    const panel = await openAccess(page);
    await panel.getByText("[2001:db8::5]:2222", { exact: true }).waitFor();
    await panel.getByText("Endpoint readiness unavailable").waitFor();
    assert.equal(
      await panel
        .getByRole("button", { name: /Publish a port|Withdraw guest/ })
        .count(),
      0,
    );
  });

  test("bridge definitions require reviewed names and exact removal identity", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    let items = [];
    const writes = [];
    await page.route("**/lab/bridge-networks", (r) => {
      const req = r.request();
      if (req.method() === "GET")
        return r.fulfill({ json: { available: true, items } });
      writes.push(req.postDataJSON());
      items =
        req.method() === "POST"
          ? [
              {
                name: "tenant",
                bridge: "br-lab",
                plugin: "bridge",
                uid: "one",
                resourceVersion: "7",
                managed: true,
              },
            ]
          : [];
      return r.fulfill({ status: items.length ? 201 : 202 });
    });
    await page.route("**/lab/vms/debian-test/networks", (r) =>
      r.fulfill({
        json: { interfaces: [], attachments: [], resourceVersion: "9" },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Network");
    await page
      .getByRole("button", { name: "Namespace networks" })
      .click({ timeout: 2000 });
    await page.getByRole("button", { name: "Define bridge" }).click();
    await page.getByLabel("Definition name").fill("tenant");
    await page.getByLabel("Existing node bridge").fill("br-lab");
    await page.getByRole("button", { name: "Review definition" }).click();
    const submit = page.getByRole("button", { name: "Create definition" });
    assert.ok(await submit.isDisabled());
    await page.getByLabel("Confirm namespace").fill("lab");
    await page.getByLabel(/I verified the bridge/).check();
    if (process.env.BRIDGE_CAPTURE)
      for (const width of [1280, 390]) {
        await page.setViewportSize({ width, height: 844 });
        await submit.scrollIntoViewIfNeeded();
        await page.screenshot({
          path: process.env.BRIDGE_CAPTURE + "/bridge-" + width + ".png",
          animations: "disabled",
        });
      }
    await submit.click();
    await page.getByRole("button", { name: "Remove tenant" }).click();
    const remove = page.getByRole("button", { name: "Remove definition" });
    assert.ok(await remove.isDisabled());
    await page.getByLabel("Confirm definition").fill("tenant");
    await page.getByLabel(/I checked external/).check();
    await remove.click();
    await page.getByText(/Removal requested for tenant/).waitFor();
    assert.deepEqual(writes, [
      {
        name: "tenant",
        bridge: "br-lab",
        confirmNamespace: "lab",
        acknowledge: true,
      },
      {
        name: "tenant",
        uid: "one",
        resourceVersion: "7",
        confirmName: "tenant",
        acknowledge: true,
      },
    ]);
  });
  test("bridge management hides mutations for operators and unavailable APIs", async (t) => {
    const { page } = await fixture(t);
    await access(page, "operator");
    let available = true;
    await page.route("**/lab/bridge-networks", (r) =>
      r.fulfill({
        json: {
          available,
          items: [
            {
              name: "tenant",
              bridge: "br-lab",
              uid: "one",
              resourceVersion: "7",
              managed: true,
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "debian-test", exact: true }).click();
    await vmTab(page, "Network");
    await page
      .getByRole("button", { name: "Namespace networks" })
      .click({ timeout: 2000 });
    await page.getByText("tenant", { exact: true }).waitFor();
    assert.equal(
      await page
        .getByRole("button", { name: /Define bridge|Remove tenant/ })
        .count(),
      0,
    );
    available = false;
    await page.getByRole("button", { name: "Refresh definitions" }).click();
    await page.getByText(/Multus definition API is unavailable/).waitFor();
  });
}
