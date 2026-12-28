"""Opt-in federation and promotion rehearsal on two disposable Docker K3s servers.

Reuses the M7 registry fixture and the M6 tainted control plane. No host
kubeconfig, published ports, host mounts, shared clusters or real Git writes.
"""

import argparse
import base64
import hashlib
import json
import secrets
import subprocess
import tempfile
from contextlib import ExitStack
from pathlib import Path

from application_lifecycle import IMAGE, registry
from resilience import CURL, Lab, docker, require, until


def certificate(folder, name):
    subprocess.run(
        ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
         "-days", "1", "-subj", "/CN=" + name, "-addext", "subjectAltName=DNS:" + name,
         "-keyout", folder / (name + ".key"), "-out", folder / (name + ".crt")],
        check=True, stderr=subprocess.DEVNULL,
    )


def identity():
    key = subprocess.check_output(["openssl", "genpkey", "-algorithm", "Ed25519", "-outform", "DER"])
    public = subprocess.check_output(
        ["openssl", "pkey", "-inform", "DER", "-pubout", "-outform", "DER"], input=key
    )
    return [base64.b64encode(raw[-32:]).decode() for raw in (key, public)]


def deploy(lab, namespace, image, replicas, site):
    def create(kind, name, **kw):
        lab.k("create", "-f", "-", namespace=namespace, obj={
            "apiVersion": "apps/v1" if kind == "Deployment" else "v1",
            "kind": kind, "metadata": {"name": name}, **kw,
        })

    labels = {"app": "fieldnotes"}
    create("Secret", "auth", stringData={"value": "sentinel-" + site + secrets.token_hex(10)})
    create("Service", "fieldnotes", spec={
        "selector": labels, "ports": [{"port": 80, "targetPort": 8080}],
    })
    create("Deployment", "fieldnotes", spec={
        "replicas": replicas, "selector": {"matchLabels": labels},
        "template": {"metadata": {"labels": labels}, "spec": {
            "automountServiceAccountToken": False, "terminationGracePeriodSeconds": 2,
            "nodeSelector": {"project-runtime": "true", "kubernetes.io/arch": lab.args.arch},
            "containers": [{
                "name": "web", "image": IMAGE + "@" + image, "imagePullPolicy": "IfNotPresent",
                "env": [{"name": "SITE", "value": site}, {"name": "BINDING", "valueFrom": {
                    "secretKeyRef": {"name": "auth", "key": "value"}}}],
                "ports": [{"containerPort": 8080}],
                "resources": {"requests": {"cpu": "10m", "memory": "8Mi"}},
                "readinessProbe": {"httpGet": {"path": "/", "port": 8080}, "periodSeconds": 2},
            }]
        }}
    })


def ready(lab, tag, ns=None):
    ns = ns or lab.ns
    lab.k("rollout", "status", "deployment/fieldnotes", "--timeout=100s", namespace=ns)
    expected = int(lab.k("get", "deployment", "fieldnotes", "-ojsonpath={.spec.replicas}", namespace=ns))
    until("Previous replicas gone", lambda: len(json.loads(lab.k(
        "get", "pods", "-l", "app=fieldnotes", "-ojson", namespace=ns))["items"]) == expected, 45)
    pods = json.loads(lab.k("get", "pods", "-l", "app=fieldnotes", "-ojson", namespace=ns))["items"]
    require(pods and all(p["spec"]["nodeName"] == lab.worker_name for p in pods), "Unexpected placement")
    addr = lab.k("get", "svc", "fieldnotes", "-ojsonpath={.spec.clusterIP}", namespace=ns)
    until("Worker and HTTP " + tag, lambda: lab.k(
        "exec", "deployment/fieldnotes", "--", "wget", "-T", "3", "-qO-", "http://" + addr + "/",
        check=False, namespace=ns,
    ).strip() == tag, 45)


def snapshot(lab):
    dep = lab.read("deployment", "fieldnotes")
    secret = lab.read("secret", "auth")
    spec = dep["spec"]
    spec["template"]["spec"]["containers"][0].pop("image")
    return (dep["metadata"]["uid"], lab.read("svc", "fieldnotes")["metadata"]["uid"],
            secret["metadata"]["uid"], hashlib.sha256(json.dumps(secret["data"]).encode()).digest(), spec)


