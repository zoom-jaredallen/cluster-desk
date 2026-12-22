// Opt-in isolated lab test. Only session, catalog, scoped claims and install APIs use the private
// Go test socket. No kubeconfig or browser-accessible cluster proxy.
import assert from "node:assert/strict";
import { request } from "node:http";
import { writeFile } from "node:fs/promises";

function call(socketPath, r, path) {
  return new Promise((resolve, reject) => {
    const b = r.postDataBuffer();
    const req = request(
      {
        socketPath,
        path,
        method: r.method(),
        headers: {
          "content-type": "application/json",
          "x-clusterdesk-request": r.headers()["x-clusterdesk-request"] ?? "",
          "content-length": b?.length || 0,
        },
      },
      (res) => {
        let body = "";
        res.setEncoding("utf8");
        res.on("data", (d) => (body += d));
        res.on("error", reject);
        res.on("end", () =>
          resolve({
            status: res.statusCode,
            body,
            contentType: "application/json",
          }),
        );
      },
    );
    req.on("error", reject);
    req.end(b);
  });
}
export async function nativeInstall(page, base) {
  const socketPath = process.env.DESK_BROWSER_SOCKET,
    ns = process.env.DESK_BROWSER_NAMESPACE,
    uid = process.env.DESK_BROWSER_CLAIM,
    id = process.env.DESK_BROWSER_APP;
  const title = {
    grafana: "Grafana",
    headlamp: "Headlamp",
    "victoria-logs-single": "VictoriaLogs",
    "victoria-metrics-single": "VictoriaMetrics",
    jellyfin: "Jellyfin",
    "stirling-pdf": "Stirling PDF",
    emqx: "EMQX",
    renovate: "Renovate",
    rustfs: "RustFS",
    valkey: "Valkey",
    seerr: "Seerr",
    "open-webui": "Open WebUI",
  }[id];
  assert.ok(
    title &&
      (uid || id === "headlamp" || id === "renovate") &&
      ns.startsWith("cd-mkt-check-"),
  );
  page.setDefaultTimeout(20000);
  // The real local session also enables preferences and background VM tasks.
  await page.route("**/api/v1/desk/appearance", (r) =>
    r.fulfill({
      json: {
        revision: "1",
        defaultId: "classic",
        approved: ["classic"],
        themes: [],
      },
    }),
  );
  await page.route("**/api/v1/desk/profile", (r) =>
    r.fulfill({
      json: { revision: "0", columns: [], views: [], favourites: [] },
    }),
  );
  await page.route("**/api/v1/desk/tasks?recent=true", (r) =>
    r.fulfill({ json: { items: [] } }),
  );
  await page.route("**/api/v1/activity*", (r) =>
    r.fulfill({ json: { items: [] } }),
  );
  await page.route("**/api/v1/launcher**", (r) =>
    r.fulfill({ json: { items: [], partial: false } }),
  );
  const send = async (route) => {
    const r = route.request(),
      url = new URL(r.url()),
      path = url.pathname + url.search;
    if (
      url.pathname.startsWith("/api/v1/namespaces/") &&
      !url.pathname.startsWith("/api/v1/namespaces/" + ns + "/")
    )
      return route.fulfill({ status: 403, json: { message: "fixture only" } });
    const result = await call(socketPath, r, path);
    if (url.pathname.endsWith("/resources") && result.status < 300) {
      const data = JSON.parse(result.body);
      for (const r of data.resources)
        assert.deepEqual(Object.keys(r).sort(), [
          "id",
          "kind",
          "name",
          "options",
          "uid",
        ]);
    }
    if (url.pathname.endsWith("/confirm") && result.status < 300) {
      const record = JSON.parse(result.body);
      const again = JSON.parse((await call(socketPath, r, path)).body);
      assert.ok(
        record.uid &&
          record.id &&
          record.id === again.id &&
          record.uid === again.uid,
      );
      const confirmed = JSON.parse(r.postData());
      assert.equal(confirmed.confirmationName, id);
      if (id === "seerr") {
        assert.equal(confirmed.intent.answers.config.name, "settings");
        assert.equal(confirmed.intent.answers.config.uid, uid);
      }
      if (id === "valkey" || id === "emqx") {
        assert.deepEqual(Object.keys(confirmed.intent.answers), ["config"]);
      }
      assert.deepEqual(record.package, confirmed.intent.package);
      assert.deepEqual(again.package, record.package);
      await writeFile(
        socketPath + ".operation",
        JSON.stringify({
          id: record.id,
          uid: record.uid,
          state: record.state,
          package: record.package,
        }),
        { mode: 0o600, flag: "wx" },
      );
    }
    await route.fulfill(result);
  };
  await page.route("**/api/v1/storage/claims?*", send);
  await page.route("**/api/v1/session", send);
  await page.route("**/api/v1/marketplace/applications**", send);
  await page.route("**/management/app-installs**", send);
  await page.goto(base + "/#/marketplace?namespace=lab");
  const button = (name) => page.getByRole("button", { name, exact: true });
  await page.getByRole("searchbox", { name: "Search apps" }).fill(title);
  await button("View " + title).click();
  await button("Configure " + title).click();
  const region = page.getByRole("region", { name: "Application setup" });
  const field = region.getByLabel("Namespace", { exact: true });
  assert.equal(await field.inputValue(), id);
  // The harness must replace the suggested namespace with the disposable one.
  let draftUID;
  const claimRead =
    !uid || id === "grafana"
      ? undefined
      : page.waitForResponse((response) =>
          response.url().endsWith("/storage/claims?namespace=" + ns),
        );
  await field.fill(ns);
  if (claimRead) {
    const response = await claimRead;
    assert.ok(response.ok());
    const inventory = await response.json();
    assert.equal(inventory.state, "available");
    assert(inventory.items.every((c) => c.namespace === ns));
    assert(inventory.items.some((c) => c.uid === uid));
    if (id === "seerr")
      draftUID = inventory.items.find((c) => c.name === "draft")?.uid;
    if (process.env.DESK_TEST_EDIT_CLAIM) assert(draftUID && draftUID !== uid);
  }
  const volume = region
    .locator("select")
    .filter({ has: page.locator('option[value="' + uid + '"]') });
  if (id === "grafana") {
    await button("Edit storage").click();
    await region.getByLabel("Size (GiB)").selectOption("2");
    await button("Review resources").click();
    const storageClass = process.env.DESK_TEST_X86_CLASS || "longhorn";
    await region.getByText(`2 GiB on ${storageClass}`).waitFor();
    await button("Create resources").click();
    await region.getByText("Created", { exact: true }).first().waitFor();
    await region
      .getByText("Ready for review", { exact: true })
      .waitFor({ timeout: 65000 });
    await button("Edit Helm values").click();
    const editor = page.getByLabel("Helm values (YAML)");
    const doc = await editor.inputValue();
    assert.match(doc, /existingSecret: admin/);
    assert.match(doc, /existingClaim: settings/);
    assert(!doc.includes("admin-password"));
    await editor.fill(
      doc.replace("existingSecret: admin", "existingSecret: other"),
    );
    assert(await button("Apply values").isDisabled());
    await editor.fill(doc);
    await button("Apply values").click();
  } else if (uid) {
    if (id === "jellyfin")
      await volume.last().selectOption(process.env.DESK_BROWSER_MEDIA);
    await volume.first().selectOption(draftUID || uid);
  }
  if (process.env.DESK_INSTALL_DELAYED_CLASS_UID) {
    assert.match(
      await volume.first().locator("option:checked").innerText(),
      /Pending/,
    );
  }
  if (id === "seerr") {
    await button("Edit Helm values").click();
    const editor = page.getByLabel("Helm values (YAML)", { exact: true });
    const original = await editor.inputValue();
    const initial = draftUID
      ? "existingClaim: draft"
      : "existingClaim: settings";
    assert(original.includes(initial));
    await editor.fill(original + "\nreplicaCount: 2\n");
    await region.getByText(/path is locked or unknown/).waitFor();
    assert(await button("Apply values").isDisabled());
    await editor.fill(original.replace(initial, "existingClaim: absent"));
    await region
      .getByText(/Choose an existing volume in this namespace/)
      .waitFor();
    assert(await button("Apply values").isDisabled());
    await editor.fill(original.replace(initial, 'existingClaim: "settings"'));
    await button("Apply values").click();
    assert.equal(await volume.first().inputValue(), uid);
  }
  if (id === "rustfs") {
    assert.equal(await volume.count(), 2);
    await volume.last().selectOption(process.env.DESK_BROWSER_LOGS);
  }
  if (id === "valkey") {
    assert.equal(await region.locator('input[type="password"]').count(), 0);
    await region
      .getByText("The plan checks the Secret approved for this namespace.")
      .waitFor();
  }
  await button("Review installation").click();
  if (id === "emqx") {
    await region
      .getByText(/Use existing ServiceAccount emqx-private in/)
      .waitFor();
    await region.getByText(/Use existing Secret emqx-dashboard in/).waitFor();
    await region.getByText(/Use existing Secret emqx-users in/).waitFor();
    await region.getByText(/Allow trusted clients on TCP 1883/).waitFor();
  }
  if (id === "renovate") {
    await region.getByText(/Schedule .* is suspended/).waitFor();
    await region.getByText(/Use existing Secret renovate-config in/).waitFor();
  }
  if (id === "rustfs") {
    await region.getByText(/Use existing Secret rustfs in/).waitFor();
  }
  if (id === "valkey") {
    await region.getByText(/Use existing Secret credentials in/).waitFor();
  }
  const confirmation = page.waitForResponse(
    (r) => r.url().endsWith("/app-installs/confirm"),
    { timeout: 45000 },
  );
  await button("Install " + title).click();
  const response = await confirmation;
  assert.ok(response.ok());
  const accepted = await response.json();
  // Launcher addresses stay stubbed. Both lists read the signed install
  // from the real isolated journal, with no top-bar namespace selected.
  await page.goto(base + "/#/marketplace?view=directory");
  const journal = page.getByRole("region", {
    name: "Application installations",
  });
  await journal.getByRole("button").filter({ hasText: ns }).waitFor();
  assert.equal(await journal.getByRole("button").count(), 1);
  await page.goto(base + "/#/apps");
  const entry = page.getByRole("button", { name: new RegExp("^Options for .*" + ns + "( |$)") });
  await entry.waitFor();
  await page.reload();
  await entry.waitFor();
  await entry.click();
  const manage = page.getByRole("link",{name:"Manage installation"});
  await manage.waitFor();
  const target = new URLSearchParams(
    (await manage.getAttribute("href")).split("?")[1],
  );
  assert.equal(target.get("namespace"), ns);
  assert.equal(target.get("operation"), accepted.id);
  await page.unrouteAll({ behavior: "wait" });
}
