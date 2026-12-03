import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { resolve, extname } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";
const directory = fileURLToPath(new URL("../dist/", import.meta.url));
let browser, server, base;
before(async () => {
  const defaultMac =
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  browser = await chromium.launch({
    executablePath:
      process.env.CHROME_BIN ||
      (existsSync(defaultMac) ? defaultMac : undefined),
    headless: true,
  });
  server = createServer(async (req, res) => {
    const pathname = new URL(req.url, "http://localhost").pathname;
    const file = resolve(
      directory,
      "." + (pathname === "/" ? "/index.html" : pathname),
    );
    if (!file.startsWith(directory)) {
      res.writeHead(404).end();
      return;
    }
    try {
      const bytes = await readFile(file);
      res.setHeader(
        "Content-Type",
        { ".js": "text/javascript", ".css": "text/css", ".html": "text/html" }[
          extname(file)
        ] || "application/octet-stream",
      );
      res.end(bytes);
    } catch {
      res.writeHead(404).end();
    }
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  base = "http://127.0.0.1:" + server.address().port;
});
after(async () => {
  await browser?.close();
  if (server) await new Promise((resolve) => server.close(resolve));
});
async function fixture(
  t,
  {
    writable = true,
    denied = false,
    loggedIn = true,
    diskUID = "disk-root",
    vmUID = "vm-stopped",
  } = {},
) {
  const page = await browser.newPage();
  t.after(() => page.close());
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  t.after(() => assert.deepEqual(errors, []));
  const calls = [];
  const vms = [
    {
      namespace: "lab",
      name: "pi-vm",
      uid: "vm-running",
      guestArch: "arm64",
      hostArch: "arm64",
      node: "pi5",
      status: "Running",
      diskNames: ["root"],
    },
    {
      namespace: "lab",
      name: "debian-test",
      uid: vmUID,
      guestArch: "amd64",
      hostArch: "",
      node: "",
      status: "Stopped",
      diskNames: [],
    },
  ];
  const disks = [
    {
      namespace: "lab",
      name: "root",
      uid: diskUID,
      phase: "Succeeded",
      capacity: "24Gi",
      storageClass: "longhorn",
      format: "QCOW2",
    },
  ];
  const nodes = [
    {
      name: "pi5",
      arch: "arm64",
      cpuCores: 4,
      memoryGiB: 4,
      cpuUsedCores: null,
      memoryUsedGiB: null,
    },
  ];
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request(),
      path = new URL(request.url()).pathname,
      send = (status, json) => route.fulfill({ status, json });
    const jsonBody = request
      .headers()
      ["content-type"]?.startsWith("application/json")
      ? request.postDataJSON()
      : null;
    calls.push({
      path,
      method: request.method(),
      body: jsonBody,
      csrf: request.headers()["x-clusterdesk-request"],
      bytes: request.postDataBuffer(),
    });
    if (path.endsWith("/session"))
      return send(200, {
        mode: "cluster",
        authenticated: loggedIn,
        writable,
        uploadConfigured: true,
        loginURL: "/auth/login",
      });
    if (path.endsWith("/capabilities"))
      return send(200, {
        modules: ["certificates", "workloads", "gitops", "custom-widget"],
      });
    if (path.endsWith("/events")) return route.fulfill({ status: 204 });
    if (path.endsWith("/inventory"))
      return send(
        denied ? 403 : 200,
        denied
          ? { message: "Namespace access denied" }
          : {
              vms,
              disks,
              nodes,
              boundStorage: [
                { class: "longhorn", claims: 1, requestedGiB: 24 },
              ],
              warnings: ["Node metrics unavailable"],
            },
      );
    if (path.endsWith("/uploads") && request.method() === "POST") {
      disks.push({
        namespace: "lab",
        name: jsonBody.name,
        uid: "disk-uploaded",
        format: jsonBody.format,
        phase: "UploadReady",
        capacity: "24Gi",
        storageClass: "longhorn",
      });
      return send(201, { namespace: "lab", name: jsonBody.name });
    }
    if (path.endsWith("/content")) {
      disks.at(-1).phase = "Succeeded";
      return send(202, { status: "Accepted" });
    }
    if (path.includes("/uploads/"))
      return send(200, {
        phase: disks.at(-1).phase,
        format: disks.at(-1).format,
        uid: disks.at(-1).uid,
      });
    if (path.endsWith("/attachments")) {
      const disk = disks.find((d) => d.name === jsonBody.disk);
      if (
        !vms[1].uid ||
        !disk?.uid ||
        jsonBody.expectedVmUID !== vms[1].uid ||
        jsonBody.expectedDiskUID !== disk.uid
      )
        return send(409, {
          message:
            "The selected resource was replaced. Refresh and select it again.",
        });
      vms[1].diskNames.push(jsonBody.disk);
      return route.fulfill({ status: 204 });
    }
    if (path.endsWith("/vms")) return send(201, {});
    if (path.endsWith("/stop")) {
      assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-running");
      return send(202, {});
    }
    if (path.endsWith("/catalog/flux/plan"))
      return send(200, {
        state: "ready",
        owner: "Existing Flux installation",
        revision: "main@sha1:abc",
        summary:
          "Inspect the existing bootstrap repository before making changes.",
        digest: "sha256:fixture",
        checks: [],
        effects: [],
        recovery: [],
      });
    if (path.endsWith("/catalog"))
      return send(200, {
        entries: [
          {
            id: "flux",
            name: "Flux",
            moduleId: "gitops",
            version: "v1",
            sourceUrl: "https://fluxcd.io",
            state: "detected",
            checks: [{ resource: "GitRepository", state: "served" }],
          },
        ],
      });
    if (path.includes("/modules/"))
      return send(200, {
        items: [
          {
            namespace: "lab",
            name: "example",
            kind: "Widget",
            status: "Ready",
            detail: "sample projection",
          },
        ],
        warnings: [],
      });
    throw Error("Unexpected fixture route " + path);
  });
  return { page, calls, vms, disks };
}
for (const status of ["Starting", "CrashLoopBackOff"]) {
  test(`operator can cancel or confirm stopping a VM in ${status}`, async (t) => {
    const { page, calls, vms } = await fixture(t);
    vms[0].status = status;
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    const panel = page.getByRole("dialog");
    assert.equal(await panel.getByRole("link", { name: /console/i }).count(), 0);
    const stop = panel.getByRole("button", { name: "Stop VM" });
    const requests = () => calls.filter((c) => c.path.endsWith("/stop"));
    page.once("dialog", (d) => d.dismiss());
    await stop.click();
    assert.equal(requests().length, 0);
    page.once("dialog", (d) => d.accept());
    await stop.click();
    await page.getByText(/Stop requested for pi-vm/).waitFor();
    assert.equal(requests().length, 1);
    assert.equal(requests()[0].path, "/api/v1/namespaces/lab/vms/pi-vm/stop");
    assert.equal(requests()[0].method, "POST");
  });
}

