// Called only by the disposable connectivity fixture, against its loopback app.
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { chromium } from "playwright-core";
const [port, namespace, vm, marker] = process.argv.slice(2);
assert.match(port, /^\d+$/);
assert.match(vm, /^desk-connectivity-[a-f0-9]+$/);
const mac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN || (existsSync(mac) ? mac : undefined),
});
try {
  for (const mode of ["serial", "vnc"]) {
    const page = await browser.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.name));
    await page.goto(
      "http://127.0.0.1:" +
        port +
        "/console.html?" +
        new URLSearchParams({ namespace, vm, mode }),
    );
    for (let attempt = 0; attempt < 2; attempt++) {
      await page.waitForSelector('#status[data-state="live"]');
      if (mode === "serial") {
        await page.waitForFunction(
          (marker) =>
            document.querySelector(".xterm-rows")?.textContent.includes(marker),
          marker,
        );
      } else {
        await page.waitForFunction(() => {
          const c = document.querySelector("#screen canvas");
          return c && c.width > 1 && c.height > 1;
        });
        await page
          .getByRole("button", { name: "Display", exact: true })
          .click();
        const quality = page.locator("#quality");
        if (!attempt) await quality.fill("4");
        assert.equal(await quality.inputValue(), "4");
        await page.getByRole("button", { name: "Send Esc" }).click();
        if (await page.locator("#full").isVisible()) {
          await page.locator("#full").click();
          await page.waitForFunction(() => !!document.fullscreenElement);
          await page.keyboard.press("Control+Shift+Enter");
          await page.waitForFunction(() => !document.fullscreenElement);
        }
      }
      await page
        .getByRole("button", { name: "Disconnect", exact: true })
        .click();
      if (!attempt)
        await page.getByRole("button", { name: "Reconnect" }).click();
    }
    assert.deepEqual(errors, []);
    await page.close();
    console.log(
      "PASS browser",
      mode,
      "connect, disconnect and fresh reconnect",
    );
  }
} finally {
  await browser.close();
}
