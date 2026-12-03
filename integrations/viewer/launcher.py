"""Optional workstation handler. Only VM identity comes from the browser."""
import os
from pathlib import Path
import re
import subprocess
import sys
from urllib.parse import parse_qsl, urlsplit


def target(uri):
    u = urlsplit(uri)
    pairs = parse_qsl(u.query, strict_parsing=True, max_num_fields=3)
    fields = dict(pairs)
    if (u.scheme != "clusterdesk" or u.netloc != "vnc" or u.path or u.fragment
            or set(fields) != {"namespace", "vm", "uid"}):
        raise ValueError("Invalid Cluster Desk viewer link.")
    ns, vm, uid = (fields[k] for k in ("namespace", "vm", "uid"))
    label = r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?"
    if (not re.fullmatch(label, ns) or len(vm) > 253
            or not all(re.fullmatch(label, s) for s in vm.split("."))
            or not re.fullmatch(r"[a-zA-Z0-9-]{1,128}", uid)):
        raise ValueError("Invalid VM identity.")
    return ns, vm, uid


def output(args):
    return subprocess.check_output(args, text=True, timeout=20).strip()


def dialog(message, question):
    if sys.platform == "darwin":
        buttons = 'buttons {"Cancel", "Open"} default button "Cancel" cancel button "Cancel"' if question else 'buttons {"OK"}'
        script = 'on run argv\ndisplay dialog (item 1 of argv) with title "Cluster Desk" ' + buttons + '\nend run'
        args = ["osascript", "-e", script, message]
    else:
        args = ["zenity", "--question" if question else "--error", "--no-markup",
                "--title=Cluster Desk", "--text=" + message]
        if question:
            args.append("--default-cancel")
    return subprocess.run(args, check=False).returncode == 0


def confirm(context, ns, vm):
    return dialog(f"Open the graphical console for {ns}/{vm}?\n\nKubernetes context: {context}"
                  "\nThis may disconnect an existing viewer.", True)


def launch(uri):
    ns, vm, uid = target(uri)
    context = output(["kubectl", "config", "current-context"])
    if not context or not context.isprintable():
        raise ValueError("Select a local Kubernetes context first.")
    if not confirm(context, ns, vm):
        return
    scope = ["--context=" + context, "-n", ns]
    actual = output(["kubectl", *scope, "get", "virtualmachines.kubevirt.io", vm, "-o", "jsonpath={.metadata.uid}"])
    if actual != uid:
        raise ValueError("VM identity changed or the local context points to a different cluster.")
    subprocess.run(["virtctl", "vnc", *scope, vm], check=True)


if __name__ == "__main__":
    try:
        if len(sys.argv) != 2:
            raise ValueError("Open a Cluster Desk viewer link.")
        config = Path(__file__).with_name("kubeconfig-path")
        if config.is_file():
            os.environ["KUBECONFIG"] = config.read_text()
        launch(sys.argv[1])
    except (OSError, subprocess.SubprocessError, ValueError) as exc:
        message = str(exc) if isinstance(exc, ValueError) else (
            "Could not open the viewer. Check kubectl, your current context, VM permissions, virtctl and desktop viewer.")
        dialog(message, False)
        sys.exit(1)
