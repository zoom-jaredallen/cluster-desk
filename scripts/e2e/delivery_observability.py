"""Exercise a pinned public Flux source in a disposable namespace via loopback."""

import argparse
import json
import re
from pathlib import Path

from namespace_trial import NamespaceTrial, require, wait

SOURCE = "gitrepositories.source.toolkit.fluxcd.io"
SYNC = "kustomizations.kustomize.toolkit.fluxcd.io"
MARKER = "cluster-desk-delivery-signal"
RBAC = "rbac.authorization.k8s.io/v1"
RESOURCES = [
    ("serviceaccounts", "v1", "ServiceAccount"),
    ("roles", RBAC, "Role"),
    ("rolebindings", RBAC, "RoleBinding"),
    (SOURCE, "source.toolkit.fluxcd.io/v1", "GitRepository"),
    (SYNC, "kustomize.toolkit.fluxcd.io/v1", "Kustomization"),
    ("deployments", "apps/v1", "Deployment"),
]


class Trial(NamespaceTrial):
    prefix = "desk-delivery-"
    mark = "clusterdesk.local/delivery-trial"

    def setup(self):
        sha = self.args.commit
        require(
            sha and re.fullmatch("[a-f0-9]{40}", sha),
            "Pin a reviewed Cluster Desk commit",
        )
        self.setup_namespace()
        docs = [
            {"automountServiceAccountToken": False},
            {
                "rules": [
                    {
                        "apiGroups": ["apps"],
                        "resources": ["deployments"],
                        "verbs": ["get", "list", "watch", "create", "patch"],
                    }
                ]
            },
            {
                "subjects": [
                    {"kind": "ServiceAccount", "name": "signal", "namespace": self.ns}
                ],
                "roleRef": {
                    "apiGroup": "rbac.authorization.k8s.io",
                    "kind": "Role",
                    "name": "signal",
                },
            },
            {
                "spec": {
                    "url": "https://github.com/zoom-jaredallen/cluster-desk",
                    "ref": {"branch": "main", "commit": sha},
                    "interval": "1h",
                }
            },
            {
                "spec": {
                    "path": "./scripts/e2e/delivery-source",
                    "targetNamespace": self.ns,
                    "serviceAccountName": "signal",
                    "sourceRef": {"kind": "GitRepository", "name": "signal"},
                    "interval": "1h",
                    "prune": False,
                    "deletionPolicy": "Orphan",
                }
            },
        ]
        for (resource, version, kind), fields in zip(RESOURCES, docs):
            self.guard()
            obj = json.loads(
                self.k(
                    "create",
                    "-f",
                    "-",
                    "-o",
                    "json",
                    body={
                        "apiVersion": version,
                        "kind": kind,
                        "metadata": {"name": "signal", "namespace": self.ns},
                        **fields,
                    },
                )
            )
            self.state["objects"][resource + "/signal"] = obj["metadata"]["uid"]
            self.save()
        self.k("wait", "--for=condition=ready", SYNC + "/signal", "--timeout=240s")
        self.k("rollout", "status", "deployment/signal", "--timeout=180s")
        self.remember_deployment()

    def remember_deployment(self):
        labels = self.get("deployments", "signal")["metadata"]["labels"]
        require(
            all(
                labels.get("kustomize.toolkit.fluxcd.io/" + k) == v
                for k, v in [("name", "signal"), ("namespace", self.ns)]
            ),
            "Unexpected deployment owner",
        )
        self.remember("deployments", "signal")

    def reconcile(self):
        k = self.owned(SYNC, "signal")["metadata"]
        endpoint = f"namespaces/{self.ns}/delivery/Kustomization/signal"
        self.api(endpoint)
        body = {x: k[x] for x in ("uid", "resourceVersion")}
        path = endpoint + "/reconcile"
        self.api(path, {**body, "resourceVersion": "1"}, expected=(409,))
        review = self.api(path, body)
        require(review["state"] == "review", "Expected review")
        confirm = {x: review[x] for x in ("token", "expires", "requestedAt")}
        body["confirm"] = {**confirm, "name": "signal"}
        require(self.api(path, body)["state"] == "accepted", "Request failed")
        self.api(path, body, expected=(409,))
        wait(
            "Flux handled the reviewed request",
            lambda: (
                self.owned(SYNC, "signal")["status"].get("lastHandledReconcileAt")
                == confirm["requestedAt"]
            ),
        )

    def inventory(self):
        uid = self.owned(SYNC, "signal")["metadata"]["uid"]
        (item,) = self.api(
            f"drift/inventory?namespace={self.ns}&name=signal&uid={uid}"
        )["items"]
        require(
            item["state"] == "owned"
            and item["uid"] == self.state["objects"]["deployments/signal"],
            "Inventory ownership",
        )
        return item["fingerprint"]

    def verify(self):
        m = self.owned("deployments", "signal")["metadata"]
        desired = {
            "apiVersion": "apps/v1",
            "kind": "Deployment",
            "metadata": {"namespace": self.ns, "name": "signal"},
            "spec": {"revisionHistoryLimit": 4},
        }

        def diff():
            return self.api(
                "drift/compare", {"uid": m["uid"], "manifest": json.dumps(desired)}
            )["different"]

        require(diff() == 0, "Unexpected initial drift")
        before = self.inventory()
        patch = [
            {"op": "test", "path": "/metadata/" + key, "value": m[key]}
            for key in ("uid", "resourceVersion")
        ]
        patch.append(
            {"op": "replace", "path": "/spec/revisionHistoryLimit", "value": 5}
        )
        self.guard()
        self.k(
            "patch",
            "deployment",
            "signal",
            "--type=json",
            "--field-manager=flux-client-side-apply",
            "-p",
            json.dumps(patch),
        )
        require(diff() == 1 and self.inventory() != before, "Missed drift")
        self.reconcile()
        wait(
            "Flux restored the selected field and fingerprint",
            lambda: diff() == 0 and self.inventory() == before,
        )
        self.observe()

    def observe(self):
        self.owned("deployments", "signal")
        (pod,) = json.loads(
            self.k("get", "pods", "-l", "app=delivery-signal", "-o", "json")
        )["items"]
        name, uid = pod["metadata"]["name"], pod["metadata"]["uid"]
        target = {"namespace": self.ns, "pod": name, "uid": uid, "container": "reader"}
        for fields in [
            {"source": "pods", "targets": [target]},
            {"source": "archive", "range": "15m", "pod": name, "container": "reader"},
        ]:

            def found(fields=fields):
                result = self.api(
                    "logbook/search", dict(namespace=self.ns, text=MARKER, **fields)
                )
                return any(
                    row["namespace"] == self.ns
                    and row["pod"] == name
                    and MARKER in row["text"]
                    for row in result["lines"]
                )

            wait(fields["source"] + " marker found", found)

        def history():
            report = self.api(
                f"operations/resource-history?namespace={self.ns}&pod={name}&uid={uid}&window=1h"
            )
            return {"cpu", "memory"} <= {
                s["metric"]
                for s in report["series"]
                if any(x.get("value") is not None for x in s["samples"])
            }

        wait("Pod CPU and memory history available", history, seconds=480)

    def teardown(self):
        for i in [4, 3, 5, 2, 1, 0]:
            resource, version, _ = RESOURCES[i]
            if not self.k(
                "get", resource, "signal", "--ignore-not-found", "-o", "name"
            ):
                continue
            if i == 5:
                self.remember_deployment()
            uid = self.owned(resource, "signal")["metadata"]["uid"]
            base = "/api/" if version == "v1" else "/apis/"
            plural = resource.split(".", 1)[0]
            self.delete(f"{base}{version}/namespaces/{self.ns}/{plural}/signal", uid)
            self.k("wait", "--for=delete", resource + "/signal", "--timeout=180s")
        self.k(
            "wait",
            "--for=delete",
            "pods",
            "-l",
            "app=delivery-signal",
            "--timeout=120s",
        )
        self.cleanup()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=["setup", "verify", "observe", "teardown"])
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--kubeconfig", required=True)
    parser.add_argument("--port", type=int, default=18814)
    parser.add_argument("--commit")
    args = parser.parse_args()
    getattr(Trial(args), args.stage)()