test("scope and placement use live fields and expose missing telemetry", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base);
  await page.getByRole("button", { name: "pi5" }).waitFor();
  assert.equal(await page.getByText("Unavailable", { exact: true }).count(), 2);
  await page.getByRole("link", { name: "Virtual machines" }).click();
  await page.getByLabel("Host architecture filter").selectOption("arm64");
  assert.equal(await page.locator("tbody tr").count(), 1);
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  const panel = page.getByRole("dialog");
  await panel.getByRole("button", { name: "root" }).click();
  assert.match(await panel.innerText(), /24Gi/);
  await panel.getByRole("button", { name: "pi-vm" }).click();
  assert.match(
    await panel
      .getByRole("link", { name: "Graphical console" })
      .getAttribute("href"),
    /mode=vnc/,
  );
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "All namespaces" }).click();
  await page.getByRole("textbox", { name: "Namespace" }).fill("lab");
  await page.getByRole("button", { name: "Apply scope" }).click();
  assert.match(page.url(), /namespace=lab/);
  await page.goto(base + "/#/module/custom-widget");
  await page.getByRole("button", { name: "example" }).waitFor();
  await page.getByRole("link", { name: "Marketplace" }).click();
  await page.getByRole("button", { name: "View package" }).click();
  await page.getByRole("button", { name: "Review lifecycle" }).click();
  await page.getByText("main@sha1:abc").waitFor();
  assert.equal(await page.getByText("Download GitOps manifest").count(), 0);
  await page.getByRole("button", { name: "Open resource module" }).click();
  assert.match(page.url(), /gitops/);
});
test("login and permission failures preserve server decisions", async (t) => {
  const loggedOut = await fixture(t, { loggedIn: false });
  await loggedOut.page.goto(base);
  await loggedOut.page.getByRole("link", { name: "Sign in" }).waitFor();
  assert.ok(!loggedOut.calls.some((c) => c.path.endsWith("/inventory")));
  const blocked = await fixture(t, { denied: true, writable: false });
  await blocked.page.goto(base + "/#/disks");
  await blocked.page
    .getByText("403 Forbidden · Namespace access denied")
    .waitFor();
  assert.equal(
    await blocked.page
      .getByRole("button", { name: "Upload image" })
      .isDisabled(),
    true,
  );
});
for (const format of ["QCOW2", "ISO"]) {
  test(
    format +
      " streams original bytes, waits for CDI and attaches to stopped VM",
    async (t) => {
      const { page, calls } = await fixture(t);
      await page.goto(base + "/#/disks?namespace=lab");
      await page
        .getByRole("button", { name: "Upload image", exact: true })
        .click();
      const bytes = Buffer.alloc(72);
      if (format === "QCOW2") {
        bytes.writeUInt32BE(0x514649fb);
        bytes.writeUInt32BE(3, 4);
        bytes.writeBigUInt64BE(2n ** 30n, 24);
      }
      await page.locator("input[type=file]").setInputFiles({
        name: "live." + format.toLowerCase(),
        mimeType: "application/octet-stream",
        buffer: bytes,
      });
      await page.getByRole("button", { name: "Start upload" }).click();
      await page.getByRole("button", { name: "View ready disk" }).click();
      await page.getByRole("button", { name: "Attach to VM" }).click();
      await page
        .getByLabel("Stopped VM")
        .selectOption({ label: "debian-test" });
      await page.getByRole("button", { name: "Attach to VM" }).click();
      await page.getByRole("heading", { name: "debian-test" }).waitFor();
      assert.deepEqual(
        calls.find((c) => c.path.endsWith("/content")).bytes,
        bytes,
      );
      assert.deepEqual(
        calls.find((c) => c.path.endsWith("/attachments")).body,
        {
          disk: "live",
          format,
          expectedVmUID: "vm-stopped",
          expectedDiskUID: "disk-uploaded",
        },
      );
      assert.ok(
        calls.filter((c) => c.method === "POST").every((c) => c.csrf === "1"),
      );
      await page.keyboard.press("Escape");
      await page.getByRole("link", { name: "Virtual machines" }).click();
      await page.getByRole("button", { name: "Create VM" }).click();
      await page.getByLabel("VM name").fill("new-guest");
      await page.getByLabel("Boot volume").selectOption("disk-uploaded");
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Create VM" })
        .click();
      await page
        .getByRole("status")
        .getByText("new-guest created in lab.")
        .waitFor();
      assert.deepEqual(
        calls.find((c) => c.path.endsWith("/vms") && c.method === "POST").body,
        {
          name: "new-guest",
          disk: "live",
          expectedDiskUID: "disk-uploaded",
          architecture: "arm64",
          cpu: 2,
          memoryGiB: 2,
        },
      );
    },
  );
}
test("mobile navigation reaches host list without document overflow", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base);
  await page.getByRole("button", { name: "Open navigation" }).click();
  await page.getByRole("link", { name: "Host nodes" }).click();
  await page.getByRole("button", { name: "pi5" }).waitFor();
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
});

