"""Check real Kubernetes namespace authorization and watch revocation through Cluster Desk."""
import concurrent.futures
import http.client
import json
import time

from sandbox import Sandbox, parser


def stream(box, token, ns):
    conn = http.client.HTTPConnection("127.0.0.1", box.port, timeout=95)
    conn.request("GET", "/api/v1/events?namespace=" + ns, headers={"Authorization": "Bearer " + token})
    response = conn.getresponse()
    if response.status != 200:
        raise RuntimeError("watch returned " + str(response.status))
    return conn, response


def invalidation(response):
    while line := response.readline():
        if line.startswith(b"data: "):
            data = json.loads(line[6:])
            if data != {"resources": ["disks"]}:
                raise RuntimeError("unexpected namespace watch message: " + str(data))
            return True
    return False


def run(box):
    with box.namespace() as a, box.namespace() as b:
        tokens = []
        for ns in (a, b):
            rules = [{"apiGroups": ["cdi.kubevirt.io"], "resources": ["datavolumes"],
                      "verbs": ["get", "list", "watch"]}]
            tokens.append(box.identity(ns, rules))
            # An unprovided class holds this inventory fixture pending without an upload pod.
            box.create({"apiVersion": "cdi.kubevirt.io/v1beta1", "kind": "DataVolume",
                        "metadata": {"name": ns}, "spec": {"source": {"upload": {}},
                        "storage": {"storageClassName": "desk-e2e-unprovided",
                                    "accessModes": ["ReadWriteOnce"], "volumeMode": "Filesystem",
                                    "resources": {"requests": {"storage": "1Gi"}}}}}, ns)
        box.request(None, "GET", "/api/v1/inventory?namespace=" + a, expected=401)
        for token, own, other in ((tokens[0], a, b), (tokens[1], b, a)):
            rows = box.request(token, "GET", "/api/v1/inventory?namespace=" + own)["disks"]
            if [(row["namespace"], row["name"]) for row in rows] != [(own, own)]:
                raise RuntimeError("incorrect scoped inventory")
            box.request(token, "GET", "/api/v1/inventory?namespace=" + other, expected=403)
            box.request(token, "GET", f"/api/v1/namespaces/{own}/uploads/{own}")
            box.request(token, "GET", f"/api/v1/namespaces/{other}/uploads/{other}", expected=403)
            box.request(token, "POST", f"/api/v1/namespaces/{other}/vms/{other}/consoles/serial/tickets",
                        expected=403)
        print("PASS two scoped inventory and detail reads, reciprocal 403s, anonymous 401, console denial", flush=True)
        conn, events = stream(box, tokens[0], a)
        try:
            if not invalidation(events):
                raise RuntimeError("watch closed before initial snapshot")
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as workers:
                next_event = workers.submit(invalidation, events)
                box.kube("-n", b, "annotate", "dv/" + b, "e2e=other")
                time.sleep(2)
                if next_event.done():
                    raise RuntimeError("unexpected invalidation during other namespace mutation")
                box.kube("-n", a, "annotate", "dv/" + a, "e2e=own")
                if not next_event.result(timeout=12):
                    raise RuntimeError("missing own-namespace invalidation")
                box.kube("-n", a, "delete", "rolebinding", "operator")
                box.request(tokens[0], "GET", f"/api/v1/namespaces/{a}/uploads/{a}", expected=403)
                start = time.monotonic()
                while invalidation(events):
                    if time.monotonic() - start > 90:
                        raise RuntimeError("revoked subscription remained open")
                print(f"PASS cross-namespace event isolation, own-object event, revocation closed SSE in {time.monotonic()-start:.1f}s", flush=True)
        finally:
            conn.close()
        conn, events = stream(box, tokens[0], a)
        try:
            if invalidation(events):
                raise RuntimeError("revoked caller received an invalidation on reconnect")
        finally:
            conn.close()
        conn, events = stream(box, tokens[1], b)
        try:
            if not invalidation(events):
                raise RuntimeError("authorized reconnect lacked snapshot")
        finally:
            conn.close()
        print("PASS denied and authorized reconnect", flush=True)


if __name__ == "__main__":
    box = Sandbox(parser(__doc__).parse_args())
    with box.forward():
        run(box)
