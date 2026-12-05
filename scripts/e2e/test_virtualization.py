import unittest

from virtualization import check_grant, copied_disk, guest, storage_hosts


class VirtualizationTest(unittest.TestCase):
    def test_dedicated_only_on_arm_and_data_disk_explicit(self):
        arm = guest("arm64", True, None)["spec"]["template"]["spec"]
        self.assertTrue(arm["domain"]["cpu"]["dedicatedCpuPlacement"])
        self.assertEqual(arm["nodeSelector"]["kubevirt.io/cpumanager"], "true")
        self.assertEqual(
            arm["volumes"][2]["persistentVolumeClaim"]["claimName"], "data"
        )
        amd = guest("amd64", False, "example.org/lab=yes")["spec"]["template"]["spec"]
        self.assertEqual(amd["architecture"], "amd64")
        self.assertNotIn("dedicatedCpuPlacement", amd["domain"]["cpu"])
        self.assertEqual(len(amd["volumes"]), 2)
        self.assertEqual(amd["tolerations"][0]["value"], "yes")

    def test_reject_stale_console(self):
        grant = {"uid": "vm", "instanceUID": "old", "ticket": "secret"}
        with self.assertRaisesRegex(RuntimeError, "identity"):
            check_grant(grant, "vm", "new")
        self.assertEqual(check_grant(grant, "vm", "old"), "secret")

    def test_refuse_source_alias_or_missing_claim(self):
        def vol(name):
            return {"name": "data", "persistentVolumeClaim": {"claimName": name}}

        for volumes in [[], [vol("data")], [vol("a"), vol("b")]]:
            with self.assertRaises(RuntimeError):
                copied_disk(volumes)
        self.assertEqual(copied_disk([vol("restored")]), "restored")

    def test_csi_driver_must_exist_on_requested_architecture(self):
        nodes = [
            {"metadata": {"name": "a", "labels": {"kubernetes.io/arch": "arm64"}}},
            {"metadata": {"name": "b", "labels": {"kubernetes.io/arch": "amd64"}}},
        ]
        drivers = [
            {"metadata": {"name": "a"}, "spec": {"drivers": [{"name": "disk.csi"}]}},
            {"metadata": {"name": "b"}, "spec": {}},
        ]
        self.assertEqual(storage_hosts(nodes, drivers, "arm64", "disk.csi"), {"a"})
        self.assertFalse(storage_hosts(nodes, drivers, "amd64", "disk.csi"))