test("attachment requires stable disk and VM identities", async (t) => {
  const noDisk = await fixture(t, { diskUID: "" });
  await noDisk.page.goto(base + "/#/disks?namespace=lab");
  await noDisk.page.getByRole("button", { name: "root", exact: true }).click();
  assert.equal(
    await noDisk.page
      .getByRole("button", { name: "Attach to VM" })
      .isDisabled(),
    true,
  );
  const noVM = await fixture(t, { vmUID: "" });
  await noVM.page.goto(base + "/#/disks?namespace=lab");
  await noVM.page.getByRole("button", { name: "root", exact: true }).click();
  await noVM.page.getByRole("button", { name: "Attach to VM" }).click();
  assert.equal(
    await noVM.page
      .getByLabel("Stopped VM")
      .locator("option:not([disabled])")
      .count(),
    1,
  );
  assert.equal(
    await noVM.page.getByRole("button", { name: "Attach to VM" }).isDisabled(),
    true,
  );
});
for (const replaced of ["VM", "disk"])
  test("a replaced " + replaced + " prevents stale attachment", async (t) => {
    const { page, calls, vms, disks } = await fixture(t);
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    await page.getByRole("button", { name: "Attach to VM" }).click();
    await page.getByLabel("Stopped VM").selectOption({ label: "debian-test" });
    (replaced === "VM" ? vms[1] : disks[0]).uid = "replacement";
    await page.getByRole("button", { name: "Attach to VM" }).click();
    await page
      .getByRole("alert")
      .getByText(/selected resource was replaced/)
      .waitFor();
    assert.deepEqual(calls.at(-1).body, {
      disk: "root",
      format: "QCOW2",
      expectedVmUID: "vm-stopped",
      expectedDiskUID: "disk-root",
    });
    assert.deepEqual(vms[1].diskNames, []);
  });

