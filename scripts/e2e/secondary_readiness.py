"""Read-only secondary network inventory for explicitly selected KubeVirt namespaces."""

import argparse
from collections import Counter
from decimal import Decimal, InvalidOperation
from functools import lru_cache
import json
import subprocess


def positive(quantity):
    # KVM is an extended resource. KubeVirt commonly publishes 1000 as 1k.
    try:
        value = Decimal(str(quantity).removesuffix("k"))
        return value.is_finite() and value > 0
    except InvalidOperation:
        return False


def capacity(nodes):
    counts = Counter()
    for node in nodes:
        status = node.get("status", {})
        arch = status.get("nodeInfo", {}).get("architecture")
        ready = any(
            c.get("type") == "Ready" and c.get("status") == "True"
            for c in status.get("conditions", [])
        )
        if (
            arch
            and ready
            and not node.get("spec", {}).get("unschedulable")
            and positive(status.get("allocatable", {}).get("devices.kubevirt.io/kvm"))
        ):
            counts[arch] += 1
    return dict(counts)


def attachment(raw):
    """Summarize declared CNI settings without emitting addresses or plugin config."""
    unknown = ("unknown", "unknown")
    try:
        config = json.loads(raw)
        chain = config.get("plugins", [config])
        if not isinstance(chain, list) or not chain:
            return unknown
        names, allocators = [], []
        for plugin in chain:
            name = plugin.get("type")
            if not isinstance(name, str) or not name:
                return unknown
            names.append(name)
            ipam = plugin.get("ipam", {})
            if ipam is None:
                ipam = {}
            if not isinstance(ipam, dict):
                return unknown
            if ipam:
                allocator = ipam.get("type")
                if not isinstance(allocator, str) or not allocator:
                    return unknown
                allocators.append(allocator)
        default = "none declared" if names[0] == "bridge" else "plugin specific"
        return "+".join(names), "+".join(allocators) or default
    except (ValueError, TypeError, AttributeError):
        return unknown


def describe(vm, nodes, lookup):
    spec, meta = vm["spec"], vm["metadata"]
    arch = spec.get("architecture", "unknown")
    migration = next(
        (
            c
            for c in vm.get("status", {}).get("conditions", [])
            if c.get("type") == "LiveMigratable"
        ),
        {},
    )
    interfaces = {
        i["name"]: i
        for i in spec.get("domain", {}).get("devices", {}).get("interfaces", [])
    }
    rows = []
    for network in spec.get("networks", []):
        multus = network.get("multus")
        if not multus or multus.get("default"):
            continue
        ref = multus["networkName"]
        ns, name = ref.split("/", 1) if "/" in ref else (meta["namespace"], ref)
        iface = interfaces.get(network["name"], {})
        binding = next(
            (key for key in ("bridge", "sriov", "masquerade") if key in iface),
            iface.get("binding", {}).get("name", "unknown"),
        )
        cni, ipam = attachment(lookup(ns, name))
        constraints = []
        if arch == "unknown":
            constraints.append("Guest architecture unavailable")
        elif nodes.get(arch, 0) < 2:
            constraints.append(
                "Fewer than two ready, uncordoned KVM nodes for this architecture"
            )
        if migration.get("status") != "True":
            constraints.append("KubeVirt has not confirmed live migration eligibility")
        if cni == "unknown":
            constraints.append("Attachment configuration unavailable or unrecognised")
        elif ipam == "none declared":
            constraints.append(
                "Confirm address ownership before selecting an identity-based policy provider"
            )
        rows.append(
            dict(
                constraints=constraints,
                namespace=meta["namespace"],
                vm=meta["name"],
                interface=network["name"],
                attachment=ns + "/" + name,
                architecture=arch,
                sameArchitectureNodes=nodes.get(arch, 0),
                binding=binding,
                cni=cni,
                ipam=ipam,
                liveMigratable=migration.get("status", "Unknown"),
                migrationReason=migration.get("reason", ""),
                enforcement="unverified",
            )
        )
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubeconfig", required=True)
    parser.add_argument("--namespace", action="append", required=True)
    args = parser.parse_args()

    def get(*resource):
        cmd = [
            "kubectl",
            "--kubeconfig",
            args.kubeconfig,
            "--request-timeout=20s",
            "get",
            *resource,
            "-o",
            "json",
        ]
        result = subprocess.run(cmd, stdout=subprocess.PIPE)
        if result.returncode:
            parser.error(
                "Inventory incomplete. Check context and read access to the requested resource."
            )
        return json.loads(result.stdout)

    @lru_cache(maxsize=None)
    def lookup(namespace, name):
        return (
            get("network-attachment-definitions.k8s.cni.cncf.io", name, "-n", namespace)
            .get("spec", {})
            .get("config", "")
        )

    nodes = capacity(get("nodes")["items"])
    rows = []
    for ns in sorted(set(args.namespace)):
        if not ns or ns.startswith("-"):
            parser.error("Supply a named namespace")
        for vm in get("virtualmachineinstances.kubevirt.io", "-n", ns)["items"]:
            rows.extend(describe(vm, nodes, lookup))
    print(json.dumps(dict(readyUncordonedKVMNodes=nodes, interfaces=rows), indent=2))


if __name__ == "__main__":
    main()
