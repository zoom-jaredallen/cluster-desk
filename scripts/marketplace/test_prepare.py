import json
import unittest
from copy import deepcopy

from prepare import prepare, unique
from render import digest


class QualificationRequest(unittest.TestCase):
    def setUp(self):
        self.chart = b"chart"
        self.raw = b"review"
        self.grant = dict(cluster="fixture", namespace="media", namespaceUID="target",
                          reconciler="k3s", installerRole="cluster-admin", profile="private",
                          package=dict(id="fixture", digest=digest(b"package")),
                          renderDigest=digest(self.raw), intentDigest=digest(b"intent"),
                          validUntil="2099-01-01T00:00:00Z")
        self.inputs = dict(grant=self.grant,
                           evidence=dict(release="test", namespace="media", values=digest(b"values"),
                                         archive=digest(self.chart), renderDigest=digest(self.raw),
                                         renderer=digest(b"renderer"),
                                         snapshot=dict(kubernetes="v1.37.3+k3s1",
                                                       capabilities=digest(b"apis"))),
                           render=self.raw, archive=self.chart, root=digest(b"root"),
                           installer="docker.io/rancher/klipper-helm@" + digest(b"image"),
                           revision=1)

    def test_variant_uses_its_own_approved_intent(self):
        stem, _ = prepare(**self.inputs)
        self.grant["variant"] = True
        alt, _ = prepare(**self.inputs)
        self.assertEqual(alt, stem + "." + self.grant["intentDigest"][7:])
        self.grant["intentDigest"] = "../other"
        with self.assertRaises(ValueError):
            prepare(**self.inputs)

    def test_explicit_storage_and_timeout(self):
        grant = self.grant
        binding = {"class": "local-path", "classUID": "one", "provisioner": "rancher.io/local-path"}
        grant.update(delayedClaims={"config": binding}, claimUIDs={"config": "approved"},
                     templateClasses={"data": binding}, helmTimeoutSeconds=1200)
        self.assertEqual(prepare(**self.inputs)[1]["grant"], grant)
        for change in (dict(helmTimeoutSeconds=True), dict(helmTimeoutSeconds=3001),
                       dict(helmTimeoutSeconds=1), dict(claimUIDs={}), dict(reconciler="flux"),
                       dict(templateClasses={"config": binding}),
                       dict(templateClasses={"data": dict(binding, unknown=True)}),
                       dict(delayedClaims={"config": dict(binding, classUID="")})):
            with self.assertRaises(ValueError):
                prepare(**dict(self.inputs, grant=grant | change))

    def test_attachment_metadata_only(self):
        ref = dict(kind="Secret", name="auth", uid="one", resourceVersion="3", keys=["default"])
        self.grant["attachments"] = {"login": ref}
        self.assertEqual(prepare(**self.inputs)[1]["grant"]["attachments"]["login"], ref)
        for change in (dict(data={}), dict(stringData={}), dict(namespace="foreign"),
                       dict(name="../other"), dict(uid=""), dict(kind="Pod"),
                       dict(keys=["a", "a"]), dict(resourceVersion="")):
            self.grant["attachments"]["login"] = {**ref, **change}
            with self.subTest(change=change), self.assertRaises(ValueError):
                prepare(**self.inputs)

    def test_retained_account(self):
        ref = dict(kind="ServiceAccount", name="worker", uid="one", resourceVersion="3", keys=[])
        self.grant["attachments"] = {"service-account": ref}
        self.assertEqual(prepare(**self.inputs)[1]["grant"]["attachments"]["service-account"], ref)
        for field, item in (("other", ref), ("service-account", dict(ref, name="default")),
                            ("service-account", dict(ref, keys=["token"])),
                            ("service-account", dict(ref, kind="Secret"))):
            self.grant["attachments"] = {field: item}
            with self.subTest(field=field, item=item), self.assertRaises(ValueError):
                prepare(**self.inputs)

    def test_unsigned_only(self):
        stem, request = prepare(**self.inputs)
        self.assertEqual(len(stem), 64)
        self.assertEqual(request["grant"], self.grant)
        self.assertNotIn("signature", request)
        self.assertEqual(request["archive"], digest(self.chart))
        self.assertEqual(request["values"], digest(b"values"))

    def test_flux_request_is_separate(self):
        self.grant.update(reconciler="flux", installerRole="", flux=dict(
            source="approved", sourceUID="source-uid", account="installer", accountUID="sa-uid",
            url="oci://ghcr.io/example/charts/demo", archive=digest(self.chart),
            manifest=digest(b"manifest"), git=False))
        self.inputs["installer"] = "ghcr.io/fluxcd/helm-controller@" + digest(b"helm")
        self.inputs["evidence"]["snapshot"]["fluxControllers"] = digest(b"pair")
        self.assertEqual(prepare(**self.inputs)[1]["format"], "clusterdesk/flux-private-install-v1")
        for key, value in [("git", True), ("archive", digest(b"other")), ("account", "default"),
                           ("sourceUID", ""), ("manifest", "latest"), ("url", "https://example.org")]:
            args = deepcopy(self.inputs)
            args["grant"]["flux"][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                prepare(**args)
        self.inputs["evidence"]["snapshot"].pop("fluxControllers")
        with self.assertRaises(ValueError):
            prepare(**self.inputs)

    def test_mismatches(self):
        for name, value in (("render", b"modified"), ("archive", b"modified"), ("installer", "tag"),
                            ("revision", 0), ("root", "stale"), ("grant.reconciler", "flux"),
                            ("grant.namespaceUID", ""), ("grant.validUntil", "2010-01-01T00:00:00Z"),
                            ("evidence.namespace", "foreign"), ("evidence.renderer", "latest")):
            args = deepcopy(self.inputs)
            parent, sep, key = name.partition(".")
            if sep:
                args[parent][key] = value
            else:
                args[name] = value
            with self.subTest(name=name), self.assertRaises(ValueError):
                prepare(**args)

    def test_duplicate(self):
        with self.assertRaises(ValueError):
            json.loads('{"grant":true,"grant":false}', object_pairs_hook=unique)

    def test_reserved_placement(self):
        from render import placement_values
        rule = dict(architecture="amd64", taintKey="lab.example/worker", taintValue="media")
        expected = dict(nodeSelector={"kubernetes.io/arch": "amd64"},
                        tolerations=[dict(key="lab.example/worker", value="media",
                                          effect="NoSchedule", operator="Equal")])
        self.assertEqual(placement_values({}, rule), expected)
        for conflict in expected:
            with self.assertRaises(ValueError):
                placement_values({conflict: None}, rule)
        for change in [dict(architecture="x86"), dict(taintValue=""), dict(operator="Exists"),
                       dict(taintKey="node.kubernetes.io/not-ready"), dict(taintKey="unqualified")]:
            with self.assertRaises(ValueError):
                placement_values({}, {**rule, **change})
        self.grant["placement"] = rule
        with self.assertRaises(ValueError):
            prepare(**self.inputs)
        self.inputs["evidence"]["placement"] = rule
        self.assertEqual(prepare(**self.inputs)[1]["grant"]["placement"], rule)

class ProvisioningApproval(unittest.TestCase):
    def test_provisioning_is_explicit_and_bounded(self):
        base = QualificationRequest()
        base.setUp()
        grant = base.grant
        disk = {"class": "ssd", "classUID": "unique", "provisioner": "lab.local/ssd"}
        choice = {"class": disk, "sizeGi": 8, "delayed": True}
        grant.update(claimUIDs={"data": "create"},
                     attachments={"keys": {"name": "admin", "kind": "Secret", "uid": "create",
                                           "resourceVersion": "create", "keys": ["admin-user", "admin-password"]}},
                     provision={"keys": {"name": "admin", "kind": "Secret"},
                                "data": {"name": "data", "kind": "PersistentVolumeClaim", "volumes": [choice]}})
        prepare(**base.inputs)
        for change in (dict(sizeGi=0), dict(sizeGi=True), dict(sizeGi=1025), dict(delayed="yes"),
                       {"class": dict(disk, classUID="")}, dict(extra=True)):
            grant["provision"]["data"]["volumes"] = [dict(choice, **change)]
            with self.assertRaises(ValueError):
                prepare(**base.inputs)
        grant["provision"]["data"]["volumes"] = [choice]
        grant["attachments"]["keys"]["uid"] = "already-exists"
        with self.assertRaises(ValueError):
            prepare(**base.inputs)
