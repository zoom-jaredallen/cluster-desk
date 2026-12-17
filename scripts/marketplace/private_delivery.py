"""Private deployment adapter. Only the host's paired catalog mounts can change."""

import io
import json
import os
import secrets
import shlex
import shutil
import subprocess
import tarfile
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path

from private_snapshot import b64, baseline, decode
from private_watch import LABS, check, read
from render import canonical, digest

HOST = "cluster-desk"
ACCOUNT = "system:serviceaccount:cluster-desk:cluster-desk"
KUBE = [
    "kubectl",
    "--kubeconfig=" + str(Path.home() / ".kube/kubelab.yaml"),
    "--context=default",
]
PATH = "clusters/k3s-radxa-cluster/apps/cluster-desk/helmrelease.yaml"
REMOTE = "https://github.com/zoom-jaredallen/kubelab.git"


def call(args, data=None, timeout=90, **kw):
    return subprocess.check_output(args, input=data, timeout=timeout, **kw)


def kube(home, lab, args, data=None):
    check(lab in LABS, "unknown lab")
    cmd = ["-n", HOST, *args, "-o", "json"]
    if lab == "pi5":
        command = "sudo -n k3s kubectl " + shlex.join(cmd)
        if data:
            command = (
                "printf %s " + shlex.quote(b64(data)) + " | base64 -d | " + command
            )
        return json.loads(
            call([home / "pi"], ("set -eo pipefail\n" + command + "\n").encode())
        )
    uid = call(KUBE + ["get", "ns", "kube-system", "-o", "jsonpath={.metadata.uid}"])
    check(digest(uid)[7:17] == "900ac69225", "Kubelab identity changed")
    return json.loads(call(KUBE + cmd, data))


def verify_mounts(expected, spec, container):
    # The ConfigMaps can outlive a Helm upgrade that drops their bindings.
    for key in ("env", "volumeMounts", "volumes"):
        source = spec if key == "volumes" else container
        for row in expected[key]:
            matches = [
                item for item in source.get(key, []) if item["name"] == row["name"]
            ]
            check(len(matches) == 1, "mount drift")
            if key == "volumes":
                projected = matches[0].get("configMap", {}).copy()
                # Kubernetes defaults the mode when the chart leaves it unset.
                if (
                    "defaultMode" not in row["configMap"]
                    and projected.get("defaultMode") == 420
                ):
                    del projected["defaultMode"]
                check(projected == row["configMap"], "mount drift")
            else:
                check(matches[0] == row, "mount drift")


def guard(home, lab, folder):
    expected = read(folder / "mount.json")
    deploy = kube(home, lab, ["get", "deploy", HOST])
    spec = deploy["spec"]["template"]["spec"]
    container = spec["containers"][0]
    check(
        container["image"] == (home / lab / "image").read_text().strip()
        and deploy["status"].get("readyReplicas") == 1
        and deploy["status"].get("updatedReplicas") == 1
        and deploy["status"]["observedGeneration"] == deploy["metadata"]["generation"],
        "host drift",
    )
    verify_mounts(expected, spec, container)
    for cm in read(folder / "maps.json"):
        live = kube(home, lab, ["get", "configmap", cm["metadata"]["name"]])
        check(
            live["immutable"] and live["binaryData"] == cm["binaryData"],
            "revoked or changed input",
        )
    return deploy["metadata"]["generation"]


@contextmanager
def proxy(home, lab, socket):
    if lab == "pi5":
        remote = "/tmp/cd-watch-" + secrets.token_hex(12)
        args = shlex.split((home / "pi").read_text().splitlines()[1])[1:]
        identity = args.pop()
        check(
            identity.endswith("bash -se") and "kube-system" in identity,
            "missing identity check",
        )
        args[1:1] = [
            "-oExitOnForwardFailure=yes",
            "-L",
            str(socket) + ":" + remote + "/k",
        ]
        command = f"""set -eu
umask 077
d={remote}
mkdir "$d"
trap 'sudo -n kill "$pid" 2>/dev/null || true; rm -f "$d/k";rmdir "$d"' EXIT
sudo -n timeout 350 k3s kubectl --as={ACCOUNT} proxy --unix-socket="$d/k" >/dev/null 2>&1 &
pid=$!
for i in {{1..100}};do [ -S "$d/k" ] && break; sleep .15;done
sudo -n chown "$(id -u)" "$d/k"
echo ready
read -r -t 340 done || true"""
        cmd = args + [identity[:-8] + "bash -c " + shlex.quote(command)]
    else:
        cmd = KUBE + ["--as=" + ACCOUNT, "proxy", "--unix-socket=" + str(socket)]
    p = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    try:
        if lab == "pi5":
            check(p.stdout.readline() == b"ready\n", "Pi5 proxy failed")
        for _ in range(100):
            if socket.is_socket():
                break
            time.sleep(0.2)
        check(socket.is_socket(), "no private proxy")
        yield
    finally:
        if lab == "pi5":
            p.stdin.close()
        else:
            p.terminate()
        try:
            p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()


