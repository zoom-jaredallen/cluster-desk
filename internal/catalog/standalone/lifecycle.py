#!/usr/bin/env python3
"""Admin-operated lifecycle for one pinned cert-manager distribution."""
import argparse
from copy import copy
import hashlib
import json
import os
import signal
import socket
from pathlib import Path
import subprocess
import sys
import tempfile
import time

from maintenance import CURRENT, PREVIOUS, transition, reconcile, check_identity, exclude_flux, ownership
from job import CHART, CHART_HASH, KEY_HASH, VALUES_HASH, checked

NS = "cert-manager"
MARKER = "clusterdesk-cert-manager-release"
RELEASE = "cert-manager"
DEPLOYMENTS = (RELEASE, "cert-manager-cainjector", "cert-manager-webhook")
VERSION = "v1.21.3"
TAG = "clusterdesk:" + CHART_HASH
OCI_DIGEST = "sha256:e482675aec32862d323a9218293ff7de81192337998615e4378c56498473f240"
DEPENDENTS = ["certificates.cert-manager.io", "certificaterequests.cert-manager.io",
              "issuers.cert-manager.io", "clusterissuers.cert-manager.io",
              "orders.acme.cert-manager.io", "challenges.acme.cert-manager.io"]
PINNED_VALUES = Path(__file__).resolve().parent.parent / "curated" / "values.json"


