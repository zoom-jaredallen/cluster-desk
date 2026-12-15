// This file runs in a job with signing access. Keep it dependency-free.
import { createPublicKey, sign, verify } from "node:crypto";
import assert from "node:assert/strict";

export const ids = ["cert-manager", "longhorn", "kubevirt", "cdi"];
export function releaseVersion(host, sequence) {
  assert.match(host, /^\d+\.\d+\.\d+-rc\.[1-9]\d*$/);
  assert.match(sequence, /^[1-9]\d*$/);
  return host + "." + sequence;
}
function bytes(value) {
  assert.equal(typeof value, "string");
  const b = Buffer.from(value, "base64");
  if (b.toString("base64") !== value)
    throw Error("Noncanonical package encoding");
  return b;
}
function validate(pkg) {
  assert.deepEqual(Object.keys(pkg).sort(), [
    "css",
    "host",
    "id",
    "js",
    "source",
    "version",
  ]);
  assert(ids.includes(pkg.id));
  assert.equal(pkg.host, 2);
  assert.match(pkg.source, /^[a-f0-9]{40}$/);
  assert.match(pkg.version, /^\d+\.\d+\.\d+-rc\.\d+\.\d+$/);
  const js = bytes(pkg.js),
    css = bytes(pkg.css);
  assert(js.length > 0 && js.length + css.length <= 1048576);
}
function message(data) {
  return Buffer.concat([Buffer.from("clusterdesk-workspace-v1\n"), data]);
}
export function signPackage(pkg, key, pin) {
  validate(pkg);
  const pub = createPublicKey(key);
  if (
    pub.asymmetricKeyType !== "ed25519" ||
    pub.export({ format: "jwk" }).x !== bytes(pin).toString("base64url")
  )
    throw Error("Publisher key mismatch");
  const data = Buffer.from(JSON.stringify(pkg));
  return (
    data.toString("base64") +
    "." +
    sign(null, message(data), key).toString("base64")
  );
}
export function verifyPackage(file, pin, id, version, source) {
  const parts = file.split(".");
  assert.equal(parts.length, 2);
  const raw = bytes(parts[0]);
  const pub = createPublicKey({
    format: "jwk",
    key: { kty: "OKP", crv: "Ed25519", x: bytes(pin).toString("base64url") },
  });
  assert(
    verify(null, message(raw), pub, bytes(parts[1])),
    "Invalid publisher signature",
  );
  const pkg = JSON.parse(raw);
  validate(pkg);
  assert.equal(pkg.id, id);
  assert.equal(pkg.version, version);
  assert.equal(pkg.source, source);
  return pkg;
}
