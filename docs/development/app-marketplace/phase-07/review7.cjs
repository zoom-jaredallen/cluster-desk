const { chromium } = require(
  process.cwd() + "/web/node_modules/playwright-core",
);
const assert = require("node:assert/strict");
const dir = process.cwd() + "/docs/development/app-marketplace/phase-07";
const axe = require.resolve("axe-core/axe.min.js");
(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_BIN,
    headless: true,
  });
  const issues = new Set();
  try {
    await Promise.all(
      [..."ABC"].map(async (v) => {
        const C = v === "C";
        for (const mode of ["light", "dark"]) {
          const p = await browser.newPage({
            viewport: { width: 1440, height: 900 },
            reducedMotion: "reduce",
          });
          p.setDefaultTimeout(4000);
          p.on("pageerror", (e) => issues.add(String(e)));
          p.on("request", (r) => {
            if (r.url().startsWith("http")) issues.add(r.url());
          });
          const act = (id) =>
            p.locator('[data-do="' + id + '"]:visible').first();
          const click = async (id) => act(id).click();
          const select = async (field, opt) => p.selectOption("#" + field, opt);
          async function check(step, save = true) {
            for (const w of [
              320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840,
              5120,
            ]) {
              await p.setViewportSize({
                width: w,
                height: w < 700 ? 844 : 900,
              });
              const excess = await p.evaluate(
                () => document.documentElement.scrollWidth - innerWidth,
              );
              if (excess)
                issues.add(v + " " + step + " " + w + " extra " + excess);
              if ([390, 1440].includes(w)) {
                if (process.env.RECORD && save && mode === "light")
                  await p.screenshot({
                    path:
                      dir + "/evidence/" + v + "-" + step + "-" + w + ".png",
                    fullPage: true,
                  });
                const list = await p.evaluate(async () =>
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
                  ).violations.map(
                    (x) =>
                      x.id +
                      " " +
                      x.nodes[0].target +
                      " " +
                      x.nodes[0].failureSummary.slice(-110),
                  ),
                );
                for (const x of list)
                  issues.add(v + " " + mode + " " + w + " " + step + " " + x);
              }
            }
            await p.setViewportSize({
              width: mode === "dark" ? 390 : 1440,
              height: 900,
            });
          }
          await p.goto("file://" + dir + "/" + v + "/index.html");
          await p.addScriptTag({ path: axe });
          if (mode === "dark") await click("theme");
          await check("discover");
          async function find() {
            await p.fill("#search", "nope-none");
            await p.getByText("No results", { exact: true }).waitFor();
            await p.keyboard.press("ControlOrMeta+a");
            await p.fill("#search", "Jelly");
            await click("pick:0");
            if (v === "A") await click("advance");
          }
          if (C) await click("goal:0");
          else await find();
          assert.equal(await p.inputValue("#namespace"),"jellyfin");
          await select("namespace", "media");
          assert(await act("advance").isDisabled());
          await check("missing");
          await select("claim", "settings");
          await select("access", "lan");
          assert(await act("advance").isDisabled());
          await select("access", "private");
          assert.equal(await p.inputValue("#claim"), "settings");
          await click("advance");
          if (C) await find();
          await check("review");
          assert.equal(await p.locator("#confirm").count(),0);
          await click("install");
          await act("retry").waitFor();
          await check("failed");
          await click("retry");
          await act("open").waitFor();
          await check("ready", false);
          await click("open");
          await p.getByText("Welcome to Jellyfin").waitFor();
          await click("inspect");
          await p.locator('main .tabs [data-do="view:History"]').click();
          await p.getByText("1 installation submitted").waitFor();
          await click("view:Apps");
          await click("open");
          await click("return");
          assert.equal(await p.inputValue("#search"), "Jelly");
          assert.equal(
            await p.evaluate(() => document.activeElement.dataset.do),
            "pick:0",
          );
          console.log(v, mode, "passed full path");
          await p.close();
        }
      }),
    );
  } finally {
    await browser.close();
    console.log([...issues].join("\n"));
    if (issues.size) process.exitCode = 1;
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