class Operation:
    def __init__(self, args):
        self.args = args
        self.kubectl = ["kubectl", "--kubeconfig", str(args.kubeconfig), "--context", args.context,
                        "--request-timeout=30s"]
        self.helm = [args.helm, "--kubeconfig", str(args.kubeconfig), "--kube-context", args.context, "-n", NS]
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("HELM_KUBE")}
        self.env["HELM_DRIVER"] = "configmap"
        self.target = None
        self.maintenance = getattr(args, "operation", "") in ("upgrade", "rollback", "report", "remove", "reconcile")
        self.progress = lambda state: None
        self.config_hash = None

    def run(self, cmd, stdin=None, timeout=60):
        if self.config_hash and hashlib.sha256(self.args.kubeconfig.read_bytes()).digest() != self.config_hash:
            raise ValueError("Kubeconfig changed. Restart the installer.")
        return subprocess.run(cmd, input=stdin, capture_output=True, text=True, check=True,
                              timeout=timeout, env=self.env).stdout

    def get(self, resource, name, ns=None):
        cmd = self.kubectl + ["get", resource, name, "--ignore-not-found", "-o", "json"]
        if ns:
            cmd.extend(["-n", ns])
        data = self.run(cmd)
        return json.loads(data) if data.strip() else None

    def actor(self):
        data = json.loads(self.run(self.kubectl + ["auth", "whoami", "-o", "json"]))
        return data["status"]["userInfo"]["username"]

    def marker(self):
        result = self.get("configmap", MARKER, NS)
        if result and self.maintenance and all(result.get("data", {}).get(k) == v for k, v in PREVIOUS.fields().items()):
            return result
        if result and (result.get("data", {}).get("chartSHA256") != CHART_HASH or
                       result["data"].get("valuesSHA256") != VALUES_HASH):
            raise ValueError("Release marker does not match this recipe. Inspect its existing owner.")
        return result

    def write(self, marker, state, new=False, revision=None):
        if state in ("changing", "removing"):
            # Bind once at the resourceVersion-guarded write. Never carry a
            # previous browser operation into a later CLI-initiated change.
            marker["data"].pop("operation", None)
            if self.target is not None:
                self.check_review()
                self.check_marker(marker)
                marker["data"]["operation"] = self.target["operation"]
        marker["data"]["state"] = state
        if not new and (marker["data"].get("operation") or marker["data"].get("namespaceUID")):
            # Bind the outcome to the original ConfigMap. A copy or a
            # replacement must not be accepted as evidence for this operation.
            uid = marker["metadata"]["uid"]
            if marker["data"].get("markerUID", uid) != uid:
                raise ValueError("Installation marker identity changed.")
            marker["data"]["markerUID"] = uid
        if revision is not None:
            marker["data"]["revision"] = str(revision)
        verb = "create" if new else "replace"
        # resourceVersion serializes transitions. An interrupted operation leaves its marker intact.
        return json.loads(self.run(self.kubectl + [verb, "-f", "-", "-o", "json"], json.dumps(marker)))

    def release(self):
        output = self.run(self.helm + ["list", "--all", "--filter", "^cert-manager$", "-o", "json"])
        entries = json.loads(output)
        if not entries:
            return None
        versions = (CURRENT, PREVIOUS) if self.maintenance else (CURRENT,)
        if len(entries) != 1 or entries[0]["chart"] not in ["cert-manager-" + v.version for v in versions]:
            raise ValueError("Unexpected Helm release identity. Inspect the existing owner.")
        status = json.loads(self.run(self.helm + ["status", RELEASE, "-o", "json"]))
        return {"version": entries[0]["chart"].removeprefix("cert-manager-"), "revision": status["version"], "status": status["info"]["status"],
                "description": status["info"].get("description", "")}

    def dependents(self):
        result = {}
        for resource in DEPENDENTS:
            if self.get("crd", resource):
                output = self.run(self.kubectl + ["get", resource, "-A", "--chunk-size=100",
                                                  "-o", "go-template={{len .items}}"])
                result[resource] = int(output.strip())
        return result

    def base_preflight(self):
        version = json.loads(self.run(self.kubectl + ["version", "-o", "json"]))["serverVersion"]
        if str(version["major"]) != "1" or int(version["minor"].rstrip("+")) not in range(33, 37):
            raise ValueError("The pinned chart covers Kubernetes 1.33 through 1.36.")
        nodes = json.loads(self.run(self.kubectl + ["get", "nodes", "-o", "json"]))["items"]
        nodes = [n for n in nodes if not n.get("spec", {}).get("unschedulable")]
        if not nodes or any(n["status"]["nodeInfo"]["operatingSystem"] != "linux" or
                            n["status"]["nodeInfo"]["architecture"] not in ("arm64", "amd64") for n in nodes):
            raise ValueError("Every schedulable node must be Linux ARM64 or AMD64.")
        if not self.get("namespace", NS) and self.args.operation not in ("ensure", "serve"):
            raise ValueError("The operator must prepare the dedicated cert-manager namespace first.")

    def empty_cluster_preflight(self):
        for crd in [*DEPENDENTS, "helmreleases.helm.toolkit.fluxcd.io", "gitrepositories.source.toolkit.fluxcd.io",
                    "kustomizations.kustomize.toolkit.fluxcd.io"]:
            if self.get("crd", crd):
                raise ValueError(f"Existing {crd} requires owner review. Use its existing installation path.")
        for name in DEPLOYMENTS:
            if self.get("deployment", name, NS):
                raise ValueError(f"Existing deployment/{name} requires owner review.")
        for kind, name, ns in [("validatingwebhookconfiguration", "cert-manager-webhook", None),
                               ("mutatingwebhookconfiguration", "cert-manager-webhook", None)]:
            if self.get(kind, name, ns):
                raise ValueError(f"Existing {kind}/{name} requires owner review.")
        if self.release():
            raise ValueError("An existing release requires owner review.")

    def health(self):
        self.progress("verifying")
        for name in DEPLOYMENTS:
            self.run(self.kubectl + ["rollout", "status", "-n", NS, "deployment/" + name, "--timeout=90s"], timeout=100)
        issuer = {"apiVersion": "cert-manager.io/v1", "kind": "Issuer",
                  "metadata": {"generateName": "clusterdesk-check-", "namespace": NS}, "spec": {"selfSigned": {}}}
        self.run(self.kubectl + ["create", "--dry-run=server", "-f", "-"], json.dumps(issuer))

    def recover(self, marker):
        release = self.release()
        if not release or release["status"] != "deployed" or release["description"] != TAG:
            raise ValueError("Interrupted or externally changed release. Inspect Helm history and the marker before recovery.")
        recorded = marker["data"].get("revision")
        if (marker["data"]["state"] == "installed" or recorded is not None) and recorded != str(release["revision"]):
            raise ValueError("The Helm revision has changed. Review the owning release before recovery.")
        self.health()
        if marker["data"]["state"] != "installed":
            marker = self.write(marker, "installed", revision=release["revision"])
        return marker

    def ensure(self):
        """Resolve the Certificates dependency without adopting another owner."""
        if self.marker():
            return self.install()  # Existing marker/revision and recovery checks.
        definitions = [self.get("crd", resource) for resource in DEPENDENTS]
        if all(crd is None for crd in definitions):
            return self.install()  # Includes a second preflight before writing.
        if any(crd is None for crd in definitions):
            raise ValueError("Existing cert-manager definitions are incomplete. Repair through their owner.")
        for crd in definitions:
            if crd.get("metadata", {}).get("deletionTimestamp") or not any(
                v.get("name") == "v1" and v.get("served") is True
                for v in crd.get("spec", {}).get("versions", [])
            ):
                raise ValueError("Existing cert-manager API is incompatible. Review its current owner.")
        # Verify the running deployments and webhook. Fail closed for unusual
        # layouts; never infer absence from a failed readiness probe.
        self.health()
        return {"state": "reused", "owner": "existing"}

    def check_target(self, cluster, namespace, revision):
        system = self.get("namespace", "kube-system")
        if not cluster or not system or system["metadata"]["uid"] != cluster:
            raise ValueError("Cluster identity changed.")
        ns = self.get("namespace", NS)
        if ns is None and not namespace and not revision:
            return
        if not ns or not namespace or not revision:
            raise ValueError("Namespace existence changed.")
        meta = ns["metadata"]
        if meta.get("deletionTimestamp") or (meta["uid"], meta["resourceVersion"]) != (namespace, revision):
            raise ValueError("Namespace changed.")

    def check_review(self):
        if self.target is None:
            return
        req = self.target
        self.check_target(req["cluster"], req["namespace"], req["revision"])
        if req["deadline"] <= time.time():
            raise ValueError("Expired review.")

    def check_marker(self, marker):
        req = self.target
        if (not marker or marker["metadata"].get("uid") != req["marker"]
                or marker["metadata"].get("resourceVersion") != req["markerRevision"]
                or marker["data"].get("namespaceUID") != req["namespace"]
                or marker["data"].get("revision") != req["helmRevision"]
                or marker["data"].get("version") != req["sourceVersion"]
                or marker["data"].get("state") != "installed"):
            raise ValueError("Reviewed release changed.")

    def install(self):
        self.base_preflight()
        marker = self.marker()
        if marker and self.target is not None:
            raise ValueError("Release owner changed since review.")
        if marker:
            if marker["data"]["state"] not in ("installing", "installed", "failed"):
                raise ValueError("Release is being removed or retained. Inspect its existing owner.")
            if self.release() or not self.args.resume_interrupted or marker["data"]["state"] == "installed":
                return self.recover(marker)["data"]
        self.empty_cluster_preflight()
        if self.args.chart_dir is None or self.args.keyring is None:
            raise ValueError("Installation requires a chart directory and upstream keyring.")
        chart_dir, keyring = self.args.chart_dir, self.args.keyring
        archive = checked(chart_dir / CHART, CHART_HASH)
        key = checked(keyring, KEY_HASH)
        values = checked(PINNED_VALUES, VALUES_HASH)
        provenance = chart_dir / (CHART + ".prov")
        if provenance.stat().st_size > 16384:
            raise ValueError("Oversized chart provenance.")
        actor = self.actor()
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for name, data in [(CHART, archive), (CHART + ".prov", provenance.read_bytes()),
                               ("keyring.gpg", key), ("values.json", values)]:
                (work / name).write_bytes(data)
            args = [RELEASE, str(work / CHART), "--verify", "--keyring", str(work / "keyring.gpg"), "-f", str(work / "values.json")]
            rendered = self.run(self.helm + ["template", *args])
            if getattr(self.args, "operation", None) in ("ensure", "serve") and not self.get("namespace", NS):
                # Create only after validating the package and rechecking
                # ownership. Never patch or remove an existing namespace.
                self.empty_cluster_preflight()
                self.check_review()
                created = self.run(self.kubectl + ["create", "namespace", NS, "-o", "json"])
                if self.target is not None:
                    meta = json.loads(created)["metadata"]
                    self.target.update(namespace=meta["uid"], revision=meta["resourceVersion"])
            self.run(self.kubectl + ["apply", "--server-side", "--dry-run=server", "-f", "-"], rendered, timeout=120)
            self.run(self.helm + ["install", *args, "--dry-run=server", "--hide-secret"], timeout=120)
            self.empty_cluster_preflight()
            self.check_review()
            if marker:
                marker["data"]["resumedBy"] = actor
                marker = self.write(marker, "installing")
            else:
                correlation = {"namespaceUID": self.get("namespace", NS)["metadata"]["uid"]} if self.target is None else {}
                if self.target is not None:
                    correlation = {"operation": self.target["operation"],
                                   "namespaceUID": self.target["namespace"]}
                marker = self.write({"apiVersion": "v1", "kind": "ConfigMap",
                                     "metadata": {"name": MARKER, "namespace": NS},
                                     "data": {"actor": actor, "chartSHA256": CHART_HASH, "valuesSHA256": VALUES_HASH,
                                              "release": RELEASE, "version": VERSION, **correlation}}, "installing", new=True)
            try:
                self.progress("applying")
                self.run(self.helm + ["install", *args, "--description", TAG, "--wait", "--timeout=5m"], timeout=360)
                return self.recover(marker)["data"]
            except (subprocess.SubprocessError, ValueError):
                self.write(marker, "failed")
                raise

    def report(self):
        marker = self.marker()
        history = []
        if marker:
            entries = json.loads(self.run(self.helm + ["history", RELEASE, "--max", "10", "-o", "json"]))
            history = [{k: item.get(k) for k in ("revision", "status", "chart", "updated")} for item in entries]
        return {"history": history, "marker": marker["data"] if marker else None, "release": self.release() if marker else None,
                "retainedResources": self.dependents()}

    def check_retention(self):
        for name in DEPENDENTS:
            crd = self.get("crd", name)
            if not crd or crd["metadata"].get("annotations", {}).get("helm.sh/resource-policy") != "keep":
                raise ValueError(f"Missing retention annotation for {name}. Removal refused.")
            annotations = crd["metadata"]["annotations"]
            if (annotations.get("meta.helm.sh/release-name") != RELEASE or
                    annotations.get("meta.helm.sh/release-namespace") != NS or
                    crd["metadata"].get("deletionTimestamp")):
                raise ValueError(f"Unexpected CRD owner for {name}.")
        counts = self.dependents()
        if any(counts.values()):
            raise ValueError("Live dependent resources exist. Retain controllers, CRDs and issued Secrets.")
        if set(counts) != set(DEPENDENTS):
            raise ValueError("Incomplete dependent inventory.")

    def remove(self):
        marker = self.marker()
        if not marker:
            raise ValueError("No matching standalone owner. Removal refused.")
        if self.target is not None:
            self.check_marker(marker)
        release = self.release()
        if release and release["status"] == "uninstalled":
            if marker["data"]["state"] == "retained":
                return marker["data"]
            if marker["data"]["state"] == "removing":
                return self.write(marker, "retained", revision=release["revision"])["data"]
        tag = "clusterdesk:" + marker["data"].get("chartSHA256", CHART_HASH)
        if not release or release["status"] != "deployed" or release["description"] != tag:
            raise ValueError("Unexpected release state. Inspect the previous operation before removal.")
        if str(release["revision"]) != marker["data"].get("revision"):
            raise ValueError("The Helm revision has changed. Review the owning release before removal.")
        if getattr(self.args, "expected_revision", None) is not None and self.args.expected_revision != release["revision"]:
            raise ValueError("Reviewed revision changed.")
        exclude_flux(self)
        self.check_retention()
        if marker["data"]["state"] != "installed":
            raise ValueError("Release marker requires recovery before removal.")
        check_identity(self, marker)
        if self.release() != release or self.marker() != marker:
            raise ValueError("Release changed during removal checks.")
        marker["data"]["removalActor"] = self.actor()
        marker = self.write(marker, "removing")
        if self.release() != release:
            raise ValueError("Release changed before removal.")
        self.progress("applying")
        self.run(self.helm + ["uninstall", RELEASE, "--keep-history", "--wait", "--timeout=5m"], timeout=360)
        if self.target is not None:
            self.progress("verifying")
            removed = self.release()
            if not removed or removed["status"] != "uninstalled" or removed["revision"] != release["revision"]:
                raise ValueError("Check retained Helm history.")
            self.check_retention()
            check_identity(self, marker)
        return self.write(marker, "retained", revision=release["revision"])["data"]


