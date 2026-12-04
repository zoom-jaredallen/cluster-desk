import io
import json
import subprocess
import unittest
from unittest.mock import patch
from secondary_readiness import attachment, capacity, describe, main


def node(arch, **spec):
    return dict(
        spec=spec,
        status=dict(
            nodeInfo=dict(architecture=arch),
            allocatable={"devices.kubevirt.io/kvm": "1k"},
            conditions=[dict(type="Ready", status="True")],
        ),
    )


class Readiness(unittest.TestCase):
    def test_capacity_is_per_architecture(self):
        nodes = [
            node("arm64"),
            node("amd64"),
            node("arm64"),
            node("amd64", unschedulable=True),
        ]
        missing = node("amd64")
        missing["status"]["allocatable"] = {}
        down = node("arm64")
        down["status"]["conditions"] = []
        self.assertEqual(capacity(nodes + [missing, down]), {"arm64": 2, "amd64": 1})

    def test_distinguishes_explicit_and_unreported_ipam(self):
        self.assertEqual(
            attachment('{"type":"bridge","ipam":{}}'), ("bridge", "none declared")
        )
        self.assertEqual(
            attachment(
                '{"plugins":[{"type":"bridge","ipam":{"type":"host-local"}},{"type":"tuning"}]}'
            ),
            ("bridge+tuning", "host-local"),
        )
        self.assertEqual(
            attachment('{"type":"ovn-k8s-cni-overlay","subnets":"private"}'),
            ("ovn-k8s-cni-overlay", "plugin specific"),
        )
        for raw in (
            "",
            "bad",
            "[]",
            "{}",
            '{"plugins":[]}',
            '{"type":"bridge","ipam":1}',
        ):
            self.assertEqual(attachment(raw), ("unknown", "unknown"))

    def test_separate_disk_and_capacity_constraints(self):
        vm = dict(
            metadata=dict(name="guest", namespace="lab"),
            spec=dict(
                architecture="amd64",
                networks=[
                    dict(name="pod", pod={}),
                    dict(name="lan", multus=dict(networkName="shared/blue")),
                ],
                domain=dict(devices=dict(interfaces=[dict(name="lan", bridge={})])),
            ),
            status=dict(
                conditions=[
                    dict(
                        type="LiveMigratable",
                        status="False",
                        reason="DisksNotLiveMigratable",
                    )
                ]
            ),
        )
        rows = describe(
            vm,
            {"amd64": 1, "arm64": 6},
            lambda ns, name: (
                '{"type":"bridge"}' if (ns, name) == ("shared", "blue") else ""
            ),
        )
        self.assertEqual(len(rows), 1)
        row = rows[0]
        self.assertEqual(len(row["constraints"]), 3)
        self.assertEqual(row["binding"], "bridge")
        self.assertEqual(row["migrationReason"], "DisksNotLiveMigratable")
        self.assertEqual(row["sameArchitectureNodes"], 1)
        self.assertEqual(row["enforcement"], "unverified")
        vm["status"] = {}
        row = describe(vm, {}, lambda *_: "")[0]
        self.assertEqual(row["liveMigratable"], "Unknown")
        self.assertEqual(row["cni"], "unknown")

    def test_eligible_inventory_is_never_a_traffic_verdict(self):
        vm = dict(
            metadata=dict(name="guest", namespace="lab"),
            spec=dict(
                architecture="arm64",
                networks=[
                    dict(
                        name="primary", multus=dict(networkName="default", default=True)
                    ),
                    dict(name="lan", multus=dict(networkName="blue")),
                ],
                domain=dict(devices=dict(interfaces=[dict(name="lan", bridge={})])),
            ),
            status=dict(conditions=[dict(type="LiveMigratable", status="True")]),
        )
        (row,) = describe(
            vm,
            {"arm64": 2},
            lambda ns, name: '{"type":"bridge","ipam":{"type":"host-local"}}',
        )
        self.assertEqual(row["attachment"], "lab/blue")
        self.assertEqual(row["constraints"], [])
        self.assertEqual(row["enforcement"], "unverified")

    def test_inventory_reads_each_attachment_once_and_omits_config(self):
        guests = [
            dict(
                metadata=dict(name=name, namespace="lab"),
                spec=dict(
                    architecture="amd64",
                    networks=[dict(name="lan", multus=dict(networkName="blue"))],
                ),
            )
            for name in ("first", "second")
        ]
        responses = [
            dict(items=[node("amd64")]),
            dict(items=guests),
            dict(spec=dict(config='{"type":"bridge","bridge":"private-bridge-name"}')),
        ]
        calls = []

        def run(cmd, stdout):
            calls.append(cmd[5:-2])
            return subprocess.CompletedProcess(cmd, 0, json.dumps(responses.pop(0)))

        with patch(
            "sys.argv", ["check", "--kubeconfig", "example", "--namespace", "lab"]
        ), patch("secondary_readiness.subprocess.run", run), patch(
            "sys.stdout", new_callable=io.StringIO
        ) as output:
            main()
        self.assertEqual(
            calls,
            [
                ["nodes"],
                ["virtualmachineinstances.kubevirt.io", "-n", "lab"],
                ["network-attachment-definitions.k8s.cni.cncf.io", "blue", "-n", "lab"],
            ],
        )
        self.assertEqual(len(json.loads(output.getvalue())["interfaces"]), 2)
        self.assertNotIn("private-bridge-name", output.getvalue())

    def test_failed_api_read_does_not_publish_partial_inventory(self):
        with patch(
            "sys.argv", ["check", "--kubeconfig", "example", "--namespace", "lab"]
        ), patch(
            "secondary_readiness.subprocess.run",
            return_value=subprocess.CompletedProcess([], 1),
        ), patch(
            "sys.stderr", new_callable=io.StringIO
        ), patch(
            "sys.stdout", new_callable=io.StringIO
        ) as output:
            with self.assertRaises(SystemExit):
                main()
        self.assertEqual(output.getvalue(), "")
