import test from "node:test";
import assert from "node:assert/strict";
import { generateKeyPairSync } from "node:crypto";
import { readFileSync } from "node:fs";
import {
  signPackage,
  verifyPackage,
  releaseVersion,
} from "../scripts/workspace-codec.mjs";

const { privateKey, publicKey } = generateKeyPairSync("ed25519");
const pin = Buffer.from(
  publicKey.export({ format: "jwk" }).x!,
  "base64url",
).toString("base64");
const pkg = {
  id: "longhorn",
  host: 2,
  version: "1.5.0-rc.53.1",
  js: "YQ==",
  css: "",
  source: "f".repeat(40),
};
test("publisher signs exact host bytes and binds the package, version and revision", () => {
  const file = signPackage(pkg, privateKey, pin);
  assert.deepEqual(
    verifyPackage(file, pin, pkg.id, pkg.version, pkg.source),
    pkg,
  );
  const altered = file.replace(/^./, "A");
  for (const args of [
    [altered, pin, pkg.id, pkg.version, pkg.source],
    [file, pin, "cdi", pkg.version, pkg.source],
    [file, pin, pkg.id, "1.5.1", pkg.source],
    [file, pin, pkg.id, pkg.version, "a".repeat(40)],
    [file + "!", pin, pkg.id, pkg.version, pkg.source],
  ]) {
    assert.throws(() => verifyPackage(...args));
  }
  const official = readFileSync(
    new URL("../workspace-publisher.pub", import.meta.url),
    "utf8",
  ).trim();
  assert.throws(() => signPackage(pkg, privateKey, official));
  assert.throws(() =>
    verifyPackage(file, official, pkg.id, pkg.version, pkg.source),
  );
});
test("rejects incompatible, invalid and oversize packages", () => {
  for (const patch of [
    { host: 1 },
    { id: "../cdi" },
    { version: "latest" },
    { js: "" },
    { css: "!" },
    { js: Buffer.alloc(1048577).toString("base64") },
  ]) {
    assert.throws(() => signPackage({ ...pkg, ...patch }, privateKey, pin));
  }
  assert.equal(releaseVersion("1.5.0-rc.53", "7"), "1.5.0-rc.53.7");
  for (const n of ["0", "01", "-2", "1/2"])
    assert.throws(() => releaseVersion("1.5.0-rc.53", n));
});
