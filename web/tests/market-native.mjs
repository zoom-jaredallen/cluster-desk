// Opt-in isolated lab test. Only session, catalog and install APIs use the private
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
    emqx: "EMQX",
    renovate: "Renovate",
    rustfs: "RustFS",
    valkey: "Valkey",
    seerr: "Seerr",
    "open-webui": "Open WebUI",
  }[id];
  assert.ok(
    title && (uid || id === "renovate") && ns.startsWith("cd-mkt-check-"),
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
  await page.route("**/api/v1/storage/claims?*", (r) =>
    r.fulfill({
      json: {
        state: "available",
        items:
          new URL(r.request().url()).searchParams.get("namespace") === ns
            ? [
                {
                  namespace: ns,
                  name: "settings",
                  phase: process.env.DESK_INSTALL_DELAYED_CLASS_UID
                    ? "Pending"
                    : "Bound",
                  uid,
                  capacity: "2Gi",
                  volumeMode: "Filesystem",
                },
                ...(id === "rustfs"
                  ? [
                      {
                        namespace: ns,
                        name: "logs",
                        phase: "Bound",
                        uid: process.env.DESK_BROWSER_LOGS,
                        capacity: "2Gi",
                        volumeMode: "Filesystem",
                      },
                    ]
                  : []),
              ]
            : [],
      },
    }),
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
  await field.fill(ns);
  const volume = region
    .locator("select")
    .filter({ has: page.locator('option[value="' + uid + '"]') });
  if (id !== "renovate") await volume.first().selectOption(uid);
  if (process.env.DESK_INSTALL_DELAYED_CLASS_UID) {
    assert.match(
      await volume.first().locator("option:checked").innerText(),
      /Pending/,
    );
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
  const installed = page.getByRole("region", {
    name: "Marketplace installations",
  });
  await installed.getByRole("link").filter({ hasText: ns }).waitFor();
  await page.reload();
  const manage = installed.getByRole("link").filter({ hasText: ns });
  await manage.waitFor();
  const target = new URLSearchParams(
    (await manage.getAttribute("href")).split("?")[1],
  );
  assert.equal(target.get("namespace"), ns);
  assert.equal(target.get("operation"), accepted.id);
}
