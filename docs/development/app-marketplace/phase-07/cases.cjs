const { chromium } = require(
  process.cwd() + "/web/node_modules/playwright-core",
);
const assert = require("node:assert/strict");
const dir = process.cwd() + "/docs/development/app-marketplace/phase-07";
(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_BIN,
    headless: true,
  });
  try {
    await Promise.all(
      Array.from("ABC", async (v) => {
        const C = v === "C";
        for (const w of [390, 1440, 2560]) {
          const p = await browser.newPage({
            viewport: { width: w, height: 844 },
            hasTouch: w === 390,
            deviceScaleFactor: w === 2560 ? 2 : 1,
          });
          p.setDefaultTimeout(2500);
          await p.goto("file://" + dir + "/" + v + "/index.html");
          const act = (id) =>
            p.locator('[data-do="' + id + '"]:visible').first();
          const click = (id) => (w === 390 ? act(id).tap() : act(id).click());
          const select = (id, x) => p.selectOption("#" + id, x);
          const text = () => p.locator("main").innerText();
          const start = async (scenario) => {
            await select("scenario", scenario);
            if (C) await click("goal:0");
            else {
              await p.keyboard.press("Tab");
              await p.keyboard.press("/");
              await p.fill("#search", "Jelly");
              await click("pick:0");
              if (v === "A") await click("advance");
            }
            await select("namespace", "media");
          };
          const ready = async () => {
            await select("claim", "settings");
            await click("advance");
            if (C) {
              await p.fill("#search", "Jelly");
              await click("pick:0");
            }
            await p.fill("#confirm", "Jellyfin");
            assert(await act("install").isDisabled());
            assert.match(await text(), /lowercase/);
            await p.fill("#confirm", "jellyfin");
          };
          await select("scenario", "offline");
          if (C) await click("browse");
          await p.fill("#search", "Jelly");
          assert.equal(await act("pick:0").count(), 0);
          await click("reload");
          assert.equal(await p.inputValue("#search"), "Jelly");
          await click("pick:0");
          if (v === "B" && w > 880) {
            await p.fill("#search", "Gitea");
            assert.match(await text(), /Selected draft/);
            await click("back");
            assert.equal(await act("pick:0").count(), 0);
          }
          for (const mode of ["denied", "conflict", "api"]) {
            await start(mode);
            if (mode !== "denied") await select("claim", "settings");
            assert(await act("advance").isDisabled());
            await click("cancel");
            assert.match(await text(), /cancelled/);
          }
          await start("failure");
          await select("claim", "library");
          assert(await act("advance").isDisabled());
          await select("access", "lan");
          if (v === "A") assert.match(await text(), /Home network unavailable/);
          await select("access", "private");
          await ready();
          if (C) {
            await p.keyboard.press("Escape");
            await click("clear");
            assert.equal(await act("pick:1").count(), 0);
            await click("pick:0");
            await click("back");
            await click("back");
            await select("namespace", "research");
            assert(await act("advance").isDisabled());
            assert(await p.locator('[data-do="task:review"]').isDisabled());
          } else {
            await p.keyboard.press("Escape");
            assert.equal(await p.inputValue("#claim"), "settings");
          }
          for (const mode of ["stale", "happy", "disconnected"]) {
            await start(mode);
            await ready();
            await p.keyboard.press("Enter");
            if (mode === "stale") {
              assert.match(await text(), /52ac/);
              await click("back");
              assert.equal(await p.inputValue("#claim"), "");
              assert(await act("advance").isDisabled());
              await ready();
              await p.keyboard.press("Enter");
            }
            if (mode === "disconnected") {
              await act("retry").waitFor();
              assert.equal(
                await p.evaluate(() => document.activeElement.id),
                "detail",
              );
              await click("retry");
            }
            await act("open").waitFor();
            assert.equal(
              await p.evaluate(() => document.activeElement.id),
              "detail",
            );
            assert.equal(
              await p.evaluate(
                () => document.documentElement.scrollWidth - innerWidth,
              ),
              0,
            );
          }
          console.log(v, w, "edge cases passed");
          await p.close();
        }
      }),
    );
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
