import { base, newContext } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

function registerRoutingRegressions({ base, newContext }) {
  const width = 1440,
    theme = "light";
  const button = (p, name) => p.getByRole("button", { name, exact: true });
  async function open(t, mode = "publish") {
    const ctx = await newContext(t, {
      viewport: { width, height: 900 },
      colorScheme: theme,
      reducedMotion: "reduce",
      serviceWorkers: "block",
    });
    const p = await ctx.newPage(),
      d = p.getByRole("dialog");
    p.setDefaultTimeout(10000);
    const target = {
      kind: "VirtualMachinePool",
      name: "workers",
      uid: "pool",
      version: "4",
      instance: "",
      reason: "",
      summary: "2 desired",
    };
    const row = {
      namespace: "lab",
      name: "web",
      uid: "one",
      version: "1",
      type: "LoadBalancer",
      clusterIP: "10.1.1.1",
      addresses: ["192.0.2.7"],
      ports: [{ name: "http", protocol: "TCP", port: 80, target: "8080" }],
      kind: target.kind,
      target: target.name,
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
      selector: { app: "web" },
      labels: {},
      note: "",
      manifest: "",
      events: [],
      warnings: [],
      backends: [],
    };
    const s = { p, d, target, posts: [], reads: 0 },
      errors = [];
    t.after(async () => {
      assert.deepEqual(errors, []);
    });
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("console", (m) => {
      if (m.type() === "error" && !/Failed to load resource.*409/.test(m.text())) errors.push(m.text());
    });
    p.on("response", (r) => {
      if (r.status() >= 400 && r.status() !== 409) errors.push([r.status(), new URL(r.url()).pathname]);
    });
    await ctx.route("**/*", async (r) => {
      const req = r.request(),
        url = new URL(req.url()),
        path = url.pathname;
      if (url.origin !== base()) {
        errors.push("nonlocal");
        return r.abort();
      }
      const send = (json, status = 200) => r.fulfill({ json, status });
      if (path.endsWith("/session"))
        return send({
          mode: "cluster",
          authenticated: true,
          writable: true,
          username: "operator",
          role: "administrator",
          writeNamespaces: ["lab"],
          allNamespaceAdmin: true,
        });
      if (path.endsWith("/capabilities")) return send({ modules: ["workloads"], features: ["workloads"] });
      if (path.endsWith("/events")) return r.fulfill({ status: 204 });
      if (path.endsWith("/managed-namespaces")) return send({ items: [{ name: "lab" }] });
      if (path.endsWith("/load-balancer-targets")) {
        s.reads++;
        return send({ items: [s.target], warnings: [] });
      }
      if (path === "/api/v1/load-balancers")
        return send({
          items:
            mode !== "list"
              ? []
              : [row, { ...row, uid: "two", name: "other", kind: "", target: "", managed: false }],
          cursor: "",
          warnings: [],
        });
      if (path === "/api/v1/ingresses") return send({ items: [] });
      if (path.endsWith("/ingress-options"))
        return send({
          classes: [{ name: "traefik", default: true, controller: "traefik.io/ingress-controller" }],
          services: [{ name: "web", ports: [{ name: "http", port: 80 }] }],
          warnings: [],
          certificateEnabled: true,
        });
      if (path.endsWith("/lab/load-balancers/web"))
        return send({ ...row, type: "ClusterIP", addresses: [], ports: s.posts.at(-1).ports });
      if (path.endsWith("/lab/load-balancers") || path.endsWith("/lab/ingresses")) {
        const body = req.postDataJSON();
        s.posts.push(body);
        if (s.hold) await s.hold;
        const data = { token: "a".repeat(64), expires: Math.floor(Date.now() / 1000) + 300, warnings: [] };
        if (path.endsWith("/ingresses")) {
          const { name, className, host, service, path, pathType, port } = body;
          return send({
            ...data,
            warnings: [
              "The selected Ingress controller can expose this Service to clients outside the cluster.",
              "After applying, verify DNS, controller reconciliation and client reachability.",
            ],
            ingress: {
              namespace: "lab",
              name,
              className,
              addresses: [],
              tls: [],
              rules: [{ host, service, path, pathType, port }],
            },
            applied: !!body.token,
          });
        }
        if (body.target.version !== s.target.version)
          return send({ message: "The target changed. Select it again." }, 409);
        if (body.token && body.name !== body.confirmName)
          return send({ message: "Review again and confirm the exact Service name." }, 409);
        return send({
          ...data,
          warnings: [
            "workers · 2 desired",
            "Verify the backend listener, source addresses, target ports and firewall rules.",
          ],
          previous: "",
          manifest:
            "apiVersion: v1\nkind: Service\nmetadata:\n  name: " +
            body.name +
            "\n  namespace: lab\nspec:\n  type: " +
            body.type,
        });
      }
      if (req.method() === "GET" && path.startsWith("/api/"))
        return send({ items: [], nodes: [], vms: [], disks: [], warnings: [] });
      if (req.method() === "GET") return r.continue();
      errors.push(path);
      return r.abort();
    });
    const route = mode === "ingress" ? "ingresses" : "load-balancers";
    await p.goto(base() + "/#/" + route + "?namespace=lab");
    if (mode === "publish") await publish(p);
    if (mode === "ingress") {
      await button(p, "Create ingress").click();
      await d.getByLabel("Ingress name", { exact: true }).fill("front");
      await d.getByLabel("Hostname").fill("web.example.test");
      await d.getByLabel("Path", { exact: true }).fill("/docs");
      await d.getByRole("combobox", { name: /^Service\s+Choose a Service|^Service$/ }).selectOption("web");
    }
    await p.waitForFunction(
      (dark) => document.documentElement.classList.contains("vm-dark") === dark,
      theme === "dark",
    );
    return s;
  }

  async function publish(p) {
    await button(p, "Publish service").click();
    await p.getByLabel("Service name", { exact: true }).fill("web");
    await p.getByLabel("Backend target").selectOption("VirtualMachinePool/workers");
  }

  test("CD-BUG-0101 a Service review cannot relabel a pending publication", async (t) => {
    const s = await open(t),
      { p, d, posts } = s,
      gate = Promise.withResolvers();
    s.hold = gate.promise;
    try {
      await Promise.all([p.waitForRequest("**/lab/load-balancers"), button(d, "Review publication").click()]);
      const name = d.getByLabel("Service name", { exact: true });
      assert.ok(await name.isDisabled());
      assert.ok(await d.getByLabel("Backend target").isDisabled());
    } finally {
      gate.resolve();
    }
    await d.getByLabel("Confirm Service name").waitFor();
    assert.equal(posts.length, 1);
  });

  test("CD-BUG-0102 reselecting a changed Service target reads its current version", async (t) => {
    const s = await open(t),
      { p, d, posts } = s;
    s.target = { ...s.target, version: "5" };
    const review = button(d, "Review publication"),
      target = d.getByLabel("Backend target");
    await review.click();
    await d.getByText("The target changed. Select it again.").waitFor();
    await target.selectOption("");
    assert.ok(await review.isDisabled());
    await target.selectOption("VirtualMachinePool/workers");
    await Promise.all([p.waitForResponse("**/lab/load-balancers"), review.click()]);

    assert.equal(posts[1].target.version, "5");
  });

  test("CD-BUG-0103 Ingress review distinguishes Exact from Prefix on the same path", async (t) => {
    const { p, d, posts } = await open(t, "ingress");
    const views = [];
    for (const mode of ["Prefix", "Exact"]) {
      await d.getByLabel("Path type").selectOption(mode);
      await button(d, "Review creation").click();
      const field = d.getByLabel("Confirm Ingress name");
      await field.waitFor();
      assert.ok(await field.evaluate((el) => el === document.activeElement));
      assert.equal(posts.at(-1).pathType, mode);
      views.push((await d.innerText()).replace(/Review expires at .*/, ""));

      await button(d, "Back").click();
    }

    assert.match(views[0], /Prefix/);
    assert.match(views[1], /Exact/);
  });

  test("CD-BUG-0104 Service scope follows a second bookmark on the same page", async (t) => {
    const { p } = await open(t, "list");
    const other = p.getByRole("link", { name: "other", exact: true });
    await p.getByRole("link", { name: "web", exact: true }).waitFor();
    assert.equal(await other.count(), 0);
    await p.getByRole("button", { name: /^All Services/ }).click();
    await other.waitFor();
    const all = p.url();
    await p.getByRole("button", { name: /^Workload and VM Services/ }).click();
    await other.waitFor({ state: "hidden" });
    await p.goto(all);
    assert.equal(p.url(), all);
    await p.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    const shown = await other.waitFor({ state: "visible", timeout: 1200 }).then(
      () => true,
      () => false,
    );

    await p.reload();
    await other.waitFor();
    assert.ok(shown);
  });
}

export default function register() {
  registerRoutingRegressions({base:()=>base, newContext});
}
