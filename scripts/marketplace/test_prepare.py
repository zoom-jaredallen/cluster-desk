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

    def test_unsigned_only(self):
        stem, request = prepare(**self.inputs)
        self.assertEqual(len(stem), 64)
        self.assertEqual(request["grant"], self.grant)
        self.assertNotIn("signature", request)
        self.assertEqual(request["archive"], digest(self.chart))
        self.assertEqual(request["values"], digest(b"values"))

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
