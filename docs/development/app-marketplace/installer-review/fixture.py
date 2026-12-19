"""Regenerate the self-contained Grafana example from the verified chart and catalog."""
import hashlib
import itertools
import json
from pathlib import Path
import subprocess
import sys

import yaml

chart, template = map(Path, sys.argv[1:])
distribution = json.loads(template.read_text())["spec"]["distribution"]
assert distribution["version"] == "15.4.0"
assert hashlib.sha256(chart.read_bytes()).hexdigest() == "f3f25dab2ff3123f6c2ecce3d7f3699b493d8aaa84f8e302758413794effdd34"
fixed = json.loads(template.read_text())["spec"]["deployment"]["profiles"][0]["configuration"]["fixedValues"]
settings = {"replicas": 1, "admin": {"existingSecret": "admin"},
            "persistence": {**fixed.pop("persistence"), "existingClaim": "settings"},
            **dict(sorted(fixed.items()))}
# Sort nested keys the same way as Cluster Desk's JSON encoder.
settings = {key: json.loads(json.dumps(value, sort_keys=True)) for key, value in settings.items()}
values = yaml.safe_dump(settings, sort_keys=False)
renders = {}
for secret, claim, memory in itertools.product(("admin", "saved-admin"), ("settings", "saved-data"), ("128Mi", "256Mi")):
    settings["admin"]["existingSecret"] = secret
    settings["persistence"]["existingClaim"] = claim
    settings["resources"]["requests"]["memory"] = memory
    output = subprocess.check_output(["helm", "template", "grafana", str(chart), "-n", "grafana", "-f", "-"],
                                     input=json.dumps(settings), text=True)
    if "kind: Secret" in output or "claimName: " + claim not in output:
        raise ValueError("unexpected chart output")
    renders["/".join([secret, claim, memory])] = output
defaults = yaml.safe_dump(yaml.safe_load(subprocess.check_output(["helm", "show", "values", str(chart)], text=True)), sort_keys=False)
fixture = dict(values=values, renders=renders, defaults=defaults)
Path(__file__).with_name("fixture.js").write_text("const fixture = " + json.dumps(fixture, indent=2) + ";\n")
