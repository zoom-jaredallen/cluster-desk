import assert from "node:assert/strict";

export const checkViewport = async page => {
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1);
  assert.ok(await fits(), "page fits a 390px viewport");
  // At 200% desktop zoom a 1280 × 900 window has 640 × 450 CSS pixels.
  // Use viewport metrics so media queries follow the effective width.
  const original = page.viewportSize();
  const session = await page.context().newCDPSession(page);
  try {
    await session.send("Emulation.setDeviceMetricsOverride", {
      width:640, height:450, deviceScaleFactor:2, mobile:false,
    });
    await page.waitForFunction(() => innerWidth === 640 && devicePixelRatio === 2);
    assert.ok(await fits(), "page fits at 200% desktop zoom equivalent");
  } finally {
    await session.send("Emulation.clearDeviceMetricsOverride");
    await session.detach();
    // CDP resets the real viewport to desktop. Playwright still caches the
    // phone size, so force a change before restoring the caller's viewport.
    await page.setViewportSize({ ...original, width: original.width + 1 });
    await page.setViewportSize(original);
    await page.waitForFunction(size =>
      innerWidth === size.width && innerHeight === size.height, original);
  }
};