test("large inventory is paginated and preserves selection and shareable filters", async (t) => {
  const { page, vms } = await fixture(t);
  for (let i = 0; i < 1000; i++) {
    vms.push({
      ...vms[0],
      name: "worker-" + String(i).padStart(4, "0"),
      uid: "uuid-" + i,
    });
  }
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByText("Page 1 of 21").waitFor();
  assert.equal(await page.locator("tbody tr").count(), 50);
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.getByText("Page 2 of 21").waitFor();
  const search = page.getByRole("textbox", { name: "Search resources" });
  await search.fill("worker-0999");
  assert.equal(
    await search.evaluate((el) => document.activeElement === el),
    true,
  );
  assert.match(page.url(), /q=worker-0999/);
  await page.reload();
  await page.getByRole("button", { name: "worker-0999" }).click();
  await page
    .getByRole("dialog")
    .getByRole("heading", { name: "worker-0999" })
    .waitFor();
  await page.keyboard.press("Escape");
  assert.equal(
    await page
      .getByRole("button", { name: "worker-0999" })
      .evaluate((el) => document.activeElement === el),
    true,
  );
});

test("pod logs require an explicit request and respect container-specific denial", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/modules/workloads*", (route) =>
    route.fulfill({
      json: {
        module: "workloads",
        warnings: [],
        items: [
          {
            namespace: "lab",
            kind: "Pod",
            name: "worker",
            status: "Running",
            detail: "",
            fields: { Containers: "main, helper" },
          },
        ],
      },
    }),
  );
  let streams = 0;
  await page.route("**/pods/worker/logs?*", (route) => {
    streams++;
    return new URL(route.request().url()).searchParams.get("container") ===
      "main"
      ? route.fulfill({
          contentType: "text/plain",
          body: "<b>literal pod output</b>",
        })
      : route.fulfill({
          status: 403,
          json: { message: "Access denied to pods/log" },
        });
  });
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByRole("button", { name: "worker" }).click();
  assert.equal(streams, 0);
  await page.getByRole("button", { name: "View logs" }).click();
  await page.getByText("<b>literal pod output</b>", { exact: true }).waitFor();
  await page
    .getByRole("combobox", { name: "Container", exact: true })
    .selectOption("helper");
  await page.getByRole("button", { name: "View logs" }).click();
  await page.getByText("Access denied to pods/log", { exact: true }).waitFor();
  assert.equal(await page.locator(".pod-logs pre").count(), 0);
  assert.equal(streams, 2);
});

