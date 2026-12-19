"""Build an unsigned private installation qualification request for independent offline review."""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re

from render import canonical, digest, placement_values, unique


def validate_attachments(refs):
    if not isinstance(refs, dict) or not 1 <= len(refs) <= 64:
        raise ValueError("expected named attachments")
    for field, ref in refs.items():
        if (not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,62}", field)
                or not isinstance(ref, dict)
                or set(ref) != {"kind", "name", "uid", "resourceVersion", "keys"}
                or ref["kind"] not in ("Secret", "ConfigMap", "ServiceAccount")
                or not all(isinstance(ref[key], str) and ref[key].strip()
                           for key in ("name", "uid", "resourceVersion"))
                or not re.fullmatch(r"[a-z0-9][a-z0-9.-]{0,252}", ref["name"])
                or not isinstance(ref["keys"], list)
                or (ref["kind"] == "ServiceAccount") != (not ref["keys"])
                or (ref["kind"] == "ServiceAccount" and (field != "service-account" or ref["name"] == "default"))
                or not all(isinstance(key, str) and re.fullmatch(r"[A-Za-z0-9._-]{1,253}", key)
                           for key in ref["keys"])
                or len(set(ref["keys"])) != len(ref["keys"])):
            raise ValueError("expected attachment identity and key names only")


def validate_storage(grant):
    timeout = grant.get("helmTimeoutSeconds", 0)
    if type(timeout) is not int or timeout != 0 and not 300 <= timeout <= 3000:
        raise ValueError("invalid controller timeout")
    delayed = grant.get("delayedClaims", {})
    templates = grant.get("templateClasses", {})
    uids = grant.get("claimUIDs", {})
    if not all(isinstance(x, dict) and len(x) <= 64 for x in (delayed, templates, uids)):
        raise ValueError("expected named storage inputs")
    if (timeout or delayed or templates) and grant["reconciler"] != "k3s":
        raise ValueError("native Helm approval required")
    if templates.keys() & (uids.keys() | delayed.keys()) or any(not uids.get(k) for k in delayed):
        raise ValueError("overlapping or missing claim identity")
    for key, binding in (delayed | templates).items():
        if (not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,62}", key) or not isinstance(binding, dict)
                or set(binding) != {"class", "classUID", "provisioner"}
                or not all(isinstance(v, str) and v.strip() for v in binding.values())
                or not re.fullmatch(r"[a-z0-9][a-z0-9.-]{0,252}", binding["class"])
                or binding["provisioner"] == "kubernetes.io/no-provisioner"):
            raise ValueError("expected explicit dynamic storage class")


def validate_provision(grant):
    """Only sign explicitly bounded create instructions. Never adopt missing UIDs."""
    rules = grant.get("provision", {})
    if not isinstance(rules, dict) or len(rules) > 16 or rules and grant["reconciler"] != "k3s":
        raise ValueError("expected a bounded native provisioning policy")
    refs = grant.get("attachments", {})
    claims = grant.get("claimUIDs", {})
    secret_ids = {k for k, v in refs.items() if "create" in (v["uid"], v["resourceVersion"])}
    volume_ids = {k for k, v in claims.items() if v == "create"}
    if secret_ids & volume_ids or set(rules) != secret_ids | volume_ids:
        raise ValueError("each new binding needs exactly one creation rule")
    names = set()
    for field, rule in rules.items():
        if (not isinstance(rule, dict) or not isinstance(rule.get("name"), str)
                or not re.fullmatch(r"[a-z0-9][a-z0-9.-]{0,252}", rule["name"])
                or rule["name"] in names):
            raise ValueError("expected a unique resource name")
        names.add(rule["name"])
        if field in secret_ids:
            ref = refs[field]
            generated = set(ref["keys"]) - {"admin-user"}
            if (rule != {"kind": "Secret", "name": ref["name"]} or ref["kind"] != "Secret"
                    or ref["uid"] != "create" or ref["resourceVersion"] != "create"
                    or not generated or not generated <= {"admin-password", "password", "token", "secret-key"}):
                raise ValueError("unsupported generated credential")
            continue
        if (set(rule) != {"kind", "name", "volumes"} or rule["kind"] != "PersistentVolumeClaim"
                or field in grant.get("delayedClaims", {}) or not isinstance(rule["volumes"], list)
                or not 1 <= len(rule["volumes"]) <= 16):
            raise ValueError("expected explicit volume choices")
        choices = set()
        for v in rule["volumes"]:
            if (not isinstance(v, dict) or set(v) - {"class", "sizeGi", "delayed"}
                    or type(v.get("sizeGi")) is not int or not 1 <= v["sizeGi"] <= 1024
                    or type(v.get("delayed", False)) is not bool or "class" not in v):
                raise ValueError("invalid provisioning option")
            validate_storage({"reconciler": "k3s", "templateClasses": {field: v["class"]}})
            key = (v["class"]["class"], v["sizeGi"])
            if key in choices:
                raise ValueError("ambiguous volume option")
            choices.add(key)


