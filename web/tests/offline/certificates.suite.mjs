import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { access } from "../fixtures/access.mjs";
import { networkFixture } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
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
}
