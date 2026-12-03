"""Check stopped VM network edits. The test never starts a guest or creates a host bridge."""
import json
from sandbox import Sandbox, parser, until


def run(args):
    box = Sandbox(args)
    with box.forward(), box.namespace() as ns:
        token = box.identity(ns, [
            dict(apiGroups=["kubevirt.io"], resources=["virtualmachines"], verbs=["get", "patch"]),
            dict(apiGroups=["kubevirt.io"], resources=["virtualmachineinstances"], verbs=["get"]),
            dict(apiGroups=["k8s.cni.cncf.io"], resources=["network-attachment-definitions"], verbs=["get", "list"]),
        ])
        config = dict(cniVersion="0.3.1", type="bridge", bridge="desk-fixture")
        box.create(dict(apiVersion="k8s.cni.cncf.io/v1", kind="NetworkAttachmentDefinition",
                        metadata=dict(name="blue"), spec=dict(config=json.dumps(config))), ns)
        guest = dict(architecture=args.arch, networks=[dict(name="default", pod={})],
                     domain=dict(resources=dict(requests=dict(memory="512Mi")),
                                 devices=dict(interfaces=[dict(name="default", masquerade={})])))
        box.create(dict(apiVersion="kubevirt.io/v1", kind="VirtualMachine", metadata=dict(name="guest"),
                        spec=dict(runStrategy="Halted", template=dict(spec=guest))), ns)
        def vm():
            return json.loads(box.kube("-n", ns, "get", "vm/guest", "-o", "json"))
        until(lambda: vm().get("status", {}).get("printableStatus") == "Stopped", 90, "halted guest")
        path = "/api/v1/namespaces/" + ns + "/vms/guest/networks"
        headers = {"X-ClusterDesk-VM-UID": vm()["metadata"]["uid"]}

        def read():
            return box.request(token, "GET", path, headers=headers)

        def change(body, expected):
            box.request(token, "PATCH", path, body, headers=headers, expected=expected)

        before = read()
        nad = next(a for a in before["attachments"] if a["name"] == "blue")
        add = dict(resourceVersion=before["resourceVersion"], action="add", name="data",
                   attachment="blue", attachmentUID=nad["uid"], attachmentVersion=nad["resourceVersion"])
        change(dict(add, attachmentUID="stale"), 409)
        change(add, 204)
        current = read()
        if not any(i["name"] == "data" and i["removable"] for i in current["interfaces"]):
            raise RuntimeError("secondary interface missing or not removable")
        remove = dict(resourceVersion=current["resourceVersion"], action="remove", name="data")
        change(dict(remove, name="default"), 422)
        change(remove, 204)
        if read()["interfaces"] != before["interfaces"]:
            raise RuntimeError("original interfaces changed")
        print("PASS secondary interface round trip, default protection and stale attachment refusal")


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--arch", choices=["arm64", "amd64"], required=True)
    run(cli.parse_args())
