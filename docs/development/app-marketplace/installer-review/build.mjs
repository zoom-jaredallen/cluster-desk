// Rebuild the offline parser from the project's locked dependencies.
import { rolldown } from "../../../../web/node_modules/rolldown/dist/index.mjs";
import { readFile, writeFile } from "node:fs/promises";
const yaml = "../../../../web/node_modules/yaml/";
const bundle = await rolldown({ input: "parser.mjs", platform: "browser" });
await bundle.write({
  file: "parser.js",
  format: "iife",
  name: "YAML",
  minify: true,
  banner: "/*\n" + (await readFile(yaml + "LICENSE", "utf8")) + "*/",
});
await bundle.close();
const icons =
  await import("../../../../web/node_modules/lucide-react/dist/cjs/lucide-react.js");
const names = [
  "AppWindow",
  "Moon",
  "Sun",
  "RotateCcw",
  "Server",
  "LockKeyhole",
  "HardDrive",
  "Layers",
  "ArrowLeft",
  "ArrowRight",
  "Globe",
  "Copy",
  "Maximize2",
  "Minimize2",
  "Search",
  "Check",
  "CodeXml",
  "TriangleAlert",
  "Info",
  "CircleCheck",
  "Cloud",
  "Undo2",
];
const strokes = Object.fromEntries(
  names.map((name) => [
    name,
    icons[name]
      .render({})
      .props.icon.node.map(
        ([tag, { key, ...attrs }]) =>
          "<" +
          tag +
          " " +
          Object.entries(attrs)
            .map(([k, v]) => k + '="' + v + '"')
            .join(" ") +
          "/>",
      )
      .join(""),
  ]),
);
await writeFile(
  "icons.js",
  "const strokes = " + JSON.stringify(strokes, null, 2) + ";\n",
);
