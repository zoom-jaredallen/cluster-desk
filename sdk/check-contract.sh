#!/usr/bin/env bash
# Exercise TypeScript authoring against the real Go validator and projector.
set -euo pipefail
umask 077
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
if [ "$#" -eq 0 ]; then
  go build -o "$work/deskapp" ./cmd/deskapp
  set -- "$work/deskapp"
fi
node --experimental-strip-types --input-type=module - "$work" <<'JS'
import {writeFileSync} from "node:fs";
import {encode, requirements} from "./sdk/typescript/index.ts";
import {widgets} from "./sdk/typescript/example.ts";
const root = process.argv[2];
const [api] = requirements(widgets);
writeFileSync(root+"/app.json", encode(widgets));
writeFileSync(root+"/samples.json", JSON.stringify([{
  apiVersion:api.group+"/"+api.version, kind:api.kind,
  metadata:{name:"sample", namespace:"lab"},
  status:{phase:"Active",message:"unlisted"},
}]));
JS
"$1" check "$work/app.json"
"$1" preview "$work/app.json" "$work/samples.json" >"$work/result.json"
node --input-type=module - "$work/result.json" <<'JS'
import {readFileSync} from "node:fs";
import assert from "node:assert/strict";
const result=JSON.parse(readFileSync(process.argv[2],"utf8"));
assert.equal(result.module,"lab-widgets");
assert.equal(result.items.length,1);
assert.deepEqual(result.items[0].fields, {Phase:"Active"});
assert(!JSON.stringify(result).includes("unlisted"));
JS
