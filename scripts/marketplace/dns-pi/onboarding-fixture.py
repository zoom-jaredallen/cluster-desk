"""Prepare the test-only Pi host and the matching local DNS responder.

Run from the repository root with a new private directory. Use the overlay
only with go test -tags dnspi -c. Never use it with a live Cluster Desk host.
"""
import json
import sys
from pathlib import Path

out = Path(sys.argv[1]).resolve()
out.mkdir(mode=0o700)
here = Path(__file__).resolve().parent
source = Path("internal/app/dns_lookup.go").resolve()
match = 'addr := net.JoinHostPort(ip, "53")'
override = (
    match
    + '; if b.Kind=="external" && (b.ID=="qaunifi"||b.ID=="qaaws"||b.ID=="qacf")'
    + ' && strings.HasSuffix(name,".desk.test"){addr="127.0.0.1:21444"}'
)
code = source.read_text()
fixture = (here / "fixture.py").read_text()
if code.count(match) != 1 or fixture.count("server.serve_forever()") != 1:
    raise SystemExit("Review the fixture and lookup paths before continuing")
copy = out / source.name
copy.write_text(code.replace(match, override))
(out / "overlay.json").write_text(json.dumps({"Replace": {str(source): str(copy)}}))
(out / "fixture.py").write_text(
    fixture.replace(
        "server.serve_forever()",
        (here / "onboarding-resolver.py.inc").read_text() + "\nserver.serve_forever()",
    )
)
