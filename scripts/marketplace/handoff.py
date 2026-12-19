"""Offline, suspended Flux proposal or explicit private HTTPS destination test.

No cluster writes, controller detachment, credential export or Git publication.
Supply operator-reviewed inputs only. The proposal cannot attest live ownership.
"""
import argparse
import http.client
import ipaddress
import json
from pathlib import Path
import re
import socket
import ssl

from render import digest, unique
from resources import check, label


def handoff(plan, chart, values):
    required = {"namespace", "release", "storageNamespace", "owner", "revision", "namespaceUID", "controllerUID",
                "archive", "manifest", "url", "source", "sourceUID", "account", "values", "valuesSecret",
                "valuesUID", "valuesKey", "driver", "claimUIDs"}
    check(set(plan) == required and plan["owner"] == "k3s" and plan["driver"] == "secret")
    ns, name = plan["namespace"], plan["release"]
    check(all(label(plan[k]) for k in ("namespace","release","account","source","valuesSecret"))
          and plan["account"] != "default" and ns == plan["storageNamespace"] and len(name) <= 53
          and type(plan["revision"]) is int and plan["revision"] > 0)
    check(all(re.fullmatch(r"[A-Za-z0-9-]{1,128}",plan[k]) for k in
              ("namespaceUID","controllerUID","valuesUID","sourceUID")))
    check(isinstance(plan["claimUIDs"],dict) and all(label(k) and re.fullmatch(r"[A-Za-z0-9-]{1,128}",v)
                                                    for k,v in plan["claimUIDs"].items()))
    check(0 < len(chart) <= 512*1024 and digest(chart) == plan["archive"]
          and 0 < len(values) <= 65536 and digest(values) == plan["values"]
          and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,252}", plan["valuesKey"])
          and re.fullmatch(r"sha256:[0-9a-f]{64}",plan["manifest"])
          and re.fullmatch(r"oci://[a-z0-9.-]+(?:/[a-z0-9][a-z0-9_.-]*)+", plan["url"]))
    release = dict(apiVersion="helm.toolkit.fluxcd.io/v2", kind="HelmRelease",
                   metadata=dict(name=name, namespace=ns),
                   spec=dict(suspend=True, releaseName=name, storageNamespace=ns, targetNamespace=ns,
                             serviceAccountName=plan["account"], interval="15m",
                             chartRef=dict(kind="OCIRepository", name=plan["source"]),
                             valuesFrom=[dict(kind="Secret", name=plan["valuesSecret"], valuesKey=plan["valuesKey"])],
                             install=dict(createNamespace=False, disableHooks=True, crds="Skip"),
                             upgrade=dict(disableHooks=True, crds="Skip"), test=dict(enable=False)))
    return dict(cutoverAllowed=False, review=plan, release=release)


def route(spec):
    check(set(spec) == {"host","ip","path","expectedStatus"})
    host = spec["host"]
    addr = ipaddress.ip_address(spec["ip"])
    check(isinstance(host,str) and len(host) <= 253 and "." in host and all(label(part) for part in host.split("."))
          and not host.split(".")[-1].isdigit() and re.fullmatch(r"/[a-zA-Z0-9_./-]*",spec["path"])
          and "//" not in spec["path"] and ".." not in spec["path"] and len(spec["path"]) <= 512
          and type(spec["expectedStatus"]) is int and 200 <= spec["expectedStatus"] < 300
          and any(addr in ipaddress.ip_network(net) for net in ("10.0.0.0/8","172.16.0.0/12","192.168.0.0/16","fc00::/7")))
    return spec


def https_check(spec, ca):
    host, ip = spec["host"], spec["ip"]
    addresses = {ipaddress.ip_address(entry[4][0]) for entry in socket.getaddrinfo(host,443,type=socket.SOCK_STREAM)}
    check(addresses == {ipaddress.ip_address(ip)})
    context = ssl.create_default_context(cafile=ca)
    # Connect to the approved IP after resolution. Verify SNI and hostname.
    with socket.create_connection((ip,443),timeout=5) as sock:
        with context.wrap_socket(sock,server_hostname=host) as tls:
            tls.sendall(f"GET {spec['path']} HTTP/1.1\r\nHost: {host}\r\nConnection: close\r\n\r\n".encode("ascii"))
            with http.client.HTTPResponse(tls) as response:
                response.begin()
                if response.status in (401, 403):
                    raise ValueError("Access requires authentication. Verify Open in an authorized browser.")
                if response.status != spec["expectedStatus"]:
                    raise ValueError("Unexpected HTTPS response. Check the backend and its endpoints.")
    return {"dns":"matched","tls":"verified","status":spec["expectedStatus"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="mode", required=True)
    export = commands.add_parser("propose")
    for field in ("plan", "chart", "values"):
        export.add_argument(field, type=Path)
    probe = commands.add_parser("verify-lan")
    probe.add_argument("plan",type=Path)
    probe.add_argument("--ca",type=Path)
    args = parser.parse_args()
    spec = json.loads(args.plan.read_bytes(), object_pairs_hook=unique)
    if args.mode == "propose":
        return handoff(spec, args.chart.read_bytes(), args.values.read_bytes())
    return https_check(route(spec), args.ca)


if __name__ == "__main__":
    try:
        print(json.dumps(main(),indent=2))
    except ValueError as error:
        raise SystemExit(str(error) if type(error) is ValueError else "Invalid review input.")
    except (KeyError, TypeError, OSError, http.client.HTTPException):
        raise SystemExit("Review failed. Verify the approved inputs and private destination.")