def verify(home, lab, current, target):
    # Transient discovery failures are retryable, rejected scope checks are not.
    for attempt in range(3):
        try:
            return review_mounts(home, lab, current, target)
        except subprocess.CalledProcessError as error:
            if attempt == 2 or b"returned 503" not in (error.output or b""):
                raise
            time.sleep(5)


def review_mounts(home, lab, current, target):
    guard(home, lab, current)
    maps, _, _, listings, records = baseline(home, lab, target)
    with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
        root = Path(tmp)
        d = root / lab
        d.mkdir()
        (d / "mounted").mkdir()
        for suffix in (".state", ".public"):
            shutil.copy(home / (lab + suffix), root)
        shutil.copy(home / "trust", root / "policy.json")
        intents = list(target.glob("*.intent"))
        check(
            {f.stem for f in intents}
            == {q["grant"]["namespace"] for q in records.values()},
            "unexpected intent set",
        )
        for file in intents:
            (d / file.stem).mkdir()
            shutil.copy(file, d / file.stem / "intent")
        for name, data in maps[2]["binaryData"].items():
            check(Path(name).name == name, "bad grant path")
            (d / "mounted" / name).write_bytes(decode(data))
        for item in read(target / "mount.json")["volumes"][1]["configMap"]["items"]:
            path = d / "repo" / item["path"]
            check(
                path.resolve().is_relative_to((d / "repo").resolve()), "bad blob path"
            )
            path.parent.mkdir(exist_ok=True, parents=True)
            path.write_bytes(decode(maps[0]["binaryData"][item["key"]]))
        with proxy(home, lab, d / "proxy"):
            output = call(
                [
                    home / lab / "route",
                    "-test.run",
                    "^TestLabRoute$",
                    "-test.v",
                    "-test.timeout",
                    "4m",
                ],
                env=dict(os.environ, L=tmp, T=tmp, LAB=lab, PILOT=""),
                timeout=260,
            )
        expected = len(records)
        check(
            output.count(b"reviewed ") == expected
            and output.count(b"blocked ") == len(listings) - expected,
            "consumer rejected staged proofs",
        )
        print(lab, expected, "consumer reviews passed", flush=True)


def pi_chart(current, target):
    old, new = [read(d / "mount.json")["volumes"] for d in (current, target)]
    changed = 0
    with (
        tarfile.open(current / "host.tgz") as src,
        tarfile.open(target / "host.tgz", "w:gz") as dst,
    ):
        for row in src:
            if not row.isfile():
                dst.addfile(row)
                continue
            data = src.extractfile(row).read()
            if row.name == "cluster-desk/templates/deployment.yaml":
                lines = data.splitlines(keepends=True)
                for i, line in enumerate(lines):
                    if line.startswith(b"        - {"):
                        volume = json.loads(line[10:])
                        for index in (1, 2):
                            if volume == old[index]:
                                lines[i] = b"        - " + canonical(new[index]) + b"\n"
                                changed += 1
                data = b"".join(lines)
                row.size = len(data)
            dst.addfile(row, io.BytesIO(data))
    check(changed == 2, "unexpected Pi5 chart")


def gitops(current, target):
    import yaml

    text = (current / "helmrelease.yaml").read_text()
    old, new = [read(d / "mount.json")["volumes"] for d in (current, target)]
    original = yaml.safe_load(text)
    for i in (1, 2):
        a = old[i]["configMap"]["name"]
        b = new[i]["configMap"]["name"]
        check(text.count(a) == 1, "unexpected GitOps mount")
        text = text.replace(a, b)
    extra = new[1]["configMap"]["items"][len(old[1]["configMap"]["items"]) :]
    marker = "                    items:\n"
    check(
        len(extra) == 2 and text.count(marker) == 1, "unexpected repository projection"
    )
    last = old[1]["configMap"]["items"][-1]["path"]
    suffix = "                      path: " + last + "\n"
    check(text.count(suffix) == 1, "unexpected final item")
    text = text.replace(
        suffix,
        suffix
        + "".join(
            "                    - key: "
            + v["key"]
            + "\n                      path: "
            + v["path"]
            + "\n"
            for v in extra
        ),
    )
    patches = original["spec"]["postRenderers"][0]["kustomize"]["patches"]
    for patch in patches:
        steps = yaml.safe_load(patch["patch"])
        if isinstance(steps, list):
            for step in steps:
                for i in (1, 2):
                    if step.get("value") == old[i]:
                        step["value"] = new[i]
            patch["patch"] = steps
    actual = yaml.safe_load(text)
    for patch in actual["spec"]["postRenderers"][0]["kustomize"]["patches"]:
        patch["patch"] = yaml.safe_load(patch["patch"])
    check(
        original == actual and text != (current / "helmrelease.yaml").read_text(),
        "unexpected release edit",
    )
    (target / "helmrelease.yaml").write_text(text)


