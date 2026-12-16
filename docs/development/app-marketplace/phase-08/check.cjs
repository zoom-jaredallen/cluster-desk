const { chromium } = require(
  process.cwd() + "/web/node_modules/playwright-core",
);
const assert = require("node:assert/strict");
const { pathToFileURL } = require("node:url");
const axe = require.resolve("axe-core/axe.min.js");
(async () => {
  const b = await chromium.launch({
    executablePath: process.env.CHROME_BIN,
    headless: true,
  });
  try {
    await Promise.all(
      ["A", "B", "C"].map(async (design) => {
        for (const dark of [false, true]) {
          const page = await b.newPage({
            viewport: { width: 390, height: 844 },
            hasTouch: true,
          });
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("request", (r) => {
            if (r.url().startsWith("http")) errors.push(r.url());
          });
          page.setDefaultTimeout(5000);
          await page.goto(
            pathToFileURL(__dirname + "/" + design + "/index.html").href,
          );
          await page.addScriptTag({ path: axe });
          const button = (id) => page.locator('[data-action="' + id + '"]');
          const click = (id) => button(id).click();
          const wait = (id) => button(id).waitFor();
          if (dark) await click("theme");
          async function check(name) {
            for (const width of [
              320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840,
              5120,
            ]) {
              await page.setViewportSize({
                width,
                height: width <= 430 ? 844 : 900,
              });
              const overflow = await page.evaluate(
                () => document.documentElement.scrollWidth - innerWidth,
              );
              assert.ok(
                overflow <= 0,
                [name, design, width, overflow].join(" "),
              );
              if (![390, 1440].includes(width)) continue;
              const problems = await page.evaluate(async () =>
                (
                  await axe.run({
                    runOnly: {
                      type: "tag",
                      values: [
                        "wcag2a",
                        "wcag2aa",
                        "wcag21aa",
                        "wcag22aa",
                        "best-practice",
                      ],
                    },
                  })
                ).violations.map((v) => [
                  v.id,
                  v.nodes[0].target,
                  v.nodes[0].failureSummary,
                ]),
              );
              if (problems.length) {
                console.log(
                  design,
                  width,
                  dark,
                  name,
                  JSON.stringify(problems),
                );
                errors.push(name);
              }
              await page.evaluate(() => window.scrollTo(0, 0));
              if (process.env.RECORD && dark === (width === 390))
                await page.screenshot({
                  path:
                    __dirname +
                    "/evidence/" +
                    design +
                    "-" +
                    name +
                    "-" +
                    width +
                    ".png",
                  fullPage: true,
                });
            }
            await page.setViewportSize({ width: 390, height: 844 });
          }
          await check("start");
          await click("update");
          await page.keyboard.press("Escape");
          await wait("update");
          await click("update");
          await click("cancel");
          await wait("update");
          await click("update");
          assert.equal(await page.locator(".diff").count(), 1);
          await click("apply");
          await wait("recovery");
          await check("failed");
          await click("recovery");
          assert.ok(await button("plan").isDisabled());
          await page.selectOption("#backup", "17");
          await click("plan");
          await click("back");
          assert.equal(await page.inputValue("#backup"), "17");
          await click("plan");
          if (design === "B") {
            await click("inventory");
            await click("back");
            await wait("restore");
          }
          await click("restore");
          await wait("verify");
          await check("mismatch");
          await page.keyboard.press("Escape");
          await click("resume");
          await wait("verify");
          if (design === "B") {
            await click("inventory");
            await click("back");
            await wait("verify");
          }
          await click("verify");
          await wait("restore");
          assert.match(
            await page.locator("main").textContent(),
            /cluster-admin/,
          );
          await click("exit");
          await click("resume");
          await click("restore");
          await wait("open");
          assert.match(await page.locator("main").innerText(), /settings-copy/);
          await click("open");
          assert.match(
            await page.locator("main").innerText(),
            /Namespace jellyfin-restore/,
          );
          await click("play");
          await click("remove");
          await check("removal");
          const effects = await page.locator(".flow dl").innerText();
          assert.ok(await button("delete").isDisabled());
          await page.check("#ack");
          await click("cancel");
          await click("remove");
          assert.ok(await button("delete").isDisabled());
          await page.check("#ack");
          await click("delete");
          await page
            .getByRole("heading", { name: "Original removed" })
            .waitFor();
          assert.match(
            await page.locator("main").textContent(),
            /Both original claims/,
          );
          assert.equal(
            await page.locator(".flow dl").first().innerText(),
            effects,
          );
          await check("retained");
          await click("reset");
          await wait("update");
          // Exercise the whole journey again using only keyboard input.
          await page.setViewportSize({ width: dark ? 320 : 1440, height: 900 });
          async function reach(selector) {
            await page.locator(selector).waitFor();
            for (let i = 0; i < 25; i++) {
              if (
                await page.evaluate(
                  (selector) => document.activeElement?.matches(selector),
                  selector,
                )
              )
                return;
              await page.keyboard.press("Tab");
            }
            throw Error("Unreachable " + selector);
          }
          async function enter(key) {
            await reach('[data-action="' + key + '"]');
            await page.keyboard.press("Enter");
          }
          for (const key of ["update", "apply", "recovery"]) await enter(key);
          await reach("#backup");
          await page.keyboard.press("0");
          assert.equal(await page.inputValue("#backup"), "17");
          for (const key of [
            "plan",
            "restore",
            "verify",
            "restore",
            "open",
            "play",
            "remove",
          ])
            await enter(key);
          await reach("#ack");
          await page.keyboard.press("Space");
          await enter("delete");
          await page
            .getByRole("heading", { name: "Original removed" })
            .waitFor();
          await page.close();
          assert.deepEqual(errors, []);
          console.log(design, dark ? "dark" : "light", "passed");
        }
      }),
    );
  } finally {
    await b.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
