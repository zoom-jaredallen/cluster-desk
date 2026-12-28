"""Exercise an isolated HTTPS S3 fixture and a private K3s restore. No host kubeconfig."""

import argparse
import hashlib
import json
import secrets
import subprocess
import tempfile
from contextlib import ExitStack
from pathlib import Path

from resilience import BUSY, Lab, docker, require, until

STORE = "rclone/rclone@sha256:34c729127386abec1c610b2aa024e39b4498dc2b4a72a0798ae21fbdc1b0493b"
WORKER = "docker.io/restic/restic@sha256:c907f4b76cf63e41517573a37b0319ff78b83db524aac3401a1cf54521d8f2a4"
GUARD = "docker.io/curlimages/curl@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c"
APP = "docker.io/nginxinc/nginx-unprivileged@sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6"
REPO = "desk-repo-trial"


def repository(lab):
    folder = Path(lab.stack.enter_context(tempfile.TemporaryDirectory()))
    mount = str(folder) + ":/fixture:ro"
    cid = docker(
        "run",
        "-d",
        "--network",
        lab.ns,
        "-v",
        mount,
        "--entrypoint",
        "sh",
        STORE,
        "-ec",
        "mkdir -p /data/points; until test -f /fixture/start; do sleep 1; done; "
        '. /fixture/env; exec rclone serve s3 /data --addr :9443 --cert /fixture/ca.crt --key /fixture/server.key --auth-key "$AWS_ACCESS_KEY_ID,$AWS_SECRET_ACCESS_KEY"',
    ).stdout.strip()
    lab.stack.callback(docker, "rm", "-fv", cid)
    address = docker(
        "inspect",
        "--format",
        "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}",
        cid,
    ).stdout.strip()
    (folder / "tls.cnf").write_text(
        "[req]\ndistinguished_name=dn\nx509_extensions=ext\n[dn]\n[ext]\nsubjectAltName=IP:"
        + address
        + "\nbasicConstraints=CA:TRUE\n"
    )
    subprocess.run(
        [
            "openssl",
            "req",
            "-new",
            "-x509",
            "-nodes",
            "-days",
            "1",
            "-newkey",
            "rsa:2048",
            "-keyout",
            "server.key",
            "-out",
            "ca.crt",
            "-config",
            "tls.cnf",
            "-subj",
            "/CN=fixture",
        ],
        cwd=folder,
        check=True,
        capture_output=True,
    )
    values = {
        "RESTIC_REPOSITORY": "s3:https://" + address + ":9443/points",
        "RESTIC_PASSWORD": secrets.token_hex(24),
        "AWS_ACCESS_KEY_ID": secrets.token_hex(8),
        "AWS_SECRET_ACCESS_KEY": secrets.token_hex(20),
    }
    (folder / "env").write_text(
        "".join("export " + k + "=" + v + "\n" for k, v in values.items())
    )
    (folder / "start").touch()
    result = docker(
        "run",
        "--rm",
        "--network",
        lab.ns,
        "-v",
        mount,
        "--entrypoint",
        "sh",
        WORKER,
        "-ec",
        ". /fixture/env; sleep 2; restic --cacert /fixture/ca.crt init",
        check=False,
    )
    require(not result.returncode, "Disposable TLS repository init failed")
    values["ca.crt"] = (folder / "ca.crt").read_text()
    return values, cid, mount