def persistent_fixture(lab, tag):
    # The static extent lives in the disposable worker container's filesystem.
    cls = lab.site + "-disk"
    lab.k("create", "-f", "-", obj={
        "apiVersion": "storage.k8s.io/v1", "kind": "StorageClass", "metadata": {"name": cls},
        "provisioner": "kubernetes.io/no-provisioner",
    })
    docker("exec", lab.worker_name, "mkdir", "-p", "/tmp/fieldnotes")
    lab.k("create", "-f", "-", obj={
        "apiVersion": "v1", "kind": "PersistentVolume", "metadata": {"name": "notes"},
        "spec": {"accessModes": ["ReadWriteOnce"], "capacity": {"storage": "8Mi"},
                 "storageClassName": cls, "local": {"path": "/tmp/fieldnotes"},
                 "nodeAffinity": {"required": {"nodeSelectorTerms": [{"matchExpressions": [
                     {"key": "kubernetes.io/hostname", "operator": "In", "values": [lab.worker_name]}]}]}}},
    })
    lab.k("create", "-f", "-", obj={
        "apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": {"name": "notes"},
        "spec": {"accessModes": ["ReadWriteOnce"], "resources": {"requests": {"storage": "8Mi"}},
                 "storageClassName": cls, "volumeName": "notes"},
    })
    lab.k("patch", "deployment/fieldnotes", "--type=json", "-p", json.dumps([
        {"op": "add", "path": "/spec/template/spec/volumes",
         "value": [{"name": "notes", "persistentVolumeClaim": {"claimName": "notes"}}]},
        {"op": "add", "path": "/spec/template/spec/containers/0/volumeMounts",
         "value": [{"name": "notes", "mountPath": "/data"}]},
    ]))
    ready(lab, tag)
    lab.k("exec", "deployment/fieldnotes", "--", "sh", "-c", "echo $SITE > /data/installation")
    return storage_snapshot(lab)


def storage_snapshot(lab):
    claim = lab.read("pvc", "notes")
    return (claim["metadata"]["uid"], claim["spec"]["storageClassName"],
            lab.k("exec", "deployment/fieldnotes", "--", "sha256sum", "/data/installation"))


def launch(lab, folder, name, other, keys):
    lab.k("create", "serviceaccount", "console")
    sa = lab.ns + ":console"
    # Disposable API only. Read the test cluster and restrict writes to its fixture.
    lab.k("create", "clusterrole", "fixture-read", "--verb=get,list",
          "--resource=serviceaccounts,nodes,namespaces,pods,deployments.apps,replicasets.apps,services,endpoints,endpointslices.discovery.k8s.io,ingresses.networking.k8s.io,resourcequotas,limitranges,persistentvolumeclaims,persistentvolumes,storageclasses.storage.k8s.io,customresourcedefinitions.apiextensions.k8s.io,configmaps")
    lab.k("create", "clusterrolebinding", "fixture-reader", "--clusterrole=fixture-read", "--serviceaccount=" + sa)
    for ns in lab.scopes:
        lab.k("create", "role", "patch", "--verb=patch", "--resource=deployments.apps",
              "--resource-name=fieldnotes", namespace=ns)
        lab.k("create", "role", "binding", "--verb=get", "--resource=secrets", "--resource-name=auth", namespace=ns)
        for role in ("patch", "binding"):
            lab.k("create", "rolebinding", role, "--role=" + role, "--serviceaccount=" + sa, namespace=ns)
    docker("exec", lab.server, "sh", "-ec",
           "umask 077; dir=/var/run/secrets/kubernetes.io/serviceaccount; "
           'mkdir -p "$dir"; cp /var/lib/rancher/k3s/server/tls/server-ca.crt "$dir/ca.crt"; '
           'kubectl -n "$1" create token console --duration=30m >"$dir/token"', "fixture", lab.ns)
    lab.config = {
        "id": name, "seed": keys[name][0],
        "peers": [{"id": other, "label": "Harbour", "origin": "https://" + other + ":8077",
                   "publicKey": keys[other][1], "allow": ["owner"],
                   "grants": {"owner": {"account": "owner", "role": "administrator", "export": True}}}],
    }
    path = folder / (name + ".json")
    path.write_text(json.dumps(lab.config))
    for src, dst in [(path, "fleet.json"), (folder / (name + ".key"), "key.pem"),
                     (folder / (name + ".crt"), "server.pem"), (folder / "client.crt", "ingress.pem"),
                     (folder / (other + ".crt"), "roots.pem")]:
        docker("cp", str(src), lab.server + ":/" + dst)
    env = {
        "KUBERNETES_SERVICE_HOST": "127.0.0.1", "KUBERNETES_SERVICE_PORT_HTTPS": "6443",
        "SSL_CERT_FILE": "/roots.pem", "CLUSTERDESK_PUBLIC_URL": "https://" + name + ":8077",
        "CLUSTERDESK_DATABASE": "/tmp/test.db", "CLUSTERDESK_CLUSTER_NAME": "Harbour",
        "CLUSTERDESK_TLS_CERT": "/server.pem", "CLUSTERDESK_TLS_KEY": "/key.pem",
        "CLUSTERDESK_INGRESS_CERT": "/ingress.pem", "CLUSTERDESK_FLEET_FILE": "/fleet.json",
        "CLUSTERDESK_ROLES": '{"owner":"administrator","guest":"viewer"}',
        "CLUSTERDESK_WRITE_NAMESPACES": '[]', "CLUSTERDESK_ALL_NAMESPACE_ADMINS": "true",
        "CLUSTERDESK_IMAGE_REGISTRY_DIR": "/profiles", "CLUSTERDESK_PROMOTIONS": "true",
    }
    options = [arg for k, v in env.items() for arg in ("-e", k + "=" + v)]
    docker("exec", "-d", *options, lab.server, "/desk", "-listen=:8077", "-mode=managed", "-allow-writes")


