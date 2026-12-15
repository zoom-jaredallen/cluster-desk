// Keep publisher private keys off the Cluster Desk server.
import {
  createPrivateKey,
  createPublicKey,
  createHash,
  sign,
} from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";
import { packages } from "./workspaces.mjs";

const [id, version, pem, output] = process.argv.slice(2);
if (!id || !version || !pem || !output)
  throw Error(
    "Expected workspace ID, semantic version, Ed25519 PEM file and output path",
  );
const key = createPrivateKey(await readFile(pem));
if (key.asymmetricKeyType !== "ed25519") throw Error("Use an Ed25519 key");
const { assets, index } = await packages(id);
const { js, css, host } = index[id];
const encode = (asset) =>
  asset ? Buffer.from(assets[asset.path.slice(1)]).toString("base64") : "";
if (js.bytes + (css?.bytes ?? 0) > 1048576)
  throw Error("Workspace exceeds 1 MiB");
const data = Buffer.from(
  JSON.stringify({ id, version, host, js: encode(js), css: encode(css) }),
);
const signature = sign(
  null,
  Buffer.concat([Buffer.from("clusterdesk-workspace-v1\n"), data]),
  key,
);
await writeFile(
  output,
  data.toString("base64") + "." + signature.toString("base64"),
  { flag: "wx" },
);
const pub = Buffer.from(
  createPublicKey(key).export({ format: "jwk" }).x,
  "base64url",
);
console.log("CLUSTERDESK_WORKSPACE_KEY=" + pub.toString("base64"));
console.log(
  "Publisher SHA-256",
  createHash("sha256").update(pub).digest("hex"),
);
