"""Explicit, offline, two-version maintenance for Cluster Desk's Helm release."""
from dataclasses import dataclass
import json
from pathlib import Path
import tempfile

from job import CHART_HASH, KEY_HASH, VALUES_HASH, checked


@dataclass(frozen=True)
class Recipe:
    version: str
    chart_hash: str
    values_hash: str
    path: Path

    def fields(self):
        return dict(version=self.version, chartSHA256=self.chart_hash, valuesSHA256=self.values_hash)

    def values(self):
        return json.loads(checked(self.path, self.values_hash))


HERE = Path(__file__).resolve().parent
CURRENT = Recipe("v1.21.3", CHART_HASH, VALUES_HASH, HERE.parent / "curated" / "values.json")
PREVIOUS = Recipe("v1.21.2", "73a56e1728edd6c99f1f31082618c3259d279a76b7ebd3d4bdc5475c2442d34a",
                  "d791725599efa4506aebf677a982e514feebd5bc6ebb92cfcacd53f9bb02e5cb",
                  HERE / "values-v1.21.2.json")


def check_identity(op, marker):
    data = marker["data"]
    ns = op.get("namespace", "cert-manager")["metadata"]
    if (not ns.get("uid") or ns.get("deletionTimestamp") or data.get("namespaceUID") != ns["uid"]
            or not marker["metadata"].get("uid") or data.get("markerUID") != marker["metadata"]["uid"]
            or marker["metadata"].get("deletionTimestamp") or data.get("release") != "cert-manager"):
        raise ValueError("Unexpected release or marker identity. Check ownership.")


def exclude_flux(op):
    for crd in ("helmreleases.helm.toolkit.fluxcd.io", "kustomizations.kustomize.toolkit.fluxcd.io",
                "gitrepositories.source.toolkit.fluxcd.io"):
        if op.get("crd", crd):
            raise ValueError("Flux detected. Review the deployment owner.")


def ownership(op, source):
    marker = op.marker()
    if not marker:
        raise ValueError("Missing standalone marker.")
    check_identity(op, marker)
    data = marker["data"]
    if data.get("state") != "installed" or any(data.get(k) != v for k, v in source.fields().items()):
        raise ValueError("Unexpected source identity.")
    release = op.release()
    if (not release or release["description"] != "clusterdesk:" + source.chart_hash
            or release["status"] != "deployed" or release["revision"] != op.args.expected_revision
            or str(release["revision"]) != data.get("revision")):
        raise ValueError("Unexpected release revision or owner.")
    exclude_flux(op)
    if json.loads(op.run(op.helm + ["get", "values", "cert-manager", "-o", "json"])) != source.values():
        raise ValueError("Unexpected release values.")
    op.check_retention()
    return marker


def transition(op):
    source, target = (PREVIOUS, CURRENT) if op.args.operation == "upgrade" else (CURRENT, PREVIOUS)
    op.base_preflight()
    marker = ownership(op, source)
    op.health()
    actor = op.actor()
    chart = "cert-manager-" + target.version + ".tgz"
    with tempfile.TemporaryDirectory() as directory:
        work = Path(directory)
        bundle = op.args.chart_dir
        (work / chart).write_bytes(checked(bundle / chart, target.chart_hash))
        (work / "keyring.gpg").write_bytes(checked(op.args.keyring, KEY_HASH))
        (work / "values.json").write_bytes(checked(target.path, target.values_hash))
        with (bundle / (chart + ".prov")).open("rb") as f:
            proof = f.read(16385)
        if len(proof) > 16384:
            raise ValueError("Oversized provenance.")
        (work / (chart + ".prov")).write_bytes(proof)
        # Reapply verified bytes even on downgrade. Never execute historical hooks from Helm storage.
        command = op.helm + ["upgrade", "cert-manager", str(work / chart), "--reset-values",
                             "--verify", "--keyring", str(work / "keyring.gpg"), "-f", str(work / "values.json"),
                             "--description", "clusterdesk:" + target.chart_hash]
        op.run(command + ["--dry-run=server", "--hide-secret"], timeout=120)
        if ownership(op, source) != marker:
            raise ValueError("Ownership changed during review.")
        marker["data"].update(changeActor=actor, change=op.args.operation, previousVersion=source.version)
        marker = op.write(marker, "changing")
        if op.release()["revision"] != op.args.expected_revision:
            raise ValueError("Revision changed before Helm execution.")
        op.run(command + ["--wait", "--timeout=5m"], timeout=360)
        revision = op.args.expected_revision + 1
        return finish(op, marker, target, revision)


def finish(op, marker, target, revision):
    release = op.release()
    if (not release or release["status"] != "deployed" or release["revision"] != revision
            or release["description"] != "clusterdesk:" + target.chart_hash
            or release["version"] != target.version):
        raise ValueError("Unexpected change outcome. Check Helm history and marker.")
    if json.loads(op.run(op.helm + ["get", "values", "cert-manager", "-o", "json"])) != target.values():
        raise ValueError("Unexpected target values.")
    op.health()
    if op.release() != release:
        raise ValueError("Release changed during verification.")
    marker["data"].update(target.fields())
    marker["data"].pop("operation", None)
    return op.write(marker, "installed", revision=revision)["data"]


def reconcile(op):
    """Finish a verified successful Helm operation without replaying a write."""
    marker = op.marker()
    if not marker or marker["data"].get("state") != "changing":
        raise ValueError("No pending version change.")
    data = marker["data"]
    check_identity(op, marker)
    exclude_flux(op)
    if data.get("change") not in ("upgrade", "rollback") or int(data["revision"])+1 != op.args.expected_revision:
        raise ValueError("Check the change and expected resulting revision.")
    source, target = (PREVIOUS, CURRENT) if data["change"] == "upgrade" else (CURRENT, PREVIOUS)
    if any(data.get(k) != v for k, v in source.fields().items()):
        raise ValueError("Unexpected source identity.")
    data["verifiedBy"] = op.actor()
    return finish(op, marker, target, op.args.expected_revision)
