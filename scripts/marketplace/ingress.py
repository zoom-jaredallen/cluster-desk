"""Verify a reviewed, existing single-host cert-manager ingress. No route changes."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

from handoff import https_check, route
from resources import label
from render import unique


def expect(condition, message):
    if not condition:
        raise ValueError(message)


def verify(plan, get):
    keys = ("namespace", "ingress", "certificate", "service")
    expect(set(plan) == {*keys, "destination"}, "Check the four identities and the destination.")
    target = route(plan["destination"])
    host = target["host"]
    for key in keys:
        ref = plan[key]
        expect(set(ref) == {"name", "uid"} and label(ref["name"]) and isinstance(ref["uid"], str)
               and ref["uid"], "Check resource names and UIDs.")
    ns = plan["namespace"]["name"]

    def lookup(kind, key):
        ref = plan[key]
        obj = get(kind, ref["name"])
        meta = obj["metadata"]
        expect(meta["name"] == ref["name"] and meta["uid"] == ref["uid"]
               and not meta.get("deletionTimestamp") and (key == "namespace" or meta["namespace"] == ns),
               f"Review the current {key} identity.")
        return obj

    expect(lookup("namespace", "namespace")["status"]["phase"] == "Active", "Namespace is closing.")
    ingress = lookup("ingress.networking.k8s.io", "ingress")
    ips = {v.get("ip") for v in ingress.get("status", {}).get("loadBalancer", {}).get("ingress", [])}
    expect(ips == {target["ip"]}, "Check the ingress address.")
    spec = ingress["spec"]
    rules, tls = spec["rules"], spec["tls"]
    expect(len(rules) == len(tls) == 1 and rules[0]["host"] == host and tls[0]["hosts"] == [host]
           and not spec.get("defaultBackend"), "Review the host and TLS mapping.")
    paths = rules[0]["http"]["paths"]
    expect(len(paths) == 1 and paths[0]["path"] == "/" and paths[0]["pathType"] == "Prefix",
           "Review the application route.")
    backend = paths[0]["backend"]["service"]
    expect(backend["name"] == plan["service"]["name"], "Route points to another service.")
    svc = lookup("service", "service")
    expect(svc["spec"].get("type") == "ClusterIP" and svc["spec"].get("selector")
           and svc["spec"].get("clusterIP") not in (None, "", "None")
           and not svc["spec"].get("externalIPs"), "Verify a private application service.")
    ports = [v for v in svc["spec"]["ports"] if backend["port"] in
             ({"number": v["port"]}, {"name": v.get("name", "")}) and v.get("protocol", "TCP") == "TCP"]
    expect(len(ports) == 1, "Verify the service port.")
    cert = lookup("certificates.cert-manager.io", "certificate")
    expect(host in cert["spec"]["dnsNames"] and cert["spec"]["secretName"] == tls[0]["secretName"]
           and any(c["type"] == "Ready" and c["status"] == "True"
                   and c.get("observedGeneration") == cert["metadata"]["generation"]
                   for c in cert.get("status", {}).get("conditions", [])),
           "Verify certificate readiness and its TLS Secret reference.")
    lookup("namespace", "namespace")
    return target


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("--kubeconfig", required=True, type=Path)
    parser.add_argument("--context", required=True)
    parser.add_argument("--ca", type=Path)
    args = parser.parse_args()
    plan = json.loads(args.plan.read_bytes(), object_pairs_hook=unique)

    def get(kind, name):
        command = ["kubectl", "--kubeconfig=" + str(args.kubeconfig), "--context=" + args.context,
                   "--namespace=" + plan["namespace"]["name"], "--request-timeout=15s",
                   "get", kind, name, "-o", "json"]
        reply = subprocess.run(command, timeout=20, capture_output=True, check=True)
        return json.loads(reply.stdout)

    target = verify(plan, get)
    result = https_check(target, args.ca)
    expect(target == verify(plan, get), "Destination changed.")
    print(json.dumps(result))


if __name__ == "__main__":
    try:
        main()
    except ValueError as err:
        print(str(err) if type(err) is ValueError else "Invalid input.", file=sys.stderr)
        raise SystemExit(1)
    except (KeyError, IndexError, TypeError, OSError, subprocess.SubprocessError):
        raise SystemExit("Check the read permissions, review identities and verify private TLS.")
