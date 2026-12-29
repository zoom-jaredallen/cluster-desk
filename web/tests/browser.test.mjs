import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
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
      "." + (pathname === "/" || pathname === "/welcome" ? "/index.html" : pathname),
    );
    if (!file.startsWith(directory)) {
      res.writeHead(404).end();
      return;
    }
    try {
      const bytes = await readFile(file);
      if (pathname === "/ssh-worker.js")
        res.setHeader(
          "Content-Security-Policy",
          "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'",
        );
      res.setHeader(
        "Content-Type",
        { ".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".svg": "image/svg+xml" }[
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
    deviceScaleFactor = 1,
    touch = false,
  } = {},
) {
  const page = await browser.newPage(
    touch
      ? {
          hasTouch: true,
          viewport: { width: 320, height: 720 },
          reducedMotion: "reduce",
        }
      : { deviceScaleFactor },
  );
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
      instanceUID: "running-boot",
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
    if (path === "/api/v1/desk/workspaces") return send(200,{items:["kubevirt","cdi","cert-manager","longhorn"].map(id=>({id,state:"bundled",revision:"initial"}))});
    if (path.includes("/permissions/"))
      return send(200, { allowed: true, state: "allowed", reason: "" });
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
    if (
      request.method() === "GET" &&
      vms.some(
        (vm) =>
          path === `/api/v1/namespaces/${vm.namespace}/vms/${vm.name}/networks`,
      )
    )
      return send(200, {
        resourceVersion: "1",
        interfaces: [],
        attachments: [],
      });
    if (path.endsWith("/boot-placement"))
      return send(200, {
        uid: disks.find((d) => d.name === path.split("/").at(-2))?.uid,
        state: "unknown",
        nodes: [],
      });
    if (path.endsWith("/firmware-storage"))
      return send(200, {
        state: "registered",
        message: "State storage registered",
      });
    if (path.endsWith("/instance-types"))
      return send(200, { items: [], warnings: [] });
    if (path.endsWith("/storage-classes")) return send(200, { items: [] });
    if (path.endsWith("/diagnostics"))
      return send(200, {
        addresses: [],
        conditions: [],
        events: [],
        launchers: [],
        warnings: [],
      });
    if (path === "/api/v1/ssh-keys")
      return send(200, { items: [], warnings: [] });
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
      return send(201, {
        namespace: "lab",
        name: jsonBody.name,
        uid: "disk-uploaded",
      });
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
    if (path === "/api/v1/extensions")
      return send(200, {
        revision: "empty",
        signer: "",
        canReview: false,
        items: [],
      });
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
    if (
      path.endsWith("/managed-namespaces") &&
      new URL(route.request().url()).searchParams.get("view") === "scope"
    )
      return send(200, { items: [{ name: "lab" }] });
    // Opening a writable detail now reads its controls immediately. Tests
    // that exercise an allowed operation provide their own reviewed object.
    if (
      request.method() === "GET" &&
      /^\/api\/v1\/namespaces\/lab\/(disks\/[^/]+\/management|vms\/[^/]+\/administration)$/.test(
        path,
      )
    )
      return send(403, { message: "Review unavailable in this fixture" });
    if (request.method() === "GET" && /\/operations\/(timeline|config-consumers|route-diagnosis)$/.test(path))
      return send(403, { message: "Evidence unavailable in this fixture" });
    throw Error("Unexpected fixture route " + path + " on " + new URL(page.url()).hash);
  });
  return { page, calls, vms, disks, nodes };
}
async function vmTab(page, name) {
  await page
    .getByRole("navigation", { name: "VM sections" })
    .getByRole("link", { name, exact: true })
    .click();
}
async function inventoryBack(page) {
  await page
    .locator(".vm-detail")
    .getByRole("link", { name: /Virtual machines/ })
    .click();
}
async function nextVM(page) {
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Review VM", exact: true })
    .click();
}

for (const status of ["Starting", "CrashLoopBackOff"]) {
  test(`operator can cancel or confirm stopping a VM in ${status}`, async (t) => {
    const { page, calls, vms } = await fixture(t);
    vms[0].status = status;
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    await vmTab(page, "Settings");
    const panel = page.locator(".vm-detail");
    assert.equal(
      await panel.getByRole("button", { name: "Open serial" }).count(),
      0,
    );
    const stop = panel.getByRole("button", { name: "Stop", exact: true });
    const requests = () => calls.filter((c) => c.path.endsWith("/stop"));
    await stop.click();
    await page.getByRole("button", { name: "Cancel" }).click();
    assert.equal(requests().length, 0);
    await stop.click();
    const reads = [];
    page.on("request", r => {
      if (r.method() === "GET" && /\/(session|capabilities|inventory)$/.test(new URL(r.url()).pathname))
        reads.push(new URL(r.url()).pathname);
    });
    const refreshed = page.waitForResponse(r => new URL(r.url()).pathname === "/api/v1/inventory");
    await page.getByRole("button", { name: "Stop 1 VM" }).click();
    await refreshed;
    assert.deepEqual(reads, ["/api/v1/inventory"]);
    await page.getByText("Accepted", { exact: true }).waitFor();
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
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await page.getByLabel("Host architecture filter").selectOption("arm64");
  assert.equal(await page.locator("tbody tr").count(), 1);
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  const panel = page.getByRole("article", { name: "root", exact: true });
  await vmTab(page, "Hardware");
  await page
    .locator(".vm-detail")
    .getByRole("button", { name: "root" })
    .click();
  assert.match(await panel.innerText(), /24 GiB/);
  await panel.getByRole("link", { name: "pi-vm" }).click();
  await vmTab(page, "Console");
  await page
    .locator(".vm-detail")
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  assert.match(
    await page
      .locator(".vm-detail")
      .getByRole("link", { name: "Graphical console" })
      .getAttribute("href"),
    /mode=vnc&uid=vm-running&instanceUID=running-boot/,
  );
  await page
    .locator(".vm-detail")
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "All namespaces" }).click();
  await page.getByRole("searchbox", { name: "Search namespaces" }).fill("lab");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "lab", exact: true })
    .click();
  assert.match(page.url(), /namespace=lab/);
  await page.goto(base + "/#/module/custom-widget");
  await page.getByRole("button", { name: "example" }).waitFor();
  await page.getByRole("link", { name: "Marketplace" }).click();
  await page.getByRole("button", { name: "View package" }).click();
  await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
  await page.getByText("main@sha1:abc").waitFor();
  assert.equal(await page.getByText("Download GitOps manifest").count(), 0);
  await page.getByRole("button", { name: "Open resource module" }).click();
  assert.match(page.url(), /gitops/);
});

const extensionPermission = {
  group: "velero.io",
  version: "v1",
  resource: "backups",
  kind: "Backup",
  verb: "list",
  columns: { Phase: ".status.phase" },
};
const extensionCurrent = {
  name: "backups",
  version: "1.0.0",
  apiVersion: "clusterdesk.local/v2",
  digest: "4".repeat(64),
  verified: true,
  enabled: true,
  permissions: [extensionPermission],
};
const extensionCandidate = {
  ...extensionCurrent,
  version: "1.1.0",
  digest: "7".repeat(64),
  permissions: [
    {
      ...extensionPermission,
      columns: { Phase: ".status.phase", Errors: ".status.errors" },
    },
  ],
};
const extensionSigner = "8".repeat(64);
const extensionRevision = "a".repeat(64);
const extensionTarget = "b".repeat(64);
const extensionManifest =
  '{ "name": "backups", "description": "Sauvegardes — lab" }\r\n';
const extensionSignature = Buffer.alloc(64, 42).toString("base64") + "\r\n";
const extensionConfigMap =
  '{ "kind": "ConfigMap", "immutable": true, "metadata": {"name":"clusterdesk-viewers-fixture"} }\n';
const extensionValues = '{"modulesConfigMap":"clusterdesk-viewers-fixture"}\n';
const extensionInventory = {
  revision: extensionRevision,
  signer: extensionSigner,
  canReview: true,
  items: [extensionCurrent],
};
const extensionPlan = {
  action: "upgrade",
  revision: extensionTarget,
  signer: extensionSigner,
  current: extensionCurrent,
  candidate: extensionCandidate,
  added: extensionCandidate.permissions,
  removed: extensionCurrent.permissions,
  retained: ["snapshots"],
  configMap: extensionConfigMap,
  values: extensionValues,
  warnings: ["Review startup compatibility"],
};

async function openViewers(page) {
  await page.goto(base + "/#/marketplace");
  await page.getByRole("button", { name: "Resource viewers" }).press("Enter");
}

async function chooseSignedFiles(
  page,
  manifest = extensionManifest,
  signature = extensionSignature,
) {
  await page.getByLabel("Signed manifest").setInputFiles({
    name: "backups.json",
    mimeType: "application/json",
    buffer: Buffer.from(manifest),
  });
  await page.getByLabel("Detached signature").setInputFiles({
    name: "backups.json.sig",
    mimeType: "text/plain",
    buffer: Buffer.from(signature),
  });
}

async function downloadContents(page, name) {
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name }).click();
  const download = await pending;
  return readFile(await download.path(), "utf8");
}

test("signed viewer review preserves exact uploaded bytes and exports the GitOps change", async (t) => {
  const { page } = await fixture(t);
  let reads = 0;
  await page.route("**/api/v1/extensions", (route) => {
    reads++;
    return route.fulfill({
      json: {
        ...extensionInventory,
        items: [
          extensionCurrent,
          { ...extensionCurrent, name: "snapshots", enabled: false },
        ],
      },
    });
  });
  await page.route("**/api/v1/extensions/review", (route) => {
    assert.equal(route.request().method(), "POST");
    assert.equal(route.request().headers()["x-clusterdesk-request"], "1");
    assert.deepEqual(route.request().postDataJSON(), {
      action: "review",
      revision: extensionRevision,
      manifest: extensionManifest,
      signature: extensionSignature,
    });
    return route.fulfill({ json: extensionPlan });
  });
  await page.goto(base);
  await page.getByRole("button", { name: "pi5" }).waitFor();
  assert.equal(reads, 0);
  await page.getByRole("link", { name: "Marketplace" }).click();
  await page.getByRole("button", { name: "View package" }).waitFor();
  // Discover and Installed share one inventory read.
  assert.equal(reads, 1);
  await page.getByRole("button", { name: "Resource viewers" }).press("Enter");
  await page.getByRole("button", { name: "backups", exact: true }).waitFor();
  assert.equal(reads, 1);
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "viewer-directory.png",
      ),
    });
  await page
    .getByRole("button", { name: "backups", exact: true })
    .press("Enter");
  const dialog = page.getByRole("dialog");
  assert.match(await dialog.innerText(), /1\.0\.0[\s\S]*velero\.io/);
  assert.match(await dialog.innerText(), /Namespaced[\s\S]*\.status\.phase/);
  await page.keyboard.press("Escape");
  assert.equal(
    await page.evaluate(() => document.activeElement.textContent),
    "backups",
  );
  await page
    .getByRole("button", { name: "Review signed viewer" })
    .press("Enter");
  assert.equal(
    await page.getByRole("button", { name: "Download values" }).count(),
    0,
  );
  await chooseSignedFiles(page);
  await dialog.getByRole("button", { name: "Review change" }).press("Enter");
  await dialog.getByRole("heading", { name: "Upgrade review" }).waitFor();
  assert.equal(
    await page.evaluate(() => document.activeElement.textContent),
    "Upgrade review",
  );
  const report = await dialog.innerText();
  assert.match(
    report,
    /Current viewer[\s\S]*1\.0\.0[\s\S]*Proposed viewer[\s\S]*1\.1\.0/,
  );
  assert.match(
    report,
    /Added permissions[\s\S]*\.status\.errors[\s\S]*Removed permissions[\s\S]*\.status\.phase/,
  );
  assert.match(report, /snapshots/);
  assert.match(report, /Review startup compatibility/);
  await dialog.getByText("Identity and reads").nth(1).click();
  await dialog.getByText(extensionCandidate.digest).waitFor();
  await dialog.getByText("Identity and reads").nth(1).click();
  assert.match(report, /public\.pem/);
  assert.match(report, /grants no RBAC/i);
  assert.match(report, new RegExp(extensionTarget));
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "viewer-upgrade-desktop.png",
      ),
    });
  assert.equal(
    await downloadContents(page, "Download ConfigMap"),
    extensionConfigMap,
  );
  assert.equal(
    await downloadContents(page, "Download values"),
    extensionValues,
  );
});

test("signed viewer rejects oversized files and preserves the draft through invalid and stale reviews", async (t) => {
  const { page } = await fixture(t);
  let revision = extensionRevision;
  let submissions = 0;
  let unavailable = false;
  await page.route("**/api/v1/extensions", (route) =>
    unavailable
      ? route.fulfill({
          status: 503,
          json: { message: "Temporarily unavailable" },
        })
      : route.fulfill({ json: { ...extensionInventory, revision } }),
  );
  await page.route("**/api/v1/extensions/review", (route) => {
    submissions++;
    assert.equal(route.request().postDataJSON().manifest, extensionManifest);
    if (submissions === 1) {
      assert.equal(route.request().postDataJSON().revision, extensionRevision);
      return route.fulfill({
        status: 400,
        json: { message: "Invalid signature" },
      });
    }
    if (submissions === 2) {
      revision = extensionTarget;
      unavailable = true;
      return route.fulfill({
        status: 409,
        json: { message: "Viewer inventory changed. Refresh and try again." },
      });
    }
    assert.equal(route.request().postDataJSON().revision, extensionTarget);
    return route.fulfill({ json: { ...extensionPlan, action: "rollback" } });
  });
  await openViewers(page);
  await page.getByRole("button", { name: "Review signed viewer" }).click();
  const dialog = page.getByRole("dialog");
  const submit = dialog.getByRole("button", { name: "Review change" });
  await chooseSignedFiles(page, "é".repeat(32 * 1024 + 1));
  await submit.click();
  assert.match(await dialog.getByRole("alert").innerText(), /64 KiB/);
  await chooseSignedFiles(page, extensionManifest, "x".repeat(257));
  await submit.click();
  assert.match(await dialog.getByRole("alert").innerText(), /256 bytes/);
  await chooseSignedFiles(page, Buffer.from([0xc0, 0xaf]));
  await submit.click();
  assert.match(await dialog.getByRole("alert").innerText(), /valid UTF-8/);
  await chooseSignedFiles(page);
  await submit.click();
  assert.match(await dialog.getByRole("alert").innerText(), /invalid/i);
  await submit.click();
  await dialog.getByText(/inventory changed/i).waitFor();
  assert.equal(
    await dialog.getByRole("button", { name: "Download values" }).count(),
    0,
  );
  await page.setViewportSize({ width: 390, height: 844 });
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "viewer-stale-phone.png",
      ),
    });
  assert.ok(await submit.isDisabled());
  const refresh = dialog.getByRole("button", { name: "Refresh viewers" });
  await refresh.click();
  await dialog.getByText(/unable to refresh the loaded viewers/i).waitFor();
  assert.ok(await submit.isDisabled());
  unavailable = false;
  await refresh.click();
  await submit.click();
  await dialog.getByRole("heading", { name: "Rollback review" }).waitFor();
});

test("signed viewer removal of the final viewer exports clearing values at phone width", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({ json: extensionInventory }),
  );
  const emptyValues = '{"modulesConfigMap":""}\n';
  await page.route("**/api/v1/extensions/review", (route) => {
    assert.deepEqual(route.request().postDataJSON(), {
      action: "remove",
      name: "backups",
      revision: extensionRevision,
    });
    return route.fulfill({
      json: {
        ...extensionPlan,
        action: "remove",
        candidate: undefined,
        retained: [],
        added: [],
        configMap: "",
        values: emptyValues,
        warnings: [],
      },
    });
  });
  await openViewers(page);
  await page.getByRole("button", { name: "backups", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Review removal" }).click();
  await dialog.getByRole("button", { name: "Review change" }).click();
  await dialog.getByRole("heading", { name: "Removal review" }).waitFor();
  assert.match(await dialog.innerText(), /underlying Kubernetes resources/i);
  assert.equal(
    await dialog.getByRole("button", { name: "Download ConfigMap" }).count(),
    0,
  );
  assert.equal(await downloadContents(page, "Download values"), emptyValues);
  assert.equal(
    await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  assert.equal(
    await dialog
      .locator(".drawer-body")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "viewer-removal-phone.png",
      ),
    });
});

test("Marketplace discovery filters applications and shows a standalone setup handoff", async (t) => {
  const { page } = await fixture(t);
  const cert = {
    id: "cert-manager",
    moduleId: "certificates",
    name: "cert-manager",
    version: "v1.21.3",
    publisher: "cert-manager maintainers",
    description:
      "Issue and renew TLS certificates through Kubernetes resources.",
    checks: [],
    state: "not-detected",
  };
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({
      json: {
        entries: [
          cert,
          {
            id: "flux",
            name: "Flux",
            version: "v2.10.1",
            moduleId: "gitops",
            publisher: "Flux maintainers",
            description:
              "Reconcile Kubernetes configuration and Helm releases from Git.",
            checks: [],
            state: "detected",
          },
        ],
      },
    }),
  );
  await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
    route.fulfill({
      json: {
        package: "cert-manager",
        version: cert.version,
        owner: "Operator-managed standalone profile",
        state: "standalone-review",
        summary: "Review the standalone setup.",
        checks: [],
        effects: ["Creates cluster-wide roles."],
        recovery: [],
        digest: "sha256:fixture",
      },
    }),
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/marketplace");
  await page.getByText("Preview sample repositories").click();
  await page.getByText("cluster-config", { exact: true }).waitFor();
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 844 });
    assert.equal(
      await page.evaluate(() => document.body.scrollWidth <= innerWidth),
      true,
    );
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          `apps-${width}.png`,
        ),
      });
  }
  const search = page.getByRole("searchbox", { name: "Search apps" });
  await search.fill("certificates");
  assert.equal(
    await page.getByRole("button", { name: /View package/ }).count(),
    1,
  );
  await page
    .getByRole("button", { name: "View package: cert-manager" })
    .press("Enter");
  await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
  await page.getByText("Set up cert-manager with Helm").click();
  await page.getByText(/lifecycle.py ensure/).waitFor();
  assert.equal(
    await page
      .getByRole("button", { name: "Download GitOps manifest" })
      .count(),
    0,
  );
  await page.keyboard.press("Escape");
  assert.equal(await search.inputValue(), "certificates");
});

test("Marketplace confirms cert-manager once, follows progress and opens Certificates only after verification", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  const cert = {
    id: "cert-manager",
    moduleId: "certificates",
    name: "cert-manager",
    version: "v1.21.3",
    publisher: "cert-manager maintainers",
    description: "Issue and renew TLS certificates.",
    checks: [],
    state: "not-detected",
  };
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({ json: { entries: [cert] } }),
  );
  const review = {
    state: "review",
    message: "Create the cert-manager namespace and install the controller.",
    review: "one-use",
    clusterUID: "lab-id",
    expiresAt: new Date(Date.now() + 300000).toISOString(),
  };
  await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
    route.fulfill({
      json: {
        package: cert.id,
        version: cert.version,
        owner: "Operator-managed standalone profile",
        state: "standalone-review",
        summary: "Inspect the release.",
        checks: [],
        effects: ["Creates controller roles and admission webhooks."],
        recovery: [],
        digest: "sha256:fixture",
        standaloneAvailable: false,
        installation: review,
        publicValues: "crds:\n  enabled: true\n  keep: true\n",
      },
    }),
  );
  let writes = 0,
    reads = 0;
  await page.route("**/api/v1/catalog/cert-manager/installation", (route) => {
    const request = route.request();
    if (request.method() === "POST") {
      writes++;
      assert.equal(request.headers()["x-clusterdesk-request"], "1");
      assert.deepEqual(request.postDataJSON(), {
        review: "one-use",
        confirmName: "cert-manager",
        approveClusterScope: true,
      });
      return route.fulfill({
        status: 202,
        json: { state: "running", id: "operation", message: "Preparing Helm" },
      });
    }
    reads++;
    return route.fulfill({
      json: {
        state: reads > 1 ? "ready" : "running",
        id: "operation",
        message: reads > 1 ? "Controller verified" : "Checking the webhook",
      },
    });
  });
  await page.goto(base + "/#/marketplace");
  await page
    .getByRole("button", { name: /View package: cert-manager/ })
    .click();
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
  const apply = dialog.getByRole("button", {
    name: "Install cert-manager",
    exact: true,
  });
  await apply.waitFor({ timeout: 3500 });
  await dialog.getByText("Signed Helm values").click({timeout:2000});
  assert.match(await dialog.locator(".helm-surface pre").textContent(),/keep: true/);
  assert.equal(await dialog.locator(".helm-surface textarea").count(),0);
  assert.equal(await apply.isDisabled(), true);
  await dialog.getByRole("checkbox", { name: /cluster-wide/ }).check();
  assert.equal(await apply.isDisabled(), false);
  assert.equal(await dialog.getByLabel("Type cert-manager to confirm").count(), 0);
  assert.equal(writes, 0);
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "installer-confirm.png",
      ),
    });
  await apply.click();
  await dialog.getByText("Checking the webhook").waitFor();
  assert.equal(
    await dialog.getByRole("button", { name: "Open Certificates" }).count(),
    0,
  );
  await dialog.getByRole("button", { name: "Open Certificates" }).click();
  assert.match(page.url(), /certificates/);
  assert.equal(writes, 1);
  assert.equal(reads, 2);
});

test("Marketplace never replays a lost install and reconnects only to the reviewed job", async (t) => {
  const { page } = await fixture(t);
  const entry = {
    id: "cert-manager",
    name: "cert-manager",
    moduleId: "certificates",
    version: "v1.21.3",
    checks: [],
    state: "not-detected",
  };
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({ json: { entries: [entry] } }),
  );
  let writes = 0;
  const plan = {
    package: entry.id,
    version: entry.version,
    owner: "Standalone",
    state: "standalone-review",
    summary: "Review setup.",
    checks: [],
    effects: ["Creates cluster-wide roles."],
    recovery: [],
    digest: "sha256:fixture",
    standaloneAvailable: false,
  };
  await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
    route.fulfill({
      json: {
        ...plan,
        installation: writes
          ? { state: "running", id: "original", message: "Verifying rollout" }
          : {
              state: "review",
              review: "single-use",
              clusterUID: "fixture",
              expiresAt: new Date(Date.now() + 300000).toISOString(),
              message: "Install into cert-manager.",
            },
      },
    }),
  );
  await page.route("**/api/v1/catalog/cert-manager/installation", (route) => {
    if (route.request().method() === "POST") {
      writes++;
      return route.abort("connectionreset");
    }
    return route.fulfill({
      json: {
        state: "ready",
        id: "other",
        message: "Unrelated successful installation",
      },
    });
  });
  await page.goto(base + "/#/marketplace");
  await page
    .getByRole("button", { name: /View package: cert-manager/ })
    .click();
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
  await dialog.getByRole("checkbox", { name: /cluster-wide/ }).check();
  assert.equal(await dialog.getByLabel("Type cert-manager to confirm").count(), 0);
  await dialog.getByRole("button", { name: "Install cert-manager" }).click();
  await dialog.getByText(/response was lost/).waitFor();
  await dialog.getByRole("button", { name: "Refresh plan" }).click();
  await dialog.getByText(/Progress unavailable/).waitFor();
  assert.equal(
    await dialog.getByRole("button", { name: "Open Certificates" }).count(),
    0,
  );
  assert.equal(
    await dialog.getByText(/Unrelated successful installation/).count(),
    0,
  );
  assert.equal(writes, 1);
});

test("Marketplace updates show only newer offers and repositories expose signer trust", async (t) => {
  const { page } = await fixture(t);
  const offer = {
    name: "backups",
    description: "Backups",
    manifest: extensionManifest,
    signature: extensionSignature,
    signer: extensionSigner,
  };
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({
      json: {
        ...extensionInventory,
        items: [{ ...extensionCurrent, version: "1.9.0" }],
        offers: ["1.8.0", "1.9.0", "1.10.0"].map((version) => ({
          ...offer,
          version,
        })),
      },
    }),
  );
  await page.goto(base + "/#/marketplace");
  await page.getByRole("button", { name: "Updates", exact: true }).click();
  await page
    .getByRole("button", { name: "Review 1.10.0 of backups" })
    .waitFor();
  assert.equal(
    await page.getByRole("button", { name: /of backups/ }).count(),
    1,
  );
  await page.getByRole("button", { name: "Repositories", exact: true }).click();
  await page.getByText("Offline packages", { exact: true }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: /of backups/ }).count(),
    3,
  );
});

test("signed app review checks dependencies on demand and preserves the draft on retry", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({ json: extensionInventory }),
  );
  const requirements = ["Certificate", "Issuer"].map((kind) => ({
    group: "cert-manager.io",
    version: "v1",
    kind,
    resource: kind.toLowerCase() + "s",
    state: "missing",
    controller: "cert-manager",
  }));
  await page.route("**/api/v1/extensions/review", (route) =>
    route.fulfill({
      json: {
        ...extensionPlan,
        action: "install",
        current: undefined,
        candidate: {
          ...extensionCandidate,
          name: "lab-tls",
          permissions: requirements.map((r) => ({
            ...r,
            verb: "list",
            columns: { Ready: "condition.Ready" },
          })),
        },
        dependencies: requirements,
        warnings: [],
      },
    }),
  );
  let checks = 0;
  await page.route("**/api/v1/catalog/cert-manager/plan", (route) => {
    assert.equal(route.request().method(), "GET");
    checks++;
    if (checks === 1)
      return route.fulfill({
        status: 503,
        json: { message: "Discovery unavailable" },
      });
    return route.fulfill({
      json: {
        package: "cert-manager",
        version: "v1.21.3",
        owner: "Flux after Git review",
        state: "review",
        summary: "Review the change in Git.",
        digest: "sha256:fixture",
        checks: [],
        effects: ["Creates cluster-wide webhooks."],
        recovery: [],
        filename: "cert-manager.yaml",
        manifest: "kind: HelmRelease\n",
      },
    });
  });
  await openViewers(page);
  await page.getByRole("button", { name: "Review signed viewer" }).click();
  await chooseSignedFiles(page);
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Review change" }).click();
  const setup = dialog.getByRole("button", {
    name: "Check cert-manager setup",
  });
  await setup.waitFor({ timeout: 3500 });
  assert.equal(checks, 0);
  await setup.press("Enter");
  await dialog.getByText(/Discovery unavailable/).waitFor();
  await dialog
    .getByRole("button", { name: "Check again", exact: true })
    .click();
  await dialog
    .getByRole("button", { name: "Download GitOps manifest" })
    .waitFor();
  assert.equal(checks, 2);
  assert.equal(await page.getByRole("dialog").count(), 1);
  assert.equal(
    await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "dependency-review.png",
      ),
    });
});

test("viewer directory recovers independently of the controller catalog and explains restricted review", async (t) => {
  const { page, calls } = await fixture(t);
  let inventoryStatus = 403;
  let inventory = {
    ...extensionInventory,
    signer: "",
    canReview: false,
    items: [],
  };
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({ status: 500, json: { message: "Catalog could not load" } }),
  );
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({ status: inventoryStatus, json: inventory }),
  );
  await page.goto(base + "/#/marketplace");
  await page.getByText(/catalog could not load/i).waitFor();
  assert.ok(!calls.some((call) => call.path.includes("/extensions")));
  await page.getByRole("button", { name: "Resource viewers" }).click();
  await page.getByText(/viewer inventory access is denied/i).waitFor();
  inventoryStatus = 200;
  await page.getByRole("button", { name: "Refresh viewers" }).click();
  await page.getByText(/no viewer trust key configured/i).waitFor();
  await page.getByText(/no resource viewers loaded/i).waitFor();
  inventory = { ...extensionInventory, canReview: false };
  await page.getByRole("button", { name: "Refresh viewers" }).click();
  await page.getByText(/review requires.*administrator/i).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Review signed viewer" }).count(),
    0,
  );
  await page.getByRole("button", { name: "backups", exact: true }).click();
  assert.equal(
    await page.getByRole("button", { name: "Review removal" }).count(),
    0,
  );
});

test("curated viewer packages use the trusted offer and the same signed review", async (t) => {
  const { page } = await fixture(t);
  const previousOfferManifest = '{"name":"flux-sources","version":"1.0.0"}\n';
  const chosenOfferManifest = '{"name":"flux-sources","version":"1.1.0"}\n';
  const offers = [
    {
      name: "flux-sources",
      version: "1.0.0",
      description: "Read Flux GitRepository readiness",
      manifest: previousOfferManifest,
      signature: extensionSignature,
      signer: "9".repeat(64),
    },
    {
      name: "flux-sources",
      version: "1.1.0",
      description: "Read Flux GitRepository and OCIRepository readiness",
      manifest: chosenOfferManifest,
      signature: extensionSignature,
      signer: extensionSigner,
    },
  ];
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({ json: { ...extensionInventory, offers } }),
  );
  await page.route("**/api/v1/extensions/review", (route) => {
    assert.deepEqual(route.request().postDataJSON(), {
      action: "review",
      revision: extensionRevision,
      manifest: chosenOfferManifest,
      signature: extensionSignature,
    });
    return route.fulfill({
      json: {
        ...extensionPlan,
        action: "install",
        current: undefined,
        candidate: { ...extensionCandidate, name: "flux-sources" },
        removed: [],
        retained: ["backups"],
      },
    });
  });
  await openViewers(page);
  const offerList = page.getByRole("region", { name: "Curated viewers" });
  await offerList.getByText(/signed by a different trust key/i).waitFor();
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "viewer-curated.png",
      ),
    });
  assert.equal(
    await offerList
      .getByRole("button", { name: "Review 1.0.0 of flux-sources" })
      .count(),
    0,
  );
  await offerList
    .getByRole("button", { name: "Review 1.1.0 of flux-sources" })
    .click();
  const dialog = page.getByRole("dialog");
  assert.equal(await dialog.getByLabel("Signed manifest").count(), 0);
  await dialog.getByRole("button", { name: "Review change" }).click();
  await dialog.getByRole("heading", { name: "Install review" }).waitFor();
});

test("refresh viewers updates runtime navigation after installation and removal", async (t) => {
  const { page } = await fixture(t);
  let installed = false;
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({
      json: {
        ...extensionInventory,
        items: installed ? [extensionCurrent] : [],
      },
    }),
  );
  await page.route("**/api/v1/capabilities", (route) =>
    route.fulfill({ json: { modules: installed ? ["backups"] : [] } }),
  );
  await openViewers(page);
  await page.getByText("No resource viewers loaded.").waitFor();
  const refresh = page.getByRole("button", { name: "Refresh viewers" });
  const viewerLink = page.getByRole("link", { name: "backups", exact: true });
  installed = true;
  await refresh.click();
  await page.getByRole("button", { name: "backups", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Open resource viewer" }).waitFor();
  await page.keyboard.press("Escape");
  await viewerLink.waitFor();
  installed = false;
  await refresh.click();
  await page.getByText("No resource viewers loaded.").waitFor();
  await viewerLink.waitFor({ state: "hidden" });
});

for (const cause of ["new revision", "lost access"]) {
  test("refresh revokes reviewed exports after " + cause, async (t) => {
    const { page } = await fixture(t);
    let inventory = extensionInventory;
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({ json: inventory }),
    );
    await page.route("**/api/v1/extensions/review", (route) =>
      route.fulfill({ json: extensionPlan }),
    );
    await openViewers(page);
    await page.getByRole("button", { name: "Review signed viewer" }).click();
    const dialog = page.getByRole("dialog");
    await chooseSignedFiles(page);
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByRole("button", { name: "Download values" }).waitFor();
    inventory =
      cause === "new revision"
        ? { ...extensionInventory, revision: extensionTarget }
        : { ...extensionInventory, canReview: false };
    const refresh = dialog.getByRole("button", { name: "Refresh viewers" });
    await refresh.click();
    await dialog.getByText(/review is out of date/i).waitFor();
    assert.equal(
      await dialog.getByRole("button", { name: "Download values" }).count(),
      0,
    );
    assert.equal(
      await dialog.getByRole("button", { name: "Download ConfigMap" }).count(),
      0,
    );
    inventory = extensionInventory;
    const rechecked = page.waitForResponse("**/api/v1/extensions");
    await refresh.click();
    await rechecked;
    assert.equal(
      await dialog.getByRole("button", { name: "Download values" }).count(),
      0,
    );
  });
}

for (const pending of [false, true]) {
  test(
    "managed viewer role change clears Marketplace " +
      (pending ? "pending review" : "reviewed exports"),
    async (t) => {
      const { page } = await fixture(t);
      let role = "administrator";
      await page.route("**/api/v1/session", (route) =>
        route.fulfill({
          json: {
            mode: "managed",
            authenticated: true,
            username: "morgan",
            role,
            writable: role === "administrator",
            allNamespaceAdmin: role === "administrator",
          },
        }),
      );
      await page.route("**/api/v1/extensions", (route) =>
        route.fulfill({
          json: { ...extensionInventory, canReview: role === "administrator" },
        }),
      );
      await page.route("**/api/v1/extensions/review", (route) => {
        if (!pending) return route.fulfill({ json: extensionPlan });
      });
      await openViewers(page);
      await page.getByRole("button", { name: "Review signed viewer" }).click();
      const dialog = page.getByRole("dialog");
      await chooseSignedFiles(page);
      const posted = page.waitForRequest("**/api/v1/extensions/review");
      await dialog.getByRole("button", { name: "Review change" }).click();
      await posted;
      const aborted = pending
        ? page.waitForEvent("requestfailed", (request) =>
            request.url().endsWith("/extensions/review"),
          )
        : undefined;
      if (!pending)
        await dialog.getByRole("button", { name: "Download values" }).waitFor();
      role = "viewer";
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await dialog.waitFor({ state: "hidden" });
      if (aborted)
        assert.match((await aborted).failure().errorText, /aborted/i);
      await page.getByRole("button", { name: "Installed resource viewers", exact: true }).click();
      await page.getByText(/review requires.*administrator/i).waitFor();
      assert.equal(
        await page
          .getByRole("button", { name: "Review signed viewer" })
          .count(),
        0,
      );
      assert.equal(
        await page.getByRole("button", { name: "Download values" }).count(),
        0,
      );
    },
  );
}

test("workload invalidations refresh just one kind and recover from a denied partial read", async t => {
  const { page } = await fixture(t);
  await page.addInitScript(() => {
    window.EventSource = class extends EventTarget {
      constructor(url) {
        super();
        if (url.includes("topic=workloads")) window.workloadEvents = this;
      }
      close() {}
    };
  });
  const reads = [];
  await page.route("**/api/v1/modules/workloads*", route => {
    const kind = new URL(route.request().url()).searchParams.get("kind");
    reads.push(kind);
    if (kind) return route.fulfill({ status: 403, json: { message: "access denied" } });
    const name = reads.length === 1 ? "before-refresh" : "after-refresh";
    return route.fulfill({ json: {
      module: "workloads", warnings: [],
      items: [{ namespace: "lab", kind: "Pod", name, status: "Running", detail: "", fields: {} }],
    } });
  });
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByText("before-refresh", { exact: true }).first().waitFor();
  await page.evaluate(() => {
    window.workloadEvents.dispatchEvent(new MessageEvent("invalidate", {
      data: JSON.stringify({ resources: ["Pod"] }),
    }));
  });
  await page.getByText("after-refresh", { exact: true }).first().waitFor();
  assert.deepEqual(reads, [null, "Pod", null]);
});

test("viewer directory keeps names and status reachable in a large inventory at phone width", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  const target = "regional-storage-backup-history-with-a-long-operator-name";
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({
      json: {
        ...extensionInventory,
        items: [
          ...Array.from({ length: 499 }, (_, i) => ({
            ...extensionCurrent,
            name: "viewer-" + i,
          })),
          { ...extensionCurrent, name: target, enabled: false },
        ],
      },
    }),
  );
  await openViewers(page);
  await page
    .getByRole("textbox", { name: "Search resource viewers" })
    .fill(target);
  const row = page.getByRole("row").filter({ hasText: target });
  assert.match(await row.innerText(), /Disabled/);
  assert.equal(
    await page.evaluate(
      () =>
        document.documentElement.scrollWidth <=
        document.documentElement.clientWidth,
    ),
    true,
  );
  await row.getByRole("button", { name: target }).press("Enter");
  await page.getByRole("dialog", { name: target }).waitFor();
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
      const { page, calls, vms } = await fixture(t);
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
      await page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).click();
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
      await inventoryBack(page);
      // Release the writable fixture before booting it in another VM.
      if (format === "QCOW2") {
        vms[1].diskNames = [];
        await page.reload({ waitUntil: "domcontentloaded" });
      }
      await page.getByRole("button", { name: "Create VM" }).click();
      await page.getByLabel("VM name").fill("new-guest");

      if (format === "ISO")
        await page
          .getByRole("dialog")
          .getByRole("button", { name: "Live ISO", exact: true })
          .click();
      await page
        .getByRole("dialog")
        .getByRole("button", { name: "Select live", exact: true })
        .click();
      await nextVM(page);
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
  const open = page.getByRole("button", { name: "Open navigation" });
  assert.equal(
    await page.getByRole("navigation", { name: "Main navigation" }).count(),
    0,
  );
  await open.press("Enter");
  const close = page.getByRole("button", { name: "Close navigation" });
  assert.ok(await close.evaluate((e) => e === document.activeElement));
  await close.press("Escape");
  assert.ok(await open.evaluate((e) => e === document.activeElement));
  await open.click();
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
  await noVM.page.getByLabel("Stopped VM").waitFor();
  assert.equal(
    await noVM.page
      .getByLabel("Stopped VM")
      .locator("option:not([disabled])")
      .count(),
    1,
  );
  assert.equal(
    await noVM.page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).isDisabled(),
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
    await page.getByRole("dialog").getByRole("button", { name: "Attach to VM" }).click();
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
  await page.getByLabel("Rows per page for virtual machines").selectOption("50");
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
    .locator(".vm-detail")
    .getByRole("heading", { name: "worker-0999" })
    .waitFor();
  await inventoryBack(page);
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
  const follow = page.getByRole("button", { name: "View logs", exact: true });
  await follow.waitFor();
  assert.equal(await follow.locator("svg").count(), 1);
  await follow.focus();
  await page.getByRole("tooltip").filter({ hasText: "View logs" }).waitFor();
  await page.keyboard.press("Escape");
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

test("session expiry clears the selected module and its workspace", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByRole("button", { name: "example" }).click();
  await page.getByRole("article").waitFor();
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      json: { authenticated: false, mode: "cluster", loginURL: "/auth/login" },
    }),
  );
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await page.getByRole("article").waitFor({ state: "detached" });
  assert.equal(await page.getByRole("button", { name: "example" }).count(), 0);
});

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

test("a read-only operator can investigate a failed launch and export the report on mobile", async (t) => {
  const { page, vms } = await fixture(t, { writable: false });
  vms[0].status = "CrashLoopBackOff";
  await page.setViewportSize({ width: 375, height: 812 });
  const report = {
    lastFailedInstanceUID: "failed-instance",
    findings: [
      {
        code: "kvm-register",
        title: "CPU register initialization failed",
        source: "Previous launch",
        time: "2026-01-01T02:00:00Z",
        nextStep: "Check KVM on the affected host.",
      },
    ],
    ...vms[0],
    failures: 2,
    addresses: [],
    conditions: [],
    launchers: [],
    warnings: ["Launcher metrics unavailable"],
    events: [
      {
        type: "Warning",
        reason: "SyncFailed",
        message: "Could not set register",
        source: "Previous launch",
        time: "2026-01-01T02:00:00Z",
        count: 2,
      },
    ],
  };
  await page.route("**/diagnostics?uid=vm-running", (r) =>
    r.fulfill({ json: report }),
  );
  await page.goto(base);
  await page.getByRole("button", { name: /Investigate pi-vm/ }).click();
  await vmTab(page, "Events");
  await page
    .getByText(/Previous launch/)
    .first()
    .waitFor();
  await page.getByText("CPU register initialization failed").waitFor();
  await page.getByText(/failed-instance/).waitFor();
  await page.getByText(/Check KVM/).waitFor();
  await page
    .getByText("CPU register initialization failed")
    .scrollIntoViewIfNeeded();
  if (process.env.DESK_CAPTURE)
    await page.screenshot({
      animations: "disabled",
      path: process.env.DESK_CAPTURE + "/diagnostics.png",
    });
  await page.locator(".diagnostics .warnings summary").click();
  await page
    .getByText("Launcher metrics unavailable", { exact: true })
    .waitFor();
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download report" }).click();
  const download = await pending;
  assert.deepEqual(
    JSON.parse(await readFile(await download.path(), "utf8")),
    report,
  );
  assert.equal(
    await page
      .locator(".diagnostics")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
});

test("VM templates travel as settings only and require fresh install consent on mobile", async (t) => {
  const { page, calls, disks } = await fixture(t);
  disks.push(
    { ...disks[0], name: "installer", uid: "iso", format: "ISO" },
    {
      ...disks[0],
      name: "target",
      uid: "blank",
      blank: true,
      format: undefined,
    },
  );
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto(base + "/#/vms?namespace=lab");
  const open = async () => {
    await page.getByRole("button", { name: "Create VM" }).click();
    await page.getByText("VM templates", { exact: true }).click();
  };
  await open();
  await page.getByLabel("VM name").fill("private-name");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Install ISO", exact: true })
    .click();

  await page.getByLabel("Virtual CPUs", { exact: true }).fill("6");
  await page.getByLabel("Memory (GiB)", { exact: true }).fill("12");
  await page.getByLabel("Template name").fill("Lab installer");
  await page.getByRole("button", { name: "Save template" }).click();

  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export JSON" }).click();
  const file = await (await pending).path();
  assert.deepEqual(JSON.parse(await readFile(file, "utf8")), {
    version: 1,
    name: "Lab installer",
    architecture: "arm64",
    cpu: 6,
    memoryGiB: 12,
    bootMethod: "install",
  });

  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Select installer", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Select target", exact: true })
    .click();
  const consent = page.getByRole("checkbox", { name: /can be overwritten/ });
  await consent.check();

  await page.getByLabel("Target node").fill("pi5");
  const apply = page.getByRole("button", { name: "Apply", exact: true });
  await apply.click();

  assert.equal(await page.getByLabel("Target node").inputValue(), "");

  await page.getByRole("button", { name: "Select installer" }).waitFor();
  await page.getByRole("button", { name: "Select target" }).waitFor();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Select installer", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Select target", exact: true })
    .click();
  assert.equal(await consent.isChecked(), false);
  assert.ok(
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Review VM" })
      .isDisabled(),
  );

  // Wait for the new document. The controls below check application readiness
  // independently of fonts and other late-loading assets on hosted runners.
  await page.reload({ waitUntil: "domcontentloaded", timeout: 15000 });
  await open();
  await page.getByLabel("Saved template").selectOption("Lab installer");
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await page.getByRole("button", { name: "Confirm delete" }).click();
  const upload = page.getByLabel("Import template (JSON)");
  await upload.setInputFiles({
    name: "invalid.json",
    mimeType: "application/json",
    buffer: Buffer.from('{"version":2}'),
  });
  await page.getByText(/missing or unexpected/).waitFor();
  await upload.setInputFiles(file);
  await apply.click();
  assert.equal(await page.getByLabel("VM name").inputValue(), "");
  assert.equal(
    await page
      .getByRole("button", { name: "Install ISO" })
      .getAttribute("aria-pressed"),
    "true",
  );
  await page.getByLabel("VM name").fill("fresh");

  assert.equal(
    await page.getByLabel("Virtual CPUs", { exact: true }).inputValue(),
    "6",
  );
  assert.equal(
    await page.getByLabel("Memory (GiB)", { exact: true }).inputValue(),
    "12",
  );

  await page.getByRole("button", { name: "Select installer" }).waitFor();
  assert.ok(
    await page
      .locator(".vm-templates")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
  );
  assert.ok(!calls.some((c) => c.method === "POST" && c.path.endsWith("/vms")));
});

test("VM networks preserve the default and update one secondary bridge at a time", async (t) => {
  const { page } = await fixture(t);
  const writes = [];
  const primary = {
    name: "main",
    network: "Pod network",
    binding: "masquerade",
    primary: true,
    removable: false,
    reason: "Default network",
  };
  const secondary = {
    name: "data",
    network: "lab/blue",
    binding: "bridge",
    primary: false,
    removable: true,
  };
  await page.route("**/vms/debian-test/networks", (route) => {
    const request = route.request();
    assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
    if (request.method() === "GET")
      return route.fulfill({
        json: {
          resourceVersion: String(42 + writes.length),
          interfaces: writes.length === 1 ? [primary, secondary] : [primary],
          attachments: [
            {
              name: "blue",
              uid: "nad",
              resourceVersion: "8",
              plugin: "bridge",
              ipam: "whereabouts",
            },
          ],
        },
      });
    assert.equal(request.method(), "PATCH");
    assert.equal(request.headers()["x-clusterdesk-request"], "1");
    writes.push(request.postDataJSON());
    return route.fulfill({ status: 204 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Network");
  const panel = page.locator(".vm-detail");
  await panel.getByRole("button", { name: "Refresh networks" }).waitFor();
  await panel.getByText("Default network").waitFor();
  assert.equal(
    await panel.getByRole("button", { name: /Remove interface/ }).count(),
    0,
  );
  await panel.getByLabel("Interface name").fill("data");
  await panel.getByLabel("Network attachment").selectOption("blue");
  await panel.getByText(/bridge · IP allocation via whereabouts/).waitFor();
  await panel.getByText("Adapter options").click();
  await panel.getByLabel("Adapter model").selectOption("virtio");
  await panel.getByLabel("MAC address (optional)").fill("02:00:00:00:00:33");
  await panel.getByRole("button", { name: "Add interface" }).click();
  const remove = panel.getByRole("button", { name: "Remove interface data" });
  await remove.waitFor();
  assert.deepEqual(writes, [
    {
      action: "add",
      name: "data",
      resourceVersion: "42",
      attachment: "blue",
      attachmentUID: "nad",
      attachmentVersion: "8",
      model: "virtio",
      macAddress: "02:00:00:00:00:33",
    },
  ]);
  page.once("dialog", (d) => d.dismiss());
  await remove.click();
  assert.equal(writes.length, 1);
  page.once("dialog", (d) => d.accept());
  await remove.click();
  await panel.getByText(/Removed data/).waitFor();
  assert.deepEqual(writes[1], {
    action: "remove",
    name: "data",
    resourceVersion: "43",
  });
  await remove.waitFor({ state: "detached" });
});

test("read-only VM networks remain visible without Multus discovery", async (t) => {
  const { page } = await fixture(t, { writable: false });
  await page.route("**/vms/pi-vm/networks", (route) =>
    route.fulfill({
      json: {
        resourceVersion: "1",
        interfaces: [
          {
            name: "main",
            network: "Pod network",
            binding: "masquerade",
            primary: true,
            removable: false,
            reason: "Default network",
          },
        ],
        attachments: [],
        discoveryWarning: "Cannot list attachments",
      },
    }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await vmTab(page, "Network");
  const panel = page.locator(".vm-detail");
  await panel.getByRole("button", { name: "Refresh networks" }).waitFor();
  await panel.getByText("Default network").waitFor();
  await panel.getByText("Cannot list attachments").waitFor();
  assert.equal(
    await panel.getByRole("button", { name: "Add interface" }).count(),
    0,
  );
});

test("VM recovery submits named copies and restores only a ready snapshot by UID", async (t) => {
  const { page } = await fixture(t);
  const writes = [];
  const operations = [
    {
      action: "snapshot",
      name: "before",
      uid: "saved-id",
      phase: "Ready",
      restorable: true,
      excludedVolumes: ["seed"],
    },
    {
      action: "snapshot",
      name: "later",
      uid: "pending-id",
      phase: "InProgress",
      restorable: false,
    },
  ];
  await page.route("**/lab/vms/debian-test/recovery", (route) => {
    const request = route.request();
    assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
    if (request.method() === "GET")
      return route.fulfill({ json: { operations } });
    assert.equal(request.headers()["x-clusterdesk-request"], "1");
    const change = request.postDataJSON();
    writes.push(change);
    if (change.name === "taken")
      return route.fulfill({ status: 409, json: { message: "Target exists" } });
    operations.unshift({
      action: change.action,
      name: change.name,
      uid: "op-" + change.name,
      phase: "Pending",
      restorable: false,
    });
    return route.fulfill({ status: 202 });
  });
  await page.route("**/lab/vms/debian-test/recovery/before/disks?*", (route) =>
    route.fulfill({
      json: {
        snapshot: "before",
        snapshotUID: "saved-id",
        observedAt: "2026-11-25T09:12:00Z",
        coverage: "partial",
        volumes: [{ name: "seed", state: "omitted" }],
      },
    }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Recovery");
  await page.getByText("Snapshots and clones", { exact: true }).click();
  const panel = page.locator(".vm-recovery");
  await panel.getByText(/Excluded volumes.*seed/).waitFor();
  const restore = panel.getByRole("button", { name: /Restore to new VM/ });
  assert.equal(await restore.count(), 1);
  await restore.click();
  const consent = panel.getByLabel(/I reviewed the disk coverage/);
  await panel.getByLabel("New VM name").fill("taken");
  await consent.check();
  await panel.getByRole("button", { name: "Restore snapshot" }).click();
  await panel.getByText("Target exists").waitFor();
  await panel.getByLabel("New VM name").fill("from-before");
  await panel.getByRole("button", { name: "Restore snapshot" }).click();
  await panel.getByText(/Request accepted for from-before/).waitFor();
  await panel.getByRole("button", { name: "Clone VM" }).click();
  await panel.getByLabel("New VM name").fill("duplicate");
  assert.equal(
    await panel.getByRole("button", { name: "Create clone" }).isDisabled(),
    true,
  );
  await panel.getByLabel("Source snapshot").selectOption("saved-id");
  await consent.check();
  await panel.getByRole("button", { name: "Create clone" }).click();
  await panel.getByText(/Request accepted for duplicate/).waitFor();
  await panel.getByRole("button", { name: "Take snapshot" }).click();
  await panel.getByLabel("Snapshot name").fill("checkpoint");
  await panel.getByRole("button", { name: "Create snapshot" }).click();
  await panel.getByText(/Request accepted for checkpoint/).waitFor();
  assert.deepEqual(writes, [
    {
      action: "restore",
      name: "taken",
      snapshot: "before",
      snapshotUID: "saved-id",
    },
    {
      action: "restore",
      name: "from-before",
      snapshot: "before",
      snapshotUID: "saved-id",
    },
    {
      action: "clone",
      name: "duplicate",
      snapshot: "before",
      snapshotUID: "saved-id",
    },
    { action: "snapshot", name: "checkpoint" },
  ]);
});

test("read-only recovery shows partial access and controller failures without write actions", async (t) => {
  const { page } = await fixture(t, { writable: false });
  await page.route("**/lab/vms/debian-test/recovery", (r) =>
    r.fulfill({
      json: {
        cloneIssue: "Listing denied in this namespace.",
        operations: [
          {
            action: "snapshot",
            name: "attempt",
            uid: "failed",
            phase: "Failed",
            message: "No matching snapshot class",
            restorable: false,
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Recovery");
  await page.getByText("Snapshots and clones", { exact: true }).click();
  const panel = page.locator(".vm-recovery");
  await panel.getByText(/Listing denied/).waitFor();
  await panel.getByText("No matching snapshot class").waitFor();
  assert.equal(
    await panel
      .getByRole("button", { name: /Clone VM|Take snapshot|Restore to new VM/ })
      .count(),
    0,
  );
});

test("performance history exposes units, window controls and mobile layout", async (t) => {
  const { page } = await fixture(t, { writable: false });
  await page.clock.install();
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto(base);
  const charts = page.getByRole("region", { name: "Cluster performance" });
  await charts.getByText(/1 sample/).waitFor();
  assert.equal(await charts.locator(".trend-grid").count(),0)
  await page.clock.fastForward(60000)
  await page.getByRole("button",{name:"Refresh",exact:true}).click()
  await charts.getByText(/2 samples/).waitFor()
  await charts.getByLabel("History range").selectOption("60");
  assert.equal(
    (await charts.locator("svg[aria-hidden=true]").count()) >= 3,
    true,
  );
  assert.equal(
    await charts.evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  await charts
    .getByText("Requested storage", { exact: false })
    .first()
    .waitFor();
});

test("history follows observed samples and clears on scope changes", async (t) => {
  const { page } = await fixture(t);
  let i = 0;
  await page.route(/\/inventory(?:\?|$)/, (r) =>
    r.fulfill({
      json: {
        nodes: [
          {
            name: "edge",
            arch: "arm64",
            cpuCores: 4,
            memoryGiB: 8,
            cpuUsedCores: 1 + Math.sin(++i) * 0.5,
            memoryUsedGiB: 3 + i / 18,
          },
        ],
        vms: [],
        disks: [],
        warnings: [],
        boundStorage: [{ class: "local", claims: 3, requestedGiB: 20 }],
      },
    }),
  );
  // Fix only Date. Advancing all timers also fires background refreshes,
  // which can straddle the 15-second sample buckets on a busy runner.
  const start = Date.UTC(2026, 0, 1, 12, 0, 5);
  await page.clock.setFixedTime(start);
  await page.goto(base);
  const charts = page.getByRole("region", { name: "Cluster performance" });
  await charts.getByText(/1 sample/).waitFor();
  for (let n = 0; n < 6; n++) {
    await page.clock.setFixedTime(start + (n + 1) * 60000);
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await charts.getByText(new RegExp(n + 2 + " samples")).waitFor();
  }
  assert.equal(await charts.locator("polyline").count(), 3);
  await charts.getByRole("slider").press("Home");
  await charts.getByText(/Selected/).waitFor();
  await charts.getByRole("button", { name: "Latest sample" }).click();
  if (process.env.DESK_HISTORY_SCREENSHOT)
    await page.screenshot({ path: process.env.DESK_HISTORY_SCREENSHOT });
  await page.goto(base + "/#/dashboard?namespace=lab");
  await charts.getByText(/1 sample/).waitFor();
  assert.equal(await charts.locator("polyline").count(), 0);
});

test("VM builder reviews a scoped live instance type and saves only its portable name", async (t) => {
  const { vms, page, calls } = await fixture(t);
  vms[0].diskNames = [];
  const type = {
    name: "small",
    scope: "cluster",
    uid: "live",
    resourceVersion: "12",
    cpu: 3,
    memory: "1536Mi",
  };
  await page.route("**/instance-types", (route) =>
    route.fulfill({
      json: {
        items: [
          type,
          { ...type, scope: "namespace", uid: "other", architecture: "amd64" },
        ],
        warnings: [],
      },
    }),
  );
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Create VM" }).click();
  await page.getByLabel("VM name").fill("typed");

  const size = page.getByLabel("Compute profile");
  await size.selectOption("cluster/small");
  assert.ok(await size.locator('option[value="namespace/small"]').isDisabled());
  assert.equal(
    await page.getByLabel("Virtual CPUs", { exact: true }).count(),
    0,
  );
  await page.getByText("VM templates", { exact: true }).click();
  await page.getByLabel("Template name").fill("Reusable");
  await page.getByRole("button", { name: "Save template" }).click();
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export JSON" }).click();
  assert.deepEqual(
    JSON.parse(await readFile(await (await pending).path(), "utf8")),
    {
      version: 2,
      name: "Reusable",
      architecture: "arm64",
      bootMethod: "boot",
      instanceType: { scope: "cluster", name: "small" },
    },
  );
  await page.getByRole("button", { name: "Apply", exact: true }).click();

  assert.equal(await size.inputValue(), "cluster/small");

  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Select root", exact: true })
    .click();
  await nextVM(page);
  const review = page.locator(".vm-review");
  await review.getByText(/1536Mi/).waitFor();
  await review.getByText(/Reusable/).waitFor();
  assert.ok(
    await page
      .locator(".drawer-body")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
  );
  assert.ok(!calls.some((c) => c.method === "POST" && c.path.endsWith("/vms")));
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Create VM" })
    .click();
  await page.getByText("typed created in lab.").waitFor();
  assert.deepEqual(
    calls.find((c) => c.method === "POST" && c.path.endsWith("/vms")).body,
    {
      name: "typed",
      architecture: "arm64",
      disk: "root",
      expectedDiskUID: "disk-root",
      cpu: 0,
      memoryGiB: 0,
      instanceType: {
        name: "small",
        scope: "cluster",
        uid: "live",
        resourceVersion: "12",
      },
    },
  );
});

test("an unavailable template type requires an explicit replacement on an AMD64 cluster", async (t) => {
  const { page, nodes } = await fixture(t);
  nodes[0].arch = "amd64";
  await page.route("**/instance-types", (route) =>
    route.fulfill({
      json: { items: [], warnings: ["Cluster types unavailable"] },
    }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Create VM" }).click();
  assert.equal(
    await page
      .getByRole("button", { name: "AMD64", exact: true })
      .getAttribute("aria-pressed"),
    "true",
  );

  await page.getByLabel("VM name").fill("fresh");
  await page.getByText("VM templates", { exact: true }).click();
  await page.getByLabel("Import template (JSON)").setInputFiles({
    name: "shared.json",
    mimeType: "application/json",
    buffer: Buffer.from(
      JSON.stringify({
        version: 2,
        name: "Portable",
        architecture: "amd64",
        bootMethod: "boot",
        instanceType: { scope: "cluster", name: "gone" },
      }),
    ),
  });
  await page.getByRole("button", { name: "Apply", exact: true }).click();

  await page.getByText("Cluster types unavailable").waitFor();
  await page.getByText(/cluster\/gone is unavailable/).waitFor();
  assert.ok(
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Review VM" })
      .isDisabled(),
  );
  await page.getByLabel("Compute profile").selectOption("");

  await page.getByRole("button", { name: "Select root" }).waitFor();
});
test("template YAML requires an admission preview and invalidates it after edits", async (t) => {
  const { page } = await fixture(t);
  const changes = [];
  await page.route("**/vms/debian-test/template-yaml", (route) => {
    const r = route.request();
    assert.equal(r.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
    if (r.method() === "GET")
      return route.fulfill({
        json: { resourceVersion: "7", document: "domain: {}\n" },
      });
    const body = r.postDataJSON();
    assert.equal(body.resourceVersion, "7");
    if (r.method() === "POST")
      return route.fulfill({
        json: {
          review: "verified",
          changes: [{ path: "/domain/cpu/cores", before: "1", after: "2" }],
        },
      });
    changes.push(body);
    return route.fulfill({ status: 204 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  await page.getByRole("button", { name: "View template YAML" }).click();
  const input = page.getByLabel("Guest template YAML");
  const preview = page.getByRole("button", { name: "Preview changes" });
  const apply = page.getByRole("button", { name: "Apply reviewed changes" });
  await input.fill("domain: {cpu: {cores: 2}}");
  await preview.click();
  await page.getByText("/domain/cpu/cores").waitFor();
  await input.fill("domain: {cpu: {cores: 2}}\n");
  assert.equal(await apply.count(), 0);
  await preview.click();
  await apply.click();
  await page.getByText(/Template saved for debian-test/).waitFor();
  assert.equal(changes.length, 1);
  assert.equal(changes[0].review, "verified");
});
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

async function access(page, role, writeNamespaces = ["lab"]) {
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      json: {
        mode: "cluster",
        authenticated: true,
        writable: role !== "viewer",
        uploadConfigured: true,
        username: "operator",
        role,
        writeNamespaces,
      },
    }),
  );
}
const adminReport = {
  resourceVersion: "14",
  instanceUID: "",
  instanceVersion: "",
  runStrategy: "Halted",
  priorityClassName: "",
  labels: { owner: "ops" },
  annotations: {},
  actions: [],
  editReason: "",
  deleteReason: "",
  ownedDisks: ["root"],
  retainedDisks: ["iso"],
  cascadeReason: "",
  deleteReview: "review-14",
};
async function administration(page, report = adminReport) {
  const writes = [];
  await page.route(
    /\/vms\/[^/]+\/(administration|pause|resume|restart)$/,
    (route) => {
      const r = route.request();
      if (r.method() === "GET") return route.fulfill({ json: report });
      writes.push({
        path: new URL(r.url()).pathname,
        uid: r.headers()["x-clusterdesk-vm-uid"],
        method: r.method(),
        body: r.postDataJSON(),
      });
      return route.fulfill({ status: r.method() === "PATCH" ? 204 : 202 });
    },
  );
  return writes;
}

test("write scope includes an empty namespace and excludes existing foreign VMs and disks", async (t) => {
  const { page } = await fixture(t);
  await access(page, "operator", ["empty-lab"]);
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await page.getByText(/read-only in lab/i).waitFor();
  assert.ok(
    await page.getByRole("button", { name: "Stop", exact: true }).isDisabled(),
  );
  await inventoryBack(page);
  await page.getByRole("button", { name: "Create VM" }).click();
  await page.getByLabel("Namespace", { exact: true }).waitFor();
  assert.deepEqual(
    await page
      .getByLabel("Namespace", { exact: true })
      .locator("option")
      .allTextContents(),
    ["empty-lab"],
  );
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "Disks", exact: true }).click();
  for (const name of ["Upload image", "Create blank disk"]) {
    await page.getByRole("button", { name }).click();
    assert.equal(
      await page.getByLabel("Namespace", { exact: true }).inputValue(),
      "empty-lab",
    );
    await page.keyboard.press("Escape");
  }
  await page.getByRole("button", { name: "root", exact: true }).click();
  await page.getByRole("heading",{level:1,name:"root"}).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Attach to VM" }).count(),
    0,
  );
});
test("operator reviews running actions with the current instance identity", async (t) => {
  const { page } = await fixture(t);
  await access(page, "operator");
  const writes = await administration(page, {
    ...adminReport,
    instanceUID: "running-boot",
    instanceVersion: "24",
    actions: ["pause", "restart"],
  });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await vmTab(page, "Settings");
  await page.getByRole("button", { name: "More", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Pause", exact: true }).click();
  assert.equal(writes.length, 0);
  await page.getByRole("button", { name: "Pause 1 VM" }).click();
  await page.getByText("Accepted", { exact: true }).waitFor();
  await page.getByRole("button", { name: "Done" }).click();
  assert.deepEqual(writes, [
    {
      path: "/api/v1/namespaces/lab/vms/pi-vm/pause",
      uid: "vm-running",
      method: "POST",
      body: {
        resourceVersion: "14",
        instanceUID: "running-boot",
        instanceVersion: "24",
      },
    },
  ]);
  await inventoryBack(page);
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  assert.equal(
    await page.getByRole("heading", { name: "VM administration" }).count(),
    0,
  );
});
test("administrator reviews run strategy, priority and label edits on mobile", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  assert.equal(
    await page.getByRole("button", { name: "Manage VM" }).count(),
    0,
  );
  await page.getByLabel("Run strategy", { exact: true }).selectOption("Always");
  await page.getByLabel("Priority class", { exact: true }).fill("normal");
  await page.getByLabel("Label value 1").fill("lab");
  await page
    .getByRole("button", { name: "Review changes", exact: true })
    .click();
  await page.getByText(/may start/i).waitFor();
  assert.equal(writes.length, 0);
  assert.equal(
    await page
      .locator(".vm-content")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  await page.getByRole("button", { name: "Apply VM changes" }).click();
  await page.getByText(/Administration settings saved/).waitFor();
  assert.deepEqual(writes[0].body, {
    resourceVersion: "14",
    runStrategy: "Always",
    priorityClassName: "normal",
    labels: { owner: "lab" },
  });
});
test("VM deletion defaults to retaining disks and requires exact name confirmation", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page);
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  await page.getByRole("button", { name: "Review deletion" }).click();
  const del = page.getByRole("button", { name: "Delete VM", exact: true });
  assert.equal(await del.isDisabled(), true);
  await page.getByLabel("Confirm VM name").fill("debian-test");
  await del.click();
  await page.getByText(/Deletion requested/).waitFor();
  assert.deepEqual(writes, [
    {
      path: "/api/v1/namespaces/lab/vms/debian-test/administration",
      uid: "vm-stopped",
      method: "DELETE",
      body: {
        resourceVersion: "14",
        confirmName: "debian-test",
        deleteOwnedDisks: false,
        ownedDisks: ["root"],
        retainedDisks: ["iso"],
        deleteReview: "review-14",
      },
    },
  ]);
});
test("bulk power accepts eligible VMs and keeps rejected requests visible", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].status = "Stopped";
  const requests = [];
  await page.route("**/vms/*/start", (route) => {
    const uid = route.request().headers()["x-clusterdesk-vm-uid"];
    requests.push(uid);
    return uid === "vm-running"
      ? route.fulfill({ status: 409, json: { message: "VM was replaced" } })
      : route.fulfill({ status: 202 });
  });
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select VMs on this page").check();
  await page.getByRole("button", { name: "Start", exact: true }).click();
  assert.equal(requests.length, 0);
  await page.getByRole("button", { name: "Start 2 VMs" }).click();
  await page.getByText(/VM was replaced/).waitFor();
  await page.getByText("Accepted", { exact: true }).waitFor();
  assert.deepEqual(requests.sort(), ["vm-running", "vm-stopped"]);
});
test("Activity links verified recovery to the interrupted installation without reporting a failure", async (t) => {
  const { page } = await fixture(t);
  const events = [
    ["Marketplace installation reconciled: ready", 200],
    ["Marketplace installation unknown", 502],
    ["Marketplace installation started", 202],
  ];
  await page.route("**/api/v1/activity?limit=100", (route) =>
    route.fulfill({
      json: {
        items: events.map(([action, status], i) => ({
          namespace: "cert-manager",
          resource: "cert-manager",
          actor: "local",
          requestId: "same-operation",
          action,
          status,
          time: `2026-12-12T05:00:0${3 - i}Z`,
        })),
      },
    }),
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/activity");
  const list = page.locator(".activity-list");
  await list
    .getByText("Installation verified after interruption", { exact: true })
    .waitFor({ timeout: 4000 });
  assert.equal(await list.getByText("Failed", { exact: true }).count(), 0);
  assert.equal(await list.getByText("Interrupted", { exact: true }).count(), 1);
  await page.getByLabel("Filter outcome").selectOption("Succeeded");
  assert.equal(await list.getByRole("listitem").count(), 1);
  await list.getByText("Request details").click();
  await list.getByText("same-operation", { exact: true }).waitFor();
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
  if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
    await page.screenshot({
      animations: "disabled",
      path: resolve(
        process.env.DESK_VIEWERS_SCREENSHOT_DIR,
        "recovered-activity.png",
      ),
    });
});

test("activity distinguishes accepted and rejected requests and respects namespace filters", async (t) => {
  const { page } = await fixture(t);
  const row = {
    time: "2026-12-03T00:00:00Z",
    actor: "operator",
    resource: "guest",
    action: "POST /api/v1/namespaces/{ns}/vms/{name}/start",
    namespace: "lab",
    requestId: "request-1",
    status: 202,
  };
  await page.route("**/api/v1/activity?limit=100&namespace=lab", (r) =>
    r.fulfill({
      json: {
        items: [
          row,
          { ...row, status: 403, requestId: "request-2" },
          {
            ...row,
            namespace: "other",
            resource: "vms/other",
            requestId: "request-3",
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/activity?namespace=lab");
  await page.getByRole("list").getByText("Accepted", { exact: true }).waitFor();
  await page.getByRole("list").getByText("Denied", { exact: true }).waitFor();
  assert.equal(await page.getByRole("listitem").count(), 2);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByLabel("Filter outcome").selectOption("Denied");
  await page.getByText("Start VM", { exact: true }).waitFor();
  await page.getByText("Request details").click();
  await page.getByText("request-2", { exact: true }).waitFor();
  await page.getByText(row.action, { exact: true }).waitFor();
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
    true,
  );
  await page.getByLabel("Search activity").fill("request-1");
  await page.getByText("No requests match these filters.").waitFor();
});

test("deleting owned disks needs a second acknowledgement and respects storage restrictions", async (t) => {
  const { page } = await fixture(t);
  const report = { ...adminReport };
  const writes = await administration(page, report);
  await page.goto(base + "/#/vms");
  const open = async () => {
    await page
      .getByRole("button", { name: "debian-test", exact: true })
      .click();
    await vmTab(page, "Settings");
    await page.getByRole("button", { name: "Review deletion" }).click();
  };
  report.cascadeReason = "Disk ownership could not be verified.";
  await open();
  await page.getByText(report.cascadeReason).waitFor();
  const cascade = page.getByLabel("Also delete VM-owned disks");
  assert.equal(await cascade.count(), 0);
  await page.keyboard.press("Escape");
  await inventoryBack(page);
  report.cascadeReason = "";
  await open();
  await cascade.check();
  await page.getByLabel("Confirm VM name").fill("debian-test");
  const del = page.getByRole("button", {
    name: "Delete VM and disks",
    exact: true,
  });
  assert.equal(await del.isDisabled(), true);
  await page.getByLabel(/permanently erase/).check();
  await del.click();
  await page.getByText(/Deletion requested/).waitFor();
  assert.equal(writes[0].body.deleteOwnedDisks, true);
});
test("bulk review skips a replaced selection even when the name still matches", async (t) => {
  const { page, vms, calls } = await fixture(t);
  await page.goto(base + "/#/vms");
  const box = page.getByLabel("Select lab/debian-test");
  await box.check();
  vms[1].uid = "different";
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.waitForFunction(
    () =>
      !document.querySelector('[aria-label="Select lab/debian-test"]')?.checked,
  );
  const start = page.getByRole("button", { name: "Start", exact: true });
  assert.ok(await start.isDisabled());
  await start.focus();
  await page
    .getByRole("tooltip")
    .getByText(/VM changed, disappeared/)
    .waitFor();
  assert.ok(
    await page.getByRole("button", { name: "Review VM deletion" }).isDisabled(),
  );
  assert.equal(calls.filter((c) => c.path.endsWith("/start")).length, 0);
});
test("bulk resume reviews one paused instance and skips the stopped VM", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].status = "Paused";
  vms[0].instanceUID = "paused";
  const writes = await administration(page, {
    ...adminReport,
    instanceUID: "paused",
    instanceVersion: "32",
    actions: ["resume"],
  });
  await page.route("**/vms/debian-test/administration", (r) =>
    r.fulfill({ json: adminReport }),
  );
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select VMs on this page").check();
  await page.getByRole("button", { name: "More", exact: true }).click();
  await page.getByRole("button", { name: "Resume", exact: true }).click();
  await page.getByText("Unavailable for this VM.").waitFor();
  await page.getByRole("button", { name: "Resume 1 VM", exact: true }).click();
  await page.getByText("Accepted", { exact: true }).waitFor();
  assert.deepEqual(writes, [
    {
      path: "/api/v1/namespaces/lab/vms/pi-vm/resume",
      method: "POST",
      uid: "vm-running",
      body: {
        resourceVersion: "14",
        instanceUID: "paused",
        instanceVersion: "32",
      },
    },
  ]);
});
test("a rejected restart requires a fresh review", async (t) => {
  const { page } = await fixture(t);
  await administration(page, {
    ...adminReport,
    instanceUID: "running-boot",
    instanceVersion: "2",
    actions: ["restart"],
  });
  let attempts = 0;
  await page.route("**/vms/pi-vm/restart", (r) => {
    attempts++;
    return r.fulfill({ status: 409, json: { message: "Instance changed" } });
  });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await vmTab(page, "Settings");
  await page.getByRole("button", { name: "Restart", exact: true }).click();
  await page.getByRole("button", { name: "Restart 1 VM" }).click();
  await page.getByText("Instance changed").waitFor();
  assert.equal(attempts, 1);
  assert.equal(
    await page.getByRole("button", { name: "Restart 1 VM" }).count(),
    0,
  );
});
test("metadata review shows removed labels and added annotations before submission", async (t) => {
  const { page } = await fixture(t);
  const writes = await administration(page);
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  await page.getByRole("button", { name: "Remove label 1" }).click();
  await page.getByRole("button", { name: "Add annotation" }).click();
  await page.getByLabel("Annotation key 1").fill("notes");
  await page.getByLabel("Annotation value 1").fill("lab\nbackup");
  await page
    .getByRole("button", { name: "Review changes", exact: true })
    .click();
  const heading = page.getByRole("heading", {
    name: "Changes to lab/debian-test",
  });
  await heading.waitFor();
  assert.equal(
    await heading.evaluate((el) => document.activeElement === el),
    true,
  );
  await page.getByText(/→ Remove/).waitFor();
  await page.getByRole("button", { name: "Apply VM changes" }).click();
  await page.getByText(/Administration settings saved/).waitFor();
  assert.deepEqual(writes[0].body, {
    resourceVersion: "14",
    labels: {},
    annotations: { notes: "lab\nbackup" },
  });
});
test("a viewer sees an explicit read-only scope without creation or power access", async (t) => {
  const { page } = await fixture(t);
  await access(page, "viewer", []);
  await page.goto(base + "/#/vms");
  await page.getByText("Your account has read-only access.").waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Create VM" }).isDisabled(),
    true,
  );
  // Viewers can select a guest to inspect settings and read action restrictions.
  await page.getByLabel("Select lab/pi-vm").check();
  const tools = page.getByRole("group", { name: "VM actions" });
  assert.ok(await tools.getByRole("button", { name: "Stop" }).isDisabled());
  await tools.getByRole("button", { name: "Review VM deletion" }).click();
  const review = page.getByRole("dialog");
  await review.getByText(/requires administrator access/).waitFor();
  assert.equal(await review.getByLabel("Confirm VM name").count(), 0);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  assert.ok(
    await page.getByRole("button", { name: "Stop", exact: true }).isDisabled(),
  );
});
test("an operator can start a managed VM but can only read its template YAML", async (t) => {
  const { page } = await fixture(t);
  await access(page, "operator");
  await page.route("**/vms/debian-test/template-yaml", (route) =>
    route.fulfill({ json: { resourceVersion: "7", document: "domain: {}\n" } }),
  );
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Settings");
  await page
    .getByRole("button", { name: "Start", exact: true })
    .click({ trial: true });
  await page.getByRole("button", { name: "View template YAML" }).click();
  const input = page.getByLabel("Guest template YAML");
  await input.waitFor();
  assert.equal(await input.isEditable(), false);
  assert.equal(
    await page.getByRole("button", { name: "Preview changes" }).count(),
    0,
  );
});

test("snapshot review binds rollback and removal to separate confirmations", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = [];
  const path = "**/lab/vms/debian-test/recovery";
  await page.route(path, (r) =>
    r.fulfill({
      json: {
        operations: [
          {
            action: "snapshot",
            name: "before",
            uid: "snap",
            phase: "Ready",
            restorable: true,
          },
        ],
      },
    }),
  );
  await page.route(path + "/before", (r) => {
    const req = r.request();
    if (req.method() === "GET")
      return r.fulfill({
        json: {
          vmVersion: "1",
          snapshotUID: "snap",
          snapshotVersion: "4",
          policy: "Delete",
          restores: [],
          currentDisks: ["boot"],
        },
      });
    writes.push([req.method(), req.postDataJSON()]);
    return r.fulfill({ status: 202 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Recovery");
  await page.getByText("Snapshots and clones", { exact: true }).click();
  await page
    .getByRole("button", { name: "Review snapshot before" })
    .click({ timeout: 2500 });
  for (const [i, label, confirm] of [
    [0, "Roll back VM", "debian-test"],
    [1, "Delete snapshot", "before"],
  ]) {
    if (i)
      await page
        .getByRole("button", { name: "Review snapshot before" })
        .click();
    await page.getByRole("button", { name: label, exact: true }).click();
    const submit = page.getByRole("button", {
      name: i ? "Confirm deletion" : "Confirm rollback",
    });
    assert.ok(await submit.isDisabled());
    await page.getByLabel("Type " + confirm, { exact: true }).fill(confirm);
    await page.getByLabel(/I have verified/).check();
    if (process.env.DESK_CAPTURE && i === 0)
      for (const width of [1280, 390]) {
        await page.setViewportSize({ width, height: 850 });
        await submit.scrollIntoViewIfNeeded();
        await page.screenshot({
          path: process.env.DESK_CAPTURE + "/review-" + width + ".png",
        });
      }
    await submit.click();
    await page.getByText(/Request accepted\. Refresh/).waitFor();
    assert.deepEqual(writes[i], [
      i ? "DELETE" : "POST",
      {
        vmVersion: "1",
        snapshotUID: "snap",
        snapshotVersion: "4",
        confirmName: confirm,
        acknowledge: true,
      },
    ]);
  }
});

test("web image import reviews a public source before submitting", async (t) => {
  const { page } = await fixture(t);
  let submitted;
  await page.route("**/namespaces/lab/imports", (r) => {
    submitted = r.request().postDataJSON();
    return r.fulfill({
      status: 201,
      json: { name: "media", namespace: "lab", uid: "new" },
    });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "Import image" }).click();
  const source = page.getByRole("combobox", { name: "Source", exact: true });
  await source.selectOption("registry");
  assert.equal(await page.getByText(/platform manifest digest/).count(), 1);
  await source.selectOption("http");
  assert.equal(await page.getByText(/platform manifest digest/).count(), 0);
  await page.getByLabel("Disk name", { exact: true }).fill("media");
  await page.getByLabel("Image format", { exact: true }).selectOption("ISO");
  await page
    .getByLabel("Source URL", { exact: true })
    .fill("https://images.example.org/installer.iso");
  await page.getByRole("button", { name: "Review import" }).click();
  assert.equal(submitted, undefined);
  await page.getByRole("button", { name: "Start import" }).click();
  await page.getByText(/Import requested/).waitFor();
  assert.equal(submitted.url, "https://images.example.org/installer.iso");
  assert.equal(submitted.source, "http");
  assert.equal(submitted.format, "ISO");
});
test("disk actions are immediately available and survive inventory refreshes", async (t) => {
  const { page, disks } = await fixture(t);
  disks[0].phase = "UploadReady";
  await page.clock.install();
  let reads = 0;
  await page.route("**/disks/root/management**", (r) => {
    assert.equal(r.request().method(), "GET");
    reads++;
    return r.fulfill({ json: storageReview });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root", exact: true }).click();
  const workspace = page.getByRole("article");
  assert.equal(
    await workspace
      .getByRole("button", { name: /Manage storage|Hide storage controls/ })
      .count(),
    0,
  );
  const copy = workspace.getByRole("button", { name: "Copy disk" });
  await copy.waitFor();
  for (const progress of ["10%", "20%", "30%"]) {
    disks[0].transferProgress = progress;
    await page.clock.fastForward(60000);
    await page.clock.fastForward(750);
    await workspace.getByText(progress, { exact: true }).waitFor();
    assert.equal(await copy.count(), 1);
  }
  assert.equal(reads, 1);
  const refresh = workspace.getByRole("button", {
    name: "Refresh storage review",
  });
  await refresh.click();
  await copy.waitFor();
  assert.equal(reads, 2);
  disks[0].phase = "Succeeded";
  await page.clock.fastForward(60000);
  await page.clock.fastForward(750);
  await workspace.getByText("Succeeded", { exact: true }).waitFor();
  await copy.waitFor();
  assert.equal(reads, 3);
});

test("upload namespace picker browses past the default and supports keyboard search", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        uploadConfigured: true,
        role: "administrator",
        allNamespaceAdmin: true,
      },
    }),
  );
  await page.route("**/managed-namespaces?view=scope", (r) =>
    r.fulfill({
      json: {
        items: [
          "default",
          ...Array.from({ length: 100 }, (_, i) => "team-" + i),
          "zoomnode",
        ].map((name) => ({ name })),
      },
    }),
  );
  await page.goto(base + "/#/disks");
  await page.getByRole("button", { name: "Upload image", exact: true }).click();
  const field = page.getByLabel("Namespace", { exact: true });
  assert.equal(await field.inputValue(), "default");
  const bytes = Buffer.alloc(72);
  bytes.writeUInt32BE(0x514649fb);
  bytes.writeUInt32BE(3, 4);
  bytes.writeBigUInt64BE(189n * 2n ** 30n, 24);
  const file = page.locator("input[type=file]");
  await file.setInputFiles({
    name: "sample.qcow2",
    mimeType: "application/octet-stream",
    buffer: bytes,
  });
  await page.getByText(/Minimum 189 GiB/).waitFor();
  await field.click();
  await page.getByRole("option", { name: "zoomnode", exact: true }).click();
  assert.equal(await field.inputValue(), "zoomnode");
  assert.equal(await file.evaluate((el) => el.files[0].name), "sample.qcow2");
  await page.getByText(/Minimum 189 GiB/).waitFor();
  await field.fill("eam-99");
  await page.getByRole("option", { name: "team-99", exact: true }).waitFor();
  await field.press("ArrowDown");
  await field.press("Enter");
  assert.equal(await field.inputValue(), "team-99");
  assert.equal(await field.getAttribute("aria-expanded"), "false");
  await field.press("ArrowDown");
  await field.press("Escape");
  assert.equal(await field.getAttribute("aria-expanded"), "false");
  assert.ok(await page.getByRole("dialog").isVisible());
});

const storageReview = {
  uid: "disk-root",
  resourceVersion: "17",
  claimUid: "claim",
  claimVersion: "8",
  requestedGiB: 24,
  minimumExpansionGiB: 25,
  requested: "24Gi",
  allocated: "24Gi",
  className: "longhorn",
  volumeMode: "Filesystem",
};
for (const [op, button, method] of [
  ["Copy disk", "Create copy", "POST"],
  ["Expand claim", "Request expansion", "PATCH"],
  ["Delete disk", "Delete permanently", "DELETE"],
]) {
  test("reviewed storage " + op, async (t) => {
    const { page } = await fixture(t);
    let submitted;
    await page.route("**/disks/root/**", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({ json: storageReview });
      assert.equal(r.request().method(), method);
      submitted = r.request().postDataJSON();
      return r.fulfill({
        status: 409,
        json: { message: "Storage changed. Refresh." },
      });
    });
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    await page.getByRole("button", { name: op, exact: true }).click();
    if (method === "POST")
      await page.getByLabel("Disk name", { exact: true }).fill("copy");
    if (method === "DELETE") {
      assert.equal(
        await page.getByRole("button", { name: button }).isDisabled(),
        true,
      );
      await page.getByLabel("Confirm disk name").fill("root");
    }
    assert.equal(submitted, undefined);
    await page.getByRole("button", { name: button }).click();
    await page.getByText("Storage changed. Refresh.").waitFor();
    assert.equal(submitted.claimVersion, "8");
    assert.equal(submitted.uid, "disk-root");
    if (method === "PATCH") assert.equal(submitted.capacityGiB, 25);
    if (method === "POST") assert.equal(submitted.name, "copy");
    if (method === "DELETE") assert.equal(submitted.confirmName, "root");
  });
}
test("managed operator sees copy without administration controls", async (t) => {
  const { page } = await fixture(t);
  await access(page, "operator");
  await page.route("**/disks/root/management**", (r) =>
    r.fulfill({ json: storageReview }),
  );
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root", exact: true }).click();
  await page.getByRole("button", { name: "Copy disk" }).waitFor();
  for (const name of ["Expand claim", "Delete disk", "Import image"])
    assert.equal(await page.getByRole("button", { name }).count(), 0);
});

const serviceFixture = {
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
};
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

test("resource checks expose thresholds and scope the Prometheus download", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/dashboard?namespace=lab");
  await page.getByText("Resource checks", { exact: false }).first().click();
  await page.getByLabel("Highlight CPU or memory at").selectOption("90");
  assert.equal(
    await page
      .getByRole("link", { name: "Download Prometheus samples" })
      .getAttribute("href"),
    "/api/v1/metrics?namespace=lab",
  );
  if (process.env.DESK_CAPTURE)
    await page.screenshot({
      animations: "disabled",
      path: process.env.DESK_CAPTURE + "/monitoring.png",
    });
});

const samplePool = {
  name: "workers",
  uid: "pool",
  resourceVersion: "5",
  image: "quay.io/example/guest:1.0",
  architecture: "arm64",
  replicas: 2,
  current: 2,
  ready: 1,
  paused: false,
  manageable: true,
  reason: "",
  conditions: [],
  members: ["workers-0", "workers-1"],
};
test("pool review preserves the exact namespace and revision before scaling to zero", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = [];
  await page.route("**/namespaces/lab/pools", (r) =>
    r.fulfill({ json: { available: true, items: [samplePool] } }),
  );
  await page.route("**/namespaces/lab/pools/workers", (r) => {
    writes.push([r.request().method(), r.request().postDataJSON()]);
    return r.fulfill({ status: 202 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "VM pools" }).click();
  await page.getByRole("button", { name: /workers/ }).click();
  await page.getByText("workers-0", { exact: true }).waitFor();
  if (process.env.DESK_POOL_SCREENSHOTS)
    await page.screenshot({ path: "/tmp/pool09-desktop.png" });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByLabel("Desired replicas").fill("0");
  await page.getByRole("button", { name: "Review scale" }).click();
  const submit = page.getByRole("button", { name: "Scale pool" });
  assert.equal(await submit.isDisabled(), true);
  await page.getByLabel("Confirm pool name").fill("workers");
  if (process.env.DESK_POOL_SCREENSHOTS)
    await page.screenshot({ path: "/tmp/pool09-mobile.png" });
  await submit.click();
  await page.getByText(/Request accepted/).waitFor();
  assert.deepEqual(writes, [
    [
      "PATCH",
      {
        uid: "pool",
        resourceVersion: "5",
        confirmName: "workers",
        replicas: 0,
      },
    ],
  ]);
});
test("pools support empty creation and unavailable APIs without blocking VM inventory", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = [];
  await page.route("**/namespaces/lab/pools", (r) => {
    if (r.request().method() === "GET")
      return r.fulfill({ json: { available: true, items: [] } });
    writes.push(r.request().postDataJSON());
    return r.fulfill({ status: 201 });
  });
  await page.route("**/namespaces/other/pools", (r) =>
    r.fulfill({ json: { available: false, items: [] } }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "VM pools" }).click();
  await page.getByRole("button", { name: "New pool" }).click();
  await page.getByLabel("Pool name").fill("workers");
  await page.getByLabel("Container disk image").fill(samplePool.image);
  await page
    .getByRole("combobox", { name: "Guest architecture" })
    .selectOption("amd64");
  const placement = {
    node: "intel",
    expectedNodeUID: "node-id",
    architecture: "amd64",
    tolerations: [
      {
        key: "dedicated",
        value: "lab",
        effect: "NoSchedule",
        operator: "Equal",
      },
    ],
  };
  await page.route("**/placement/nodes/intel", (r) =>
    r.fulfill({ json: placement }),
  );
  await page.getByLabel(/Target node/).fill("intel");
  await page.getByRole("button", { name: "Review node" }).click();
  assert.equal(
    await page.getByRole("button", { name: "Review pool" }).isDisabled(),
    true,
  );
  await page.getByRole("checkbox", { name: /Use this node/ }).check();
  await page.getByRole("button", { name: "Review pool" }).click();
  await page.getByText("dedicated=lab · NoSchedule").waitFor();
  assert.equal(writes.length, 0);
  await page.getByRole("button", { name: "Create pool" }).click();
  await page.getByText(/Request accepted/).waitFor();
  assert.equal(writes[0].replicas, 0);
  assert.equal(writes[0].architecture, "amd64");
  assert.deepEqual(writes[0].placement, placement);
  await page.getByLabel("Pool namespace").fill("other");
  await page.getByText(/pool API is unavailable/).waitFor();
  assert.equal(await page.getByRole("button", { name: "New pool" }).count(), 0);
});
test("pool inspection stays read-only for operators", async (t) => {
  const { page } = await fixture(t);
  await access(page, "operator");
  await page.route("**/namespaces/lab/pools", (r) =>
    r.fulfill({ json: { available: true, items: [samplePool] } }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "VM pools" }).click();
  await page.getByRole("button", { name: /workers/ }).click();
  await page.getByText("workers-1", { exact: true }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Review scale" }).count(),
    0,
  );
});
test("migration cancellation binds the reviewed transfer and instance", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = [];
  await page.route("**/vms/pi-vm/runtime", (r) =>
    r.fulfill({
      json: {
        resourceVersion: "1",
        instanceUID: "live",
        instanceVersion: "2",
        node: "pi5",
        architecture: "arm64",
        targets: [],
        disks: [],
        volumeStatus: [],
        migration: {
          name: "move",
          uid: "move-id",
          resourceVersion: "3",
          phase: "Running",
          mode: "PreCopy",
          source: "pi5",
          target: "other-arm",
          started: "",
          active: true,
          cancelReason: "",
        },
      },
    }),
  );
  await page.route("**/vms/pi-vm/migration", (r) => {
    writes.push([r.request().method(), r.request().postDataJSON()]);
    return r.fulfill({ status: 202 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await vmTab(page, "Hardware");
  await page.getByText("Live operations", { exact: true }).click();
  await page.getByRole("button", { name: "Cancel migration" }).click();
  assert.equal(writes.length, 0);
  await page.getByRole("button", { name: "Request cancellation" }).click();
  await page
    .getByText(/Cancellation requested/)
    .first()
    .waitFor();
  assert.deepEqual(writes, [
    [
      "DELETE",
      {
        name: "move",
        uid: "move-id",
        resourceVersion: "3",
        instanceUID: "live",
      },
    ],
  ]);
});

for (const outcome of ["completed", "ready for retry", "replaced"]) {
  test(
    "interrupted upload checks identity before retry when " + outcome,
    async (t) => {
      const { page, calls } = await fixture(t);
      await page.setViewportSize({ width: 390, height: 844 });
      let transfers = 0;
      await page.route("**/uploads/live", (r) =>
        r.fulfill({
          json: {
            uid:
              transfers && outcome === "replaced"
                ? "replacement"
                : "disk-uploaded",
            phase:
              transfers > 1 || (transfers && outcome === "completed")
                ? "Succeeded"
                : "UploadReady",
            format: "ISO",
          },
        }),
      );
      await page.route("**/uploads/live/content", (r) => {
        transfers++;
        assert.equal(
          r.request().headers()["x-clusterdesk-disk-uid"],
          "disk-uploaded",
        );
        return transfers === 1 ? r.abort("failed") : r.fulfill({ status: 202 });
      });
      await page.goto(base + "/#/disks?namespace=lab");
      await page
        .getByRole("button", { name: "Upload image", exact: true })
        .click();
      await page.locator("input[type=file]").setInputFiles({
        name: "live.iso",
        mimeType: "application/octet-stream",
        buffer: Buffer.alloc(72),
      });
      await page.getByRole("button", { name: "Start upload" }).click();
      await page.getByText("Interrupted", { exact: true }).waitFor();
      const check = page.getByRole("button", { name: "Check disk status" });
      assert.equal(await check.count(), 1);
      await check.click();
      if (outcome === "replaced") {
        await page.getByText(/Disk identity changed/).waitFor();
        assert.equal(
          await page.getByRole("button", { name: "Retry entire file" }).count(),
          0,
        );
      } else {
        if (outcome === "ready for retry") {
          await page.getByText(/starts from the beginning/).waitFor();
          await page.setViewportSize({ width: 320, height: 844 });
          const footer = page.locator(".drawer footer");
          assert.ok(
            await footer.evaluate((el) => el.scrollWidth <= el.clientWidth),
          );
          assert.equal(transfers, 1);
          await page.getByRole("button", { name: "Retry entire file" }).click();
        }
        await page.getByRole("button", { name: "View ready disk" }).waitFor();
      }
      assert.equal(transfers, outcome === "ready for retry" ? 2 : 1);
      assert.equal(
        calls.filter((c) => c.path.endsWith("/uploads") && c.method === "POST")
          .length,
        1,
      );
    },
  );
}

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
  const page = await browser.newPage();
  t.after(() => page.close());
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

test("permission polling pauses when hidden or offline and checks once on resume", async (t) => {
  const { page } = await fixture(t);
  await page.clock.install();
  let calls = 0;
  await page.route("**/disks/root/management**", (r) => r.fulfill({ json: storageReview }));
  await page.route("**/lab/permissions/expand**", (r) => {
    calls++;
    return r.fulfill({ json: { allowed: true, state: "allowed", reason: "" } });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root", exact: true }).click();
  const expand = page.getByRole("button", { name: "Expand claim" });
  await expand.waitFor();
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(
    b => b.textContent.trim() === "Expand claim" && !b.disabled));
  assert.equal(calls, 1);
  const availability = (hidden, online) => page.evaluate(([hidden, online]) => {
    Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
    Object.defineProperty(navigator, "onLine", { configurable: true, value: online });
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event(online ? "online" : "offline"));
  }, [hidden, online]);
  await availability(true, true);
  await page.clock.fastForward(50000);
  await availability(false, false);
  await page.clock.fastForward(50000);
  assert.equal(calls, 1);
  const resumed = page.waitForResponse(r => r.url().includes("/lab/permissions/expand"));
  await availability(false, true);
  await resumed;
  assert.equal(calls, 2);
});

test("namespace and named claim permission gates expansion, distinguishes failure and refreshes", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 375, height: 740 });
  let requests = 0;
  await page.route("**/disks/root/management**", (r) =>
    r.fulfill({ json: storageReview }),
  );
  await page.route("**/lab/permissions/expand**", (r) => {
    const u = new URL(r.request().url());
    assert.equal(u.searchParams.get("name"), "root");
    if (++requests > 1 && requests <= 3)
      assert.equal(u.searchParams.get("refresh"), "1");
    if (requests === 1)
      return r.fulfill({
        json: {
          allowed: false,
          state: "denied",
          reason: "Kubernetes denies patch on persistentvolumeclaims in lab.",
        },
      });
    if (requests === 2) return r.fulfill({ status: 503 });
    return r.fulfill({ json: { allowed: true, state: "allowed", reason: "" } });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root", exact: true }).click();
  const expand = page.getByRole("button", { name: "Expand claim" });
  await page.getByText(/Kubernetes denies patch/).waitFor();
  assert.ok(await expand.isDisabled());
  assert.ok(await page.getByRole("button", { name: "Copy disk" }).isEnabled());
  if (process.env.DESK_SCREENSHOTS) {
    await expand.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: process.env.DESK_SCREENSHOTS + "/denied.png",
    });
  }
  await page.getByRole("button", { name: "Check again" }).click();
  await page.getByText(/Could not verify permission/).waitFor();
  assert.ok(await expand.isDisabled());
  await page.getByRole("button", { name: "Check again" }).click();
  await expand.click();
  await page.getByRole("button", { name: "Request expansion" }).waitFor();
});

test("module API access is on demand, scoped and refreshable on mobile", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  const checks = [];
  await page.route("**/modules/workloads/capabilities*", (route) => {
    const url = new URL(route.request().url());
    checks.push(url.searchParams);
    return route.fulfill({
      json: {
        module: "workloads",
        namespace: "lab",
        resources: [
          {
            group: "apps",
            version: "v1",
            resource: "deployments",
            kind: "Deployment",
            verb: "list",
            state: "allowed",
            reason: "",
          },
          {
            group: "",
            version: "v1",
            resource: "pods",
            kind: "Pod",
            verb: "list",
            state: checks.length === 1 ? "denied" : "allowed",
            reason: checks.length === 1 ? "Listing pods is denied." : "",
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/workloads?namespace=lab");
  const trigger = page.getByRole("button", { name: "API access", exact: true });
  await trigger.waitFor({ timeout: 3000 });
  assert.equal(checks.length, 0);
  await trigger.click();
  await page.getByText("Listing pods is denied.").waitFor();
  assert.equal(checks[0].get("namespace"), "lab");
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
  await page.getByRole("button", { name: "Check again", exact: true }).click();
  await page.getByText("Listing pods is denied.").waitFor({ state: "hidden" });
  assert.equal(checks.at(-1).get("refresh"), "1");
  await page.getByText("Can list", { exact: true }).nth(1).waitFor();
});

test("workload scaling sends the reviewed version and requires fresh review on conflict", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const item = {
    namespace: "lab",
    kind: "Deployment",
    name: "sample",
    uid: "original",
    status: "Ready",
    detail: "",
    fields: {},
  };
  await page.route("**/api/v1/modules/workloads*", (r) =>
    r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
  );
  let writes = [],
    reads = 0;
  await page.route("**/workloads/deployments/sample", (r) =>
    r.fulfill({
      json: {
        ...item,
        resourceVersion: String(++reads),
        actions: ["scale"],
        containers: [{ name: "main", image: "nginx" }],
        replicas: 1,
        revisions: [],
      },
    }),
  );
  await page.route("**/workloads/deployments/sample/actions", (r) => {
    writes.push(r.request().postDataJSON());
    return r.fulfill({ status: 409, json: { message: "Workload changed" } });
  });
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByRole("button", { name: "sample" }).click();
  await page.getByRole("button", { name: "Scale", exact: true }).click();
  await page.getByLabel(/Desired replicas/).fill("0");
  // The conflict message can render before the fresh review request completes.
  const refreshed = page.waitForResponse(
    (response) =>
      response.url().endsWith("/workloads/deployments/sample") &&
      response.request().method() === "GET" &&
      response.ok(),
  );
  await page.getByRole("button", { name: "Confirm scale" }).click();
  await page.getByText("Workload changed").waitFor();
  assert.deepEqual(writes, [
    {
      action: "scale",
      uid: "original",
      resourceVersion: "1",
      confirmName: "sample",
      replicas: 0,
    },
  ]);
  await refreshed;
  assert.equal(reads, 2);
});

test("managed Secret replacement hides values on review and binds the selected object", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const item = {
    name: "settings",
    uid: "a",
    resourceVersion: "8",
    status: "Managed",
    detail: "",
    actions: ["update", "delete"],
  };
  let sent;
  await page.route("**/management/secrets*", (r) => {
    if (r.request().method() === "POST") {
      sent = r.request().postDataJSON();
      return r.fulfill({
        status: 202,
        json: { name: item.name, uid: item.uid },
      });
    }
    return r.fulfill({ json: { canCreate: true, items: [item] } });
  });
  await page.goto(base + "/#/secrets?namespace=lab");
  await page.getByRole("button", { name: "settings", exact: true }).click();
  await page.getByRole("button", { name: "Replace keys" }).click();
  await page.getByLabel("Key 1", { exact: true }).fill("mode");
  await page.getByLabel("Value 1", { exact: true }).fill("fixture-value");
  await page.getByRole("button", { name: "Review change" }).click();
  assert.equal(await page.getByText("fixture-value").count(), 0);
  await page.getByLabel("Confirm name").fill("settings");
  await page.getByRole("button", { name: "Apply change" }).click();
  await page.getByText(/Change accepted/).waitFor();
  assert.equal(sent.uid, "a");
  assert.equal(sent.resourceVersion, "8");
  assert.deepEqual(sent.data, { mode: "fixture-value" });
});

test("table sorting survives reload, filters combine, and VM selections stay bound", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/vms?namespace=lab");
  const sort = page.getByRole("button", {
    name: "Sort by Virtual machine",
    exact: true,
  });
  await page.getByLabel("Select lab/pi-vm", { exact: true }).check();
  await sort.click();
  assert.equal(await page.locator('th[aria-sort="ascending"]').count(), 1);
  assert.equal(
    await page.locator("tbody .resource-name").first().innerText(),
    "debian-test",
  );
  assert(
    await page.getByLabel("Select lab/pi-vm", { exact: true }).isChecked(),
  );
  await sort.click();
  await page.reload();
  await page.locator('th[aria-sort="descending"]').waitFor();
  assert.equal(
    await page.locator("tbody .resource-name").first().innerText(),
    "pi-vm",
  );
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await page.getByLabel("Host architecture filter").selectOption("arm64");
  await page.getByLabel("Search resources").fill("running root");
  assert.equal(await page.locator("tbody tr").count(), 1);
  await page.getByLabel("Filter status").selectOption("Stopped");
  await page.getByText("No resources match these filters.").waitFor();
  await page.getByRole("button", { name: "Clear filters" }).click();
  assert.equal(await page.locator("tbody tr").count(), 2);
});
test("disk sizes sort by capacity and mobile retains all fields and ordering", async (t) => {
  const { page, disks } = await fixture(t);
  for (const [name, capacity] of [
    ["small", "512Mi"],
    ["large", "1Ti"],
    ["unknown", ""],
  ])
    disks.push({ ...disks[0], name, uid: name, capacity });
  await page.goto(base + "/#/disks?namespace=lab");
  await page
    .getByRole("button", { name: "Sort by Capacity", exact: true })
    .click();
  const names = () => page.locator("tbody .resource-name").allInnerTexts();
  assert.deepEqual(await names(), ["small", "root", "large", "unknown"]);
  await page.setViewportSize({ width: 320, height: 844 });
  const heights = await page
    .locator(".page-actions button")
    .evaluateAll((buttons) => buttons.map((button) => button.offsetHeight));
  assert.equal(new Set(heights).size, 1);
  assert.ok(heights[0] >= 44);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await page.getByLabel("Order disks").selectOption("capacity:desc");
  assert.deepEqual(await names(), ["large", "root", "small", "unknown"]);
  assert(
    await page
      .locator("tbody tr")
      .first()
      .getByText("longhorn", { exact: true })
      .isVisible(),
  );
  assert(
    await page
      .locator(".table-wrap")
      .evaluate((e) => e.scrollWidth <= e.clientWidth),
  );
});

test("dashboard sorts the entire host inventory before paging and keeps storage independent", async (t) => {
  const { page, nodes } = await fixture(t);
  for (let n = 1; n <= 12; n++)
    nodes.push({ ...nodes[0], name: "host-" + n, cpuUsedCores: n });
  await page.goto(base);
  const hosts = page.getByRole("table", { name: "dashboard hosts" });
  const cpu = hosts.getByRole("button", { name: "Sort by CPU", exact: true });
  await cpu.press("Enter");
  await cpu.press("Space");
  assert.equal(
    await hosts.locator("tbody .resource-name").first().innerText(),
    "host-12",
  );
  await page.getByLabel("Rows per page for dashboard hosts").selectOption("25");
  assert.equal(await hosts.locator("tbody tr").count(), 13);
  assert.equal(
    await hosts.locator("tbody .resource-name").last().innerText(),
    "pi5",
  );
  await page.getByLabel("Search dashboard hosts").fill("host-12");
  await page.getByLabel("Search storage classes").fill("missing");
  assert.equal(await hosts.locator("tbody tr").count(), 1);
  assert.equal(
    await page
      .getByRole("table", { name: "storage classes" })
      .locator("tbody tr")
      .count(),
    0,
  );
});
test("platform tables combine access and status filters and keep details on mobile", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const items = ["release-10", "release-2"].map((name, i) => ({
    name,
    uid: name,
    resourceVersion: "1",
    status: "Ready",
    chart: "podinfo",
    version: "6.9.2",
    detail: "",
    actions: i ? ["update"] : [],
  }));
  await page.route("**/management/helmreleases*", (r) =>
    r.fulfill({ json: { canCreate: true, items } }),
  );
  await page.goto(base + "/#/helmreleases?namespace=lab");
  await page.getByRole("button", { name: "Sort by Name", exact: true }).click();
  assert.equal(
    await page.locator("tbody .resource-name").first().innerText(),
    "release-2",
  );
  await page.getByLabel("Filter access").selectOption("Manage");
  await page.getByLabel("Filter status").selectOption("Ready");
  await page.getByLabel("Search Helm releases").fill("podinfo 6.9");
  await page.setViewportSize({ width: 375, height: 812 });
  assert.equal(await page.locator("tbody tr").count(), 1);
  await page.getByText("podinfo 6.9.2", { exact: true }).waitFor();
  assert(
    await page
      .locator(".table-wrap")
      .evaluate((el) => el.scrollWidth <= el.clientWidth),
  );
});

test("namespace directory opens a workspace and binds adoption and deletion to the reviewed object", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const item = {
    name: "lab-tools",
    uid: "uid1",
    resourceVersion: "7",
    status: "Active",
    detail: "Shared tools",
    owner: "Unclaimed",
    actions: ["adopt"],
    requestedBytes: 8589934592,
    vmCount: 1,
    podCount: 2,
    claimCount: 1,
    claims: [{ name: "media", requestedBytes: 8589934592, reclaim: "Delete" }],
  };
  let writes = [];
  await page.route("**/managed-namespaces*", (r) => {
    if (r.request().method() === "POST") {
      writes.push(r.request().postDataJSON());
      if (writes.length === 1)
        Object.assign(item, {
          owner: "Cluster Desk",
          actions: ["update", "delete"],
          resourceVersion: "8",
          reviewToken: "fresh",
        });
      return r.fulfill({
        status: 202,
        json: { name: item.name, uid: item.uid },
      });
    }
    return r.fulfill({
      json: { canCreate: true, items: writes.length > 1 ? [] : [item] },
    });
  });
  await page.goto(base + "/#/namespaces");
  await page.getByRole("link", { name: "lab-tools", exact: true }).click();
  await page
    .getByText("Volume reclaim policy · Delete", { exact: true })
    .waitFor();
  await page.getByRole("button", { name: "Review adoption" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Confirm namespace name").fill(item.name);
  const adopt = dialog.getByRole("button", { name: "Adopt namespace" });
  assert(await adopt.isDisabled());
  await dialog.getByRole("checkbox").check();
  await adopt.click();
  await page.getByRole("button", { name: "Delete namespace" }).click();
  const remove = dialog.getByRole("button", { name: "Delete namespace" });
  assert(await remove.isDisabled());
  await dialog.getByLabel("Confirm namespace name").fill(item.name);
  await remove.click();
  await page.getByText(/lab-tools has been removed/).waitFor();
  assert.equal(writes.length, 2);
  assert.equal(writes[0].acknowledgeOwnership, true);
  assert.equal(writes[0].uid, "uid1");
  assert.equal(writes[1].resourceVersion, "8");
  assert.equal(writes[1].reviewToken, "fresh");
});
test("namespace creation keeps workload enrolment separate and protected namespaces read only", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  let writes = [];
  const items = [
    {
      name: "kube-system",
      uid: "sys",
      resourceVersion: "1",
      owner: "Protected",
      reason: "Platform namespace",
      detail: "",
      status: "Active",
      actions: [],
    },
  ];
  await page.route("**/managed-namespaces*", (r) => {
    if (r.request().method() === "POST") {
      const v = r.request().postDataJSON();
      writes.push(v);
      items.push({
        ...items[0],
        name: v.name,
        uid: "new",
        owner: "Cluster Desk",
        reason: "",
        actions: ["update"],
      });
      return r.fulfill({ status: 202, json: { name: v.name, uid: "new" } });
    }
    const name = new URL(r.request().url()).searchParams.get("name");
    return r.fulfill({
      json: {
        canCreate: true,
        items: items.filter((i) => !name || name === i.name),
      },
    });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/namespaces");
  await page.getByRole("link", { name: "kube-system", exact: true }).click();
  await page.getByText("Platform namespace").waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Delete namespace" }).count(),
    0,
  );
  await page.getByRole("link", { name: "All namespaces", exact: true }).click();
  await page.getByRole("button", { name: "Create namespace" }).click();
  const d = page.getByRole("dialog"),
    save = d.getByRole("button", { name: "Create namespace" });
  await d.getByLabel("Namespace name").fill("Bad Name");
  assert(await save.isDisabled());
  await d.getByLabel("Namespace name").fill("media");
  await save.click();
  await page.getByRole("button", { name: "Review Flux enrolment" }).click();
  await d.getByRole("link", { name: "Download request" }).waitFor();
  assert.equal(writes.length, 1);
  assert.equal(writes[0].name, "media");
  assert(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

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

test("namespace picker scales to 500 names and keeps view filtering separate from grants", async (t) => {
  const { page } = await fixture(t);
  const names = Array.from(
    { length: 500 },
    (_, i) => "team-" + String(i).padStart(3, "0"),
  );
  await access(page, "administrator", names.slice(0, 250));
  await page.route("**/api/v1/managed-namespaces?view=scope", (route) =>
    route.fulfill({ json: { items: names.map((name) => ({ name })) } }),
  );
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "All namespaces" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("team-000", { exact: true }).waitFor();
  assert.equal(
    await page.getByText("Managed namespaces", { exact: true }).count(),
    0,
  );
  assert.ok((await dialog.locator(".ns-option").count()) <= 9);
  await dialog.getByRole("button", { name: "Managed only" }).click();
  const search = dialog.getByRole("searchbox");
  await search.fill("team-499");
  await dialog.getByText("No matching namespaces").waitFor();
  await dialog.getByRole("button", { name: "All", exact: true }).click();
  await search.press("Enter");
  await page.waitForURL(/namespace=team-499/);
  await page.getByText(/Read-only in team-499/).waitFor();
  await page.getByRole("button", { name: "team-499", exact: true }).click();
  await dialog.getByRole("button", { name: "All namespaces" }).click();
  await page.waitForURL(/#\/vms$/);
});

test("cluster administrator can select a newly created namespace on mobile", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        role: "administrator",
        allNamespaceAdmin: true,
      },
    }),
  );
  await page.route("**/api/v1/managed-namespaces?view=scope", (route) =>
    route.fulfill({
      json: { items: [{ name: "new-team" }, { name: "a".repeat(63) }] },
    }),
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "All namespaces" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("Cluster-wide administration").waitFor();
  assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
  await dialog.getByRole("button", { name: "new-team", exact: true }).click();
  await page.waitForURL(/namespace=new-team/);
  await page.getByRole("button", { name: "Create VM" }).click();
  assert.equal(
    await page.getByLabel("Namespace", { exact: true }).inputValue(),
    "new-team",
  );
  assert.ok(await page.getByLabel("Namespace", { exact: true }).isDisabled());
  await dialog.getByText(/Change scope in the top bar/).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Browse namespaces" }).count(),
    0,
  );
  await page.keyboard.press("Escape");
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "Create VM" }).click();
  await page.getByRole("button", { name: "Browse namespaces" }).click();
  const longName = page.getByRole("option", { name: "a".repeat(63) });
  await longName.waitFor();
  assert.ok(await dialog.evaluate((e) => e.scrollWidth <= e.clientWidth));
  await longName.click();
  const field = page.getByLabel("Namespace", { exact: true });
  assert.equal(await field.inputValue(), "a".repeat(63));
  await page.route("**/managed-namespaces?view=scope", (r) =>
    r.fulfill({ status: 403, json: { message: "Forbidden" } }),
  );
  await field.click();
  await dialog.getByText(/Namespace list unavailable/).waitFor();
  await field.fill("known-team");
  await field.press("Tab");
  assert.equal(await field.inputValue(), "known-team");
});

test("platform pages use the shared namespace, including restricted scopes and browser history", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator", ["lab"]);
  await page.route("**/api/v1/managed-namespaces?view=scope", (r) =>
    r.fulfill({ json: { items: [{ name: "lab" }, { name: "other" }] } }),
  );
  const reads = [];
  await page.route("**/management/*", (r) => {
    reads.push(new URL(r.request().url()).pathname);
    return r.fulfill({ json: { items: [], canCreate: true } });
  });
  await page.goto(base + "/#/configmaps");
  const choose = page.getByRole("button", { name: "Choose namespace" });
  await choose.waitFor();
  assert.deepEqual(reads, []);
  await choose.click();
  await page.getByRole("dialog").getByText("lab", { exact: true }).click();
  await page.getByText("No ConfigMaps in this scope.").waitFor();
  assert.equal(await page.locator("main table").count(), 0);
  await page.locator(".page-actions").getByText("Create ConfigMap").waitFor();
  await page.getByRole("link", { name: "Secrets", exact: true }).click();
  await page.getByText("No Secrets in this scope.").waitFor();
  await page.locator("header.topbar .scope").click();
  await page.getByRole("dialog").getByText("other", { exact: true }).click();
  await page.getByText("Management unavailable in this namespace").waitFor();
  assert.equal(await page.getByText("Create Secret").count(), 0);
  assert.ok(reads.length >= 2 && reads.every((p) => p.includes("/lab/")));
  await page.goBack();
  await page.getByText("No Secrets in this scope.").waitFor();
});
test("activity keeps unclassified operations accurate and the original route searchable", async (t) => {
  const { page } = await fixture(t);
  const action = "POST /api/v1/managed-namespaces";
  await page.route("**/api/v1/activity?limit=100", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            time: "2026-12-03T00:00:00Z",
            actor: "operator",
            resource: "lab",
            action,
            requestId: "id-1",
            status: 403,
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/activity");
  await page.getByLabel("Search activity").fill(action);
  await page.getByText("Namespace request", { exact: true }).waitFor();
  assert.equal(
    await page.getByText(action, { exact: true }).isVisible(),
    false,
  );
  await page.getByText("Request details").click();
  await page.getByText(action, { exact: true }).waitFor();
});

test("large filters are searchable and long workload details stay available on desktop and mobile", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const items = Array.from({ length: 180 }, (_, i) => ({
    namespace: "production",
    name: "payments-worker-" + i,
    kind: "Deployment",
    status: "Condition " + i,
    detail:
      "Containers compute · Node worker-06 · Owner " +
      "reconciliation-controller-".repeat(6) +
      i,
    fields: {},
  }));
  await page.route("**/api/v1/modules/workloads*", (r) =>
    r.fulfill({ json: { module: "workloads", warnings: [], items } }),
  );
  await page.goto(base + "/#/workloads");
  const trigger = page.getByRole("button", { name: /Filter status,/ });
  await trigger.waitFor();
  const kind = page.locator(".resource-kind").first();
  assert.ok(
    await kind.evaluate(
      (el) =>
        el.clientHeight <= parseFloat(getComputedStyle(el).lineHeight) * 1.1,
    ),
  );
  await page.setViewportSize({ width: 375, height: 812 });
  await page.getByRole("button", { name: /^Filters/ }).click();
  await trigger.click();
  const drawer = page.getByRole("dialog");
  assert.equal(await drawer.locator(".ns-option").count(), 11);
  await drawer.getByRole("searchbox").fill("Condition 179");
  await drawer.getByRole("searchbox").press("Enter");
  await page.waitForURL(/status=Condition\+179/);
  await page.reload();
  await page.getByRole("button", { name: "payments-worker-179" }).click();
  await page.getByRole("article").getByText(items[179].detail, { exact: true }).waitFor();
  assert.ok(await page.getByRole("article").evaluate((el) => el.scrollWidth <= el.clientWidth));
  await page.getByRole("link",{name:"Back to Workloads"}).click();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.getByRole("button", { name: /^Filters/ }).click();
  await trigger.click();
  await drawer.getByText("All statuses", { exact: true }).click();
  await trigger.focus();
  await page.locator(".grid-foot [role=status]").filter({ hasText: /of 180$/ }).waitFor();
  await page.locator(".pager").getByRole("button", { name: "Next" }).click();
  await page.getByText(/Page 2 of /).waitFor();
});

test("cluster-wide directory omits redundant grants and the sidebar keeps account controls reachable", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        role: "administrator",
        username: "operator",
        allNamespaceAdmin: true,
      },
    }),
  );
  await page.route("**/api/v1/managed-namespaces", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            name: "finance",
            uid: "1",
            status: "Active",
            actions: [],
            owner: "Unclaimed",
          },
        ],
      },
    }),
  );
  await page.setViewportSize({ width: 1024, height: 600 });
  await page.goto(base + "/#/namespaces");
  await page.getByRole("link", { name: "finance" }).waitFor();
  assert.equal(await page.getByText("Kubernetes RBAC").count(), 0);
  assert.equal(await page.getByLabel("Workload access").count(), 0);
  await page.locator("nav").getByRole("link").last().focus();
  assert.ok(
    await page
      .locator(".sidebar-foot")
      .evaluate((el) => el.getBoundingClientRect().bottom <= innerHeight),
  );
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

async function networkFixture(t, role = "administrator") {
  const { page } = await fixture(t);
  await access(page, role);
  const issuer = {
    kind: "Issuer",
    name: "private",
    namespace: "lab",
    group: "cert-manager.io",
  };
  const issuerStatus = { reference: issuer, state: "ready" };
  const certificate = {
    name: "leaf",
    namespace: "lab",
    uid: "cert-id",
    status: "ready",
    issuer,
    issuerStatus,
    conditions: [],
    source: "clusterDesk",
    renewal: "scheduled",
    secretName: "tls-leaf",
    dnsNames: ["web.example.test"],
  };
  const ingress = {
    name: "front",
    namespace: "lab",
    uid: "route-id",
    version: "5",
    className: "traefik",
    managed: true,
    withdrawing: false,
    addresses: [],
    certificate: "leaf",
    tls: [{ hosts: certificate.dnsNames, secret: certificate.secretName }],
    rules: [
      {
        host: certificate.dnsNames[0],
        path: "/",
        pathType: "Prefix",
        service: "web",
        port: 80,
        portName: "",
        diagnostic: "2 / 2 endpoints ready",
      },
    ],
  };
  const writes = [];
  const reply = (path, json) =>
    page.route("**/api/v1/" + path, (r) => r.fulfill({ json }));
  await reply("capabilities*", {
    modules: ["workloads", "certificates"],
    features: ["workloads", "certificates"],
  });
  await reply("certificates?*", { state: "available", items: [] });
  await reply("ingresses?*", { items: [ingress] });
  const ns = "namespaces/lab/";
  await reply(ns + "certificate-issuers", {
    issuers: { state: "available", items: [issuerStatus] },
    clusterIssuers: { state: "denied", items: [] },
  });
  await reply(ns + "certificates/leaf", certificate);
  await reply(ns + "pki/certificates/*/trace?*", { items: [], warnings: [] });
  await reply(ns + "ingresses/front", ingress);
  await reply(ns + "ingress-options", {
    classes: [
      {
        name: "traefik",
        default: true,
        controller: "traefik.io/ingress-controller",
      },
    ],
    services: [{ name: "web", ports: [{ name: "http", port: 80 }] }],
    warnings: [],
    certificateEnabled: true,
  });
  for (const resource of ["certificates", "ingresses"]) {
    await page.route("**/api/v1/" + ns + resource, (r) => {
      const body = r.request().postDataJSON();
      writes.push({
        body,
        header: r.request().headers()["x-clusterdesk-request"],
      });
      const reviewed = !!(body.token || body.confirm);
      const receipt = {
        token: "review-" + resource,
        expires: Math.floor(Date.now() / 1000) + 180,
      };
      return resource === "certificates"
        ? r.fulfill({
            status: reviewed ? 202 : 200,
            json: {
              ...receipt,
              certificate,
              state: reviewed ? "accepted" : "review",
            },
          })
        : r.fulfill({
            json: { ...receipt, ingress, warnings: [], applied: reviewed },
          });
    });
  }
  return { page, writes, reply, certificate, ingress };
}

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

function sampleService() {
  return {
    namespace: "lab",
    name: "web",
    uid: "one",
    version: "1",
    type: "ClusterIP",
    clusterIP: "10.1.1.1",
    addresses: [],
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
    traffic: "",
    selector: {},
    labels: {},
    note: "",
    manifest: "",
    events: [],
    warnings: [],
    backends: [],
  };
}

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

async function storageFixture(
  t,
  role = "administrator",
  clusterWritable = true,
) {
  const { page } = await fixture(t);
  const reply = (path, json) =>
    page.route("**/api/v1/" + path, (r) => r.fulfill({ json }));
  await reply("session", {
    mode: "managed",
    authenticated: true,
    role,
    writable: role !== "viewer",
    writeNamespaces: ["lab"],
    storageClusterAdmin: clusterWritable && role === "administrator",
  });
  await reply("capabilities*", {
    modules: ["workloads"],
    features: ["workloads"],
  });
  return { page, reply };
}

test("Longhorn searches 500 volumes, follows identity and loads history only on demand", async (t) => {
  const { page, reply } = await storageFixture(t);
  const volume = {
    name: "pvc-" + "b".repeat(58),
    uid: "live",
    attachment: "attached",
    health: "healthy",
    namespace: "lab",
    claim: "site",
    pv: "pv-site",
    provisionedBytes: 2147483648,
    actualBytes: 123456,
    desiredReplicas: 1,
    node: "arm",
    dataEngine: "v1",
    schedulable: true,
  };
  await reply("storage/longhorn?*", {
    state: "available",
    items: Array.from({ length: 500 }, (_, i) =>
      i === 499 ? volume : { ...volume, uid: String(i), name: "pvc-" + i },
    ),
    capacity: { state: "denied", disks: [] },
  });
  const path = "storage/longhorn/" + volume.name;
  await reply(path + "?*", {
    volume,
    bindingState: "bound",
    replicaState: "available",
    replicas: [
      {
        name: "site-replica",
        node: "arm",
        disk: "ssd",
        state: "running",
        health: "healthy",
      },
    ],
    backupState: "available",
    backups: [],
    metricsAllowed: true,
  });
  const queries = [];
  await page.route("**/api/v1/" + path + "/metrics?*", (r) => {
    const q = new URL(r.request().url()).searchParams;
    queries.push(q);
    const start = "2026-01-01T00:00:00Z",
      end = "2026-01-01T01:00:00Z";
    return r.fulfill({
      json: {
        state: "available",
        window: q.get("window"),
        start,
        end,
        stepSeconds: 15,
        series: [
          "readIops",
          "writeIops",
          "readThroughput",
          "writeThroughput",
          "readLatency",
          "writeLatency",
        ].map((metric) => ({
          metric,
          node: "arm",
          samples: [
            { timestamp: start, value: 0 },
            { timestamp: end, value: 100 },
          ],
        })),
      },
    });
  });
  await page.goto(base + "/#/longhorn?namespace=lab");
  const search = page.getByLabel("Search Longhorn volumes");
  await search.fill(volume.name);
  const link = page.getByRole("link", { name: volume.name, exact: true });
  await link.focus();
  await link.press("Enter");
  await page.getByText("site-replica", { exact: true }).first().waitFor();
  assert.equal(queries.length, 0);
  await page.getByRole("button", { name: "Load I/O history" }).click();
  await page
    .getByText(/IOPS \(ops\/s\)/)
    .first()
    .waitFor();
  assert.equal(queries[0].get("uid"), volume.uid);
  assert.equal(queries[0].get("namespace"), "lab");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.getByRole("link", { name: "Back to Longhorn" }).click();
  assert.equal(await search.inputValue(), volume.name);
});

test("storage remains accessible without optional Longhorn and snapshot APIs", async (t) => {
  const { page, reply } = await storageFixture(t, "viewer", false);
  await reply("storage/longhorn?*", {
    state: "missing",
    items: [],
    message: "Longhorn is not installed",
    capacity: { state: "missing", disks: [] },
  });
  await reply("storage/snapshots?*", {
    state: "missing",
    items: [],
    message: "Snapshot API unavailable",
  });
  await reply("storage/snapshot-classes*", {
    state: "missing",
    items: [],
    message: "Snapshot API unavailable",
  });
  const unrelated = [];
  page.on("request", (r) => {
    if (/\/api\/v1\/(inventory|events|modules\/)/.test(r.url()))
      unrelated.push(r.url());
  });
  await page.goto(base + "/#/longhorn?namespace=lab");
  await page.getByText("Longhorn is not installed").first().waitFor();
  await page
    .getByRole("link", { name: "Volume snapshots", exact: true })
    .click();
  await page
    .getByText(/Snapshot API unavailable/)
    .first()
    .waitFor();
  assert.equal(
    await page
      .getByRole("button", { name: /New snapshot|Create backup/ })
      .count(),
    0,
  );
  assert.deepEqual(unrelated, []);
});

test("storage distinguishes one known attachment from incomplete consumer evidence", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("namespaces/lab/storage/claims/records", {
    claim: {
      name: "records",
      namespace: "lab",
      uid: "records-id",
      phase: "Bound",
      requested: "2Gi",
      capacity: "2Gi",
      accessModes: ["ReadWriteOnce"],
      volumeMode: "Filesystem",
      managed: true,
    },
    bindingState: "bound",
    classState: "missing",
    eventsState: "available",
    observations: [],
    conditions: [],
    consumers: { state: "partial", items: [] },
    attachments: {
      state: "available",
      items: [
        {
          name: "attach-1",
          node: "worker-1",
          attacher: "driver-a",
          attached: true,
          deleting: true,
        },
      ],
    },
  });
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(base + "/#/storage?namespace=lab&scope=lab&claim=records");
  await page.getByText(/Consumers · Showing a partial inventory/).waitFor();
  await page.getByText("No consumers in the results read so far.").waitFor();
  for (const value of ["attach-1", "worker-1", "driver-a", "Removing"])
    await page.getByText(value, { exact: true }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Delete claim" }).count(),
    0,
  );
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("storage follows a claim through reviewed capture and restore at phone width", async (t) => {
  const { page, reply } = await storageFixture(t);
  const driver = "driver.longhorn.io",
    ns = "lab",
    root = "namespaces/lab/storage/";
  const claim = {
    name: "data",
    namespace: ns,
    uid: "claim-id",
    phase: "Bound",
    storageClass: "ssd",
    requested: "2Gi",
    capacity: "2Gi",
    accessModes: ["ReadWriteOnce"],
    volumeMode: "Filesystem",
    managed: true,
  };
  const sc = {
    name: "ssd",
    uid: "class-id",
    provisioner: driver,
    allowExpansion: true,
    reclaimPolicy: "Delete",
  };
  const list = (items) => ({ state: "available", items });
  const snap = {
    namespace: ns,
    name: "safe",
    uid: "snapshot-id",
    sourceClaim: "data",
    snapshotClass: "local",
    status: "ready",
    restoreSize: "2Gi",
    driver,
    kind: "snapshot",
    retentionPolicy: "Delete",
    volumeMode: "Filesystem",
    binding: "verified",
    managed: true,
    restorable: true,
    deletable: true,
  };
  await reply("storage/claims?*", list([claim]));
  await reply("storage/classes*", list([sc]));
  await reply("storage/snapshots?*", list([]));
  await reply(
    "storage/snapshot-classes*",
    list([
      { name: "local", driver, kind: "snapshot", retentionPolicy: "Delete" },
    ]),
  );
  for (const name of ["data", "copy"])
    await reply(root + "claims/" + name, {
      claim: { ...claim, name },
      bindingState: "bound",
      volume: { name: "pv", driver, reclaimPolicy: "Delete" },
      storageClass: sc,
      classState: "available",
      eventsState: "available",
      observations: [],
      conditions: [],
      consumers: list([]),
      attachments: list([]),
    });
  await reply(root + "snapshots/safe", snap);
  const requests = [];
  await page.route("**/api/v1/" + root + "snapshots", (r) => {
    const body = r.request().postDataJSON();
    requests.push(body);
    return r.fulfill({
      json: {
        ...snap,
        ...body,
        name: body.destinationClaim || body.name,
        state: body.confirm ? "accepted" : "review",
        token: "review-token",
        expires: 2000000000,
      },
    });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/storage?namespace=lab&scope=lab&claim=data");
  await page.getByRole("link", { name: "Create snapshot", exact: true }).waitFor();
  assert.equal(await page.locator("main h1").innerText(), "data");
  assert.equal(await page.locator(".storage-detail .resource-grid").count(), 0);
  await page.getByText("No consumers or active references found.").waitFor();
  const button = (name) => page.getByRole("button", { name, exact: true });
  await page
    .getByRole("link", { name: "Create snapshot", exact: true })
    .click();
  await page.getByLabel("Snapshot name").fill("safe");
  await page.getByLabel(/^Snapshot class/).selectOption("local");
  await button("Review snapshot").click();
  await page.getByLabel("Confirm name").fill("wrong");
  assert.ok(await button("Create snapshot").isDisabled());
  await page.getByLabel("Confirm name").fill("safe");
  await button("Create snapshot").click();
  const back = await page
    .getByRole("link", { name: "Back to Volume snapshots" })
    .getAttribute("href");
  assert.equal(new URLSearchParams(back.split("?")[1]).get("claim"), "data");
  await button("Restore to new claim").click();
  await page.getByLabel("New claim name").fill("copy");
  await page.getByLabel(/^Storage class/).fill("ssd");
  await page.getByLabel(/^Requested storage/).fill("2Gi");
  await button("Review restore").click();
  await page.getByLabel("Confirm name").fill("copy");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Restore to new claim" })
    .click();
  await page.getByRole("link", { name: "View restored claim copy" }).click();
  await page.getByRole("heading", { name: "copy", exact: true }).waitFor();
  assert.match(page.url(), /namespace=lab/);
  assert.deepEqual(
    requests.map((v) => [v.operation, v.confirm?.name, v.confirm?.token]),
    [
      ["snapshot", undefined, undefined],
      ["snapshot", "safe", "review-token"],
      ["restore", undefined, undefined],
      ["restore", "copy", "review-token"],
    ],
  );
  assert.equal(requests[0].sourceClaimUid, claim.uid);
  assert.equal(requests[2].snapshotUid, snap.uid);
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("storage keeps class writes separate from namespace administration", async (t) => {
  const { page, reply } = await storageFixture(t, "administrator", false);
  await reply("storage/classes*", {
    state: "available",
    items: [
      {
        name: "ssd",
        uid: "class-id",
        provisioner: "driver.longhorn.io",
        reclaimPolicy: "Delete",
        bindingMode: "Immediate",
      },
    ],
  });
  await reply("storage/claims?*", { state: "available", items: [] });
  await page.goto(base + "/#/storage?namespace=lab&view=classes");
  await page.getByRole("link", { name: "ssd", exact: true }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: /New StorageClass/i }).count(),
    0,
  );
  await page.getByRole("link", { name: "Claims", exact: true }).click();
  await page.getByRole("button", { name: "New claim" }).waitFor();
});

test("operations navigation respects the Workloads feature and proxy boundary", async (t) => {
  const { page, reply } = await storageFixture(t, "viewer", false);
  await reply("session", {
    mode: "proxy-viewer",
    authenticated: true,
    role: "viewer",
    writable: false,
  });
  const reads = [];
  page.on("request", (r) => {
    if (r.url().includes("/api/v1/operations/")) reads.push(r.url());
  });
  await page.goto(base + "/#/diagnostics");
  await page
    .getByText(/Enable Workloads in a full console session/)
    .waitFor({ timeout: 4000 });
  for (const name of ["Scheduling and events", "Quotas and limits", "Rollouts"])
    assert.equal(
      await page.getByRole("link", { name, exact: true }).count(),
      0,
    );
  assert.deepEqual(reads, []);
});

const opsNode = {
  name: "arm-499",
  uid: "node-id",
  architecture: "arm64",
  ready: "Ready",
  unschedulable: false,
};
const opsDetail = {
  node: opsNode,
  conditions: [],
  taints: [],
  capacity: [],
  podsState: "available",
  podCoverage: "cluster",
  pods: [],
  budgetsState: "available",
};
const opButton = (p, name) => p.getByRole("button", { name, exact: true });
test("operations searches large node inventories and requires a fresh typed review after conflict", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("session", {
    mode: "managed",
    authenticated: true,
    role: "administrator",
    writable: true,
    nodeMaintenance: true,
  });
  await reply("operations/nodes", {
    state: "available",
    items: Array.from({ length: 500 }, (_, i) => ({
      ...opsNode,
      name: "arm-" + i,
      uid: i === 499 ? opsNode.uid : "n" + i,
    })),
  });
  await reply("operations/nodes/arm-499*", opsDetail);
  const writes = [];
  await page.route("**/operations/node-scheduling", (r) => {
    const body = r.request().postDataJSON();
    writes.push(body);
    return body.confirm
      ? r.fulfill({
          status: 409,
          json: { message: "Node changed. Review again." },
        })
      : r.fulfill({
          json: {
            state: "review",
            name: opsNode.name,
            operation: "cordon",
            impact: "Existing pods stay in place.",
            token: "reviewed",
            expires: Math.floor(Date.now() / 1000) + 300,
          },
        });
  });
  await page.goto(base + "/#/diagnostics?view=nodes");
  await page.getByLabel(/Search nodes/i).fill("arm-499");
  await page.getByRole("link", { name: "arm-499", exact: true }).press("Enter");
  await opButton(page, "Cordon node").click();
  await opButton(page, "Review change").click();
  const input = page.getByLabel("Type arm-499 to confirm");
  await input.waitFor();
  assert.equal(await input.evaluate((e) => e === document.activeElement), true);
  await input.press("Escape");
  await input.waitFor({ state: "hidden" });
  assert.equal(writes.length, 1);
  await opButton(page, "Cordon node").click();
  await opButton(page, "Review change").click();
  await input.fill("wrong");
  assert.equal(
    await opButton(page.getByRole("dialog"), "Cordon node").isDisabled(),
    true,
  );
  await input.fill("arm-499");
  await input.press("Enter");
  await page.getByText(/Node changed. Review again/).waitFor();
  assert.equal(writes[2].targetUid, opsNode.uid);
  assert.equal(writes[2].confirm.token, "reviewed");
  await opButton(page, "Review change").waitFor();
  assert.equal(await input.count(), 0);
});

test("operations exposes scheduling evidence on phones without maintenance grants", async (t) => {
  const { page, reply } = await storageFixture(t, "viewer", false);
  await page.setViewportSize({ width: 390, height: 844 });
  await reply("operations/pods/queued*", {
    pod: {
      name: "queued",
      uid: "p",
      namespace: "lab",
      phase: "Pending",
      scheduling: "Unschedulable",
    },
    conditions: [],
    requests: [],
    findings: [],
    nodesState: "available",
    capacityState: "available",
    podCoverage: "cluster",
    candidates: [
      {
        node: opsNode.name,
        uid: opsNode.uid,
        architecture: "arm64",
        findings: [
          {
            code: "insufficient-cpu",
            state: "blocker",
            message: "CPU requests exceed available capacity.",
            nextStep: "Inspect requests.",
          },
        ],
      },
    ],
    eventsState: "denied",
    events: [],
  });
  await reply("operations/nodes/arm-499*", opsDetail);
  await page.goto(base + "/#/diagnostics?view=pods&scope=lab&pod=queued&uid=p");
  await page
    .getByText(/CPU requests exceed/)
    .first()
    .waitFor();
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
  await page
    .getByRole("link", { name: opsNode.name, exact: true })
    .first()
    .click();
  await page.getByText("Eviction impact", { exact: true }).first().waitFor();
  assert.equal(await opButton(page, "Cordon node").count(), 0);
});

test("operations rolls back only the selected revision after admission and typed confirmation", async (t) => {
  const { page, reply } = await storageFixture(t);
  const workload = {
    namespace: "lab",
    kind: "Deployment",
    name: "web",
    uid: "deployment-id",
    health: "Failed",
    strategy: "RollingUpdate",
    desired: 1,
    updated: 1,
    ready: 0,
    available: 0,
    generation: 2,
    observedGeneration: 2,
  };
  await reply("operations/rollouts/lab/Deployment/web*", {
    workload,
    historyState: "available",
    podState: "available",
    revisions: [
      {
        name: "web-old",
        uid: "rs-id",
        resourceVersion: "17",
        revision: "1",
        ready: 0,
        current: false,
        rollback: true,
      },
    ],
    pods: [
      {
        name: "web-0",
        uid: "original-pod",
        phase: "Pending",
        signal: "Unschedulable",
        restarts: 0,
      },
    ],
    restart: true,
    rollback: true,
    actionsReason: "",
    condition: "Progress deadline exceeded",
  });
  const writes = [];
  let release;
  const pending = new Promise((resolve) => { release = resolve; });
  await page.route(
    "**/namespaces/lab/operations/rollouts/Deployment/web",
    async (r) => {
      const body = r.request().postDataJSON();
      writes.push(body);
      if (body.confirm) await pending;
      const result = {
        ...workload,
        operation: "rollback",
        impact: ["Restore the selected Pod template."],
      };
      return body.confirm
        ? r.fulfill({ status: 202, json: { ...result, state: "accepted" } })
        : r.fulfill({
            json: {
              ...result,
              state: "review",
              token: "signed",
              expires: Math.floor(Date.now() / 1000) + 300,
            },
          });
    },
  );
  await page.goto(base + "/#/rollouts?scope=lab&kind=Deployment&workload=web");
  await page.getByText("Progress deadline exceeded").waitFor();
  assert.equal(await page.locator("main h1").innerText(), "web");
  await page.getByText("Unschedulable", { exact: true }).waitFor();
  assert.equal(await page.getByRole("link", { name: "All rollouts", exact: true }).count(), 0);
  await page.getByRole("link", { name: "Problem Pods", exact: true }).click();
  const placement = await page
    .getByRole("link", { name: "web-0", exact: true })
    .getAttribute("href");
  for (const [label, pageName] of [
    ["Logs", "logs"],
    ["History", "monitoring"],
  ]) {
    const href = await page
      .getByRole("link", { name: label + " for web-0", exact: true })
      .getAttribute("href");
    const [path, query] = href.split("?");
    assert.equal(path, "#/" + pageName);
    assert.deepEqual(Object.fromEntries(new URLSearchParams(query)), {
      scope: "lab",
      pod: "web-0",
      uid: "original-pod",
    });
  }
  assert.equal(
    new URLSearchParams(placement.split("?")[1]).get("uid"),
    "original-pod",
  );
  await page.getByRole("link", { name: "Revision history" }).click();
  await opButton(page, "Review rollback to revision 1").click();
  await opButton(page, "Run admission review").click();
  await page.getByLabel("Type web to confirm").fill("web");
  assert.deepEqual(writes, [
    {
      operation: "rollback",
      targetUid: "deployment-id",
      revisionName: "web-old",
      revisionUid: "rs-id",
      revisionVersion: "17",
      targetGeneration: 2,
    },
  ]);
  await opButton(page, "Confirm rollback").click();
  const dialog = page.getByRole("dialog");
  try {
    await page.getByText("Applying…").waitFor();
    await page.keyboard.press("Escape");
    assert.ok(await dialog.isVisible(), "Tracking must survive Escape after confirmation");
    assert.ok(await dialog.getByRole("button", { name: "Cancel" }).isDisabled());
    assert.ok(await dialog.getByRole("button", { name: "Close drawer" }).isDisabled());
  } finally {
    release();
  }
  await page.getByText(/Kubernetes accepted the rollback/).waitFor();
  assert.equal(writes.length, 2);
  assert.equal(await page.locator("main h1").innerText(), "web");
  assert.match(await page.locator("main .resource-subtitle").innerText(), /lab/);
  assert.equal(writes[1].confirm.token, "signed");
  assert.equal(writes[1].revisionUid, "rs-id");
});

test("operations reviews a namespace quota before applying and handles denied peers", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("operations/limits*", {
    quotaState: "available",
    limitRangeState: "denied",
    items: [],
    writable: true,
  });
  const writes = [];
  await page.route("**/namespaces/lab/operations/limits/change", (route) => {
    const body = route.request().postDataJSON();
    writes.push(body);
    const reviewed = {
      ...body,
      namespace: "lab",
      impact: ["Future pod admissions are limited."],
      previous: [],
    };
    return body.confirm
      ? route.fulfill({ status: 202, json: { ...reviewed, state: "accepted" } })
      : route.fulfill({
          json: {
            ...reviewed,
            state: "review",
            token: "review-token",
            expires: Math.floor(Date.now() / 1000) + 300,
          },
        });
  });
  await page.goto(base + "/#/limits?scope=lab");
  await opButton(page, "Create policy").click();
  await page.getByLabel(/Policy name/i).fill("pod-budget");
  await page.getByLabel(/Quantity/i).fill("12");
  await opButton(page, "Review change").click();
  await page.getByText("Future pod admissions are limited.").waitFor();
  assert.equal(writes.length, 1);
  assert.equal(writes[0].kind, "ResourceQuota");
  assert.equal(writes[0].entries[0].value, "12");
  await page.getByLabel(/Confirm policy name/).fill("pod-budget");
  await opButton(page, "Apply change").click();
  await page.getByText(/Kubernetes accepted pod-budget/).waitFor();
  assert.equal(writes[1].confirm.token, "review-token");
});

test("drift separates ownership, a remembered configuration change and desired fields", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("capabilities*", {
    modules: ["gitops", "workloads"],
    features: ["gitops", "workloads"],
  });
  let hash = "one";
  await page.route("**/drift/inventory*", (r) =>
    r.fulfill({
      json: {
        namespace: "lab",
        name: "site",
        uid: "owner",
        revision: "main@sha1:abcdef",
        total: 2,
        offset: 0,
        items: [
          {
            namespace: "lab",
            name: "web",
            kind: "Deployment",
            uid: "obj",
            state: "owned",
            fingerprint: hash,
          },
          { namespace: "lab", name: "lost", kind: "Service", state: "missing" },
        ],
      },
    }),
  );
  await page.route("**/drift/compare", (r) => {
    const body = r.request().postDataJSON();
    assert.equal(body.uid, "obj");
    assert.equal(body.name, "web");
    return r.fulfill({
      json: {
        namespace: "lab",
        name: "web",
        kind: "Deployment",
        uid: "obj",
        resourceVersion: "13",
        matched: 0,
        different: 1,
        skipped: true,
        fields: [
          {
            path: "spec.replicas",
            desired: "3",
            live: "1",
            state: "different",
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/drift?scope=lab&name=site&uid=owner");
  await page
    .getByText("Missing", { exact: true })
    .filter({ visible: true })
    .first()
    .waitFor();
  await opButton(page, "Remember this page").click();
  hash = "two";
  await page.reload();
  await page
    .getByText("Settings changed", { exact: false })
    .filter({ visible: true })
    .first()
    .waitFor();
  await page.getByRole("link", { name: "Compare web" }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  const input = page.getByRole("textbox", { name: "Rendered manifest" });
  await input.fill("kind: Deployment\n# PRIVATE-MARKER");
  await opButton(page, "Compare with live").click();
  await page.getByText("spec.replicas", { exact: true }).waitFor();
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
  assert.equal(
    await page.evaluate(() =>
      JSON.stringify([localStorage, sessionStorage, location.href]).includes(
        "PRIVATE-MARKER",
      ),
    ),
    false,
  );
  await input.fill("changed");
  assert.equal(
    await page.getByText("spec.replicas", { exact: true }).count(),
    0,
  );
});

test("GitOps reads bookmarked Flux kinds and filters a complete inventory locally", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("capabilities*", { modules: ["gitops"], features: ["gitops"] });
  const kinds = [
    "Kustomization",
    "HelmRelease",
    "GitRepository",
    "HelmRepository",
    "OCIRepository",
    "HelmChart",
  ];
  const requests = [];
  await page.route("**/api/v1/delivery?*", (route) => {
    const query = new URL(route.request().url()).searchParams;
    assert.equal(query.get("namespace"), "lab");
    const filter = query.get("kind");
    requests.push(filter);
    const state =
      filter === "HelmChart"
        ? "missing"
        : filter === "HelmRelease"
          ? "denied"
          : "available";
    const visible = filter ? [filter] : kinds;
    const items = visible.map((kind) => ({
      namespace: "lab",
      kind,
      name: kind.toLowerCase(),
      uid: kind,
      health: "ready",
    }));
    return route.fulfill({
      json: {
        coverage: "managed-namespaces",
        kinds: visible.map((kind) => ({ kind, state })),
        items: state === "available" ? items : [],
      },
    });
  });
  await page.goto(base + "/#/gitops?namespace=lab&deliveryKind=HelmChart");
  const select = page.getByLabel("Flux kind", { exact: true });
  await select.waitFor();
  assert.deepEqual(requests, ["HelmChart"]);
  assert.equal(await select.locator("option").count(), 7);
  assert.equal(await page.getByText(/No supported Flux APIs/).count(), 0);
  await page.getByText("Incomplete Flux APIs (1)").click();
  await page.getByText(/Supported API version is not served/).waitFor();
  await select.selectOption("HelmRelease");
  await page.getByText(/Kubernetes denied access/).waitFor({ state: "attached" });
  await select.selectOption("GitRepository");
  const git = page.getByRole("link", { name: "gitrepository", exact: true });
  const helm = page.getByRole("link", { name: "helmrelease", exact: true });
  await git.waitFor();
  await select.selectOption("");
  await helm.waitFor();
  await select.selectOption("GitRepository");
  await helm.waitFor({ state: "detached" });
  await git.waitFor();
  await select.selectOption("HelmRelease");
  await helm.waitFor();
  await git.waitFor({ state: "detached" });
  assert.deepEqual(requests, ["HelmChart", "HelmRelease", "GitRepository", null]);
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText(/Kubernetes denied access/).waitFor({ state: "attached" });
  assert.deepEqual(requests.slice(4), ["HelmRelease"]);
  await page.goto(base + "/#/gitops?namespace=lab&deliveryKind=Secret");
  await page.getByText(/Select a supported Flux kind/).waitFor();
  assert.equal(requests.length, 5);
  await page.getByRole("link", { name: "All GitOps resources" }).click();
  await git.waitFor();
  assert.deepEqual(requests.slice(5), [null]);
});

test("GitOps follows scoped Flux revisions and distinguishes a queued request from health", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("session", {
    mode: "managed",
    authenticated: true,
    role: "administrator",
    writable: true,
    writeNamespaces: ["lab"],
    fluxReconcile: true,
  });
  await reply("capabilities*", {
    modules: ["gitops", "workloads"],
    features: ["gitops", "workloads"],
  });
  const item = {
    namespace: "lab",
    kind: "Kustomization",
    name: "checkout",
    uid: "checkout-uid",
    resourceVersion: "41",
    generation: 3,
    observedGeneration: 3,
    health: "failed",
    reason: "BuildFailed",
    guidance:
      "Check the manifest path and overlays in the selected source revision.",
  };
  const ready = {
    ...item,
    name: "reporting",
    uid: "report-uid",
    health: "ready",
  };
  await reply("delivery?namespace=lab", {
    coverage: "managed-namespaces",
    kinds: [
      { kind: "Kustomization", state: "available" },
      { kind: "HelmRelease", state: "denied" },
      { kind: "OCIRepository", state: "missing" },
    ],
    items: [item, ready],
  });
  const requestedAt = new Date().toISOString();
  const operations = [];
  let requestState = "none";
  let stale = true;
  const detail = {
    item,
    source: {
      namespace: "lab",
      kind: "GitRepository",
      name: "apps",
      uid: "source-uid",
    },
    sourceState: "available",
    dependencies: [{ namespace: "lab", kind: "Kustomization", name: "base" }],
    dependenciesTruncated: false,
    desired: "main@sha1:3333",
    desiredBasis: "Latest artifact reported ready by GitRepository",
    attempted: "main@sha1:2222",
    applied: "main@sha1:1111",
    reconcileAllowed: true,
  };
  await page.route(
    "**/api/v1/namespaces/lab/delivery/Kustomization/checkout?uid=checkout-uid",
    (route) =>
      route.fulfill({
        json: {
          ...detail,
          requestState,
          ...(requestState === "none" ? {} : { requestedAt }),
          ...(requestState === "handled" ? { handledAt: requestedAt } : {}),
        },
      }),
  );
  await page.route(
    "**/api/v1/namespaces/lab/delivery/Kustomization/checkout/reconcile",
    (route) => {
      const body = route.request().postDataJSON();
      operations.push(body);
      if (!body.confirm) {
        return route.fulfill({
          json: {
            state: "review",
            requestedAt,
            token: "fixture-token",
            expires: Math.floor(Date.now() / 1000) + 120,
          },
        });
      }
      if (stale) {
        stale = false;
        return route.fulfill({
          status: 409,
          json: {
            message: "The Flux object changed. Refresh and review again.",
          },
        });
      }
      requestState = "pending";
      return route.fulfill({
        status: 202,
        json: { state: "accepted", requestedAt },
      });
    },
  );

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/gitops?namespace=lab");
  await page.getByRole("link", { name: "checkout", exact: true }).waitFor();
  await page
    .getByLabel("Attention", { exact: true })
    .selectOption("needs-attention");
  assert.equal(
    await page.getByRole("link", { name: "reporting", exact: true }).count(),
    0,
  );
  await page.getByText("Incomplete Flux APIs (2)").click();
  await page.getByText("Kubernetes denied access.", { exact: false }).waitFor();
  await page.getByRole("link", { name: "checkout", exact: true }).click();
  await page.getByText("main@sha1:2222", { exact: true }).waitFor();
  const source = page.getByRole("link", { name: /GitRepository.*apps/ });
  assert.match(
    await source.getAttribute("href"),
    /scope=lab&kind=GitRepository&name=apps&uid=source-uid/,
  );
  assert.match(
    await page
      .getByRole("link", { name: "Inspect drift" })
      .getAttribute("href"),
    /scope=lab&name=checkout&uid=checkout-uid/,
  );
  assert.equal(
    await page.evaluate(() => document.documentElement.scrollWidth),
    390,
  );
  const open = page.getByRole("button", { name: "Review reconcile" });
  const dialog = page.getByRole("dialog", { name: "Review reconcile" });
  await open.click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  assert(await open.evaluate((node) => node === document.activeElement));
  await open.click();
  await dialog.getByRole("button", { name: "Run admission review" }).click();
  const confirm = dialog.getByRole("button", {
    name: "Request reconciliation",
  });
  await dialog.getByLabel("Type checkout to confirm").fill("other");
  assert(await confirm.isDisabled());
  await dialog.getByLabel("Type checkout to confirm").fill("checkout");
  await confirm.click();
  await dialog
    .getByRole("alert")
    .getByText("The Flux object changed. Refresh and review again.")
    .waitFor();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await open.click();
  await dialog.getByRole("button", { name: "Run admission review" }).click();
  await dialog.getByLabel("Type checkout to confirm").fill("checkout");
  await confirm.click();
  await page
    .getByText("Pending controller acknowledgement", { exact: true })
    .waitFor();
  assert.deepEqual(operations[0], {
    uid: "checkout-uid",
    resourceVersion: "41",
  });
  assert.equal(operations[3].confirm.requestedAt, requestedAt);
  requestState = "handled";
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText("Handled by Flux", { exact: true }).waitFor();
  await page.getByText("BuildFailed", { exact: true }).waitFor();
  Object.assign(detail, { remote: true, reconcileAllowed: false });
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText(/deploys to a remote cluster/).waitFor();
  assert.equal(
    await page.getByRole("link", { name: "Workload logs" }).count(),
    0,
  );
  assert.equal(
    await page.getByRole("link", { name: "Rollout recovery" }).count(),
    0,
  );
  assert.equal(await open.count(), 0);
  await page.getByRole("link", { name: "Back to GitOps" }).click();
  await page.getByRole("link", { name: "checkout", exact: true }).waitFor();
  assert.equal(
    await page.getByLabel("Attention", { exact: true }).inputValue(),
    "needs-attention",
  );
});

test("Logs combines selected Pod streams and keeps literal text in the request body", async (t) => {
  const { page, reply } = await storageFixture(t);
  await reply("logbook/targets?*", {
    state: "available",
    archive: "disabled",
    pods: [
      {
        namespace: "lab",
        pod: "runner",
        uid: "runner-uid",
        containers: ["worker"],
      },
      {
        namespace: "lab",
        pod: "sidecar-test",
        uid: "sidecar-uid",
        containers: ["proxy"],
      },
    ],
  });
  const searches = [];
  await page.route("**/api/v1/logbook/search", async (r) => {
    const req = r.request();
    assert.equal(req.method(), "POST");
    assert.equal(req.headers()["x-clusterdesk-request"], "1");
    assert.equal(new URL(req.url()).search, "");
    searches.push(req.postDataJSON());
    await r.fulfill({
      json: {
        state: "partial",
        observedAt: "2026-12-03T13:00:00Z",
        truncated: false,
        lines: [
          {
            namespace: "lab",
            pod: "runner",
            container: "worker",
            timestamp: "2026-12-03T12:00:00Z",
            text: "fixture | marker",
          },
        ],
        streams: [
          {
            namespace: "lab",
            pod: "sidecar-test",
            container: "proxy",
            state: "missing",
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/logs?namespace=lab");
  const find = page.getByRole("textbox", {
    name: "Search Pods and containers",
  });
  await find.fill("worker");
  await page
    .getByRole("checkbox", { name: "Select lab/runner/worker" })
    .check();
  await find.fill("proxy");
  await page
    .getByRole("checkbox", { name: "Select lab/sidecar-test/proxy" })
    .check();
  await page.getByLabel("Container instance").selectOption("previous");
  await page.getByLabel("Text contains").fill("fixture | marker");
  await page.getByRole("button", { name: "Search Pod logs" }).click();
  await page.getByText("fixture | marker", { exact: true }).waitFor();
  await page.getByText("Stream missing", { exact: true }).waitFor();
  assert.deepEqual(searches[0], {
    source: "pods",
    namespace: "lab",
    previous: true,
    text: "fixture | marker",
    targets: [
      {
        namespace: "lab",
        pod: "runner",
        uid: "runner-uid",
        container: "worker",
      },
      {
        namespace: "lab",
        pod: "sidecar-test",
        uid: "sidecar-uid",
        container: "proxy",
      },
    ],
  });
  assert.equal(new URL(page.url()).hash, "#/logs?namespace=lab");
  await page.getByRole("button", { name: "Start auto-refresh" }).click();
  await page.getByRole("button", { name: "Pause auto-refresh" }).click();
  const refreshed = page.waitForResponse("**/api/v1/logbook/search");
  await page.getByRole("button", { name: "Refresh results" }).click();
  await refreshed;
  assert.equal(searches.length, 2);
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
    false,
  );
});

test("Logs deep link keeps archive attribution separate when the Pod UID is stale", async (t) => {
  const { page } = await storageFixture(t);
  await page.route("**/api/v1/logbook/targets?*", async (r) => {
    assert.deepEqual(
      Object.fromEntries(new URL(r.request().url()).searchParams),
      {
        namespace: "lab",
        pod: "runner",
        uid: "old-uid",
      },
    );
    await r.fulfill({
      json: { state: "stale", archive: "available", pods: [] },
    });
  });
  await page.route("**/api/v1/logbook/search", async (r) => {
    const body = r.request().postDataJSON();
    assert.deepEqual(body, {
      source: "archive",
      namespace: "lab",
      range: "1h",
      pod: "runner",
      container: "worker",
      text: "archive probe",
    });
    await r.fulfill({
      json: {
        state: "available",
        observedAt: "2026-12-03T13:00:00Z",
        truncated: false,
        streams: [],
        lines: [
          {
            namespace: "lab",
            pod: "runner",
            container: "worker",
            timestamp: "2026-12-03T12:32:00Z",
            text: "archive probe",
          },
        ],
      },
    });
  });
  await page.goto(
    base + "/#/logs?scope=lab&pod=runner&uid=old-uid&container=worker",
  );
  await page.getByText("The linked Pod was replaced or removed.").waitFor();
  await page.getByRole("button", { name: "Loki archive" }).click();
  await page
    .getByText("Archived records use Pod and container names.")
    .waitFor();
  await page.getByLabel("Text contains").fill("archive probe");
  await page.getByRole("button", { name: "Search archive" }).click();
  await page.getByText("archive probe", { exact: true }).waitFor();
  await page.getByRole("button", { name: "Pod logs", exact: true }).click();
  assert.equal(
    await page.getByText("archive probe", { exact: true }).count(),
    0,
  );
});

test("resource history preserves pod identity and exposes gaps at phone width", async (t) => {
  const { page } = await storageFixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  const pod = "api-worker-" + "a".repeat(47);
  const calls = [];
  await page.route("**/api/v1/operations/resource-history?*", (route) => {
    const search = new URL(route.request().url()).searchParams;
    calls.push(Object.fromEntries(search));
    if (search.get("window") === "7d") {
      return route.fulfill({
        json: {
          scope: "pod",
          namespace: "lab",
          name: pod,
          uid: "current-pod",
          state: "noSamples",
          window: "7d",
          start: "2026-11-28T02:00:00Z",
          end: "2026-12-05T02:00:00Z",
          stepSeconds: 1800,
          generatedAt: "2026-12-05T02:00:20Z",
          currentState: "missing",
          series: [],
        },
      });
    }
    return route.fulfill({
      json: {
        scope: "pod",
        namespace: "lab",
        name: pod,
        uid: "current-pod",
        state: "partial",
        window: "1h",
        start: "2026-12-05T01:00:00Z",
        end: "2026-12-05T02:00:00Z",
        stepSeconds: 30,
        generatedAt: "2026-12-05T02:00:20Z",
        currentState: "available",
        current: {
          timestamp: "2026-12-05T02:00:00Z",
          cpu: 0.125,
          memory: 50331648,
        },
        capacity: {
          basis: "podResources",
          cpuRequest: 0.5,
          memoryRequest: 67108864,
          memoryLimit: 134217728,
        },
        series: [
          {
            metric: "cpu",
            unit: "cores",
            state: "available",
            samples: [
              { timestamp: "2026-12-05T01:59:00Z", value: 0 },
              { timestamp: "2026-12-05T02:00:00Z", value: 0.125 },
            ],
          },
          {
            metric: "memory",
            unit: "bytes",
            state: "unavailable",
            samples: [],
          },
        ],
      },
    });
  });
  await page.goto(
    base +
      "/#/monitoring?namespace=other&scope=lab&pod=" +
      pod +
      "&uid=current-pod",
  );
  await page
    .getByText("Some historical readings are missing or unavailable.")
    .waitFor();
  await page.getByText("128 MiB", { exact: true }).waitFor();
  await page.getByText("119 of 121 intervals have no sample.").waitFor();
  assert.equal(await page.locator("main h1").innerText(), pod);
  const cursor = page.getByRole("slider", { name: "Sample time" });
  await cursor.press("ArrowLeft");
  assert.match(await cursor.getAttribute("aria-valuetext"), /CPU usage.*No sample/);
  await cursor.press("ArrowLeft");
  assert.match(await cursor.getAttribute("aria-valuetext"), /CPU usage.*0 cores/);
  assert.equal(calls.length, 1);
  const expander = page.getByText("View cpu usage samples", { exact: true });
  await expander.focus();
  await expander.press("Enter");
  const table = page.getByRole("table", { name: "CPU usage samples" });
  await table.getByText("0 cores", { exact: true }).waitFor();
  await table.getByText("No sample", { exact: true }).first().waitFor();
  assert.equal(
    await page
      .getByRole("link", { name: "Pod logs", exact: true })
      .getAttribute("href"),
    "#/logs?scope=lab&pod=" + pod + "&uid=current-pod&namespace=other",
  );
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  );
  await page.getByLabel("Time range").selectOption("7d");
  await page
    .getByText("No historical samples are available for this time range.")
    .waitFor();
  assert.equal(
    await page.getByRole("table", { name: "CPU usage samples" }).count(),
    0,
  );
  for (const call of calls) {
    assert.equal(call.namespace, "lab");
    assert.equal(call.uid, "current-pod");
    assert.equal(call.pod, pod);
  }
  assert.deepEqual(
    [...new Set(calls.map((call) => call.window))],
    ["1h", "7d"],
  );
});

test("resource history keeps current readings when Prometheus is disabled and clears stale links", async (t) => {
  const { page } = await storageFixture(t);
  await page.route("**/api/v1/operations/resource-history?*", (route) => {
    const search = new URL(route.request().url()).searchParams;
    if (search.has("pod")) {
      return route.fulfill({
        status: 409,
        json: { message: "fixture private upstream detail" },
      });
    }
    return route.fulfill({
      json: {
        scope: "node",
        name: "worker.arm",
        uid: "node-live",
        state: "disabled",
        window: "1h",
        start: "2026-12-05T01:00:00Z",
        end: "2026-12-05T02:00:00Z",
        stepSeconds: 30,
        generatedAt: "2026-12-05T02:00:00Z",
        currentState: "available",
        current: {
          timestamp: "2026-12-05T01:59:40Z",
          cpu: 0.7,
          memory: 1073741824,
        },
        capacity: {
          basis: "nodeAllocatable",
          cpu: 4,
          memory: 4294967296,
          ephemeralStorage: 10737418240,
        },
        series: [],
      },
    });
  });
  await page.goto(base + "/#/monitoring?node=worker.arm");
  await page.getByText("Prometheus history is not configured.").waitFor();
  await page.getByText("4 cores", { exact: true }).waitFor();
  await page.getByRole("link", { name: "Dashboard session history" }).waitFor();
  await page.evaluate(() => {
    location.hash = "#/monitoring?scope=lab&pod=demo&uid=old";
  });
  await page
    .getByRole("alert")
    .filter({
      hasText: "The resource identity changed. Reopen it from the inventory.",
    })
    .waitFor();
  assert.equal(await page.getByText("4 cores", { exact: true }).count(), 0);
  assert.equal(
    await page.getByText("fixture private upstream detail").count(),
    0,
  );
});

test("a replacement guest requires a fresh inventory selection before console access", async (t) => {
  const page = await browser.newPage();
  t.after(() => page.close());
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
  const page = await browser.newPage();
  t.after(() => page.close());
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

test("pool placement inspects one UID on demand and handles replacement", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 1440, height: 900 });
  const placementPool = { ...samplePool, members: ["pi-vm", "workers-1"] };
  await page.route("**/namespaces/lab/pools", (route) =>
    route.fulfill({ json: { available: true, items: [placementPool] } }),
  );
  const requests = [];
  let replaced = false;
  await page.route("**/namespaces/lab/pools/workers/placement?*", (route) => {
    requests.push(new URL(route.request().url()).searchParams.get("uid"));
    if (replaced)
      return route.fulfill({ status: 409, json: { message: "Replaced" } });
    return route.fulfill({
      json: {
        namespace: "lab",
        name: "workers",
        uid: "pool",
        resourceVersion: "5",
        observedAt: "2026-12-05T04:05:00Z",
        desired: 2,
        current: 2,
        ready: 1,
        memberState: "available",
        instanceState: "available",
        launcherState: "available",
        nodeState: "available",
        usageState: "denied",
        template: {
          architecture: "arm64",
          vcpus: 2,
          guestMemory: "512Mi",
          dedicatedCPU: true,
          requests: [{ name: "cpu", quantity: "2", source: "dedicated-cpu" }],
          unknowns: ["Free pinned cores are unknown."],
        },
        issues: [],
        members: [
          {
            name: "pi-vm",
            uid: "vm-running",
            instanceUID: "live",
            node: "pi5",
            phase: "Running",
            readiness: "ready",
            issues: [],
          },
          {
            name: "workers-1",
            uid: "vm-next",
            instanceUID: "pending",
            phase: "Scheduling",
            readiness: "not-ready",
            issues: ["The launcher is unschedulable."],
          },
        ],
        nodes: [
          {
            name: "pi5",
            uid: "node-1",
            architecture: "arm64",
            state: "unknown",
            members: 1,
            ready: 1,
            issues: [],
            resources: [{ name: "cpu", allocatable: "4" }],
          },
          {
            name: "pi4",
            uid: "node-2",
            architecture: "arm64",
            state: "excluded",
            members: 0,
            ready: 0,
            issues: [
              "Dedicated CPU requires a node marked for KubeVirt CPU Manager.",
            ],
            resources: [],
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "VM pools" }).click();
  await page.getByRole("button", { name: /^workers/ }).click();
  assert.deepEqual(requests, []);
  await page.getByRole("button", { name: "Inspect placement" }).press("Enter");
  const members = page.getByRole("table", { name: "Pool members" });
  await members.getByText("The launcher is unschedulable.").waitFor();
  await page
    .getByText("Bound Pod requests: access denied.", { exact: true })
    .waitFor();
  assert.deepEqual(requests, ["pool"]);
  assert.equal(
    await members
      .getByRole("link", { name: "pi-vm", exact: true })
      .getAttribute("href"),
    "#/vms?namespace=lab&vm=pi-vm&uid=vm-running",
  );
  await page
    .getByText("Dedicated CPU requires a node marked for KubeVirt CPU Manager.")
    .waitFor();
  if (process.env.DESK_CAPTURE)
    await page.screenshot({
      path: process.env.DESK_CAPTURE + "/pool-placement-desktop.png",
      animations: "disabled",
    });
  await page.setViewportSize({ width: 390, height: 844 });
  await page
    .getByRole("heading", { name: "Node headroom" })
    .scrollIntoViewIfNeeded();
  if (process.env.DESK_CAPTURE)
    await page.screenshot({
      path: process.env.DESK_CAPTURE + "/pool-placement-mobile.png",
      animations: "disabled",
    });
  const drawer = page.getByRole("dialog", { name: "VM pools" });
  // Compact table headings must stay inside the scrolling body. Otherwise
  // keyboard navigation can move the entire drawer and hide its close button.
  assert.equal(
    await drawer.evaluate((element) => {
      element.scrollTop = element.scrollHeight;
      return element.scrollTop;
    }),
    0,
  );
  assert.equal(
    await drawer.evaluate(
      (element) => element.scrollWidth <= element.clientWidth,
    ),
    true,
  );
  replaced = true;
  await page.getByRole("button", { name: "Refresh placement" }).press("Enter");
  await page
    .getByText(
      "The selected pool changed. Return to All pools to select it again.",
      { exact: true },
    )
    .waitFor();
  assert.equal(await members.count(), 0);
  assert.deepEqual(requests, ["pool", "pool"]);
  if (process.env.DESK_CAPTURE)
    await page.screenshot({
      path: process.env.DESK_CAPTURE + "/pool-placement-mobile-error.png",
      animations: "disabled",
    });
  replaced = false;
  await page.getByRole("button", { name: "Refresh placement" }).press("Enter");
  await members
    .getByRole("link", { name: "pi-vm", exact: true })
    .press("Enter");
  const guest = page.locator(".vm-detail");
  await guest.getByRole("button", { name: "pi5", exact: true }).waitFor();
  assert.equal(await drawer.count(), 0);
});
test("RC15 migration review shows destination evidence and a failed handoff", async (t) => {
  const { page } = await fixture(t);
  const writes = [];
  let attempted = false;
  const runtime = {
    resourceVersion: "5",
    instanceUID: "live",
    instanceVersion: "9",
    node: "pi5",
    architecture: "arm64",
    observedAt: "2026-12-05T01:00:00Z",
    migrationMethod: "LiveMigration",
    migrationChecks: [
      {
        name: "Claim boot",
        state: "observed",
        detail: "The boot claim is bound.",
      },
    ],
    disks: [],
    volumeStatus: [],
    targets: [
      {
        name: "other-arm",
        architecture: "arm64",
        uid: "two",
        checks: [
          {
            name: "Requested capacity",
            state: "unknown",
            detail: "Destination pod requests are unavailable.",
          },
        ],
      },
      {
        name: "small-arm",
        architecture: "arm64",
        uid: "three",
        reason: "Dedicated CPU placement requires CPU Manager.",
      },
    ],
  };
  await page.route("**/vms/pi-vm/runtime", (r) =>
    r.fulfill({
      json: attempted
        ? {
            ...runtime,
            migration: {
              name: "transfer-rc15",
              uid: "transfer-uid",
              resourceVersion: "10",
              phase: "Failed",
              source: "pi5",
              target: "other-arm",
              mode: "",
              started: "",
              finished: "2026-12-05T01:01:00Z",
              active: false,
              cancelReason: "",
              stage: "Transfer failed",
              detail: "KVM could not initialize guest CPU registers.",
              nextStep:
                "Verify the current host and guest connectivity before retrying.",
            },
          }
        : runtime,
    }),
  );
  await page.route("**/vms/pi-vm/migrate", (r) => {
    writes.push(r.request().postDataJSON());
    attempted = true;
    return r.fulfill({ status: 202 });
  });

  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await vmTab(page, "Hardware");
  const live = page.locator(".runtime");
  await live.getByText("Live operations", { exact: true }).press("Enter");
  await live.getByText("The boot claim is bound.").waitFor();
  assert.equal(
    await live.locator("time").first().getAttribute("datetime"),
    runtime.observedAt,
  );
  await live.getByText("Excluded nodes (1)", { exact: true }).press("Enter");
  await live
    .getByText("Dedicated CPU placement requires CPU Manager.")
    .waitFor();
  assert.equal(
    await live
      .getByLabel("Destination node")
      .locator('option[value="three"]')
      .count(),
    0,
  );
  await live.getByLabel("Destination node").selectOption("two");
  await live.getByText("Destination pod requests are unavailable.").waitFor();
  assert.equal(
    await live.evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );
  await page.setViewportSize({ width: 1440, height: 900 });
  assert.equal(
    await live.evaluate((el) => el.scrollWidth <= el.clientWidth),
    true,
  );

  await live.getByRole("button", { name: "Migrate live" }).press("Enter");
  assert.equal(writes.length, 0);
  await live.getByRole("button", { name: "Confirm migration" }).press("Enter");
  const progress = live.getByRole("region", { name: "Migration progress" });
  await progress.getByText("Transfer failed", { exact: true }).waitFor();
  await progress
    .getByText("KVM could not initialize guest CPU registers.")
    .waitFor();
  await progress
    .getByText(
      "Verify the current host and guest connectivity before retrying.",
    )
    .waitFor();
  assert.equal(
    await progress.locator("time").getAttribute("datetime"),
    "2026-12-05T01:01:00Z",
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

test("RC15 recovery traces partial disk evidence and resets copy acknowledgement on refresh", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 850 });
  const resource = "**/lab/vms/debian-test/recovery";
  const writes = [];
  let reads = 0,
    denied = false;
  await page.route(resource, (route) => {
    const request = route.request();
    if (request.method() === "GET")
      return route.fulfill({
        json: {
          operations: [
            {
              action: "snapshot",
              name: "disk-trace",
              uid: "trace-uid",
              phase: "Ready",
              restorable: true,
            },
          ],
        },
      });
    writes.push(request.postDataJSON());
    return route.fulfill({ status: 202 });
  });
  await page.route(resource + "/disk-trace/disks?*", (route) => {
    const request = route.request();
    assert.equal(request.method(), "GET");
    assert.equal(request.headers()["x-clusterdesk-vm-uid"], "vm-stopped");
    assert.equal(
      new URL(request.url()).searchParams.get("snapshotUID"),
      "trace-uid",
    );
    reads++;
    if (denied)
      return route.fulfill({
        status: 403,
        json: { message: "Private upstream diagnostic" },
      });
    return route.fulfill({
      json: {
        snapshot: "disk-trace",
        snapshotUID: "trace-uid",
        observedAt: "2026-11-25T09:12:00Z",
        coverage: "partial",
        content: "vmsnapshot-content-trace-uid",
        volumes: [
          {
            name: "root",
            state: "ready",
            sourceClaim: "debian-root-data-volume",
            csiSnapshot: "vmsnapshot-trace-uid-volume-root",
            csiContent: "snapcontent-root",
            driver: "driver.longhorn.io",
            restoreSize: "10Gi",
            restores: [
              {
                name: "verify-copy",
                target: "copy",
                claim: "copy-root",
                state: "complete",
              },
            ],
          },
          {
            name: "data",
            state: "omitted",
            message: "KubeVirt did not capture this volume.",
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await vmTab(page, "Recovery");
  await page.getByText("Snapshots and clones", { exact: true }).click();
  const inspect = page.getByText("Inspect snapshot disks", { exact: true });
  await inspect.waitFor();
  assert.equal(reads, 0);
  await inspect.press("Enter");
  const table = page.getByRole("table", { name: "Snapshot volumes" });
  await table.getByText("Controller complete · copy / copy-root").waitFor();
  assert.equal(
    await table.getByText("Omitted from recovery", { exact: true }).count(),
    1,
  );
  assert.equal(
    await table.evaluate(
      (node) => node.scrollWidth <= node.parentElement.clientWidth + 1,
    ),
    true,
  );
  if (process.env.DESK_CAPTURE) {
    await table.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: process.env.DESK_CAPTURE + "/recovery-disks-390.png",
    });
  }
  await inspect.press("Enter");
  await table.waitFor({ state: "hidden" });

  await page.setViewportSize({ width: 1440, height: 900 });
  await page
    .getByRole("button", { name: "Restore to new VM from disk-trace" })
    .press("Enter");
  await page.getByLabel("New VM name", { exact: true }).fill("checked-copy");
  const consent = page.getByLabel(
    "I reviewed the disk coverage and accept that some disk data may be missing.",
  );
  const submit = page.getByRole("button", {
    name: "Restore snapshot",
    exact: true,
  });
  await consent.waitFor();
  assert.ok(await submit.isDisabled());
  await consent.check();
  assert.ok(await submit.isEnabled());
  if (process.env.DESK_CAPTURE) {
    await consent.scrollIntoViewIfNeeded();
    await page.screenshot({
      path: process.env.DESK_CAPTURE + "/recovery-disks-1440.png",
    });
  }

  denied = true;
  await page
    .getByRole("button", { name: "Refresh status", exact: true })
    .click();
  await page
    .getByText(
      "Disk coverage could not be verified. Check read permissions or refresh.",
      { exact: true },
    )
    .waitFor();
  assert.ok(await submit.isDisabled());
  assert.equal(await consent.isChecked(), false);
  assert.equal(await page.getByText("Private upstream diagnostic").count(), 0);
  await consent.check();
  await submit.press("Enter");
  await page
    .getByText("Request accepted for checked-copy. Check its status below.", {
      exact: true,
    })
    .waitFor();
  assert.deepEqual(writes, [
    {
      action: "restore",
      name: "checked-copy",
      snapshot: "disk-trace",
      snapshotUID: "trace-uid",
    },
  ]);
});

test("Activity distinguishes a viewer review from activation and exposes the read change", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/api/v1/activity?limit=100", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            time: "2026-12-05T00:00:00Z",
            actor: "operator",
            namespace: "",
            resource: "flux-sources",
            action: "POST /api/v1/extensions/review",
            requestId: "review-1",
            status: 200,
            extension: {
              action: "remove",
              signer: "a".repeat(64),
              baseRevision: "b".repeat(64),
              targetRevision: "c".repeat(64),
              current: {
                name: "flux-sources",
                version: "1.1.0",
                digest: "d".repeat(64),
                enabled: true,
                verified: true,
                permissions: [
                  {
                    verb: "list",
                    group: "source.toolkit.fluxcd.io",
                    version: "v1",
                    resource: "gitrepositories",
                    columns: { Ready: "condition.Ready" },
                  },
                ],
              },
            },
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/activity");
  await page.getByText("Request details").click();
  assert.equal(await page.getByText("Viewer change review").count(), 1);
  await page.getByText(/gitrepositories.source.toolkit.fluxcd.io/).waitFor();
  await page.getByText(/condition.Ready/).waitFor();
  const details = page.locator(".activity-list details[open]");
  assert.ok(
    await details.evaluate(
      (el) => el.clientWidth > 0.8 * el.parentElement.clientWidth,
    ),
  );
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
});

test("certificate renewal calendar keeps filters, uses UTC boundaries and downloads a scoped snapshot", async (t) => {
  const { page, reply, certificate } = await networkFixture(t, "viewer");
  await reply("certificates?*", {
    state: "partial",
    message: "One namespace denied",
    items: [
      {
        ...certificate,
        revision: 7,
        renewalTime: "2027-01-08T00:15:00Z",
        notAfter: "2027-02-08T00:15:00Z",
      },
      {
        ...certificate,
        name: "secondary",
        uid: "another-cert",
        renewalTime: "2027-01-09T23:45:00Z",
      },
    ],
  });
  await page.goto(
    base + "/#/certificates?namespace=lab&tab=calendar&day=2027-01-08",
  );
  await page.getByRole("heading", { name: "January 2027", exact: true }).waitFor();
  await page.getByText("One namespace denied").waitFor();
  const [eighth, ninth] = await page.evaluate(() =>
    [8, 9].map(day => new Intl.DateTimeFormat(undefined, {
      dateStyle: "full", timeZone: "UTC",
    }).format(Date.UTC(2027, 0, day))),
  );
  const selectedDay = page.getByRole("button", {
    name: eighth + ", 1 event", exact: true,
  });
  await selectedDay.press("ArrowRight");
  await page.waitForURL(/day=2027-01-09/);
  await page.waitForFunction(
    day =>
      document.activeElement?.classList.contains("certificate-day") &&
      document.activeElement?.getAttribute("aria-pressed") === "true" &&
      document.activeElement
        ?.getAttribute("aria-label")
        ?.includes(day),
    ninth,
  );
  await page.getByRole("button", { name: "Agenda", exact: true }).click();
  await page
    .getByRole("heading", { name: "Renewal agenda", exact: true })
    .waitFor();
  await page.getByLabel("Through", { exact: true }).fill("2027-01-08");
  await page.getByLabel("Event type", { exact: true }).selectOption("Renewal");
  const download = page.waitForEvent("download");
  await page
    .getByRole("button", { name: "Download calendar snapshot" })
    .click();
  const calendar = await readFile(await (await download).path(), "utf8");
  assert.match(calendar, /UID:cert-id-renewal@cluster-desk\r\n/);
  assert.match(calendar, /SEQUENCE:7\r\n/);
  assert.match(calendar, /DTSTART:20270108T001500Z\r\n/);
  assert.doesNotMatch(calendar, /another-cert|tls-leaf|BEGIN CERTIFICATE/);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Month", exact: true }).click();
  await page.getByRole("heading", { name: "January 2027", exact: true }).waitFor();
  const toggle = page.getByRole("button", { name: "Filters (1)", exact: true });
  assert.equal(await toggle.getAttribute("aria-expanded"), "false");
  await toggle.click();
  assert.equal(
    await page.getByLabel("Event type", { exact: true }).inputValue(),
    "Renewal",
  );
  await toggle.click();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  if (process.env.CERTIFICATE_SCREENSHOTS)
    await page.screenshot({
      path: resolve(process.env.CERTIFICATE_SCREENSHOTS, "renewals-mobile.png"),
      fullPage: true,
    });
});

test("certificate investigation follows a blocked challenge, requests separate log access and verifies current delivery", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  const c = {
    ...certificate,
    status: "failed",
    renewal: "retrying",
    resourceVersion: "3",
    revision: 6,
    owner: "Flux",
    notAfter: "2040-01-03T00:00:00Z",
    policy: { issuerName: "private", rotation: "Always" },
  };
  const trace = [
    {
      kind: "CertificateRequest",
      name: "leaf-7",
      namespace: "lab",
      uid: "req",
      state: "Approved",
      revision: 7,
      issuer: "private",
    },
    {
      kind: "Order",
      name: "leaf-order",
      namespace: "lab",
      uid: "ord",
      state: "pending",
      parent: "leaf-7",
    },
    {
      kind: "Challenge",
      name: "leaf-challenge",
      namespace: "lab",
      uid: "chall",
      state: "pending",
      parent: "leaf-order",
      solver: "DNS-01",
      dnsName: "web.example.test",
      detail: "Waiting for TXT propagation",
    },
    {
      kind: "Event",
      name: "event",
      namespace: "lab",
      uid: "evt",
      state: "Warning",
      parent: "leaf-challenge",
      reason: "DNS self-check pending",
      time: "2026-12-05T14:06:00Z",
    },
  ];
  await reply("certificates?*", { state: "available", items: [c] });
  await reply("namespaces/lab/certificates/leaf", c);
  await reply("namespaces/lab/pki/certificates/leaf/trace?uid=cert-id&view=issuance", {
    items: trace,
    warnings: [],
  });
  await reply(
    "namespaces/lab/pki/certificates/leaf/trace?uid=cert-id&material=1",
    {
      items: [
        ...trace,
        {
          kind: "Certificate",
          name: "tls-leaf",
          namespace: "lab",
          uid: "public",
          state: "Within validity window",
          detail: "Serial A7 · Public key SHA-256 55",
        },
        {
          kind: "Secret",
          name: "tls-leaf",
          namespace: "lab",
          uid: "secret",
          state: "Present",
        },
        {
          kind: "Endpoint",
          name: "web.example.test",
          namespace: "lab",
          uid: "endpoint",
          state: "Matches",
          detail: "Served fingerprint matches the TLS Secret",
        },
      ],
      warnings: [],
    },
  );
  await reply("pki/logs?*", {
    items: [
      {
        pod: "controller-one",
        time: "2026-12-05T14:06:00Z",
        text: "Warning: DNS validation pending",
      },
    ],
    warnings: ["Namespace and name text match"],
  });
  await page.goto(base + "/#/certificates?namespace=lab");
  await page.getByRole("link", { name: "Investigate renewal" }).click();
  await page.getByRole("heading", { name: "DNS-01 validation" }).waitFor();
  await page
    .getByText("Waiting for TXT propagation", { exact: true })
    .first()
    .waitFor();
  if (process.env.CERTIFICATE_SCREENSHOTS)
    await page.screenshot({
      path: resolve(
        process.env.CERTIFICATE_SCREENSHOTS,
        "issuance-desktop.png",
      ),
      fullPage: true,
    });
  await page
    .getByRole("link", { name: "Inspect related logs", exact: true })
    .click();
  await page.getByRole("button", { name: "Load logs", exact: true }).click();
  await page.getByLabel("Level", { exact: true }).selectOption("Warning");
  await page.getByText("Namespace and name text match").waitFor();
  await page
    .getByRole("region", { name: "Redacted log excerpt" })
    .getByText(/DNS validation pending/)
    .waitFor();
  await page.getByLabel("Search these lines").fill("no-match");
  await page.getByText(/0 matching lines/).waitFor();
  await page.getByRole("link", { name: "Overview", exact: true }).click();
  await page.getByRole("button", { name: "Inspect public certificate" }).waitFor();
  assert.equal(await page.locator("main h1").innerText(), c.name);
  assert.equal(await page.getByText("Renewal target", { exact: true }).count(), 1);
  assert.equal(await page.locator(".certificate-detail .cert-facts").getByText("Retrying").count(), 1);
  await page
    .getByRole("button", { name: "Inspect public certificate" })
    .click();
  await page.getByText("Serial A7 · Public key SHA-256 55").waitFor();
  await page.getByText("Within validity window", { exact: true }).waitFor();
  await page
    .getByText("Served fingerprint matches the TLS Secret", { exact: true })
    .waitFor();
});

test("advanced certificate issuance carries draft names and applies the reviewed policy", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  await reply("namespaces/lab/certificates/wildcard", {
    ...certificate,
    name: "wildcard",
    status: "pending",
  });
  const posts = [];
  await page.route("**/api/v1/namespaces/lab/pki/change", (request) => {
    const body = request.request().postDataJSON();
    posts.push(body);
    return request.fulfill({
      json: body.confirm
        ? { state: "accepted", summary: "Waiting for issuance", warnings: [] }
        : {
            state: "review",
            summary: "Kubernetes admitted the request",
            warnings: [],
            token: "policy-token",
            expires: Math.floor(Date.now() / 1000) + 180,
            secretName: "wildcard-ab12",
          },
    });
  });
  await page.goto(
    base +
      "/#/certificates?namespace=lab&testIssuer=private&testIssuerKind=Issuer",
  );
  await page.getByLabel("Certificate name", { exact: true }).fill("wildcard");
  await page.getByLabel(/^DNS names/).fill("*.example.test");
  assert.equal(
    await page.getByRole("combobox", { name: /^Issuer/ }).inputValue(),
    "Issuer/private",
  );
  await page.getByRole("button", { name: "Open advanced request" }).click();
  assert.equal(
    await page.getByLabel("Certificate name", { exact: true }).inputValue(),
    "wildcard",
  );
  assert.equal(
    await page.getByLabel(/^DNS names/).inputValue(),
    "*.example.test",
  );
  await page
    .getByLabel(/^DNS names/)
    .fill(
      "*.example.test, app.example.test, example.test, deep.app.example.test",
    );
  await page.getByRole("button", { name: "Remove covered names" }).click();
  assert.equal(
    await page.getByLabel(/^DNS names/).inputValue(),
    "*.example.test\nexample.test\ndeep.app.example.test",
  );
  await page.getByLabel(/^DNS names/).fill("*.example.test");
  assert.equal(posts.length, 0);
  await page.getByLabel("Certificate name", { exact: true }).fill(" wildcard ");
  await page.getByText("Key and usage settings", { exact: true }).click();
  await page.getByLabel("Key algorithm").selectOption("ECDSA");
  await page.getByLabel("Key rotation policy").selectOption("Always");
  await page
    .getByRole("button", { name: "Review request", exact: true })
    .click();
  await page.getByText("wildcard-ab12").waitFor();
  await page.getByLabel("Confirm certificate name").fill("wildcard");
  await page
    .getByRole("button", { name: "Request certificate", exact: true })
    .click();
  await page.getByRole("heading", { name: "wildcard", exact: true }).waitFor();
  assert.deepEqual(
    posts.map((body) => body.action),
    ["create", "create"],
  );
  assert.deepEqual(posts[0].policy.dnsNames, ["*.example.test"]);
  assert.equal(posts[0].policy.algorithm, "ECDSA");
  assert.equal(posts[1].confirm.token, "policy-token");
});

test("batch certificate renewal confirms only reviewed items and shows partial results", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  const c = { ...certificate, resourceVersion: "3", owner: "Direct" };
  const secondary = { ...c, name: "second", uid: "cert-two" };
  await reply("certificates?*", { state: "available", items: [c, secondary] });
  await reply("namespaces/lab/certificates/leaf", c);
  await reply("namespaces/lab/certificates/second", secondary);
  const writes = [];
  await page.route("**/api/v1/namespaces/lab/pki/change", (request) => {
    const body = request.request().postDataJSON();
    writes.push(body);
    if (body.name === "second")
      return request.fulfill({
        status: 409,
        json: { message: "The renewal policy changed" },
      });
    return request.fulfill({
      json: body.confirm
        ? { state: "accepted", summary: "Replacement requested", warnings: [] }
        : {
            state: "review",
            summary: "Plan",
            warnings: [],
            token: "leaf-renew",
            expires: Math.floor(Date.now() / 1000) + 180,
          },
    });
  });
  await page.goto(base + "/#/certificates?namespace=lab");
  await page.getByLabel("Select leaf in lab").check();
  await page.getByLabel("Select second in lab").check();
  await page.getByRole("button", { name: "Review batch renewal" }).click();
  const dialog = page.getByRole("dialog", { name: "Batch renewal" });
  await dialog
    .getByRole("button", { name: "Review selected certificates" })
    .click();
  await dialog.getByText("The renewal policy changed").waitFor();
  await dialog.getByLabel(/Type renew 1/).fill("renew 1");
  await dialog.getByRole("button", { name: "Renew 1 certificate" }).click();
  await dialog.getByText("Replacement requested").waitFor();
  assert.deepEqual(
    writes.map((body) => [body.name, !!body.confirm]),
    [
      ["leaf", false],
      ["second", false],
      ["leaf", true],
    ],
  );
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  assert.equal(
    await page
      .getByRole("button", { name: "Review batch renewal" })
      .evaluate((el) => document.activeElement === el),
    true,
  );
});

test("Git-owned certificate changes use a fresh browser handoff and no apply step", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  await reply("namespaces/lab/certificates/leaf", {
    ...certificate,
    owner: "Flux",
    resourceVersion: "11",
    policy: { issuerName: "private", renewBefore: "24h" },
  });
  await reply("namespaces/lab/pki/certificates/leaf/trace?*", {
    items: [],
    warnings: [],
    source: "Flux Kustomization tenants",
    revision: "main@sha1:abc",
  });
  const posts = [];
  await page.route("**/api/v1/namespaces/lab/pki/change", (request) => {
    posts.push(request.request().postDataJSON());
    return request.fulfill({
      json: {
        state: "git",
        summary: "Change the controlling source",
        source: "Flux Kustomization tenants",
        revision: "main@sha1:abc",
        url: "https://github.com/example/repo/tree/main/tenants",
        before: "renewBefore: 24h\n",
        after: "renewBefore: 48h\n",
        warnings: [],
      },
    });
  });
  await page.goto(
    base + "/#/certificates?namespace=lab&scope=lab&certificate=leaf",
  );
  await page
    .getByRole("button", { name: "Review source change", exact: true })
    .click();
  const drawer = page.getByRole("dialog");
  await drawer.getByLabel(/^Renew before expiry/).fill("48h");
  await drawer
    .getByRole("button", { name: "Review policy", exact: true })
    .click();
  const source = drawer.getByRole("link", {
    name: "Open source in repository",
  });
  assert.equal(
    await source.getAttribute("href"),
    "https://github.com/example/repo/tree/main/tenants",
  );
  const download = page.waitForEvent("download");
  await drawer.getByRole("button", { name: "Download configuration" }).click();
  assert.equal(
    await readFile(await (await download).path(), "utf8"),
    "renewBefore: 48h\n",
  );
  assert.deepEqual(
    posts.map((body) => [body.action, body.policy.renewBefore, body.confirm]),
    [
      ["edit", "48h", undefined],
      ["edit", "48h", undefined],
    ],
  );
});

test("certificate request approval verifies signing details and removes final-decision controls", async (t) => {
  const { page } = await networkFixture(t);
  let applied = false;
  const request = {
    kind: "CertificateRequest",
    name: "test-signer",
    namespace: "lab",
    uid: "csr-1",
    resourceVersion: "7",
    issuer: "private",
    issuerKind: "Issuer",
    detail:
      "Requester operator · CSR signature verified · DNS names api.example.test · Server auth",
  };
  const writes = [];
  await page.route("**/api/v1/pki/requests?*", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            ...request,
            state: applied ? "Approved" : "Pending",
            canDecide: !applied,
          },
        ],
        warnings: [],
      },
    }),
  );
  await page.route("**/api/v1/namespaces/lab/pki/change", (route) => {
    const body = route.request().postDataJSON();
    writes.push(body);
    applied = !!body.confirm;
    return route.fulfill({
      json: applied
        ? { state: "accepted", summary: "Approval submitted", warnings: [] }
        : {
            state: "review",
            summary: "Approve the signing request",
            warnings: [],
            token: "approve-csr",
            expires: Math.floor(Date.now() / 1000) + 180,
          },
    });
  });
  await page.goto(base + "/#/certificates?namespace=lab&tab=requests");
  await page.getByRole("link", { name: "test-signer", exact: true }).click();
  await page.getByText(/CSR signature verified/).waitFor();
  await page
    .getByRole("button", { name: "Approve request", exact: true })
    .click();
  const drawer = page.getByRole("dialog");
  await drawer.getByLabel("Decision reason").fill("Approved workload identity");
  await drawer.getByRole("button", { name: "Review decision" }).click();
  await drawer.getByLabel("Confirm request name").fill("test-signer");
  await drawer
    .getByRole("button", { name: "Approve request", exact: true })
    .click();
  await page.getByText("Approved", { exact: true }).waitFor();
  assert.equal(
    await page
      .getByRole("button", { name: "Deny request", exact: true })
      .count(),
    0,
  );
  assert.equal(writes[0].uid, request.uid);
  assert.equal(writes[0].resourceVersion, request.resourceVersion);
  assert.equal(writes[0].reason, "Approved workload identity");
  assert.equal(writes[1].confirm.token, "approve-csr");
});

test("issuer setup reviews the exact namespace, provider and name before applying", async (t) => {
  const { page, reply } = await networkFixture(t);
  const options = { namespaced: true, cluster: true, credentials: false };
  const issuer = {
    name: "bootstrap",
    kind: "Issuer",
    namespace: "lab",
    provider: "selfSigned",
    owner: "Direct",
    state: "pending",
  };
  const config = { provider: "selfSigned", settings: {} };
  const changes = [];
  await reply("pki/issuers?*", {
    items: [],
    issuerState: "available",
    clusterState: "available",
    dependencyState: "available",
    options,
  });
  await reply("namespaces/lab/pki/issuers/bootstrap", {
    issuer,
    config,
    dependentCertificates: [],
    dependencyState: "available",
    editable: true,
    options,
    credentials: [],
  });
  await page.route("**/api/v1/namespaces/lab/pki/issuers", async (route) => {
    assert.equal(route.request().method(), "POST");
    assert.equal(route.request().headers()["x-clusterdesk-request"], "1");
    const change = route.request().postDataJSON();
    changes.push(change);
    await route.fulfill({
      status: change.confirm ? 202 : 200,
      json: change.confirm
        ? { issuer, config, warnings: [], state: "accepted" }
        : {
            issuer,
            config,
            warnings: [],
            state: "review",
            token: "issuer-review",
            expires: 9999999999,
          },
    });
  });
  await page.goto(base + "/#/certificates?namespace=lab&tab=issuers");
  const button = (name) => page.getByRole("button", { name, exact: true });
  await button("Create issuer").click();
  await page.getByLabel("Issuer name").fill("bootstrap");
  await page.getByLabel("Provider", { exact: true }).selectOption("selfSigned");
  await button("Continue").click();
  await button("Review issuer").click();
  await page.getByLabel("Confirm issuer name").fill("wrong");
  assert.ok(await button("Create issuer").isDisabled());
  await page.getByLabel("Confirm issuer name").fill("bootstrap");
  await button("Create issuer").click();
  await page.waitForURL(/issuer=bootstrap/);
  await page
    .getByText("Waiting for cert-manager to reconcile this issuer.")
    .waitFor();
  assert.deepEqual(changes[0], { action: "create", name: "bootstrap", config });
  assert.equal(changes[1].confirm.token, "issuer-review");
  assert.equal(changes[1].confirm.name, "bootstrap");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("issuer edit review retains the object the operator opened after a refresh", async (t) => {
  const { page } = await networkFixture(t);
  const observed = { uid: "issuer-opened", resourceVersion: "12" };
  let current = observed;
  const detail = {
    issuer: {
      name: "authority",
      kind: "Issuer",
      namespace: "lab",
      provider: "selfSigned",
      owner: "Direct",
      state: "ready",
    },
    config: { provider: "selfSigned", settings: {} },
    dependentCertificates: [],
    dependencyState: "available",
    editable: true,
    options: { namespaced: true, cluster: false, credentials: false },
    credentials: [],
  };
  await page.route("**/api/v1/namespaces/lab/pki/issuers/authority", (route) =>
    route.fulfill({ json: { ...detail, identity: current } }),
  );
  let intent;
  await page.route("**/api/v1/namespaces/lab/pki/issuers", async (route) => {
    intent = route.request().postDataJSON();
    await route.fulfill({
      status: 409,
      json: { message: "Reopen this issuer before reviewing." },
    });
  });
  await page.goto(
    base +
      "/#/certificates?namespace=lab&tab=issuers&issuer=authority&issuerNamespace=lab",
  );
  await page.getByRole("link", { name: "Edit issuer", exact: true }).click();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByText("Advanced provider settings", { exact: true }).click();
  await page
    .getByLabel("CRL distribution point URLs")
    .fill("https://example.test/crl");
  current = { uid: "issuer-replaced", resourceVersion: "13" };
  await Promise.all([
    page.waitForResponse(
      (r) => r.url().endsWith("/pki/issuers/authority") && r.ok(),
    ),
    page.locator("button.refresh").click(),
  ]);
  await page
    .getByRole("button", { name: "Review issuer", exact: true })
    .click();
  await page.getByText("Reopen this issuer before reviewing.").waitFor();
  assert.deepEqual(intent?.identity, observed);
  assert.equal(intent?.config?.settings?.crl, "https://example.test/crl");
});

test("certificate delivery stays within one grant, even when a previous probe resolves late", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  const leaf = { ...certificate, resourceVersion: "8", revision: 8 };
  const detail = "namespaces/lab/certificates/leaf";
  await reply("certificates?*", { state: "available", items: [leaf] });
  await reply(detail, leaf);
  await reply("namespaces/lab/pki/certificates/leaf/trace?uid=cert-id&material=1", {
    certificateVersion: "8",
    items: [{ kind: "Endpoint", name: "web.example.test", state: "Matches", trust: "trusted" }],
    warnings: [],
  });
  // Delay the second decoded response past unmount, even if fetch is aborted.
  await page.addInitScript(() => {
    const read = window.fetch;
    let probes = 0;
    window.fetch = async (...args) => {
      const response = await read(...args);
      if (response.url.endsWith("&material=1") && ++probes === 2) {
        const payload = await response.json();
        response.json = () => new Promise((resolve) => {
          window.finishProbe = () => resolve(payload);
        });
      }
      return response;
    };
  });
  await page.goto(base + "/#/certificates?namespace=lab");
  const open = page.getByRole("link", { name: "leaf", exact: true });
  const back = page.getByRole("link", { name: "Back to Certificates" });
  const inspect = page.getByRole("button", { name: "Inspect public certificate" });
  await open.click();
  await inspect.click();
  await page.getByText("Verified match", { exact: true }).first().waitFor();
  await back.click();
  await page.locator("tbody").getByText("Verified match").waitFor();
  await open.click();
  await inspect.click();
  await page.waitForFunction(() => typeof window.finishProbe === "function");
  // Same actor, certificate, UID and revision. Only grants change on refresh.
  await access(page, "viewer");
  await Promise.all([
    page.waitForResponse((r) => r.url().endsWith("/" + detail)),
    page.evaluate(() => window.dispatchEvent(new Event("focus"))),
  ]);
  await back.waitFor();
  await page.evaluate(() => window.finishProbe());
  await back.click();
  await open.waitFor();
  const rows = page.locator("tbody");
  assert.match(await rows.innerText(), /Delivery unchecked/);
  await open.click();
  await page.getByText("Unchecked", { exact: true }).waitFor();
  assert.equal(await inspect.count(), 0);
});

test("certificate health links real observations, scoped dates and inventory filters", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  const today = Date.now(),
    date = (d) => new Date(today + d * 86400000).toISOString();
  const c = {
    ...certificate,
    resourceVersion: "8",
    revision: 8,
    owner: "Direct",
    renewalTime: date(5),
    notAfter: date(14),
  };
  const items = [
    c,
    ...Array.from({ length: 26 }, (_, i) => ({
      ...c,
      name: i === 0 ? "checkout-api" : "service-" + i,
      uid: "sample-" + i,
      dnsNames: ["app-" + i + ".example.test"],
      owner: "Flux",
      status: i === 0 ? "failed" : "ready",
      renewal: i === 0 ? "retrying" : "scheduled",
      renewalTime: date(2 + i),
      notAfter: date(7 + i * 2),
    })),
  ];
  await reply("certificates?*", {
    state: "partial",
    message: "One namespace unavailable",
    items,
  });
  await reply("namespaces/lab/certificates/leaf", c);
  await reply("namespaces/lab/pki/certificates/leaf/trace?uid=cert-id&view=issuance", {
    items: [],
    warnings: [],
  });
  await reply(
    "namespaces/lab/pki/certificates/leaf/trace?uid=cert-id&material=1",
    {
      certificateVersion: "8",
      items: [
        { kind: "Secret", state: "Matches", name: "tls-leaf" },
        {
          kind: "Endpoint",
          state: "Mismatch",
          trust: "trusted",
          name: "web.example.test",
          time: date(0),
        },
      ],
      warnings: [],
    },
  );
  const shot = async (name) => {
    if (process.env.CERTIFICATE_SCREENSHOTS)
      await page.screenshot({
        path: resolve(process.env.CERTIFICATE_SCREENSHOTS, name + ".png"),
      });
  };
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(base + "/#/certificates?namespace=lab");
  await page.getByText(/One namespace unavailable/).waitFor();
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await page
    .getByLabel("Management source", { exact: true })
    .selectOption("Direct");
  await page.getByRole("checkbox", { name: /Select 1 eligible/ }).check();
  await page.getByText(/1 selected/).waitFor();
  await page.getByRole("link", { name: "leaf", exact: true }).click();
  await page
    .getByRole("button", { name: "Inspect public certificate" })
    .click();
  await page.getByText(/endpoint served a different leaf/).waitFor();
  await shot("delivery");
  await page.getByRole("link", { name: "Back to Certificates" }).click();
  await page.getByRole("link", { name: "leaf", exact: true }).waitFor();
  assert.equal(await page.locator("tbody tr").count(), 1);
  await page.getByRole("button", { name: "Clear filters" }).click();
  await shot("inventory");
  await page.getByRole("link", { name: "Health", exact: true }).click();
  await page.getByRole("heading", { name: "Delivery coverage" }).waitFor();
  await shot("health");
  for (const width of [720, 390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      "overflow " + width,
    );
    if (width === 390) await shot("health-phone");
  }
  await page
    .getByRole("link", { name: /Delivery mismatch/ })
    .last()
    .click();
  await page.getByText(/Showing Delivery mismatch/).waitFor();
  assert.equal(await page.locator("tbody tr").count(), 1);
  await shot("inventory-phone");
  await page.getByLabel("Certificate section").selectOption("health");
  await page
    .getByRole("link", { name: /renewal targets,/ })
    .first()
    .click();
  await page.getByRole("heading", { name: "Renewal agenda" }).waitFor();
  await page.getByRole("button", { name: "90 days" }).click();
  await page.waitForURL(/calendar=agenda.*to=/);
  await page.getByRole("button", { name: "90 days", pressed: true }).waitFor();
  await shot("agenda-phone");
});
test("protected issuer shows registration evidence and permits a replacement only", async (t) => {
  const { page, reply } = await networkFixture(t);
  const issuer = {
    name: "signer",
    kind: "ClusterIssuer",
    provider: "acme",
    owner: "Direct",
    state: "ready",
    registration: "registered",
    registrationEvidence:
      "Current Ready condition reports ACMEAccountRegistered.",
    protection: "Reserved by policy.",
  };
  const options = { cluster: true, namespaced: true };
  await reply("pki/issuers?*", {
    items: [issuer],
    options,
    issuerState: "available",
    clusterState: "available",
    dependencyState: "available",
  });
  await reply("pki/issuers/signer", {
    issuer,
    options,
    identity: { uid: "a", resourceVersion: "1" },
    editable: true,
    dependentCertificates: [],
    credentials: [],
    dependencyState: "available",
    config: { provider: "acme", settings: {}, solvers: [] },
  });
  await page.goto(base + "/#/certificates?namespace=lab&tab=issuers");
  await page.getByText("Protected", { exact: true }).waitFor();
  await page.getByRole("link", { name: "signer", exact: true }).click();
  await page.getByText(issuer.registrationEvidence).waitFor();
  await page.getByRole("link", { name: "Create replacement" }).waitFor();
  assert.equal(
    await page.getByRole("link", { name: /Edit issuer|Retire issuer/ }).count(),
    0,
  );
});

test("certificate history includes only actions bound to a visible object identity", async (t) => {
  const { page, reply, certificate } = await networkFixture(t);
  const entry = {
    namespace: "lab",
    resource: "leaf",
    certificateUID: "cert-id",
    actor: "operator",
    time: "2026-12-05T14:06:00Z",
    requestId: "a",
    action: "change/renew/apply",
    status: 200,
  };
  await reply("certificates?*", {
    state: "available",
    items: [{ ...certificate, lastFailureTime: entry.time }],
  });
  const history = {
    next: "older",
    items: [
      entry,
      {
        ...entry,
        requestId: "b",
        certificateUID: "replaced",
        actor: "other-user",
      },
    ],
  };
  const requests = [];
  await page.route("**/api/v1/activity?*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    requests.push(Object.fromEntries(params));
    return params.has("cursor")
      ? route.fulfill({ status: 503, json: {} })
      : route.fulfill({ json: history });
  });
  await page.goto(base + "/#/certificates?namespace=lab&tab=history");
  await page.getByText(/HTTP 200 · operator/).waitFor();
  assert.equal(await page.getByText(/other-user/).count(), 0);
  await page.getByText("Last reported issuance failure").waitFor();
  await page.getByRole("button", { name: "Load older activity" }).click();
  await page.getByText(/activity is unavailable/).waitFor();
  await page.getByText("Last reported issuance failure").waitFor();
  const scoped = { category: "certificates", limit: "100", namespace: "lab" };
  assert.deepEqual(requests, [scoped, { ...scoped, cursor: "older" }]);
  await reply("certificates", { state: "available", items: [certificate] });
  await page.goto(base + "/#/certificates?tab=history");
  await page.getByText(/HTTP 200 · operator/).waitFor();
  assert.deepEqual(requests.at(-1), { category: "certificates", limit: "100" });
});

test("RC19 explorer, saved views, inspector, direct links and stale identities", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].application = "edge-gateway-qualification-long-name";
  vms[0].interfaces = [{ name: "default", address: "192.0.2.11" }];
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "Explorer", exact: true }).click();
  await page.getByRole("button", { name: "Toggle lab" }).click();
  await page.locator(".vm-app").filter({ hasText: "edge" }).click();
  await page.getByRole("button", { name: "Saved views", exact: true }).click();
  await page.getByLabel("View name").fill("Edge guests");
  await page.getByRole("button", { name: "Save current view" }).click();
  await page.getByRole("link", { name: "Edge guests" }).click();
  await page.getByRole("button", { name: "Inspector", exact: true }).click();
  await page.getByText(/Single visible ARM64 host/).waitFor();
  await page.setViewportSize({ width: 320, height: 760 });
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.getByRole("link", { name: "Full page" }).click();
  await vmTab(page, "Hardware");
  await page.reload();
  await page.getByRole("heading", { name: "Compute and placement" }).waitFor();
  assert.match(page.url(), /uid=vm-running/);
  vms[0].uid = "replacement";
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText(/no longer available under that identity/).waitFor();
  assert.equal(await page.locator(".vm-tabs").count(), 0);
});
test("RC19 restart stays requested until a ready replacement is observed across navigation", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].ready = true;
  const writes = await administration(page, {
    ...adminReport,
    instanceUID: "running-boot",
    instanceVersion: "21",
    actions: ["restart"],
  });
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select VMs on this page").check();
  await page.getByRole("button", { name: "Restart", exact: true }).click();
  await page.getByText("1 eligible · 1 skipped").waitFor();
  await page.getByRole("button", { name: "Restart 1 VM" }).click();
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await page.getByRole("button", { name: /Recent tasks/ }).click();
  await page
    .locator(".task-row")
    .getByText("Requested", { exact: true })
    .waitFor();
  await page
    .locator(".sidebar")
    .getByRole("link", { name: "Dashboard" })
    .click();
  await page.reload();
  await page.getByRole("button", { name: /Recent tasks/ }).click();
  await page
    .locator(".task-row")
    .getByText("Requested", { exact: true })
    .waitFor();
  vms[0].instanceUID = "new-boot";
  await page
    .locator(".task-row")
    .getByText("Observed", { exact: true })
    .waitFor({ timeout: 16000 });
  assert.equal(writes.length, 1);
});
test("RC19 bulk permission refusal and explicit embedded console on mobile", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/permissions/stop**", (r) =>
    r.fulfill({
      json: { allowed: false, state: "denied", reason: "Stop denied here" },
    }),
  );
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select lab/pi-vm").check();
  await page.getByRole("button", { name: "Stop", exact: true }).click();
  await page.getByText("Stop denied here").waitFor();
  assert.ok(
    await page.getByRole("button", { name: "Stop 0 VMs" }).isDisabled(),
  );
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await page.getByRole("button", { name: "Console", exact: true }).click();
  assert.equal(await page.locator("iframe").count(), 0);
  await page.route("**/console.html?**", (r) =>
    r.fulfill({ contentType: "text/html", body: "Console fixture" }),
  );
  await page.getByRole("button", { name: "Open serial" }).click();
  assert.match(
    await page.locator("iframe").getAttribute("src"),
    /instanceUID=running-boot/,
  );
  await vmTab(page, "Overview");
  await page.locator("iframe").waitFor({ state: "detached" });
  assert.equal(await page.locator("iframe").count(), 0);
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("RC19 honors disabled devices on the running instance in both console menus", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].graphicsDisabled = true;
  const url =
    base + "/#/vms?namespace=lab&vm=pi-vm&uid=vm-running&pane=Console";
  await page.goto(url);
  await page
    .getByText("Graphical access is disabled on this instance.")
    .waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Open graphical" }).count(),
    0,
  );
  await page.getByRole("button", { name: "Open serial" }).waitFor();
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await page.getByRole("link", { name: /Serial console/ }).waitFor();
  assert.equal(
    await page.getByRole("link", { name: /Graphical console/ }).count(),
    0,
  );
  await page.getByRole("button", { name: "Native viewer and virtctl" }).click();
  await page.getByText("virtctl console -n lab pi-vm").waitFor();
  assert.equal(await page.getByText(/virtctl vnc/).count(), 0);
  vms[0].serialDisabled = true;
  await page.reload();
  await page.getByText("Serial access is disabled on this instance.").waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Open serial" }).count(),
    0,
  );
  assert.equal(await page.locator("iframe").count(), 0);
});

async function deskBrowser(t, admin = true, remote) {
  const { page } = await fixture(t);
  let profile = { revision: "0", columns: [], views: [], favourites: [] },
    tasks = [],
    writes = 0;
  const policy = {
    revision: "1",
    activityDays: 90,
    taskDays: 30,
    backupDays: 7,
    scheduled: false,
    schedule: "0 2 * * *",
  };
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "local",
        authenticated: true,
        writable: admin,
        preferences: true,
        profileID: "demo",
        applicationAdmin: admin,
        backgroundPower: admin,
        persistentState: true,
      },
    }),
  );
  await page.route("**/api/v1/desk/**", (r) => {
    const req = r.request(),
      url = new URL(req.url()).pathname.split("/desk/")[1],
      send = (json) => r.fulfill({ json });
    if (url === "workspaces") return r.fallback();
    if (url === "profile") {
      if (req.method() === "PUT")
        profile = { ...req.postDataJSON(), revision: "2" };
      return send(profile);
    }
    if (url === "tasks") {
      if (req.method() === "POST") {
        writes++;
        const b = req.postDataJSON();
        tasks = b.targets.map((v, i) => ({
          ...v,
          id: String(i),
          action: b.action,
          at: Date.now(),
          state: "Queued",
        }));
      }
      return send({ items: tasks });
    }
    if (url === "remote" && remote) {
      remote.policy = req.postDataJSON();
      return send(remote.policy);
    }
    if (url === "remote/verify" && remote) {
      remote.error = "Test restore failed. Check the recovery key.";
      return send({ message: "Verification queued." });
    }
    if (url === "settings")
      return send({
        remote,
        driver: "bbolt",
        schema: "1",
        bytes: 65536,
        profiles: 1,
        tasks: 2,
        activity: 34,
        keyReady: true,
        policy,
        lastBackup: "",
        backupError: "",
        backups: [],
      });
    if (url === "restore/review")
      return send({
        ticket: "review",
        profiles: 1,
        tasks: 2,
        activity: 3,
        created: "2026-12-06T00:00:00Z",
        policy,
      });
    if (url === "check")
      return send({ message: "Storage integrity check passed." });
    return r.fulfill({ status: 404, json: { message: "Unexpected request" } });
  });
  return { page, writes: () => writes };
}
test("RC20 saves personal preferences, scopes settings and restores favourites after reload", async (t) => {
  const { page } = await deskBrowser(t, false);
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Add to favourites" }).click();
  await page.getByRole("button", { name: "Remove from favourites" }).waitFor();
  await page.goto(base + "/#/settings");
  await page.getByRole("link", { name: "Virtual machines / lab" }).waitFor();
  assert.equal(
    await page.getByRole("link", { name: "Backup & restore" }).count(),
    0,
  );
  const saved = page.waitForResponse(
    (r) => r.url().endsWith("/desk/profile") && r.request().method() === "PUT",
  );
  await page.getByLabel("Compact inventory rows").check();
  await saved;
  await page.reload();
  await page.getByLabel("Compact inventory rows").waitFor();
  assert.ok(await page.getByLabel("Compact inventory rows").isChecked());
});
test("RC20 application storage checks and reviewed encrypted restore fit phone width", async (t) => {
  const { page } = await deskBrowser(t);
  await page.goto(base + "/#/settings?section=storage");
  await page.getByRole("button", { name: "Check integrity" }).click();
  await page.getByText("Storage integrity check passed.").waitFor();
  await page.getByRole("link", { name: "Backup & restore" }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Create backup" }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.getByRole("button", { name: "Restore", exact: true }).click();
  await page.getByLabel("Encrypted archive").setInputFiles({
    name: "sample.cdesk",
    mimeType: "application/octet-stream",
    buffer: Buffer.from("fixture"),
  });
  await page.getByRole("button", { name: "Verify and review" }).click();
  const confirm = page.getByRole("button", { name: "Restore configuration" });
  await confirm.waitFor();
  assert.ok(await confirm.isDisabled());
  await page.getByLabel(/Type RESTORE/).fill("RESTORE");
  assert.ok(await confirm.isEnabled());
});
test("RC20 submits a single background batch and reads the server task after reload", async (t) => {
  const { page, writes } = await deskBrowser(t);
  await page.clock.install();
  let interrupted = false;
  await page.route("**/desk/tasks?recent=true", r => {
    if (!writes() || interrupted) return r.fallback();
    interrupted = true;
    return r.fulfill({ contentType: "application/json", body: '{"items":[' });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByLabel("Select lab/pi-vm").check();
  await page.getByRole("button", { name: "Stop", exact: true }).click();
  await page.getByRole("button", { name: "Stop 1 VM", exact: true }).click();
  await page.getByRole("button", { name: "Done" }).click();
  // The POST was accepted. Losing its first follow-up read must only
  // retry observation, even though no prior GET contained the queued task.
  await page.locator(".tray-toggle").getByText("Task updates delayed").waitFor({ state: "attached" });
  const retried = page.waitForResponse("**/desk/tasks?recent=true");
  await page.clock.fastForward(6500);
  await retried;
  await page.locator(".tray-toggle").getByText("1 pending", { exact: true }).first().waitFor({ state: "attached" });
  assert.equal(writes(), 1);
  await page.reload();
  await page.getByRole("button", { name: /Recent tasks · 1/ }).click();
  await page.locator(".task-row").getByText("Queued").waitFor();
  await page.getByRole("link", { name: "Task history" }).click();
  await page.getByRole("heading", { name: "My VM operations" }).waitFor();
  assert.equal(writes(), 1);
});

test("RC21 separates local archives from S3 recovery evidence and edits remote retention on mobile", async (t) => {
  const name = "desk-20261206T020000Z-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.cdesk";
  const remote = {
    destination: "https://minio.example.org:9000/archives/kubelab/",
    policy: { revision: "one", retentionDays: 30, verifyDays: 7 },
    checkedAt: "2026-12-06T02:01:00Z",
    verifiedAt: "2026-12-06T02:02:00Z",
    verifiedFile: name,
    nextVerification: "2026-12-13T02:02:00Z",
    busy: false,
    error: "",
    count: 1,
    backups: [{ name, created: "2026-12-06T02:00:00Z", bytes: 108000 }],
  };
  const { page } = await deskBrowser(t, true, remote);
  page.setDefaultTimeout(6000);
  const button = (name) => page.getByRole("button", { name, exact: true });
  await page.goto(base + "/#/settings?section=backups");
  await button("Remote (1)").click();
  assert.equal(
    await page
      .getByRole("link", { name: "Download", exact: true })
      .getAttribute("href"),
    "/api/v1/desk/remote/" + name,
  );
  await page.setViewportSize({ width: 390, height: 844 });
  const order = await page.getByLabel("Order remote-backups").boundingBox();
  assert.ok(order && order.width > 240, "Mobile sort labels need a full row");
  await button("Edit remote policy").click();
  await page.getByLabel("Remote retention (days)").fill("0");
  assert.ok(await button("Save remote policy").isDisabled());
  await page.getByLabel("Remote retention (days)").fill("45");
  await page.getByLabel("Verify every (days)").fill("2");
  await button("Save remote policy").click();
  await page.getByText("Remote policy saved.").waitFor();
  assert.equal(remote.policy.retentionDays, 45);
  assert.equal(remote.policy.verifyDays, 2);
  await button("Verify now").click();
  await page.getByText(/Test restore failed/).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

async function dnsFixture(
  t,
  {
    admin = true,
    writable = true,
    mode = "direct",
    external = false,
    bootstrap = false,
    count = 1,
    conflict = false,
  } = {},
) {
  const { page, vms, calls } = await fixture(t);
  page.setDefaultTimeout(10000);
  const name = "build.pods.home.arpa";
  const destination = {
    id: "lab-dns",
    kind: external ? "external" : "core",
    audience: external ? "private" : "pods",
    zone: "pods.home.arpa",
    mode,
    provider: external ? "webhook" : "CoreDNS",
    status: bootstrap ? "blocked" : "ready",
    message: external ? "Watching all namespaces. Check TXT ownership." : "",
    types: ["A", "AAAA", "CNAME"],
    namespaces: ["lab"],
    policy: bootstrap ? "bootstrap" : external ? "upsert-only" : "",
    canReview: mode !== "observe",
    canLookup: !bootstrap,
  };
  const row = {
    destination: destination.id,
    name,
    type: "A",
    values: ["192.0.2.9"],
    ttl: 300,
    namespace: external ? "lab" : undefined,
    sourceKind: external ? "DNSEndpoint" : "ConfigMap",
    sourceName: external ? "build" : "coredns-custom",
    uid: "source-id",
    revision: "7",
    owner: "Cluster Desk",
    editable: true,
  };
  const requests = [],
    queries = [];
  const logs = [];
  page.on("console", (m) => {
    if (
      ["error", "warning"].includes(m.type()) &&
      !/Failed to load resource|favicon/.test(m.text())
    )
      logs.push(m.text());
  });
  t.after(() => assert.deepEqual(logs, []));
  vms[0].interfaces = [{ name: "lan", address: "192.0.2.50" }];
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: { mode: "local", authenticated: true, writable, dnsAdmin: admin },
    }),
  );
  const history = [];
  await page.route("**/api/v1/activity?*", (r) => {
    history.push(Object.fromEntries(new URL(r.request().url()).searchParams));
    return r.fulfill({
      json: {
        items: [
          {
            time: "2026-12-01T01:00:00Z",
            actor: "operator",
            namespace: row.namespace,
            resource: row.destination + "/" + row.name,
            requestId: "request-1",
            action: "POST /api/v1/dns/apply",
            status: 202,
          },
        ],
      },
    });
  });
  await page.route("**/api/v1/load-balancers?*", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            namespace: "lab",
            name: "frontend",
            clusterIP: "10.43.1.2",
            addresses: [],
          },
        ],
        warnings: [],
      },
    }),
  );
  await page.route("**/api/v1/dns/**", async (r) => {
    const url = new URL(r.request().url()),
      op = url.pathname.split("/").at(-1);
    if (op === "setup" && r.request().method() === "GET")
      return r.fulfill({ json: { installed: false, choices: [] } });
    if (op === "destinations")
      return r.fulfill({ json: { items: [destination] } });
    if (op === "records") {
      queries.push(url.searchParams);
      const offset = Number(url.searchParams.get("cursor") || 0);
      const items = Array.from(
        { length: Math.min(100, count - offset) },
        (_, i) => ({
          ...row,
          name:
            offset + i === 0
              ? name
              : offset + i === 1
                ? "very-long-service-name-with-multiple-labels.for-mobile-layout-testing.pods.home.arpa"
                : "node-" + (offset + i) + ".pods.home.arpa",
        }),
      );
      return r.fulfill({
        json: {
          items,
          warnings: [],
          next: offset + 100 < count ? String(offset + 100) : "",
        },
      });
    }
    assert.equal(r.request().headers()["x-clusterdesk-request"], "1");
    const body = r.request().postDataJSON();
    requests.push({ op, body });
    if (op === "lookup")
      return r.fulfill({
        json: {
          ...body,
          status: "answer",
          values: row.values,
          ttl: 300,
          resolver: "Cluster DNS",
          observedAt: new Date().toISOString(),
        },
      });
    if (op === "review")
      return r.fulfill({
        json: {
          mode,
          summary: "Proposed DNS change",
          before: "Old source",
          after: "New source",
          confirm: body.action === "delete" ? body.name : "",
          ...(mode === "git"
            ? {
                fragment: "data: managed keys",
                gitURL: bootstrap ? undefined : "https://git.example.test/dns",
              }
            : { ticket: "review-" + row.revision }),
        },
      });
    if (op === "apply" && conflict && row.revision === "7") {
      row.revision = "8";
      return r.fulfill({
        status: 409,
        json: { message: "Refresh this source." },
      });
    }
    if (op === "apply")
      return r.fulfill({ json: { message: "Source saved." } });
    throw Error("Unexpected DNS request");
  });
  return { page, name, row, queries, requests, calls, history };
}

test("DNS directory spans pages, preserves search and shows sampled answers on desktop and phone", async (t) => {
  const { page, name, queries, calls, history } = await dnsFixture(t, { count: 500 });
  await page.goto(base + "/#/dns?namespace=lab");
  await page
    .getByRole("navigation", { name: "Main navigation" })
    .getByRole("link", { name: "DNS" })
    .click();
  const search = page.getByLabel("Search DNS records");
  await search.waitFor();
  assert.equal(await page.title(), "DNS · Cluster Desk");
  assert.equal(queries.length, 5);
  assert.ok(queries.every((q) => !q.has("namespace")));
  assert.ok(!calls.some((c) => c.path.endsWith("/inventory")));
  await page.getByRole("button", { name: "Sort by Name" }).click();
  await search.fill("not-present");
  await page.getByText("No resources match these filters.").waitFor();
  await search.fill("build");
  await page.getByRole("link", { name }).press("Enter");
  await page.getByText(/Request accepted · operator/).waitFor();
  assert.deepEqual(history.at(-1), { resource: "lab-dns/" + name, namespace: "", limit: "10" });
  assert.equal(await page.locator("main h1").innerText(), name);
  assert.equal(await page.getByText("Back to records").count(), 0);
  assert.equal(await page.getByRole("button", {name:"Check answer"}).locator("svg").count(), 1);
  await page.getByRole("button", { name: "Check answer" }).click();
  await page.getByText("Observed", { exact: true }).waitFor();
  await page.getByRole("link", { name: "Back to DNS" }).click();
  await page.getByRole("cell", { name: /Observed/ }).waitFor();
  assert.equal(await search.inputValue(), "build");
  assert.ok(page.url().includes("sort=name%3Adesc"));
  await search.fill("very-long");
  await page.setViewportSize({ width: 375, height: 812 });
  await page.getByRole("link", { name: /very-long/ }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.getByRole("link", { name: /very-long/ }).click();
  await page.getByRole("heading", { name: /very-long/ }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("DNS direct conflict keeps targets, rereads identity and requires a new review", async (t) => {
  const { page, name, requests } = await dnsFixture(t, { conflict: true });
  await page.goto(base + "/#/dns");
  await page.getByRole("link", { name }).click();
  await page.getByRole("button", { name: "Edit record" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Targets").fill("192.0.2.88");
  await dialog.getByRole("button", { name: "Review change" }).click();
  await dialog.getByRole("button", { name: "Apply record" }).click();
  await dialog.getByText(/Review your draft again/).waitFor();
  assert.equal(await dialog.getByLabel("Targets").inputValue(), "192.0.2.88");
  await dialog.getByRole("button", { name: "Keep draft and use latest source" }).click();
  await dialog.getByRole("button", { name: "Review change" }).click();
  await dialog.getByRole("button", { name: "Apply record" }).click();
  await page.getByText(/Source saved/).waitFor();
  assert.deepEqual(
    requests.map((r) => r.op),
    ["review", "apply", "review", "apply"],
  );
  assert.equal(requests[0].body.uid, "source-id");
  assert.equal(requests[2].body.revision, "8");
  assert.deepEqual(requests[3].body, { ticket: "review-8" });
  assert.equal(
    await page.getByLabel("Name", { exact: true }).inputValue(),
    name,
  );
  await page.getByText("Waiting for a resolver check.").waitFor();
  await page.getByRole("button", { name: "Check answer" }).click();
  await page.getByText("Mismatch", { exact: true }).waitFor();
  if (process.env.DNS_SCREENSHOTS)
    await page.screenshot({path: process.env.DNS_SCREENSHOTS + "/comparison.png", fullPage: true});
  const comparison = page.locator(".dns-outcome");
  assert.match(await comparison.innerText(), /192\.0\.2\.88/);
  assert.match(await comparison.innerText(), /192\.0\.2\.9/);
  assert.equal(await page.getByText(/Verify the result in Lookup/).count(), 0);
});

test("DNS ExternalDNS removal requires the exact name and preserves source identity", async (t) => {
  const { page, name, row, queries, requests, history } = await dnsFixture(t, {
    external: true,
  });
  await page.goto(base + "/#/dns?namespace=lab");
  await page.getByRole("link", { name }).click();
  assert.equal(queries[0].get("namespace"), "lab");
  await page.getByText(/Request accepted · operator/).waitFor();
  assert.deepEqual(history.at(-1), { resource: "lab-dns/" + name, namespace: "lab", limit: "10" });
  await page.getByRole("button", { name: "Remove source" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText(/upsert-only/).waitFor();
  await dialog.getByRole("button", { name: "Review change" }).click();
  const apply = dialog.getByRole("button", { name: "Remove source" });
  const confirm = dialog.getByLabel(/to confirm/);
  await confirm.fill(name.toUpperCase());
  assert.equal(await apply.isDisabled(), true);
  await confirm.fill(name);
  await apply.click();
  await page.getByText(/Source removed/).waitFor();
  const { sourceKind, owner, editable, ...identity } = row;
  assert.deepEqual(requests[0].body, { ...identity, action: "delete" });
  assert.deepEqual(requests[1].body, { ticket: "review-7", confirm: name });
});

test("DNS Git handoff copies explicitly selected addresses, has no apply and restores keyboard focus", async (t) => {
  const { page, requests } = await dnsFixture(t, {
    mode: "git",
    writable: false,
  });
  await page.goto(base + "/#/dns");
  await page.setViewportSize({ width: 390, height: 890 });
  const create = page.getByRole("button", { name: "Create record" });
  await create.press("Enter");
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name", { exact: true }).fill("new");
  await dialog.getByText(/Copy an address from/).click();
  const addresses = dialog.getByLabel("Available addresses");
  await addresses.selectOption("10.43.1.2");
  await addresses.selectOption("192.0.2.50");
  await dialog.getByRole("button", { name: "Prepare Git change" }).click();
  assert.equal(
    await dialog
      .getByRole("link", { name: "Open Git source" })
      .getAttribute("href"),
    "https://git.example.test/dns",
  );
  const pair = dialog.locator(".pair").filter({ hasText: "Destination" });
  const label = await pair.locator("span").first().boundingBox();
  const value = await pair.locator("strong").first().boundingBox();
  assert.ok(
    label && value && value.y >= label.y + label.height,
    "Phone reviews should stack long destination values below their labels",
  );
  assert.equal(await dialog.getByRole("button", { name: /Apply/ }).count(), 0);
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert.ok(await create.evaluate((el) => document.activeElement === el));
  assert.deepEqual(requests, [
    {
      op: "review",
      body: {
        destination: "lab-dns",
        action: "create",
        name: "new.pods.home.arpa",
        type: "A",
        values: ["10.43.1.2", "192.0.2.50"],
        ttl: 300,
      },
    },
  ]);
});

test("DNS bootstrap supplies only the destination and action and explains an unknown Git path", async (t) => {
  const { page, requests } = await dnsFixture(t, {
    mode: "git",
    bootstrap: true,
  });
  await page.goto(base + "/#/dns?tab=destinations");
  await page.getByRole("button", { name: "Prepare zone setup" }).click();
  await page.getByRole("button", { name: "Prepare Git change" }).click();
  await page.getByText(/Locate the owning manifest/).waitFor();
  assert.deepEqual(requests, [
    { op: "review", body: { destination: "lab-dns", action: "bootstrap" } },
  ]);
});

test("DNS denies deep links without starting discovery and hides unavailable changes", async (t) => {
  const { page } = await dnsFixture(t, { admin: false, mode: "observe" });
  const paths = [];
  page.on("request", (r) => {
    if (r.url().includes("/dns/")) paths.push(r.url());
  });
  await page.goto(base + "/#/dns");
  await page.getByText(/requires cluster administrator access/).waitFor();
  assert.equal(
    await page.getByRole("link", { name: "DNS", exact: true }).count(),
    0,
  );
  assert.deepEqual(paths, []);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "local",
        authenticated: true,
        writable: true,
        dnsAdmin: true,
      },
    }),
  );
  await page.reload();
  await page.getByLabel("Search DNS records").waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Create record" }).count(),
    0,
  );
});

test("DNS public review requires an explicit target and exact confirmation", async (t) => {
  const { page, requests } = await dnsFixture(t, { external: true });
  await page.route("**/api/v1/dns/destinations", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            id: "lab-dns",
            kind: "external",
            audience: "public",
            zone: "example.test",
            mode: "direct",
            provider: "webhook",
            status: "ready",
            message: "",
            types: ["A"],
            namespaces: ["lab"],
            canReview: true,
            canLookup: false,
          },
        ],
      },
    }),
  );
  await page.route("**/api/v1/dns/review", (r) =>
    r.fulfill({
      json: {
        mode: "direct",
        summary: "Publish",
        before: "",
        after: "New source",
        ticket: "public",
        confirm: "web.example.test",
      },
    }),
  );
  await page.goto(base + "/#/dns");
  await page.getByRole("button", { name: "Create record" }).click();
  const dialog = page.getByRole("dialog");
  assert.equal(await dialog.getByText(/Copy an address/).count(), 0);
  await dialog.getByLabel("Name", { exact: true }).fill("web");
  await dialog.getByLabel("Targets").fill("192.0.2.33");
  await dialog.getByRole("button", { name: "Review change" }).click();
  const apply = dialog.getByRole("button", { name: "Apply record" });
  await apply.waitFor();
  assert.ok(await apply.isDisabled());
  await dialog.getByLabel(/to confirm/).fill("web.example.test");
  await apply.click();
  await page.getByText(/Source saved/).waitFor();
  assert.deepEqual(requests, [
    { op: "apply", body: { ticket: "public", confirm: "web.example.test" } },
  ]);
});

test("DNS keeps partial inventory distinct from an empty or denied scope", async (t) => {
  const { page, row } = await dnsFixture(t, { mode: "observe" });
  await page.route("**/api/v1/dns/records?*", (r) =>
    r.fulfill({ json: { items: [row], warnings: ["Ingress reads denied"] } }),
  );
  await page.goto(base + "/#/dns");
  await page.getByText(/Partial DNS inventory/).waitFor();
  await page.getByRole("link", { name: row.name }).waitFor();
  await page.route("**/api/v1/dns/records?*", (r) =>
    r.fulfill({ status: 403, json: { message: "Scope denied" } }),
  );
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByText(/Access denied. Check DNS permissions/).waitFor();
  assert.equal(await page.getByRole("link", { name: row.name }).count(), 0);
  assert.equal(await page.getByText(/No requested records/).count(), 0);
});

test("DNS installation hints require an explicit discovery request", async (t) => {
  const { page } = await dnsFixture(t);
  const checks = [];
  await page.route("**/api/v1/dns/destinations*", (r) => {
    const discover = new URL(r.request().url()).searchParams.get("discover");
    checks.push(discover);
    return r.fulfill({
      json: { items: [], hints: discover ? ["Found kube-system/coredns"] : [] },
    });
  });
  await page.goto(base + "/#/dns");
  await page
    .getByRole("button", { name: "Check installed controllers" })
    .click();
  await page.getByText("Found kube-system/coredns").waitFor();
  assert.equal(checks[0], null);
  assert.equal(checks.at(-1), "true");
});

test("DNS namespace readers must select an enrolled scope before listing", async (t) => {
  const { page, queries } = await dnsFixture(t, {
    external: true,
    mode: "observe",
  });
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        dnsReader: true,
      },
    }),
  );
  await page.goto(base + "/#/dns");
  await page
    .getByText(/Choose a namespace listed under Domains/)
    .waitFor();
  assert.equal(queries.length, 0);
  assert.equal(
    await page.getByRole("button", { name: "Create record" }).count(),
    0,
  );
  assert.equal(
    await page.getByRole("link", { name: "Diagnostics", exact: true }).count(),
    0,
  );
});

test("RC25 toolbar keeps deletion single, visible and keyboard accessible", async (t) => {
  const { page, vms } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page);
  vms[0].interfaces = [
    { name: "lan", address: "fd00::a", source: "GuestAgent" },
    { name: "default", address: "10.42.0.7" },
    { name: "lan", address: "fd00::b" },
  ];
  await page.goto(base + "/#/vms");
  const bar = page.getByRole("group", { name: "VM actions" }),
    trash = bar.getByRole("button", { name: "Review VM deletion" });
  await page.getByLabel("Select lab/debian-test").waitFor();
  assert.equal(await bar.count(), 0);
  await page.getByLabel("Select lab/debian-test").check();
  await trash.waitFor();
  await trash.focus();
  await page.getByRole("tooltip").getByText("Delete VM").waitFor();
  await page.keyboard.press("Escape");
  assert.equal(await page.getByRole("tooltip").count(), 0);
  await page.getByLabel("Select lab/pi-vm").check();
  assert.ok(await trash.isDisabled());
  await page.getByLabel("Select lab/pi-vm").uncheck();
  await page.getByRole("button", { name: /View all 3 addresses/ }).click();
  await page.getByText("fd00::b", { exact: true }).waitFor();
  await page.keyboard.press("Escape");
  const search = page.getByLabel("Search resources");
  await search.fill("fd00::b");
  await bar
    .locator("[aria-live]")
    .filter({ hasText: /outside this page/ })
    .waitFor();
  assert.ok(await trash.isDisabled());
  await search.fill("");
  await trash.click();
  const d = page.getByRole("dialog");
  await d.getByText("root", { exact: true }).waitFor();
  await d.getByText("iso", { exact: true }).waitFor();
  await page.getByLabel("Confirm VM name").fill("debian-test");
  await page.keyboard.press("Escape");
  assert.ok(await trash.evaluate((e) => e === document.activeElement));
  assert.equal(writes.length, 0);
  await trash.click();
  assert.equal(await page.getByLabel("Confirm VM name").inputValue(), "");
  await d.getByRole("button", { name: "Cancel" }).click();
  await bar.getByRole("button", { name: "Show action labels" }).click();
  await page.reload();
  await page.getByLabel("Select lab/debian-test").check();
  await bar
    .getByRole("button", { name: "Show action labels", pressed: true })
    .waitFor();
});
test("RC25 stale deletion requires a new review and never reuses confirmation", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  let attempts = 0,
    reads = 0;
  await page.route("**/vms/debian-test/administration", (r) => {
    if (r.request().method() === "GET")
      return r.fulfill({
        json: { ...adminReport, resourceVersion: String(++reads) },
      });
    attempts++;
    return r.fulfill({
      status: 409,
      json: { message: "Disk ownership changed" },
    });
  });
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select lab/debian-test").check();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByLabel("Confirm VM name").fill("debian-test");
  await page.getByRole("button", { name: "Delete VM", exact: true }).click();
  await page
    .getByText(/Disk ownership changed/)
    .first()
    .waitFor();
  await page.getByRole("button", { name: "Review again" }).click();
  assert.equal(await page.getByLabel("Confirm VM name").inputValue(), "");
  assert.equal(attempts, 1);
  assert.equal(reads, 2);
});
test("RC25 running delete offers a separate stop review and denies unauthorized deletion", async (t) => {
  const { page, calls } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page, {
    ...adminReport,
    deleteReason: "Stop the VM first.",
    deleteReview: "",
    instanceUID: "running-boot",
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByRole("button", { name: "Review stop" }).click();
  await page.getByRole("button", { name: "Stop 1 VM" }).waitFor();
  await page.keyboard.press("Escape");
  await page.route("**/permissions/vmDelete**", (r) =>
    r.fulfill({
      json: {
        allowed: false,
        state: "denied",
        reason: "Deletion denied in lab",
      },
    }),
  );
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByText("Deletion denied in lab", { exact: false }).waitFor();
  assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
  assert.equal(writes.length, 0);
  assert.ok(!calls.some((c) => c.path.endsWith("/stop")));
});

test("RC25 deletion remains requested until both inventory and the original VM read confirm removal", async (t) => {
  const { page, vms } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        role: "administrator",
        username: "operator",
        backgroundPower: true,
      },
    }),
  );
  await page.route("**/desk/tasks?recent=true", (r) =>
    r.fulfill({ json: { items: [] } }),
  );
  let deleted = false,
    confirm = false,
    attempts = 0;
  await page.route("**/vms/debian-test/administration", (r) => {
    assert.equal(r.request().headers()["x-clusterdesk-vm-uid"], "vm-stopped");
    if (r.request().method() === "DELETE") {
      attempts++;
      deleted = true;
      vms.pop();
      return r.fulfill({ status: 202 });
    }
    return deleted
      ? r.fulfill({
          status: confirm ? 404 : 403,
          json: confirm
            ? {
                code: 404,
                message: 'virtualmachines.kubevirt.io "debian-test" not found',
              }
            : { message: "Unavailable" },
        })
      : r.fulfill({ json: adminReport });
  });
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select lab/debian-test").check();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByLabel("Confirm VM name").fill("debian-test");
  await page.getByRole("button", { name: "Delete VM", exact: true }).click();
  await page.getByText(/Deletion requested/).waitFor();
  await page.reload();
  await page.getByRole("button", { name: /Recent tasks/ }).click();
  const task = page.locator(".task-row");
  await task.getByText("Requested", { exact: true }).waitFor();
  confirm = true;
  await task.getByText("Observed", { exact: true }).waitFor({ timeout: 16000 });
  assert.equal(attempts, 1);
});
test("RC25 controller ownership and read-only roles never expose a deletion submit", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page, {
    ...adminReport,
    deleteReason: "Manage this VM through its owning controller.",
  });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "debian-test", exact: true }).click();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByText(/owning controller/).waitFor();
  assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
  await access(page, "operator");
  await page.reload();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page
    .getByRole("dialog")
    .getByText(/requires administrator access/)
    .waitFor();
  assert.equal(await page.getByLabel("Confirm VM name").count(), 0);
  assert.equal(writes.length, 0);
});

test("RC25 gateway uncertainty allows a read-only removal check without replay", async (t) => {
  const { page, vms } = await fixture(t);
  await access(page, "administrator");
  let writes = 0;
  await page.route("**/vms/debian-test/administration", (r) => {
    if (r.request().method() === "DELETE") {
      writes++;
      vms.pop();
      return r.fulfill({ status: 504, body: "Gateway timeout" });
    }
    return writes
      ? r.fulfill({
          status: 404,
          json: {
            code: 404,
            message: 'virtualmachines.kubevirt.io "debian-test" not found',
          },
        })
      : r.fulfill({ json: adminReport });
  });
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select lab/debian-test").check();
  await page.getByRole("button", { name: "Review VM deletion" }).click();
  await page.getByLabel("Confirm VM name").fill("debian-test");
  await page.getByRole("button", { name: "Delete VM", exact: true }).dblclick();
  await page
    .getByRole("alert")
    .filter({ hasText: /outcome unknown/i })
    .waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: /Recent tasks/ }).click();
  await page.getByRole("button", { name: "Check removal" }).click();
  await page.locator(".tray-body").getByText("Observed", { exact: true }).waitFor();
  assert.equal(writes, 1);
});

test("RC25 selectable inventory caps mixed scopes at 50 and keeps the toolbar reachable in dark mode", async (t) => {
  const { page, vms } = await fixture(t);
  await access(page, "operator", ["lab"]);
  vms.push({ ...vms[1], namespace: "other", uid: "different" });
  for (let i = 0; i < 497; i++)
    vms.push({ ...vms[0], name: "worker-" + i, uid: "extra-" + i });
  await page.goto(base + "/#/vms");
  await page
    .getByLabel("Rows per page for virtual machines")
    .selectOption("100");
  await page.getByLabel("Select other/debian-test").check();
  assert.equal(
    await page.getByLabel("Select lab/debian-test").isChecked(),
    false,
  );
  await page.getByLabel("Select VMs on this page").click();
  assert.equal(await page.locator(".pick-cell input:checked").count(), 50);
  await page.getByRole("combobox", { name: "Colour theme" }).selectOption("dark");
  const bar = page.getByRole("group", { name: "VM actions" });
  await bar.getByText(/Selection limit reached/).waitFor();
  assert.ok(
    await bar.getByRole("button", { name: "Review VM deletion" }).isDisabled(),
  );
  const bg = await page
    .locator("tr:has(.pick-cell input:checked) td")
    .first()
    .evaluate((el) => getComputedStyle(el).backgroundColor);
  assert.equal(bg, "rgb(33, 67, 87)");
  await page.locator(".pick-cell input").nth(40).scrollIntoViewIfNeeded();
  assert.ok(
    await bar.evaluate((el) => {
      const r = el.querySelector("button").getBoundingClientRect();
      return el.contains(document.elementFromPoint(r.left + 12, r.top + 12));
    }),
  );
});

test("Touch icons, optional labels and blocked reasons fit a narrow viewport", async (t) => {
  const { page } = await fixture(t, { touch: true });
  await access(page, "administrator");
  await page.goto(base + "/#/vms");
  await page.getByLabel("Select VMs on this page").check();
  const bar = page.getByRole("group", { name: "VM actions" });
  await bar.getByRole("button", {name:"Show action labels",pressed:false}).tap();
  await bar
    .getByRole("button", { name: "Show action labels", pressed: true })
    .waitFor();
  const trash = bar.getByRole("button", { name: "Review VM deletion" });
  assert.match(await trash.getAttribute("aria-describedby"), /./);
  assert.ok((await trash.boundingBox()).height >= 44);
  await bar.getByRole("button", { name: "More" }).tap();
  const d = page.getByRole("dialog");
  assert.ok(await d.getByRole("button", { name: "Settings" }).isDisabled());
  await d.getByText("Select exactly one virtual machine.").first().waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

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

async function openLocalUpload(page, items) {
  await page.route("**/storage-classes*", (r) =>
    r.fulfill({ json: { items } }),
  );
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "Upload image", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.locator("input[type=file]").setInputFiles({
    name: "local.iso",
    mimeType: "application/octet-stream",
    buffer: Buffer.from("original bytes"),
  });
  return form;
}

for (const discovered of [true, false])
  test(
    "inline upload binds the reviewed node and keeps the file, discovery " +
      discovered,
    async (t) => {
      const { page, calls, disks } = await fixture(t);
      const placement = {
        node: "worker.example",
        architecture: "amd64",
        expectedNodeUID: "worker-1",
        tolerations: [],
      };
      const bindings = [];
      await page.route("**/placement/nodes/*", (r) =>
        r.fulfill({ json: placement }),
      );
      await page.route("**/uploads/local", (r) =>
        r.fulfill({
          json: {
            uid: "disk-uploaded",
            phase: bindings.length
              ? disks.at(-1).phase
              : "WaitForFirstConsumer",
          },
        }),
      );
      await page.route("**/uploads/local/bind", (r) => {
        assert.equal(
          calls.filter((c) => c.path.endsWith("/content")).length,
          0,
        );
        bindings.push(r.request().postDataJSON());
        return r.fulfill({
          status: 202,
          json: { job: "bind", state: "Pending" },
        });
      });
      await page.setViewportSize({ width: 390, height: 844 });
      const form = await openLocalUpload(
        page,
        discovered
          ? [
              {
                name: "local",
                isDefault: true,
                bindingMode: "WaitForFirstConsumer",
                uploadDefaults: {
                  state: "ready",
                  volumeMode: "Block",
                  accessModes: ["ReadWriteMany"],
                },
              },
            ]
          : [],
      );
      const start = form.getByRole("button", { name: "Start upload" });
      if (discovered) {
        assert.equal(await form.getByLabel("Volume mode").inputValue(), "");
        assert.ok(await start.isDisabled());
      } else await start.click();
      await form.getByLabel("Target node").fill("worker.example");
      await form.getByLabel(/Use this node/).check();
      assert.ok(await form.evaluate((e) => e.scrollWidth <= e.clientWidth + 1));
      if (discovered && process.env.UPLOAD_PREVIEW)
        await page.screenshot({ path: process.env.UPLOAD_PREVIEW });
      await (
        discovered
          ? start
          : form.getByRole("button", { name: "Continue upload" })
      ).click();
      await form.getByRole("button", { name: "View ready disk" }).waitFor();
      assert.deepEqual(bindings, [
        { expectedDiskUID: "disk-uploaded", placement },
      ]);
      const creates = calls.filter((c) => c.path.endsWith("/uploads"));
      assert.equal(creates.length, 1);
      assert.equal(creates[0].body.storageClass, discovered ? "local" : "");
      assert.equal(
        creates[0].body.volumeMode,
        discovered ? undefined : "Filesystem",
      );
      assert.deepEqual(
        calls.filter((c) => c.path.endsWith("/content")).map((c) => c.bytes),
        [Buffer.from("original bytes")],
      );
    },
  );
for (const stale of [false, true])
  test(
    "upload rejects incomplete defaults and halts before transfer, replaced " +
      stale,
    async (t) => {
      const { page, calls } = await fixture(t);
      let reads = 0;
      await page.route("**/uploads/local", (r) => {
        reads++;
        return r.fulfill({
          json: {
            uid: stale ? "other" : "disk-uploaded",
            phase: stale ? "UploadReady" : "",
            blockedReason: stale ? undefined : "ErrClaimNotValid",
            guidance: "CDI found no accessMode in StorageProfile local.",
          },
        });
      });
      const form = await openLocalUpload(page, [
        {
          name: "local",
          isDefault: true,
          uploadDefaults: { state: "missing" },
        },
        { name: "other", isDefault: true },
      ]);
      const start = form.getByRole("button", { name: "Start upload" });
      assert.ok(await start.isDisabled());
      await form.getByLabel("Storage class", { exact: true }).fill("local");
      const mode = form.getByLabel("Volume mode");
      assert.equal(await mode.inputValue(), "Filesystem");
      assert.ok(await mode.locator('option[value=""]').isDisabled());
      await start.click();
      await form
        .getByText(stale ? /Disk identity changed/ : /CDI found no accessMode/)
        .waitFor();
      await form.getByRole("button", { name: "Check disk status" }).waitFor();
      assert.equal(reads, 1);
      assert.equal(calls.filter((c) => c.path.endsWith("/content")).length, 0);
    },
  );

test("create a stopped VM directly from a ready imported disk with reviewed placement", async (t) => {
  const { page, calls, disks, nodes, vms } = await fixture(t, { touch: true });
  vms.length = 0;
  nodes.push({ ...nodes[0], name: "worker", arch: "amd64" });
  Object.assign(disks[0], {
    format: undefined,
    fluxOwner: "flux-system/root",
    provisioningNode: "worker",
  });
  const placement = {
    node: "worker",
    expectedNodeUID: "n1",
    architecture: "amd64",
    tolerations: [
      {
        key: "dedicated",
        value: "virt",
        operator: "Equal",
        effect: "NoSchedule",
      },
    ],
  };
  await page.route("**/placement/nodes/worker", (r) =>
    r.fulfill({ json: placement }),
  );
  await page.goto(base + "/#/disks");
  await page.getByRole("button", { name: "root", exact: true }).click();
  const d = page.getByRole("dialog");
  const action = page.getByRole("button", { name: "Create VM from disk" });
  await action.click();
  await d.getByRole("button", { name: "Cancel" }).click();
  await action.click();
  assert.equal(
    await d.getByLabel("Namespace", { exact: true }).inputValue(),
    "lab",
  );
  await d.getByLabel(/Use this node/).waitFor();
  assert.equal(
    await page
      .getByRole("button", { name: "AMD64", exact: true })
      .getAttribute("aria-pressed"),
    "true",
  );
  await d.getByLabel("VM name").fill("from-upload");

  assert.equal(await d.getByLabel(/Target node/).inputValue(), "worker");
  assert.ok(await d.getByRole("button", { name: "Review VM" }).isDisabled());
  await d.getByLabel(/Use this node/).check();
  assert.ok(await d.evaluate((e) => e.scrollWidth <= e.clientWidth + 1));
  if (process.env.DISK_VM_PREVIEW)
    await page.screenshot({ path: process.env.DISK_VM_PREVIEW });

  await d
    .getByRole("group", { name: "Boot disk" })
    .getByText("root", { exact: true })
    .waitFor();
  await nextVM(page);
  await d
    .locator(".vm-review")
    .getByText(/writes to the existing disk/)
    .waitFor();
  assert.equal(calls.filter((c) => c.method === "POST").length, 0);
  await d.getByRole("button", { name: "Create VM", exact: true }).click();
  await page.waitForURL(/#\/vms\?namespace=lab/);
  const writes = calls.filter((c) => c.method === "POST");
  assert.equal(writes.length, 1);
  assert.equal(writes[0].path, "/api/v1/namespaces/lab/vms");
  assert.deepEqual(writes[0].body, {
    name: "from-upload",
    architecture: "amd64",
    cpu: 2,
    memoryGiB: 2,
    disk: "root",
    expectedDiskUID: "disk-root",
    placement,
  });
});

test("disk shortcut respects access, readiness, identity and existing references", async (t) => {
  for (const scenario of [
    "viewer",
    "pending",
    "missing",
    "used",
    "iso",
    "blank",
    "ready",
  ]) {
    const { page, disks, vms } = await fixture(t, {
      writable: scenario !== "viewer",
    });
    if (scenario !== "used") vms.length = 0;
    if (scenario === "pending") disks[0].phase = "Pending";
    if (scenario === "missing") disks[0].uid = "";
    if (scenario === "iso") disks[0].format = "ISO";
    if (scenario === "blank") disks[0].blank = true;
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByRole("button", { name: "root", exact: true }).click();
    const d = page.getByRole("dialog");
    await page.getByRole("article").waitFor();
    const action = page.getByRole("button", { name: "Create VM from disk" });
    if (scenario === "ready") {
      await action.click();
      await d.getByLabel("VM name").fill("guest");

      await d
        .getByRole("group", { name: "Boot disk" })
        .getByText("root", { exact: true })
        .waitFor();
    } else if (scenario === "used" || scenario === "missing")
      assert.ok(await action.isDisabled(), scenario);
    else assert.equal(await action.count(), 0, scenario);
  }
});

test("a replaced boot disk keeps the review open and never retries by name", async (t) => {
  const { page, disks, vms } = await fixture(t);
  vms.length = 0;
  const writes = [];
  await page.route("**/namespaces/lab/vms", (r) => {
    writes.push(r.request().postDataJSON());
    return r.fulfill({
      status: 409,
      json: { message: "Boot disk changed. Select it again." },
    });
  });
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByRole("button", { name: "root", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "Create VM from disk" }).click();
  await dialog.getByLabel("VM name").fill("review");

  await nextVM(page);
  disks[0].uid = "replacement";
  await dialog.getByRole("button", { name: "Create VM", exact: true }).click();
  await dialog.getByText("Boot disk changed. Select it again.").waitFor();
  assert.deepEqual(
    writes.map((w) => w.expectedDiskUID),
    ["disk-root"],
  );
});

test("VM builder searches a large inventory, checks affinity and opens the exact guest", async (t) => {
  const { page, disks, vms } = await fixture(t);
  for (let i = 0; i < 505; i++)
    disks.push({
      ...disks[0],
      name: "image-" + i,
      uid: "id-" + i,
      format: undefined,
      storageClass: "local",
      provisioningNode: "old",
    });
  await page.route("**/image-504/boot-placement", (r) =>
    r.fulfill({
      json: {
        uid: "id-504",
        state: "restricted",
        nodes: [
          { name: "host-a", architecture: "amd64" },
          { name: "host-b", architecture: "amd64" },
        ],
      },
    }),
  );
  await page.route("**/namespaces/lab/vms", (r) => {
    const vm = r.request().postDataJSON();
    assert.equal(vm.expectedDiskUID, "id-504");
    vms.push({ ...vms[1], name: vm.name, uid: "new-id" });
    return r.fulfill({
      status: 201,
      json: { name: vm.name, namespace: "lab", uid: "new-id" },
    });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Create VM" }).click();
  const d = page.getByRole("dialog");
  await d.getByLabel("VM name").fill("new-guest");
  assert.ok(
    await d
      .getByRole("button", { name: "Select root", exact: true })
      .isDisabled(),
  );
  await d.getByPlaceholder("Search by name, class or node").fill("504");
  await d.getByRole("button", { name: "Select image-504" }).press("Enter");
  await d
    .getByText(/2 matching storage nodes/)
    .first()
    .waitFor();
  await d.getByRole("button", { name: "ARM64", exact: true }).click();
  assert.ok(await d.getByRole("button", { name: "Review VM" }).isDisabled());
  await d.getByRole("button", { name: "AMD64", exact: true }).click();
  await d.locator(".builder-pane").evaluate((e) => (e.scrollTop = 0));
  if (process.env.BUILDER_SHOT)
    await page.screenshot({ path: process.env.BUILDER_SHOT + ".png" });
  await page.setViewportSize({ width: 320, height: 710 });
  await d.getByRole("button", { name: "VM summary" }).click();
  assert.ok(
    await d.evaluate((e) =>
      [e, ...e.querySelectorAll(".builder-pane,.builder-side")].every(
        (x) => x.scrollWidth <= x.clientWidth + 1,
      ),
    ),
  );
  await d.getByRole("button", { name: "VM summary" }).click();
  if (process.env.BUILDER_SHOT)
    await page.screenshot({ path: process.env.BUILDER_SHOT + "-mobile.png" });
  await nextVM(page);
  await d.getByRole("button", { name: "Edit compute" }).click();
  await d.getByLabel("Virtual CPUs", { exact: true }).fill("4");
  await nextVM(page);
  await d.getByRole("button", { name: "Create VM", exact: true }).click();
  await page.waitForURL(/uid=new-id/);
});

test("denied VM creation preserves edits and reports incomplete placement evidence", async (t) => {
  const { page, vms } = await fixture(t);
  vms.length = 0;
  await page.route("**/root/boot-placement", (r) =>
    r.fulfill({ status: 403, json: { message: "Hidden" } }),
  );
  await page.route("**/namespaces/lab/vms", (r) =>
    r.fulfill({ status: 403, json: { message: "VM creation denied" } }),
  );
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Create VM" }).click();
  const d = page.getByRole("dialog");
  await d.getByLabel("VM name").fill("keep-settings");
  await d.getByRole("button", { name: "Select root" }).click();
  await d.getByText(/Storage placement unknown/).waitFor();
  await nextVM(page);
  await d.getByRole("button", { name: "Create VM" }).click();
  await d
    .getByRole("alert")
    .filter({ hasText: "VM creation denied" })
    .waitFor();
  await d.getByRole("button", { name: "Back", exact: true }).click();
  assert.equal(await d.getByLabel("VM name").inputValue(), "keep-settings");
  await d.getByRole("button", { name: "Change boot disk" }).waitFor();
});

const labBridge = {
  namespace: "lab",
  name: "lab-l2",
  uid: "lan-uid",
  resourceVersion: "7",
  bridge: "br0",
  fluxOwner: "flux-system/lab",
  managed: false,
  subnet: "192.168.50.0/23",
};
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

test("administration shell searches authorised resources by keyboard and returns to scope",async t=>{
 const {page,calls}=await fixture(t);await searchSources(page);
 await page.goto(base+"/#/disks?namespace=lab");
 const open=page.getByRole("button",{name:"Search Cluster Desk"});
 await open.waitFor();
 await page.keyboard.press("Control+k");
 const input=page.getByRole("combobox",{name:"Search resources and pages"});
 await input.fill("pi-vm");
 await page.getByRole("option",{name:/pi-vm/}).waitFor();
 await input.press("Enter");
 await page.waitForURL(/vm=pi-vm/);
 assert.match(page.url(),/uid=vm-running/);
 assert.match(page.url(),/namespace=lab/);
 await open.click();await input.fill("no-such-page-or-resource");await input.press("Escape");
 assert.ok(await open.evaluate(b=>b===document.activeElement));
 assert.equal(calls.filter(x=>x.method!=="GET").length,0);
});
test("administration shell scopes navigation and clears recent resources",async t=>{
 const {page}=await fixture(t);
 await page.goto(base+"/#/vms?namespace=lab&vm=pi-vm&target=lab&uid=vm-running&pane=Hardware");
 await page.getByRole("heading",{name:"pi-vm",exact:true}).first().waitFor();
 await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Recent",exact:true}).click();
 await page.locator("main").getByRole("link",{name:/pi-vm/}).first().waitFor();
 await page.getByRole("button",{name:"Clear recent"}).click();
 assert.equal(await page.locator("main").getByRole("link",{name:/pi-vm/}).count(),0);
 await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Disks",exact:true}).click();
 assert.match(page.url(),/namespace=lab/);
});
test("administration shell does not advertise search to a signed out session",async t=>{
 const {page}=await fixture(t,{loggedIn:false});
 await page.goto(base+"/#/dashboard");
 await page.getByRole("link",{name:/Sign in/}).waitFor();
 await page.keyboard.press("Meta+k");
 assert.equal(await page.getByRole("combobox",{name:"Search resources and pages"}).count(),0);
});

async function searchSources(page){
 await page.route("**/api/v1/storage/claims*",r=>r.fulfill({json:{state:"available",items:[]}}));
 await page.route("**/api/v1/certificates?*",r=>r.fulfill({json:{state:"available",items:[]}}));
 await page.route("**/api/v1/certificates",r=>r.fulfill({json:{state:"available",items:[]}}));
}
test("administration shell rejects replaced favourites and keeps shared login links private by default",async t=>{
 const {page,vms}=await fixture(t);
 const writes=[];
 let profile={revision:"0",columns:[],views:[],favourites:[]};
 await page.route("**/api/v1/session",r=>r.fulfill({json:{authenticated:true,mode:"managed",username:"operator",preferences:true,profileID:"shared",writable:false}}));
 await page.route("**/api/v1/desk/profile",r=>{
 if(r.request().method()==="PUT"){profile=r.request().postDataJSON();writes.push(profile);}
 return r.fulfill({json:profile});
 });
 await page.goto(base+"/#/vms?namespace=lab&target=lab&vm=pi-vm&uid=vm-running");
 await page.getByRole("button",{name:"Add to favourites",exact:true}).click();
 await page.getByRole("link",{name:"Favourites",exact:true}).click();
 await page.locator("main").getByRole("link",{name:/pi-vm/}).waitFor();
 await page.reload();
 await page.locator("main").getByRole("link",{name:/pi-vm/}).waitFor();
 assert.equal(writes.length,0);
 vms[0].uid="new-identity";
 await page.getByRole("button",{name:"Refresh",exact:true}).first().click();
 await page.getByText("Unavailable in this scope").waitFor();
 assert.equal(await page.locator("main").getByText(/pi-vm/).count(),0);
 await page.getByLabel("Shared with this login").check();
 await page.getByText("No favourites yet").waitFor();
 await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Disks",exact:true}).click();
 const saved=page.waitForResponse(r=>r.url().endsWith("/desk/profile")&&r.request().method()==="PUT");
 await page.getByRole("button",{name:"Add to favourites",exact:true}).click();
 await saved;
 assert.deepEqual(writes[0].favourites.map(f=>f.url),["#/disks?namespace=lab"]);
});
test("administration shell distinguishes duplicate names and opens an action without submitting it",async t=>{
 const {page,vms,calls}=await fixture(t);await searchSources(page);
 vms.push({...vms[0],namespace:"other",uid:"other-uid"});
 await page.goto(base+"/#/dashboard");
 await page.getByRole("button",{name:"Search Cluster Desk"}).waitFor();
 await page.keyboard.press("Meta+k");
 const input=page.getByRole("combobox",{name:"Search resources and pages"});
 await input.fill("pi-vm");
 await page.getByRole("option",{name:/pi-vm.*other/}).waitFor();
 assert.equal(await page.getByRole("option",{name:/pi-vm/}).count(),2);
 await input.fill("other pi-vm");
 await input.press("Enter");
 await page.waitForURL(/uid=other-uid/);
 await page.getByRole("button",{name:"Search Cluster Desk"}).click();
 await input.fill("Upload image");
 await input.press("Enter");
 await page.getByRole("dialog",{name:"Upload local image"}).waitFor();
 assert.equal(calls.filter(x=>x.method!=="GET").length,0);
});
test("administration shell keeps namespace context and checks narrow layouts",async t=>{
 const {page}=await fixture(t);await searchSources(page);
 await page.goto(base+"/#/disks?namespace=lab");
 await page.getByRole("button",{name:"Search Cluster Desk"}).waitFor();
 await page.goto(base+"/");
 await page.waitForURL(/dashboard\?namespace=lab/);
 await page.goto(base+"/#/vms?namespace=lab");
 await page.getByRole("button",{name:"pi-vm",exact:true}).first().waitFor();
 for(const width of [1440,1024,390,320]){
 await page.setViewportSize({width,height:900});
 const check=async name=>{
 assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),name+" "+width);
 if(process.env.DESK_SHOTS)await page.screenshot({path:process.env.DESK_SHOTS+"/"+name+"-"+width+".png"});
 };
 await check("inventory");
 await page.getByRole("button",{name:"Search Cluster Desk"}).click();
 await page.getByRole("option",{name:/pi-vm/}).waitFor();
 await check("search");
 await page.keyboard.press("Escape");
 }
});

test("administration appearance follows system changes, saves explicit choices and spans pages", async (t) => {
  const { page } = await deskBrowser(t, false);
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto(base + "/#/disks");
  const picker = page.getByRole("combobox", { name: "Colour theme" });
  await picker.waitFor();
  const scheme = async (dark) =>
    page.waitForFunction(
      (d) => document.documentElement.classList.contains("vm-dark") === d,
      dark,
    );
  await scheme(true);
  await page.emulateMedia({ colorScheme: "light" });
  await scheme(false);
  const saved = () =>
    page.waitForResponse(
      (r) =>
        r.url().endsWith("/desk/profile") && r.request().method() === "PUT",
    );
  await Promise.all([saved(), picker.selectOption("dark")]);
  await scheme(true);
  await page.goto(base + "/#/settings");
  await page.getByRole("radio", { name: "Dark", exact: true }).waitFor();
  assert.ok(
    await page.getByRole("radio", { name: "Dark", exact: true }).isChecked(),
  );
  await Promise.all([
    saved(),
    page.getByRole("radio", { name: "Light", exact: true }).check(),
  ]);
  await scheme(false);
  assert.equal(await picker.inputValue(), "light");
  await page.emulateMedia({ colorScheme: "dark" });
  await scheme(false);
  await page.reload();
  await picker.waitFor();
  assert.equal(await picker.inputValue(), "light");
});
test("administration appearance preserves explicit legacy light and dark preferences", async (t) => {
  const { page } = await deskBrowser(t, false);
  let dark = false;
  await page.route("**/api/v1/desk/profile", (r) =>
    r.fulfill({
      json: { revision: "0", columns: [], views: [], favourites: [], dark },
    }),
  );
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto(base + "/#/disks");
  const picker = page.getByRole("combobox", { name: "Colour theme" });
  assert.equal(await picker.inputValue(), "light");
  dark = true;
  await page.emulateMedia({ colorScheme: "light" });
  await page.reload();
  assert.equal(await picker.inputValue(), "dark");
});
test("administration appearance stays usable when browser storage is unavailable", async (t) => {
  const { page } = await fixture(t);
  await page.addInitScript(() =>
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new Error("Unavailable");
      },
    }),
  );
  await page.goto(base + "/#/dashboard");
  const picker = page.getByRole("combobox", { name: "Colour theme" });
  await picker.selectOption("dark");
  assert.ok(
    await page.locator("html").evaluate((x) => x.classList.contains("vm-dark")),
  );
  await page.goto(base + "/#/disks");
  assert.equal(await picker.inputValue(), "dark");
});

test("administration appearance on a shared login is scoped to this browser, actor and cluster", async (t) => {
  const { page } = await deskBrowser(t, false);
  let clusterName = "Sydney",
    username = "operator",
    writes = 0;
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        preferences: true,
        profileID: username,
        username,
        clusterName,
        role: "viewer",
        writable: false,
      },
    }),
  );
  page.on("request", (r) => {
    if (r.method() === "PUT" && r.url().endsWith("/desk/profile")) writes++;
  });
  await page.goto(base + "/#/disks");
  const picker = page.getByRole("combobox", { name: "Colour theme" });
  await picker.selectOption("dark");
  await page.reload();
  assert.equal(await picker.inputValue(), "dark");
  clusterName = "Melbourne";
  await page.reload();
  assert.equal(await picker.inputValue(), "system");
  clusterName = "Sydney";
  username = "reader";
  await page.reload();
  assert.equal(await picker.inputValue(), "system");
  assert.equal(writes, 0);
});

const accountIdentity = (extra) => ({
  mode: "managed",
  authenticated: false,
  writable: false,
  uploadConfigured: false,
  loginURL: "",
  authMethod: "password",
  setupRequired: false,
  writeNamespaces: [],
  ...extra,
});
const signedInIdentity = accountIdentity({
  authenticated: true,
  writable: true,
  uploadConfigured: true,
  username: "admin",
  role: "administrator",
  allNamespaceAdmin: true,
});

test("built-in accounts sign in inside the shell, throttle and return to the same page", async (t) => {
  const { page } = await fixture(t);
  let signedIn = false,
    failures = 0;
  const posts = [];
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({ json: signedIn ? signedInIdentity : accountIdentity() }),
  );
  await page.route("**/auth/**", (r) => {
    const request = r.request(),
      path = new URL(request.url()).pathname;
    posts.push({ path, csrf: request.headers()["x-clusterdesk-request"] });
    if (path === "/auth/password") {
      if (request.postDataJSON().password !== "correct horse battery") {
        failures++;
        return failures >= 2
          ? r.fulfill({
              status: 429,
              headers: { "Retry-After": "2" },
              json: { message: "Too many attempts. Try again later." },
            })
          : r.fulfill({
              status: 401,
              json: { message: "Username or password is incorrect." },
            });
      }
      signedIn = true;
      return r.fulfill({ status: 204 });
    }
    signedIn = false;
    return r.fulfill({ status: 204 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("heading", { name: "Sign in" }).waitFor();
  await page.getByText("Not signed in").waitFor();
  assert.equal(
    await page
      .getByRole("navigation", { name: "Main navigation" })
      .getByRole("link")
      .count(),
    0,
  );
  const password = page.getByLabel("Password", { exact: true });
  const submit = page.getByRole("button", { name: "Sign in" });
  await page.getByLabel("Username").fill("admin");
  await password.fill("wrong password");
  await submit.click();
  await page
    .getByRole("alert")
    .getByText("Username or password is incorrect.")
    .waitFor();
  assert.equal(await password.inputValue(), "");
  assert.equal(
    await page.evaluate(() => document.activeElement?.id),
    "sign-in-password",
  );
  await password.fill("still wrong");
  await submit.click();
  await page.getByText(/Try again in \d s\./).waitFor();
  assert.equal(await submit.isDisabled(), true);
  await page.waitForFunction(
    () => !document.querySelector(".sign-in .submit")?.disabled,
  );
  await page.getByRole("button", { name: "Show password" }).click();
  assert.equal(await password.getAttribute("type"), "text");
  await password.fill("correct horse battery");
  await submit.click();
  await page.getByRole("heading", { name: "Virtual machines" }).waitFor();
  assert.ok(posts.length >= 3 && posts.every((p) => p.csrf === "1"));
  await page.getByText("administrator", { exact: true }).waitFor();

  // An ended session keeps the route and says where sign-in returns.
  signedIn = false;
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await page.getByText("Your session ended.").waitFor();
  await page.getByText("Returns to Virtual machines in lab").waitFor();
  assert.equal(new URL(page.url()).hash, "#/vms?namespace=lab");
  await page.getByLabel("Username").fill("admin");
  await password.fill("correct horse battery");
  await submit.click();
  await page.getByRole("heading", { name: "Virtual machines" }).waitFor();

  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByText("Signed out.").waitFor();
});

function setupRoutes(page, state) {
  page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json:
        state.stage === "setup"
          ? accountIdentity({ setupRequired: true, setupAccess: state.access || "code" })
          : signedInIdentity,
    }),
  );
  return page.route("**/auth/setup", (r) => {
    const body = r.request().postDataJSON();
    state.posts.push(body);
    if (state.access === "open" && body.token === "" && state.timedOut)
      return r.fulfill({
        status: 403,
        json: { message: "Setup timed out. Restart Cluster Desk to open it again." },
      });
    if (!(state.access === "open" && body.token === "") && body.token !== "cd-setup-AAAA-BBBB-CCCC-DDDD")
      return r.fulfill({
        status: 403,
        json: {
          message:
            "That setup code is not valid or has expired. For a new link, run clusterdesk setup-code in the Cluster Desk pod.",
        },
      });
    state.stage = "in";
    return r.fulfill({
      status: 201,
      json: {
        username: body.username,
        temporaryPasswords: state.temporary || [],
      },
    });
  });
}

test("first run creates the administrator without any code at phone width", async (t) => {
  const { page } = await fixture(t, { touch: true });
  const state = {
    stage: "setup",
    access: "open",
    posts: [],
    temporary: [{ username: "ops", role: "operator", password: "K7QM-2XPD-9RTA-W4HN" }],
  };
  await setupRoutes(page, state);
  await page.goto(base + "/");
  await page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
  assert.equal(await page.getByLabel("Setup code").count(), 0);
  assert.equal(await page.getByText("kubectl").count(), 0);
  assert.equal(await page.getByLabel("Username").inputValue(), "admin");
  const password = page.getByLabel("Password", { exact: true });
  await password.fill("kubernetes-lab-1");
  assert.equal(await page.locator(".rules li.met").count(), 1);
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByText("Choose a stronger password.").waitFor();
  assert.equal(state.posts.length, 0);
  await page.getByRole("button", { name: "Show password" }).click();
  assert.equal(await password.getAttribute("type"), "text");
  await password.fill("correct horse battery");
  assert.equal(await page.locator(".rules li.met").count(), 2);
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByRole("heading", { name: "Hand over temporary passwords" }).waitFor();
  assert.deepEqual(state.posts, [
    { token: "", username: "admin", password: "correct horse battery" },
  ]);
  await page.getByText("K7QM-2XPD-9RTA-W4HN").waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  );
  await page.getByRole("button", { name: "Continue to Cluster Desk" }).click();
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  assert.equal(await page.getByText("K7QM-2XPD-9RTA-W4HN").count(), 0);
});

test("the password rules say which rule fails and why", async (t) => {
  const { page } = await fixture(t);
  const state = { stage: "setup", access: "open", posts: [] };
  await setupRoutes(page, state);
  await page.goto(base + "/");
  const password = page.getByLabel("Password", { exact: true });
  const failed = page.locator(".rules li.failed");
  // Still typing towards 12 characters is not a failure yet.
  await password.fill("short");
  assert.equal(await failed.count(), 0);
  // A common word fails at once, and the rule names it.
  await password.fill("kubernetes-lab-1");
  assert.equal(await failed.count(), 1);
  assert.match(await failed.innerText(), /“kubernetes”/);
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByText("Choose a stronger password.").waitFor();
  await page.getByText("Remove “kubernetes”. It's too easy to guess.").waitFor();
  // Your own username counts too.
  await page.getByLabel("Username").fill("pi-admin");
  await password.fill("pi-admin-likes-tea");
  assert.match(await failed.innerText(), /username/);
  // Too short becomes a failure only after trying to submit.
  await password.fill("tea-time");
  await page.getByRole("button", { name: "Create account" }).click();
  assert.equal(await failed.count(), 1);
  assert.match(await failed.innerText(), /12 characters/);
  await page.getByText("Use at least 12 characters.").waitFor();
  assert.equal(state.posts.length, 0);
});

test("setup that timed out says to restart, and never asks for a code", async (t) => {
  const { page } = await fixture(t);
  // The window closes while the form is open.
  const state = { stage: "setup", access: "open", posts: [], timedOut: true };
  await setupRoutes(page, state);
  await page.goto(base + "/");
  await page.getByLabel("Password", { exact: true }).fill("correct horse battery");
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByRole("heading", { name: "Setup timed out" }).waitFor();
  await page.getByText("Restart the computer it runs on").waitFor();
  assert.equal(await page.getByLabel("Setup code").count(), 0);
  await page.getByText("Restart only Cluster Desk").click();
  const command = page.getByText("kubectl -n cluster-desk rollout restart deploy/cluster-desk");
  await command.waitFor();
  // The whole command is visible at desktop width, not cut off.
  assert.ok(await command.evaluate((e) => e.scrollWidth <= e.clientWidth));
  assert.ok(await command.evaluate((e) => e.getBoundingClientRect().right <= e.parentElement.getBoundingClientRect().right));

  // A page opened after the window closed goes straight to the same screen.
  const later = await fixture(t);
  await setupRoutes(later.page, { stage: "setup", access: "expired", posts: [] });
  await later.page.goto(base + "/");
  await later.page.getByRole("heading", { name: "Setup timed out" }).waitFor();
  await later.page.getByRole("button", { name: "I've restarted it" }).waitFor();
  // A setup-code link still works after the window closed.
  const linked = await fixture(t);
  const viaLink = { stage: "setup", access: "expired", posts: [] };
  await setupRoutes(linked.page, viaLink);
  await linked.page.goto(base + "/welcome#code=cd-setup-AAAA-BBBB-CCCC-DDDD");
  await linked.page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
  await linked.page.getByLabel("Password", { exact: true }).fill("correct horse battery");
  await linked.page.getByRole("button", { name: "Create account" }).click();
  await linked.page.waitForFunction(() => !document.querySelector(".sign-in"));
  assert.equal(viaLink.posts[0].token, "cd-setup-AAAA-BBBB-CCCC-DDDD");
});

test("installs that use a setup code take it from the link or the field", async (t) => {
  const { page } = await fixture(t);
  const state = { stage: "setup", posts: [] };
  await setupRoutes(page, state);
  // The code leaves the address bar and history at once.
  await page.goto(base + "/welcome#code=cd-setup-ZZZZ-ZZZZ-ZZZZ-ZZZZ");
  await page.waitForFunction(() => location.pathname + location.hash === "/");
  await page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
  await page.getByLabel("Password", { exact: true }).fill("correct horse battery");
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByRole("alert").getByText("This link has expired or was already used.").waitFor();
  const code = page.getByLabel("Setup code");
  await page.waitForFunction(() => document.activeElement?.id === "setup-code");
  await page.getByText("kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code").waitFor();
  assert.equal(await code.inputValue(), "");

  // Pasting the whole new link works too.
  await code.fill("https://pi5.example.test/welcome#code=cd-setup-AAAA-BBBB-CCCC-DDDD");
  await page.getByRole("button", { name: "Create account" }).click();
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
  assert.equal(state.posts.at(-1).token, "cd-setup-AAAA-BBBB-CCCC-DDDD");

  // Without any link the code field shows from the start.
  const second = await fixture(t);
  await setupRoutes(second.page, { stage: "setup", posts: [] });
  await second.page.goto(base + "/");
  await second.page.getByRole("heading", { name: "Welcome to Cluster Desk" }).waitFor();
  await second.page.getByLabel("Setup code").waitFor();
  await second.page.getByRole("button", { name: "Create account" }).click();
  assert.equal(await second.page.evaluate(() => document.activeElement?.id), "setup-code");
});

test("a temporary password unlocks only the password change", async (t) => {
  const { page, calls } = await fixture(t);
  let changed = false;
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: changed
        ? { ...signedInIdentity, username: "ops", role: "operator" }
        : accountIdentity({ mustChangePassword: true, username: "ops", role: "operator" }),
    }),
  );
  await page.route("**/auth/password/change", (r) => {
    const body = r.request().postDataJSON();
    if (body.current !== "K7QM-2XPD-9RTA-W4HN")
      return r.fulfill({ status: 403, json: { message: "Current password is incorrect." } });
    changed = true;
    return r.fulfill({ status: 204 });
  });
  await page.goto(base + "/");
  await page.getByRole("heading", { name: "Choose a new password" }).waitFor();
  assert.ok(!calls.some((c) => c.path.endsWith("/inventory")));
  await page.getByLabel("Temporary password").fill("wrong");
  await page.getByLabel("New password", { exact: true }).fill("a fresh long passphrase");
  await page.getByLabel("Confirm new password").fill("a fresh long passphrase");
  await page.getByRole("button", { name: "Update password" }).click();
  await page.getByText("Current password is incorrect.").waitFor();
  await page.getByLabel("Temporary password").fill("K7QM-2XPD-9RTA-W4HN");
  await page.getByRole("button", { name: "Update password" }).click();
  await page.getByRole("heading", { name: "Dashboard" }).waitFor();
});
test("resource workspace keeps the filtered disk route and refuses a replacement", async (t) => {
  const { page, disks, calls } = await fixture(t);
  await page.goto(base + "/#/disks?namespace=lab");
  await page.getByLabel("Search resources").fill("root");
  // Wait for Playwright to observe the history.replaceState event before
  // capturing the return URL. The input event can arrive first on Linux.
  await page.waitForURL((url) =>
    new URLSearchParams(url.hash.split("?")[1]).get("q") === "root",
  );
  const original = page.url();
  await page.getByRole("button", { name: "root", exact: true }).click();
  await page.getByRole("heading", { level: 1, name: "root" }).waitFor();
  assert.match(page.url(), /uid=disk-root/);
  assert.equal(await page.getByRole("dialog").count(), 0);
  await page.reload();
  await page.getByRole("button", { name: "Attach to VM" }).waitFor();
  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "Back to Disks" })
    .click();
  await page.waitForURL(original);
  assert.equal(await page.getByLabel("Search resources").inputValue(), "root");
  await page.goBack();
  disks[0].uid = "different";
  await page.reload();
  await page.getByRole("heading", { name: "Resource unavailable" }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Attach to VM" }).count(),
    0,
  );
  assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
});

test("Host nodes compare usage without treating missing readings as zero", async (t) => {
  const { page, nodes } = await fixture(t);
  nodes.push({
    ...nodes[0], name: "worker", cpuUsedCores: 0, memoryUsedGiB: 5,
    capacityBasis: "allocatable",
  });
  await page.goto(base + "/#/nodes");
  const host = page.getByRole("row").filter({ hasText: "worker" });
  await host.waitFor();
  assert.match(await host.innerText(), /125%/);
  assert.match(await host.innerText(), /\b0%/);
  const missing = page.getByRole("row").filter({ hasText: "pi5" });
  assert.doesNotMatch(await missing.innerText(), /0%/);
  assert.match(await missing.innerText(), /Unavailable/);
  await page.getByRole("button", { name: "worker", exact: true }).click();
  await page.getByRole("heading", { name: "worker" }).waitFor();
  assert.match(await page.locator("main").innerText(), /allocatable/i);
  assert.match(await page.locator("main").innerText(), /125%/);
});

test("resource workspace links hosts and guests while retaining namespace scope", async (t) => {
  const { page } = await fixture(t, { touch: true });
  await page.goto(base + "/#/nodes?namespace=lab");
  await page.getByRole("button", { name: "pi5", exact: true }).click();
  await page.getByRole("heading", { level: 1, name: "pi5" }).waitFor();
  await page.getByRole("main").getByRole("link", { name: /pi-vm/ }).click();
  assert.match(page.url(), /uid=vm-running/);
  assert.match(page.url(), /namespace=lab/);
  await page.goBack();
  await page.getByRole("heading", { level: 1, name: "pi5" }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});

test("resource workspace preserves module kind filters and checks UID, kind and scope before displaying an item", async (t) => {
  const { page, calls } = await fixture(t, { writable: false });
  const item = {
    namespace: "lab",
    kind: "Deployment",
    name: "worker",
    uid: "deployment-v1",
    status: "Ready",
    detail: "Original deployment",
    fields: {},
  };
  await page.route("**/api/v1/modules/workloads*", (r) =>
    r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
  );
  const parent = base + "/#/workloads?namespace=lab&kind=Deployment";
  await page.goto(parent);
  await page.getByRole("button", { name: "worker", exact: true }).click();
  await page.getByRole("heading", { level: 1, name: "worker" }).waitFor();
  const url = page.url();
  assert.match(url, /itemKind=Deployment/);
  await page.getByRole("link", { name: "Back to Workloads" }).click();
  await page.waitForURL(parent);
  for (const changed of [
    url.replace("target=lab", "target=other"),
    url.replace("itemKind=Deployment", "itemKind=Pod"),
    url.replace("uid=deployment-v1", "uid=stale"),
  ]) {
    await page.goto(changed);
    await page.getByRole("heading", { name: "Resource unavailable" }).waitFor();
    assert.equal(await page.getByText("Original deployment").count(), 0);
  }
  assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
});
test("resource workspace preserves a failed expansion in a focused drawer and closes on success", async (t) => {
  const { page, disks } = await fixture(t, { touch: true });
  Object.assign(disks[0], { claimRequest: "24Gi", provisioningNode: "pi5" });
  let writes = 0;
  await page.route("**/disks/root/management**", (r) => {
    if (r.request().method() === "GET")
      return r.fulfill({ json: storageReview });
    assert.equal(r.request().postDataJSON().capacityGiB, 30);
    return ++writes === 1
      ? r.fulfill({
          status: 422,
          json: { message: "Review requested capacity" },
        })
      : r.fulfill({ status: 202, json: {} });
  });
  await page.goto(
    base + "/#/disks?namespace=lab&item=root&target=lab&uid=disk-root",
  );
  await page.getByRole("button", { name: "Expand claim" }).waitFor();
  assert.match(
    await page.getByRole("link", { name: /View claim/ }).getAttribute("href"),
    /scope=lab&claim=root/,
  );
  assert.match(
    await page
      .getByRole("link", { name: "pi5", exact: true })
      .getAttribute("href"),
    /item=pi5/,
  );
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  assert.ok(await page.getByRole("button",{name:"Create VM from disk"}).evaluate(el=>el.scrollWidth<=el.clientWidth));
  if (process.env.RESOURCE_SHOTS) {
    for (const width of [320, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      await page.screenshot({
        path: process.env.RESOURCE_SHOTS + "-" + width + ".png",
        fullPage: true,
      });
    }
    await page.setViewportSize({ width: 320, height: 720 });
  }
  await page.getByRole("button", { name: "Expand claim" }).click();
  const d = page.getByRole("dialog", { name: "Expand claim" });
  await d.getByLabel(/New claim size/).fill("30");
  await d.getByRole("button", { name: "Request expansion" }).click();
  await d.getByText("Review requested capacity").waitFor();
  assert.equal(await d.getByLabel(/New claim size/).inputValue(), "30");
  await d.getByRole("button", { name: "Request expansion" }).click();
  await d.waitFor({ state: "detached" });
  await page.getByText(/Expansion requested/).waitFor();
  await page.getByRole("button", { name: "Expand claim" }).waitFor();
  assert.equal(writes, 2);
});

test("workload edits retain the draft after input validation fails", async (t) => {
  const { page } = await fixture(t);
  const item = {
    namespace: "lab",
    kind: "Deployment",
    name: "worker",
    uid: "deployment-v1",
    status: "Ready",
    detail: "Original deployment",
    fields: {},
  };
  await page.route("**/api/v1/modules/workloads*", (r) =>
    r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
  );
  await page.route("**/workloads/deployments/worker", (r) =>
    r.fulfill({
      json: {
        ...item,
        resourceVersion: "1",
        actions: ["scale"],
        containers: [],
        replicas: 1,
        revisions: [],
      },
    }),
  );
  await page.route("**/workloads/deployments/worker/actions", (r) =>
    r.fulfill({
      status: 422,
      json: { message: "Choose a smaller replica count." },
    }),
  );
  await page.goto(base + "/#/workloads?namespace=lab");
  await page.getByRole("button", { name: "worker", exact: true }).click();
  await page.getByRole("button", { name: "Scale", exact: true }).click();
  const d = page.getByRole("dialog");
  await d.getByLabel("Desired replicas").fill("99");
  await d.getByRole("button", { name: "Confirm scale" }).click();
  await d
    .getByRole("alert")
    .filter({ hasText: "Choose a smaller replica count." })
    .waitFor();
  assert.equal(await d.getByLabel("Desired replicas").inputValue(), "99");
});
test("inventory presentation persists per table and explicit URL order wins", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/disks?namespace=lab");
  const settings = page.getByRole("button", {
    name: "Table settings for disks",
  });
  await settings.click({ timeout: 3000 });
  await page.getByLabel("Compact rows").check();
  await page.getByLabel("Show Storage class").uncheck();
  await page.getByLabel("Capacity width").selectOption("240");
  await page.getByRole("button", { name: "Move Capacity earlier" }).click();
  await page.getByLabel("Group rows by").selectOption("status");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Sort by Capacity" }).click();
  await page.goto(base + "/#/nodes");
  await page.getByRole("button", { name: "Table settings for nodes" }).click();
  assert.equal(await page.getByLabel("Compact rows").isChecked(), false);
  await page.keyboard.press("Escape");
  await page.goto(base + "/#/disks?namespace=lab");
  await page.locator('th[aria-sort="ascending"]').waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Sort by Storage class" }).count(),
    0,
  );
  assert.match(await page.locator("thead th:has(button)").nth(1).innerText(), /Capacity/);
  await settings.click();
  assert.ok(await page.getByLabel("Compact rows").isChecked());
  assert.equal(await page.getByLabel("Capacity width").inputValue(), "240");
  assert.equal(await page.getByLabel("Group rows by").inputValue(), "status");
  await page.keyboard.press("Escape");
  await page.goto(base + "/#/disks?sort=capacity:desc");
  await page.locator('th[aria-sort="descending"]').waitFor();
  await settings.click();
  await page.getByRole("button", { name: "Reset view" }).click();
  assert.ok(await page.getByLabel("Show Storage class").isChecked());
  assert.equal(await page.getByLabel("Capacity width").inputValue(), "0");
  assert.equal(await page.getByLabel("Group rows by").inputValue(), "");
  await page.keyboard.press("Escape");
  assert.equal(await page.locator("th[aria-sort]").count(), 0);
});

test("VM bulk review excludes selected rows outside the page until explicitly included", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].status = "Stopped";
  const writes = [];
  await page.route("**/vms/*/start", (r) => {
    writes.push(r.request().headers()["x-clusterdesk-vm-uid"]);
    return r.fulfill({ status: 202 });
  });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByLabel("Select VMs on this page").check();
  await page.getByLabel("Search resources").fill("debian-test");
  await page
    .getByRole("button", { name: "Show selected" })
    .click({ timeout: 3000 });
  await page
    .getByRole("dialog")
    .getByText("lab/pi-vm", { exact: true })
    .waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Start", exact: true }).click();
  await page.getByText("1 eligible · 1 skipped").waitFor();
  const include = page.getByLabel("Include 1 selected VM outside this page");
  await include.check();
  await page.getByText("2 eligible · 0 skipped").waitFor();
  await include.uncheck();
  await page.getByRole("button", { name: "Start 1 VM", exact: true }).click();
  await page.getByText("Accepted", { exact: true }).waitFor();
  assert.deepEqual(writes, ["vm-stopped"]);
});

test("VM inventories keep optional navigation and display defaults without keeping selections", async (t) => {
  const { page, vms } = await fixture(t);
  for (let i = 0; i < 19; i++)
    vms.push({ ...vms[0], name: "node-" + i, uid: "node-" + i });
  await page.goto(base + "/#/vms?namespace=lab");
  await page.getByRole("button", { name: "Explorer", exact: true }).click();
  await page
    .getByRole("complementary", { name: "VM inventory explorer" })
    .waitFor();
  await page.getByRole("button", { name: "Collapse inventory" }).click();
  await page
    .getByLabel("Rows per page for virtual machines")
    .selectOption("10");
  await page
    .getByRole("button", { name: "Table settings for virtual machines" })
    .click();
  await page.getByLabel("Show Guest architecture").uncheck();
  await page.getByLabel("Compact rows").check();
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await page.getByRole("button", { name: /Stopped 1/ }).click();
  await page.getByLabel("Select lab/debian-test").check();
  await page.goto(base + "/#/vms?namespace=lab");
  await page.reload();
  await page.getByText("Page 1 of 3").waitFor();
  assert.equal(
    await page.getByRole("group", { name: "VM actions" }).count(),
    0,
  );
  assert.equal(
    await page
      .getByRole("button", { name: "Sort by Guest architecture" })
      .count(),
    0,
  );
  assert.equal(await page.locator(".resource-grid.table-dense").count(), 1);
  await page
    .getByRole("button", { name: "Open guest settings" })
    .first()
    .focus();
  await page.getByRole("tooltip").getByText("lab/pi-vm").waitFor();
  await page.keyboard.press("Escape");
  assert.equal(await page.getByRole("tooltip").count(), 0);
});

test("a favourite follows the active scope without losing its resource identity", async t=>{
 const {page}=await fixture(t);
 await page.goto(base+"/#/disks");
 await page.getByRole("button",{name:"Favourite resource",exact:true}).first().click();
 await page.goto(base+"/#/favourites?namespace=lab");
 const link=page.locator("main").getByRole("link",{name:/root/});
 await link.click();
 await page.waitForURL(/item=root/);
 const q=new URLSearchParams(page.url().split("?")[1]);
 assert.equal(q.get("namespace"),"lab");
 assert.equal(q.get("uid"),"disk-root");
 await page.goto(base+"/#/favourites?namespace=other");
 await page.getByText("Unavailable in this scope").waitFor();
 assert.equal(await page.locator("main").getByRole("link",{name:/root/}).count(),0);
});

test("Marketplace installed viewers expose only trusted version transitions", async (t) => {
  const { page } = await fixture(t);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({
      json: {
        ...extensionInventory,
        items: [{ ...extensionCurrent, version: "1.9.0" }],
        offers: ["1.10.0", "1.9.0", "1.8.0", "1.7.0"].map((version) => ({
          name: "backups",
          version,
          description: "Backup status",
          manifest: extensionManifest,
          signature: extensionSignature,
          signer: version === "1.7.0" ? "a".repeat(64) : extensionSigner,
        })),
      },
    }),
  );
  await page.goto(base + "/#/marketplace");
  const button = (name) => page.getByRole("button", { name, exact: true });
  await button("Installed resource viewers").click();
  await button("backups").click();
  await button("Upgrade to 1.10.0").waitFor({ timeout: 3000 });
  assert.equal(
    await page.getByRole("button", { name: /^(Upgrade|Roll back) to/ }).count(),
    2,
  );
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await button("Roll back to 1.8.0").click();
  await page
    .getByRole("heading", { name: "backups 1.8.0", exact: true })
    .waitFor({ timeout: 3000 });
});

test("Marketplace history loads on demand and excludes unrelated activity", async (t) => {
  const { page } = await fixture(t);
  let reads = 0;
  await page.route("**/api/v1/activity*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    assert.equal(params.get("category"), "marketplace");
    assert.equal(params.get("limit"), "100");
    reads++;
    if (reads === 2) {
      assert.equal(params.get("cursor"), "earlier");
      return route.fulfill({ json: { items: [{
        time: "2026-12-11T05:00:02Z", actor: "local", namespace: "cert-manager",
        action: "Marketplace installation ready", status: 200,
        resource: "earlier-install", requestId: "older",
      }] } });
    }
    return route.fulfill({
      json: {
        next: "earlier",
        items: [
          "Marketplace installation ready",
          "Marketplace remove ready",
          "POST /api/v1/catalog/cert-manager/git-change/upgrade/commit",
          "POST vms",
        ].map((action, index) => ({
          action,
          time: "2026-12-12T05:00:02Z",
          actor: "local",
          resource: "cert-manager",
          namespace: "cert-manager",
          status: 200,
          requestId: String(index),
        })),
      },
    });
  });
  await page.goto(base + "/#/marketplace");
  const history = page.getByRole("button", { name: "Marketplace history" });
  await history.waitFor({ timeout: 3000 });
  assert.equal(reads, 0);
  await history.click();
  await page
    .getByText("Installation verified", { exact: true })
    .waitFor({ timeout: 4000 });
  await page.getByText("cert-manager removal · ready").waitFor({ timeout: 3500 });
  await page.getByText("Commit cert-manager upgrade in Git").waitFor({ timeout: 3500 });
  assert.equal(await page.locator(".activity-list li").count(), 3);
  assert.equal(reads, 1);
  const older = page.getByRole("button", { name: "Load older activity" });
  await older.click();
  await page.getByText("earlier-install").waitFor();
  assert.equal(await page.locator(".activity-list li").count(), 4);
  assert.equal(await older.count(), 0);
  assert.equal(reads, 2);
});

test("Marketplace removes stale controller actions on incomplete dependency review", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/git/connection", (route) =>
    route.fulfill({ json: { enabled: false, configured: false } }),
  );
  let reads = 0;
  await page.route("**/api/v1/catalog", (route) =>
    route.fulfill({
      json: {
        entries: [
          {
            id: "cert-manager",
            moduleId: "certificates",
            name: "cert-manager",
            description: "Issue certificates",
            version: "v1.21.3",
            state: "detected",
            checks: [],
          },
        ],
      },
    }),
  );
  await page.route("**/api/v1/catalog/cert-manager/plan", (route) => {
    const blocked = ++reads > 1;
    return route.fulfill({
      json: {
        package: "cert-manager",
        version: "v1.21.3",
        state: "ready",
        owner: "Flux",
        effects: [],
        recovery: [],
        checks: [
          {
            resource: "Removal preflight",
            state: blocked ? "Blocked" : "No dependents observed",
          },
          { resource: "Issuers", state: blocked ? "Unknown" : "None observed" },
        ],
        ...(blocked
          ? {}
          : {
              change: "rollback",
              filename: "patches.json",
              manifest: '{"patches":[]}',
            }),
      },
    });
  });
  await page.goto(base + "/#/marketplace");
  await page
    .getByRole("button", { name: /View package: cert-manager/ })
    .click();
  await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
  const download = page.getByRole("button", {
    name: "Download GitOps patches",
  });
  await download.waitFor({ timeout: 4000 });
  await page.getByRole("button", { name: "Refresh lifecycle report" }).click();
  await page.getByText("Blocked", { exact: true }).waitFor({ timeout: 4000 });
  assert.equal(await download.count(), 0);
  await page.getByText("Review dependencies").click();
  await page.getByText("Unknown", { exact: true }).waitFor({ timeout: 4000 });
});

for (const action of ["upgrade", "rollback", "remove"]) {
  test(
    "Marketplace standalone " + action + " requires a fresh, scoped review",
    async (t) => {
      const { page } = await fixture(t);
      const removing = action === "remove";
      if (removing) await page.setViewportSize({ width: 390, height: 844 });
      const entry = {
        id: "cert-manager",
        moduleId: "certificates",
        name: "cert-manager",
        description: "Issue certificates",
        version: "v1.21.3",
        state: "detected",
        checks: [],
      };
      const requests = [];
      const writes = [];
      let stale = true;
      await page.route("**/api/v1/catalog", (route) =>
        route.fulfill({ json: { entries: [entry] } }),
      );
      await page.route("**/api/v1/catalog/cert-manager/plan*", (route) => {
        const operation = new URL(route.request().url()).searchParams.get(
          "action",
        );
        requests.push(operation);
        return route.fulfill({
          json: {
            package: entry.id,
            state: "installed",
            revision: "4",
            version: entry.version,
            owner: "Standalone Helm release cert-manager/cert-manager",
            checks: [
              {
                resource: "Removal preflight",
                state:
                  "No dependents observed · verify ownership and CRD retention before removal",
              },
            ],
            effects: [],
            recovery: [],
            maintenanceAvailable: true,
            change: removing ? "rollback" : action,
            installation: operation
              ? {
                  state: "review",
                  action: stale ? (removing ? "rollback" : "remove") : action,
                  review: "one-review",
                  clusterUID: "cluster-a",
                  message: "Review before proceeding",
                  expiresAt: new Date(Date.now() + 300000).toISOString(),
                }
              : undefined,
          },
        });
      });
      await page.route(
        "**/api/v1/catalog/cert-manager/installation",
        (route) => {
          if (route.request().method() === "POST") {
            writes.push(route.request().postDataJSON());
            return route.fulfill({
              status: 202,
              json: {
                action,
                state: "running",
                id: "job-a",
                message: "Checking ownership",
              },
            });
          }
          return route.fulfill({
            json: {
              action,
              state: "ready",
              id: "job-a",
              message: "Finished maintenance",
            },
          });
        },
      );
      await page.goto(base + "/#/marketplace");
      const button = (name) => page.getByRole("button", { name, exact: true });
      await button(removing ? "Installed resource viewers" : "Updates").click();
      const check = button(
        removing
          ? "Check status of cert-manager"
          : "Check versions of cert-manager",
      );
      await check.waitFor({ timeout: 3500 });
      assert.deepEqual(requests, []);
      await check.click();
      const label = {
        upgrade: "Review upgrade",
        rollback: "Review rollback",
        remove: "Review controller removal",
      }[action];
      await button(label).click();
      await page
        .getByText(/review no longer matches/i)
        .waitFor({ timeout: 3500 });
      assert.equal(
        await page.getByRole("checkbox", { name: /cluster-wide/ }).count(),
        0,
      );
      stale = false;
      await button("Refresh lifecycle report").click();
      await button(label).click();
      const confirm = button(
        { upgrade: "Upgrade", rollback: "Roll back", remove: "Remove" }[
          action
        ] + " cert-manager",
      );
      await page.getByRole("checkbox", { name: /cluster-wide/ }).check();
      const input = page
        .getByRole("dialog")
        .getByRole("textbox", { name: /to confirm/ });
      await input.fill("cert-manager");
      const confirmName = removing ? "remove cert-manager" : "cert-manager";
      if (removing) {
        assert.equal(await confirm.isDisabled(), true);
        await input.fill(confirmName);
      }
      assert.equal(writes.length, 0);
      assert.equal(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        true,
      );
      await confirm.click();
      await page
        .getByText("Finished maintenance", { exact: true })
        .waitFor({ timeout: 3500 });
      assert.deepEqual(writes, [
        {
          action,
          review: "one-review",
          approveClusterScope: true,
          confirmName,
        },
      ]);
      assert.deepEqual(requests, [null, action, null, action]);
      await page.getByText("Observed progress").click();
      await page.getByText("Checking ownership", {exact:true}).waitFor({timeout:3500});
      if (removing) {
        assert.equal(await button("Open Certificates").count(), 0);
        assert.equal(await button("Open resource module").count(), 0);
      }
    },
  );
}
test("Marketplace commits reviewed controller pins and checks Flux separately", async (t) => {
  const { page } = await fixture(t);
  const pkg = {
    id: "cert-manager",
    moduleId: "certificates",
    name: "cert-manager",
    description: "Issue certificates",
    version: "v1.21.3",
    state: "detected",
    checks: [],
  };
  const plan = {
    ...pkg,
    package: pkg.id,
    state: "ready",
    owner: "Flux HelmRelease flux-system/cert-manager",
    effects: [],
    recovery: [],
    change: "rollback",
    filename: "patches.json",
    manifest: '{"patches":[]}',
  };
  const git = {
    enabled: true,
    configured: true,
    repository: "team/lab",
    branch: "main",
  };
  const commit = "d".repeat(40);
  const calls = [];
  const respond = (url, json) =>
    page.route("**/api/v1/" + url, (r) => r.fulfill({ json }));
  await respond("catalog", { entries: [pkg] });
  await respond("catalog/cert-manager/plan", plan);
  await respond("git/connection", git);
  await page.route("**/api/v1/catalog/cert-manager/git-change", (r) => {
    calls.push(r.request().postDataJSON());
    return r.fulfill({
      json: {
        ...git,
        path: "lab/cert-manager.yaml",
        kustomizationNamespace: "flux-system",
        kustomizationName: "apps",
        base: "b".repeat(40),
        before: "sha256:abc",
        after: "sha256:def",
        review: "fingerprint",
        commit: calls.length === 1 ? "" : commit,
      },
    });
  });
  let checks = 0;
  await page.route(
    "**/api/v1/namespaces/flux-system/delivery/Kustomization/apps",
    (r) =>
      r.fulfill({
        json: {
          item: { health: "ready" },
          applied: "main@sha1:" + (++checks > 1 ? commit : "b".repeat(40)),
        },
      }),
  );
  await page.goto(base + "/#/marketplace");
  const btn = (name) => page.getByRole("button", { name, exact: true });
  await page
    .getByRole("button", { name: /View package: cert-manager/ })
    .click();
  await btn("Refresh lifecycle report").waitFor();
  await btn("Review Git change").click({ timeout: 4000 });
  const confirm = btn("Commit rollback");
  await confirm.waitFor({ timeout: 4000 });
  assert(await confirm.isDisabled());
  await page.getByLabel("Type cert-manager to commit").fill("cert-manager");
  await confirm.click();
  await page
    .getByText("Waiting for Flux", { exact: true })
    .waitFor({ timeout: 4000 });
  await btn("Check Flux").click();
  await page
    .getByText("Flux applied this commit", { exact: true })
    .waitFor({ timeout: 4000 });
  assert.deepEqual(calls, [
    { action: "rollback" },
    { action: "rollback", review: "fingerprint", confirmName: "cert-manager" },
  ]);
});

test("custom viewers display projected fields with the same filters as the local preview", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/modules/custom-widget**", (r) =>
    r.fulfill({
      json: {
        module: "custom-widget",
        items: [
          {
            name: "small",
            namespace: "lab",
            kind: "Widget",
            status: "Ready",
            detail: "Interval 30m",
            fields: { Interval: "30m" },
          },
          {
            name: "large",
            namespace: "lab",
            kind: "Widget",
            status: "Not ready",
            detail: "Interval 5m",
            fields: { Interval: "5m" },
          },
        ],
        warnings: [],
      },
    }),
  );
  await page.goto(base + "/#/module/custom-widget");
  const table = page.getByRole("table", { name: "resources" });
  await table.getByText("30m", { exact: true }).waitFor({ timeout: 5000 });
  await page.getByLabel("Filter status").selectOption("Ready");
  assert.equal(await table.getByRole("button", { name: "large" }).count(), 0);
  await table.getByRole("button", { name: "small" }).click();
  await page.getByRole("article").waitFor({ timeout: 5000 });
});

test("RC39 repository filters, signed details and publisher grants fit mobile", async (t) => {
  const { page } = await fixture(t);
  const fingerprint = "b".repeat(64);
  const packages = ["ubuntu-server", "pi-hole"].map((name, i) => ({
    title: name,
    id: name,
    kind: i ? "application" : "vm-image",
    architectures: ["arm64"],
    repository: "examples",
    source: "Snapshot",
    signer: fingerprint,
    publisher: "lab",
    version: "1.0.0",
    revision: 2,
    minHost: "1.5.0",
    digest: "sha256:" + fingerprint,
    permissions: ["create:deployments"],
    dependencies: [],
    artifact: "oci://example.invalid/charts/" + name,
    memoryMiB: 128,
    cpuM: 100,
  }));
  await page.route("**/api/v1/extensions", (route) =>
    route.fulfill({
      json: {
        ...extensionInventory,
        packages,
        publishers: [
          {
            publisher: "lab",
            repository: "examples",
            fingerprint,
            minimumRevision: 1,
            revoked: true,
            viewers: [],
            kinds: ["viewer"],
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/marketplace");
  await page.getByRole("button", { name: "Repositories", exact: true }).click();
  await page.getByLabel("Search registry packages").fill("ubuntu");
  await page.getByRole("button", { name: "ubuntu-server" }).click();
  await page.getByText("create:deployments", { exact: true }).waitFor();
  assert.equal(
    await page.evaluate(() =>
      document.activeElement.getAttribute("aria-label"),
    ),
    "Package details",
  );
  await page.keyboard.press("Escape");
  assert.equal(
    await page.evaluate(() => document.activeElement.textContent),
    "ubuntu-server",
  );
  await page.keyboard.press("Enter");
  assert.equal(await page.getByRole("button", { name: "pi-hole" }).count(), 0);
  await page.getByText("Publisher grants (1)").click();
  await page.getByText("lab · examples · Revoked").waitFor();
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 844 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (process.env.DESK_CAPTURE)
      await page.screenshot({
        path: process.env.DESK_CAPTURE + "/market-" + width + ".png",
        fullPage: true,
      });
  }
});

test("RC40 custom viewers fetch a bounded batch and return to the first", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/modules/custom-widget**", (r) => {
    const q = new URL(r.request().url()).searchParams;
    assert.equal(q.get("page"), "viewer");
    const second = q.get("cursor") === "token";
    return r.fulfill({
      json: {
        module: "custom-widget",
        warnings: [],
        items: [
          {
            name: second ? "second-row" : "first-row",
            uid: "uid",
            namespace: "lab",
            kind: "Widget",
            status: "Ready",
            fields: {},
            detail: "",
          },
        ],
        next: second ? undefined : "token",
      },
    });
  });
  await page.goto(base + "/#/module/custom-widget");
  await page
    .getByRole("button", { name: "Next batch" })
    .click({ timeout: 5000 });
  await page
    .getByRole("button", { name: "second-row" })
    .waitFor({ timeout: 5000 });
  await page.getByRole("button", { name: "First batch" }).click();
  await page
    .getByRole("button", { name: "first-row" })
    .waitFor({ timeout: 5000 });
});

test("review scopes the signed viewer grant separately from installation", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/extensions", (r) =>
    r.fulfill({ json: extensionInventory }),
  );
  await page.route("**/api/v1/extensions/review", (r) => {
    assert.equal(r.request().postDataJSON().accessNamespace, "lab");
    return r.fulfill({
      json: {
        ...extensionPlan,
        accessNamespace: "lab",
        accessSubject: "system:serviceaccount:cluster-desk:desk",
        accessRisk: "Elevated · namespace read",
        rbacYaml: "kind: Role\n---\nkind: RoleBinding\n",
      },
    });
  });
  await page.goto(base + "/#/marketplace");
  await page.getByRole("button", { name: "Resource viewers" }).click();
  await page.getByRole("button", { name: "Review signed viewer" }).click();
  await chooseSignedFiles(page);
  await page.getByLabel("Permission review namespace").fill("lab");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Review change" })
    .click();
  await page
    .getByText("system:serviceaccount:cluster-desk:desk")
    .waitFor({ timeout: 5000 });
  const download = page.waitForEvent("download", { timeout: 5000 });
  await page.getByRole("button", { name: "Download RBAC proposal" }).click();
  assert.equal((await download).suggestedFilename(), "viewer-access.yaml");
});

test("RC41 split packed guest addresses and keep tools accessible on phones", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].interfaces = [
    {
      name: "net1",
      address:
        "fe80::1, 192.0.2.12, " +
        Array.from(
          { length: 9 },
          (_, i) => "2001:db8:100:200:300:400:500:" + i,
        ).join(", "),
    },
    { name: "lan", address: "192.0.2.12" },
  ];
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(base + "/#/vms");
  const vm = page.getByRole("button", { name: "pi-vm", exact: true });
  await vm.waitFor();
  const count = page.getByRole("button", { name: /View all 11 addresses/ });
  assert.equal(await count.count(), 1);
  assert.ok(
    (await vm.locator("xpath=ancestor::tr").boundingBox()).height <= 72,
  );
  await page.evaluate(() =>
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (ip) => (window.lastIP = ip) },
    }),
  );
  await page
    .getByRole("button", { name: "Copy 192.0.2.12", exact: true })
    .click();
  assert.equal(await page.evaluate(() => window.lastIP), "192.0.2.12");
  await count.click();
  await page
    .getByRole("dialog")
    .getByText("2001:db8:100:200:300:400:500:8", { exact: true })
    .waitFor();
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(180);
  // Keep the existing telemetry warning visible. Measure the list separately.
  const warning = await page.locator("details.warnings").first().boundingBox();
  const firstRow = await vm.locator("xpath=ancestor::tr").boundingBox();
  assert.ok(warning && firstRow.y < 340 + warning.height);

  assert.equal(
    await page.getByRole("button", { name: "VM pools" }).isVisible(),
    false,
  );
  await page.getByRole("button", { name: "More VM tools" }).click();
  await page.getByRole("button", { name: "VM pools" }).waitFor();
  await page.getByRole("button", { name: "Explorer", exact: true }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
});
test("RC41 dashboard surfaces threshold breaches before opening checks", async (t) => {
  const { page, nodes } = await fixture(t);
  Object.assign(nodes[0], { memoryUsedGiB: 3.6, cpuUsedCores: 0.2 });
  await page.goto(base + "/#/dashboard");
  await page.getByText("Resource checks", { exact: false }).first().waitFor();
  assert.ok(
    await page
      .getByRole("button", { name: /pi5.*Memory 90.0%/ })
      .first()
      .isVisible(),
  );
  assert.equal(await page.locator(".trend-grid").count(), 0);
});

test("Responsive foundation keeps inventory usable from phone to 5K", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/vms");
  await page.locator(".vm-inventory tbody tr").first().waitFor();
  for (const colorScheme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme });
    let previous = 0;
    for (const [width, height] of [
      [320, 640],
      [390, 844],
      [430, 932],
      [768, 1024],
      [1024, 768],
      [1366, 768],
      [1440, 900],
      [1920, 1080],
      [2560, 1440],
      [3440, 1440],
      [3840, 2160],
      [5120, 2880],
    ]) {
      await page.setViewportSize({ width, height });
      await page.waitForTimeout(120);
      const sizes = await page.evaluate(() => {
        const table = document.querySelector(".vm-inventory .table-wrap");
        return [
          document.documentElement.scrollWidth,
          table.clientWidth,
          table.scrollWidth,
        ];
      });
      assert.ok(sizes[0] <= width, JSON.stringify(sizes));
      assert.ok(sizes[2] <= sizes[1] + 1, JSON.stringify(sizes));
      if (width >= 1920) {
        assert.ok(sizes[1] > previous, JSON.stringify(sizes));
        previous = sizes[1];
      }
    }
  }
});

test("Responsive foundation keeps touch filters and keyboard actions reachable", async (t) => {
  const { page } = await fixture(t, { touch: true });
  for (const view of ["disks", "workloads"]) {
    await page.goto(base + "/#/" + view);
    const filters = page.locator(".table-filters").first();
    await filters.tap();
    await page.locator(".grid-tools select").first().waitFor();
    await filters.tap();
    const row = await page.locator("tbody tr").first().boundingBox();
    assert.ok(row && row.y < 490, JSON.stringify(row));
  }
  await page.goto(base + "/#/vms");
  await page.locator(".tray-toggle").waitFor();
  await page.locator("main .search input").first().focus();
  for (let i = 0; i < 32; i++) {
    await page.keyboard.press("Tab");
    const state = await page.evaluate(() => {
      const e = document.activeElement;
      if (!e.closest("main")) return null;
      return [
        e.getBoundingClientRect().bottom,
        document.querySelector(".vm-tray").getBoundingClientRect().top,
        e.outerHTML.slice(0, 100),
      ];
    });
    if (!state) break;
    assert.ok(state[0] <= state[1] + 1, JSON.stringify(state));
  }
});
test("Responsive foundation supports a keyboard-adjustable explorer at 5K Retina", async (t) => {
  const { page } = await fixture(t, { deviceScaleFactor: 2 });
  await page.setViewportSize({ width: 2560, height: 1440 });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "Explorer", exact: true }).click();
  const handle = page.getByRole("separator", { name: "Explorer width" });
  await handle.press("End");
  assert.equal((await page.locator(".vm-tree").boundingBox()).width, 480);
  await page.reload();
  await handle.waitFor();
  assert.equal(await handle.getAttribute("aria-valuenow"), "480");
  await page
    .locator(".vm-inventory tbody input[type=checkbox]")
    .first()
    .check();
  await page
    .getByRole("complementary", { name: "Selected virtual machine" })
    .waitFor();
  await handle.press("Home");
  assert.equal(await handle.getAttribute("aria-valuenow"), "210");
});

test("Responsive foundation keeps risk and section navigation available at 320px", async (t) => {
  const { page, reply, certificate } = await networkFixture(t, "viewer");
  await reply("certificates?*", { state: "available", items: [certificate] });
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(base + "/#/certificates?namespace=lab");
  const risk = page.getByLabel("Certificate risk", { exact: true });
  await risk.waitFor();
  const row = await page.locator("main tbody tr").first().boundingBox();
  assert.ok(row && row.y < 520, JSON.stringify(row));
  await risk.selectOption({ index: 1 });
  assert.ok(page.url().includes("risk="));
  await page
    .getByLabel("Certificate section", { exact: true })
    .selectOption("health");
  assert.ok(page.url().includes("tab=health"));
});

test("RC42 Discover groups signed versions and restores search across refresh and Back", async (t) => {
  const { page } = await fixture(t);
  const packages = ["1.1.0", "1.0.0"].map((version) => ({
    id: "flux-sources",
    title: "flux-sources",
    publisher: "Cluster Desk",
    version,
    source: "bundled",
    repository: "viewers",
    kind: "viewer",
    architectures: ["arm64", "amd64"],
    permissions: ["get gitrepositories"],
    dependencies: ["flux"],
    signer: "fixture",
    artifact: "sample",
    digest: "sha256:fixture" + version,
    cpuM: 10,
    memoryMiB: 32,
  }));
  await page.route("**/api/v1/extensions", (r) =>
    r.fulfill({ json: { items: [], packages, canReview: false } }),
  );
  await page.route("**/api/v1/catalog", (r) =>
    r.fulfill({ json: { entries: [] } }),
  );
  await page.goto(base + "/#/marketplace?namespace=lab");
  const search = page.getByLabel("Search apps");
  const open = page.getByRole("button", { name: "Inspect flux-sources" });
  // A browser can scroll while giving keyboard focus to an off-screen action.
  await page.setViewportSize({ width: 390, height: 460 });
  await open.waitFor();
  await open.focus();
  await page.evaluate(() => new Promise(resolve =>
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
  ));
  await page.getByRole("tooltip").getByText("Inspect flux-sources").waitFor();
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 1280, height: 720 });
  for (const input of ["flux sources", "Cluster Desk", "flux-sources"]) {
    await search.fill(input);
    await open.waitFor();
    assert.equal(await open.count(), 1);
  }
  await open.click();
  await page.getByLabel("Package version").selectOption({ index: 1 });
  await page.reload();
  await page.getByText("get gitrepositories", { exact: true }).waitFor();
  assert.match(
    await page
      .getByLabel("Package version")
      .evaluate((e) => e.selectedOptions[0].text),
    /1.0.0/,
  );
  assert.equal(
    await page.getByRole("button", { name: "Review change" }).count(),
    0,
  );
  await page.goBack();
  await open.waitFor();
  assert.equal(await search.inputValue(), "flux-sources");
  assert.match(page.url(), /namespace=lab/);
});

test("RC42 API detection alone never grants access or claims the catalog version", async (t) => {
  const { page } = await fixture(t);
  const pkg = {
    id: "cert-manager",
    moduleId: "certificates",
    name: "cert-manager",
    publisher: "Maintainers",
    version: "v9.0.0",
    state: "unknown",
    checks: [],
  };
  await page.route("**/api/v1/catalog", (r) =>
    r.fulfill({ json: { entries: [pkg] } }),
  );
  await page.route("**/api/v1/catalog/cert-manager/plan", (r) =>
    r.fulfill({
      json: {
        state: "externally-managed",
        owner: "Existing installation",
        checks: [],
        effects: [],
        recovery: [],
        version: pkg.version,
      },
    }),
  );
  await page.goto(base + "/#/marketplace");
  await page
    .getByRole("button", { name: /View package: cert-manager/ })
    .click();
  await page.getByText("Unverified", { exact: true }).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "Open Certificates" }).count(),
    0,
  );
  await page.reload();
  await page.getByText("Existing installation", { exact: true }).waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "hidden" });
  assert.equal(new URL(page.url()).hash, "#/marketplace");
});

test("RC42 only the matching bundled offer can start a signed review", async (t) => {
  const { page } = await fixture(t);
  const offer = {
    name: "backups",
    version: "2.0.0",
    signer: extensionSigner,
    signature: extensionSignature,
    manifest: extensionManifest,
    description: "Backups",
  };
  const pkg = {
    id: offer.name,
    version: offer.version,
    signer: offer.signer,
    title: "Backups",
    publisher: "Lab",
    kind: "viewer",
    architectures: ["arm64"],
    permissions: ["list backups"],
    dependencies: [],
    repository: "viewers",
    source: "Bundled",
    digest: "sha256:bundled",
  };
  await page.route("**/api/v1/extensions", (r) =>
    r.fulfill({
      json: {
        ...extensionInventory,
        items: [],
        offers: [offer],
        packages: [
          pkg,
          {
            ...pkg,
            source: "Snapshot",
            publisher: "Independent",
            digest: "sha256:other",
          },
        ],
      },
    }),
  );
  await page.route("**/api/v1/catalog", (r) =>
    r.fulfill({ json: { entries: [] } }),
  );
  let posts = 0;
  await page.route("**/api/v1/extensions/review", (r) => {
    posts++;
    return r.fulfill({ json: extensionPlan });
  });
  await page.goto(base + "/#/marketplace");
  const inspect = page.getByRole("button", { name: "Inspect backups" });
  await inspect.last().click();
  await page.getByText(/Inspection only/).waitFor();
  await page.keyboard.press("Escape");
  await inspect.first().click();
  await page.getByRole("button", { name: "Review version 2.0.0" }).click();
  await page.getByRole("button", { name: "Review change" }).waitFor();
  await page.keyboard.press("Escape");
  await page.getByLabel("Package version").waitFor();
  assert.equal(posts, 0);
});

test("RC43 review a Helm app on mobile and desktop before submitting", async (t) => {
  const { page } = await fixture(t);
  const posts = [];
  await page.route("**/management/marketapps", (r) => {
    if (r.request().method() === "GET")
      return r.fulfill({
        json: { canCreate: true, items: [], sources: ["Flux"] },
      });
    posts.push(r.request().postDataJSON());
    return r.fulfill({
      json: {
        name: "desk-nginx",
        uid: "test",
        reviewToken: posts.length === 1 ? "bound" : undefined,
      },
    });
  });
  await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
  for (const width of [5120, 320]) {
    await page.setViewportSize({ width, height: 820 });
    await page.getByRole("button", { name: "Configure NGINX" }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  }
  await page.getByRole("button", { name: "Configure NGINX" }).click();
  await page.getByRole("button", { name: "Review installation" }).click();
  await page.getByText("No Kubernetes API access").waitFor();
  assert.equal(posts.length, 1);
  assert.equal(posts[0].data.service, "ClusterIP");
  await page.getByRole("button", { name: "Install NGINX" }).click();
  await page
    .getByRole("status")
    .filter({ hasText: /submitted/ })
    .waitFor();
  assert.equal(posts[1].reviewToken, "bound");
});

test("RC44 workspace separates requests, current usage and scoped logs", async (t) => {
  const { page } = await fixture(t);
  const item = {
    uid: "release-1",
    name: "desk-web",
    resourceVersion: "1",
    chart: "nginx",
    version: "1.1.0",
    status: "Ready",
    actions: ["update", "delete"],
    data: { service: "ClusterIP", size: "small" },
    runtime: {
      health: "Healthy",
      node: "edge",
      pod: "desk-web-123",
      podUID: "p1",
      restarts: 0,
      metricsState: "available",
      usage: {
        cpu: 0.012,
        memory: 67108864,
        timestamp: "2026-12-14T07:22:00Z",
      },
    },
  };
  let logs = 0;
  await page.route("**/management/marketapps*", (r) =>
    r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
  );
  await page.route("**/pods/desk-web-123/logs?*", (r) => {
    logs++;
    return r.fulfill({ body: "ready to serve" });
  });
  await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
  await page.getByRole("link", { name: "desk-web", exact: true }).click();
  await page.getByText("12 mCPU").waitFor();
  await page.getByText("64 MiB").waitFor();
  assert.equal(
    await page.getByRole("link", { name: "Open application" }).count(),
    0,
  );
  for (const width of [5120, 1440, 768, 320]) {
    await page.setViewportSize({ width, height: 920 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  }
  await page.getByRole("button", { name: "Logs", exact: true }).click();
  assert.equal(logs, 0);
  await page.getByRole("button", { name: "View logs", exact: true }).click();
  await page.getByText("ready to serve").waitFor();
  await page
    .getByRole("button", { name: "Configuration", exact: true })
    .click();
  await page.getByRole("button", { name: "Edit settings" }).click();
  await page.getByLabel("Resource requests").waitFor();
  await page.keyboard.press("Escape");
  item.runtime = {
    health: "Degraded",
    reason: "CrashLoopBackOff",
    metricsState: "unavailable",
  };
  await page.reload();
  await page.getByText("CrashLoopBackOff").waitFor();
  await page.getByRole("link", { name: "All applications" }).click();
  await page.getByRole("link", { name: "desk-web", exact: true }).waitFor();
});

test("RC45 publish uses the release web port, reviews TLS and prepares DNS", async (t) => {
  const { page } = await fixture(t);
  const item = {
    uid: "release-45",
    name: "desk-web",
    resourceVersion: "1",
    chart: "pihole",
    version: "1.1.0",
    status: "Ready",
    actions: ["update", "delete"],
    data: { service: "ClusterIP", size: "small" },
    runtime: {
      health: "Healthy",
      routeState: "private",
      metricsState: "unavailable",
    },
  };
  const ingress = {
    name: "desk-web-web",
    namespace: "lab",
    uid: "route",
    version: "2",
    className: "traefik",
    rules: [
      {
        host: "dns.example.test",
        service: "desk-web",
        port: 80,
        path: "/",
        pathType: "Prefix",
      },
    ],
    tls: [{ hosts: ["dns.example.test"], secret: "web-tls" }],
    addresses: ["192.0.2.1"],
    managed: true,
    withdrawing: false,
  };
  const posts = [];
  await page.route("**/management/marketapps*", (r) =>
    r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
  );
  await page.route("**/ingress-options", (r) =>
    r.fulfill({
      json: {
        classes: [
          {
            name: "traefik",
            default: true,
            controller: "traefik.io/ingress-controller",
          },
        ],
        services: [
          {
            name: item.name,
            ports: [
              { name: "dns", port: 53 },
              { name: "http", port: 80 },
            ],
          },
        ],
        warnings: [],
        certificateEnabled: true,
      },
    }),
  );
  await page.route("**/certificate-issuers", (r) =>
    r.fulfill({
      json: { issuers: { items: [] }, clusterIssuers: { items: [] } },
    }),
  );
  await page.route("**/api/v1/dns/destinations*", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            id: "lab",
            zone: "example.test",
            mode: "git",
            kind: "core",
            audience: "pods",
            types: ["A"],
            canReview: true,
            status: "ready",
          },
        ],
      },
    }),
  );
  await page.route("**/lab/ingresses", (r) => {
    const body = r.request().postDataJSON();
    posts.push(body);
    if (body.token)
      item.runtime = {
        ...item.runtime,
        routeState: "addressed",
        route: ingress,
      };
    return r.fulfill({
      json: {
        ingress,
        token: "review",
        expires: 2000000000,
        applied: !!body.token,
        warnings: [],
      },
    });
  });
  const btn = (name) => page.getByRole("button", { name, exact: true });
  await page.goto(
    base +
      "/#/marketplace?namespace=lab&view=applications&release=desk-web&releaseUID=release-45",
  );
  await btn("Publish application").click();
  await page.getByLabel("Application hostname").fill("dns.example.test");
  await btn("Request certificate").click();
  assert.equal(
    await page.locator("textarea").first().inputValue(),
    "dns.example.test",
  );
  await page.keyboard.press("Escape");
  await btn("Configure route").click();
  await page.getByLabel("Certificate name").fill("dns-cert");
  await btn("Review creation").click();
  await page.getByLabel(/^Confirm Ingress name/).fill("desk-web-web");
  assert.equal(posts.length, 1);
  assert.equal(posts[0].releaseUID, item.uid);
  assert.equal(posts[0].port, 80);
  assert.equal(posts[0].certificate, "dns-cert");
  await btn("Create ingress").click();
  await btn("Configure DNS · lab").waitFor();
  assert.equal(
    await page
      .getByRole("link", { name: "Open application" })
      .getAttribute("href"),
    "https://dns.example.test/",
  );
  for (const width of [5120, 1440, 768, 320]) {
    await page.setViewportSize({ width, height: 900 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  }
  await btn("Configure DNS · lab").click();
  assert.equal(
    await page
      .locator('input[placeholder="Relative or full name"]')
      .inputValue(),
    "dns.example.test",
  );
  assert.equal(
    await page.locator("textarea").first().inputValue(),
    "192.0.2.1",
  );
  assert.equal(posts.length, 2);
});
test("RC46 reviewed recovery from repository to private release", async (t) => {
  const { page } = await fixture(t);
  const item = {
    uid: "release-1",
    name: "desk-web",
    resourceVersion: "1",
    chart: "nginx",
    version: "1.1.0",
    status: "Ready",
    actions: ["update", "delete"],
    data: { service: "ClusterIP", size: "small" },
    runtime: {
      health: "Healthy",
      node: "edge",
      pod: "desk-web-123",
      podUID: "p1",
      restarts: 0,
      metricsState: "available",
      usage: {
        cpu: 0.012,
        memory: 67108864,
        timestamp: "2026-12-14T07:22:00Z",
      },
    },
  };
  await page.route("**/management/marketapps*", (r) =>
    r.fulfill({ json: { canCreate: true, sources: ["Flux"], items: [item] } }),
  );
  const jobs = [],
    posts = [];
  const id = "a".repeat(64);
  await page.route("**/management/marketbackups", (r) => {
    if (r.request().method() === "GET")
      return r.fulfill({ json: { canCreate: true, items: jobs } });
    const input = r.request().postDataJSON();
    posts.push(input);
    if (!input.reviewToken)
      return r.fulfill({ json: { reviewToken: "review", name: "desk-job" } });
    jobs.unshift({
      uid: input.name,
      name: input.name,
      detail: input.action,
      source: input.source,
      owner: "desk-web",
      createdAt: new Date().toISOString(),
      status: input.action === "catalog" ? "Complete" : "Verified",
      history: [id + "|2026-12-14T10:00:00Z|nginx:1.1.0:small:0:desk-web"],
      data: input.data,
    });
    return r.fulfill({ json: { name: input.name } });
  });
  await page.goto(base + "/#/marketplace?namespace=lab&view=applications");
  await page.getByRole("link", { name: "desk-web", exact: true }).click();
  await page.getByText("Backups", { exact: true }).click();
  const click = (name) =>
    page.getByRole("button", { name, exact: true }).click();
  await click("Browse snapshots");
  await click("Review operation");
  await click("Confirm browse snapshots");
  await page.getByText("Restore aaaaaaaa", { exact: true }).waitFor();
  for (const width of [5120, 1440, 320]) {
    await page.setViewportSize({ width, height: 920 });
    await page.waitForTimeout(250);
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    );
  }
  await click("Restore aaaaaaaa");
  await click("Review operation");
  await click("Confirm restore snapshot");
  await click("Configure recovered app");
  assert.equal(
    await page.getByLabel("Release name").inputValue(),
    "desk-web-restored",
  );
  assert.equal(posts.length, 4);
  assert.equal(posts[3].data.snapshot, id);
  assert.equal(posts[3].reviewToken, "review");
});

test("RC47 infrastructure preserves ownership and shows denied dependencies", async (t) => {
  const { page } = await fixture(t);
  const row = {
    id: "kubevirt",
    name: "KubeVirt",
    namespace: "kubevirt",
    workload: "virt-operator",
    state: "Available",
    owner: "Flux · ops",
    uid: "abc",
    image: "registry.example.org/virt@sha256:" + "a".repeat(64),
    dependencies: ["cdi"],
  };
  await page.route("**/api/v1/infrastructure", (r) =>
    r.fulfill({
      json: {
        items: [
          row,
          {
            ...row,
            id: "cdi",
            name: "CDI",
            state: "Access denied",
            uid: "",
            dependencies: [],
          },
        ],
      },
    }),
  );
  await page.goto(base + "/#/marketplace?view=infrastructure");
  const region = page.getByRole("region", { name: "Infrastructure packages" });
  await region.getByText(/Disk imports require CDI · Access denied/).waitFor();
  assert.equal(await region.getByRole("link", { name: "Open CDI" }).count(), 0);
  assert.equal(
    await region
      .getByRole("link", { name: "Open KubeVirt" })
      .getAttribute("href"),
    "#/vms",
  );
  for (const width of [320, 1440, 5120]) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(250);
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    );
  }
});

test("RC48 certificate package loads on demand and fails closed on altered code", async (t) => {
  const { page } = await fixture(t);
  let loads = 0;
  await page.route("**/workspaces/cert-manager/*.js", async (route) => {
    loads++;
    const response = await route.fetch();
    await route.fulfill({
      response,
      body: (await response.text()) + "\nwindow.untrustedCode=true;",
    });
  });
  await page.goto(base + "/#/marketplace");
  await page
    .getByRole("button", { name: "Infrastructure", exact: true })
    .waitFor();
  assert.equal(loads, 0);
  await page.goto(base + "/#/certificates");
  await page
    .getByText(/Certificate workspace unavailable/)
    .waitFor({ timeout: 8000 });
  assert.equal(loads, 1);
  assert.equal(await page.evaluate(() => window.untrustedCode), undefined);
});

test("RC49 storage lifecycle never offers install for a partial or owned deployment", async (t) => {
  const { page } = await fixture(t);
  const p = {
    id: "longhorn",
    name: "Longhorn",
    workload: "longhorn-driver-deployer",
    namespace: "longhorn-system",
    state: "Not found",
    owner: "Unconfirmed",
    uid: "",
    image: "",
    dependencies: [],
  };
  const checks = [
    "longhorn-manager",
    "longhorn-csi-plugin",
    "volumes",
    "replicas",
    "backups",
    "backingimages",
    "volumeattachments",
    "recurringjobs",
  ].map((name) => ({ name, state: "Not found", detail: "Absent" }));
  await page.route("**/api/v1/infrastructure", (r) =>
    r.fulfill({ json: { items: [p] } }),
  );
  await page.route("**/infrastructure/longhorn/review", (r) =>
    r.fulfill({ json: { id: "longhorn", checks } }),
  );
  const click = (name) =>
    page.getByRole("button", { name, exact: true }).click();
  await page.goto(base + "/#/marketplace?view=infrastructure");
  await click("Review lifecycle");
  await page.getByText(/Single-node lab profile/).waitFor();
  assert.equal(
    await page.getByRole("button", { name: /Download longhorn/ }).count(),
    0,
  );
  await page.getByLabel(/I checked node prerequisites/).check();
  await page.getByText("Download longhorn-flux.yaml").waitFor();
  checks[2].state = "Access denied";
  await click("Refresh checks");
  await page.getByText(/Installation paused/).waitFor();
  Object.assign(p, {
    state: "Available",
    uid: "one",
    owner: "Flux · longhorn",
  });
  checks[2].state = "In use";
  await click("Refresh checks");
  await page.getByText(/Removal blocked by existing/).waitFor();
  assert.equal(
    await page.getByRole("button", { name: /Download longhorn/ }).count(),
    0,
  );
});

test("RC50 infrastructure separates guest placement from controller installation", async (t) => {
  const { page } = await fixture(t);
  const pkg = {
    id: "kubevirt",
    name: "KubeVirt",
    workload: "virt-operator",
    namespace: "kubevirt",
    state: "Available",
    owner: "Flux · ops",
    uid: "v1",
    image: "operator:v1.9.1",
    dependencies: ["cdi"],
  };
  const checks = [
    { name: "ARM64", state: "KVM advertised", detail: "One candidate" },
    { name: "AMD64", state: "No ready nodes", detail: "No candidates" },
    { name: "virtualmachines", state: "In use", detail: "Existing guests" },
  ];
  await page.route("**/api/v1/infrastructure", (r) =>
    r.fulfill({ json: { items: [pkg] } }),
  );
  await page.route("**/infrastructure/kubevirt/review", (r) =>
    r.fulfill({ json: { id: "kubevirt", checks } }),
  );
  await page.goto(base + "/#/marketplace?view=infrastructure");
  await page.getByRole("button", { name: "Review lifecycle" }).click();
  await page.getByText("KVM advertised", { exact: true }).waitFor();
  await page.getByText("No ready nodes", { exact: true }).waitFor();
  await page.getByText(/Keep the current controller owner/).waitFor();
  assert.equal(
    await page.getByLabel(/I checked for existing controllers/).count(),
    0,
  );
});

test("RC51 idle dashboard leaves packages and recurring VM task reads asleep", async (t) => {
  const { page } = await fixture(t);
  const resources = [];
  let reads = 0;
  page.on("request", (r) => {
    if (r.url().includes("/workspaces/")) resources.push(r.url());
  });
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "managed",
        authenticated: true,
        writable: true,
        role: "administrator",
        username: "operator",
        backgroundPower: true,
      },
    }),
  );
  await page.route("**/desk/tasks?recent=true", (r) => {
    reads++;
    return r.fulfill({ json: { items: [] } });
  });
  await page.clock.install();
  const initial = page.waitForResponse((r) =>
    r.url().includes("desk/tasks?recent=true"),
  );
  await page.goto(base + "/#/dashboard");
  await initial;
  await page.waitForTimeout(250);
  await page.clock.fastForward(32000);
  await page.waitForTimeout(200);
  assert.equal(reads, 1);
  assert.deepEqual(resources, []);
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).waitFor();
  assert.equal(resources.filter((n) => n.endsWith(".js")).length, 1);
  await page.clock.fastForward(32000);
  await page.waitForTimeout(200);
  assert.ok(reads >= 2);
});

test("RC52 workspace removal requires confirmation and leaves the controller review available",async t=>{
 const {page}=await fixture(t);
 const url=base+"/#/marketplace?view=infrastructure";
 const item={id:"longhorn",name:"Longhorn",uid:"controller",state:"Available",owner:"Flux",namespace:"longhorn-system",workload:"driver",dependencies:[]};
 await page.route("**/api/v1/infrastructure",r=>r.fulfill({json:{items:[item]}}));
 let state="bundled",writes=0;
 await page.route("**/api/v1/desk/workspaces",async r=>{
 const req=r.request();
 if(req.method()==="POST"){
 assert.deepEqual(req.postDataJSON(),{id:"longhorn",revision:"old",action:"remove",bundle:""});
 assert.equal(req.headers()["x-clusterdesk-request"],"1");
 writes++;state="removed";
 }
 return r.fulfill({json:{canManage:true,items:[{id:"longhorn",revision:"old",version:"1.0.0",state}]}});
 });
 await page.goto(url);
 const button=name=>page.getByRole("button",{name,exact:true});
 await button("Manage Longhorn workspace").click();
 await button("Remove workspace").click();
 await button("Cancel").click();
 assert.equal(writes,0);
 await button("Remove workspace").click();
 for(const width of [320,1440,5120]){
 await page.setViewportSize({width,height:900});
 await page.waitForTimeout(200);
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
 }
 await button("Remove workspace").click();
 await page.getByText(/Workspace · removed/).waitFor();
 assert.equal(writes,1);
 assert.equal(await page.getByRole("link",{name:"Open Longhorn"}).count(),0);
 await button("Review lifecycle").waitFor();
 await page.goto(base+"/#/longhorn");
 await page.getByText("Longhorn workspace unavailable").waitFor();
 assert.equal(await page.evaluate(()=>!!window.ClusterDeskLonghorn),false);
});

test("RC54 checks on demand, verifies the reviewed release and retains errors without retrying",async t=>{
 const {page}=await fixture(t);
 const row={id:"longhorn",state:"bundled",version:"1.5.0-rc.54",revision:"one"};
 const offer={id:row.id,release:row.version+".7",digest:"b".repeat(64),source:"a".repeat(40),notes:"Corrected volume history."};
 let reads=0;
 const actions=[];
 await page.route("**/api/v1/desk/workspace-updates",r=>{
 reads++;return r.fulfill({json:{items:[offer]}});
 });
 await page.route("**/api/v1/desk/workspaces",r=>{
 const req=r.request();
 if(req.method()==="GET")return r.fulfill({json:{canManage:true,publisher:"f".repeat(64),items:[row]}});
 const body=req.postDataJSON();
 assert.equal(body.digest,offer.digest);assert.equal(body.revision,"one");assert.equal(body.bundle,"");assert.equal(body.source,offer.source);
 actions.push(body.action);
 if(body.action==="review")return r.fulfill({json:{...row,version:offer.release,bytes:20000}});
 return r.fulfill({status:409,json:{message:"Release changed. Check for updates again."}});
 });
 await page.goto(base+"/#/marketplace");
 const button=name=>page.getByRole("button",{name,exact:true});
 await button("Updates").click();
 const region=page.getByRole("region",{name:"Workspace updates"});
 await region.waitFor();
 assert.equal(reads,0);
 await button("Check for updates").click();
 await button("Review Longhorn update").click();
 await region.getByText("Signature verified").waitFor();
 await region.getByText(offer.notes).waitFor();
 await region.locator("summary").click();
 for(const width of [320,1440,5120]){
 await page.setViewportSize({width,height:920});
 await page.waitForTimeout(180);
 assert(await region.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
 if(process.env.RC54_SHOTS)await page.screenshot({path:process.env.RC54_SHOTS+"/review"+width+".png"});
 }
 await region.getByRole("button",{name:"Cancel"}).click();
 assert.deepEqual(actions,["review"]);
 await button("Review Longhorn update").click();
 await button("Apply update").click();
 await region.getByRole("alert").waitFor();
 assert.deepEqual(actions,["review","review","upgrade"]);
});

// Headless Chrome can repeat the first strip of a frame after a viewport
// resize. Capture only after a complete layout and paint cycle.
async function settleLayout(page) {
  await page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
      ),
  );
}

test("Apps reads a single scoped inventory at 1, 10, 100, and 250 installations", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({ json: {
      authenticated: true, mode: "local", writable: true,
      persistentState: true, clusterName: "Home lab",
    } }),
  );
  let lists = 0, requests = 0, count = 1;
  await page.route("**/api/v1/management/app-installs", (r) => {
    lists++;
    return r.fulfill({ json: { items: [] } });
  });
  await page.route("**/api/v1/launcher*", (r) => {
    requests++;
    const items = Array.from({ length: count }, (_, i) => ({
      id: i.toString(16).padStart(32, "0"), namespace: "lab-" + i,
      name: "notes", uid: "release-" + i, title: "Notes " + i,
      package: { id: "notes" }, state: "endpointsReady",
    }));
    return r.fulfill({ json: {
      items: [{ ...items[0], chart: "notes", status: "Ready", address: "https://notes.example.test/" }],
      partial: false, installations: { items },
    } });
  });
  for (count of [1, 10, 100, 250]) {
    const started = performance.now();
    const response = page.waitForResponse((r) => r.url().includes("/api/v1/launcher"));
    if (count === 1) await page.goto(base + "/#/apps");
    else await page.getByRole("button", { name: "Refresh", exact: true }).click();
    const url = new URL((await response).url());
    assert.equal(url.searchParams.get("includeInstallations"), "true");
    const tiles = page.locator(".launch-item");
    await tiles.nth(count - 1).waitFor();
    t.diagnostic(count + " tiles visible after " + Math.round(performance.now() - started) + " ms");
    assert.equal(await tiles.count(), count);
    assert.equal(await page.getByRole("link", { name: /Open Notes/ }).count(), 1);
    assert.equal(lists, 0);
  }
  assert.equal(requests, 4);
});

test("Apps shows metadata while route checks are slow and suppresses partial addresses until retry", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({ json: {
      authenticated: true, mode: "local", writable: true,
      persistentState: true, clusterName: "Home lab",
    } }),
  );
  const op = {
    id: "a".repeat(32), namespace: "lab", name: "notes", uid: "live",
    title: "Notes", package: { id: "notes" }, state: "endpointsReady",
  };
  const slow = Promise.withResolvers();
  let requests = 0, lists = 0;
  await page.route("**/api/v1/namespaces/lab/management/app-installs", (r) => {
    lists++;
    return r.fulfill({ json: { items: [op] } });
  });
  await page.route("**/api/v1/launcher?namespace=lab&includeInstallations=true", async (r) => {
    requests++;
    if (requests === 2) await slow.promise;
    return r.fulfill({ json: {
      items: [{ ...op, chart: "notes", status: "Ready", address: "https://notes.example.test/" }],
      partial: requests === 2, installations: { items: [op] },
    } });
  });
  await page.goto(base + "/#/apps?namespace=lab");
  const open = page.getByRole("link", { name: /Open Notes/ });
  const access = page.getByRole("button", { name: /Check access for Notes/ });
  const refresh = page.getByRole("button", { name: "Refresh", exact: true });
  await open.waitFor();
  const started = performance.now();
  await refresh.click();
  try {
    await access.waitFor({ timeout: 3000 });
    t.diagnostic("metadata fallback visible after " + Math.round(performance.now() - started) + " ms");
    assert.equal(await open.count(), 0);
    assert.equal(lists, 1);
  } finally {
    slow.resolve();
  }
  await page.getByText("Checking apps…").waitFor({ state: "hidden" });
  assert.equal(await open.count(), 0);
  await refresh.click();
  await open.waitFor();
  assert.deepEqual([requests, lists], [3, 1]);
});

test("Apps keeps scoped installations available while refreshing routes and rejects stale joins", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({ json: {
      authenticated: true, mode: "local", writable: true,
      persistentState: true, clusterName: "Home lab",
    } }),
  );
  const op = {
    id: "a".repeat(32), namespace: "lab", name: "notes", uid: "live",
    title: "Notes", package: { id: "notes" }, state: "endpointsReady",
  };
  let lists = 0, routes = 0;
  let items = [op];
  await page.route("**/api/v1/namespaces/lab/management/app-installs", (r) => {
    lists++;
    return r.fulfill({ json: { items } });
  });
  const slow = Promise.withResolvers();
  await page.route("**/api/v1/launcher?namespace=lab*", async (r) => {
    if (++routes === 2) await slow.promise;
    return r.fulfill({ json: { items: [
      { ...op, chart: "notes", status:"Ready", address: "https://notes.example.test/" },
    ] } });
  });
  await page.goto(base + "/#/apps?namespace=lab");
  const open = page.getByRole("link", { name: /Open Notes/ });
  const access = page.getByRole("button", { name: /Check access for Notes/ });
  const refresh = page.getByRole("button", { name: "Refresh", exact: true });
  await open.waitFor();
  items = [{ ...op, uid: "replacement" }];
  await refresh.click();
  await access.waitFor();
  assert.equal(await open.count(), 0);
  assert.equal(
    await page.getByRole("link", { name: "Installed applications" }).getAttribute("href"),
    "#/marketplace?view=directory&namespace=lab",
  );
  assert.equal(await open.count(), 0);
  slow.resolve();
  const settled = () => page.getByText("Checking apps…").waitFor({ state: "hidden" });
  await settled();
  assert.equal(await open.count(), 0);
  items = [op, { ...op, id: "b".repeat(32) }];
  await refresh.click();
  await access.waitFor({state:"hidden"});
  await settled();
  assert.equal(await open.count(), 0);
  assert.equal(await page.locator(".launch-item").count(),0);
  items = [op];
  await refresh.click();
  await open.waitFor();
  assert.deepEqual([lists, routes], [4, 4]);
});

test("Apps separates launch, pinning, private access, and release management", async (t) => {
  const { page, calls } = await fixture(t);
  const app = { chart: "nginx", name: "desk-nginx", status: "Ready" };
  let uid = "stage-uid";
  await page.route("**/api/v1/launcher*", (route) =>
    route.fulfill({
      json: {
        partial: false,
        nodeName: "pi5",
        items: [
          {
            ...app,
            namespace: "lab",
            uid: "web",
            address: "https://lab.example.test/",
          },
          {
            ...app,
            namespace: "staging",
            uid,
            address: uid === "stage-uid" ? "https://old.example.test/" : "",
          },
          {
            ...app,
            name: "desk-pihole",
            chart: "pihole",
            namespace: "network",
            uid: "dns",
            address: "https://dns.example.test/admin/",
          },
          {
            ...app,
            name: "desk-home-assistant",
            chart: "home-assistant",
            namespace: "home",
            uid: "lights",
            address: "https://home.example.test/",
          },
        ],
      },
    }),
  );
  await page
    .context()
    .route("https://*.example.test/**", (r) =>
      r.fulfill({ body: "Application", contentType: "text/html" }),
    );
  await page.goto(base + "/#/apps");
  const search = page.getByRole("searchbox", { name: "Search installed apps" });
  await page.getByRole("link", { name: /Open NGINX · lab/ }).waitFor();
  await page.locator(".desk-cluster").getByText("pi5").waitFor();
  assert.equal(await page.locator(".launch-item").count(), 4);
  assert.equal(await page.locator(".launch-dock").count(), 0);
  assert.equal(
    await page.locator(".launcher").getByText("Workspace").count(),
    0,
  );
  assert.ok(!calls.find((c) => c.path.endsWith("infrastructure")));
  assert.equal(
    await page
      .locator(".topbar .shell-icon,.topbar .appearance-picker")
      .count(),
    0,
  );
  assert.equal(await page.getByText("127.0.0.1", { exact: true }).count(), 0);
  for (const width of [320, 390, 768, 1000, 1440, 5120]) {
    await page.setViewportSize({ width, height: width === 1000 ? 625 : 900 });
    await settleLayout(page);
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    assert.ok(
      await page.evaluate(
        () =>
          document.querySelector(".topbar").getBoundingClientRect().bottom <
            innerHeight / 3 &&
          !document
            .elementFromPoint(innerWidth / 2, innerHeight - 10)
            ?.closest(".topbar,.brand"),
      ),
    );
    for (const selector of [
      ".topbar",
      ".brand",
      ".topbar :is(.mobile-menu,.compact-toggle):visible",
      ".topbar .refresh:visible",
      ".topbar .scope:visible",
      "#main-sidebar",
      ".app-search-slot input:visible",
    ]) {
      assert.equal(
        await page.locator(selector).count(),
        1,
        selector + " at " + width,
      );
    }
    assert.equal(
      await page
        .locator(".launcher :is(select,input[type=search]), .topbar .desk-find")
        .count(),
      0,
    );
    await page.evaluate(() =>
      Promise.all([...document.images].map((i) => i.decode().catch(() => {}))),
    );
    const row = await page
      .locator(".launch-item")
      .evaluateAll((els) => els.map((el) => el.getBoundingClientRect().top));
    assert.equal(
      row.filter((y) => y === row[0]).length,
      width < 500 ? 2 : width <= 768 ? 3 : 4,
      "first row at " + width,
    );
    if (process.env.DESK_APPS_SHOTS)
      await page.screenshot({
        animations: "disabled",
        path: resolve(process.env.DESK_APPS_SHOTS, "apps-" + width + ".png"),
      });
  }
  await page.setViewportSize({ width: 1366, height: 900 });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.waitForFunction(
    () => document.documentElement.classList.contains("vm-dark"),
    null,
    { timeout: 2500 },
  );
  await settleLayout(page);
  if (process.env.DESK_APPS_SHOTS) {
    await page.screenshot({
      animations: "disabled",
      path: resolve(process.env.DESK_APPS_SHOTS, "apps-dark.png"),
    });
  }
  await search.fill("nginx");
  await search.press("Enter");
  assert.equal(await page.evaluate(() => document.activeElement.tagName), "A");
  await page.keyboard.press("ArrowRight");
  assert.match(
    await page.evaluate(() =>
      document.activeElement.getAttribute("aria-label"),
    ),
    /staging/,
  );
  await page
    .getByRole("button", { name: /Options for NGINX · staging/ })
    .click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("Edit launch address").click();
  await dialog.getByLabel("Existing web address").fill("javascript:alert(1)");
  await dialog.getByText("Review link").click();
  await dialog.getByRole("alert").waitFor();
  await dialog
    .getByLabel("Existing web address")
    .fill("https://stage.example.test/path");
  await dialog.getByText("Review link").click();
  await dialog.getByText("Confirm link").click();
  await search.fill("nginx staging");
  const [tab] = await Promise.all([
    page.waitForEvent("popup"),
    search.press("Enter"),
  ]);
  await tab.waitForLoadState();
  assert.equal(tab.url(), "https://stage.example.test/path");
  assert.ok(await tab.evaluate(() => window.opener === null));
  await tab.close();
  await page.bringToFront();
  await search.fill("");
  await page.getByRole("button", { name: /Options for NGINX · lab/ }).click();
  await dialog.getByText("Pin to top").click();
  await page.locator(".launch-dock .launch-item").waitFor();
  assert.equal(
    await page.getByRole("link", { name: /Open NGINX · lab/ }).count(),
    1,
  );
  await page.getByLabel("List view", { exact: true }).click();
  await page.getByRole("button", { name: "Add shortcut" }).click();
  await dialog.getByLabel("Name", { exact: true }).fill("My lab");
  await dialog
    .getByLabel("Existing web address")
    .fill("https://lab.example.test/custom");
  await dialog.getByText("Review link").click();
  await dialog.getByText("Confirm link").click();
  uid = "replacement";
  await page.reload();
  await search.waitFor();
  await page.getByRole("link", { name: /Open My lab/ }).waitFor();
  await page.locator(".launch-dock .launch-item").waitFor();
  assert.equal(await page.locator(".launch-item").count(), 5);
  await page.getByRole("button",{name:/Set up access for NGINX · staging/}).waitFor();
  assert.equal(await page.getByRole("link", { name: /staging/ }).count(), 0);
  assert.equal(
    await page.getByRole("link", { name: /Open NGINX · lab/ }).count(),
    1,
  );
  assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
  await page.getByLabel("Make Apps the start page").click();
  await page.goto(base + "/");
  await page.waitForURL("**/#/apps");
});

test("Apps links to Marketplace with one search and the same application scope", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/launcher*", (r) =>
    r.fulfill({ json: { items: [], partial: false } }),
  );
  await page.route("**/api/v1/catalog", (r) =>
    r.fulfill({ json: { entries: [] } }),
  );
  await page.route("**/api/v1/extensions", (r) =>
    r.fulfill({ json: { items: [], packages: [] } }),
  );
  await page.route("**/api/v1/namespaces/lab/management/marketapps", (r) =>
    r.fulfill({ json: { items: [], canCreate: true } }),
  );
  await page.goto(base + "/#/apps?namespace=lab");
  await page
    .locator("main")
    .getByRole("link", { name: "Marketplace", exact: true })
    .click();
  await page.getByRole("searchbox", { name: "Search apps" }).waitFor();
  assert.equal(await page.locator(".topbar .desk-find").count(), 0);
  for (const width of [320, 390, 1440, 5120]) {
    await page.setViewportSize({ width, height: 900 });
    await page.locator(".market-feature").first().waitFor();
    await settleLayout(page);
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (process.env.DESK_APPS_SHOTS)
      await page.screenshot({
        animations: "disabled",
        path: resolve(process.env.DESK_APPS_SHOTS, "market-" + width + ".png"),
      });
  }
  await page.getByRole("searchbox", { name: "Search apps" }).fill("Pi-hole");
  assert.equal(await page.getByRole("link", { name: "Browse Pi-hole" }).count(), 0);
  // Saved legacy links still support managing existing releases.
  await page.goto(base + "/#/marketplace?namespace=lab&view=applications&chart=pihole");
  await page.getByRole("button", { name: "Configure Pi-hole" }).waitFor();
  assert.equal(
    await page.locator(".helm-target input,.helm-target select").count(),
    0,
  );
  assert.equal(await page.locator(".topbar .scope:visible").innerText(), "lab");
  assert.equal(await page.getByRole("button", { name: /^Refresh/ }).count(), 1);
  await page.getByRole("link", { name: "All applications" }).click();
  await page.getByRole("button", { name: "Configure NGINX" }).waitFor();
});

test("Apps uses the top bar to filter and refresh web destinations without a second copy", async (t) => {
  const { page } = await fixture(t);
  const items = ["lab", "staging"].map((namespace) => ({
    namespace,
    chart: "nginx",
    name: "desk-nginx",
    uid: namespace,
    status: "Ready",
    address: "https://" + namespace + ".example.test",
  }));
  let count = 0;
  await page.route("**/api/v1/launcher*", async (route) => {
    count++;
    await route.fulfill({
      json: {
        nodeName: "pi5",
        partial: false,
        items: [
          ...items,
          { ...items[0], uid: "unpublished", address: "" },
          {
            ...items[0],
            uid: "rejected",
            address: "https://service.namespace.svc",
          },
        ],
      },
    });
  });
  await page.goto(base + "/#/apps?namespace=lab");
  const lab = page.getByRole("link", { name: /Open NGINX · lab/ });
  await lab.waitFor();
  assert.equal(await page.locator(".launch-item").count(), 3);
  assert.equal(await page.locator("a.launch-item").count(),1);
  await lab.hover();
  assert.equal(
    await lab
      .locator("strong svg")
      .evaluate((el) => getComputedStyle(el).opacity),
    "1",
  );
  const previous = count;
  await Promise.all([
    page.waitForResponse((r) => r.url().includes("launcher?namespace=lab")),
    page.getByRole("button", { name: "Refresh", exact: true }).click(),
  ]);
  assert.equal(count, previous + 1);
  await page.locator(".topbar .scope").click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "All namespaces" })
    .click();
  await page.getByRole("link", { name: /Open NGINX · staging/ }).waitFor();
  assert.equal(await page.locator(".launch-item").count(), 4);
  await page
    .locator("main")
    .getByRole("link", { name: "Marketplace", exact: true })
    .click();
  await page.getByRole("searchbox", { name: "Search apps" }).waitFor();
  assert.equal(await page.locator(".crumb-cluster").innerText(), "pi5");
});

test("rollout paging stays above Recent tasks with a stable namespace control", async (t) => {
  const { page } = await fixture(t);
  await page.goto(base + "/#/dashboard");
  await page.waitForFunction(() => sessionStorage.getItem("clusterdesk.vm.tasks.cluster"));
  await page.evaluate(() => {
    const key = "clusterdesk.vm.tasks.cluster";
    const { scope } = JSON.parse(sessionStorage.getItem(key));
    sessionStorage.setItem(key, JSON.stringify({ scope, rows: [{
      action: "start", state: "Completed", name: "guest", namespace: "lab",
      uid: "one", id: "first", at: Date.now(), finished: Date.now(),
    }] }));
  });
  await page.reload();
  await page.route("**/api/v1/operations/rollouts*", (route) =>
    route.fulfill({ json: {
      state: "available", sources: [],
      items: Array.from({ length: 152 }, (_, i) => ({
        namespace: "lab", kind: "Deployment", name: "service-" + i,
        uid: String(i), health: "Ready", ready: 1, desired: 1,
      })),
    }}),
  );
  const next = page.locator(".grid-foot .pager").getByRole("button", { name: "Next" });
  const tray = page.locator(".vm-tray");
  const scope = page.locator(".topbar button.scope");
  const notice = page.locator(".grid-foot").getByText(/Page 1 of /);
  const size = page.getByLabel("Rows per page for Rollouts");
  const counts = [];
  for (const [width, height] of [[1440, 800], [1024, 768], [820, 900], [390, 844], [320, 640], [2560, 1440]]) {
    await page.setViewportSize({ width, height });
    await page.goto(base + "/#/rollouts?namespace=cdi");
    await notice.waitFor();
    await tray.waitFor();
    const first = await scope.boundingBox();
    await page.goto(base + "/#/rollouts?namespace=long-namespace-name-for-a-large-project");
    await page.getByRole("button", { name: "long-namespace-name-for-a-large-project", exact: true }).first().waitFor();
    await notice.waitFor();
    assert.deepEqual(await scope.boundingBox(), first, "Stable namespace width at " + width);
    const bar = await tray.boundingBox();
    const side = await page.locator(".sidebar").boundingBox();
    assert.equal(bar.x, width > 760 ? side.x + side.width : 0);
    assert.equal(Math.round(bar.y + bar.height), height);
    assert.equal(await size.inputValue(), "auto");
    counts.push(await page.locator("tbody tr").count());
    const pager = await next.boundingBox();
    assert.ok(pager.y >= 0 && pager.y + pager.height <= bar.y, "Next above Recent tasks at " + width);
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.ok(await page.locator(".grid-foot select, .grid-tools select").evaluateAll(
      (fields) => fields.every((field) => parseFloat(getComputedStyle(field).paddingInlineEnd) >= 30),
    ));
  }
  assert.ok(counts[5] > counts[0] && counts[0] > counts[3], String(counts));
  await size.selectOption("50");
  await page.getByText("Page 1 of 4").waitFor();
  const wrap = page.locator(".resource-grid .table-wrap").first();
  await wrap.evaluate((el) => { el.scrollTop = el.scrollHeight; });
  assert.ok(await wrap.evaluate((el) => el.scrollTop > 0));
  await next.click();
  await page.getByText("Page 2 of 4").waitFor();
  assert.equal(await wrap.evaluate((el) => el.scrollTop), 0);
  await page.route("**/api/v1/operations/rollouts/lab/Deployment/*", r =>
    r.fulfill({ status: 403, json: { message: "No access" } }));
  const workload = page.locator('[data-rollout="53"]');
  await workload.click();
  await page.getByRole("link", { name: "Back to Rollouts" }).click();
  await page.getByText("Page 2 of 4").waitFor();
  await page.waitForFunction(() => document.activeElement?.dataset.rollout === "53");
  await size.selectOption("auto");
  await page.reload();
  await notice.waitFor();
  assert.equal(await size.inputValue(), "auto");
  await page.locator(".compact-toggle").click();
  await page.waitForFunction(() =>
    document.querySelector(".vm-tray").getBoundingClientRect().left ===
      document.querySelector(".sidebar").getBoundingClientRect().right);
  const filter = page.getByLabel("Search rollouts");
  await filter.fill("service");
  await next.click();
  await page.getByText(/Page 2 of /).waitFor();
  await scope.click();
  await page.locator(".ns-option").filter({ hasText: /^lab$/ }).first().click();
  await page.waitForURL(/namespace=lab/);
  await notice.waitFor();
  assert.equal(await filter.inputValue(), "service");
  assert.equal(await page.locator("[data-rollout]").first().textContent(), "service-0");
  await page.emulateMedia({ forcedColors: "active" });
  assert.notEqual(await size.evaluate(el => getComputedStyle(el).appearance), "none");
});

test("Enter prefers a valid typed namespace over a sole substring during incomplete discovery", async (t) => {
  const { page, vms } = await fixture(t);
  vms[0].namespace = "staging-prod";
  await page.route("**/api/v1/managed-namespaces*", r =>
    r.fulfill({ status: 403, json: { message: "Restricted" } }));
  await page.goto(base + "/#/vms");
  await page.locator(".topbar .scope").click();
  const search = page.getByRole("searchbox", { name: "Search namespaces" });
  await search.fill("staging");
  await page.getByRole("button", { name: "staging-prod", exact: true }).first().waitFor();
  const manual = page.getByRole("button", { name: "staging", exact: true });
  await manual.waitFor();
  assert.equal(await manual.getAttribute("aria-description"), "Open by name");
  await search.press("Enter");
  await page.waitForURL(/namespace=staging$/);
});

test("ready external DNS separates provider status from controller diagnostics", async (t) => {
  const { page } = await dnsFixture(t, { external: true, mode: "git", count: 0 });
  await page.goto(base + "/#/dns");
  await page.getByText(/Provider publication has not been checked/).waitFor();
  const diagnostic = page.getByText("Watching all namespaces", { exact: false });
  assert.equal(await diagnostic.isVisible(), false);
  await page.getByText("Controller details", { exact: true }).click();
  await diagnostic.waitFor();
  await page.locator(".dns-records a").first().click();
  await page.waitForURL(/tab=domains/);
});

test("phone rollouts surface off-page failures and retain clear scope and pagination", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/operations/rollouts*", (r) =>
    r.fulfill({ json: {
      state: "available", sources: [],
      items: Array.from({ length: 152 }, (_, i) => ({
        namespace: "monitoring", kind: "Deployment", name: "service-" + i,
        uid: String(i), health: i === 151 ? "Failed" : "Ready", ready: i === 151 ? 0 : 1, desired: 1,
      })),
    }}),
  );
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(base + "/#/rollouts");
  await page.locator("[data-rollout]").first().waitFor();
  assert.ok(await page.locator("tbody tr").count() >= 3, "Show three short workloads at 320px");
  const scope = page.locator(".topbar button.scope");
  assert.equal((await scope.innerText()).trim(), "All namespaces");
  assert.ok((await page.locator("[data-rollout]").first().boundingBox()).height >= 44);
  const failed = page.getByRole("button", { name: "1 failed" });
  await failed.click();
  assert.equal(await page.locator("[data-rollout]").count(), 1);
  await page.locator('[data-rollout="151"]').waitFor();
  assert.equal(await failed.getAttribute("aria-pressed"), "true");
  await failed.click();
  await page.locator(".table-filters").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Health").selectOption("Failed");
  await dialog.getByRole("button", { name: "Done" }).click();
  await page.locator('[data-rollout="151"]').waitFor();
  await failed.click();
  await page.goto(base + "/#/rollouts?namespace=long-namespace-with-a-common-prefix-prod");
  const picker = page.getByLabel("Colour theme", { exact: true });
  await picker.selectOption("dark");
  assert.ok(await picker.evaluate((field) =>
    field.parentElement.scrollWidth <= field.parentElement.clientWidth
  ));
  const refresh = page.locator(".page-actions").getByRole("button", { name: "Refresh" });
  assert.equal(await refresh.innerText(), "");
  await refresh.focus();
  await page.getByRole("tooltip").getByText(/^Read /).waitFor();
  await page.keyboard.press("Escape");
  assert.equal(await page.getByRole("tooltip").count(), 0);
  const suffix = scope.getByText(/-prod$/, { exact: true }).last();
  await suffix.waitFor();
  assert.ok(await suffix.evaluate((el) => el.scrollWidth <= el.clientWidth));
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
});

test("interrupted rollout confirmation makes the uncertainty explicit and discards the token", async (t) => {
  const { page, reply } = await storageFixture(t);
  const workload = {
    namespace: "lab", kind: "Deployment", name: "web", uid: "web-id",
    generation: 3, observedGeneration: 3, strategy: "RollingUpdate",
    health: "Ready", desired: 1, ready: 1, available: 1, updated: 1,
  };
  await reply("operations/rollouts/lab/Deployment/web*", {
    workload, restart: true, revisions: [], pods: [],
    historyState: "available", podState: "available",
  });
  const writes = [];
  await page.route("**/namespaces/lab/operations/rollouts/Deployment/web", (route) => {
    const draft = route.request().postDataJSON();
    writes.push(draft);
    if (draft.confirm) return route.abort("failed");
    return route.fulfill({ json: {
      state: "review", token: "review-" + writes.length, impact: ["Replace Pods"],
      expires: Math.floor(Date.now() / 1000) + 300,
    }});
  });
  await page.goto(base + "/#/rollouts?scope=lab&kind=Deployment&workload=web");
  await opButton(page, "Review restart").click();
  await opButton(page, "Run admission review").click();
  await page.getByLabel("Type web to confirm").fill("web");
  await opButton(page, "Confirm restart").click();
  await page.getByText(/Outcome unknown.*check its generation/).waitFor();
  assert.equal(await page.getByLabel("Type web to confirm").count(), 0);
  await opButton(page, "Run admission review").click();
  assert.equal(await page.getByLabel("Type web to confirm").inputValue(), "");
  assert.equal(writes.length, 3);
  assert.equal(writes[2].confirm, undefined);
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "hidden" });
});

test("VM power controls expose pause directly and describe it before any write", async (t) => {
  const { page } = await fixture(t);
  await access(page, "administrator");
  const writes = await administration(page, {
    ...adminReport,
    name: "pi-vm",
    uid: "vm-running",
    instanceUID: "running-boot",
    instanceVersion: "24",
    actions: ["pause", "restart"],
  });
  await page.goto(base + "/#/vms");
  await page.getByRole("button", { name: "pi-vm", exact: true }).click();
  const bar = page.getByRole("group", { name: "VM actions" });
  const pause = bar.getByRole("button", { name: "Pause", exact: true });
  await page.setViewportSize({ width: 320, height: 720 });
  await pause.waitFor();
  const positions = await bar
    .locator("button:visible")
    .evaluateAll((buttons) =>
      buttons.map((b) => Math.round(b.getBoundingClientRect().top)),
    );
  assert.equal(new Set(positions).size, 1);
  await pause.focus();
  await page.getByRole("tooltip").getByText("Pause", { exact: true }).waitFor();
  assert.equal(await pause.innerText(), "");
  await page.keyboard.press("Escape");
  assert.equal(await page.getByRole("tooltip").count(), 0);
  await pause.click();
  await page.getByRole("button", { name: "Pause 1 VM" }).waitFor();
  assert.equal(writes.length, 0);
});
test("icon tools show names on focus and touch hold without activating", async (t) => {
  const { page } = await fixture(t, { touch: true });
  await access(page, "administrator");
  await page.goto(base + "/#/disks");
  const add = page.getByRole("button", { name: "Create blank disk" });
  await add.focus();
  await page.getByRole("tooltip").getByText("Create blank disk").waitFor();
  await page.keyboard.press("Escape");
  await add.blur();
  assert.ok((await add.boundingBox()).height >= 44);
  const box = await add.boundingBox();
  const touch = await page.context().newCDPSession(page);
  await touch.send("Input.dispatchTouchEvent", {
    type: "touchStart",
    touchPoints: [{ x: box.x + 15, y: box.y + 15 }],
  });
  await page.getByRole("tooltip").waitFor();
  await touch.send("Input.dispatchTouchEvent", {
    type: "touchEnd",
    touchPoints: [],
  });
  assert.equal(await page.getByRole("dialog").count(), 0);
  await add.tap();
  await page.getByRole("dialog").waitFor();
});

test("short phones keep claim paging visible and move filters into a drawer", async (t) => {
  const { page, reply } = await storageFixture(t);
  await page.setViewportSize({ width: 320, height: 640 });
  await reply("storage/claims*", {
    state: "available",
    items: Array.from({ length: 30 }, (_, i) => ({
      uid: String(i), namespace: "lab", name: "claim-" + i,
      phase: i === 5 ? "Pending" : "Bound", storageClass: "local",
      requested: "1Gi", capacity: "1Gi",
    })),
  });
  await page.goto(base + "/#/storage");
  const filters = page.getByRole("button", { name: "Filters", exact: true });
  await filters.waitFor({timeout: 4000});
  await page.waitForFunction(() => {
    const pager = document.querySelector(".pager");
    const tray = document.querySelector(".vm-tray");
    return pager && pager.getBoundingClientRect().bottom <= (tray?.getBoundingClientRect().top ?? innerHeight);
  }, undefined, {timeout: 4000});
  await filters.click();
  const drawer = page.getByRole("dialog");
  await drawer.getByLabel("Status", { exact: true }).selectOption("Pending");
  await drawer.getByRole("button", { name: "Done" }).click();
  await page.getByRole("link", { name: "claim-5", exact: true }).waitFor();
  await page.getByRole("button", { name: "Filters (1)" }).click();
  await page.setViewportSize({ width: 1366, height: 800 });
  await drawer.waitFor({ state: "hidden" });
  assert.equal(await page.getByLabel("Status", { exact: true }).inputValue(), "Pending");
});

test("Marketplace distinguishes unavailable source, stalled Pod and private release", async (t) => {
  const { page } = await fixture(t);
  const path = base + "/#/marketplace?namespace=lab&view=applications";
  const requests = [];
  let ready = false;
  await page.route("**/management/marketapps*", (r) => {
    requests.push(r.request().method());
    return r.fulfill({
      json: {
        sources: [ready ? "K3s" : "Flux"], canCreate: ready,
        items: ready ? [
          { name: "desk-pihole", chart: "pihole", version: "1.1.0",
            uid: "dns", status: "Waiting for pod", actions: [],
            data: { service: "ClusterIP", claim: "settings", secret: "dns" } },
          { name: "desk-nginx", chart: "nginx", version: "1.1.0",
            uid: "web", status: "Ready", actions: [],
            runtime: { health: "Healthy", restarts: 0, address: "http://desk-nginx.lab.svc/" },
            data: { service: "ClusterIP" } },
        ] : [],
      },
    });
  });
  await page.goto(path);
  await page.getByText(/approved chart repository is unavailable/).waitFor();
  const configure = page.getByRole("button", { name: "Configure Pi-hole" });
  assert.equal(await configure.isDisabled(), true);
  ready = true;
  await page.reload();
  await page.getByText(/Waiting for pod/).waitFor();
  await page.getByText("desk-nginx.lab.svc · ClusterIP").waitFor();
  assert.equal(await configure.isEnabled(), true);
  await page.getByRole("link", { name: "desk-nginx", exact: true }).click();
  await page.getByRole("heading", { name: "desk-nginx", exact: true }).waitFor();
  assert.equal(await page.getByRole("link", { name: "Open application" }).count(), 0);
  assert.ok(requests.length >= 2 && requests.every((m) => m === "GET"));
});

import { guidedTests } from "./market-guided.mjs";
guidedTests(test, fixture, () => base);

if (process.env.DESK_BROWSER_SOCKET) {
  test("Isolated signed Marketplace install", async (t) => {
    const { nativeInstall } = await import("./market-native.mjs");
    const { page } = await fixture(t);
    await nativeInstall(page, base);
  });
}

import { longhornWorkspaceTests } from "./longhorn-workspace.mjs";
longhornWorkspaceTests(storageFixture, () => base);

import { registerAppearanceTests } from "./appearance.mjs";
registerAppearanceTests(fixture, () => base);

import { dnsSetupTests } from "./dns-setup.mjs";
dnsSetupTests(dnsFixture, () => base);

import { dnsExperienceTests } from "./dns-experience.mjs";
dnsExperienceTests(dnsFixture, () => base);

import { shellLifecycleTests } from "./shell-lifecycle.mjs";
shellLifecycleTests(test, fixture, networkFixture, () => base, directory);

import { performanceTests, refreshTests } from "./performance.mjs";
performanceTests(test, fixture, () => base, directory);
refreshTests(test, fixture, () => base);

test("dashboard reuses formatted search text until the host snapshot changes", async (t) => {
  const { page, nodes } = await fixture(t);
  // Count projection of a value outside the visible page, independent of timing.
  await page.addInitScript(() => {
    window.projections = 0;
    const proto = Intl.NumberFormat.prototype;
    const getter = Object.getOwnPropertyDescriptor(proto, "format").get;
    Object.defineProperty(proto, "format", {
      get() {
        const format = getter.call(this);
        return (value) => {
          if (value === 0.123456) window.projections++;
          return format(value);
        };
      },
    });
  });
  for (let i = 1; i < 5000; i++)
    nodes.push({ ...nodes[0], name: "host-" + i, cpuUsedCores: 0.123456, memoryUsedGiB: 1 });
  await page.goto(base);
  const search = page.getByLabel("Search dashboard hosts");
  await search.fill("missing");
  const projected = await page.evaluate(() => window.projections);
  assert.ok(projected >= 4999);
  await search.fill("missing again");
  assert.equal(await page.evaluate(() => window.projections), projected);
  nodes[1].name = "missing again";
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await page.getByRole("button", { name: "missing again", exact: true }).waitFor();
});

test("custom viewer keeps batch filters but resets local paging and namespace cursors", async (t) => {
  const { page } = await fixture(t);
  const requests = [];
  await page.route("**/api/v1/modules/custom-widget**", (r) => {
    const q = new URL(r.request().url()).searchParams;
    const namespace = q.get("namespace"), cursor = q.get("cursor");
    requests.push(Object.fromEntries(q));
    const items = Array.from({ length: 14 }, (_, i) => ({
      uid: String(i), name: namespace + (cursor ? "-second-" : "-first-") + i,
      namespace, kind: "Widget", status: i ? "Ready" : "Pending", fields: {}, detail: "",
    }));
    return r.fulfill({ json: {
      module: "custom-widget", warnings: [], items, next: cursor ? undefined : "a+/=",
    } });
  });
  const url = base + "/#/module/custom-widget?namespace=";
  await page.goto(url + "lab");
  await page.getByLabel("Rows per page for resources").selectOption("10");
  await page.getByLabel("Search resources").fill("lab");
  await page.getByLabel("Filter status").selectOption("Ready");
  await page.getByRole("button", { name: "Sort by Resource", exact: true }).press("Enter");
  await page.getByRole("button", { name: "Next", exact: true }).click();
  await page.getByText("Page 2 of 2").waitFor();
  await page.getByRole("button", { name: "Next batch" }).press("Enter");
  const first = page.locator("tbody .resource-name").first();
  await first.waitFor();
  assert.equal(await first.innerText(), "lab-second-1");
  assert.equal(await page.getByLabel("Search resources").inputValue(), "lab");
  assert.equal(await page.getByLabel("Filter status").inputValue(), "Ready");
  assert.equal(await page.locator("th[aria-sort]").getAttribute("aria-sort"), "ascending");
  await page.goto(url + "other");
  await page.getByRole("button", { name: "other-first-0", exact: true }).waitFor();
  await page.goto(url + "lab");
  await first.waitFor();
  assert.equal(await first.innerText(), "lab-first-0");
  assert.deepEqual(requests, [
    { namespace: "lab", page: "viewer" },
    { namespace: "lab", page: "viewer", cursor: "a+/=" },
    { namespace: "other", page: "viewer" },
    { namespace: "lab", page: "viewer" },
  ]);
});

test("Discover sends all selectors with a cursor and restarts when search changes", async (t) => {
  const { page } = await fixture(t);
  await page.route("**/api/v1/session", (r) => r.fulfill({ json: {
    authenticated: true, mode: "local", writable: true, applicationCatalog: true,
    applicationAdmin: true, persistentState: true, clusterName: "Home",
  } }));
  const requests = [];
  await page.route("**/api/v1/marketplace/applications?*", (r) => {
    const q = Object.fromEntries(new URL(r.request().url()).searchParams);
    requests.push(q);
    const title = q.q + (q.cursor ? " second" : " first");
    return r.fulfill({ json: {
      items: [{
        title, id: "sample", version: "1.0.0", publisher: "lab", repository: "lab",
        digest: "sha256:" + "a".repeat(64), categories: ["Home"], architectures: ["arm64"],
      }],
      warnings: [], categories: ["Home"], nextCursor: q.cursor ? undefined : "p+/=",
    } });
  });
  await page.goto(base + "/#/marketplace");
  const catalog = page.getByRole("region", { name: "Application catalog" });
  await catalog.getByLabel("Category").selectOption("Home");
  await catalog.getByLabel("Architecture").selectOption("arm64");
  const search = page.getByRole("searchbox", { name: "Search apps" });
  await search.fill("server");
  await catalog.getByRole("button", { name: "View server first" }).waitFor();
  await catalog.getByRole("button", { name: "Next", exact: true }).press("Enter");
  await catalog.getByRole("button", { name: "View server second" }).waitFor();
  const filters = { signed: "true", limit: "25", architecture: "arm64", category: "Home" };
  assert.deepEqual(requests.at(-1), { ...filters, q: "server", cursor: "p+/=" });
  await search.fill("data");
  await catalog.getByRole("button", { name: "View data first" }).waitFor();
  assert.deepEqual(requests.at(-1), { ...filters, q: "data" });
});
import { exercise, allowedRequest } from "../scripts/endurance.mjs";
test("endurance browser traverses the console and restores connectivity", async t => {
  const {page} = await fixture(t);
  page.setDefaultTimeout(10000);
  let signedIn = false;
  await page.route("**/api/v1/session", r =>
    r.fulfill({json: signedIn ? signedInIdentity : accountIdentity()}));
  await page.route("**/auth/password", r => {
    signedIn = true;
    return r.fulfill({status: 204});
  });
  const origin = base;
  const violations = [];
  await page.route("**/*", r => {
    const req = r.request();
    if (allowedRequest(origin, req.url(), req.method(), !signedIn)) return r.fallback();
    violations.push(req.method());
    return r.abort();
  });
  await page.goto(origin + "/#/marketplace");
  await page.locator("#sign-in-username").fill("fixture");
  await page.locator("#sign-in-password").fill("fixture-only");
  await page.getByRole("button", { name:"Sign in", exact:true }).click();
  await page.locator('main[data-page="marketplace"] .market-showcase').waitFor();
  await exercise(page, origin, "lab");
  const result = await exercise(page, origin, "lab");
  assert.equal(Object.keys(result.steps).length, 6);
  assert.deepEqual(violations, []);
});
test("endurance browser only allows its origin and an explicit login", () => {
  const host = "https://console.test";
  assert.ok(allowedRequest(host, host+"/api/v1/session", "GET", false));
  assert.ok(allowedRequest(host, host+"/auth/password", "POST", true));
  assert.ok(!allowedRequest(host, host+"/auth/password", "POST", false));
  assert.ok(!allowedRequest(host, "https://other.test/", "GET", true));
  for (const method of ["POST", "DELETE", "PATCH", "PUT"])
    assert.ok(!allowedRequest(host, host+"/api/v1/install", method, true));
});

test("Console updates require review and recover status on refresh without resubmitting", async t => {
  const { page } = await deskBrowser(t);
  const offer = {state:"available", channel:"preview", current:"1.5.0-rc.80",target:"1.5.0-rc.81",owner:"helm",release:"desk",namespace:"lab"};
  let applies=0, phase="backup";
  await page.route("**/api/v1/desk/updates**", route => {
    const req=route.request(), path=new URL(req.url()).pathname;
    if(path.endsWith("/review")) return route.fulfill({json:{...offer,reviewId:"r".repeat(64),revision:"12"}});
    if(path.endsWith("/apply")){
      applies++;
      assert.deepEqual(Object.keys(req.postDataJSON()).sort(),["idempotencyKey","reviewId"]);
      return route.fulfill({status:202,json:{...offer,operationId:"a".repeat(64)}});
    }
    return route.fulfill({json:path.includes("/operations/")?{...offer,phase,revision:"12",operationId:"a".repeat(64)}:offer});
  });
  await page.goto(base+"/#/settings?section=updates");
  await page.getByRole("button",{name:"Review update"}).click();
  assert.equal(applies,0);
  await page.getByText(/terminal sessions/).waitFor();
  await page.getByRole("button",{name:"Upgrade to 1.5.0-rc.81"}).click();
  await page.getByText("Backing up settings").waitFor();
  phase="restored";
  await page.reload();
  await page.getByText(/Previous version restored/).waitFor();
  assert.equal(applies,1);
});

test("Flux update review offers a draft only and never claims deployment", async t => {
  const {page} = await deskBrowser(t);
  const offer={state:"proposal",owner:"flux",channel:"preview",current:"1.5.0-rc.80",target:"1.5.1",commit:"a".repeat(40),digest:"sha256:"+"1".repeat(64)};
  let drafts=0;
  await page.route("**/api/v1/desk/updates**",route=>{
    const path=new URL(route.request().url()).pathname;
    if(path.endsWith("/review"))return route.fulfill({json:{...offer,reviewId:"d".repeat(64),repository:"org/lab",base:"main"}});
    if(path.endsWith("/apply")){
      drafts++;
      return route.fulfill({status:202,json:{...offer,state:"draft",pullUrl:"https://github.com/org/lab/pull/7"}});
    }
    return route.fulfill({json:offer});
  });
  await page.goto(base+"/#/settings?section=updates");
  await page.getByRole("button",{name:"Review update"}).click();
  assert.equal(drafts,0);
  assert.equal(await page.getByText(/terminal sessions/).count(),0);
  await page.getByRole("button",{name:"Create draft pull request"}).click();
  await page.getByRole("link",{name:"Open draft pull request"}).waitFor();
  assert.equal(drafts,1);
});

test("Console update notice links to Settings and snoozes only the offered version",async t=>{
  const {page}=await deskBrowser(t);
  const offer={state:"available",owner:"helm",channel:"preview",current:"1.5.0-rc.80",target:"1.5.1",lastCheck:"2026-12-01T12:00:00Z"};
  await page.route("**/api/v1/session",r=>r.fulfill({json:{mode:"local",authenticated:true,writable:true,applicationAdmin:true,consoleUpdates:true,profileID:"demo",preferences:true}}));
  await page.route("**/api/v1/desk/updates",r=>r.fulfill({json:offer}));
  await page.goto(base+"/#/settings");
  const notice=page.getByTitle("Cluster Desk 1.5.1 available");
  await notice.click();
  await page.getByRole("button",{name:"Remind me in 7 days"}).click();
  await notice.waitFor({state:"hidden"});
  await page.getByRole("button",{name:"Review update"}).waitFor();
  offer.target="1.5.2";
  await page.reload();
  await page.getByTitle("Cluster Desk 1.5.2 available").waitFor();
});

test("Apps groups and recent launches follow live identities across reload", async (t) => {
  const { page, calls } = await fixture(t);
  let uid = "first";
  await page.route("**/api/v1/launcher*", (r) =>
    r.fulfill({
      json: {
        partial: false,
        items: ["nginx", "pihole", "home-assistant"].map((chart, j) => ({
          chart,
          namespace: "lab",
          name: "desk-" + chart,
          status: "Ready",
          uid: j ? chart : uid,
          address: "https://" + chart + ".example.test/",
        })),
      },
    }),
  );
  await page
    .context()
    .route("https://*.example.test/**", (r) => r.fulfill({ body: "Ready" }));
  await page.goto(base + "/#/apps");
  const button = (name) => page.getByRole("button", { name, exact: true });
  const dialog = page.getByRole("dialog");
  await page.locator(".launch-item").first().waitFor();
  assert.equal(await button("New group").count(), 1);
  for (const name of ["Home", "Network"]) {
    await button("New group").click();
    await dialog.getByLabel("Group name").fill(name);
    await dialog.getByRole("checkbox", { name: /NGINX/ }).check();
    await button("Create group").click();
  }
  const tabs = page.getByRole("tablist", { name: "App views" });
  assert.equal(await tabs.getByRole("tab").count(), 3);
  await tabs.getByRole("tab", { name: "My groups" }).focus();
  for (const [key, name] of [
    ["End", "Pinned"],
    ["ArrowRight", "My groups"],
    ["ArrowLeft", "Pinned"],
    ["Home", "My groups"],
    ["ArrowRight", "All apps"],
  ]) {
    await page.keyboard.press(key);
    const selected = tabs.getByRole("tab", { selected: true, name });
    assert(await selected.evaluate((el) => el === document.activeElement));
    assert.equal(await page.getByRole("tabpanel", { name }).count(), 1);
  }
  assert.equal(await page.locator(".launch-item").count(), 3);
  const [tab] = await Promise.all([
    page.waitForEvent("popup"),
    page.getByRole("link", { name: /Open NGINX/ }).click(),
  ]);
  await tab.close();
  await page.reload();
  const recent = page.getByRole("region", { name: "Recently used" });
  await recent.getByText("NGINX").waitFor();
  assert.equal(
    await page.locator(".launch-item").filter({ hasText: "NGINX" }).count(),
    2,
  );
  await button("View all").click();
  await button("Clear recent apps").click();
  assert.equal(await recent.count(), 0);
  await button("Edit Home").click();
  await dialog.getByLabel("Group name").fill("Home lab");
  await button("Save changes").click();
  await button("Edit Home lab").click();
  await button("Delete group").click();
  await button("Confirm deletion").click();
  assert.equal(await page.locator(".launch-item").count(), 3);
  uid = "replacement";
  await page.reload();
  await page.getByText("Ungrouped", { exact: true }).waitFor();
  assert.equal(
    await page
      .locator(".launch-group")
      .filter({ hasText: "Network" })
      .locator(".launch-item")
      .count(),
    0,
  );
  assert.equal(await page.locator(".launch-item").count(), 3);
  assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
});

test("Apps and Discover contain every catalog icon in both themes", async (t) => {
  const { page } = await fixture(t);
  const root = process.env.CLUSTER_DESK_ARTWORK;
  const json = async (name) =>
    JSON.parse(await readFile(resolve(root, name), "utf8"));
  // The normal fixture is deliberately wide. Point at cluster-desk-apps/preview
  // to exercise every real offer with its pinned PNG, including pending entries.
  const offers = root
    ? await json("offers.json")
    : { sample: { description: "Sample app" } };
  const artwork = root ? await json("artwork.json") : {};
  const assets = new Map(),
    cards = [];
  for (const [id, offer] of Object.entries(offers)) {
    const meta = root
      ? (await json("packages/" + id + ".json")).template.metadata
      : { title: "Sample", website: "https://example.test/" };
    const png = root
      ? await readFile(resolve(root, "icons", id + ".png"))
      : Buffer.from(
          await page.evaluate(() => {
            const c = document.createElement("canvas");
            c.width = 120;
            c.height = 60;
            c.getContext("2d").fillRect(0, 0, 120, 60);
            return c.toDataURL().split(",")[1];
          }),
          "base64",
        );
    const iconDigest =
      "sha256:" + createHash("sha256").update(png).digest("hex");
    if (root) assert.equal(artwork[id].digest, iconDigest);
    assets.set(iconDigest, png);
    cards.push({
      id,
      title: meta.title,
      website: meta.website,
      description: offer.description,
      blocked: offer.blocked,
      iconDigest,
      version: "1.0.0",
      publisher: "cluster-desk",
      repository: "preview",
      categories: offer.tags ?? ["Media"],
      digest: "sha256:" + createHash("sha256").update(id).digest("hex"),
      architectures: ["amd64", "arm64"],
    });
  }
  const installs = cards
    .filter((c) => !c.blocked)
    .map(({ id, title, iconDigest }, i) => ({
      name: id,
      namespace: id,
      uid: "uid-" + i,
      id: (i + 1).toString(16).padStart(32, "0"),
      delivery: "k3s",
      state: "endpointsReady",
      package: { id },
      title,
      iconDigest,
    }));
  const route = (url, json) =>
    page.route("**/api/v1/" + url, (r) => r.fulfill({ json }));
  await route("session", {
    authenticated: true,
    writable: true,
    mode: "local",
    clusterName: "Kubelab",
    applicationCatalog: true,
    applicationAdmin: true,
    persistentState: true,
  });
  await route("marketplace/applications**", {
    items: cards,
    categories: [...new Set(cards.flatMap((c) => c.categories))],
    warnings: [],
  });
  await route("management/app-installs", { items: installs });
  await route("launcher*", {
    partial: false,
    items: installs.map((a) => ({
      ...a,
      chart: a.name,
      status: "Ready",
      address: "https://" + a.name + ".example.test/",
    })),
  });
  await page.route("**/api/v1/marketplace/icons/*", (r) =>
    r.fulfill({
      contentType: "image/png",
      body: assets.get(r.request().url().split("/").pop()),
    }),
  );
  const shots = process.env.DESK_APPS_SHOTS;
  async function verify(selector, expected) {
    const imgs = page.locator(selector + " .market-mark img");
    await imgs.first().waitFor();
    const bad = await imgs.evaluateAll(async (els) => {
      await Promise.all(
        els.map((e) => {
          e.loading = "eager";
          return e.decode();
        }),
      );
      return els
        .filter((e) => {
          const image = e.getBoundingClientRect(),
            frame = e.parentElement.getBoundingClientRect();
          return (
            !e.naturalWidth ||
            !e.naturalHeight ||
            Math.abs(frame.width - frame.height) > 1 ||
            image.width < 24 ||
            image.height < 24 ||
            image.left < frame.left + 1 ||
            image.top < frame.top + 1 ||
            image.right > frame.right - 1 ||
            image.bottom > frame.bottom - 1 ||
            getComputedStyle(e).objectFit !== "contain"
          );
        })
        .map((e) => e.src);
    });
    assert.deepEqual(bad, []);
    assert.equal(await imgs.count(), expected);
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  }
  await page
    .context()
    .route("https://*.example.test/**", (r) => r.fulfill({ body: "Ready" }));
  for (const view of ["marketplace", "apps"]) {
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.goto(base + "/#/" + view);
    const apps = view === "apps";
    if (apps) {
      await page.locator(".launch-item").first().waitFor();
      const launches = (await page.locator(".launch-item").all()).slice(0, 6);
      for (const link of launches) {
        const [tab] = await Promise.all([
          page.waitForEvent("popup"),
          link.click(),
        ]);
        await tab.close();
      }
      assert.deepEqual(
        await page.locator(".launch-strip strong").allTextContents(),
        (await page.locator(".launch-item strong").allTextContents())
          .slice(0, 6)
          .reverse(),
      );
      await page.getByRole("button", { name: "New group" }).click();
      const dialog = page.getByRole("dialog");
      await dialog.getByLabel("Group name").fill("Daily tools");
      for (const checkbox of (await dialog.getByRole("checkbox").all()).slice(
        0,
        6,
      ))
        await checkbox.check();
      if (shots) await page.screenshot({ path: shots + "/group-editor.png" });
      await dialog.getByRole("button", { name: "Create group" }).click();
      await verify(".launch-strip", launches.length);
    }
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      await page.waitForFunction(
        (t) => document.documentElement.style.colorScheme === t,
        theme,
      );
      for (const width of [1440, 320]) {
        await page.setViewportSize({ width, height: 1000 });
        await page.evaluate(() => document.fonts.ready);
        await verify(
          apps ? ".launch-grid" : ".market-shelf",
          apps ? installs.length : cards.length,
        );
        if (shots)
          await page.screenshot({
            path: shots + "/catalog-" + view + "-" + theme + width + ".png",
            fullPage: true,
          });
      }
    }
    if (apps) {
      await page.getByRole("button", { name: "List view" }).click();
      await verify(".launch-list", installs.length);
    }
  }
});

test("Apps counts every installation, guides private access and keeps blocked tiles out of recents", async (t) => {
  const { page } = await fixture(t);
  const ops = ["Jellyfin", "Valkey", "Renovate", "Memos"].map((title, i) => ({
    id: String(i + 1).repeat(32),
    namespace: "lab",
    name: title.toLowerCase(),
    uid: "owner-" + i,
    title,
    package: { id: title.toLowerCase(), digest: "pinned" },
    profile: "private",
    planDigest: "approved",
    accessKind: ["web", "client"][i],
    state: ["endpointsReady", "endpointsReady", "suspended", "failed"][i],
  }));
  const artwork = process.env.CLUSTER_DESK_ARTWORK;
  if (artwork) {
    for (const op of ops) {
      const body = await readFile(resolve(artwork, "icons", op.name + ".png"));
      op.iconDigest = "sha256:" + createHash("sha256").update(body).digest("hex");
      await page.route("**/api/v1/marketplace/icons/" + op.iconDigest, (r) =>
        r.fulfill({ contentType: "image/png", body }),
      );
    }
  }
  let policy = "restrictedSources";
  let policySources = [];
  const changes = [];
  await page.route("**/management/app-installs/operations/*/network-policy", (r) => {
    const body = r.request().postDataJSON();
    changes.push(body);
    if (body.source === "traefik")
      return r.fulfill({ status: 403, json: { message: "Kubernetes denied the rule." } });
    if (body.token)
      policySources = body.action === "create" ? ["192.0.2.25/32"] : [];
    return r.fulfill({ json: {
      token: "reviewed", expires: 1234, applied: !!body.token,
      name: "cd-access-test", source: "192.0.2.25/32", yaml: "kind: NetworkPolicy",
    } });
  });
  let mismatch = false,
    reads = 0;
  const writes = [];
  page.on("request", (r) => {
    if (r.method() !== "GET" && r.url().includes("/api/")) writes.push(r.url());
  });
  const root = "**/api/v1/namespaces/lab/";
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        authenticated: true,
        mode: "local",
        writable: true,
        persistentState: true,
        clusterName: "Home lab",
      },
    }),
  );
  await page.route("**/api/v1/launcher*", (r) =>
    r.fulfill({ json: { items: [], partial: false } }),
  );
  await page.route(root + "management/app-installs", (r) =>
    r.fulfill({ json: { items: ops } }),
  );
  await page.route(root + "management/app-installs/operations/*", (r) => {
    reads++;
    const url = new URL(r.request().url());
    const op = ops.find((o) => url.pathname.endsWith(o.id));
    return r.fulfill({
      json: {
        ...op,
        ...(mismatch ? { uid: "changed" } : {}),
        ...(op.name === "jellyfin"
          ? {
              privateService: "media-web",
              privatePort: 80,
              webBackend: {
                serviceUID: "svc",
                kind: "Deployment",
                name: "media",
                uid: "d",
                version: "17",
                targetPort: 8096,
                ...(url.searchParams.get("checkNetworkPolicy") === "true"
                  ? {
                      networkPolicy: policy,
                      policySources,
                      policyExample: ["restrictedSources", "noMatchingRule"].includes(policy)
                        ? "private-lab"
                        : undefined,
                    }
                  : {}),
              },
            }
          : { nextCheck: "Connect to valkey on TCP port 6379." }),
      },
    });
  });
  await page.route(root + "ingress-options", (r) =>
    r.fulfill({
      json: {
        classes: [{ name: "test", default: true }],
        services: [{ name: "media-web", ports: [{ port: 80 }] }],
        warnings: [],
        certificateEnabled: true,
      },
    }),
  );
  let genericReads = 0;
  await page.route(root + "load-balancer-targets", (r) => {
    genericReads++;
    return r.fulfill({ json: { items: [], warnings: [] } });
  });
  const reviews = [];
  for (const path of ["ingresses", "load-balancers"]) {
    await page.route(root + path, (r) => {
      const body = r.request().postDataJSON();
      reviews.push(body);
      if (body.type === "LoadBalancer")
        return r.fulfill({
          json: {
            token: "review-only",
            expires: Math.floor(Date.now() / 1000) + 300,
            warnings: ["Creates a separate Service."],
            manifest: "kind: Service",
          },
        });
      return r.fulfill({
        status: 409,
        json: { message: "The backend changed. Review again." },
      });
    });
  }
  await page.goto(base + "/#/apps?namespace=lab");
  const button = (name) => page.getByRole("button", { name, exact: true });
  const search = page.getByRole("searchbox", { name: "Search installed apps" });
  await page.getByText("Jellyfin", { exact: true }).waitFor();
  assert.equal(await page.locator(".launch-item").count(), 4);
  assert.equal(reads, 0);
  await button("Set up access for Jellyfin · lab").waitFor();
  await button("Connection details for Valkey · lab").waitFor();
  for (const [name, action] of [
    ["Renovate", "Schedule suspended"],
    ["Memos", "Installation failed"],
  ]) {
    const row = page.locator(".launch-item").filter({ hasText: name });
    assert.match(await row.innerText(), new RegExp(action, "i"));
    assert.match(await row.getAttribute("href"), /view=history.*operation=/);
  }
  if (process.env.DESK_APPS_SHOTS) {
    for (const colorScheme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme });
      await settleLayout(page);
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_APPS_SHOTS,
          "tiles-" + colorScheme + ".png",
        ),
      });
    }
  }
  await search.fill("jellyfin");
  await page.getByRole("heading", { name: "Results 1" }).waitFor();
  await search.press("Enter");
  const dialog = page.getByRole("dialog");
  await button("Port forwarding").waitFor();
  assert.equal(reads, 1);
  const policyWarning = async () => {
    const notice = dialog.getByRole("status").filter({ hasText: "private-lab" });
    assert.equal(await notice.count(), 1);
    assert.match(await notice.innerText(), /TCP 8096/);
  };
  await policyWarning();
  await button("Configure NetworkPolicy").waitFor();
  if (process.env.DESK_APPS_SHOTS) {
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 850 });
      await settleLayout(page);
      await page.screenshot({
        animations: "disabled",
        path: resolve(process.env.DESK_APPS_SHOTS, "access-" + width + ".png"),
      });
    }
    await page.setViewportSize({ width: 1280, height: 850 });
  }
  await button("Port forwarding").click();
  await dialog.getByText(/service\/media-web :80/).waitFor();
  assert.deepEqual(writes, []);
  await button("Ingress").click();
  await dialog.getByText("media-web:80").waitFor();
  await policyWarning();
  await dialog.getByLabel("Hostname", { exact: true }).fill("media.example.test");
  await dialog.getByRole("combobox", { name: "TLS", exact: true }).selectOption("http");
  await button("Review creation").click();
  await dialog.getByText("The backend changed. Review again.").waitFor();
  assert.equal(reviews[0].serviceUID, "svc");
  assert.equal(reviews[0].service, "media-web");
  assert.equal(reviews[0].port, 80);
  await button("Cancel").click();
  await button("NodePort").click();
  await dialog
    .getByText(/Deployment.*media/)
    .first()
    .waitFor();
  assert.equal(await dialog.getByLabel("Exposure").inputValue(), "NodePort");
  assert.ok(await dialog.getByLabel("Service port").isDisabled());
  await policyWarning();
  await button("Review publication").click();
  await dialog.getByText("The backend changed. Review again.").waitFor();
  assert.equal(reviews.at(-1).target.uid, "d");
  assert.equal(reviews.at(-1).target.version, "17");
  assert.equal(reviews.at(-1).applicationId, ops[0].id);
  assert.equal(reviews.at(-1).serviceUID, "svc");
  assert.equal(reviews.at(-1).type, "NodePort");
  assert.equal(reviews.at(-1).ports[0].target, "8096");
  assert.equal(await dialog.getByLabel("Target port").inputValue(), "8096");
  await button("Cancel").click();
  await button("LoadBalancer").click();
  assert.equal(
    await dialog.getByLabel("Exposure").inputValue(),
    "LoadBalancer",
  );
  const listener = dialog.getByLabel("Service port");
  assert.equal(await listener.inputValue(), "80");
  assert.ok(await listener.isEditable());
  assert.ok(await dialog.getByLabel("Target port").isDisabled());
  assert.ok(await dialog.getByLabel("Protocol").isDisabled());
  await listener.fill("18080");
  await button("Review publication").click();
  await dialog.getByLabel("Confirm Service name").waitFor();
  await policyWarning();
  assert.equal(reviews.at(-1).ports[0].port, 18080);
  assert.equal(await dialog.getByText(/Some cluster data is unavailable/).count(), 0);
  await dialog.getByText(/May expose this app outside the cluster/).click();
  await dialog.getByText("Creates a separate Service.").waitFor();
  assert.ok(await button("Apply publication").isDisabled());
  await button("Back").click();
  assert.equal(reviews.at(-1).target.uid, "d");
  assert.equal(reviews.at(-1).target.version, "17");
  assert.equal(reviews.at(-1).applicationId, ops[0].id);
  assert.equal(reviews.at(-1).serviceUID, "svc");
  assert.equal(reviews.at(-1).type, "LoadBalancer");
  assert.equal(reviews.at(-1).ports[0].target, "8096");
  await button("Cancel").click();
  await button("Configure NetworkPolicy").click();
  assert.ok(await button("Review rule").isDisabled());
  await dialog.getByLabel("Allow traffic from").selectOption("traefik");
  await button("Review rule").click();
  await dialog.getByText("Kubernetes denied the rule.").waitFor();
  await dialog.getByLabel("Allow traffic from").selectOption("ip");
  await dialog.getByLabel("IP address").fill("192.0.2.25");
  await button("Review rule").click();
  await button("NetworkPolicy YAML").click();
  await dialog.getByText("Read-only").first().waitFor();
  const preview = dialog.locator(".helm-surface pre");
  await preview.waitFor();
  assert.ok(await preview.evaluate((pre) => {
    const rect = pre.getBoundingClientRect();
    const panel = pre.parentElement.getBoundingClientRect();
    return rect.width > 150 && rect.top >= panel.top && rect.bottom <= panel.bottom + 1;
  }));
  assert.equal(changes.length, 2);
  assert.deepEqual(changes[1], { action: "create", source: "192.0.2.25", serviceUID: "svc", uid: "d", version: "17" });
  await button("Apply rule").click();
  await dialog.getByText(/Rule added/).waitFor();
  assert.equal(changes[2].confirmName, "cd-access-test");
  assert.equal(changes[2].token, "reviewed");
  await button("Configure NetworkPolicy").click();
  await button("Review removal of 192.0.2.25/32").click();
  await button("Back").click();
  assert.equal(changes.length, 4);
  await button("Review removal of 192.0.2.25/32").click();
  await button("Remove rule").click();
  await dialog.getByText(/Rule removed/).waitFor();
  assert.equal(changes.at(-1).action, "delete");
  assert.equal(changes.at(-1).token, "reviewed");
  for (policy of ["noMatchingRule", "unknown", "unrestricted", undefined]) {
    await button("Close").click();
    await button("Set up access for Jellyfin · lab").click();
    await button("LoadBalancer").waitFor();
    const text = await dialog.innerText();
    assert.equal(await button("Configure NetworkPolicy").count(), policy === "noMatchingRule" ? 1 : 0);
    if (policy === "noMatchingRule") assert.match(text, /No ingress rule allows TCP 8096/);
    else if (policy === "unknown") assert.match(text, /Couldn’t verify NetworkPolicies/);
    else assert.doesNotMatch(text, /NetworkPolicy|NetworkPolicies/);
    assert.ok(await button("Port forwarding").isEnabled());
  }
  await button("Use existing URL").click();
  await dialog
    .getByLabel("Existing web address")
    .fill("https://jellyfin.example.test/");
  await button("Review link").click();
  await button("Confirm link").click();
  await page.getByRole("link", { name: /Open Jellyfin/ }).waitFor();
  policy = "restrictedSources";
  await button("Options for Jellyfin · lab").click();
  await button("Manage access").click();
  await button("Configure NetworkPolicy").waitFor();
  await button("Close").click();
  await page.getByRole("link", { name: /Open Jellyfin/ }).waitFor();
  await search.fill("valkey");
  await search.press("Enter");
  await dialog.getByText(/TCP port 6379/).waitFor();
  assert.equal(await button("Ingress").count(), 0);
  assert.equal(await button("Use existing URL").count(), 0);
  await button("Close").click();
  mismatch = true;
  await search.press("Enter");
  await dialog.getByRole("alert").waitFor();
  assert.equal(await dialog.getByText(/6379/).count(), 0);
  await button("Close").click();
  await search.fill("");
  assert.equal(await page.locator(".launch-recent").count(), 0);
  assert.equal(genericReads, 0);
  assert.equal(writes.length, 3 + changes.length);
  assert.ok(reviews.every((review) => !review.token && !review.confirmName));
});

test("palette reuses the mounted certificate list only in the matching namespace", async t => {
  const {page,certificate,reply} = await networkFixture(t);
  await reply("certificates?*", {state:"available", items:[certificate]});
  await page.goto(base+"/#/certificates?namespace=lab");
  await page.getByLabel("Search certificates").waitFor();
  await page.getByText(certificate.name, {exact:true}).first().waitFor();
  const reads = [];
  page.on("request", r => {
    const url = new URL(r.url());
    if (url.pathname === "/api/v1/certificates") reads.push(url.search);
  });
  await page.keyboard.press("Control+k");
  await page.getByLabel("Search section").selectOption("certificates");
  const input = page.getByRole("combobox", {name:"Search resources and pages"});
  await input.fill(certificate.name);
  await page.getByRole("option", {name:new RegExp(certificate.name)}).first().waitFor();
  assert.deepEqual(reads, []);
  await input.press("Escape");
  // A long-lived mounted directory is not proof that the UID is still current.
  await page.clock.setFixedTime(new Date(Date.now()+60_000));
  await page.keyboard.press("Control+k");
  const fresh = page.waitForRequest(r => r.url().endsWith("/certificates?namespace=lab"), {timeout:3000});
  await page.getByLabel("Search section").selectOption("certificates");
  await fresh;
  assert.deepEqual(reads, ["?namespace=lab"]);
  reads.length = 0;
  await input.press("Escape");
  await reply("launcher*", {partial:false,items:[]});
  await page.goto(base+"/#/apps?namespace=other");
  await page.getByRole("heading",{name:"Apps",exact:true}).first().waitFor();
  await page.keyboard.press("Control+k");
  const lookup = page.waitForRequest(r => r.url().endsWith("/certificates?namespace=other"));
  await page.getByLabel("Search section").selectOption("certificates");
  await lookup;
  assert.deepEqual(reads, ["?namespace=other"]);
});

test("palette delays remote search and reads only the selected resource section", async t => {
  const {page} = await fixture(t);
  await searchSources(page);
  await page.route("**/api/v1/launcher*", r => r.fulfill({json:{partial:false,items:[]}}));
  await page.goto(base + "/#/apps");
  const open = () => page.keyboard.press("Control+k");
  await page.getByRole("heading", {name:"Apps", exact:true}).first().waitFor();
  const reads = [];
  page.on("request", r => {
    const path = new URL(r.url()).pathname;
    if (/^\/api\/v1\/(inventory|modules\/workloads|storage\/claims|certificates|managed-namespaces)$/.test(path)) reads.push(path);
  });
  await open();
  const input = page.getByRole("combobox", {name:"Search resources and pages"});
  await page.waitForTimeout(350);
  assert.deepEqual(reads, []);
  const section = page.getByLabel("Search section");
  await section.selectOption("dashboard");
  await input.fill("dash");
  await page.waitForTimeout(300);
  assert.deepEqual(reads, []);
  await section.selectOption("vms");
  await input.fill("pi-vm");
  await page.getByRole("option",{name:/pi-vm/}).first().waitFor();
  assert.deepEqual(reads, ["/api/v1/inventory"]);
  await input.press("Escape");
  await open();
  await input.fill("quick");
  await input.press("Escape");
  await page.waitForTimeout(300);
  assert.equal(reads.length, 1);
});

for (const queued of [false,true]) test("returning online schedules one full inventory read with queued events " + queued, async t => {
  const {page} = await fixture(t);
  await page.goto(base + "/#/dashboard");
  await page.getByRole("heading", {name:"Dashboard", exact:true}).first().waitFor();
  await page.waitForLoadState("networkidle");
  const reads = [];
  page.on("request", r => {
    const u = new URL(r.url());
    if (u.pathname === "/api/v1/inventory") reads.push(u.searchParams.get("section"));
  });
  await page.clock.install();
  await page.evaluate(queued => {
    Object.defineProperty(navigator, "onLine", { configurable:true, value:queued });
    window.dispatchEvent(new Event("offline"));
    Object.defineProperty(navigator, "onLine", { configurable:true, value:true });
    window.dispatchEvent(new Event("online"));
    window.dispatchEvent(new Event("online"));
  }, queued);
  await page.clock.runFor(10);
  await page.waitForTimeout(100);
  assert.deepEqual(reads, [null]);
  await page.clock.runFor(1000);
  assert.equal(reads.length, 1);
});

test("pending certificate polling leaves consumer inventory on demand", async t => {
  const {page, certificate, reply} = await networkFixture(t);
  await page.clock.install();
  await reply("namespaces/lab/certificates/leaf", {...certificate, status:"pending"});
  const views = [];
  await page.route("**/pki/certificates/leaf/trace?*", r => {
    views.push(new URL(r.request().url()).searchParams.get("view"));
    return r.fulfill({json:{items:[], warnings:[]}});
  });
  await page.goto(base + "/#/certificates?namespace=lab&scope=lab&certificate=leaf&view=issuance");
  const details = page.getByRole("navigation", {name:"Certificate details"});
  await details.waitFor();
  await page.waitForLoadState("networkidle");
  const progress = page.waitForResponse(r => r.url().includes("trace?"));
  await page.clock.fastForward(8100);
  await progress;
  assert.deepEqual(views, ["issuance","issuance"]);
  await details.getByRole("link", {name:"Consumers"}).click();
  await page.getByText("No visible consumer references.").waitFor();
  const status = page.waitForResponse(r => r.url().endsWith("/certificates/leaf"));
  await page.clock.fastForward(8100);
  await status;
  await page.waitForLoadState("networkidle");
  assert.deepEqual(views, ["issuance","issuance",null]);
});

const opsObserved = "2026-12-01T12:00:00Z";
const checkViewport = async page => {
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1);
  assert.ok(await fits(), "page fits a 390px viewport");
  // At 200% desktop zoom a 1280 × 900 window has 640 × 450 CSS pixels.
  // Use viewport metrics so media queries follow the effective width.
  const original = page.viewportSize();
  const session = await page.context().newCDPSession(page);
  try {
    await session.send("Emulation.setDeviceMetricsOverride", {
      width:640, height:450, deviceScaleFactor:2, mobile:false,
    });
    await page.waitForFunction(() => innerWidth === 640 && devicePixelRatio === 2);
    assert.ok(await fits(), "page fits at 200% desktop zoom equivalent");
  } finally {
    await session.send("Emulation.clearDeviceMetricsOverride");
    await session.detach();
    // CDP resets the real viewport to desktop. Playwright still caches the
    // phone size, so force a change before restoring the caller's viewport.
    await page.setViewportSize({ ...original, width: original.width + 1 });
    await page.setViewportSize(original);
    await page.waitForFunction(size =>
      innerWidth === size.width && innerHeight === size.height, original);
  }
};

test("capacity-plan previews architecture, selector, taint and quota evidence", async t => {
  const { page, reply } = await storageFixture(t);
  const amounts = {cpu:"1500m",memory:"2Gi",pods:"40"};
  const node = {name:"worker-a", uid:"worker-uid", architecture:"amd64", ready:"Ready",
    allocatable:amounts, requested:{cpu:"0",memory:"0"}, remaining:amounts, contributors:[], placed:0, findings:[]};
  const report = {observedAt:opsObserved, outcome:"snapshot", coverage:"cluster", nodesState:"available",
    podsState:"available", metricsState:"disabled", quotaState:"unchecked", defaultsState:"unchecked",
    volumeState:"unchecked", architectures:[{...node, nodes:1}], nodes:[node], findings:[], current:0, additional:0, placed:0};
  await reply("operations/capacity*", report);
  const bodies = [];
  await page.route("**/api/v1/namespaces/lab/operations/capacity/preview", route => {
    const body = route.request().postDataJSON();
    bodies.push(body);
    const message = body.architecture==="arm64" ? "Architecture mismatch" :
      body.selectors ? "Pool selector mismatch" : !body.tolerations ? "Dedicated pool taint" : "Quota exceeded";
    const finding = { code:"blocked", state:"blocker", message, nextStep:"Check the draft." };
    return route.fulfill({json:{...report, requests:body.requests, outcome:"blocked", additional:1, findings:[finding]}});
  });
  await page.goto(base + "/#/capacity?namespace=lab");
  await opButton(page,"Preview change").click({timeout:5000});
  await page.getByLabel("CPU request").fill("200m");
  await page.getByLabel("Memory request").fill("64Mi");
  const arch = page.locator('select[name="architecture"]');
  async function check(reason) {
    await opButton(page,"Estimate placement").click({timeout:3000});
    await page.getByText(reason,{exact:false}).first().waitFor({timeout:3000});
  }
  await arch.selectOption("arm64");
  await check("Architecture mismatch");
  await arch.selectOption("amd64");
  await page.getByLabel("Required selectors").fill("pool=apps");
  await check("Pool selector mismatch");
  await page.getByLabel("Required selectors").fill("");
  await check("Dedicated pool taint");
  await page.getByLabel("Tolerations").fill("pool=apps:NoSchedule");
  await check("Quota exceeded");
  assert.deepEqual(bodies[3].tolerations,[{key:"pool",value:"apps",operator:"Equal",effect:"NoSchedule"}]);
  assert.equal(bodies[1].selectors.pool,"apps");
  await page.setViewportSize({width:390,height:844});
  await checkViewport(page);
  await opButton(page,"Contributors on worker-a").first().click({timeout:3000});
  await page.getByText("Top contributors").waitFor({timeout:3000});
  await page.keyboard.press("Escape");
  await page.goto(base + "/#/capacity?namespace=lab&kind=Deployment&name=api&uid=one&surge=auto");
  await page.getByPlaceholder("Live strategy").waitFor({timeout:3000});
  await check("Dedicated pool taint");
  assert.equal(bodies.at(-1).rollout,true);
  assert.equal(bodies.at(-1).surge,undefined);
  await opButton(page,"Close preview").click({timeout:3000});
  assert.equal(await opButton(page,"Estimate placement").count(),0);
});

test("application-trace follows a failed pod, preserves the exact route and observes recovery", async t => {
  const {page,reply}=await storageFixture(t);
  const url=base + "/#/application-trace?namespace=lab&kind=Service&name=site&uid=svc";
  let ready=false;
  await page.route("**/api/v1/namespaces/lab/operations/application-trace?*", route=>{
    const s={id:"Service/svc",kind:"Service",name:"site",namespace:"lab",uid:"svc",resourceVersion:"1",apiVersion:"v1",health:"observed",reason:"Service port 80"};
    const p={...s,id:"Pod/p",kind:"Pod",name:"queued",uid:"p",health:ready?"ready":"failed",reason:ready?"Backend ready":"Probe failed"};
    return route.fulfill({json:{root:s.id,observedAt:opsObserved,state:"complete",nodes:[s,p],
      edges:[{from:s.id,to:p.id,evidence:"Verified target UID"}],warnings:[],
      paths:[{label:"http",health:p.health,reason:p.reason,firstFailure:ready?undefined:p.id}]}});
  });
  await reply("operations/pods/queued*", {pod:{name:"queued",uid:"p",namespace:"lab",phase:"Pending",scheduling:"Unschedulable"},
    conditions:[],requests:[],findings:[],nodesState:"available",capacityState:"available",podCoverage:"cluster",candidates:[],events:[],eventsState:"available"});
  await page.goto(url);
  await page.getByText(/First failure/).waitFor({timeout:5000});
  await page.setViewportSize({width:390,height:844});
  await checkViewport(page);
  const entries = page.locator("[data-trace-row]");
  await entries.first().focus();
  await page.keyboard.press("ArrowDown");
  assert.ok(await entries.last().evaluate(row => document.activeElement === row));
  await page.keyboard.press("Home");
  await page.keyboard.press("ArrowLeft");
  assert.equal(await entries.count(),1);
  await page.keyboard.press("ArrowRight");
  assert.equal(await entries.count(),2);
  await opButton(page,"Ordered list").click({timeout:3000});
  assert.equal(await entries.count(),2);
  await opButton(page,"Pod diagnostics").click({timeout:3000});
  await page.getByText("Current node checks").first().waitFor({timeout:4000});
  assert.match(page.url(),/pod=queued&uid=p/);
  await page.goBack();
  assert.equal(page.url(),url);
  await page.getByText(/First failure/).waitFor({timeout:4000});
  ready=true;
  await opButton(page,"Refresh trace").click({timeout:3000});
  await page.getByText("Backend ready",{exact:true}).first().waitFor({timeout:4000});
  assert.equal(await page.getByText(/First failure/).count(),0);
});

test("incident-inbox separates advice and incomplete sources without an alert provider",async t=>{
  const {page,reply}=await storageFixture(t,"viewer",false);
  const item={fingerprint:"failure",source:"Pods",rule:"pod-pending",severity:"warning",state:"active",
    lastObservedAt:opsObserved,affected:{kind:"Pod",name:"queued",namespace:"lab",uid:"p"},reason:"Pod waiting for scheduling",
    nextAction:"Open pod",recoveryLink:"#/diagnostics?scope=lab&pod=queued&uid=p"};
  await reply("operations/incidents*", {observedAt:opsObserved, providerCoverage:"snapshot", items:[item,
    {...item,fingerprint:"tip",state:"recommendation",reason:"Check the next backup"}],
    sources:[{source:"Pods",state:"available"},{source:"Certificates",state:"denied"}]});
  await reply("operations/alerts/delivery",{state:"restricted",items:[],canSilence:false,truncated:false});
  await page.goto(base+"/#/alerts?namespace=lab");
  await page.getByText("Pod waiting for scheduling").first().waitFor({timeout:5000});
  assert.equal(await page.getByText("Check the next backup").count(),0);
  assert.match(await page.getByRole("link",{name:"Trace application"}).first().getAttribute("href"),/name=queued&uid=p/);
  await page.getByText(/Incomplete sources/).click({timeout:3000});
  await page.getByText(/Certificates.*denied/).first().waitFor({timeout:3000});
  await page.getByRole("tab",{name:/^Active/}).focus();
  await page.keyboard.press("End");
  await page.getByRole("tab",{name:/Recommendations/,selected:true}).waitFor({timeout:3000});
  await page.getByText("Check the next backup").first().waitFor({timeout:3000});
  assert.equal(await opButton(page,"Silence").count(),0);
  await page.setViewportSize({width:390,height:844});
  await checkViewport(page);
});

test("incident-inbox exports scoped rules and reviews a single provider silence",async t=>{
  const {page,reply}=await storageFixture(t);
  await reply("operations/incidents*", {observedAt:opsObserved,providerCoverage:"snapshot",items:[],sources:[]});
  const item={fingerprint:"f123",namespace:"lab",pod:"worker",uid:"p",rule:"DeskPodRestarts",severity:"warning",startsAt:opsObserved,canSilence:true,receiver:"fixture"};
  await reply("operations/alerts/delivery",{state:"available",items:[item],canSilence:true,truncated:false});
  await reply("operations/alerts/rules/preview",{metricState:"available",manifest:"kind: PrometheusRule"});
  const review={reviewId:"ticket",state:"review",rule:item.rule,endsAt:new Date(Date.now()+300_000).toISOString(),expiresAt:new Date(Date.now()+120_000).toISOString()};
  await reply("operations/alerts/silences/review",review);
  await reply("operations/alerts/silences/apply",{...review,state:"accepted",silenceId:"silence"});
  await page.goto(base+"/#/alerts?namespace=lab");
  await page.getByText("Export a pod restart rule").click({timeout:5000});
  await opButton(page,"Preview rule").click({timeout:3000});
  await page.getByRole("link",{name:"Download rule"}).waitFor({timeout:3000});
  await page.setViewportSize({width:390,height:844});
  await checkViewport(page);
  await opButton(page,"Silence").click({timeout:3000});
  await opButton(page,"Review silence").click({timeout:3000});
  await page.getByLabel("Type DeskPodRestarts to confirm").fill(item.rule,{timeout:3000});
  await opButton(page,"Confirm silence").click({timeout:3000});
  await page.getByText(/Alertmanager accepted/).waitFor({timeout:3000});
  await reply("operations/alerts/delivery",{state:"unavailable",items:[],canSilence:false,truncated:false});
  await opButton(page,"Refresh alerts").click({timeout:3000});
  await page.getByText(/Provider status is unknown/).waitFor({timeout:3000});
  assert.equal(await opButton(page,"Silence").count(),0);
});

test("image-deployment advanced YAML, image-registry drift and private-templates rebinding", async t => {
  const {page, reply}=await storageFixture(t);
  page.setDefaultTimeout(4000);
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  const pin=(v)=>"sha256:"+v.repeat(64);
  const image="registry.example/team/notes";
  await reply("namespaces/lab/image-registries*", {items:[{id:"lab",host:"registry.example",repository:"team/notes",credentials:"anonymous"}]});
  await reply("namespaces/lab/image-registries/lab/tags*", {tags:["stable","1.7"]});
  await reply("private-templates*", {persistent:false,items:[]});
  await reply("storage/classes", {state:"available",items:[{name:"fast",isDefault:true}]});
  await reply("storage/claims*", {state:"available",items:[{namespace:"lab",name:"notes-data",storageClass:"fast",phase:"Bound",accessModes:["ReadWriteMany"]}]});
  await reply("namespaces/lab/operations/capacity/preview",{outcome:"estimated",placed:2,additional:2,findings:[]});
  let tag="a", writes=0;
  await page.route("**/api/v1/namespaces/lab/images/resolve", r=>r.fulfill({json:{digest:pin(tag),image:image+"@"+pin(tag),platforms:["arm64","amd64"],state:"partial",consumers:[],cachedOn:[],warnings:["Partial cache inventory"],observedAt:new Date().toISOString()}}));
  await page.route("**/api/v1/namespaces/lab/image-deployments/*", r=>{
    const body=r.request().postDataJSON();
    if(!body)return r.fulfill({status:404,json:{message:"No current receipt."}});
    if(r.request().url().endsWith("/apply"))writes++;
    return r.fulfill({json:{state:writes?"verified":"reviewed",requestId:body.requestId,reviewId:"reviewed",name:body.draft.name,namespace:"lab",message:writes?"Private endpoints ready":"Ready for review",effects:["Create a Deployment"],warnings:[]}});
  });
  await page.goto(base+"/#/deploy?namespace=lab");
  const ui=page.locator(".image-studio");
  const click=name=>ui.getByRole("button",{name,exact:true}).first().click();
  await click("Images");
  await click("stable");
  await click("Use in deployment");
  assert.equal(await ui.getByLabel("Container image",{exact:true}).inputValue(),image+":stable");
  await click("Inspect image");
  await ui.getByText("Partial cache inventory").first().waitFor();
  async function layouts(state) {
    for (const width of [390, 1440, 2560, 5120, 320]) {
      await page.setViewportSize({width,height:width>2000?1500:900});
      await page.evaluate(async()=>{await document.fonts.ready;window.scrollTo(0,0);await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))});
      if(process.env.DESK_IMAGE_SHOTS)await page.screenshot({animations:"disabled",path:process.env.DESK_IMAGE_SHOTS+"/next-"+state+width+".png"});
      await checkViewport(page);
    }
    await page.setViewportSize({width:1280,height:900});
  }
  await layouts("guided");
  await page.emulateMedia({colorScheme:"dark"});
  await click("Advanced YAML");
  await layouts("advanced");
  await page.emulateMedia({colorScheme:"light"});
  const editor=ui.getByRole("textbox",{name:"Deployment YAML"});
  const yaml=await editor.inputValue();
  await editor.fill(yaml.replace("replicas: 1","replicas: 2"));
  await click("Guided");
  assert.equal(await ui.getByLabel("Replicas",{exact:true}).inputValue(),"2");
  await click("Review deployment");
  await ui.getByRole("button",{name:"Deploy to lab"}).waitFor();
  tag="b";
  await click("Deploy to lab");
  await ui.getByText(/image changed/i).first().waitFor();
  assert.equal(writes,0);
  await click("Review new digest");
  // A change during final server validation rejects the request before a receipt exists.
  await page.route("**/image-deployments/apply", r=>r.fulfill({status:409,json:{message:"The reviewed version changed."}}), {times:1});
  await click("Deploy to lab");
  await click("Refresh receipt");
  await ui.getByText(/No current receipt/).waitFor();
  assert.equal(await ui.getByLabel("Replicas",{exact:true}).inputValue(),"2");
  assert.equal(writes,0);
  await click("Review deployment");
  await click("Deploy to lab");
  await ui.getByText("Private endpoints ready").first().waitFor();
  assert.equal(writes,1);
  assert.deepEqual(errors,[]);
});

async function templateBrowser(t) {
  const { page, reply } = await storageFixture(t);
  await reply("session", {
    mode: "managed", role: "administrator", authenticated: true,
    writable: true, writeNamespaces: ["lab", "studio"],
  });
  await reply("namespaces/*/image-registries*", { items: [] });
  await reply("storage/classes", { state: "available", items: [{ name: "fast", isDefault: true }] });
  await reply("storage/claims*", {
    state: "available",
    items: ["lab", "studio"].map(namespace => ({
      name: namespace + "-data", namespace, phase: "Bound", storageClass: "fast",
      accessModes: ["ReadWriteMany"],
    })),
  });
  await reply("namespaces/*/operations/capacity/preview", {
    outcome: "estimated", additional: 1, placed: 1, findings: [],
  });
  const deployments = [];
  await page.route("**/api/v1/namespaces/*/image-deployments/*", route => {
    const body = route.request().postDataJSON();
    deployments.push({ path: new URL(route.request().url()).pathname, body });
    return route.fulfill({ json: {
      state: "reviewed", requestId: body.requestId, reviewId: "new-review",
      name: body.draft.name, namespace: body.draft.namespace, message: "Review private creation",
    } });
  });
  const ui = page.locator(".image-studio");
  const button = name => ui.getByRole("button", { name, exact: true });
  const field = name => ui.getByLabel(name, { exact: true });
  const image = "registry.example/team/notes@sha256:" + "a".repeat(64);
  return { page, reply, ui, button, field, image, deployments };
}

test("private-templates save only portable settings and rebind a prior revision before deployment", async t => {
  const { page, ui, button, field, image, deployments } = await templateBrowser(t);
  const versions = [], writes = [], reads = [];
  let archived = false, revoked = false;
  await page.route("**/api/v1/private-templates**", route => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const send = json => route.fulfill({ json });
    if (request.method() === "GET") {
      if (!path.includes("/versions/"))
        return send({ persistent: true, items: archived ? [] : versions.slice(-1) });
      const revision = Number(path.split("/").at(-1));
      reads.push(revision);
      if (revoked) return route.fulfill({ status: 404, json: { message: "Template version unavailable." } });
      return send(versions[revision - 1]);
    }
    const body = request.postDataJSON();
    const apply = path.endsWith("/apply");
    writes.push({ apply, body });
    const item = {
      ...versions.at(-1), id: body.id, owner: "alice", owned: true,
      revision: versions.length + 1, schemaVersion: 1,
      defaults: body.defaults ?? versions.at(-1)?.defaults,
      description: body.description ?? versions.at(-1)?.description,
    };
    if (apply) {
      if (body.action === "archive") archived = true;
      else versions.push(item);
    }
    return send({ item, reviewId: "review-" + item.revision, message: "Template " + body.action + (apply ? " complete" : " reviewed") });
  });
  await page.goto(base + "/#/deploy?namespace=lab");
  await field("Container image").fill(image);
  await ui.locator("summary").filter({ hasText: "Configuration" }).click();
  await field("Image pull Secret").fill("planted-pull");
  await button("Add environment reference").click();
  await field("Variable name").fill("DB_PASSWORD");
  await ui.getByRole("combobox", { name: "Reference" }).selectOption("Secret");
  await field("Secret name").fill("planted-source");
  await field("Key").fill("planted-key");
  await ui.locator("summary").filter({ hasText: "Storage" }).click();
  await button("Mount existing claim").click();
  await field("Existing claim").fill("lab-data");
  await ui.locator("summary").filter({ hasText: "Networking and health" }).click();
  await field("Create a private ClusterIP Service").check();
  await field("Planned HTTPS hostname").fill("planted.example.org");
  await button("Save as private template").click();
  await field("Template name").fill("notes");
  await field("Description").fill("Original release");
  await button("Review new template").click();
  assert.equal(versions.length, 0);
  await button("Confirm create").click();
  await ui.getByText("Template create complete").waitFor();
  assert.doesNotMatch(JSON.stringify(writes), /planted|lab-data|"lab"/);
  assert.deepEqual(versions[0].defaults.variables, [{ name: "DB_PASSWORD", kind: "Secret" }]);
  assert.equal(versions[0].defaults.requiresPullSecret, true);
  assert.equal(versions[0].defaults.askHostname, true);
  assert.equal(versions[0].defaults.servicePort, 80);
  await button("Back to draft").click();
  await ui.locator("summary").filter({ hasText: "Resources and placement" }).click();
  await field("Replicas").fill("2");
  await button("Save as private template").click();
  const row = ui.getByRole("button", { name: /notes · alice/ });
  await row.click();
  await button("Review new revision").click();
  await button("Confirm revise").click();
  await ui.getByText("Template revise complete").waitFor();
  assert.deepEqual(versions.map(v => v.defaults.replicas), [1, 2]);
  await button("Back to draft").click();
  await ui.getByRole("combobox", { name: "Namespace" }).selectOption("studio");
  await page.setViewportSize({ width: 390, height: 844 });
  await button("Private templates").press("Enter");
  await row.press("Enter");
  await ui.getByRole("combobox", { name: "Revision" }).press("1");
  await ui.getByText(/Changed since revision 1 .*replicas/).waitFor();
  await checkViewport(page);
  revoked = true;
  await button("Use template").press("Enter");
  await ui.getByText("Template version unavailable.").waitFor();
  assert.equal(deployments.length, 0);
  revoked = false;
  await button("Use template").press("Enter");
  await ui.getByText(/Fresh draft/).waitFor();
  assert.equal(await ui.getByRole("combobox", { name: "Namespace" }).inputValue(), "studio");
  assert.equal(await field("Replicas").inputValue(), "1");
  for (const name of ["Existing claim", "Secret name", "Key", "Planned HTTPS hostname"])
    assert.equal(await field(name).inputValue(), "");
  const pull = ui.getByLabel(/Image pull Secret/);
  assert.equal(await pull.inputValue(), "");
  await button("Review deployment").press("Enter");
  await ui.getByText(/Choose a new image pull Secret/).waitFor();
  assert.equal(deployments.length, 0);
  assert.equal(await field("Variable name").inputValue(), "DB_PASSWORD");
  await pull.fill("studio-pull");
  await field("Existing claim").fill("studio-data");
  await field("Secret name").fill("studio-source");
  await field("Key").fill("password");
  const beforeReview = reads.length;
  await button("Review deployment").click();
  await button("Deploy to studio").waitFor();
  assert.deepEqual(reads.slice(beforeReview), [1]);
  assert.equal(deployments.length, 1);
  const { path, body } = deployments[0];
  assert.equal(path, "/api/v1/namespaces/studio/image-deployments/review");
  assert.equal(body.action, "create");
  assert.equal(body.draft.namespace, "studio");
  assert.equal(body.draft.pullSecret, "studio-pull");
  assert.equal(body.draft.environment[0].source, "studio-source");
  assert.equal(body.draft.mounts[0].claim, "studio-data");
  assert.equal(body.draft.servicePort, 80);
  assert.doesNotMatch(JSON.stringify(body), /planted|lab-data|reviewId|confirm/);
  revoked = true;
  await button("Deploy to studio").click();
  await ui.getByText("Template version unavailable.").waitFor();
  assert.equal(deployments.length, 1);
  revoked = false;
  await button("Back").click();
  await button("Private templates").click();
  await row.click();
  await button("Review archive").click();
  await button("Confirm archive").press("Enter");
  await ui.getByText("Template archive complete").waitFor();
  await row.waitFor({ state: "detached" });
  assert.equal(deployments.length, 1);
  assert.deepEqual(writes.map(({ apply, body }) => [body.action, body.expectedRevision, apply]), [
    ["create", 0, false], ["create", 0, true], ["revise", 1, false],
    ["revise", 1, true], ["archive", 2, false], ["archive", 2, true],
  ]);
  for (let n = 0; n < writes.length; n += 2) {
    const review = writes[n].body;
    assert.deepEqual(writes[n + 1].body, {
      ...review, confirm: "notes", reviewId: "review-" + (review.expectedRevision + 1),
    });
  }
});

test("private-templates file mode rejects unsafe imports while preserving the draft and portable export", async t => {
  const { page, reply, ui, button, field, image, deployments } = await templateBrowser(t);
  await reply("private-templates*", { persistent: false, items: [] });
  const changes = [];
  page.on("request", request => {
    if (request.method() !== "GET" && request.url().includes("/private-templates")) changes.push(request.url());
  });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.setViewportSize({ width: 320, height: 720 });
  await page.goto(base + "/#/deploy?namespace=lab");
  await field("Container image").fill(image);
  await field("Workload name").fill("planted-name");
  await ui.locator("summary").filter({ hasText: "Configuration" }).click();
  await field("Image pull Secret").fill("planted-secret");
  await button("Save as private template").press("Enter");
  await ui.getByText(/File mode/).waitFor();
  await checkViewport(page);
  assert.equal(await button("Review new template").count(), 0);
  const downloading = page.waitForEvent("download");
  await button("Export template").press("Enter");
  const download = await downloading;
  const text = await readFile(await download.path(), "utf8");
  assert.doesNotMatch(text, /planted|"lab"/);
  const file = JSON.parse(text);
  assert.equal(file.schemaVersion, 1);
  assert.equal(file.defaults.requiresPullSecret, true);
  const upload = value => field("Import template file").setInputFiles({
    name: "template.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(value)),
  });
  await upload({ ...file, schemaVersion: 2 });
  await ui.getByText(/Choose a version 1 template/).waitFor();
  await button("Back to draft").press("Enter");
  assert.equal(await field("Workload name").inputValue(), "planted-name");
  assert.equal(await field("Image pull Secret").inputValue(), "planted-secret");
  await button("Private templates").press("Enter");
  await upload({ ...file, defaults: { ...file.defaults, pullSecret: "planted-hidden" } });
  await ui.getByText(/Choose a version 1 template/).waitFor();
  assert.doesNotMatch(await ui.innerText(), /planted-hidden/);
  await upload(file);
  await ui.getByText(/Fresh draft/).waitFor();
  assert.equal(await field("Container image").inputValue(), image);
  assert.equal(await ui.getByLabel(/Image pull Secret/).inputValue(), "");
  assert.equal(await field("Workload name").inputValue(), "notes");
  assert.deepEqual(changes, []);
  assert.deepEqual(deployments, []);
});

import { deploymentWorkspaceTests } from "./deployment-workspace.mjs";
deploymentWorkspaceTests({ fixture, base: () => base });

import { namespaceProfileTests } from "./namespace-profiles.browser.mjs";
namespaceProfileTests({ test, assert, fixture, access, base: () => base, checkViewport });

test("custom-resources handles partial discovery, 500 instances and identity changes", async t => {
  const { page } = await fixture(t);
  await access(page, "viewer");
  const descriptor = {
    typeId: "type-a", group: "garden.example.test", kind: "Widget", resource: "widgets",
    versions: ["v1", "v1beta1"], preferredVersion: "v1", scope: "Namespaced",
    confirmed: true, conditions: true, viewer: "custom-widget",
  };
  let expired = false, replaced = false;
  const reads = [];
  await page.route("**/operations/custom-resource-types?*", route => {
    reads.push("discovery");
    return route.fulfill({ json: { items: [descriptor], warnings: ["One API is unavailable."] } });
  });
  await page.route("**/namespaces/lab/custom-resources/**", route => {
    const { pathname, searchParams } = new URL(route.request().url());
    const version = searchParams.get("version");
    const item = index => ({
      name: "relay-" + String(index).padStart(3, "0"), uid: "uid-" + index, version,
      createdAt: "2026-01-01T00:00:00Z",
      conditions: [{ type: "Ready", status: "False", transitionTime: "2026-01-02T00:00:00Z" }],
    });
    if (pathname.endsWith("/relay-499")) {
      reads.push("detail");
      assert.equal(searchParams.get("uid"), "uid-499");
      return replaced ? route.fulfill({ status: 409, json: { message: "Resource replaced." } })
        : route.fulfill({ json: { item: item(499) } });
    }
    const start = Number(searchParams.get("cursor"));
    reads.push(version + "/" + start);
    if (expired && start) return route.fulfill({ status: 410, json: { message: "Continuation expired." } });
    return route.fulfill({ json: {
      items: Array.from({ length: 100 }, (_, i) => item(start + i)),
      total: 500, nextCursor: start < 400 ? String(start + 100) : undefined,
    } });
  });
  const row = name => page.getByRole("button", { name, exact: true });
  const search = page.getByLabel("Search instances", { exact: true });
  await page.goto(base + "/#/custom-resources?namespace=lab");
  await row("relay-000").waitFor();
  await page.getByText("One API is unavailable.").waitFor();
  assert.deepEqual(reads, ["discovery", "v1/0"]);
  assert.match(await page.getByRole("link", { name: "Open custom-widget" }).getAttribute("href"), /module\/custom-widget/);
  await search.fill("relay-499");
  const target = row("relay-499");
  await target.waitFor();
  assert.equal(reads.length, 6);
  await target.press("Enter");
  const inspector = page.getByRole("region", { name: "Instance details" });
  await inspector.getByText("Not ready", { exact: true }).waitFor();
  assert.equal(await inspector.getByText("Ready · False").count(), 0, "Readiness appears once");
  await inspector.getByText(/Last transition/).waitFor();
  if (process.env.DESK_SCREENSHOTS) await page.screenshot({path: process.env.DESK_SCREENSHOTS + "/resources.png"});
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => document.activeElement?.textContent === "relay-499");
  await page.setViewportSize({ width: 390, height: 844 });
  await target.click();
  await inspector.getByText("Not ready", { exact: true }).waitFor();
  await checkViewport(page);
  await row("Back to instances").click();
  replaced = true;
  await target.click();
  await page.getByText("Selection cleared").waitFor();
  await target.waitFor();
  await page.getByLabel("Version", { exact: true }).selectOption("v1beta1");
  await row("relay-000").waitFor();
  expired = true;
  await search.fill("relay-499");
  await page.getByText("Showing previously loaded instances.").waitFor();
  expired = false;
  await row("Return to first page").click();
  await row("relay-000").waitFor();
  descriptor.versions = ["v1"];
  const beforeRefresh = reads.length;
  await row("Refresh discovery").click();
  await page.getByText(/previous definition or version is no longer available/).waitFor();
  await row("relay-000").waitFor();
  assert.deepEqual(reads.slice(beforeRefresh), ["discovery", "v1/0"]);
  await page.goto(base + "/#/dashboard");
  await page.locator(".custom-resources").waitFor({ state: "detached" });
  const count = reads.length;
  await page.waitForTimeout(250);
  assert.equal(reads.length, count);
});

import { intelligenceTests } from "./application-intelligence.browser.mjs";
intelligenceTests({ fixture, base: () => base });

import { evacuationTests } from "./evacuation.browser.mjs";
evacuationTests({ storageFixture, base: () => base });
import { adviceTests } from "./resource-advice.browser.mjs";
adviceTests({ fixture, base: () => base });
import { protectionTests } from "./workload-protection.browser.mjs";
protectionTests({ fixture, base: () => base });

import { lifecycleTests } from "./application-lifecycle.browser.mjs";
lifecycleTests({ fixture, base: () => base });

import { registerFleetBrowserTests } from "./fleet.browser.mjs";
import { registerPromotionBrowserTests } from "./promotion.browser.mjs";
registerFleetBrowserTests({ fixture, base: () => base });
registerPromotionBrowserTests({ fixture, base: () => base });

import { storageRecoveryTests } from "./qa-storage.mjs";
import { identityTests } from "./qa-identity.browser.mjs";

storageRecoveryTests(deskBrowser, () => base);
identityTests({ storageFixture, dnsFixture, base: () => base });
import { configRegressionTests } from "./qa-config.browser.mjs";
configRegressionTests({ fixture, access, base: () => base });
import { inputTests } from "./qa-inputs.mjs";
inputTests({ fixture, base: () => base });
import { inboxTests } from "./qa-inbox.mjs";
inboxTests(() => browser, () => base);
import { monitoringTests } from "./qa-monitoring.mjs";
monitoringTests(() => browser, () => base);
import { capacityTests } from "./qa-capacity.mjs";
capacityTests(() => browser, () => base);
import { activityTests } from "./qa-activity.mjs";
activityTests(() => browser, () => base);
import { navigationRecoveryTests } from "./qa-storage-navigation.mjs";
import { appearanceRecoveryTests } from "./qa-storage-appearance.mjs";
navigationRecoveryTests(deskBrowser, () => base);
appearanceRecoveryTests(deskBrowser, () => base);
import { driftRecoveryTests } from "./qa-storage-drift.mjs";
driftRecoveryTests(deskBrowser, () => base);

import { registerStackRegressions } from "./stack-regressions.browser.mjs";
registerStackRegressions({ fixture, base: () => base, browser: () => browser });

import { registerRoutingRegressions } from "./routing-regressions.browser.mjs";
registerRoutingRegressions({base:()=>base,browser:()=>browser});

import { registerFleetRegressions } from "./fleet-regressions.browser.mjs";
registerFleetRegressions({fixture,base:()=>base,browser:()=>browser});

import { registerUpdateRegressions } from "./update-regressions.browser.mjs";
registerUpdateRegressions({ base: () => base, browser: () => browser });

import { registerRegistryRegressions } from "./registry-regressions.browser.mjs";
registerRegistryRegressions({ base: () => base, browser: () => browser });

import { registerViewerRegressions } from "./viewer-regressions.browser.mjs";
registerViewerRegressions({ base: () => base, browser: () => browser });

import { registerVMAndDiskRegressions } from "./vm-disk-regressions.browser.mjs";
registerVMAndDiskRegressions({ fixture, base: () => base });

import { registerIssuerRegressions } from "./issuer-regressions.browser.mjs";
registerIssuerRegressions({ networkFixture, base: () => base });
