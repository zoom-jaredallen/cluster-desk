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
    for (const d of "ABC") {
      const p = await browser.newPage({
        viewport: { width: 390, height: 844 },
        colorScheme: "dark",
      });
      p.setDefaultTimeout(2400);
      const at = (a) => p.locator('[data-act="' + a + '"]'),
        click = (a) => at(a).first().click(),
        has = (t) =>
          p
            .locator("main")
            .innerText()
            .then((v) => assert.ok(v.includes(t), t));
      await p.goto(pathToFileURL(__dirname + "/" + d + "/index.html").href);
      assert.ok((await p.locator(".actions .primary").boundingBox()).y < 805);
      if (d === "B") {
        await p.selectOption("#access", "LAN");
        await click("step3");
        await click("fix");
        await click("private");
      }
      if (d !== "C") await click("mode1");
      await click("expand");
      for (let i = 0; i < 11; i++) {
        await p.keyboard.press("Tab");
        assert.ok(
          await p.evaluate(
            () =>
              document.activeElement === document.body ||
              !!document.activeElement.closest(".large"),
          ),
        );
      }
      await p.keyboard.press("Escape");
      const t = p.locator("textarea"),
        yaml = await t.inputValue();
      await t.fill(yaml.replace("128Mi", "42Mi"));
      await has(
        "Line " + (yaml.split("\n").findIndex((l) => l.includes("128Mi")) + 1),
      );
      await click("tab1");
      if (d === "C")
        assert.ok(await p.locator("#guided").evaluate((x) => x.inert));
      await click("tab0");
      await t.fill(
        yaml
          .replace("128Mi", "256Mi")
          .replace("existingClaim: settings", "existingClaim: saved-data"),
      );
      await click("tab1");
      assert.match(await t.inputValue(), /memory: 256Mi/);
      await click("review");
      await click("file");
      await has("Grafana can change existing data");
      await has("256Mi");
      await p.close();
      console.log(d, "verified");
    }
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
