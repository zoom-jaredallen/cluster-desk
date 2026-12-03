import test from "node:test";
import assert from "node:assert/strict";
import {
  defaults,
  settings,
  save,
  gateway,
} from "../src/connection-settings.ts";
test("console preferences preserve zero and reject invalid levels", () => {
  let value = "{}";
  Object.defineProperty(globalThis, "localStorage", {
    configurable: true,
    value: {
      getItem: () => value,
      setItem: (_: string, s: string) => {
        value = s;
      },
    },
  });
  save({ quality: 0, compression: 9, scale: false });
  assert.deepEqual(settings(), { quality: 0, compression: 9, scale: false });
  value = '{"quality":10,"compression":1.5,"scale":"false"}';
  assert.deepEqual(settings(), defaults);
  value = "{";
  assert.deepEqual(settings(), defaults);
});
test("only public HTTPS web client links are offered", () => {
  assert.equal(
    gateway("https://desk.example/#/client/demo")?.hostname,
    "desk.example",
  );
  for (const value of [
    "javascript:void(0)",
    "http://example.org",
    "https://user@example.org",
    "https://example.org/?x=y",
    "bad",
  ])
    assert.equal(gateway(value), undefined);
});