def prepare(grant, evidence, render, archive, root, revision, installer):
    validate_storage(grant)
    if "attachments" in grant:
        validate_attachments(grant["attachments"])
    validate_provision(grant)
    if grant.get("placement") != evidence.get("placement"):
        raise ValueError("placement does not match the render")
    if "placement" in grant:
        placement_values({}, grant["placement"])
    controller = grant["reconciler"]
    source = grant.get("flux")
    pair = evidence["snapshot"].get("fluxControllers", "")
    sha = r"sha256:[0-9a-f]{64}"
    if controller == "k3s":
        if source is not None or grant["installerRole"] != "cluster-admin" or pair:
            raise ValueError("unexpected K3s policy")
        image = r"docker\.io/rancher/klipper-helm@"
    elif controller == "flux":
        if (not source or grant["installerRole"] or source.get("git") is not False or
                not all(source.get(k) for k in ("source", "sourceUID", "account", "accountUID")) or
                source["account"] == "default" or not source["url"].startswith("oci://") or
                not re.fullmatch(sha, source["manifest"]) or not re.fullmatch(sha, pair) or
                source["archive"] != evidence["archive"]):
            raise ValueError("expected direct, immutable Flux source and restricted installer")
        image = r"ghcr\.io/fluxcd/helm-controller@"
    else:
        raise ValueError("unsupported controller")
    if (evidence["namespace"] != grant["namespace"] or not grant["namespaceUID"] or
            evidence["renderDigest"] != grant["renderDigest"] or digest(render) != grant["renderDigest"] or
            digest(archive) != evidence["archive"] or not 0 < len(archive) <= 512 * 1024):
        raise ValueError("target, render or chart changed")
    if datetime.fromisoformat(grant["validUntil"].replace("Z", "+00:00")) <= datetime.now(timezone.utc):
        raise ValueError("approval expired")
    if not re.fullmatch(image + sha, installer) or revision < 1:
        raise ValueError("controller image or catalog revision missing")
    for value in (grant["package"]["digest"], grant["intentDigest"], root, evidence["values"],
                  evidence["snapshot"]["capabilities"], evidence["renderer"]):
        if not re.fullmatch("sha256:[0-9a-f]{64}", value):
            raise ValueError("missing immutable input")
    stem = digest(canonical([grant["cluster"], grant["namespace"], grant["package"], grant["profile"]]))[7:]
    if "variant" in grant:
        if (grant["variant"] is not True or controller != "k3s" or grant.get("provision")
                or not re.fullmatch(sha, grant["intentDigest"])):
            raise ValueError("expected an exact native variant using existing resources")
        stem += "." + grant["intentDigest"][7:]
    request = {k: evidence[k] for k in ("renderer", "snapshot", "archive", "values", "release")}
    request.update(format=f"clusterdesk/{controller}-private-install-v1", grant=grant,
                   rootDigest=root, rootRevision=revision, installer=installer)
    return stem, request


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for name in ("grant", "evidence", "render", "chart", "output"):
        p.add_argument("--" + name, type=Path, required=True)
    p.add_argument("--installer", required=True)
    p.add_argument("--root", required=True)
    p.add_argument("--revision", required=True, type=int)
    args = p.parse_args()
    approval = json.loads(args.grant.read_bytes(), object_pairs_hook=unique)
    evidence = json.loads(args.evidence.read_bytes(), object_pairs_hook=unique)
    rendered, chart = args.render.read_bytes(), args.chart.read_bytes()
    stem, qualification = prepare(approval, evidence, rendered, chart, args.root, args.revision, args.installer)
    args.output.mkdir(mode=0o700)
    for suffix, content in (("json", canonical(approval)), ("yaml", rendered),
                            ("tgz", chart), ("qualification.json", canonical(qualification))):
        path = args.output / (stem + "." + suffix)
        with path.open("xb") as target:
            path.chmod(0o600)
            target.write(content)
    print("Unsigned request prepared for review", stem)
