import { test, beforeEach, after } from "node:test";
import { base, startBrowser, stopBrowser } from "./fixtures/runtime.mjs";
import { fixture } from "./fixtures/inventory.mjs";
import { discoverSuites } from "./fixtures/discovery.mjs";

const directory = new URL("./offline/", import.meta.url);
const suites = await discoverSuites(directory, process.env.DESK_BROWSER_SEED);
// Finish loading before registering hooks and cases synchronously. Import
// completion order must not affect test order or start a second lifecycle.
const modules = await Promise.all(suites.map(name => import(new URL(name, directory))));
let startup;
beforeEach(() => startup ??= startBrowser());
after(stopBrowser);
for (const { default: register } of modules) register();

if (process.env.DESK_BROWSER_SOCKET) {
  test("Isolated signed Marketplace install", async (t) => {
    const { nativeInstall } = await import("./market-native.mjs");
    const { page } = await fixture(t);
    await nativeInstall(page, base);
  });
}
