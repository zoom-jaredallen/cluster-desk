"""Install, exercise and remove an independently signed viewer against real cert-manager."""
import base64
import json
from pathlib import Path
import subprocess
import tempfile

from sandbox import Sandbox, parser


def run():
    cli = parser(__doc__)
    cli.add_argument("--image", required=True, help="repository@sha256:digest")
    cli.add_argument("--openssl", default="openssl", help="OpenSSL 3")
    args = cli.parse_args()
    repository, digest = args.image.split("@", 1)
    root = Path(__file__).resolve().parents[2]
    box = Sandbox(args)
    with box.namespace() as ns, tempfile.TemporaryDirectory() as tmp:
        args.app_namespace = ns
        key = Path(tmp) / "key"
        public = Path(tmp) / "public.pem"
        subprocess.run([args.openssl, "genpkey", "-algorithm", "ED25519", "-out", key], check=True)
        subprocess.run([args.openssl, "pkey", "-in", key, "-pubout", "-out", public], check=True)
        files = []
        def package(name, data):
            path = Path(tmp) / (name + ".json")
            path.write_bytes(data)
            sig = subprocess.check_output([args.openssl, "pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", path])
            signature = Path(str(path) + ".sig")
            signature.write_bytes(base64.b64encode(sig))
            files.extend(["--from-file=" + str(path), "--from-file=" + str(signature)])

        package("backups", (root / "examples/modules/backups.json").read_bytes())
        for name, kind in [("issuers", "Issuer"), ("mismatch", "WrongKind")]:
            resource = dict(group="cert-manager.io", version="v1", resource="issuers", kind=kind,
                            columns={"Created": "metadata.creationTimestamp", "Phase": "status.phase"})
            package(name, json.dumps(dict(apiVersion="clusterdesk.local/v1", name=name, resources=[resource])).encode())
        box.kube("-n", ns, "create", "configmap", "packages", *files)
        box.kube("-n", ns, "create", "configmap", "trust", "--from-file=" + str(public))
        box.create(dict(apiVersion="cert-manager.io/v1", kind="Issuer", metadata={"name": "example"},
                        spec={"selfSigned": {}}), ns)
        token = box.identity(ns, [{"apiGroups": ["cert-manager.io"], "resources": ["issuers"], "verbs": ["list"]}])
        helm = ["helm", "--kubeconfig", str(args.kubeconfig), "-n", ns, "upgrade", "--install", args.release,
                str(root / "deploy/chart"), "--wait", "--set", "image.repository=" + repository, "--set", "image.digest=" + digest]
        subprocess.run(helm + ["--set", "modulesConfigMap=packages,moduleTrustConfigMap=trust"], check=True)
        path = "/api/v1/modules/"
        with box.forward():
            result = box.request(token, "GET", path + "issuers?namespace=" + ns)
            row, = result["items"]
            if row["name"] != "example" or not row["fields"]["Created"] or row["fields"]["Phase"]:
                raise RuntimeError("Unexpected missing-field projection")
            box.request(token, "GET", path + "issuers?namespace=default", expected=403)
            box.request(token, "GET", path + "mismatch?namespace=" + ns, expected=422)
            if "velero-backups" not in box.request(token, "GET", "/api/v1/capabilities")["modules"]:
                raise RuntimeError("Signed example missing")
        subprocess.run(helm + ["--reset-values"], check=True)
        with box.forward():
            box.request(token, "GET", path + "issuers?namespace=" + ns, expected=404)
        box.kube("-n", ns, "get", "issuer", "example")
        print("PASS signed install, missing field, RBAC, incompatible kind, independent removal")


if __name__ == "__main__":
    run()
