// Run only against the loopback endpoint of the tagged qualification server.
import { chromium } from "playwright-core";
import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";
import assert from "node:assert/strict";
const base = "http://127.0.0.1:18736";
const digest =
  "sha256:" +
  createHash("sha256")
    .update(
      readFileSync(
        new URL(
          "../../internal/catalog/externaldns/package.json",
          import.meta.url,
        ),
      ),
    )
    .digest("hex");
const key = readFileSync(process.env.DNS_PI_KEY, "utf8").trim();
const browser = await chromium.launch({
  executablePath:
    process.env.CHROME ||
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
});
const page = await browser.newPage();
// Hosted workers start a fresh K3s API and browser. This limit applies to
// UI operations. The deployment readiness deadline is independent.
page.setDefaultTimeout(process.env.GITHUB_ACTIONS === "true" ? 30_000 : 12_000);
await page.route("**/*", (r) =>
  r
    .request()
    .url()
    .startsWith(base + "/")
    ? r.continue({ headers: { ...r.request().headers(), "X-Gate": key } })
    : r.abort(),
);
const button = (name) =>
  page.getByRole("button", { name, exact: typeof name === "string" });
const label = (name) => page.getByLabel(name);
const api = async (path, body) =>
  page.evaluate(
    async ([path, body]) => {
      const res = await fetch("/api/v1/" + path, {
        method: body ? "POST" : "GET",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(body),
      });
      const out = await res.json();
      if (!res.ok) throw Error(out.message || out.error?.message || res.status);
      return out;
    },
    [path, body],
  );
// Recreate must stop the previous writer before the new pod starts. Bound
// the whole rollout by the Deployment progress deadline, including startup.
async function waitForControllers(ids) {
  if (!ids.length) return;
  const start = Date.now();
  const budget = 600_000;
  for (;;) {
    const { items } = await api("dns/destinations");
    const pending = ids.filter(
      (id) =>
        !items.some((d) => d.id === id && d.canReview && d.status === "ready"),
    );
    const elapsed = Date.now() - start;
    if (elapsed > budget)
      throw Error(`Controller rollout timed out for ${ids.join(", ")}`);
    if (!pending.length) {
      console.log("Controllers ready", ids.join(", "), elapsed, "ms");
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, 2500));
  }
}

const [action, profile] = process.argv.slice(2);
const auth = process.env.DNS_PI_AUTH === "1";
const flux = process.env.DNS_PI_FLUX;
const aws = profile === "qaaws",
  cf = profile === "qacf",
  zone = cf
    ? "cloud.desk.test"
    : aws
      ? "public.desk.test"
      : "private.desk.test";
