// Run under the managed Node runtime with the same tools directory as static.py.
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "static-check-"));
try {
  const fixture = `
    import { a } from "./a";
    import type { B } from "./b";
    export { type C } from "./c";
    const run = () => import("./d");
    function parent(x) {
      if (x && x.y) return () => x.y ? 1 : 0;
    }
  `;
  const web = { "sample.ts": true, "a.ts": false, "b.ts": false, "c.ts": false, "d.ts": false };
  for (const [name, root] of Object.entries(web))
    fs.writeFileSync(path.join(cwd, name), root ? fixture : "function generated() {}");

  const first = { name: "tests/one.ts", start: 10 };
  const second = { name: "tests/two.ts", start: 15 };
  const clone = (fragment, firstFile = first, secondFile = second) =>
    ({ fragment, format: "typescript", firstFile, secondFile });
  const matches = {
    original: [clone("const hidden = 1;")],
    shifted: [clone("const hidden=\n1;", second, { ...first, start: 45 })],
    changed: [clone("const hidden = 2;")],
    moved: [clone("const hidden = 1;", { name: "tests/three.ts", start: 10 })],
  };
  const result = execFileSync(process.execPath, [
    path.join(__dirname, "static.cjs"), path.resolve(process.argv[2]),
  ], { cwd, input: JSON.stringify({ web, matches }), encoding: "utf8" });
  assert(!result.includes("hidden"));
  const report = JSON.parse(result);
  assert.deepEqual(report.edges.map(row => row[2]), ["static", "type", "type", "dynamic"]);
  assert.deepEqual(report.symbols.map(row => row[3]), [1, 3, 2]);
  const fingerprint = key => report.matches[key][0].sha256;
  assert.equal(fingerprint("original"), fingerprint("shifted"));
  assert.notEqual(fingerprint("original"), fingerprint("changed"));
  assert.notEqual(fingerprint("original"), fingerprint("moved"));
} finally {
  fs.rmSync(cwd, { recursive: true });
}
