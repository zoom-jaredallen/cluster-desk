"""Exercise disposable workload lifecycles on two explicitly selected nodes."""
import argparse
import contextlib
import json
from pathlib import Path
import re
import uuid

from milestones import Lab, UnexpectedStatus, require


def exercise(lab):
    ns = lab.args.namespace
    require(ns != "default" and not ns.startswith("kube-") and re.fullmatch("[a-z0-9-]+", ns),
            "use an existing disposable namespace")
    image = lab.args.image
    require(re.fullmatch(r"[a-z0-9./-]+@sha256:[0-9a-f]{64}", image),
            "supply a multi-platform BusyBox image pinned by digest")
    placements = {}
    for arch in ("arm64", "amd64"):
        node = getattr(lab.args, arch)
        p = lab.api("/workload-placement/nodes/" + node, global_path=True)
        require(p["architecture"] == arch and p["node"] == node, "unexpected placement")
        placements[arch] = p
    prefix = "desk-w-" + uuid.uuid4().hex[:10]
    with contextlib.ExitStack() as cleanup:
        def track(kind, result):
            name, uid = result["name"], result["uid"]
            require(name.startswith(prefix) and uid, "unexpected fixture identity")
            print("Created", kind, name, uid, flush=True)
            path = "/workloads/" + kind + "/" + name

            def review():
                obj = lab.api(path)
                require(obj["uid"] == uid, "fixture replaced")
                return obj

            def change(action, **fields):
                if action in ("restart", "rollback"):
                    controller = {"deployments": "Deployment", "daemonsets": "DaemonSet"}[kind]
                    endpoint = f"/operations/rollouts/{controller}/{name}"
                    current = lab.api(f"/operations/rollouts/{ns}/{controller}/{name}", global_path=True)
                    body = dict(operation=action, targetUid=uid, targetGeneration=current["workload"]["generation"], **fields)
                    checked = lab.api(endpoint, "POST", body)
                    body["confirm"] = dict(name=name, token=checked["token"], expires=checked["expires"])
                    return lab.api(endpoint, "POST", body, status=202)

                for attempt in range(4):
                    obj = review()
                    require(action in obj["actions"], f"{kind} cannot {action}: {obj['reason']}")
                    body = dict(uid=uid, resourceVersion=obj["resourceVersion"], confirmName=name,
                                action=action, **fields)
                    try:
                        return lab.api(path + "/actions", "POST", body, status=202)
                    except UnexpectedStatus as exc:
                        if exc.status != 409 or attempt == 3 or review()["resourceVersion"] == body["resourceVersion"]:
                            raise

            def remove():
                if lab.owned(kind, name, uid):
                    change("delete")
                    lab.wait("removal of " + name, lambda: not lab.owned(kind, name, uid))
            cleanup.callback(remove)
            return review, change, lambda: lab.owned(kind, name, uid).get("status", {})

        service = prefix + "-headless"
        obj = json.loads(lab.kube("create", "-f", "-", "-o", "json", manifest=dict(
            apiVersion="v1", kind="Service", metadata=dict(name=service, namespace=ns),
            spec=dict(clusterIP="None", ports=[dict(port=80)]))))
        cleanup.callback(lab.delete_owned, f"/api/v1/namespaces/{ns}/services/{service}", obj["metadata"]["uid"])
        for kind in ("pods", "deployments", "statefulsets", "daemonsets", "jobs", "cronjobs"):
            arch = "amd64" if kind == "deployments" else "arm64"
            name = prefix + "-" + kind
            data = dict(name=name, image=image, architecture=arch, placement=placements[arch],
                        args=["sleep", "600"], cpuMilli=30, memoryMiB=32)
            if kind in ("deployments", "statefulsets"):
                data["replicas"] = 1
            if kind == "statefulsets":
                data["serviceName"] = service
            if kind == "cronjobs":
                data.update(schedule="0 0 1 1 *", args=["echo", "workload-ok"])
            review, change, status = track(kind, lab.api("/workloads/" + kind, "POST", data, status=201))
            if kind == "pods":
                lab.wait("running Pod", lambda: status().get("phase") == "Running")
            elif kind == "deployments":
                lab.wait("ready Deployment", lambda: status().get("readyReplicas") == 1)
                change("scale", replicas=2)
                lab.wait("two replicas", lambda: status().get("readyReplicas") == 2)
                change("pause")
                change("resume")
                def revisions():
                    return lab.api(f"/operations/rollouts/{ns}/Deployment/{name}", global_path=True)["revisions"]

                rev = next(r for r in revisions() if r["current"])
                alt = image.replace("@", ":stable@")
                change("image", container="main", image=alt)
                lab.wait("image rollout", lambda: status().get("updatedReplicas") == 2 and
                         status().get("availableReplicas") == 2 and
                         any(r["uid"] == rev["uid"] and r["rollback"] for r in revisions()))
                selected = next(r for r in revisions() if r["uid"] == rev["uid"])
                change("rollback", revisionName=rev["name"], revisionUid=rev["uid"],
                       revisionVersion=selected["resourceVersion"])
                lab.wait("restored template", lambda: review()["containers"][0]["image"] == image)
                change("restart")
                change("scale", replicas=0)
                lab.wait("zero replicas", lambda: status().get("replicas", 0) == 0)
            elif kind == "statefulsets":
                lab.wait("ready StatefulSet", lambda: status().get("readyReplicas") == 1)
                change("scale", replicas=0)
            elif kind == "daemonsets":
                lab.wait("single-node DaemonSet", lambda: status().get("numberReady") == 1)
                change("restart")
            elif kind == "jobs":
                change("suspend")
                change("resume")
            else:
                change("suspend")
                change("schedule", schedule="0 1 1 1 *")
                _, _, job = track("jobs", change("run"))
                lab.wait("manual Job completion", lambda: job().get("succeeded") == 1)
                change("resume")
            print("PASS", kind, arch, flush=True)
    print("PASS workload cleanup", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("binary", "kubeconfig", "namespace", "arm64", "amd64", "image"):
        parser.add_argument("--" + flag, required=True, type=Path if flag in ("binary", "kubeconfig") else str)
    parser.add_argument("--timeout", type=int, default=180)
    lab = Lab(parser.parse_args())
    with lab.server():
        exercise(lab)