def execute_review(op, request, send):
    """The socket accepts one pinned operation, not command arguments."""
    if not isinstance(request, dict):
        raise ValueError("Unexpected request.")
    fields = {"cluster", "namespace", "revision", "version", "digest", "values", "deadline", "operation"}
    action = request.get("action")
    if action is not None:
        extra = {"action", "marker", "markerRevision", "helmRevision", "sourceVersion"}
        fields.update(extra)
        if (action not in ("rollback", "upgrade", "remove") or
                any(not isinstance(request.get(k), str) or not request[k] for k in extra)):
            raise ValueError("Invalid maintenance action.")
        revision = int(request["helmRevision"])
        if not 0 < revision < 2**32 or str(revision) != request["helmRevision"]:
            raise ValueError("Invalid revision.")
        source = {"rollback": CURRENT, "upgrade": PREVIOUS}.get(action)
        if action == "remove":
            source = CURRENT if request["sourceVersion"] == CURRENT.version else PREVIOUS
        if source.version != request["sourceVersion"]:
            raise ValueError("Unexpected source version.")
    if set(request) != fields:
        raise ValueError("Unexpected request.")
    operation = request["operation"]
    if not isinstance(operation, str) or len(operation) != 64 or any(c not in "0123456789abcdef" for c in operation):
        raise ValueError("Invalid operation identity.")
    if (request["version"], request["digest"], request["values"]) != (VERSION, OCI_DIGEST, "sha256:" + VALUES_HASH):
        raise ValueError("Recipe mismatch.")
    if type(request["deadline"]) is not int or not time.time() < request["deadline"] <= time.time() + 301:
        raise ValueError("Invalid expiry.")
    if any(not isinstance(request[k], str) for k in ("cluster", "namespace", "revision")):
        raise ValueError("Invalid identities.")
    if action == "remove" and not getattr(op.args, "approve_controller_removal", False):
        send("removal-disabled")
        return
    op.target = request.copy()
    def progress(state):
        # Helm can finish after the console restarts. A lost observer must
        # never convert a healthy release into a failed ownership marker.
        try:
            send(state)
        except OSError:
            pass
    op.progress = progress
    send("checking")
    op.check_review()
    if action is None:
        op.install()
    else:
        # Serve creates a fresh Operation per client but shares CLI flags.
        op.args = copy(op.args)
        op.args.operation = action
        op.args.expected_revision = revision
        op.maintenance = True
        op.check_marker(op.marker())
        if action == "remove":
            op.base_preflight()
            ownership(op, source)
            op.remove()
        else:
            transition(op)
    send("ready")


