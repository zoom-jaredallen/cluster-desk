"""Report-only clone, complexity and import inventory. Run after building web/dist."""

import argparse
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[2]
GENERATED = {
    "api/client/generated.go", "internal/selfupdate/version.go", "sdk/typescript/contract.ts",
    "web/src/api/generated.ts", "web/src/workspace-bindings.ts", "web/src/workspace-vm-bindings.ts",
}
MODULES = (".", "integrations/mcp", "integrations/updater")
GO = {"deadcode": ("golang.org/x/tools", "v0.42.0"),
      "gocyclo": ("github.com/fzipp/gocyclo", "v0.6.0"),
      "gocognit": ("github.com/uudashr/gocognit", "v1.2.0")}
NODE = {"jscpd": "4.0.8", "@jscpd/tokenizer": "4.0.4", "typescript": "5.9.3"}


def run(*args, cwd=ROOT, data=None):
    return subprocess.check_output(args, cwd=cwd, text=True, input=data)


def check_versions(tools):
    for name, (module, version) in GO.items():
        fields = [line.split()[:3] for line in run("go", "version", "-m", tools / name).splitlines()]
        if ["mod", module, version] not in fields:
            raise ValueError(f"expected {module} {version}")
    for name, version in NODE.items():
        package = tools / "node_modules" / name / "package.json"
        if json.loads(package.read_text())["version"] != version:
            raise ValueError(f"expected {name} {version}")


def group(path):
    """Keep the RC99 review's source boundaries for supported parser formats."""
    name = path.as_posix()
    if (path.suffix not in {".go", ".ts", ".tsx", ".css", ".py", ".js", ".mjs"}
            or name in GENERATED or name.startswith(("docs/", ".impeccable/", ".codex/", "examples/"))
            or "testdata/" in name or "fixture" in name):
        return None
    if (name.startswith("web/tests/") or name.endswith("_test.go")
            or ".test." in name or path.name.startswith("test_")):
        return "tests"
    if (name.startswith(("scripts/", "web/scripts/", ".github/", "deploy/"))
            or path.name in {"generate.py", "build.py", "vite.config.ts", "vite.developer.config.ts"}
            or path.suffix == ".mjs"):
        return None
    return "production"


def prepare(tmp):
    # Include edits to tracked paths. Never scan ignored data or traverse symlinks.
    files = sorted(filter(None, run("git", "ls-files", "-z").split("\0")))
    digest = hashlib.sha256()
    counts, web = Counter(), {}
    for name in files:
        path = Path(name)
        kind = group(path)
        if not kind and name not in GENERATED:
            continue
        src = ROOT / name
        if src.is_symlink() or not src.is_file():
            raise ValueError(f"Expected regular tracked file {name}")
        if name.startswith("web/src/") and path.suffix in {".ts", ".tsx"}:
            web[name] = kind == "production"
        elif not kind:
            continue
        content = src.read_bytes()
        digest.update(name.encode() + b"\0" + hashlib.sha256(content).digest())
        counts[kind or "generatedGraphOnly"] += 1
        if kind:
            dest = tmp / kind / name
            dest.parent.mkdir(exist_ok=True, parents=True)
            dest.write_bytes(content)
    return {"sha256": digest.hexdigest(), "files": counts}, web


def clones(tmp, tools, kind):
    run("node", tools / "node_modules/jscpd/bin/jscpd", kind, "--min-lines", "6",
        "--min-tokens", "80", "--max-lines", "30000", "--max-size", "2mb",
        "--silent", "--reporters", "json", "--output", "results", cwd=tmp)
    result = tmp / "results/jscpd-report.json"
    entries = json.loads(result.read_text())["duplicates"]
    result.unlink()
    return entries


def go_scores(text):
    rows = []
    for row in text.splitlines():
        score, _, symbol, origin = row.split(maxsplit=3)
        path, line, _ = origin.rsplit(":", 2)
        rows.append([path.removeprefix("production/"), int(line), symbol, int(score)])
    return sorted(rows)


def local_imports(text):
    imports = {}
    for row in text.splitlines():
        package, *deps = row.split()
        imports[package] = deps
    return sorted(imports), sorted([a, b] for a in imports for b in imports[a] if b in imports)


def cyclic(edges):
    children = defaultdict(set)
    for src, dst in edges:
        children[src].add(dst)
    members = []
    for start in sorted(children):
        seen, todo = set(), list(children[start])
        while todo:
            node = todo.pop()
            if node == start:
                members.append(start)
                break
            if node not in seen:
                seen.add(node)
                todo.extend(children[node])
    return members


def report(tools, tmp):
    check_versions(tools)
    run("node", "scripts/quality/test_static.cjs", tools)
    run("./node_modules/.bin/tsc", "--noEmit", "--noUnusedLocals", "--noUnusedParameters", cwd=ROOT / "web")
    unused = {}
    for module in MODULES:
        packages = json.loads(run(tools / "deadcode", "-test", "-json", "./...", cwd=ROOT / module)) or []
        unused[module] = {p["Path"]: sorted(f["Name"] for f in p["Funcs"]) for p in packages}
    source, web = prepare(tmp)
    source.update(revision=run("git", "rev-parse", "HEAD").strip(),
                  trackedEdits=bool(run("git", "diff", "--name-only", "HEAD").strip()))
    matches = {kind: clones(tmp, tools, kind) for kind in ("production", "tests")}
    js = json.loads(run("node", Path(__file__).with_suffix(".cjs").resolve(), tools,
                        data=json.dumps({"web": web, "matches": matches})))
    scores = {name: go_scores(run(tools / name, "production", cwd=tmp)) for name in ("gocyclo", "gocognit")}
    scores["web"] = js["symbols"]
    # Root module only. Same build tags and architecture as the Go toolchain.
    tmpl = '{{if .Module}}{{if .Module.Main}}{{.ImportPath}} {{join .Imports " "}}{{end}}{{end}}'
    packages, imports = local_imports(run("go", "list", "-deps", "-f", tmpl, "./..."))
    edges = js["edges"]
    cycles = cyclic((a, b) for a, b, kind in edges if kind == "static")
    return {
        "tools": {**NODE, **{name: v for name, (_, v) in GO.items()},
                  "go": run("go", "version").strip(), "node": run("node", "-v").strip()},
        "source": source,
        "G1": {"unusedBindings": 0, "reviewOnly": unused},
        "G2": {"summary": {k: len(v) for k, v in matches.items()},
               "minLines": 6, "minTokens": 80, "matches": js["matches"]},
        "G3": {"summary": {k: {"functions": len(v), "over30": sum(r[3] > 30 for r in v),
                               "over50": sum(r[3] > 50 for r in v)} for k, v in scores.items()},
               "columns": ["file", "line", "symbol", "score"], "symbols": scores},
        "G8": {"summary": {"goPackages": len(packages), "goImports": len(imports),
                           "webFiles": len(web), "webEdges": Counter(e[2] for e in edges),
                           "cycleMembers": cycles},
               "goPackages": packages, "goImports": imports, "webImports": edges},
    }


def compact(report):
    summary = report.copy()
    for gate in ("G3", "G8"):
        summary[gate] = {"summary": report[gate]["summary"]}
    return summary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tools", type=Path, required=True, help="Directory of pinned analyzers")
    parser.add_argument("--summary", action="store_true", help="Omit individual symbols and edges")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as directory:
        result = report(args.tools.resolve(), Path(directory))
    print(json.dumps(compact(result) if args.summary else result, sort_keys=True, separators=(",", ":")))
