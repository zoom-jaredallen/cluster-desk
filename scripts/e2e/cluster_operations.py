"""Exercise operations on a disposable namespace. Never change node scheduling."""

import argparse
import json
import subprocess
from pathlib import Path

from namespace_trial import NamespaceTrial, require, wait
from security_groups import READER

PATHS = {
    "pod": ("v1", "pods"),
    "deployment": ("apps/v1", "deployments"),
    "statefulset": ("apps/v1", "statefulsets"),
    "daemonset": ("apps/v1", "daemonsets"),
    "pdb": ("policy/v1", "poddisruptionbudgets"),
}


def blockers(data, arch):
    return {
        f["code"]
        for c in data["candidates"]
        if c["architecture"] == arch
        for f in c["findings"]
        if f["state"] == "blocker"
    }


def template():
    return {
        "metadata": {"labels": {"app": "trial"}},
        "spec": {
            "automountServiceAccountToken": False,
            "terminationGracePeriodSeconds": 1,
            "nodeSelector": {"kubernetes.io/arch": "arm64"},
            "securityContext": {
                "runAsNonRoot": True,
                "runAsUser": 65534,
                "seccompProfile": {"type": "RuntimeDefault"},
            },
            "containers": [
                {
                    "name": "reader",
                    "image": READER,
                    "command": ["sleep", "86400"],
                    "securityContext": {
                        "allowPrivilegeEscalation": False,
                        "readOnlyRootFilesystem": True,
                        "capabilities": {"drop": ["ALL"]},
                    },
                }
            ],
        },
    }


