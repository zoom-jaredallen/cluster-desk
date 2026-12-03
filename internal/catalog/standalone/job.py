#!/usr/bin/env python3
"""Render a bounded cert-manager server dry-run Job with read-only RBAC."""
import argparse
import base64
import hashlib
import ipaddress
import json
from pathlib import Path
import subprocess
import tempfile


CHART = "cert-manager-v1.21.3.tgz"
IMAGE = "docker.io/alpine/helm@sha256:aef9b56f64e866207d9591d0abd8f6d767b36aadd12edf68f8a719716d9d29c9"
CHART_HASH = "9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17"
KEY_HASH = "3c150100c94f127dc92acbc5d71dc6417cd87b726fc542ea5e15e8f98653284c"
VALUES_HASH = "7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2"
NAME = "clusterdesk-cert-manager-preview"
NS = "clusterdesk-installer"
LABEL = {"app.kubernetes.io/name": NAME}


def checked(path, digest):
    if path.stat().st_size > 512 * 1024:
        raise ValueError(f"oversized input: {path.name}")
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != digest:
        raise ValueError(f"unexpected digest: {path.name}")
    return data


def resource(api, kind, name, namespace=None, **fields):
    metadata = {"name": name, "labels": LABEL}
    if namespace:
        metadata["namespace"] = namespace
    return dict(apiVersion=api, kind=kind, metadata=metadata, **fields)


def plan(directory, keyring, api_ip, port, actor, helm):
    address = ipaddress.ip_address(api_ip)
    if not 1 <= port <= 65535:
        raise ValueError("API port must be between 1 and 65535")
    if not actor.strip() or len(actor) > 128:
        raise ValueError("supply a short non-secret operator identifier")
    values = Path(__file__).resolve().parent.parent / "curated" / "values.json"
    files = {CHART: checked(directory / CHART, CHART_HASH),
             "values.json": checked(values, VALUES_HASH), "keyring.gpg": checked(keyring, KEY_HASH)}
    provenance = directory / (CHART + ".prov")
    if provenance.stat().st_size > 16384:
        raise ValueError("oversized chart provenance")
    files[CHART + ".prov"] = provenance.read_bytes()
    # Verify the same immutable bytes that the Job will mount.
    with tempfile.TemporaryDirectory() as copy:
        for name, data in files.items():
            (Path(copy) / name).write_bytes(data)
        subprocess.run([helm, "verify", CHART, "--keyring", "keyring.gpg"],
                       stdout=subprocess.DEVNULL, cwd=copy, check=True)
    def rule(group, names):
        return {"apiGroups": [group], "resources": names, "verbs": ["get"]}
    rules = [
        rule("apiextensions.k8s.io", ["customresourcedefinitions"]),
        rule("rbac.authorization.k8s.io", ["clusterroles", "clusterrolebindings", "roles", "rolebindings"]),
        rule("admissionregistration.k8s.io", ["mutatingwebhookconfigurations", "validatingwebhookconfigurations"]),
        rule("", ["services", "serviceaccounts", "configmaps", "namespaces"]),
        rule("batch", ["jobs"]), rule("apps", ["deployments"]),
        {"nonResourceURLs": ["/version", "/api", "/api/*", "/apis", "/apis/*", "/openapi/*"], "verbs": ["get"]},
    ]
    rbac = "rbac.authorization.k8s.io/v1"
    sa_ref = [{"kind": "ServiceAccount", "name": NAME, "namespace": NS}]
    role_ref = {"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": NAME}
    pod = {
        "serviceAccountName": NAME, "restartPolicy": "Never",
        "securityContext": {"runAsNonRoot": True, "runAsUser": 65532, "seccompProfile": {"type": "RuntimeDefault"}},
        "volumes": [{"name": "bundle", "configMap": {"name": NAME}}, {"name": "tmp", "emptyDir": {"sizeLimit": "32Mi"}}],
        "containers": [{
            "name": "preview", "image": IMAGE, "command": ["/bin/sh", "-euc"],
            "args": [f"""
cd /bundle
echo '{CHART_HASH}  {CHART}' | sha256sum -c -
echo '{KEY_HASH}  keyring.gpg' | sha256sum -c -
echo '{VALUES_HASH}  values.json' | sha256sum -c -
helm verify {CHART} --keyring keyring.gpg
helm template cert-manager {CHART} -n cert-manager -f values.json >/dev/null
helm install cert-manager {CHART} -n cert-manager -f values.json --dry-run=server --hide-secret >/dev/null
echo 'Helm server-connected dry-run completed. Verify admission separately on a disposable cluster.'
""".strip()],
            "env": [{"name": "HOME", "value": "/tmp"}, {"name": "HELM_DRIVER", "value": "configmap"}],
            "resources": {"requests": {"cpu": "25m", "memory": "32Mi"}, "limits": {"cpu": "500m", "memory": "192Mi"}},
            "securityContext": {"allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}},
            "volumeMounts": [{"name": "bundle", "mountPath": "/bundle", "readOnly": True}, {"name": "tmp", "mountPath": "/tmp"}],
        }],
    }
    job = resource("batch/v1", "Job", NAME, NS, spec={
        "backoffLimit": 0, "activeDeadlineSeconds": 120,
        "template": {"metadata": {"labels": LABEL}, "spec": pod},
    })
    job["metadata"]["annotations"] = {"clusterdesk.local/requested-by": actor, "clusterdesk.local/chart-digest": CHART_HASH,
                                      "clusterdesk.local/values-digest": VALUES_HASH}
    policy = resource("networking.k8s.io/v1", "NetworkPolicy", NAME, NS, spec={
        "podSelector": {"matchLabels": LABEL}, "policyTypes": ["Ingress", "Egress"],
        "egress": [{"to": [{"ipBlock": {"cidr": f"{address}/{address.max_prefixlen}"}}],
                    "ports": [{"protocol": "TCP", "port": port}]}],
    })
    # Scope Helm's configmap history visibility to its release namespace.
    history = resource(rbac, "Role", NAME, "cert-manager", rules=[{"apiGroups": [""], "resources": ["configmaps"], "verbs": ["list"]}])
    binding = resource(rbac, "RoleBinding", NAME, "cert-manager", subjects=sa_ref, roleRef={**role_ref, "kind": "Role"})
    objects = [resource("v1", "ServiceAccount", NAME, NS),
               resource(rbac, "ClusterRole", NAME, rules=rules),
               resource(rbac, "ClusterRoleBinding", NAME, subjects=sa_ref, roleRef=role_ref),
               history, binding, policy,
               resource("v1", "ConfigMap", NAME, NS, immutable=True,
                        binaryData={name: base64.b64encode(data).decode() for name, data in files.items()}), job]
    return {"apiVersion": "v1", "kind": "List", "items": objects}


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--chart-dir", required=True, type=Path)
    cli.add_argument("--keyring", required=True, type=Path)
    cli.add_argument("--api-ip", required=True, help="API-server destination allowed by the cluster CNI")
    cli.add_argument("--api-port", type=int, default=443)
    cli.add_argument("--actor", required=True)
    cli.add_argument("--helm", default="helm")
    args = cli.parse_args()
    print(json.dumps(plan(args.chart_dir, args.keyring, args.api_ip, args.api_port, args.actor, args.helm), indent=2))
