"""Upgrade a sandbox Helm release, roll back and compare persistent object identities."""
import json
import os
from pathlib import Path
import subprocess

from sandbox import Sandbox, parser


def exercise(box, namespace, refs):
    args = box.args
    helm = [os.environ.get("HELM", "helm"), "--kubeconfig", str(args.kubeconfig.resolve()),
            "-n", args.app_namespace]
    chart = Path(__file__).resolve().parents[2] / "deploy" / "chart"

    def revision():
        history = json.loads(subprocess.check_output(helm + ["history", args.release, "-o", "json"]))
        if history[-1]["status"] != "deployed":
            raise RuntimeError("release is not deployed")
        return int(history[-1]["revision"])

    def ids():
        return {ref: box.kube("-n", namespace, "get", ref, "-o", "jsonpath={.metadata.uid}") for ref in refs}

    baseline = ids()
    before = revision()
    cpu = box.kube("-n", args.app_namespace, "get", "deployment/" + args.release, "-o",
                   "jsonpath={.spec.template.spec.containers[0].resources.requests.cpu}")
    probe_cpu = "26m" if cpu != "26m" else "27m"
    renderer = ["--post-renderer", os.environ["DESK_POST_RENDERER"]] if os.environ.get("DESK_POST_RENDERER") else []
    try:
        subprocess.run(helm + ["upgrade", args.release, str(chart), *renderer, "--reuse-values",
                       "--set-string", "resources.requests.cpu=" + probe_cpu, "--wait", "--timeout", "3m"], check=True)
        if ids() != baseline:
            raise RuntimeError("persistent object replaced during upgrade")
    finally:
        subprocess.run(helm + ["rollback", args.release, str(before), "--wait", "--timeout", "3m"], check=True)
    if ids() != baseline or revision() != before + 2:
        raise RuntimeError("rollback revision or object identity mismatch")
    rolled_cpu = box.kube("-n", args.app_namespace, "get", "deployment/" + args.release, "-o",
                          "jsonpath={.spec.template.spec.containers[0].resources.requests.cpu}")
    if cpu != rolled_cpu:
        raise RuntimeError("CPU request not restored")
    print(f"PASS Helm revisions {before}/{before+1}/{before+2}: preserved " + ", ".join(refs), flush=True)


if __name__ == "__main__":
    cli = parser(__doc__)
    cli.add_argument("--fixture-namespace", required=True)
    cli.add_argument("objects", nargs="+", help="existing disposable vm/NAME or pvc/NAME to retain")
    opts = cli.parse_args()
    exercise(Sandbox(opts), opts.fixture_namespace, opts.objects)