class Trial(NamespaceTrial):
    prefix = "desk-ops-"
    mark = "clusterdesk.local/operations-trial"

    def make(self, kind, name, spec):
        self.guard()
        key = kind.lower() if kind != "PodDisruptionBudget" else "pdb"
        obj = {
            "apiVersion": PATHS[key][0],
            "kind": kind,
            "metadata": {"name": name},
            "spec": spec,
        }
        uid = json.loads(self.k("create", "-f", "-", "-o", "json", body=obj))[
            "metadata"
        ]["uid"]
        self.state["objects"][key + "/" + name] = uid
        self.save()

    def remove(self, kind, name):
        uid = self.owned(kind, name)["metadata"]["uid"]
        api, plural = PATHS[kind]
        self.delete(
            ("/apis/" if "/" in api else "/api/")
            + api
            + "/namespaces/"
            + self.ns
            + "/"
            + plural
            + "/"
            + name,
            uid,
        )
        self.k("wait", "--for=delete", kind + "/" + name, "--timeout=120s")
        del self.state["objects"][kind + "/" + name]
        self.save()

    def ready(self):
        self.owned("deployment", "web")
        self.k("rollout", "status", "deployment/web", "--timeout=180s")

        def sole():
            pods = json.loads(self.k("get", "pods", "-l", "app=trial", "-o", "json"))[
                "items"
            ]
            return (
                len(pods) == 1
                and pods[0]["status"].get("phase") == "Running"
                and pods[0]
            )

        return wait("One running replica", sole)

    def setup(self):
        self.setup_namespace()
        selector = {"matchLabels": {"app": "trial"}}
        self.make(
            "Deployment",
            "web",
            {
                "replicas": 1,
                "selector": selector,
                "template": template(),
                "progressDeadlineSeconds": 30,
            },
        )
        self.make(
            "PodDisruptionBudget", "keep-one", {"minAvailable": 1, "selector": selector}
        )
        self.ready()

    def apply(self, path, body, name):
        review = self.api(path, body, (200,))
        confirm = {"name": name, "token": review["token"], "expires": review["expires"]}
        return self.api(path, dict(body, confirm=confirm), (202,))

    def policy(self, kind, action, entries=None):
        body = {"kind": kind, "action": action, "name": "trial"}
        key = kind.lower() + "/trial"
        if action != "create":
            m = self.owned(kind.lower(), "trial")["metadata"]
            body.update(targetUid=m["uid"], targetRevision=m["resourceVersion"])
        if entries:
            body.update(entries=entries)
        self.apply("namespaces/" + self.ns + "/operations/limits/change", body, "trial")
        if action == "create":
            self.remember(kind.lower(), "trial")
        if action == "delete":
            self.k("wait", "--for=delete", key, "--timeout=60s")
            del self.state["objects"][key]
            self.save()
        print(kind, action, flush=True)

    def admission(self):
        pod = {
            "apiVersion": "v1",
            "kind": "Pod",
            "metadata": {"name": "probe"},
            "spec": template()["spec"],
        }

        def dry():
            return self.k(
                "create", "--dry-run=server", "-f", "-", "-o", "json", body=pod
            )

        def defaulted():
            return (
                json.loads(dry())["spec"]["containers"][0]
                .get("resources", {})
                .get("requests", {})
                .get("cpu")
                == "25m"
            )

        for action, v in [("create", "10m"), ("update", "25m")]:
            self.policy(
                "LimitRange",
                action,
                [
                    {
                        "type": "Container",
                        "field": "defaultRequest",
                        "resource": "cpu",
                        "value": v,
                    }
                ],
            )
        wait("LimitRange applied to a new pod", defaulted)
        self.policy("ResourceQuota", "create", [{"resource": "pods", "value": "1"}])

        def full():
            return (
                self.owned("resourcequota", "trial")
                .get("status", {})
                .get("used", {})
                .get("pods")
                == "1"
            )

        wait("Quota accounts for the running replica", full)

        def denied():
            try:
                dry()
            except subprocess.CalledProcessError as e:
                require(
                    "exceeded quota" in (e.stderr or ""), "Unexpected dry-run rejection"
                )
                return True

        wait("Second pod rejected by quota", denied)
        self.policy("ResourceQuota", "update", [{"resource": "pods", "value": "2"}])

        def admitted():
            try:
                return dry()
            except subprocess.CalledProcessError as e:
                if "exceeded quota" not in (e.stderr or ""):
                    raise

        wait("Second pod admitted after quota increase", admitted)
        self.policy("ResourceQuota", "delete")
        self.policy("LimitRange", "delete")

    def recovery(self):
        old = self.ready()
        meta = self.owned("deployment", "web")["metadata"]
        detail = "operations/rollouts/" + self.ns + "/Deployment/web"
        change = "namespaces/" + self.ns + "/operations/rollouts/Deployment/web"
        before = next(r for r in self.api(detail)["revisions"] if r["current"])
        self.k(
            "patch",
            "deployment",
            "web",
            "--type=merge",
            "-p",
            json.dumps(
                {
                    "metadata": {k: meta[k] for k in ("uid", "resourceVersion")},
                    "spec": {
                        "template": {
                            "spec": {
                                "nodeSelector": {
                                    "clusterdesk.local/nonexistent": self.ns
                                }
                            }
                        }
                    },
                }
            ),
        )
        wait(
            "Rollout failure observed",
            lambda: any(
                c.get("reason") == "ProgressDeadlineExceeded"
                for c in self.owned("deployment", "web")["status"].get("conditions", [])
            ),
        )
        state = self.api(detail)
        require(
            state["pods"]
            and any(
                r["uid"] == before["uid"] and r["rollback"] for r in state["revisions"]
            ),
            "Missing failure or verified revision",
        )
        selected = next(r for r in state["revisions"] if r["uid"] == before["uid"])
        common = {
            "targetUid": meta["uid"],
            "targetGeneration": state["workload"]["generation"],
        }
        self.apply(
            change,
            dict(
                common,
                operation="rollback",
                revisionName=before["name"],
                revisionUid=before["uid"],
                revisionVersion=selected["resourceVersion"],
            ),
            "web",
        )
        self.ready()
        require(
            self.owned("deployment", "web")["spec"]["template"]["spec"]["nodeSelector"]
            == template()["spec"]["nodeSelector"],
            "Template not recovered",
        )
        common["targetGeneration"] = self.api(detail)["workload"]["generation"]
        self.apply(change, dict(common, operation="restart"), "web")
        require(
            self.ready()["metadata"]["uid"] != old["metadata"]["uid"],
            "No replacement pod",
        )
        print("Rollback and restart verified")

    def controllers(self):
        # Restrict the DaemonSet to one exact node even if host labels are duplicated.
        node = self.ready()["spec"]["nodeName"]
        for kind in ("StatefulSet", "DaemonSet"):
            name = kind.lower()
            pod = template()
            labels = {"app": name}
            pod["metadata"]["labels"] = labels
            pod["spec"]["affinity"] = {
                "nodeAffinity": {
                    "requiredDuringSchedulingIgnoredDuringExecution": {
                        "nodeSelectorTerms": [
                            {
                                "matchFields": [
                                    {
                                        "key": "metadata.name",
                                        "operator": "In",
                                        "values": [node],
                                    }
                                ]
                            }
                        ]
                    }
                }
            }
            spec = {"selector": {"matchLabels": labels}, "template": pod}
            if kind == "StatefulSet":
                spec.update(serviceName=name, replicas=1)
            self.make(kind, name, spec)
            uid = self.owned(name, name)["metadata"]["uid"]

            def ready_identity():
                pods = json.loads(
                    self.k("get", "pods", "-l", "app=" + name, "-o", "json")
                )["items"]
                if len(pods) != 1:
                    return None
                p = pods[0]
                require(
                    any(ref["uid"] == uid for ref in p["metadata"]["ownerReferences"]),
                    "Unexpected owner",
                )
                if any(
                    c["type"] == "Ready" and c["status"] == "True"
                    for c in p["status"].get("conditions", [])
                ):
                    return p["metadata"]["uid"]

            old = wait(kind + " ready", ready_identity)
            target = kind + "/" + name
            path = "operations/rollouts/" + self.ns + "/" + target
            wait(kind + " revision visible", lambda: self.api(path)["revisions"])
            self.apply(
                "namespaces/" + self.ns + "/operations/rollouts/" + target,
                {
                    "operation": "restart",
                    "targetUid": uid,
                    "targetGeneration": self.api(path)["workload"]["generation"],
                },
                name,
            )
            wait(
                kind + " replacement ready", lambda: ready_identity() not in (None, old)
            )
            self.remove(name, name)

    def pending(self):
        spec = template()["spec"]
        spec["containers"][0]["resources"] = {"requests": {"cpu": "1000"}}
        self.make("Pod", "pending", spec)
        self.check()

    def check(self):
        live = self.ready()
        uid = self.owned("pod", "pending")["metadata"]["uid"]

        def blocked():
            data = self.api(
                "operations/pods/pending?namespace=" + self.ns + "&uid=" + uid
            )
            return (
                "insufficient-cpu" in blockers(data, "arm64")
                and "architecture" in blockers(data, "amd64")
                and any(
                    "insufficient-cpu" in e.get("codes", []) for e in data["events"]
                )
            )

        wait("Scheduler evidence, ARM capacity and AMD placement mismatch", blocked, 90)

        def budget():
            node = self.api("operations/nodes/" + live["spec"]["nodeName"])
            return any(
                p["pod"]["uid"] == live["metadata"]["uid"]
                and p["evictionState"] == "blocked"
                and any(
                    b["name"] == "keep-one" and b["disruptionsAllowed"] == 0
                    for b in p["budgets"]
                )
                for p in node["pods"]
            )

        wait("Budget blocks voluntary disruption", budget, 90)

    def finish(self):
        for kind in ("resourcequota", "limitrange"):
            if kind + "/trial" in self.state["objects"]:
                self.policy(kind, "delete")
        for kind, name in [
            ("pod", "pending"),
            ("statefulset", "statefulset"),
            ("daemonset", "daemonset"),
            ("pdb", "keep-one"),
            ("deployment", "web"),
        ]:
            if kind + "/" + name in self.state["objects"]:
                self.remove(kind, name)
        wait(
            "Controller dependants removed",
            lambda: (
                not self.k("get", "pods,replicasets,controllerrevisions", "-o", "name")
            ),
        )
        self.cleanup()


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "stage",
        choices=[
            "setup",
            "admission",
            "recovery",
            "controllers",
            "pending",
            "check",
            "finish",
        ],
    )
    p.add_argument("--kubeconfig", required=True)
    p.add_argument("--work", type=Path, required=True)
    p.add_argument("--port", type=int, required=True)
    args = p.parse_args()
    getattr(Trial(args), args.stage)()
