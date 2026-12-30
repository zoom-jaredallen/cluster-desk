import assert from "node:assert/strict";
import { base, newPage } from "./runtime.mjs";

export async function fixture(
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
  const page = await newPage(t,
    touch
      ? {
          hasTouch: true,
          viewport: { width: 320, height: 720 },
          reducedMotion: "reduce",
        }
      : { deviceScaleFactor },
  );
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
  await page.route(base + "/api/v1/**", async (route) => {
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
