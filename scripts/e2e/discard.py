"""Check CDI upload deletion and stale identity rejection in a disposable namespace."""
from sandbox import Sandbox, parser, until


def run(args):
    box = Sandbox(args)
    with box.forward(), box.namespace() as ns:
        token = box.identity(ns, [
            dict(apiGroups=["cdi.kubevirt.io"], resources=["datavolumes"],
                 verbs=["create", "get", "delete"]),
        ])
        root = f"/api/v1/namespaces/{ns}/uploads"
        spec = dict(name="discard", format="ISO", capacityGiB=1,
                    storageClass=args.storage_class, volumeMode="Filesystem")
        uid = box.request(token, "POST", root, spec, expected=201)["uid"]
        path = root + "/discard"
        until(lambda: box.request(token, "GET", path).get("canDiscard"), 90, "eligible upload")
        box.request(token, "DELETE", path, headers={"X-ClusterDesk-Disk-UID": "stale"}, expected=409)
        box.request(token, "DELETE", path, headers={"X-ClusterDesk-Disk-UID": uid}, expected=202)
        until(lambda: not box.kube("-n", ns, "get", "dv/discard", "--ignore-not-found", "-o", "name"),
              90, "DataVolume deletion")
        print("PASS stale UID rejected and current unfinished DataVolume removed", flush=True)


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--storage-class", required=True, help="Prefer a WaitForFirstConsumer class")
    run(cli.parse_args())
