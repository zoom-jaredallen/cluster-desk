import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { networkFixture, sampleService } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("load balancers page traverses 500 services, filters and opens mobile backends", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const sample = {
      namespace: "lab",
      name: "web",
      uid: "one",
      version: "1",
      type: "LoadBalancer",
      clusterIP: "10.1.1.1",
      addresses: ["192.0.2.7"],
      ports: [{ name: "http", protocol: "TCP", port: 80, target: "8080" }],
      kind: "VirtualMachinePool",
      target: "workers",
      owner: "Cluster Desk",
      status: "Endpoints ready",
      ready: 1,
      total: 1,
      known: true,
      managed: true,
      editable: true,
      reason: "",
      affinity: "None",
      traffic: "Cluster",
      selector: {},
      labels: {},
      note: "",
      manifest: "",
      events: [],
      warnings: [],
      backends: [
        {
          pod: "launcher",
          uid: "p",
          addresses: ["10.2.0.1"],
          node: "a",
          arch: "arm64",
          vm: "workers-1",
          ready: "Yes",
          serving: "Yes",
          terminating: "No",
          ports: ["http TCP/8080"],
          probe: "No guest probe",
          warning: "",
        },
      ],
    };
    await page.route("**/api/v1/load-balancers?*", (r) => {
      let i = Number(new URL(r.request().url()).searchParams.get("cursor"));
      return r.fulfill({
        json: {
          items: Array.from({ length: 100 }, (_, j) => ({
            ...sample,
            name: "web-" + (i + j),
            uid: String(i + j),
          })),
          warnings: [],
          cursor: i < 400 ? String(i + 100) : "",
        },
      });
    });
    await page.route("**/api/v1/namespaces/lab/load-balancers/web-499", (r) =>
      r.fulfill({ json: { ...sample, name: "web-499" } }),
    );
    await page.goto(base + "/#/load-balancers");
    await page.getByLabel("Search load balancers").fill("web-499");
    await page.getByRole("link", { name: "web-499" }).click();
    const overview = page.getByRole("tab", { name: "Overview" });
    await overview.waitFor();
    assert.equal(await page.locator("main h1").innerText(), "web-499");
    assert.equal(await page.getByRole("button", { name: "Copy 10.1.1.1" }).locator("svg").count(), 1);
    await page.getByText("1 / 1 endpoints ready", { exact: true }).waitFor();
    const copy = page.getByRole("button", { name: "Copy 10.1.1.1" });
    await page.evaluate(() => Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async () => { throw new Error("denied"); } },
    }));
    await copy.click();
    await page.getByText(/copy it manually/).waitFor();
    await overview.press("ArrowRight");
    await page.getByRole("tabpanel", {name:"Ports"}).waitFor();
    await page.keyboard.press("Home");
    await page.getByRole("tabpanel", {name:"Overview"}).waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole("tab", { name: "Backends" }).click();
    await page.getByText("workers-1", { exact: true }).first().waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("link", { name: "Back to Load balancers" }).click();
    assert.equal(
      await page.getByLabel("Search load balancers").inputValue(),
      "web-499",
    );
    await page.route("**/api/v1/namespaces/lab/load-balancers/web-499", (r) =>
      r.fulfill({ json: {
        ...sample, name: "web-499", target: "", known: false,
        status: "Readiness unknown", managed: false, backends: [],
      } }),
    );
    await page.setViewportSize({ width: 320, height: 640 });
    await page.getByRole("link", { name: "web-499" }).click();
    await page.getByText("Readiness unknown", { exact: true }).waitFor();
    assert.equal(await page.getByText(/Unknown ready|See selector|endpoints ready/i).count(), 0);
    assert.equal(await page.getByRole("button", { name: "Withdraw" }).count(), 0);
  });

  test("pool publication previews the exact target and requires typed confirmation", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const target = {
      kind: "VirtualMachinePool",
      name: "workers",
      uid: "p",
      version: "4",
      instance: "",
      reason: "",
      summary: "2 desired",
    };
    const sent = [];
    await page.route("**/api/v1/load-balancers?*", (r) =>
      r.fulfill({ json: { items: [], warnings: [], cursor: "" } }),
    );
    await page.route("**/api/v1/namespaces/lab/load-balancer-targets", (r) =>
      r.fulfill({ json: { items: [target], warnings: [] } }),
    );
    await page.route("**/api/v1/namespaces/lab/load-balancers", (r) => {
      sent.push(r.request().postDataJSON());
      return r.fulfill({
        json: {
          token: "review",
          expires: 9999999999,
          warnings: [],
          manifest: "kind: Service",
          previous: "",
        },
      });
    });
    await page.goto(base + "/#/load-balancers?namespace=lab");
    await page.getByRole("button", { name: "Publish service" }).click();
    await page.getByLabel("Service name", { exact: true }).fill("web");
    await page.getByLabel("Backend target").selectOption({ index: 1 });
    await page.getByLabel("Exposure").selectOption("LoadBalancer");
    await page.getByRole("button", { name: "Review publication" }).click();
    const apply = page.getByRole("button", { name: "Apply publication" });
    assert.ok(await apply.isDisabled());
    await page.getByLabel("Confirm Service name").fill("web");
    await apply.click();
    await page.waitForURL(/service=web/);
    assert.equal(sent.length, 2);
    assert.equal(sent[1].token, "review");
    assert.equal(sent[1].target.uid, "p");
  });

  test("reviewed edits reject stale confirmation and withdrawal waits for finalization", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const row = sampleService();
    let removed = false;
    await page.route("**/api/v1/load-balancers?*", (r) =>
      r.fulfill({ json: { items: [], warnings: [], cursor: "" } }),
    );
    await page.route("**/api/v1/namespaces/lab/load-balancers/web", (r) => {
      const method = r.request().method();
      if (method === "GET")
        return removed
          ? r.fulfill({ status: 404, json: { message: "gone" } })
          : r.fulfill({ json: row });
      const body = r.request().postDataJSON();
      assert.equal(body.uid, "one");
      if (body.token && method === "PATCH")
        return r.fulfill({ status: 409, json: { message: "Review again" } });
      if (body.token && method === "DELETE") {
        row.status = "Withdrawing";
        row.managed = false;
      }
      return r.fulfill({
        json: {
          token: "review",
          expires: 9999999999,
          warnings: [],
          manifest: "kind: Service",
          previous: "kind: Service",
        },
      });
    });
    await page.goto(base + "/#/load-balancers?scope=lab&service=web");
    const click = (name) =>
      page.getByRole("button", { name, exact: true }).click();
    await click("Edit service");
    await click("Review changes");
    await page.getByLabel("Confirm Service name").fill("web");
    await click("Apply changes");
    await page.getByText("Review again", { exact: true }).waitFor();
    await click("Back");
    await click("Cancel");
    await click("Withdraw");
    await click("Review withdrawal");
    await page.getByLabel("Confirm Service name").fill("web");
    await click("Apply withdrawal");
    await page.getByText(/Waiting for Kubernetes and the provider/).waitFor();
    removed = true;
    await page.waitForURL(/#\/load-balancers$/);
  });

  test("container-only networking reviews issuance and TLS routing with namespace breadcrumbs", async (t) => {
    const { page, writes } = await networkFixture(t);
    const button = (name) => page.getByRole("button", { name, exact: true });
    await page.goto(base + "/#/certificates?namespace=lab");
    await button("Request certificate").click();
    await page.getByLabel(/^Certificate name/).fill("leaf");
    await page.getByLabel(/^DNS names/).fill("web.example.test");
    await page
      .getByRole("combobox", { name: /^Issuer/ })
      .selectOption({ index: 1 });
    await button("Review issuance").click();
    await page.getByLabel(/^Confirm certificate name/).fill("leaf");
    await button("Request issuance").click();
    await page.getByRole("link", { name: /Create ingress/i }).click();
    await page.getByLabel(/^Ingress name/).fill("front");
    await page.getByLabel(/^Ingress class/).selectOption("traefik");
    await page.getByLabel(/^Hostname/).fill("web.example.test");
    await page
      .getByRole("combobox", { name: /^Service\s+Choose a Service|^Service$/ })
      .selectOption("web");
    await page.getByLabel(/^Service port/).selectOption("80");
    assert.equal(await page.getByLabel(/^Certificate name/).inputValue(), "leaf");
    await button("Review creation").click();
    await page.getByLabel(/^Confirm Ingress name/).fill("front");
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create ingress", exact: true })
      .click();
    await page
      .getByText("2 / 2 endpoints ready", { exact: false })
      .first()
      .waitFor();
    assert.equal(await page.locator("main h1").innerText(), "front");
    assert.equal(await page.getByRole("link", { name: "web", exact:true }).count(), 1);
    assert.equal(await page.getByRole("button", { name: "Withdraw ingress" }).locator("svg").count(), 1);
    assert.equal(writes.length, 4);
    assert.ok(writes.every((w) => w.header === "1"));
    assert.equal(writes[1].body.confirm.token, "review-certificates");
    assert.equal(writes[3].body.token, "review-ingresses");
    assert.equal(writes[3].body.certificate, "leaf");
    assert.equal(writes[3].body.port, 80);
    await page.setViewportSize({ width: 390, height: 844 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("link", { name: "Back to Ingresses" }).click();
    await page.getByRole("link", { name: "front", exact: true }).click();
    assert.match(page.url(), /namespace=lab/);
  });

  test("viewer can search 500 certificates and inspect details without mutation controls", async (t) => {
    const { page, writes, reply, certificate } = await networkFixture(
      t,
      "viewer",
    );
    const name = "leaf-" + "abcdefghij.".repeat(14) + "test";
    await reply("certificates?*", {
      state: "available",
      items: Array.from({ length: 500 }, (_, i) => ({
        ...certificate,
        name: i === 499 ? name : "sample-" + i,
        uid: "c" + i,
      })),
    });
    await reply("namespaces/lab/certificates/" + name, { ...certificate, name });
    await page.goto(base + "/#/certificates?namespace=lab");
    await page.getByLabel("Search certificates").fill(name);
    const link = page.getByRole("link", { name, exact: true });
    await link.focus();
    await link.press("Enter");
    await page.getByRole("heading", { name, exact: true }).waitFor();
    assert.equal(
      await page.getByRole("link", { name: /Create ingress/i }).count(),
      0,
    );
    await page.setViewportSize({ width: 390, height: 844 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("link", { name: "Back to Certificates" }).click();
    assert.equal(await page.getByLabel("Search certificates").inputValue(), name);
    assert.equal(
      await page.getByRole("button", { name: "Request certificate" }).count(),
      0,
    );
    assert.deepEqual(writes, []);
  });

  test("Service to HTTP route preserves scope when certificate management is disabled", async (t) => {
    const { page, reply } = await networkFixture(t);
    await reply("capabilities*", {
      modules: ["workloads"],
      features: ["workloads"],
    });
    await reply("namespaces/lab/load-balancers/web", {
      ...sampleService(),
      kind: "Deployment",
      target: "web",
      selector: { app: "web" },
    });
    await reply("load-balancers?*", { items: [], warnings: [], cursor: "" });
    await reply("namespaces/lab/ingress-options", {
      classes: [],
      services: [{ name: "web", ports: [{ name: "http", port: 80 }] }],
      certificateEnabled: false,
      warnings: [],
    });
    await page.goto(
      base + "/#/load-balancers?namespace=lab&scope=lab&service=web",
    );
    await page.getByRole("link", { name: "Create ingress" }).click();
    const form = page.getByRole("dialog");
    await form.getByLabel(/^Ingress name/).waitFor();
    assert.equal(
      new URLSearchParams(page.url().split("?")[1]).get("namespace"),
      "lab",
    );
    const service = form.getByRole("combobox", {
      name: /^Service\s+Choose a Service|^Service$/,
    });
    await service
      .locator('option[value="web"],option:text-is("web")')
      .first()
      .waitFor({ state: "attached" });
    assert.equal(await service.inputValue(), "web");
    // Some engines retarget isDisabled() to the enabled parent select.
    const certificate = form.locator('option[value="certificate"]');
    assert.ok(await certificate.evaluate((option) => option.matches(":disabled")));
    assert.ok(await form.locator('option[value="http"]').evaluate((option) => option.matches(":enabled")));
  });

  test("denied certificate discovery offers no write and explains the missing access", async (t) => {
    const { page, reply } = await networkFixture(t);
    await reply("certificates?*", {
      state: "denied",
      items: [],
      message: "Certificate access denied",
    });
    await page.goto(base + "/#/certificates?namespace=lab");
    await page.getByText(/Certificate access denied/).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Request certificate" }).count(),
      0,
    );
  });
}