def push_mounts(current, target, filename="helmrelease.yaml"):
    check(filename in ("helmrelease.yaml", ADMISSION), "unexpected destination")
    path = PATH.rsplit("/", 1)[0] + "/" + filename
    # A private bare mirror avoids modifying or pushing the user's working tree.
    with tempfile.TemporaryDirectory() as tmp:

        def git(*args, data=None):
            return call(["git", *args], data, cwd=tmp).strip()

        git("init", "--bare", "-q")
        git("fetch", "--depth=1", REMOTE, "refs/heads/main")
        parent = git("rev-parse", "FETCH_HEAD").decode()
        check(
            git("show", parent + ":" + path)
            == (current / filename).read_bytes().strip(),
            "GitOps drift",
        )
        git("read-tree", parent)
        blob = git(
            "hash-object",
            "-w",
            "--stdin",
            data=(target / filename).read_bytes(),
        ).decode()
        git("update-index", "--cacheinfo", "100644," + blob + "," + path)
        tree = git("write-tree").decode()
        commit = git(
            "commit-tree",
            tree,
            "-p",
            parent,
            "-m",
            "Refresh verified private Marketplace mounts",
        ).decode()
        check(
            git("diff", "--name-only", parent, commit) == path.encode(),
            "unexpected GitOps paths",
        )
        git("push", REMOTE, commit + ":refs/heads/main")


def pi_apply(home, current, target):
    chart = (target / "host.tgz").read_bytes()
    revision = int((current / "helm-revision").read_text())
    (target / "helm-revision").write_text(str(revision + 1))
    script = (
        """set -euo pipefail
d=$(mktemp -d)
trap 'rm -f "$d/host.tgz"; rmdir "$d"' EXIT
h(){ sudo -n helm --kubeconfig=/etc/rancher/k3s/k3s.yaml -n cluster-desk "$@"; }
"""
        + "printf %s "
        + b64(chart)
        + """ | base64 -d > "$d/host.tgz"
echo """
        + digest(chart)[7:]
        + """'  '"$d/host.tgz" | sha256sum --check
verify_release(){
  h history cluster-desk -o json | python3 -c 'import json,sys
row=json.load(sys.stdin)[-1]
if (row["status"],row["chart"],row["revision"]) != ("deployed","cluster-desk-1.5.0-rc.67",int(sys.argv[1])): sys.exit("Pi5 host release changed")' "$1"
}
revision="""
        + str(revision)
        + """
verify_release "$revision"
args=(cluster-desk "$d/host.tgz" --reuse-values --timeout 5m)
h upgrade "${args[@]}" --dry-run=server --hide-secret >/dev/null
verify_release "$revision"
h upgrade "${args[@]}" --rollback-on-failure --wait=watcher >/dev/null
verify_release "$((revision+1))"
"""
    )
    call([home / "pi"], script.encode(), timeout=420)


def publish(home, lab, current, target):
    generation = guard(home, lab, current)
    if lab == "pi5":
        pi_chart(current, target)
    else:
        gitops(current, target)
        kube(
            home,
            lab,
            [
                "apply",
                "--server-side",
                "--dry-run=server",
                "--field-manager=kustomize-controller",
                "-f",
                "-",
            ],
            (target / "helmrelease.yaml").read_bytes(),
        )
    maps = read(target / "maps.json")
    for cm in (maps[0], maps[2]):
        check(
            cm["kind"] == "ConfigMap"
            and cm["metadata"]["namespace"] == HOST
            and cm["immutable"],
            "unexpected object",
        )
        kube(home, lab, ["create", "--dry-run=server", "-f", "-"], canonical(cm))
    if lab == "kubelab":
        activate_pins(home, current, target)
    for cm in (maps[0], maps[2]):
        created = kube(home, lab, ["create", "-f", "-"], canonical(cm))
        check(
            created["binaryData"] == cm["binaryData"] and created["immutable"],
            "staging mismatch",
        )
    check(generation == guard(home, lab, current), "concurrent rollout")
    if lab == "pi5":
        pi_apply(home, current, target)
    else:
        check_pins(home, target)
        push_mounts(current, target)
    for _ in range(180):
        try:
            guard(home, lab, target)
            verify(home, lab, target, target)
            return
        except ValueError:
            time.sleep(10)
    raise RuntimeError("paired mounts pending reconciliation")


