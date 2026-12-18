from copy import deepcopy
import json
import unittest

from handoff import handoff, route
from render import digest


class Handoff(unittest.TestCase):
    def setUp(self):
        self.chart, self.values = b"chart", b'{"token":"must-never-appear"}'
        self.plan = dict(namespace="app", release="media", storageNamespace="app", owner="k3s",
                         revision=2, namespaceUID="ns", controllerUID="owner", archive=digest(self.chart),
                         manifest=digest(b"manifest"), url="oci://registry.example/app", source="catalog",
                         sourceUID="source", account="installer", values=digest(self.values),
                         valuesSecret="config", valuesUID="pin", valuesKey="values.yaml", driver="secret",
                         claimUIDs={"data":"retained"})
    def test_export(self):
        out = handoff(self.plan, self.chart, self.values)
        self.assertTrue(out["release"]["spec"]["suspend"])
        self.assertEqual(out["release"]["spec"]["valuesFrom"][0]["name"], "config")
        self.assertNotIn("must-never-appear", json.dumps(out))
        self.assertFalse(out["cutoverAllowed"])
        for change in [dict(archive=digest(b"x")),dict(values=digest(b"x")),dict(storageNamespace="elsewhere"),
                       dict(account="default"),dict(owner="both"),dict(revision=0),dict(manifest="latest")]:
            with self.assertRaises(ValueError):
                handoff(dict(self.plan,**change),self.chart,self.values)

    def test_route_scope(self):
        good=dict(host="jellyfin.example.org", ip="192.168.1.10", path="/", expectedStatus=200)
        self.assertEqual(route(good), good)
        for change in [dict(ip="127.0.0.1"), dict(ip="169.254.169.254"), dict(ip="8.8.8.8"),
                       dict(host="user@remote"), dict(path="//other"),dict(path="/?token=a")]:
            with self.assertRaises(ValueError):
                route(dict(good,**change))