def request(lab, path, body=None, actor="owner", expected=200):
    post = ["-H", "Content-Type: application/json", "-H", "X-ClusterDesk-Request: 1",
            "--data-binary", "@-"] if body is not None else []
    reply = docker("exec", "-i", lab.caller, "curl", "-sS", "--max-time", "35", "--cacert",
                   "/" + lab.site + ".crt", "--cert", "/client.crt", "--key", "/client.key",
                   "-H", "X-ClusterDesk-User: " + actor, "-w", "\n%{http_code}", *post,
                   "https://" + lab.site + ":8077/api/v1/" + path, body=json.dumps(body), check=False)
    text, _, code = reply.stdout.rpartition("\n")
    if not code or code == "000":
        if path == "session":
            return None
        raise RuntimeError("Test transport failed")
    require("sentinel-" not in text, "Secret exposed")
    data = json.loads(text)
    require(code == str(expected), path.split("?")[0] + " HTTP " + code + " " + data.get("message", ""))
    return data


def submit(lab, intent):
    base = "namespaces/" + lab.ns + "/promotions/"
    review = request(lab, base + "review", intent)
    require(review["phase"] == "reviewed", str(review.get("blockers", "Review blocked")))
    payload = dict(intent, reviewId=review["reviewId"], confirmation=lab.site + "/" + lab.ns,
                   requestId="m8-" + secrets.token_hex(8))
    request(lab, base + "apply", payload, "guest", 403)
    request(lab, base + "apply", payload)
    replay = request(lab, base + "apply", payload)
    require(replay.get("requestId") == payload["requestId"], "Missing durable receipt")
    return payload["requestId"]


