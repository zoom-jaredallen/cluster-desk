import { dnsFixture } from "../fixtures/dns.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

function dnsSetupTests(fixture, base) {
  for (const provider of ["route53", "unifi", "core", "gitops", "cloudflare"]) {
    test("DNS setup through the admin UI · " + provider, async (t) => {
      const { page } = await fixture(t);
      const gitops = provider === "gitops",
        aws = provider === "route53" || gitops,
        cf = provider === "cloudflare",
        core = provider === "core";
      const zone = core
        ? "pods.home.arpa"
        : aws || cf
          ? "public.example.org"
          : "lan.example.org";
      let installed = false;
      const applied = [];
      await page.route("**/api/v1/dns/destinations*", (r) =>
        r.fulfill({ json: { items: [] } }),
      );
      await page.route(
        /\/api\/v1\/(dns\/setup|marketplace\/external-dns)$/,
        (r) => {
          const b = r.request().postDataJSON();
          const out = {
            installed,
            installedVersion: installed ? "1.3.0" : undefined,
            installedDigest: installed ? "sha256:" + "b".repeat(64) : undefined,
            // Direct installation stays the default even with Git connected.
            gitRepository: aws ? "qa/desk @ main" : undefined,
            version: "1.3.0",
            digest: "sha256:" + "b".repeat(64),
            providers: ["unifi", "route53", "cloudflare"],
            choices: [],
          };
          if (b) {
            assert.equal(r.request().headers()["x-clusterdesk-request"], "1");
            if (cf && ["inspect", "connect"].includes(b.action))
              assert.equal(b.account, "b".repeat(32));
            if (b.action === "connect")
              assert.equal(b.flux, gitops ? "flux-system/dns" : undefined);
            if (b.action === "probe") {
              assert.equal(b.secret, undefined);
              out.choices = [{ id: "console", name: b.host }];
            } else if (b.action === "inspect") {
              assert.equal(b.target, "abc123");
              out.choices = [
                {
                  id: b.target,
                  name: "Fixture",
                  hint: "Records are readable.",
                  suffix: aws ? undefined : zone,
                },
              ];
            } else if (b.action === "discover")
              out.choices = [
                {
                  name: aws || cf ? zone : "Home",
                  id: "abc123",
                  account: cf ? "b".repeat(32) : undefined,
                  hint: cf ? "Lab" : undefined,
                },
              ];
            else if (b.ticket) {
              assert.equal(b.ticket, "reviewed");
              if (b.action === "install") {
                assert.ok(
                  r.request().url().endsWith("/marketplace/external-dns"),
                );
                assert.equal(b.digest, out.digest);
                installed = true;
                out.installed = true;
              } else {
                assert.equal(b.confirm, zone);
                if (!core) assert.equal(b.target, "abc123");
              }
              applied.push(b.action);
              out.message = "Configuration saved.";
            } else {
              out.summary = "Review this configuration.";
              out.ticket = "reviewed";
            }
          }
          return r.fulfill({ json: out });
        },
      );
      if (!core) {
        await page.route("**/api/v1/infrastructure", (r) =>
          r.fulfill({ json: { items: [] } }),
        );
        await page.goto(base() + "/#/marketplace");
        const infrastructure = page.getByRole("button", { name: "Infrastructure", exact: true });
        await infrastructure.waitFor();
        assert.equal(await page.locator(".dns-offer").count(), 0);
        if (cf) await page.getByRole("searchbox", { name: "Search apps" }).fill("Cloudflare");
        else await infrastructure.click();
      } else await page.goto(base() + "/#/dns?tab=providers");
      const button = (name) => page.getByRole("button", { name });
      if (core) await button("Set up CoreDNS").click();
      else {
        await button("Review installation").click();
        await button("Install ExternalDNS").click();
        await page
          .locator(".dns-offer")
          .getByText("Manage providers")
          .waitFor();
        await page.getByText("Installed", { exact: true }).first().click();
        await page.locator(".dns-offer").getByText("Manage providers").click();
        await button(/Amazon Route 53/).waitFor();
        if (process.env.DNS_SCREENSHOTS)
          await page.screenshot({
            path: process.env.DNS_SCREENSHOTS + "/desktop.png",
          });
        await page.setViewportSize({ width: 375, height: 812 });
        if (process.env.DNS_SCREENSHOTS)
          await page.screenshot({
            path: process.env.DNS_SCREENSHOTS + "/phone.png",
          });
        await button(
          cf ? /Cloudflare/ : aws ? /Amazon Route 53/ : /UniFi/,
        ).click();
        assert.ok(
          await page.getByText("Connect", { exact: true }).first().isVisible(),
        );
        if (aws) await button("I already have access keys").click();
        if (cf) {
          const url = new URL(
            await page
              .getByRole("link", { name: "Create Cloudflare token" })
              .getAttribute("href"),
          );
          assert.equal(url.origin, "https://dash.cloudflare.com");
          assert.deepEqual(
            JSON.parse(url.searchParams.get("permissionGroupKeys")),
            [
              { key: "zone", type: "read" },
              { key: "dns", type: "edit" },
            ],
          );
          assert.ok(!url.searchParams.has("zoneId"));
          assert.equal(
            await page.getByLabel("Cloudflare API token").getAttribute("type"),
            "password",
          );
          assert.equal(await page.getByLabel("Console hostname").count(), 0);
          if (process.env.DNS_SCREENSHOTS) {
            for (const width of [1280, 375]) {
              await page.setViewportSize({ width, height: 812 });
              await page.locator(".dns-setup").screenshot({
                path: process.env.DNS_SCREENSHOTS + "/token" + width + ".png",
              });
            }
          }
        } else
          await page
            .getByLabel(aws ? "Access key ID" : "Console hostname")
            .fill(aws ? "AKIA0000000000000000" : "router.lan");
        if (!aws && !cf) {
          assert.equal(await page.getByLabel("Local API key").count(), 0);
          await button("Check console").click();
        }
        await page
          .getByLabel(
            cf
              ? "Cloudflare API token"
              : aws
                ? "Secret access key"
                : "Local API key",
          )
          .fill("fixture-only");
        if (aws) {
          await page.getByText("Set up a new AWS user").click();
          const [download] = await Promise.all([
            page.waitForEvent("download"),
            page
              .getByRole("link", {
                name: "Download the CloudFormation template",
              })
              .click(),
          ]);
          const policy = JSON.parse(
            await (
              await import("node:fs/promises")
            ).readFile(await download.path(), "utf8"),
          );
          assert.equal(
            policy.Parameters.HostedZone.Type,
            "AWS::Route53::HostedZone::Id",
          );
          assert(!JSON.stringify(policy).includes("DELETE"));
        }
        await button("Check connection").click();
        await page.locator(".dns-setup select").selectOption("abc123");
        await page
          .getByText("Records are readable.", { exact: true })
          .waitFor();
        assert.equal(
          await page.getByLabel("Profile ID").inputValue(),
          cf
            ? "cloudflare-public-example-org"
            : aws
              ? "route53-public-example-org"
              : "unifi-home",
        );
        const flux = page.getByLabel(/Deploy through Flux/);
        const advanced = page.getByText("Advanced GitOps settings", {
          exact: true,
        });
        assert.ok(
          await page.getByText(/Deploy directly to this cluster/).isVisible(),
        );
        assert.equal(await flux.isVisible(), false);
        if (aws) {
          await advanced.click();
          assert.equal(await flux.isChecked(), false);
          await flux.check();
          const target = page.getByLabel("Flux Kustomization");
          assert.ok(
            await target.evaluate((el) => el.required && !el.validity.valid),
          );
          await target.fill("flux-system/dns");
          if (!gitops) {
            await flux.uncheck();
            assert.equal(await target.count(), 0);
          }
          await advanced.click();
          assert.ok(
            await page
              .getByText(
                gitops
                  ? /Deploy through Flux to/
                  : /Deploy directly to this cluster/,
              )
              .isVisible(),
          );
        } else {
          assert.equal(await advanced.count(), 0);
          assert.equal(await flux.count(), 0);
        }
        if (process.env.DNS_SCREENSHOTS && aws) {
          for (const width of [375, 1280]) {
            await page.setViewportSize({ width, height: 812 });
            await page.locator(".dns-setup").screenshot({
              path:
                process.env.DNS_SCREENSHOTS + "/" + provider + width + ".png",
            });
          }
        }
        if (!aws && !cf) {
          await page.getByLabel("Private DNS suffix").fill(zone);
          await page.getByLabel("Private resolver IP").fill("192.168.1.1");
        }
      }
      await button("Review setup").click();
      const apply = button(core ? "Create pod zone" : "Connect provider");
      await apply.waitFor();
      assert.ok(await apply.isDisabled());
      assert.ok(!page.url().includes("fixture-only"));
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
      await page.getByLabel("Type " + zone).fill(zone);
      await apply.click();
      if (core) await page.waitForURL(/tab=domains/);
      else
        await page.getByText("Verify DNS", { exact: true }).first().waitFor();
      assert.deepEqual(applied, core ? ["core"] : ["install", "connect"]);
    });
  }
  test("DNS setup resumes after inline Marketplace installation and protects a fresh install", async (t) => {
    const { page } = await fixture(t);
    let installed = false;
    const digest = "sha256:" + "c".repeat(64);
    await page.route("**/api/v1/dns/destinations*", (r) =>
      r.fulfill({ json: { items: [] } }),
    );
    await page.route(
      /\/api\/v1\/(dns\/setup|marketplace\/external-dns)$/,
      async (r) => {
        const b = r.request().postDataJSON();
        if (b) {
          assert.equal(b.action, "install");
          assert.equal(b.digest, digest);
          assert.ok(r.request().url().endsWith("marketplace/external-dns"));
          if (b.ticket) {
            assert.equal(b.ticket, "ok");
            installed = true;
          }
        }
        return r.fulfill({
          json: {
            installed,
            installedVersion: installed ? "1.1.0" : undefined,
            installedDigest: installed ? digest : undefined,
            digest,
            version: "1.1.0",
            providers: ["unifi", "route53"],
            choices: [],
            ticket: b && !installed ? "ok" : undefined,
          },
        });
      },
    );
    await page.goto(base() + "/#/dns?tab=providers");
    const click = (name) => page.getByRole("button", { name }).click();
    await click(/UniFi/);
    await click("Review installation");
    await click("Install ExternalDNS");
    await page.getByRole("button", { name: "Check console" }).waitFor();
    assert.equal(await page.getByLabel("Local API key").count(), 0);
    await page.goto(base() + "/#/marketplace?view=directory");
    await page.locator(".dns-offer").getByText("Manage providers").waitFor();
    assert.equal(
      await page.getByRole("button", { name: /Review rollback/ }).count(),
      0,
    );
  });
  test("DNS verification can reopen and refuses an occupied name without publishing", async (t) => {
    const { page } = await fixture(t);
    const id = "home",
      zone = "lan.example.org";
    await page.route("**/api/v1/dns/setup", (r) =>
      r.fulfill({
        json: {
          installed: true,
          installedVersion: "1.1.0",
          digest: "sha256:" + "a".repeat(64),
          profiles: [{ id, zone, provider: "unifi" }],
          providers: ["unifi", "route53"],
          choices: [],
        },
      }),
    );
    await page.route("**/api/v1/dns/destinations*", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              id,
              zone,
              kind: "external",
              status: "ready",
              mode: "direct",
              canLookup: true,
              canReview: true,
              namespaces: ["cd-dns-home"],
              types: ["A"],
            },
          ],
        },
      }),
    );
    let writes = 0;
    await page.route(/\/dns\/(apply|review)$/, (r) => {
      writes++;
      return r.abort();
    });
    await page.route("**/api/v1/dns/lookup", (r) =>
      r.fulfill({
        json: {
          status: "answer",
          values: ["192.0.2.45"],
          message: "Existing name.",
        },
      }),
    );
    await page.goto(base() + "/#/dns?tab=providers");
    await page.getByRole("button", { name: "Verify DNS" }).click();
    await page.getByRole("button", { name: "Review DNS test" }).click();
    await page.getByText(/Cannot confirm that this name is unused/).waitFor();
    assert.equal(writes, 0);
  });
  test("DNS authentication choices keep credential sources separate", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 375, height: 812 });
    const sent = [];
    await page.route("**/api/v1/dns/destinations*", (r) =>
      r.fulfill({ json: { items: [] } }),
    );
    await page.route(
      /\/api\/v1\/(dns\/setup|marketplace\/external-dns)$/,
      (r) => {
        const b = r.request().postDataJSON();
        if (b) sent.push(b);
        return r.fulfill({
          json: {
            installed: true,
            installedVersion: "1.4.0",
            digest: "sha256:" + "a".repeat(64),
            version: "1.4.0",
            providers: ["cloudflare", "unifi", "route53"],
            authentication: [
              "cloudflare-account",
              "cloudflare-user",
              "unifi-cloud",
              "unifi-local",
              "aws-stack",
              "aws-keys",
              "kubernetes-secret",
            ],
            choices: [{ id: "abc123", name: "Lab" }],
          },
        });
      },
    );
    await page.goto(base() + "/#/dns?tab=providers");
    const button = (name) => page.getByRole("button", { name });
    const field = (name) => page.getByLabel(name);
    await button(/Cloudflare/).click();
    assert.equal(await field("Token owner").inputValue(), "cloudflare-account");
    await field("Cloudflare API token").fill("do-not-forward");
    await field("Token owner").selectOption("cloudflare-user");
    assert.equal(await field("Cloudflare API token").inputValue(), "");
    await field("Cloudflare API token").fill("clear-me");
    await field("Use an existing Kubernetes Secret").check();
    await field("Secret namespace").fill("providers");
    await page.getByLabel("Secret name", { exact: true }).fill("cf-key");
    if (process.env.DNS_SCREENSHOTS)
      await page
        .locator(".dns-setup")
        .screenshot({ path: process.env.DNS_SCREENSHOTS + "/import.png" });
    await button("Check connection").click();
    await field("Hosted zone").waitFor();
    assert.equal(sent.at(-1).secret, undefined);
    assert.equal(sent.at(-1).secretName, "cf-key");
    assert.equal(sent.at(-1).authMethod, "cloudflare-user");
    await button("Cancel").click();
    await button(/UniFi/).click();
    await button("Use UniFi Site Manager").click();
    await field("Site Manager API key").fill("fixture-key");
    await button("Check connection").click();
    await field("UniFi console").selectOption("abc123");
    assert.equal(sent.at(-1).action, "consoles");
    await button("Find sites").click();
    await field("UniFi site").waitFor();
    assert.equal(sent.at(-1).host, "api.ui.com");
    assert.equal(sent.at(-1).consoleId, "abc123");
    assert.equal(sent.at(-1).secretName, undefined);
    await button("Back").click();
    assert.equal(await field("Site Manager API key").inputValue(), "");
    await button("Back").click();
    assert.equal(await field("Console hostname").inputValue(), "");
    await button("Cancel").click();
    await button(/Amazon Route 53/).click();
    await button("Enter new access key").click();
    await field("PublicZoneId").fill("Z123");
    await field("Access key ID").fill("AKIA0000000000000001");
    await field("Secret access key").fill("test-aws");
    await button("Check connection").click();
    await field("Hosted zone").waitFor();
    assert.equal(sent.at(-1).stackZone, "Z123");
    assert.equal(sent.at(-1).authMethod, "aws-stack");
  });
}

export default function register() {
  dnsSetupTests(dnsFixture, () => base);
}
