"""Prepare an isolated load fixture in an existing disposable benchmark namespace."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile

cli = argparse.ArgumentParser(description=__doc__)
cli.add_argument("namespace")
cli.add_argument("releases", nargs="+", help="installed Cluster Desk chart releases, one per architecture")
cli.add_argument("--openssl", default="openssl", help="OpenSSL 3 binary")
args = cli.parse_args()


def kube(*command, manifest=None):
    return subprocess.check_output(["kubectl", "-n", args.namespace, *command],
                                   input=json.dumps(manifest).encode() if manifest else None)


def create(kind, name, spec, group="v1"):
    metadata = {"name": name, "labels": {"clusterdesk-load": name}}
    kube("create", "-f", "-", manifest=dict(apiVersion=group, kind=kind, metadata=metadata, spec=spec))


# Reuse scheduling constraints and the exact tested image. Mount only the
# synthetic API's public CA. Neither load pod receives a Kubernetes credential.
templates = []
for release in args.releases:
    deployment = json.loads(kube("get", "deployment", release, "-o", "json"))
    base = deployment["spec"]["template"]["spec"]
    image = next(c for c in base["containers"] if c["name"] == "cluster-desk")
    container = dict(name="cluster-desk", image=image["image"], imagePullPolicy=image["imagePullPolicy"],
                     securityContext=image["securityContext"], resources=image["resources"],
                     args=["-mode=cluster", "-listen=:8080", "-allow-writes"],
                     env=[dict(name="KUBERNETES_SERVICE_HOST", value="fixture"),
                          dict(name="KUBERNETES_SERVICE_PORT_HTTPS", value="8443")],
                     volumeMounts=[dict(name="trust", mountPath="/var/run/secrets/kubernetes.io/serviceaccount", readOnly=True)])
    pod = {k: base[k] for k in ("nodeSelector", "tolerations", "securityContext", "imagePullSecrets") if k in base}
    pod.update(automountServiceAccountToken=False, containers=[container],
               volumes=[dict(name="trust", configMap=dict(name="fixture-ca"))])
    templates.append(("load-" + release, pod))

names = [name for name, _ in templates]
def selector(values):
    return {"matchExpressions": [dict(key="clusterdesk-load", operator="In", values=values)]}


create("NetworkPolicy", "synthetic-only", dict(podSelector=selector(names + ["fixture"]), policyTypes=["Ingress"],
       ingress=[{"from": [{"podSelector": selector(names)}], "ports": [{"port": 8443}]}]), "networking.k8s.io/v1")
with tempfile.TemporaryDirectory() as directory:
    key, cert = directory + "/key", directory + "/cert"
    subprocess.run([args.openssl, "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256",
                    "-nodes", "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=fixture",
                    "-addext", "subjectAltName=DNS:fixture"], check=True)
    kube("create", "secret", "tls", "fixture-tls", "--key=" + key, "--cert=" + cert)
    kube("create", "configmap", "fixture-ca", "--from-file=ca.crt=" + cert)
kube("create", "configmap", "fixture-code", "--from-file=" + str(Path(__file__).with_name("fixture.py")))
create("Service", "fixture", dict(selector={"clusterdesk-load": "fixture"}, ports=[dict(port=8443)]))
fixture = dict(name="fixture", image="python:3.12-alpine",
               command=["sh", "-ec", "pip install --no-cache-dir aiohttp==3.12.15 && python /code/fixture.py"],
               volumeMounts=[dict(name="tls", mountPath="/tls", readOnly=True), dict(name="code", mountPath="/code", readOnly=True)])
create("Pod", "fixture", dict(automountServiceAccountToken=False, containers=[fixture],
       volumes=[dict(name="tls", secret=dict(secretName="fixture-tls")), dict(name="code", configMap=dict(name="fixture-code"))]))
for name, pod in templates:
    create("Pod", name, pod)
    print(name)
