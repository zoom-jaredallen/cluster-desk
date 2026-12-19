#!/bin/sh
# Stage only the reviewed controller bytes. No signing key, registry or cluster access.
set -eu
umask 077
inputs=${1:?Supply the offline chart and both image indexes}
dest=${2:?Supply a new staging directory}
reviewed=${3:?Supply the sha256 digest from the independent qualification record}
test "$#" = 3
test ! -e "$dest" || { echo "Staging directory already exists" >&2; exit 1; }
test "$(helm version --template '{{.Version}}')" = v3.19.0
scripts/marketplace/check-external-dns.sh "$inputs"
python3 - "$inputs" "$dest" "$reviewed" <<'PY'
import hashlib
import json
from pathlib import Path
import subprocess
import sys

import jsonschema

inputs, dest = map(Path, sys.argv[1:3])
payload = Path("internal/catalog/externaldns/package.json").read_bytes()
digest = hashlib.sha256(payload).hexdigest()
if "sha256:" + digest != sys.argv[3]:
    raise SystemExit("Package differs from the reviewed digest")
repeat = subprocess.check_output([sys.executable, "scripts/marketplace/external_dns.py", inputs])
if repeat != payload:
    raise SystemExit("Second render differs from the verified package")
package = json.loads(payload)
template = package["template"]
schema = json.loads(Path("api/application-template.schema.json").read_bytes())
jsonschema.validate(template, schema)
profiles = [p["id"] for p in template["spec"]["deployment"]["profiles"]]
if sorted(profiles) != ["cloudflare", "route53", "unifi"] or set(package["renders"]) != set(profiles):
    raise SystemExit("Unexpected ExternalDNS provider set")
# Write the original bytes including the final newline. Never copy package.sig.
dest.mkdir(mode=0o700)
(dest / "package.json").write_bytes(payload)
(dest / "SHA256SUMS").write_text(digest + "  package.json\n", encoding="ascii")
print(f"Staged unsigned ExternalDNS {template['metadata']['version']} sha256:{digest}")
PY
