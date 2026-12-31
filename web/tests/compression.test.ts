import { test } from "node:test";
import assert from "node:assert/strict";
import { gzipSync, gunzipSync } from "node:zlib";
import { compressAsset } from "../scripts/compression.mjs";

test("large scripts retain the exact source bytes and never grow beyond ordinary gzip", async () => {
  const source = Buffer.from(Array.from({length: 6000}, (_, i) =>
    "export const value" + i + " = " + (i % 17) + ";\n").join(""));
  assert.ok(source.length >= 128 * 1024 && source.length < 256 * 1024);
  const encoded = await compressAsset("app-example.js", source);
  assert.deepEqual(gunzipSync(encoded), source);
  assert.ok(encoded.length < gzipSync(source, {level: 9}).length);
  assert.deepEqual(await compressAsset("app-example.js", source), encoded);
});

test("small scripts and styles retain ordinary gzip", async () => {
  for (const [name, source] of [["app.js", "export {}"], ["app.css", ".row{color:red}".repeat(2000)]]) {
    const bytes = Buffer.from(source);
    assert.deepEqual(await compressAsset(name, bytes), gzipSync(bytes, {level: 9}));
  }
});

test("shared stylesheets retain the source and cannot increase transfer size", async () => {
  const css = Buffer.from(Array.from({ length: 3000 }, (_, i) => ".row-" + i + "{color:var(--color-" + i % 8 + ")}").join(""));
  const result = await compressAsset("app.css", css);
  assert.deepEqual(gunzipSync(result), css);
  assert.ok(result.length <= gzipSync(css, { level: 9 }).length);
});