def trial(lab):
    values, store, repository_mount = repository(lab)
    print("Isolated HTTPS S3 repository initialized", flush=True)
    worker = lab.worker("storage")
    for image in (WORKER, GUARD, APP):
        lab.load(worker, image)
    dest = lab.ns + "-restore"
    lab.k("create", "namespace", dest)
    lab.k("label", "namespace", dest, "clusterdesk.local/protection-rehearsal=true")
    for ns in [lab.ns, dest]:
        reader = "cluster-desk-protection-reader"
        lab.k("create", "sa", reader, namespace=ns)
        lab.k(
            "create",
            "-f",
            "-",
            obj={
                "apiVersion": "v1",
                "kind": "Secret",
                "metadata": {
                    "name": REPO,
                    "labels": {"clusterdesk.local/backup-repository": "true"},
                },
                "stringData": values,
            },
            namespace=ns,
        )
        rules = [
            {
                "apiGroups": [""],
                "resources": ["secrets"],
                "resourceNames": [REPO],
                "verbs": ["get"],
            },
            {
                "apiGroups": [""],
                "resources": ["persistentvolumeclaims"],
                "resourceNames": ["fieldnotes-data"]
                if ns == lab.ns
                else ["copy-data", "rescue-data", "failed-data"],
                "verbs": ["get"],
            },
        ]
        if ns == lab.ns:
            rules.append(
                {
                    "apiGroups": ["apps"],
                    "resources": ["deployments"],
                    "resourceNames": ["fieldnotes"],
                    "verbs": ["get"],
                }
            )
        lab.k(
            "create",
            "-f",
            "-",
            obj={
                "apiVersion": "rbac.authorization.k8s.io/v1",
                "kind": "Role",
                "metadata": {"name": reader},
                "rules": rules,
            },
            namespace=ns,
        )
        lab.k(
            "create",
            "rolebinding",
            reader,
            "--role=" + reader,
            "--serviceaccount=" + ns + ":" + reader,
            namespace=ns,
        )
    lab.k(
        "create",
        "-f",
        "-",
        obj={
            "kind": "PersistentVolumeClaim",
            "apiVersion": "v1",
            "metadata": {"name": "fieldnotes-data"},
            "spec": {
                "accessModes": ["ReadWriteOnce"],
                "storageClassName": "local-path",
                "resources": {"requests": {"storage": "64Mi"}},
            },
        },
    )
    volume = {
        "name": "content",
        "persistentVolumeClaim": {"claimName": "fieldnotes-data"},
    }
    mount = {"name": "content", "mountPath": "/usr/share/nginx/html"}
    selector = {"project-runtime": "true", "kubernetes.io/arch": lab.args.arch}
    lab.k(
        "create",
        "-f",
        "-",
        obj={
            "kind": "Pod",
            "apiVersion": "v1",
            "metadata": {"name": "seed"},
            "spec": {
                "restartPolicy": "Never",
                "nodeSelector": selector,
                "volumes": [volume],
                "containers": [
                    {
                        "name": "seed",
                        "image": BUSY,
                        "imagePullPolicy": "Never",
                        "volumeMounts": [mount],
                        "command": [
                            "sh",
                            "-ec",
                            "cd /usr/share/nginx/html; dd if=/dev/zero of=sample bs=1048576 count=4; echo fieldnotes-v18 >index.html; chmod 755 .; chmod 644 sample index.html",
                        ],
                    }
                ],
            },
        },
    )
    until(
        "4 MiB source prepared",
        lambda: lab.read("pod", "seed")["status"]["phase"] == "Succeeded",
        130,
    )
    lab.k("delete", "pod", "seed", "--wait=true")
    lab.k(
        "create",
        "-f",
        "-",
        obj={
            "kind": "Deployment",
            "apiVersion": "apps/v1",
            "metadata": {"name": "fieldnotes"},
            "spec": {
                "replicas": 1,
                "selector": {"matchLabels": {"app": "fieldnotes"}},
                "template": {
                    "metadata": {"labels": {"app": "fieldnotes"}},
                    "spec": {
                        "nodeSelector": selector,
                        "volumes": [volume],
                        "automountServiceAccountToken": False,
                        "containers": [
                            {
                                "name": "web",
                                "image": APP,
                                "imagePullPolicy": "IfNotPresent",
                                "volumeMounts": [mount],
                                "readinessProbe": {
                                    "httpGet": {"port": 8080, "path": "/"},
                                    "periodSeconds": 2,
                                },
                            }
                        ],
                    },
                },
            },
        },
    )
    lab.k("rollout", "status", "deployment/fieldnotes", "--timeout=100s")
    uid = lab.read("deployment", "fieldnotes")["metadata"]["uid"]
    claim = lab.read("pvc", "fieldnotes-data")["metadata"]["uid"]
    lab.console()
    path = "namespaces/" + lab.ns + "/protection"
    info = lab.api(path + "?name=fieldnotes&uid=" + uid)
    require(
        not info["backupBlockers"] and not info["restoreBlockers"],
        "Unexpected backup blockers",
    )

    def operation(action, expected="complete", **kwargs):
        rid = secrets.token_hex(16)
        review = lab.api(
            path + "/review",
            dict(name="fieldnotes", uid=uid, action=action, requestId=rid, **kwargs),
        )
        body = dict(
            requestId=rid, reviewId=review["reviewId"], confirm=review["confirm"]
        )
        result = lab.api(path + "/apply", body)
        require(
            result["id"] == lab.api(path + "/apply", body)["id"],
            "Retry identity changed",
        )

        def observed():
            current = lab.api(path + "/operations/" + rid)
            if current["state"] not in ("complete", "failed"):
                return None
            require(current["state"] == expected, action + " unexpected outcome")
            return current

        return until("F13 " + action + " " + expected, observed, 100)

    backup = operation("backup", repository=REPO)
    manifest = docker(
        "run",
        "--rm",
        "--network",
        lab.ns,
        "-v",
        repository_mount,
        "--entrypoint",
        "sh",
        WORKER,
        "-ec",
        '. /fixture/env; exec restic --cacert /fixture/ca.crt dump "$1" /plan/workload.json',
        "sh",
        backup["snapshot"],
    ).stdout
    require(
        json.loads(manifest)["workload"]["uid"] == uid
        and all(secret not in manifest for secret in values.values()),
        "Unexpected portable manifest",
    )
    print("F13 portable manifest excludes repository credentials", flush=True)
    operation("schedule", repository=REPO, schedule="0 2 * * *")
    operation("suspend")
    destination = dict(destinationName="copy", destinationNamespace=dest)
    verified = operation(
        "verify",
        repository=REPO,
        point=backup["id"],
        storageClass="local-path",
        **destination,
    )
    require(backup["checksum"] == verified["checksum"], "Tree mismatch")
    operation("restore", point=verified["id"], **destination)
    for ns, name in [(lab.ns, "fieldnotes"), (dest, "copy")]:
        result = lab.k(
            "exec",
            "deployment/" + name,
            "--",
            "sh",
            "-ec",
            "cd /usr/share/nginx/html; sha256sum sample; wget -qO- http://127.0.0.1:8080/",
            namespace=ns,
        )
        require(
            result.split()[0] == hashlib.sha256(bytes(4 << 20)).hexdigest()
            and result.strip().endswith("fieldnotes-v18"),
            "Content mismatch",
        )
    require(
        lab.read("deployment", "fieldnotes")["metadata"]["uid"] == uid
        and lab.read("pvc", "fieldnotes-data")["metadata"]["uid"] == claim,
        "Source replaced",
    )
    print(
        "F13 private restoration, original IDs, independent SHA-256 and application marker verified",
        flush=True,
    )

    denied = lab.api(
        path + "/review",
        dict(
            action="verify",
            name="fieldnotes",
            uid=uid,
            requestId=secrets.token_hex(16),
            point=backup["id"],
            repository=REPO,
            storageClass="local-path",
            **destination,
        ),
        check=False,
    )
    require(denied is None, "An occupied destination was accepted")
    if lab.args.exercise_source_loss:
        # Only this disposable server and the synthetic Deployment are targeted.
        lab.k("delete", "deployment", "fieldnotes", "--wait=true", "--timeout=60s")
        archived = lab.api(path)["workloads"]
        require(
            any(w["uid"] == uid and w["state"] == "archived" for w in archived),
            "Original UID unavailable after source loss",
        )
        retained = lab.api(path + "?name=fieldnotes&uid=" + uid)
        require(
            retained["latestBackup"]["id"] == backup["id"]
            and retained["backupBlockers"],
            "Expected recovery-only access to original backup",
        )
        target = dict(destinationName="rescue", destinationNamespace=dest)
        point = operation(
            "verify",
            repository=REPO,
            point=backup["id"],
            storageClass="local-path",
            **target,
        )
        operation("restore", point=point["id"], **target)
        recovered = lab.k(
            "exec",
            "deployment/rescue",
            "--",
            "sh",
            "-ec",
            "cd /usr/share/nginx/html; sha256sum sample; wget -qO- http://127.0.0.1:8080/",
            namespace=dest,
        )
        require(
            recovered.split()[0] == hashlib.sha256(bytes(4 << 20)).hexdigest()
            and recovered.strip().endswith("fieldnotes-v18"),
            "Archive-only restore failed",
        )
        require(
            lab.read("pvc", "fieldnotes-data")["metadata"]["uid"] == claim,
            "Original claim changed",
        )
        print("F13 recovery after source Deployment deletion verified", flush=True)

    if lab.args.exercise_corruption:
        # The store is this test's ephemeral rclone container, never a user path.
        docker(
            "exec",
            store,
            "sh",
            "-ec",
            'test -n "$(find /data/points/data -type f -print -quit)"; find /data/points/data -type f | while read -r f; do printf truncated > "$f"; done',
        )
        failed = dict(destinationName="failed", destinationNamespace=dest)
        receipt = operation(
            "verify",
            expected="failed",
            repository=REPO,
            storageClass="local-path",
            point=backup["id"],
            **failed,
        )
        require(
            lab.api(
                path + "/review",
                dict(
                    action="restore",
                    name="fieldnotes",
                    uid=uid,
                    requestId=secrets.token_hex(16),
                    point=receipt["id"],
                    **failed,
                ),
                check=False,
            )
            is None,
            "Invalid bytes allowed startup",
        )
        require(
            not lab.k(
                "get",
                "deployment",
                "failed",
                "--ignore-not-found",
                "-oname",
                namespace=dest,
            ).strip(),
            "Unexpected private Deployment",
        )
        print("F13 damaged archive blocked private startup", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--exercise-corruption", action="store_true")
    parser.add_argument("--exercise-source-loss", action="store_true")
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--arch", choices=["amd64", "arm64"], required=True)
    with ExitStack() as resources:
        trial(Lab(resources, parser.parse_args(), storage=True))
    print("Disposable repository, containers, network and private material removed")
