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
      Array.from("ABC", async (design) => {
        for (const width of [320, 390, 1440]) {
          const page = await browser.newPage({
            viewport: { width, height: 844 },
          });
          page.setDefaultTimeout(5000);
          await page.goto("file://" + dir + "/" + design + "/index.html");
          const key = (value) => page.keyboard.press(value);
          async function tabTo(selector) {
            for (let i = 0; i < 38; i++) {
              if (
                await page.evaluate(
                  (q) => document.activeElement.matches(q),
                  selector,
                )
              )
                return;
              await key("Tab");
            }
            throw new Error(design + " " + width + " unreachable " + selector);
          }
          async function activate(action) {
            await tabTo('[data-do="' + action + '"]');
            await key("Enter");
          }
          async function find() {
            await key("/");
            await tabTo("#search");
            await page.keyboard.type("Jelly");
            await activate("pick:0");
          }
          if (design === "C") await activate("goal:0");
          else await find();
          if (design === "A") await activate("advance");
          await tabTo("#namespace");
          await key("m");
          await tabTo("#claim");
          await key("m");
          await activate("advance");
          if (design === "C") await find();
          await tabTo("#confirm");
          await page.keyboard.type("jellyfin");
          await key("Enter");
          await page.locator("[data-do=retry]").waitFor();
          await activate("retry");
          await page.locator("[data-do=open]").waitFor();
          await activate("open");
          await page.getByText("Welcome to Jellyfin").waitFor();
          await activate("inspect");
          await activate("return");
          assert.equal(
            await page.evaluate(() => document.activeElement.dataset.do),
            "pick:0",
          );
          assert.equal(await page.inputValue("#search"), "Jelly");
          console.log(design, width, "keyboard only passed");
          await page.close();
        }
      }),
    );
  } finally {
    await browser.close();
  }
})().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