const market = "marketplace/external-dns";
try {
  await page.goto(base + "/#/marketplace?view=infrastructure");
  const offer = page.locator(".dns-offer");
  await offer.waitFor();
  const state = await api(market);
  assert.equal(state.digest, digest);
  console.log("verified", digest, state.installed ? "installed" : "available");
  if (
    ["retire", "rollback", "connect", "create", "update", "delete"].includes(
      action,
    )
  ) {
    const ids = (state.profiles || []).map((p) => p.id);
    if (action !== "connect" && profile !== "qapods")
      assert.ok(ids.includes(profile));
    await waitForControllers(ids);
  }
  if (action === "install") {
    assert.equal(state.installed, false);
    const install = { action: "install", digest };
    await assert.rejects(api("dns/setup", install), /Refresh Marketplace/);
    await assert.rejects(
      api(market, { ...install, digest: "sha256:" + "0".repeat(64) }),
      /Refresh Marketplace/,
    );
    assert.equal((await api(market)).installed, false);
    await offer.getByText("Review installation").click();
    await offer.getByText(digest).waitFor();
    await button("Install ExternalDNS").click();
    await offer.getByText("Manage providers").waitFor();
    await assert.rejects(api(market, install), /already has an installation/);
    assert.equal((await api(market)).podProfile, state.podProfile);
    console.log("Marketplace route, digest and duplicate checks passed");
  }
  if (["version", "finish-version", "restore-version"].includes(action)) {
    assert.ok(state.installed && state.installedVersion && state.targetVersion);
    const restore = action === "restore-version";
    const target = restore ? state.installedVersion : state.targetVersion;
    const pin = restore ? state.installedDigest : state.targetDigest;
    assert.equal(target, profile);
    assert.equal(
      pin,
      target === "1.4.0"
        ? digest
        : target === "1.3.0"
          ? "sha256:9f9e3a1910be8ff3725590b849901b73246c3d477a98c57ff89e17af97081f9f"
          : target === "1.2.0"
            ? "sha256:b719a5bd333619b6f6272951a8c2c7702032abe0101559a1abe61c557534e983"
            : target === "1.1.0"
              ? "sha256:925444886996e698bf7a8bd87895efab4d7a8e1d172e36045ce536470f5d239f"
              : target === "1.0.3"
                ? "sha256:beafea7d7df9cc839fddfcec5e9ddd481b160538c8d7dd6bb803cbd4440d190c"
                : "sha256:f715a7545b7b0188b98ed391162562a26e1ca9ac9b604fa86ea084ed56aec67b",
    );
    const input = {
      action: target === state.version ? "upgrade" : "rollbackPackage",
      digest: pin,
      zone: "ExternalDNS",
    };
    await assert.rejects(api("dns/setup", input), /Refresh Marketplace/);
    await assert.rejects(
      api(market, { ...input, digest: "sha256:" + "0".repeat(64) }),
      /Refresh Marketplace/,
    );
    const reviewText = restore
      ? "Restore " + target
      : state.pendingVersion
        ? "Review progress"
        : (state.rollbackVersion
            ? "Review rollback to "
            : "Review upgrade to ") + target;
    const submit = () =>
      page.waitForResponse(
        (r) =>
          r.url().endsWith("/" + market) && r.request().method() === "POST",
        { timeout: 60000 },
      );
    const opened = submit();
    await offer.getByRole("button", { name: reviewText, exact: true }).click();
    const reviewed = await opened;
    if (!reviewed.ok()) throw Error((await reviewed.json()).message);
    await offer.getByText(pin, { exact: true }).waitFor();
    const apply = button("Confirm version " + target);
    assert.ok(await apply.isDisabled());
    await label("Type ExternalDNS to confirm").fill("ExternalDNS");
    const response = submit();
    await apply.click();
    const applied = await response;
    if (!applied.ok()) throw Error((await applied.json()).message);
    const changed = await api(market);
    assert.equal(changed.podProfile, state.podProfile);
    const identity = (s) => (s.profiles || []).map(({ commit, ...m }) => m);
    assert.deepEqual(identity(changed), identity(state));
    if (
      action === "finish-version" ||
      !state.profiles?.length ||
      [target, state.installedVersion].every((v) =>
        ["1.0.3", "1.1.0", "1.2.0", "1.3.0", "1.4.0"].includes(v),
      )
    ) {
      assert.equal(changed.pendingVersion, undefined);
      assert.equal(changed.installedVersion, target);
      assert.equal(changed.installedDigest, pin);
      await offer.getByText("Manage providers").waitFor();
    } else {
      assert.equal(changed.pendingVersion, target);
      assert.equal(changed.installedDigest, state.installedDigest);
      await offer
        .getByRole("button", { name: "Review progress", exact: true })
        .waitFor();
      await assert.rejects(
        api(market, {
          action: "uninstall",
          digest: state.installedDigest,
          zone: "ExternalDNS",
        }),
        /Finish the ExternalDNS/,
      );
    }
  } else if (action === "status") {
    console.log(
      JSON.stringify(
        (await api("dns/destinations")).items.map(
          ({ id, status, canReview, message }) => ({
            id,
            status,
            canReview,
            message,
          }),
        ),
      ),
    );
  } else if (action === "core") {
    assert.equal(state.installed, false);
    assert.ok(!state.podProfile);
    await page.goto(base + "/#/dns?tab=providers");
    await button("Set up CoreDNS").click();
    await label("Destination ID").fill("qapods");
    await label("Pod zone").fill("pods.desk.test");
    await button("Review setup").click();
    await label("Type pods.desk.test").fill("pods.desk.test");
    await button("Create pod zone").click();
    await page.waitForURL(/tab=domains/);
    assert.equal((await api("dns/setup")).podProfile, "qapods");
  } else if (action === "resolve") {
    assert.equal(state.installed, false);
    assert.equal(state.podProfile, "qapods");
    const until = Date.now() + 180000;
    for (;;) {
      const answer = await api("dns/lookup", {
        destination: "qapods",
        type: "A",
        name: "gate.pods.desk.test",
      });
      if (answer.values.includes("192.0.2.45")) break;
      if (Date.now() >= until) throw Error(answer.message);
      await new Promise((resolve) => setTimeout(resolve, 5000));
    }
  } else if (action === "stalled") {
    const m = state.profiles.find((p) => p.id === profile);
    assert.ok(flux && m?.flux === flux && m.previous);
    await assert.rejects(
      api("dns/setup", {
        id: m.id,
        host: m.host,
        zone: m.zone,
        provider: m.provider,
        action: "retire",
      }),
      /ready, reconciled Git revision/,
    );
    assert.deepEqual((await api(market)).profiles, state.profiles);
  } else if (action === "blocked-auth") {
    assert.equal(state.installedVersion, "1.4.0");
    assert.equal(state.targetVersion, "1.3.0");
    assert.equal(
      state.profiles.find((p) => p.id === "qaunifi").consoleId,
      "abc123",
    );
    assert.equal(
      state.profiles.find((p) => p.id === "qacf").secretName,
      "dns-import",
    );
    assert.equal(
      state.profiles.find((p) => p.id === "qaaws").authMethod,
      "aws-stack",
    );
    await assert.rejects(
      api(market, {
        action: "rollbackPackage",
        digest: state.targetDigest,
        zone: "ExternalDNS",
      }),
      /cannot manage the authentication/,
    );
    assert.deepEqual((await api(market)).profiles, state.profiles);
  } else if (action === "blocked-version") {
    assert.equal(state.installedVersion, state.version);
    assert.equal(state.targetVersion, "1.1.0");
    assert.ok(state.profiles.some((p) => p.provider === "cloudflare"));
    await assert.rejects(
      api(market, {
        action: "rollbackPackage",
        digest: state.targetDigest,
        zone: "ExternalDNS",
      }),
      /cannot run cloudflare/,
    );
    assert.deepEqual((await api(market)).profiles, state.profiles);
  } else if (action === "blocked") {
    const m = state.profiles.find((p) => p.id === profile);
    assert.ok(m);
    await assert.rejects(
      api("dns/setup", {
        id: m.id,
        host: m.host,
        zone: m.zone,
        provider: m.provider,
        action: "remove",
      }),
      /Remove the DNSEndpoint/,
    );
    await assert.rejects(
      api(market, { digest, zone: "ExternalDNS", action: "uninstall" }),
      /Remove all installed/,
    );
  } else if (["create", "update", "delete"].includes(action)) {
    assert.ok(["qacf", "qaaws", "qaunifi", "qapods"].includes(profile));
    const query =
      "?destination=" +
      profile +
      (profile === "qapods" ? "" : "&namespace=cd-dns-" + profile);
    await page.goto(base + "/#/dns" + query);
    const name = "gate." + (profile === "qapods" ? "pods.desk.test" : zone);
    if (action === "create") await button("Create record").click();
    else {
      await page.getByRole("link", { name: name + " · A ·" }).click();
      await button(
        action === "delete" ? "Remove source" : "Edit record",
      ).click();
    }
    const dialog = page.getByRole("dialog");
    if (action === "create")
      await dialog.getByLabel("Name", { exact: true }).fill(name);
    if (action !== "delete")
      await dialog
        .getByLabel("Targets")
        .fill(action === "create" ? "192.0.2.45" : "192.0.2.46");
    await button("Review change").click();
    const submit = dialog.getByRole("button", {
      name: action === "delete" ? "Remove source" : "Apply record",
    });
    await submit.waitFor();
    const confirm = dialog.getByLabel(/to confirm/);
    if (await confirm.count()) await confirm.fill(name);
    const response = page.waitForResponse((r) =>
      r.url().endsWith("/dns/apply"),
    );
    await submit.click();
    const applied = await response;
    if (!applied.ok())
      throw Error((await applied.json()).message || "Apply failed");
    if (
      action === "update" &&
      profile === "qacf" &&
      process.env.DNS_PI_CLOUDFLARE === "1"
    ) {
      await page.getByText(/Saved target · 192.0.2.46/).waitFor();
      await button("Check answer").click();
      await page.locator(".dns-values").waitFor();
      const comparison = await page.locator(".dns-values").innerText();
      assert.match(comparison, /192\.0\.2\.46/);
      console.log("Post-save comparison", comparison.replaceAll("\n", " "));
    }
    const record = (await api("dns/records" + query)).items.find(
      (r) => r.name === name,
    );
    if (action === "delete") assert.ok(!record);
    else
      assert.equal(
        record.values[0],
        action === "create" ? "192.0.2.45" : "192.0.2.46",
      );
  } else if (action === "uninstall") {
    await offer.getByText("Review uninstall").click();
    await label("Type ExternalDNS to confirm").fill("ExternalDNS");
    await button("Uninstall ExternalDNS").click();
    await offer.getByText("Review installation").waitFor();
    const removed = await api(market);
    assert.equal(removed.installed, false);
    assert.equal(removed.podProfile, state.podProfile);
    if (!state.podProfile) {
      await page.goto(base + "/#/dns?tab=providers");
      await button("Set up CoreDNS").waitFor();
    }
  } else {
    await page.getByText("Installed", { exact: true }).first().click();
    await offer.getByText("Manage providers").waitFor();
    assert.equal((await api(market)).installed, true);
    console.log("Marketplace Installed verified");
    await offer.getByText("Manage providers").click();
    await button(/Amazon Route 53/).waitFor();
    if (action !== "install") {
      assert.ok(["qacf", "qaaws", "qaunifi"].includes(profile));
      const row = page.locator('[data-profile="' + profile + '"]');
      if (action === "confirm-cleanup") {
        const testName = state.profiles.find((p) => p.id === profile).testName;
        assert.ok(testName?.endsWith("." + zone));
        await row.getByRole("button", { name: "Resume DNS test" }).click();
        await page.getByText("k8s.a-" + testName, { exact: true }).waitFor();
        await button("Review cleanup").click();
        await label("Type " + zone).fill(zone);
        await button("Confirm cleanup").click();
        await row.getByRole("button", { name: "Verify DNS" }).waitFor();
        assert.ok(
          !(await api(market)).profiles.find((p) => p.id === profile).testName,
        );
        console.log("PASS confirm-cleanup", profile);
        await browser.close();
        process.exit(0);
      }
      if (action === "verify-dns" || action === "resume-dns") {
        let name = state.profiles.find((p) => p.id === profile).testName;
        if (action === "verify-dns") {
          assert.ok(!name);
          await row.getByRole("button", { name: "Verify DNS" }).click();
          await page
            .getByText("Controller ready", { exact: true })
            .waitFor({ timeout: 60000 });
          name = await page.locator(".dns-verification strong").innerText();
          assert.match(
            name,
            /^cd-check-[0-9a-f]{16}\.(private|public|cloud)\.desk\.test$/,
          );
          await button("Review DNS test").click();
          await label("Type " + name).fill(name);
          const published = page.waitForResponse((r) =>
            r.url().endsWith("/dns/apply"),
          );
          await button("Publish test record").click();
          const response = await published;
          if (!response.ok()) throw Error((await response.json()).message);
          await button("Check DNS answer").waitFor();
          assert.equal(
            (await api(market)).profiles.find((p) => p.id === profile).testName,
            name,
          );
          await page.reload();
        }
        assert.ok(name?.endsWith("." + zone));
        const confirmName = label("Type " + name);
        await row.getByRole("button", { name: "Resume DNS test" }).click();
        await page.getByText("k8s.a-" + name, { exact: true }).waitFor();
        await button("Check DNS answer").waitFor();
        assert.equal(await button("Publish test record").count(), 0);
        const saved = state.profiles.find((p) => p.id === profile);
        const identity = {
          id: profile,
          zone,
          provider: saved.provider,
          host: saved.host,
        };
        await assert.rejects(
          api("dns/setup", {
            ...identity,
            action: "finishTest",
            testName: name,
          }),
          /Remove the test source first/,
        );
        await assert.rejects(
          api("dns/setup", { ...identity, action: "remove" }),
          /confirm cleanup/,
        );
        console.log("Reviewed, published and resumed test source", name);
        for (let n = 0; n < 45; n++) {
          const response = page.waitForResponse((r) =>
            r.url().endsWith("/dns/lookup"),
          );
          await button("Check DNS answer").click();
          const a = await (await response).json();
          if (a.status === "answer" && a.values?.[0] === "192.0.2.45") break;
          await new Promise((resolve) => setTimeout(resolve, 4000));
        }
        await page.getByText("DNS answer verified", { exact: true }).waitFor();
        console.log("Observed matching A record", name);
        if (cf) {
          await page.getByText("Check records in Cloudflare").click();
          await label("Cloudflare verification token").fill("fixture-key-1");
          await button("Check Cloudflare records").click();
          await page
            .getByText("Cloudflare confirms the A record and ownership TXT.", {
              exact: true,
            })
            .waitFor();
          assert.equal(
            await label("Cloudflare verification token").inputValue(),
            "",
          );
          console.log("PASS Cloudflare API A and ownership TXT readback");
        }
        await button("Review source removal").click();
        await confirmName.fill(name);
        await button("Remove test source").click();
        await page
          .getByText(/Source removed. Check the provider console/)
          .waitFor();
        console.log("PASS verify-dns", profile);
        await browser.close();
        process.exit(0);
      }
      if (action !== "connect") await row.locator("summary").first().click();
      if (action === "connect" || action === "rotate") {
        if (action === "connect") {
          await button(
            cf ? /Cloudflare/ : aws ? /Amazon Route 53/ : /UniFi/,
          ).click();
          if (aws)
            await button(
              auth ? "Enter new access key" : "I already have access keys",
            ).click();
          else if (!cf && auth) await button("Use UniFi Site Manager").click();
          else if (!cf) {
            await label("Console hostname").fill("console.desk.test");
            await button("Check console").click();
          }
        } else await row.getByText("Rotate credentials").click();
        const suffix = action === "rotate" ? "2" : "1";
        if (auth && aws) await label("PublicZoneId").fill("Z1234567890");
        if (auth && cf && action === "connect") {
          await label("Use an existing Kubernetes Secret").check();
          await label("Secret namespace").fill("cd-dns-fixture-qtyui");
          await page.getByLabel("Secret name", { exact: true }).fill("dns-import");
        } else {
          if (
            cf &&
            action === "rotate" &&
            state.authentication?.includes("cloudflare-user")
          )
            await label("Token owner").selectOption("cloudflare-user");
          if (aws)
            await label("Access key ID").fill("AKIA" + "0".repeat(15) + suffix);
          await label(
            cf
              ? "Cloudflare API token"
              : aws
                ? "Secret access key"
                : auth
                  ? "Site Manager API key"
                  : "Local API key",
          ).fill("fixture-key-" + suffix);
        }
        if (action === "connect") {
          await button("Check connection").click();
          if (auth && !aws && !cf) {
            await label("UniFi console").selectOption("abc123");
            await button("Find sites").click();
          }
          await label(aws || cf ? "Hosted zone" : "UniFi site").selectOption({
            index: 1,
          });
          assert.ok(
            (await label("Profile ID").inputValue()).startsWith(
              cf ? "cloudflare-" : aws ? "route53-" : "unifi-",
            ),
          );
          await page
            .getByText("Advanced profile settings", { exact: true })
            .click();
          await label("Profile ID").fill(profile);
          if (!aws && !cf) {
            await label("Private DNS suffix").fill(zone);
            await label("Private resolver IP").fill("10.42.0.1");
          }
          await page.getByText(/Deploy directly to this cluster/).waitFor();
          assert.equal(await label(/Deploy through Flux/).isVisible(), false);
          if (flux) {
            await page.getByText("Advanced GitOps settings").click();
            await label(/Deploy through Flux/).check();
            await label("Flux Kustomization").fill(flux);
          }
          await button("Review setup").click();
        } else await button("Review rotation").click();
      } else
        await row
          .getByText(
            {
              remove: "Remove profile",
              finish: "Finish removal",
              retire: "Finish rotation",
              rollback: "Roll back",
            }[action],
          )
          .click();
      await label("Type " + zone).fill(zone);
      // A setup request creates several resources. Never retry a write on timeout.
      const response = page.waitForResponse(
        (r) =>
          r.url().endsWith("/dns/setup") && r.request().method() === "POST",
        { timeout: 60_000 },
      );
      await button(
        {
          connect: "Connect provider",
          rotate: "Rotate credentials",
          remove: "Remove profile",
          finish: "Remove profile",
          retire: "Finish rotation",
          rollback: "Roll back",
        }[action],
      ).click();
      const applied = await response;
      if (!applied.ok())
        throw Error((await applied.json()).message || "Apply failed");
      const current = (await api(market)).profiles?.find(
        (i) => i.id === profile,
      );
      if (flux) {
        if (action === "finish") assert.equal(current, undefined);
        else {
          assert.equal(current?.flux, flux);
          assert.match(current.commit, /^[a-f0-9]{40}$/);
          if (action === "remove") assert.equal(current.phase, "removing");
          console.log("Git commit", current.commit);
        }
      } else {
        assert.equal(!!current, action !== "remove");
        assert.ok(!current?.flux && !current?.commit);
      }
      assert.equal(
        !!current?.previous,
        action === "rotate" || action === "rollback",
      );
      if (!flux && ["connect", "rotate", "rollback"].includes(action))
        await waitForControllers([profile]);
    }
  }
  console.log("PASS", action, profile || "");
} catch (e) {
  console.error(
    String(e).slice(0, 480),
    (
      await page
        .locator(".dns-offer,.dns-setup,[role=dialog],[role=alert]")
        .allTextContents()
    )
      .join(" ")
      .slice(-500),
  );
  process.exitCode = 1;
} finally {
  await browser.close();
}
