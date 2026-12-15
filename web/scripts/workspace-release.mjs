// Never import build code into this script. Treat build outputs as data.
import {
  readFileSync,
  writeFileSync,
  mkdirSync,
  lstatSync,
  readdirSync,
} from "node:fs";
import { createHash, createPrivateKey } from "node:crypto";
import assert from "node:assert/strict";
import {
  ids,
  signPackage,
  verifyPackage,
  releaseVersion,
} from "./workspace-codec.mjs";
const [command, sequence, source] = process.argv.slice(2);
const version = releaseVersion(
  JSON.parse(readFileSync("package.json")).version,
  sequence,
);
const pin = readFileSync("workspace-publisher.pub", "utf8").trim();
const sha = (b) => createHash("sha256").update(b).digest("hex");
const publisher = sha(Buffer.from(pin, "base64"));
assert.match(source, /^[0-9a-f]{40}$/);
if (command === "version") {
  console.log(version);
  process.exit(0);
}
assert(["sign", "verify"].includes(command));
const signing = command === "sign";
const key = signing
  ? createPrivateKey(process.env.WORKSPACE_SIGNING_KEY)
  : null;
if (signing) mkdirSync("signed");
function read(path) {
  const info = lstatSync(path);
  assert(info.isFile() && info.size <= 2 * 1024 * 1024);
  return readFileSync(path);
}
const packages = [];
for (const id of ids) {
  const file = id + ".desk";
  if (signing) {
    const manifest = JSON.parse(
      read("dist-packages/workspaces/" + id + "/manifest.json"),
    );
    assert.equal(manifest.id, id);
    assert.equal(manifest.host, 2);
    assert.equal(manifest.version, version);
    const load = (ext) => {
      const ref = manifest[ext];
      if (!ref && ext === "css") return "";
      const digest = Buffer.from(ref.integrity.slice(7), "base64").toString(
        "hex",
      );
      const path = "workspaces/" + id + "/" + digest.slice(0, 24) + "." + ext;
      assert.equal(ref.path, "/" + path);
      const b = read("dist-packages/" + path);
      assert.equal(b.length, ref.bytes);
      assert.equal(
        "sha384-" + createHash("sha384").update(b).digest("base64"),
        ref.integrity,
      );
      return b.toString("base64");
    };
    const bundle = signPackage(
      { id, host: 2, version, source, js: load("js"), css: load("css") },
      key,
      pin,
    );
    writeFileSync("signed/" + file, bundle, { flag: "wx" });
  }
  const data = read("signed/" + file);
  const pkg = verifyPackage(data.toString(), pin, id, version, source);
  packages.push({
    id,
    file,
    sha256: sha(data),
    script: createHash("sha384")
      .update(Buffer.from(pkg.js, "base64"))
      .digest("hex"),
  });
}
const index =
  JSON.stringify({ version, host: 2, source, publisher, packages }, null, 2) +
  "\n";
if (signing) writeFileSync("signed/index.json", index, { flag: "wx" });
assert.equal(read("signed/index.json").toString(), index);
assert.equal(readdirSync("signed").length, ids.length + 1);
console.log(
  "Verified " +
    packages.length +
    " packages at " +
    version +
    " with publisher " +
    publisher,
);
