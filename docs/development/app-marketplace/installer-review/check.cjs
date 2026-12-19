const { chromium } = require("../../../../web/node_modules/playwright-core");
const assert = require("node:assert/strict"),
  { pathToFileURL } = require("node:url");
(async () => {
  const browser = await chromium.launch({
    executablePath:
      process.env.CHROME ||
      "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  });
  try {
    for (const width of [1366, 375, 320])
      for (const d of "ABC") {
        const p = await browser.newPage({
          viewport: { width, height: width === 1366 ? 920 : 820 },
          colorScheme: width === 375 ? "dark" : "light",
        });
        const errors = [];
        p.on("pageerror", (e) => {
          console.log(e.message);
          errors.push(e.message);
        });
        p.setDefaultTimeout(3200);
        const at = (a) => p.locator('[data-act="' + a + '"]'),
          click = (a) => at(a).first().click(),
          has = (t) =>
            p
              .locator("main")
              .innerText()
              .then((v) => assert.ok(v.includes(t), t));
        async function snap(id) {
          await p.waitForTimeout(225);
          assert.ok(
            await p.evaluate(() => document.body.scrollWidth <= innerWidth),
            d + width + id,
          );
          if (width !== 320)
            await p.screenshot({
              path: __dirname + "/evidence/" + d + width + "-" + id + ".png",
              fullPage: d !== "C",
            });
        }
        await p.goto(pathToFileURL(__dirname + "/" + d + "/index.html").href);
        await snap("start");
        await click("theme");
        await click("theme");
        const field = async (i) => {
          if (d === "A") await click("edit" + i);
          if (d === "B") await click("step" + i);
        };
        await field(0);
        await p.selectOption("#access", "LAN");
        await click("private");
        await field(1);
        await p.selectOption("#secret", "saved-admin");
        await p.selectOption("#secret", "admin");
        await field(2);
        await p.selectOption("#storage", "longhorn");
        await p.selectOption("#storage", "ssd");
        await p.fill("#size", "12");
        await p.press("#size", "Tab");
        await field(3);
        await p.fill("#replicas", "2");
        await p.press("#replicas", "Tab");
        await has("SQLite requires");
        await click("one");
        if (d !== "C") await click("mode1");
        const text = p.locator("textarea");
        const yaml = await text.inputValue();
        assert.ok(yaml.includes("existingClaim: settings"));
        await text.fill(yaml + "rbac: true\n");
        await has("Line ");
        await click("tab1");
        assert.equal(await text.count(), 0);
        await click("tab0");
        await text.fill(
          yaml.replace("existingClaim: settings", "existingClaim: saved-data"),
        );
        await click("format");
        await click("expand");
        await p.keyboard.press("Escape");
        await snap("values");
        await click("tab1");
        assert.ok((await text.getAttribute("readonly")) !== null);
        assert.match(await text.inputValue(), /claimName: saved-data/);
        await click("tab2");
        await click("tab0");
        await click("review");
        await has("saved-data");
        await click("back");
        await click("restore");
        await click("accept");
        await click("review");
        await has("12 GiB on ssd");
        await click("file");
        assert.ok((await text.getAttribute("readonly")) !== null);
        await click("file");
        await p.check("#fail");
        await click("install");
        await at("check").waitFor();
        await click("check");
        await snap("failure");
        await click("retry");
        await click("inspect");
        await has("Running");
        await click("result");
        await click("connect");
        await has("Private tunnel");
        await click("reset");
        await click("cancel");
        await click("accept");
        await has("No cluster changes");
        assert.deepEqual(errors, []);
        await p.close();
        console.log(d, width, "OK");
      }
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
