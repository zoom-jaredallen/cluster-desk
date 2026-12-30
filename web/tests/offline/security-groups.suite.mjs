import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("security groups review shared assignments and distinguish Multus from primary rollout", async (t) => {
    const { page } = await fixture(t);
    const member = {
      namespace: "lab",
      vm: "pi-vm",
      uid: "vm-running",
      network: "pod",
      attachmentUID: "",
    };
    const primary = {
      member,
      architecture: "arm64",
      provider: "primary",
      attachment: "",
      binding: "Masquerade",
      status: "Eligible",
      detail: "Primary path",
      policies: [],
    };
    const lan = {
      ...primary,
      member: { ...member, network: "lan", attachmentUID: "" },
      attachment: "lab/bridge",
      binding: "Bridge",
      provider: "multus",
      status: "Unsupported network",
      enforcement: "Unsupported network",
      detail:
        "This Multus interface is outside K3s security group coverage. Use the LAN firewall to control traffic on this path.",
    };
    const resource = {
      kind: "NetworkPolicy",
      namespace: "lab",
      name: "cd-sg-example",
      group: "",
      action: "Create",
      status: "Stage primary policy",
      before: "",
      after: "kind: NetworkPolicy",
    };
    let state = {
      namespace: "management",
      version: "",
      groups: [],
      previous: [],
      hasPrevious: false,
      interfaces: [primary, lan],
      resources: [],
      warnings: [],
      blockers: [],
      token: "",
      expires: 0,
    };
    const confirmed = [];
    await page.route("**/api/v1/security-groups", async (route) => {
      const req = route.request();
      if (req.method() === "GET") return route.fulfill({ json: state });
      const input = req.postDataJSON();
      const next = {
        ...state,
        token: "review",
        expires: 2000000000,
        resources: [resource],
        groups:
          input.operation === "save"
            ? input.groups.map((g) => ({ ...g, revision: 1 }))
            : state.groups,
      };
      if (!input.confirm) return route.fulfill({ json: next });
      confirmed.push(input);
      state = { ...next, version: "1" };
      return route.fulfill({ status: 204 });
    });
    await page.goto(base + "/#/security-groups");
    const button = (name) => page.getByRole("button", { name });
    await button("Create group").click();
    await page.getByPlaceholder("web-tier").fill("web-tier");
    await button("Add rule").click();
    await page.getByRole("textbox", { name: "IPv4 CIDR" }).fill("192.0.2.0/24");
    assert.equal(await page.getByRole("dialog").count(), 0);
    const tab = (name) => page.getByRole("tab", { name });
    await tab(/Outbound rules/).click();
    await page
      .getByRole("tab", { name: /Outbound rules/, selected: true })
      .waitFor();
    await button("Add rule").click();
    const service = page.getByLabel("Service and protocol");
    assert.equal(
      await service.locator('option[value="ICMP"]').evaluate((option) => option.disabled),
      true,
    );
    await service.selectOption("UDP53");
    assert.equal(
      await page.getByLabel("Port", { exact: true }).inputValue(),
      "53",
    );
    await service.selectOption("UDP");
    await page.getByLabel("Port", { exact: true }).fill("5000");
    await page.getByLabel("End port").fill("4999");
    await page
      .getByRole("textbox", { name: "IPv4 CIDR" })
      .fill("198.51.100.0/24");
    assert.ok(await button("Review changes").isDisabled());
    await page.getByLabel("End port").fill("5010");
    await tab(/Inbound rules/).click();
    await page
      .getByRole("tab", { name: /Inbound rules/, selected: true })
      .waitFor();
    assert.equal(
      await page.getByRole("textbox", { name: "IPv4 CIDR" }).inputValue(),
      "192.0.2.0/24",
    );
    await tab(/Interfaces · 0/).click();
    await page
      .getByRole("tab", { name: /Interfaces · 0/, selected: true })
      .waitFor();
    await page.getByLabel(/pi-vm · pod/).check();
    assert.equal(await page.getByLabel(/pi-vm · lan/).isDisabled(), true);
    await button("Review changes").click();
    await page
      .getByRole("dialog")
      .getByText(/UDP 5000–5010/)
      .waitFor();
    assert.equal(await button("Save library").isDisabled(), true);
    await page.getByLabel(/I reviewed/).check();
    await button("Save library").click();
    await page.getByText("Primary only").last().waitFor();
    assert.equal(confirmed[0].groups[0].members.length, 1);
    assert.deepEqual(confirmed[0].groups[0].rules[1], {
      direction: "Egress",
      protocol: "UDP",
      port: 5000,
      endPort: 5010,
      cidr: "198.51.100.0/24",
      peer: "",
    });
    await page.getByRole("link", { name: /web-tier/ }).click();
    await tab(/Outbound rules/).click();
    await page
      .getByRole("tab", { name: /Outbound rules/, selected: true })
      .waitFor();
    await page.waitForURL(/group=.*tab=outbound/);
    await page.reload();
    await page.getByRole("heading", { name: "web-tier", exact: true }).waitFor();
    assert.equal(await page.getByLabel("End port").inputValue(), "5010");
    await page.setViewportSize({ width: 375, height: 812 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    const crumbs = page.getByRole("navigation", { name: "Breadcrumb" });
    await crumbs.getByText("web-tier").waitFor();
    await page.getByLabel("End port").fill("5020");
    page.once("dialog", (d) => d.dismiss());
    await crumbs.getByRole("link", { name: /Back to Security groups/i }).click();
    await page.waitForURL(/group=.*tab=outbound/);
    assert.equal(await page.getByLabel("End port").inputValue(), "5020");
    page.once("dialog", (d) => d.accept());
    await crumbs.getByRole("link", { name: /Back to Security groups/i }).click();
    await page.setViewportSize({ width: 1280, height: 800 });
    assert.equal(confirmed[0].token, "review");
    await button(/^Interfaces$/).click();
    await page.getByRole("table").getByText("Unsupported network").waitFor();
    await page
      .getByRole("row")
      .filter({ hasText: "lab/bridge" })
      .getByRole("button", { name: "pi-vm" })
      .click();
    await page
      .getByText(
        "This Multus interface is outside K3s security group coverage. Use the LAN firewall to control traffic on this path.",
        {
          exact: true,
        },
      )
      .waitFor();
    await button("Close drawer").click();
    await page.setViewportSize({ width: 390, height: 844 });
    await button(/^Rollout ·/).click();
    await page.getByLabel("Rollout scope").selectOption("lab");
    await button(/Review rollout/).click();
    await page.locator("summary").filter({ hasText: "cd-sg-example" }).click();
    await page.getByText("kind: NetworkPolicy").waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
    await page.getByLabel(/I reviewed/).check();
    await button("Apply rollout").click();
    await page.getByText(/Rollout submitted/).waitFor();
    assert.equal(confirmed[1].namespace, "lab");
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Network");
    await page
      .locator(".vm-detail")
      .getByRole("button", { name: "Security groups" })
      .click();
    const drawer = page.getByRole("dialog", { name: "VM security groups" });
    assert.equal(
      await drawer.getByRole("checkbox", { name: /web-tier/ }).isChecked(),
      true,
    );
    await drawer.getByRole("button", { name: /lab\/bridge/ }).click();
    assert.equal(
      await drawer.getByRole("checkbox", { name: /web-tier/ }).count(),
      0,
    );
    await drawer
      .getByText(
        "This Multus interface is outside K3s security group coverage. Use the LAN firewall to control traffic on this path.",
        {
          exact: true,
        },
      )
      .waitFor();
  });

  test("group links preserve namespace, guard stale revisions and handle deleted groups", async (t) => {
    const { page } = await fixture(t);
    const id = "a".repeat(32),
      name = "a".repeat(63);
    let version = "1";
    await page.route("**/api/v1/security-groups", (r) =>
      r.fulfill({
        json: {
          version,
          groups: [
            {
              id,
              name,
              revision: 1,
              description: "",
              ingress: true,
              egress: false,
              rules: [],
              members: [],
            },
          ],
          interfaces: [],
          resources: [],
          warnings: [],
          blockers: [],
        },
      }),
    );
    await page.goto(
      base + "/#/security-groups?namespace=lab&group=" + id + "&tab=settings",
    );
    await page.getByLabel("Description", { exact: true }).fill("Updated");
    const review = page.getByRole("button", { name: "Review changes" });
    assert.ok(await review.isEnabled());
    await page.setViewportSize({ width: 360, height: 760 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    version = "2";
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText(/The library changed/).waitFor();
    assert.ok(await review.isDisabled());
    // The hash changes before the discard prompt finishes and the directory mounts.
    await Promise.all([
      page.waitForEvent("dialog").then((dialog) => dialog.accept()),
      page.getByRole("link", { name: "Back to Security groups" }).click(),
    ]);
    await page.waitForURL(/security-groups\?namespace=lab$/);
    await page.getByRole("button", { name: "Create group" }).waitFor();
    await page.goto(base + "/#/security-groups?namespace=lab&group=missing");
    await page.getByText("Group unavailable").waitFor();
    assert.equal(await review.count(), 0);
  });

  test("security group templates copy notes and self references without assignments", async (t) => {
    const { page } = await fixture(t);
    const id = "a".repeat(32),
      member = {
        namespace: "lab",
        vm: "pi-vm",
        uid: "vm-running",
        network: "pod",
        attachmentUID: "",
      };
    const rule = {
      direction: "Ingress",
      protocol: "TCP",
      port: 443,
      cidr: "",
      peer: id,
      description: "Internal web",
    };
    let state = {
      namespace: "management",
      version: "1",
      groups: [
        {
          id,
          name: "web",
          description: "",
          revision: 1,
          ingress: true,
          egress: false,
          rules: [rule],
          members: [member],
        },
      ],
      interfaces: [],
      resources: [],
      warnings: [],
      blockers: [],
      previous: [],
    };
    const saved = [];
    await page.route("**/api/v1/security-groups", (route) => {
      if (route.request().method() === "GET")
        return route.fulfill({ json: state });
      const input = route.request().postDataJSON();
      const next = {
        ...state,
        version: String(Number(state.version) + 1),
        groups: input.groups.map((g) => ({ ...g, revision: 1 })),
        token: "review",
        expires: 2000000000,
      };
      if (!input.confirm) return route.fulfill({ json: next });
      saved.push(input);
      state = next;
      return route.fulfill({ status: 204 });
    });
    const button = (name) => page.getByRole("button", { name, exact: true });
    const save = async () => {
      await button("Review changes").click();
      await page.getByLabel(/I reviewed/).check();
      await button("Save library").click();
    };
    await page.goto(base + "/#/security-groups?group=" + id);
    await button("Save as template").click();
    await page.getByPlaceholder("web-tier").fill("internal-template");
    assert.equal(await page.getByRole("tab", { name: /Interfaces/ }).count(), 0);
    await save();
    await page.getByRole("link", { name: "Use template" }).waitFor();
    const template = saved[0].groups[1];
    assert.equal(template.template, true);
    assert.deepEqual(template.members, []);
    assert.equal(template.rules[0].peer, template.id);
    await page.getByRole("link", { name: "Use template" }).click();
    await page.getByPlaceholder("web-tier").fill("web-copy");
    assert.equal(
      await page.getByLabel("Rule description").inputValue(),
      "Internal web",
    );
    await button("Duplicate rule 1").click();
    await page.getByLabel("Rule description").nth(1).fill("Second endpoint");
    assert.ok(await button("Review changes").isDisabled());
    await page
      .getByRole("spinbutton", { name: "Port", exact: true })
      .nth(1)
      .fill("8443");
    await page.setViewportSize({ width: 375, height: 812 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await save();
    await page.getByRole("link", { name: "web-copy", exact: true }).waitFor();
    const copy = saved[1].groups[2];
    assert.ok(!copy.template);
    assert.deepEqual(copy.members, []);
    assert.ok(copy.rules.every((r) => r.peer === copy.id));
    assert.equal(copy.rules[1].description, "Second endpoint");
    await page.goto(base + "/#/security-groups?group=" + id);
    await button("Duplicate group").click();
    await page.getByPlaceholder("web-tier").fill("direct-copy");
    await save();
    await page.getByRole("link", { name: "direct-copy", exact: true }).waitFor();
    const direct = saved[2].groups[3];
    assert.deepEqual(direct.members, []);
    assert.notEqual(direct.id, id);
    assert.equal(direct.rules[0].peer, direct.id);
    await button("Templates").click();
    await page.getByRole("link", { name: /Web server/ }).click();
    await page.getByPlaceholder("web-tier").fill("site");
    assert.equal(
      await page.getByRole("textbox", { name: "IPv4 CIDR" }).count(),
      2,
    );
    assert.ok(await button("Review changes").isDisabled());
  });
  test("interface evidence distinguishes configuration from manual checks and expires on changed inventory", async (t) => {
    const { page } = await fixture(t);
    await page.clock.install();
    let observation = "first";
    const member = {
      namespace: "lab",
      vm: "pi-vm",
      uid: "vm-running",
      network: "pod",
      attachmentUID: "",
    };
    await page.route("**/api/v1/security-groups", (route) =>
      route.fulfill({
        json: {
          namespace: "management",
          version: "1",
          groups: [],
          interfaces: [
            {
              member,
              architecture: "arm64",
              provider: "primary",
              attachment: "",
              binding: "Masquerade",
              status: "Launcher matched",
              detail: "Check guest traffic separately",
              policies: ["web"],
              enforcement: "Policy applied",
              observation,
            },
          ],
          resources: [],
          warnings: [],
          blockers: [],
        },
      }),
    );
    await page.goto(base + "/#/security-groups?view=interfaces");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await page
      .getByRole("table")
      .getByText("Policy applied", { exact: true })
      .waitFor();
    await button("pi-vm").click();
    await button("Record failed check").click();
    await button("Close drawer").click();
    await page.getByRole("table").getByText("Failed", { exact: true }).waitFor();
    await page.clock.fastForward(3600001);
    await page
      .getByRole("table")
      .getByText("Policy applied", { exact: true })
      .waitFor();
    await button("pi-vm").click();
    await button("Record passed check").click();
    await button("Close drawer").click();
    await page
      .getByRole("table")
      .getByText("Verified", { exact: true })
      .waitFor();
    await page.getByLabel("Filter enforcement").selectOption("Verified");
    observation = "after-restart";
    await button("Refresh").click();
    await page.getByText("No resources match these filters.").waitFor();
    await page.getByLabel("Filter enforcement").selectOption("");
    await page
      .getByRole("table")
      .getByText("Policy applied", { exact: true })
      .waitFor();
  });
  test("group history filters changes and automatic results expire without a manual refresh", async (t) => {
    const { page } = await fixture(t);
    await page.clock.install();
    const at = Math.floor(Date.now() / 1000);
    let reads = 0;
    await page.route("**/api/v1/security-groups", (route) => {
      reads++;
      return route.fulfill({
        json: {
          namespace: "management",
          version: "1",
          groups: [],
          previous: [],
          resources: [],
          warnings: [],
          blockers: [],
          history: [
            {
              at,
              actor: "alice",
              operation: "save",
              subject: "web",
              detail: "Added Ingress TCP 443",
            },
            {
              at: at - 10,
              actor: "bob",
              operation: "rollout",
              subject: "Completed",
              detail: "HTTP 204",
            },
          ],
          interfaces: [
            {
              member: {
                namespace: "lab",
                vm: "pi-vm",
                uid: "vm-running",
                network: "pod",
                attachmentUID: "",
              },
              architecture: "arm64",
              provider: "primary",
              attachment: "",
              binding: "Masquerade",
              status: "Launcher matched",
              detail: "",
              policies: ["web"],
              enforcement: "Policy applied",
              observation: "current",
              verification: {
                at,
                expires: at + 900,
                source: "paired fixture",
                outcome: "Failed",
                allowed: 6,
                denied: 4,
                replies: 6,
                unexpected: 1,
              },
            },
          ],
        },
      });
    });
    await page.goto(base + "/#/security-groups?view=history");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await page.getByRole("table").getByText("alice", { exact: true }).waitFor();
    await page.getByPlaceholder("Search groups, people or changes").fill("443");
    assert.equal(
      await page.getByRole("table").getByText("bob", { exact: true }).count(),
      0,
    );
    await button("web").click();
    await page.getByText("Added Ingress TCP 443", { exact: true }).waitFor();
    await button("Close drawer").click();
    await button("Interfaces").click();
    await page.getByText("Failed", { exact: true }).last().waitFor();
    await button("pi-vm").click();
    await page.getByText("paired fixture", { exact: true }).waitFor();
    assert.equal(await button("Record passed check").count(), 0);
    await button("Close drawer").click();
    const before = reads;
    await page.clock.fastForward(901000);
    await page
      .getByRole("table")
      .getByText("Policy applied", { exact: true })
      .waitFor();
    assert.ok(reads > before);
  });

  test("scheduled verification shows idle and failed jobs without claiming interface coverage", async (t) => {
    const { page } = await fixture(t);
    await page.clock.install();
    const schedule = {
      name: "desk-verification",
      matched: 0,
      namespace: "management",
      interval: 5,
      suspended: false,
      mode: "inputs",
      at: 1700000000,
      accepted: 0,
      rejected: 0,
      failed: 0,
      status: "Waiting for measurements",
    };
    await page.route("**/api/v1/security-groups", (route) =>
      route.fulfill({
        json: {
          namespace: "management",
          version: "1",
          groups: [],
          interfaces: [],
          resources: [],
          warnings: [],
          blockers: [],
          schedule,
        },
      }),
    );
    await page.goto(base + "/#/security-groups?view=interfaces");
    const panel = page.getByRole("region", { name: "Scheduled verification" });
    await panel.getByText(/job ran without samples/).waitFor();
    assert.equal(
      await panel.getByRole("link").getAttribute("href"),
      "#/workloads?namespace=management&q=desk-verification",
    );
    await page.setViewportSize({ width: 390, height: 844 });
    Object.assign(schedule, {
      status: "Needs attention",
      accepted: 2,
      failed: 1,
      rejected: 3,
    });
    await page.clock.fastForward(31000);
    await panel.getByText(/0 of 2 results/).waitFor();
    await panel.getByText("2 processed · 1 failed · 3 rejected").waitFor();
    assert.ok(
      await panel.evaluate(
        (el) => el.getBoundingClientRect().right <= innerWidth,
      ),
    );
    await panel.getByRole("link").click();
    await page.waitForURL(/workloads\?namespace=management&q=desk-verification/);
  });
}
