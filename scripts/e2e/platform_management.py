"""Opt-in management checks. Requires Flux, a disposable scope and namespace creation."""
import argparse
import contextlib
import json
from pathlib import Path
import re
import uuid

from milestones import Lab, UnexpectedStatus, record, require


def exercise(lab):
    ns = lab.args.namespace
    require(ns != "default" and not ns.startswith("kube-") and re.fullmatch("[a-z0-9-]+", ns), "use a disposable scope")
    require(re.fullmatch(r"[a-z0-9./-]+@sha256:[0-9a-f]{64}", lab.args.image), "pin a BusyBox image")
    name = "desk-test-" + uuid.uuid4().hex[:10]
    marker = "synthetic-test-" + uuid.uuid4().hex
    with contextlib.ExitStack() as cleanup:
        def create(kind, suffix="", **fields):
            target = name + suffix
            cluster = kind == "namespaces"
            workload = kind == "deployments"
            path = "/managed-namespaces" if cluster else ("/workloads/" if workload else "/management/") + kind
            def api(*args, **kwargs):
                result = lab.api(*args, global_path=cluster, **kwargs)
                require(marker not in json.dumps(result), "unexpected private field")
                return result
            body = dict(name=target, **fields)
            if not workload:
                body["action"] = "create"
            obj = api(path, "POST", body, status=201 if workload else 202)
            uid = record(kind, target, obj["uid"])
            def review():
                v = api(path+"/"+target) if workload else api(path+"?name="+target)["items"][0]
                require(v["uid"] == uid, "fixture replaced")
                return v
            def change(action, **params):
                for attempt in range(5):
                    v = review()
                    require(action in v["actions"], f"{kind} cannot {action}")
                    payload = dict(action=action, uid=uid, resourceVersion=v["resourceVersion"], confirmName=target, **params)
                    if cluster and action == "delete":
                        payload["reviewToken"] = v["reviewToken"]
                    if not workload:
                        payload["name"] = target
                    try:
                        return api(path+"/"+target+"/actions" if workload else path, "POST", payload, status=202)
                    except UnexpectedStatus as exc:
                        if exc.status != 409 or attempt == 4:
                            raise
            def remove():
                change("delete")
                lab.wait("remove "+kind, lambda: not lab.kube("get",kind,target,"--ignore-not-found","-o","name").strip())
            cleanup.callback(remove)
            return review, change

        view, change = create("namespaces", description="Temporary qualification")
        change("update", description="Checked")
        require(view()["detail"] == "Checked", "namespace description")
        print("PASS namespace lifecycle")
        view, change = create("configmaps", data={"mode":"before"})
        change("update", data={"mode":"ready"})
        require(view()["data"] == {"mode":"ready"}, "configuration update")
        view, change = create("secrets", data={"old":"dummy"})
        change("update", data={"test":marker})
        require("data" not in view(), "Secret projection")
        print("PASS ConfigMap editing and write-only rotation")
        placement = lab.api("/workload-placement/nodes/"+lab.args.arm64, global_path=True)
        settings = {
            "container": {
                "env":[{"name":"MODE","valueFrom":{"configMapKeyRef":{"name":name,"key":"mode"}}},
                       {"name":"TEST","valueFrom":{"secretKeyRef":{"name":name,"key":"test"}}}],
                "volumeMounts":[{"name":"config","mountPath":"/settings","readOnly":True}],
                "readinessProbe":{"httpGet":{"path":"/","port":8080},"periodSeconds":2},
                "resources":{"requests":{"cpu":"10m","memory":"8Mi"},"limits":{"memory":"32Mi"}}},
            "volumes":[{"name":"config","configMap":{"name":name}}],
            "sidecars":[{"name":"helper","image":lab.args.image,"args":["sleep","1800"]}]}
        command = 'test "$MODE" = ready && test -n "$TEST" && test "$(cat /settings/mode)" = ready && mkdir /tmp/www && echo ok >/tmp/www/index.html && exec httpd -f -p 8080 -h /tmp/www'
        view, change = create("deployments", image=lab.args.image, architecture="arm64", placement=placement,
                              replicas=1,args=["sh","-c",command],advanced=json.dumps(settings))
        def ready():
            obj = lab.owned("deployments",name,view()["uid"])
            status = obj.get("status",{})
            return (status.get("observedGeneration")==obj["metadata"]["generation"] and
                    status.get("updatedReplicas")==status.get("availableReplicas")==status.get("replicas")==1)
        lab.wait("advanced Deployment",ready)
        change("configure",container="main",advanced=json.dumps({"container":{"livenessProbe":{"tcpSocket":{"port":8080}}}}))
        lab.wait("updated Deployment",ready)
        print("PASS references, mount, probes, resource settings, sidecar and edited rollout")
        repo = json.loads(lab.kube("create","-f","-","-o","json",manifest={
            "apiVersion":"source.toolkit.fluxcd.io/v1","kind":"HelmRepository","metadata":{"name":name,"namespace":ns},
            "spec":{"interval":"1h","url":"https://stefanprodan.github.io/podinfo"}}))
        cleanup.callback(lab.delete_owned, f"/apis/source.toolkit.fluxcd.io/v1/namespaces/{ns}/helmrepositories/{name}",
                         record("helmrepositories",name,repo["metadata"]["uid"]))
        values = {"nodeSelector":{"kubernetes.io/hostname":lab.args.arm64},"tolerations":placement.get("tolerations",[]),
                  "replicaCount":1,"resources":{"requests":{"cpu":"20m","memory":"32Mi"}}}
        create("configmaps","-values",data={"values.yaml":json.dumps(values)})
        chart = dict(source=ns+"/"+name,chart="podinfo",values=name+"-values")
        release, change = create("helmreleases","-web",version="6.9.1",**chart)
        def installed(version):
            v = release()
            obj = lab.owned("helmreleases",name+"-web",v["uid"])
            history = obj.get("status",{}).get("history",[])
            return (v["status"]=="Ready" and v["version"]==version and history and
                    history[0]["chartVersion"]==version and history[0]["status"]=="deployed")
        lab.wait("Helm install",lambda:installed("6.9.1"))
        print("PASS Helm install")
        change("suspend")
        require(release()["status"]=="Suspended","release suspension")
        change("resume")
        change("reconcile")
        change("update",version="6.9.2",**chart)
        lab.wait("Helm upgrade",lambda:installed("6.9.2"))
        print("PASS suspend, resume, reconcile and upgrade")
        change("rollback",version="6.9.1")
        lab.wait("restore chart version",lambda:installed("6.9.1"))
        print("PASS previous chart version")
    print("PASS uninstall and cleanup")


if __name__ == "__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for flag in ("binary","kubeconfig","namespace","arm64","image"):
        parser.add_argument("--"+flag,required=True,type=Path if flag in ("binary","kubeconfig") else str)
    parser.add_argument("--timeout",type=int,default=300)
    lab=Lab(parser.parse_args())
    with lab.server():
        exercise(lab)
