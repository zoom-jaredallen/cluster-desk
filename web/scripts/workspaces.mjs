import { releaseVersion } from "./workspace-codec.mjs";
import { build } from "vite";
import { createHash } from "node:crypto";
import { mkdir, writeFile, readFile } from "node:fs/promises";
import { resolve } from "node:path";
const version = JSON.parse(await readFile("package.json", "utf8")).version;
const globals = {
  "./resource-table": "ClusterDeskHost.table",
  "./use-data": "ClusterDeskHost.requests",
  "./model": "ClusterDeskHost.model",
  "./table-presentation": "ClusterDeskHost.presentation",
  "./vm-toolbar": "ClusterDeskHost.toolbar",
  "./vm-delete": "ClusterDeskHost.deletion",
  "./vm-operations": "ClusterDeskHost.operations",
  "./vm-route": "ClusterDeskHost.routes",
  "./vm-addresses": "ClusterDeskHost.addresses",

  "./vm-tasks": "ClusterDeskHost.tasks",
  "./catalog": "ClusterDeskHost.catalog",
  "./inventory-favourites": "ClusterDeskHost.favourites",
  react: "ClusterDeskHost.react",
  "react-dom": "ClusterDeskHost.dom",
  "react/jsx-runtime": "ClusterDeskHost.jsx",
  "./components": "ClusterDeskHost.components",
  "./access": "ClusterDeskHost.access",
  "./visited-resource": "ClusterDeskHost.visited",
  "./desk-profile": "ClusterDeskHost.profile",
  "./preference-key": "ClusterDeskHost.preferences",
};
const entries = {
  kubevirt: ["kubevirt-package", "VMWorkspace"],
  cdi: ["cdi-package", "UploadDrawer"],
  longhorn: ["longhorn", "Longhorn"],
  "cert-manager": ["certificates", "Certificates"],
};
export async function packages(only, sequence) {
  const label = sequence ? releaseVersion(version, sequence) : version;
  const assets = {},
    index = {};
  if (only && !Object.hasOwn(entries, only)) throw Error("Unknown workspace");
  for (const [id, [file, component]] of Object.entries(entries)) {
    if (only && only !== id) continue;
    const name = "ClusterDesk" + component;
    const result = await build({
      configFile: false,
      logLevel: "error",
      publicDir: false,
      build: {
        write: false,
        lib: {
          entry: resolve("src/" + file + ".tsx"),
          name,
          formats: ["iife"],
        },
        rolldownOptions: {
          external: Object.keys(globals),
          output: {
            globals: (id) => {
              const key = id.includes("/src/")
                ? "./" + id.split("/src/").pop()
                : id;
              if (!globals[key]) throw Error("Unknown host import " + id);
              return globals[key];
            },
            codeSplitting: false,
          },
        },
      },
    });
    const record = { id, name, component, version: label, host: 2 };
    for (const part of [result].flat().flatMap((x) => x.output)) {
      const ext = part.type === "chunk" ? "js" : "css";
      if (record[ext] || !part.fileName.endsWith("." + ext))
        throw Error("Unexpected workspace file " + part.fileName);
      // Make independent releases identifiable in browser source and diagnostics.
      const bytes =
        part.type === "chunk"
          ? (sequence ? "/*! Cluster Desk " + id + " " + label + " */\n" : "") +
            part.code
          : part.source;
      const hash = createHash("sha384").update(bytes).digest();
      const fileName =
        "workspaces/" +
        id +
        "/" +
        hash.toString("hex").slice(0, 24) +
        "." +
        ext;
      record[ext] = {
        path: "/" + fileName,
        integrity: "sha384-" + hash.toString("base64"),
        bytes: Buffer.byteLength(bytes),
      };
      assets[fileName] = bytes;
    }
    if (!record.js) throw Error("No workspace entry");
    assets["workspaces/" + id + "/manifest.json"] =
      JSON.stringify(record, null, 2) + "\n";
    index[id] = record;
  }
  return { assets, index };
}
export async function writePackages(dir, assets) {
  for (const [path, bytes] of Object.entries(assets)) {
    const output = resolve(dir, path);
    await mkdir(resolve(output, ".."), { recursive: true });
    await writeFile(output, bytes);
  }
}
if (process.argv[1] === resolve("scripts/workspaces.mjs")) {
  const { assets } = await packages(
    process.argv[2],
    process.env.WORKSPACE_RELEASE_SEQUENCE,
  );
  await writePackages("dist-packages", assets);
}
