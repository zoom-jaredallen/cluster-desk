import base64
import unittest
from resources import plan, provision
from render import placement_values


class Resources(unittest.TestCase):
    def setUp(self):
        self.spec = dict(namespace="demo", namespaceUID="lab", resources={
            "auth": dict(kind="Secret", name="login", keys=["password"]),
            "config": dict(kind="PersistentVolumeClaim", name="data", storageClass="local-path",
                           classUID="class", size="2Gi"),
            "service-account": dict(kind="ServiceAccount", name="worker")})

    def test_provision(self):
        created = []
        def api(kind, name, obj=None):
            if kind == "Namespace":
                return {"metadata":{"uid":"lab"}, "status":{"phase":"Active"}}
            if kind == "StorageClass":
                return dict(metadata=dict(uid="class"), provisioner="rancher.io/local-path",
                            volumeBindingMode="WaitForFirstConsumer")
            created.append(obj)
            return dict(obj, metadata=dict(obj["metadata"], uid="created", resourceVersion="1"))
        bindings = provision(self.spec, api)
        self.assertEqual(bindings["claimUIDs"], {"config":"created"})
        self.assertEqual(bindings["delayedClaims"]["config"]["classUID"], "class")
        self.assertFalse(created[-1]["automountServiceAccountToken"])
        password = created[0]["data"]["password"]
        self.assertNotIn(password, str(bindings))
        self.assertGreaterEqual(len(base64.b64decode(password)), 32)
        self.assertNotIn("data", plan(self.spec)["auth"])

    def test_invalid(self):
        with self.assertRaises(ValueError):
            provision(self.spec, lambda *args: {"metadata":{"uid":"different"}})
        for bad in [{"keys":[]},{"name":"../test"},{"password":"a"},{"kind":"Role"}]:
            with self.assertRaises(ValueError):
                plan(dict(self.spec, resources={"auth":dict(self.spec["resources"]["auth"],**bad)}))

    def test_nested_placement(self):
        rule=dict(architecture="arm64",taintKey="lab.example/worker",taintValue="media",valuesPrefix=["worker","pod"])
        source={"worker":{"enabled": True}}
        result=placement_values(source,rule)
        self.assertEqual(source,{"worker":{"enabled": True}})
        self.assertEqual(result["worker"]["pod"]["nodeSelector"],{"kubernetes.io/arch":"arm64"})
        for path in [["__proto__"],["worker","enabled"],["x.y"],["constructor"],["tolerations"]]:
            with self.assertRaises(ValueError):
                placement_values(source,dict(rule,valuesPrefix=path))