def run(args, stack):
    folder = Path(stack.enter_context(tempfile.TemporaryDirectory()))
    network = "m8-" + secrets.token_hex(5)
    docker("network", "create", network)
    stack.callback(docker, "network", "rm", network)
    for name in ("client", "east", "west"):
        certificate(folder, name)
    caller = docker("run", "-d", "--network", network, "--user", "0", "--entrypoint", "sleep", CURL, "900").stdout.strip()
    stack.callback(docker, "rm", "-fv", caller)
    for file in ("client.crt", "client.key", "east.crt", "west.crt"):
        docker("cp", str(folder / file), caller + ":/" + file)
    keys = {name: identity() for name in ("east", "west")}
    installations = []
    for site, other, tag, replicas in [("west", "east", "1.7.10", 1), ("east", "west", "1.7.9", 2)]:
        lab = Lab(stack, args)
        installations.append(lab)
        lab.site, lab.caller = site, caller
        lab.worker_name = lab.worker("runtime")
        # Deliberately duplicate the namespace and resource names across peers.
        lab.ns = "garden"
        lab.k("create", "namespace", lab.ns)
        lab.scopes = [lab.ns]
        if site == "east":
            lab.scopes.append(lab.ns + "-stage")
            lab.k("create", "namespace", lab.scopes[1])
        digests = registry(lab, lab.worker_name, lab.scopes)
        deploy(lab, lab.ns, digests[tag], replicas, site)
        if site == "east":
            deploy(lab, lab.scopes[1], digests["1.7.10"], 1, "stage")
        docker("network", "connect", "--alias", site, network, lab.server)
        launch(lab, folder, site, other, keys)
        until("Managed installation ready", lambda: request(lab, "session"), 30)
        ready(lab, tag)
    west, east = installations
    original = [snapshot(lab) for lab in installations]
    report = request(east, "fleet/search?q=fieldnotes")
    require(not report["partial"] and len(report["sites"]) == 2, "Partial search " + str(
        [(x["state"], x.get("message")) for x in report["sites"]]))
    for index, lab in enumerate(installations):
        site = next(x for x in report["sites"] if x["id"] == lab.site)
        require(any(app["uid"] == original[index][0] for app in site["applications"]), "Wrong UID")
    print("Both installations and Deployment UIDs verified", flush=True)
    target = dict(destinationId="east", name="fieldnotes", uid=original[1][0], container="web")
    source = dict(sourceId="west", sourceNamespace=west.ns, sourceName="fieldnotes",
                  sourceUid=original[0][0], sourceContainer="web")
    base = "namespaces/" + east.ns + "/promotions/"
    ready(east, "1.7.10", east.scopes[1])
    local_uid = json.loads(east.k("get", "deployment", "fieldnotes", "-ojson",
                                  namespace=east.scopes[1]))["metadata"]["uid"]
    local = dict(source, sourceId="east", sourceNamespace=east.scopes[1], sourceUid=local_uid)
    # Changing even the source revision after review must require a fresh review.
    intent = {**target, **source}
    stale = request(east, base + "review", intent)
    require(stale["phase"] == "reviewed", str(stale.get("blockers", "Review blocked")))
    west.k("annotate", "deployment/fieldnotes", "fixture-revision=changed")
    request(east, base + "apply", dict(intent, reviewId=stale["reviewId"], confirmation="east/" + east.ns,
                                       requestId="m8-" + secrets.token_hex(8)), expected=409)
    require(east.read("deployment", "fieldnotes")["metadata"]["generation"] == 1, "Stale write")
    print("Stale source blocked", flush=True)
    for proposed in (source, local):
        op = submit(east, {**target, **proposed})
        ready(east, "1.7.10")
        result = request(east, base + "operations/" + op)
        require(result["phase"] == "verified" and result.get("canReverse"),
                "Verification failed " + str(result.get("checks", [])))
        submit(east, dict(target, reverseOf=op))
        ready(east, "1.7.9")
        require(original == [snapshot(lab) for lab in installations], "Bindings or identities changed")
        print("Promotion and verified reversal passed", proposed["sourceId"], flush=True)
    # This destination requires its own marker. The new revision will serve
    # the wrong value here despite passing all source readiness checks.
    east.k("patch", "deployment/fieldnotes", "--type=json", "-p", json.dumps([
        {"op": "add", "path": "/spec/progressDeadlineSeconds", "value": 15},
        {"op": "replace", "path": "/spec/template/spec/containers/0/readinessProbe",
         "value": {"exec": {"command": ["grep", "-Fxq", "1.7.9", "/tmp/www/index.html"]}, "periodSeconds": 2}},
    ]))
    ready(east, "1.7.9")
    original[1] = snapshot(east)
    op = submit(east, intent)
    def failed():
        observed = request(east, base + "operations/" + op)
        return observed["phase"] == "failed" and observed.get("canReverse")
    until("Failed rollout identified", failed, 75)
    report = request(east, "fleet/search?q=fieldnotes")
    affected = [(site["id"], app["uid"]) for site in report["sites"]
                for app in site.get("applications", []) if not app["healthy"]]
    require(affected == [("east", target["uid"])], "Ambiguous incident")
    west.config["peers"] = []
    docker("exec", "-i", west.server, "sh", "-ec", "cat >/fleet.json", body=json.dumps(west.config))
    report = request(east, "fleet/search?q=fieldnotes")
    require(report["partial"] and all(not x.get("applications") for x in report["sites"] if x["id"] == "west"),
            "Revoked data remained visible")
    require(failed(), "Disconnected receipt lost recovery evidence")
    submit(east, dict(target, reverseOf=op))
    ready(east, "1.7.9")
    require(original == [snapshot(lab) for lab in installations], "Disconnect or recovery lost bindings")
    print("Disconnected reversal of a failed rollout passed", flush=True)
    print("Revocation and retention passed", args.arch, flush=True)
    # Reconnect the same pinned identity and verify that storage protection
    # blocks admission when neither site has a rehearsal for its new PVC.
    docker("cp", str(folder / "west.json"), west.server + ":/fleet.json")
    before = [persistent_fixture(west, "1.7.10"), persistent_fixture(east, "1.7.9")]
    require(before[0][1] != before[1][1] and before[0][2] != before[1][2], "Identical storage fixtures")
    blocked = request(east, base + "review", intent)
    require(blocked["phase"] == "blocked" and not blocked.get("reviewId") and
            "rehearsal" in " ".join(blocked.get("blockers", [])).lower(),
            "Unexpected stateful review result " + str(blocked.get("blockers", [])))
    require(before == [storage_snapshot(lab) for lab in installations], "Persistent bindings or data changed")
    print("Storage guard, distinct classes and PVC checksums passed", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    with ExitStack() as resources:
        run(parser.parse_args(), resources)
