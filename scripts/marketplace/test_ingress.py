from copy import deepcopy
import unittest

from ingress import verify


class PrivateIngress(unittest.TestCase):
    def setUp(self):
        self.plan = {k: {"name": k, "uid": k + "-uid"} for k in ("namespace", "ingress", "service", "certificate")}
        host, ip = "app.example.org", "10.1.2.3"
        self.plan["destination"] = dict(host=host, ip=ip, path="/health", expectedStatus=200)
        self.objects = {k: dict(metadata=dict(v, namespace="namespace", generation=4)) for k, v in self.plan.items()
                        if k != "destination"}
        self.objects["namespace"]["status"] = dict(phase="Active")
        path = dict(path="/", pathType="Prefix", backend={"service": {"name": "service", "port": {"name": "http"}}})
        self.objects["ingress"].update(
            spec=dict(rules=[dict(host=host, http={"paths": [path]})], tls=[dict(hosts=[host], secretName="tls")]),
            status={"loadBalancer": {"ingress": [{"ip": ip}]}})
        self.objects["service"]["spec"] = dict(type="ClusterIP", selector={"app": "test"}, clusterIP="10.1.2.4",
                                             ports=[dict(name="http", port=80)])
        self.objects["certificate"].update(spec=dict(secretName="tls", dnsNames=[host]),
                                           status=dict(conditions=[dict(type="Ready", status="True", observedGeneration=4)]))

    def test_current(self):
        self.assertEqual(verify(self.plan, lambda kind, name: self.objects[name]), self.plan["destination"])

    def test_drift(self):
        for key, field, value in [
            ("namespace", "metadata.uid", "different"), ("ingress", "spec.rules", []),
            ("service", "spec.ports", []), ("service", "spec.type", "ExternalName"),
            ("certificate", "metadata.generation", 5), ("certificate", "status.conditions", []),
            ("certificate", "spec.secretName", "another"),
        ]:
            changed = deepcopy(self.objects)
            section, name = field.split(".")
            changed[key][section][name] = value
            with self.assertRaises(ValueError):
                verify(self.plan, lambda kind, name: changed[name])