ADMISSION = "private-helm-policy.yaml"


def extend_pins(current, target, row, source):
    """Keep the exact spec check, admitting just one more archive for this namespace."""
    from private_watch import PILOTS

    app = row["app"]
    archive = (source / "new.tgz").read_bytes()
    values = (source / "values.json").read_text()
    cm = read(current / "limits.json")
    before = cm["metadata"]["name"]
    check(
        app in PILOTS
        and cm["immutable"]
        and cm["metadata"]["namespace"] == HOST
        and cm["data"][app + ".values"] == values
        and row["archive"] == digest(archive),
        "changed admission inputs",
    )
    key = app + ".archive." + row["archive"][7:]
    check(key not in cm["data"], "pin already present")
    cm["data"][key] = b64(archive)
    check(len(canonical(cm)) < 1000000, "private admission pin capacity exhausted")
    name = "cd-lab-inputs-" + digest(canonical(cm["data"]))[7:19]
    cm["metadata"]["name"] = name
    policy = (current / ADMISSION).read_text()
    # Compare the full spec exactly. Only the chart lookup changes, with a namespace
    # and byte equality test before falling back to the previous selection.
    field = "'chartContent': "
    check(
        policy.count(before) == 1 and policy.count(field) == 1,
        "unexpected policy shape",
    )
    prefix, tail = policy.split(field)
    selector, end = tail.split(",\n", 1)
    condition = f"request.namespace == '{app}' && dyn(object).spec.chartContent == string(params.data['{key}'])"
    selection = f"({condition} ? string(params.data['{key}']) : {selector})"
    policy = (prefix + field + selection + ",\n" + end).replace(before, name)
    (target / ADMISSION).write_text(policy)
    (target / "limits.json").write_bytes(canonical(cm))
    return cm


def check_pins(home, folder):
    import yaml

    cm = read(folder / "limits.json")
    live = kube(home, "kubelab", ["get", "cm", cm["metadata"]["name"]])
    check(
        live.get("immutable") and live["data"] == cm["data"], "admission archive drift"
    )
    for item in yaml.safe_load_all((folder / ADMISSION).read_text()):
        active = kube(home, "kubelab", ["get", item["kind"], item["metadata"]["name"]])
        expected = item["spec"]
        if "matchConstraints" in expected:
            expected["matchConstraints"].update(
                matchPolicy="Equivalent", namespaceSelector={}, objectSelector={}
            )
            for rule in expected["matchConstraints"]["resourceRules"]:
                rule.setdefault("scope", "*")
            for spec in (expected, active["spec"]):
                for rule in spec["validations"]:
                    rule["expression"] = "\n".join(
                        x.strip() for x in rule["expression"].splitlines() if x.strip()
                    )
        check(active["spec"] == expected, "admission policy drift")
        check(
            not active.get("status", {})
            .get("typeChecking", {})
            .get("expressionWarnings"),
            "admission warning",
        )


def preflight_pins(home, target):
    import yaml

    cm = read(target / "limits.json")
    kube(home, "kubelab", ["create", "--dry-run=server", "-f", "-"], canonical(cm))
    for item in yaml.safe_load_all((target / ADMISSION).read_text()):
        kube(
            home,
            "kubelab",
            [
                "apply",
                "--server-side",
                "--dry-run=server",
                "--field-manager=kustomize-controller",
                "-f",
                "-",
            ],
            canonical(item),
        )


def activate_pins(home, current, target):
    check_pins(home, current)
    preflight_pins(home, target)
    cm = read(target / "limits.json")
    live = kube(home, "kubelab", ["create", "-f", "-"], canonical(cm))
    check(
        live["immutable"] and live["data"] == cm["data"], "admission staging mismatch"
    )
    push_mounts(current, target, ADMISSION)
    try:
        for _ in range(150):
            try:
                check_pins(home, target)
                break
            except ValueError:
                time.sleep(10)
        else:
            raise RuntimeError("admission binding pending")
        verify(home, "kubelab", current, target)
    except (ValueError, RuntimeError, subprocess.SubprocessError, OSError):
        push_mounts(target, current, ADMISSION)
        raise
