"""Create retained namespace inputs before signing an exact K3s qualification request.

The default operation prints the plan, without generating or reading any credentials.
--create is create-only. A collision stops the run. Never replace or adopt existing data.
"""
import argparse
import base64
import json
import re
import secrets
import subprocess
from pathlib import Path

from render import unique


def check(ok):
    if not ok:
        raise ValueError("invalid retained resource specification or changed identity")


def label(value):
    return isinstance(value, str) and re.fullmatch(r"[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?", value)


def plan(spec):
    check(set(spec) == {"namespace", "namespaceUID", "resources"} and label(spec["namespace"])
          and spec["namespace"] != "default" and not spec["namespace"].startswith("kube-")
          and isinstance(spec["namespaceUID"], str) and spec["namespaceUID"]
          and isinstance(spec["resources"], dict) and 0 < len(spec["resources"]) <= 32)
    output, seen = {}, set()
    for field, r in spec["resources"].items():
        kind, name = r["kind"], r["name"]
        check(label(name) and label(field) and (kind, name) not in seen)
        seen.add((kind, name))
        item = dict(apiVersion="v1",kind=kind,metadata=dict(namespace=spec["namespace"], name=name))
        if kind == "PersistentVolumeClaim":
            check(set(r) == {"kind", "name", "storageClass", "classUID", "size"}
                  and label(r["storageClass"]) and isinstance(r["classUID"], str) and r["classUID"]
                  and re.fullmatch(r"[1-9][0-9]{0,3}(Mi|Gi)", r["size"]))
            item.update(spec=dict(storageClassName=r["storageClass"], accessModes=["ReadWriteOnce"],
                                  volumeMode="Filesystem", resources={"requests":{"storage":r["size"]}}))
        elif kind == "Secret":
            keys = r["keys"]
            check(set(r) == {"kind", "name", "keys"} and isinstance(keys, list) and 0 < len(keys) <= 32
                  and len(set(keys)) == len(keys) and all(re.fullmatch(r"[A-Za-z0-9_-][A-Za-z0-9_.-]{0,126}", k)
                                                          for k in keys))
            item.update(type="Opaque",immutable=True)
        else:
            check(kind == "ServiceAccount" and field == "service-account" and name != "default"
                  and set(r) == {"kind", "name"})
            item.update(automountServiceAccountToken=False)
        output[field] = item
    return output


def provision(spec, api):
    items = plan(spec)
    ns = spec["namespace"]
    result = {"attachments":{}, "claimUIDs":{}, "delayedClaims":{}}
    def verify_namespace():
        current = api("Namespace", ns)
        check(current["metadata"]["uid"] == spec["namespaceUID"]
              and not current["metadata"].get("deletionTimestamp") and current["status"]["phase"] == "Active")
    verify_namespace()
    for field, obj in items.items():
        r = spec["resources"][field]
        if obj["kind"] == "PersistentVolumeClaim":
            sc = api("StorageClass", r["storageClass"])
            check(sc["metadata"]["uid"] == r["classUID"] and not sc["metadata"].get("deletionTimestamp")
                  and sc["provisioner"] != "kubernetes.io/no-provisioner")
            if sc.get("volumeBindingMode") == "WaitForFirstConsumer":
                check(not sc.get("allowedTopologies"))
                result["delayedClaims"][field] = {"class":r["storageClass"], "classUID":r["classUID"],
                                                   "provisioner":sc["provisioner"]}
    for field, obj in items.items():
        verify_namespace()
        kind, name = obj["kind"], obj["metadata"]["name"]
        keys = spec["resources"][field].get("keys", [])
        if kind == "Secret":
            obj["data"] = {k:base64.b64encode(secrets.token_urlsafe(32).encode()).decode() for k in keys}
        got = api(kind, name, obj)
        m = got["metadata"]
        check(got["kind"] == kind and m["name"] == name and m["namespace"] == ns and m["uid"]
              and m["resourceVersion"] and not m.get("ownerReferences") and not m.get("deletionTimestamp"))
        if kind == "PersistentVolumeClaim":
            check(all(got["spec"].get(k) == v for k, v in obj["spec"].items() if k != "resources"))
            result["claimUIDs"][field] = m["uid"]
        else:
            if kind == "Secret":
                check(got.get("immutable") is True and got["type"] == "Opaque" and got["data"] == obj["data"])
            else:
                check(got["automountServiceAccountToken"] is False and not got.get("imagePullSecrets"))
            result["attachments"][field] = dict(kind=kind, name=name, keys=keys, uid=m["uid"],
                                                  resourceVersion=m["resourceVersion"])
    verify_namespace()
    return {k:v for k,v in result.items() if v}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("spec", type=Path)
    parser.add_argument("--create", action="store_true")
    parser.add_argument("--context")
    parser.add_argument("--kubeconfig", type=Path)
    args = parser.parse_args()
    spec = json.loads(args.spec.read_bytes(), object_pairs_hook=unique)
    if not args.create:
        return plan(spec)
    check(args.context and args.kubeconfig and args.kubeconfig.is_file())
    def api(kind, name, obj=None):
        cmd = ["kubectl", "--kubeconfig="+str(args.kubeconfig), "--context="+args.context,
               "--namespace="+spec["namespace"], "--request-timeout=20s", "-o", "json"]
        cmd.extend(["get", kind, name] if obj is None else ["create", "-f", "-"])
        data = subprocess.run(cmd, input=json.dumps(obj).encode() if obj else b"", capture_output=True,
                              timeout=35, check=True)
        return json.loads(data.stdout)
    return provision(spec, api)


if __name__ == "__main__":
    try:
        print(json.dumps(main(),indent=2))
    except (KeyError, TypeError, ValueError, OSError, subprocess.SubprocessError):
        raise SystemExit("Stopped. Check input, identities and permissions. Inspect any created resources before retrying.")
