import { dnsFixture } from "../fixtures/dns.mjs";
import { base } from "../fixtures/runtime.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";

function dnsExperienceTests(fixture, base) {
  test("DNS phone records distinguish identical names and respect column choices", async (t) => {
    const { page, row, name } = await fixture(t, { external: true });
    await page.setViewportSize({ width: 390, height: 844 });
    const records = [
      row,
      {
        ...row,
        type: "AAAA",
        values: ["2001:db8::1"],
        sourceName: "ipv6",
        uid: "other",
      },
    ];
    await page.route("**/dns/records?*", (r) =>
      r.fulfill({ json: { items: records, warnings: [] } }),
    );
    await page.goto(base() + "/#/dns?namespace=lab");
    await page.getByRole("link", { name }).first().waitFor();
    for (const rec of records) {
      const card = page
        .locator(".dns-records tbody tr")
        .filter({ hasText: rec.values[0] });
      assert.ok(
        await card
          .getByRole("link", { name: name + " · " + rec.type })
          .isVisible(),
      );
      for (const key of ["type", "target", "source", "state"])
        assert.ok(
          await card.locator('[data-column="' + key + '"]').isVisible(),
          key,
        );
    }
    if (process.env.DNS_SCREENSHOTS)
      await page.screenshot({
        path: process.env.DNS_SCREENSHOTS + "/records.png",
        fullPage: true,
      });
    await page.getByRole("button", { name: /Table settings for/ }).click();
    await page
      .getByRole("checkbox", { name: "Show Type", exact: true })
      .uncheck();
    await page.getByRole("button", { name: "Done", exact: true }).click();
    assert.equal(
      await page.locator('.dns-records [data-column="type"]:visible').count(),
      0,
    );
    for (const key of ["target", "source", "state"])
      assert.equal(
        await page
          .locator('.dns-records tbody [data-column="' + key + '"]:visible')
          .count(),
        2,
      );
    for (const width of [320, 390, 768, 1366]) {
      await page.setViewportSize({ width, height: 844 });
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
  });
  test("DNS Domains prioritizes blocked profiles and resumes outstanding test cleanup", async (t) => {
    const { page } = await fixture(t);
    const id = "qa",
      zone = "private.example.org",
      testName = "cd-check-0123456789abcdef." + zone;
    let finished = false;
    await page.route("**/dns/destinations*", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id,
              zone,
              kind: "external",
              audience: "private",
              mode: "direct",
              namespaces: ["cd-dns-qa"],
              canReview: true,
              canLookup: true,
              status: "ready",
              types: ["A"],
            },
            {
              id: "other",
              zone: "outage.example.org",
              kind: "external",
              audience: "public",
              mode: "direct",
              namespaces: ["cd-dns-other"],
              status: "blocked",
              types: ["A"],
            },
          ],
        },
      }),
    );
    await page.route("**/dns/setup", (r) => {
      const b = r.request().postDataJSON();
      if (b) {
        assert.equal(b.action, "finishTest");
        assert.equal(b.testName, testName);
        if (b.ticket) {
          assert.equal(b.confirm, zone);
          finished = true;
        }
        return r.fulfill({
          json: { ticket: "ok", summary: "Confirm cleanup", choices: [] },
        });
      }
      return r.fulfill({
        json: {
          installed: true,
          installedVersion: "1.3.0",
          digest: "sha256:" + "a".repeat(64),
          profiles: [
            {
              id,
              zone,
              provider: "unifi",
              testName: finished ? undefined : testName,
            },
          ],
          providers: ["unifi", "route53", "cloudflare"],
          choices: [],
        },
      });
    });
    await page.route("**/dns/records?*", (r) =>
      r.fulfill({ json: { items: [], warnings: [] } }),
    );
    await page.goto(base() + "/#/dns?tab=domains");
    await page.getByRole("link", { name: "Domains", exact: true }).waitFor();
    assert.match(
      await page.locator(".dns-domain").first().innerText(),
      /outage.example.org/,
    );
    if (process.env.DNS_SCREENSHOTS)
      await page.screenshot({
        path: process.env.DNS_SCREENSHOTS + "/domains.png",
        fullPage: true,
      });
    await page.getByRole("button", { name: "Resume DNS test" }).click();
    await page.getByText("k8s.a-" + testName, { exact: true }).waitFor();
    await page.reload();
    await page.getByRole("button", { name: "Resume DNS test" }).click();
    await page.getByRole("button", { name: "Review cleanup" }).click();
    const done = page.getByRole("button", { name: "Confirm cleanup" });
    assert.ok(await done.isDisabled());
    await page.getByLabel("Type " + zone).fill(zone);
    await done.click();
    await page
      .getByRole("button", { name: "Verify DNS", exact: true })
      .waitFor();
    assert.ok(finished);
  });

  test("DNS pending publication never offers premature cleanup or replays a lost response", async (t) => {
    const { page } = await fixture(t),
      id = "home",
      zone = "private.example.org";
    let reads = 0,
      writes = 0;
    const arrived = Promise.withResolvers(),
      finish = Promise.withResolvers();
    await page.route("**/dns/setup", (r) =>
      r.fulfill({
        json: {
          installed: true,
          installedVersion: "1.3.0",
          profiles: [{ id, zone, provider: "unifi" }],
          choices: [],
        },
      }),
    );
    await page.route("**/dns/destinations*", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id,
              zone,
              kind: "external",
              status: "ready",
              mode: "direct",
              audience: "private",
              canLookup: true,
              canReview: true,
              namespaces: ["cd-dns-home"],
              types: ["A"],
            },
          ],
        },
      }),
    );
    await page.route("**/dns/records?*", (r) => {
      reads++;
      return r.fulfill({ json: { items: [], warnings: [] } });
    });
    await page.route("**/dns/lookup", (r) =>
      r.fulfill({ json: { status: "nxdomain", values: [] } }),
    );
    await page.route("**/dns/review", (r) => {
      const input = r.request().postDataJSON();
      assert.equal(input.verification, true);
      return r.fulfill({
        json: { mode: "direct", ticket: "once", confirm: input.name },
      });
    });
    await page.route("**/dns/apply", async (r) => {
      writes++;
      arrived.resolve();
      await finish.promise;
      await r.abort();
    });
    await page.goto(base() + "/#/dns?tab=domains");
    const button = (name) => page.getByRole("button", { name, exact: true });
    await button("Verify DNS").click();
    await button("Review DNS test").click();
    const name = await page.locator(".dns-verification strong").innerText();
    await page.getByLabel("Type " + name).fill(name);
    await button("Publish test record").click();
    await arrived.promise;
    try {
      assert.equal(reads, 0);
      assert.equal(await button("Review cleanup").count(), 0);
    } finally {
      finish.resolve();
    }
    await page.getByText("k8s.a-" + name, { exact: true }).waitFor();
    await button("Refresh source").click();
    assert.ok(reads > 0);
    assert.equal(await button("Publish test record").count(), 0);
    assert.equal(writes, 1);
  });
  test("DNS removal refreshes controller status, preserves identity and rejects replacement sources", async (t) => {
    const { page, row } = await fixture(t, { external: true });
    const id = "home",
      zone = "private.example.org",
      testName = "cd-check-0123456789abcdef." + zone,
      namespace = "cd-dns-home";
    let revision = "1",
      uid = "original",
      reviewed;
    await page.route("**/dns/setup", (r) =>
      r.fulfill({
        json: {
          installed: true,
          installedVersion: "1.3.0",
          profiles: [{ id, zone, provider: "unifi", testName }],
          choices: [],
        },
      }),
    );
    await page.route("**/dns/destinations*", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id,
              zone,
              kind: "external",
              status: "ready",
              mode: "direct",
              audience: "private",
              canLookup: true,
              canReview: true,
              namespaces: [namespace],
              types: ["A"],
            },
          ],
        },
      }),
    );
    await page.route("**/dns/records?*", (r) =>
      r.fulfill({
        json: r.request().url().includes("cursor=next")
          ? {
              items: [
                {
                  ...row,
                  name: testName,
                  destination: id,
                  namespace,
                  values: ["192.0.2.45"],
                  ttl: 60,
                  revision,
                  uid,
                },
              ],
              warnings: [],
            }
          : { items: [], warnings: [], next: "next" },
      }),
    );
    await page.route("**/dns/review", (r) => {
      reviewed = r.request().postDataJSON();
      return r.fulfill({
        json: { mode: "direct", ticket: "once", confirm: testName },
      });
    });
    const button = (name) => page.getByRole("button", { name, exact: true });
    async function open() {
      await page.goto(base() + "/#/dns?tab=domains");
      await button("Resume DNS test").click();
      await page
        .locator("button:enabled")
        .filter({ hasText: "Review source removal" })
        .waitFor();
    }
    await open();
    uid = "replacement";
    await button("Review source removal").click();
    await page.getByText(/Test source unavailable or changed/).waitFor();
    assert.equal(reviewed, undefined);
    await page.reload();
    await open();
    revision = "2";
    await button("Review source removal").click();
    await button("Remove test source").waitFor();
    assert.equal(reviewed.uid, uid);
    assert.equal(reviewed.revision, "2");
    assert.equal(reviewed.action, "delete");
    assert.ok(await button("Remove test source").isDisabled());
  });
}

export default function register() {
  dnsExperienceTests(dnsFixture, () => base);
}
