import { test } from "node:test";
import assert from "node:assert/strict";
import { access, adminReport, administration } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";

export default function register() {
  test("RC26 Flux guests show ownership, the waiting disk and a reviewed Git change without a direct deletion", async (t) => {
    const { page, vms, disks } = await fixture(t);
    await access(page, "administrator");
    const v = vms[0];
    v.status = "Provisioning";
    v.fluxOwner = "flux-system/apps";
    v.node = "";
    disks[0].phase = "UploadReady";
    disks[0].fluxOwner = v.fluxOwner;
    const writes = [];
    await page.route("**/api/v1/git/connection", (r) =>
      r.fulfill({
        json: {
          enabled: true,
          configured: true,
          repository: "org/lab",
          branch: "main",
        },
      }),
    );
    await page.route("**/vms/pi-vm/git-change", (r) => {
      const b = r.request().postDataJSON();
      writes.push(b);
      return r.fulfill({
        json: {
          repository: "org/lab",
          branch: "main",
          base: "a".repeat(40),
          root: "clusters/lab",
          path: "clusters/lab/apps/lab/virtualmachine.yaml",
          before: "runStrategy: Always",
          after: "runStrategy: Halted",
          disks: [],
          review: "bound",
          commit: b.review ? "b".repeat(40) : "",
        },
      });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/pi-vm").check();
    await page
      .getByRole("img", { name: /Managed by Flux.*flux-system\/apps/ })
      .first()
      .waitFor();
    await page
      .getByText(/root.*waiting for an image upload/i)
      .first()
      .waitFor();
    await page.getByRole("button", { name: "Review VM deletion" }).click();
    const d = page.getByRole("dialog");
    await d.getByRole("button", { name: "Review stop in Git" }).click();
    await d.getByRole("button", { name: "Review Git change" }).click();
    const commit = d.getByRole("button", { name: "Commit to main" });
    assert.ok(await commit.isDisabled());
    await d.getByLabel("Confirm VM name").fill("pi-vm");
    await commit.click();
    await d.getByText(/Waiting for Flux/i).waitFor();
    assert.deepEqual(
      writes.map((x) => [x.action, x.review]),
      [
        ["stop", undefined],
        ["stop", "bound"],
      ],
    );
  });
  test("RC26 standalone provisioning stop binds the pending instance and needs a separate deletion review", async (t) => {
    const { page, vms } = await fixture(t);
    await access(page, "administrator");
    const v = vms[0];
    v.status = "Provisioning";
    v.node = "";
    await administration(page, {
      ...adminReport,
      instanceUID: v.instanceUID,
      instanceVersion: "22",
      resourceVersion: "11",
      deleteReason: "Stop this VM.",
    });
    let headers;
    await page.route("**/vms/pi-vm/stop", (r) => {
      headers = r.request().headers();
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/pi-vm").check();
    await page.getByRole("button", { name: "Stop", exact: true }).click();
    const sent = page.waitForResponse((r) => r.url().endsWith("/stop"));
    await page.getByRole("button", { name: "Stop 1 VM" }).click();
    await sent;
    assert.equal(headers?.["x-clusterdesk-instance-uid"], v.instanceUID);
    assert.equal(headers?.["x-clusterdesk-instance-version"], "22");
    assert.equal(headers?.["x-clusterdesk-vm-version"], "11");
  });

  test("RC26 Git settings seal a write-only token after repository confirmation", async (t) => {
    const { page } = await deskBrowser(t);
    const token = "github_pat_disposable_fixture";
    const writes = [];
    await page.route("**/api/v1/git/connection", (r) => {
      if (r.request().method() === "POST")
        writes.push(r.request().postDataJSON());
      return r.fulfill({
        json: {
          enabled: true,
          configured: writes.length > 0,
          repository: "org/lab",
          branch: "main",
          namespace: "desk",
          path: "apps/desk/cluster-desk-github-sealed.yaml",
          commit: writes.length ? "b".repeat(40) : "",
        },
      });
    });
    await page.goto(base + "/#/settings?section=git");
    const input = page.getByLabel("GitHub personal access token");
    assert.equal(await input.getAttribute("type"), "password");
    const save = page.getByRole("button", { name: "Save as SealedSecret" });
    await input.fill(token);
    assert.ok(await save.isDisabled());
    await page.getByLabel("Type org/lab to confirm").fill("org/lab");
    await save.click();
    await page.getByText("Rotate token").waitFor();
    assert.deepEqual(writes, [{ token, confirmRepository: "org/lab" }]);
    assert.equal(await input.inputValue(), "");
    assert.equal(
      await page.evaluate(
        (t) =>
          JSON.stringify([
            localStorage,
            sessionStorage,
            document.body.innerText,
            location.href,
          ]).includes(t),
        token,
      ),
      false,
    );
  });
}