test("unfinished upload cleanup requires confirmation and the displayed UID", async (t) => {
  const { page, disks } = await fixture(t);
  disks[0].phase = "Failed";
  let deleted = 0;
  await page.route("**/uploads/root", (route) => {
    if (route.request().method() === "DELETE") {
      assert.equal(
        route.request().headers()["x-clusterdesk-disk-uid"],
        "disk-root",
      );
      deleted++;
      disks.length = 0;
      return route.fulfill({ status: 202 });
    }
    return route.fulfill({
      json: {
        uid: "disk-root",
        phase: "Failed",
        canDiscard: true,
        guidance: "Check scratch capacity.",
      },
    });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root" }).click();
  await page.getByText("Check scratch capacity.").waitFor();
  const remove = page.getByRole("button", { name: /Delete unfinished upload/ });
  page.once("dialog", (d) => d.dismiss());
  await remove.click();
  assert.equal(deleted, 0);
  page.once("dialog", (d) => d.accept());
  await remove.click();
  await page.getByText("Upload deletion requested.").waitFor();
  assert.equal(deleted, 1);
});

test("session expiry clears the selected module and its detail drawer", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByRole("button", { name: "example" }).click();
  await page.getByRole("dialog").waitFor();
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      json: { authenticated: false, mode: "cluster", loginURL: "/auth/login" },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await page.getByRole("dialog").waitFor({ state: "detached" });
  assert.equal(await page.getByRole("button", { name: "example" }).count(), 0);
});

test("named placement reviews exact tolerations before binding or creating a VM", async (t) => {
  const { page, calls, disks } = await fixture(t);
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
    phase: "WaitForFirstConsumer",
  });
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
  await page.getByText("Choose a node for local storage").click();
  const target = page.getByLabel(/Target node/);
  const review = page.getByRole("button", { name: "Review node" });
  const accept = page.getByRole("checkbox", { name: /Use this node/ });
  const bind = page.getByRole("button", { name: "Bind filesystem claim" });
  await target.fill("denied");
  await review.click();
  await page.getByText("Node access denied").waitFor();
  assert.ok(await bind.isDisabled());
  await target.fill(placement.node);
  await review.click();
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
  await page.getByLabel("Boot volume").selectOption("disk-root");
  await target.fill(placement.node);
  await review.click();
  await page
    .getByText(/Choose a node matching the guest architecture/)
    .waitFor();
  const create = page
    .getByRole("dialog")
    .getByRole("button", { name: "Create VM" });
  assert.ok(await create.isDisabled());
  await page.getByLabel("Guest architecture").selectOption("amd64");
  await target.fill(placement.node);
  await review.click();
  await accept.check();
  await target.fill("another");
  assert.ok(await create.isDisabled());
  await target.fill(placement.node);
  await review.click();
  await accept.check();
  await create.click();
  await page.getByText("placed created in lab.").waitFor();
  assert.deepEqual(
    calls.find((c) => c.path.endsWith("/vms") && c.method === "POST").body
      .placement,
    placement,
  );
});