def handle_connection(op, conn):
    conn.settimeout(5)
    def send(state):
        conn.sendall((state + "\n").encode("ascii"))
    try:
        with conn.makefile("rb") as reader:
            line = reader.readline(2049)
        if len(line) > 2048 or not line.endswith(b"\n"):
            raise ValueError("Invalid request.")
        execute_review(op, json.loads(line), send)
    except (ValueError, TypeError, KeyError, OSError, subprocess.SubprocessError):
        # Subprocess errors may include server addresses and private output.
        send("failed" if op.target is not None else "rejected")


def serve(args):
    path = args.socket
    parent = path.parent.stat()
    if not path.is_absolute() or parent.st_uid != os.geteuid() or parent.st_mode & 0o077:
        raise ValueError("Use an absolute socket in a private directory owned by this user.")
    config_hash = hashlib.sha256(args.kubeconfig.read_bytes()).digest()
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as server:
        # Stop accepting work on SIGTERM. Finish an already accepted review
        # on its own connection before unlinking the socket.
        def stop(signum, frame):
            server.close()

        # A second worker must never replace the socket of an existing one.
        previous = signal.signal(signal.SIGTERM, stop)
        server.bind(str(path))
        try:
            path.chmod(0o600)
            server.listen(1)
            while server.fileno() != -1:
                try:
                    conn, _ = server.accept()
                except OSError:
                    if server.fileno() == -1:
                        break
                    raise
                with conn:
                    op = Operation(args)
                    op.config_hash = config_hash
                    try:
                        handle_connection(op, conn)
                    except OSError:
                        # The durable marker remains authoritative on disconnect.
                        pass
        finally:
            path.unlink(missing_ok=True)
            signal.signal(signal.SIGTERM, previous)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("operation", choices=["report", "ensure", "install", "remove", "serve", "upgrade", "rollback", "reconcile"])
    cli.add_argument("--expected-revision", type=int)
    cli.add_argument("--socket", type=Path)
    cli.add_argument("--kubeconfig", required=True, type=Path)
    cli.add_argument("--context", required=True)
    cli.add_argument("--approve-cluster-scope", action="store_true")
    cli.add_argument("--resume-interrupted", action="store_true",
                     help="Confirm the prior installer has stopped. Resume only when no release or partial resources exist.")
    cli.add_argument("--approve-controller-removal", action="store_true")
    cli.add_argument("--helm", default="helm")
    cli.add_argument("--keyring", type=Path)
    cli.add_argument("--chart-dir", type=Path)
    args = cli.parse_args()
    if args.operation != "report" and not args.approve_cluster_scope:
        cli.error("changing cluster resources requires --approve-cluster-scope")
    if args.operation == "remove" and (not args.approve_controller_removal or
                                       not args.expected_revision or args.expected_revision < 1):
        cli.error("removing controllers requires --approve-controller-removal and --expected-revision")
    if args.operation == "serve":
        if not args.socket or not args.chart_dir or not args.keyring or not args.context or args.resume_interrupted:
            cli.error("serve requires --socket, --chart-dir, --keyring and an explicit context; no resume")
        return serve(args)
    op = Operation(args)
    op.config_hash = hashlib.sha256(args.kubeconfig.read_bytes()).digest()
    if args.operation == "reconcile":
        if not args.expected_revision:
            cli.error("reconcile requires --expected-revision")
        result = reconcile(op)
    elif args.operation in ("upgrade", "rollback"):
        if not args.chart_dir or not args.keyring or not args.expected_revision or args.expected_revision < 1:
            cli.error("maintenance requires --expected-revision, --chart-dir and --keyring")
        result = transition(op)
    else:
        result = getattr(op, args.operation)()
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    try:
        main()
    except subprocess.CalledProcessError as error:
        sys.exit(error.stderr.strip() or "Cluster or Helm operation failed.")
    except (KeyError, OSError, ValueError, subprocess.TimeoutExpired) as error:
        sys.exit(str(error))
