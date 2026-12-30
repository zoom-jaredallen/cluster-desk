// Use the pinned analysis parser, never the application's TypeScript compiler.
const fs = require("node:fs");
const path = require("node:path");
const { createHash } = require("node:crypto");
const modules = path.join(process.argv[2], "node_modules");
const ts = require(path.join(modules, "typescript"));
const { tokenize } = require(path.join(modules, "@jscpd/tokenizer"));
const { web, matches } = JSON.parse(fs.readFileSync(0, "utf8"));

function fingerprint({ firstFile, secondFile, format, fragment }) {
  // File order and line numbers are diagnostics, not part of the clone identity.
  const sites = [firstFile, secondFile].map(({ name, start }) => [
    name.slice(name.indexOf("/") + 1), start,
  ]).sort();
  const tokens = tokenize(fragment, format)
    .filter(({ type }) => type !== "empty" && type !== "new_line")
    .map(({ type, value }) => [type, value]);
  const key = [format, sites.map(([file]) => file), tokens];
  return { sites, sha256: createHash("sha256").update(JSON.stringify(key)).digest("hex") };
}

for (const group of Object.keys(matches)) {
  matches[group] = matches[group].map(fingerprint).sort((a, b) =>
    a.sha256.localeCompare(b.sha256));
}

const symbols = [], edges = [];
function recordImport(file, node) {
  const dynamic = ts.isCallExpression(node);
  const spec = dynamic ? node.arguments[0] : node.moduleSpecifier;
  if (!spec || !ts.isStringLiteralLike(spec) || !spec.text.startsWith(".")) return;

  const base = path.posix.join(path.posix.dirname(file), spec.text).replace(/\.[jt]sx?$/, "");
  const target = [base + ".tsx", base + ".ts", base + "/index.ts", base + "/index.tsx"]
    .find(name => Object.hasOwn(web, name));
  if (!target) return; // e.g. CSS and raw asset references

  const clause = node.importClause;
  const named = clause?.namedBindings?.elements ?? node.exportClause?.elements;
  const typeOnly = node.isTypeOnly || clause?.isTypeOnly ||
    (!clause?.name && named?.length && named.every(e => e.isTypeOnly));
  edges.push([file, target, dynamic ? "dynamic" : typeOnly ? "type" : "static"]);
}

// One plus control and logical branches. Nested callbacks have their own score.
function complexity(body) {
  let score = 1;
  function walk(node) {
    if (ts.isFunctionLike(node)) return;
    if (ts.isIfStatement(node) || ts.isIterationStatement(node, false) ||
        ts.isCatchClause(node) || ts.isConditionalExpression(node) ||
        ts.isCaseClause(node) || (ts.isBinaryExpression(node) &&
        ["&&", "||", "??"].includes(node.operatorToken.getText()))) score++;
    ts.forEachChild(node, walk);
  }
  walk(body);
  return score;
}

for (const [file, production] of Object.entries(web)) {
  const tree = ts.createSourceFile(file, fs.readFileSync(file, "utf8"), ts.ScriptTarget.Latest, true);
  if (tree.parseDiagnostics.length) throw new Error("Unable to parse " + file);
  function visit(node) {
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node) ||
        (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword))
      recordImport(file, node);
    if (production && ts.isFunctionLike(node) && node.body) {
      const { line, character } = tree.getLineAndCharacterOfPosition(node.getStart());
      const name = node.name?.getText() ?? node.parent.name?.getText() ?? "<anonymous@" + (character + 1) + ">";
      symbols.push([file, line + 1, name, complexity(node.body)]);
    }
    ts.forEachChild(node, visit);
  }
  visit(tree);
}
process.stdout.write(JSON.stringify({ matches, edges, symbols }));
