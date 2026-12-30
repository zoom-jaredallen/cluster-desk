import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("SSH library generates an encrypted OpenSSH file locally and assigns only public material", async (t) => {
    const { page } = await fixture(t);
    const { execFileSync } = await import("node:child_process");
    const { chmod } = await import("node:fs/promises");
    const items = [],
      writes = [];
    await page.route("**/api/v1/**/ssh-keys", async (route) => {
      const input = route.request().postDataJSON();
      writes.push(input);
      const item = {
        ...input,
        namespace: "lab",
        fingerprint: "SHA256:browser-test",
        algorithm: "ssh-ed25519",
        added: new Date().toISOString(),
        assignments: [],
        firstBoot: [],
      };
      items.push(item);
      await route.fulfill({ status: 201, json: item });
    });
    await page.route("**/api/v1/ssh-keys?*", (route) =>
      route.fulfill({ json: { items, warnings: [] } }),
    );
    await page.route("**/ssh-access", (route) => {
      assert.equal(
        route.request().headers()["x-clusterdesk-vm-uid"],
        "vm-running",
      );
      if (route.request().method() === "PATCH") {
        writes.push(route.request().postDataJSON());
        return route.fulfill({ status: 204 });
      }
      return route.fulfill({
        json: {
          version: "3",
          revision: "",
          account: "",
          fingerprints: [],
          firstBoot: "",
          delivery: "Restart required",
          blocked: "",
          agent: "Connected",
        },
      });
    });
    await page.goto(base + "/#/ssh-keys?namespace=lab");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await button("Create key").click();
    await page.getByLabel("Key name").fill("Test laptop");
    const phrase = "temporary browser test only";
    await page.getByLabel("Passphrase", { exact: true }).fill(phrase);
    await page.getByLabel("Confirm passphrase").fill(phrase);
    await button("Generate locally").click();
    const dl = page.waitForEvent("download");
    await button("Download private key").click({ timeout: 30000 });
    const path = await (await dl).path();
    await chmod(path, 0o600);
    assert.throws(() =>
      execFileSync("ssh-keygen", ["-y", "-P", "wrong", "-f", path], {
        stdio: "pipe",
      }),
    );
    const pub = execFileSync("ssh-keygen", ["-y", "-P", phrase, "-f", path], {
      encoding: "utf8",
    }).trim();
    assert.equal(writes.length, 0);
    assert.ok(await button("Download requested").isDisabled());
    assert.ok(await button("Save public key").isDisabled());
    await page.getByRole("checkbox").check();
    await button("Save public key").click();
    await button("Assign").waitFor();
    assert.deepEqual(writes, [
      { name: "Test laptop", source: "Generated", publicKey: pub },
    ]);
    await button("Export Test laptop").click();
    const exported = page.waitForEvent("download");
    await button("Download .pub").click();
    assert.equal(
      (await readFile(await (await exported).path(), "utf8")).trim(),
      pub,
    );
    await button("Close drawer").click();
    await button("Assign").click();
    await page.getByRole("button", { name: /pi-vm/ }).click();
    await page.getByLabel("Existing Linux account").fill("ubuntu");
    assert.ok(await button("Save assignment").isDisabled());
    await page.getByLabel(/I verified this Linux/).check();
    await button("Save assignment").click();
    await page.getByText(/Configuration saved/).waitFor();
    assert.deepEqual(writes[1], {
      version: "3",
      revision: "",
      account: "ubuntu",
      fingerprints: ["SHA256:browser-test"],
      confirmed: true,
    });
  });
  test("SSH first boot imports a public file inline and rejects private input locally", async (t) => {
    const { vms, page } = await fixture(t);
    vms[0].diskNames = [];
    const items = [];
    const pub =
      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f";
    await page.route("**/api/v1/ssh-keys?*", (route) =>
      route.fulfill({ json: { items, warnings: [] } }),
    );
    await page.route("**/api/v1/namespaces/lab/ssh-keys", (route) => {
      const input = route.request().postDataJSON();
      assert.equal(input.publicKey, pub);
      items.push({
        ...input,
        namespace: "lab",
        fingerprint: "SHA256:sample",
        assignments: [],
        firstBoot: [],
      });
      return route.fulfill({ status: 201, json: items[0] });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByLabel("VM name").fill("configured");

    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Select root", exact: true })
      .click();
    await page.getByText("First boot (optional)").click();
    await page.getByRole("button", { name: "Import key" }).click();
    const d = page.getByRole("dialog", { name: "Import public key" });
    await d.getByLabel("Key name").fill("Laptop");
    await d
      .getByRole("textbox", { name: /paste/ })
      .fill("-----BEGIN PRIVATE KEY-----");
    await d.getByText(/Private files stay/).waitFor();
    assert.equal(items.length, 0);
    await d.locator("input[type=file]").setInputFiles({
      name: "test.pub",
      mimeType: "text/plain",
      buffer: Buffer.from(pub + " local comment\n"),
    });
    await d.getByRole("button", { name: "Import key" }).click();
    await page
      .getByLabel("Saved public key")
      .locator("option:checked")
      .filter({ hasText: "Laptop" })
      .waitFor({ state: "attached" });
    assert.equal(await page.getByLabel("SSH public key").inputValue(), pub);
  });
}
