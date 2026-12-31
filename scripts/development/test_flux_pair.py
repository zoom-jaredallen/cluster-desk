"""Offline release gate. The mixed case mirrors Kubelab revision 198."""
import hashlib
import io
import tarfile
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

import verify_flux_pair as gate


def archive(version, template=b"deployment", extra=None):
    files = [("Chart.yaml", f"name: cluster-desk\nversion: {version}\n".encode()),
             ("templates/deployment.yaml", template)]
    if extra:
        files.append((extra, b"more"))
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tgz:
        for name, data in files:
            item = tarfile.TarInfo("cluster-desk/" + name)
            item.size = len(data)
            tgz.addfile(item, io.BytesIO(data))
    return buf.getvalue()


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


class FluxPairTest(unittest.TestCase):
    def setUp(self):
        sha = "a" * 40
        self.name = name = "cluster-desk-" + sha[:12]
        self.version = "1.5.0-rc.101+" + sha[:12]
        self.original = archive("1.5.0-rc.101")
        self.data = archive(self.version)
        repo = "zoom-jaredallen/cluster-desk"
        self.report = dict(repository=repo, tag="v1.5.0-rc.101", commit=sha,
                           image="ghcr.io/" + repo + "@" + digest(b"index"),
                           sha256={"cluster-desk-1.5.0-rc.101.tgz": digest(self.original)[7:]})

        def ready(kind, spec):
            return dict(kind=kind, metadata=dict(name=name, namespace="cluster-desk", generation=2),
                        spec=spec, status=dict(observedGeneration=2, conditions=[
                            dict(type="Ready", status="True", observedGeneration=2)]))

        self.source = ready("GitRepository", dict(url="https://github.com/" + repo + ".git",
                                                 ref=dict(commit=sha)))
        self.source["status"]["artifact"] = dict(revision="sha1:" + sha)
        self.chart = ready("HelmChart", dict(chart="./deploy/chart", reconcileStrategy="Revision",
                                             sourceRef=dict(kind="GitRepository", name=name)))
        self.chart["status"].update(observedSourceArtifactRevision="sha1:" + sha,
                                    artifact=dict(revision=self.version, digest=digest(self.data),
                                                  path=f"helmchart/cluster-desk/{name}/cluster-desk-{self.version}.tgz"))
        self.release = dict(apiVersion="helm.toolkit.fluxcd.io/v2", kind="HelmRelease",
                            metadata=dict(name="cluster-desk", namespace="cluster-desk"),
                            spec=dict(releaseName="cluster-desk", targetNamespace="cluster-desk",
                                      storageNamespace="cluster-desk", chartRef=dict(kind="HelmChart", name=name),
                                      values=dict(image=dict(repository="ghcr.io/" + repo, digest=digest(b"index")))))

    def verify(self):
        return gate.verify(self.report, self.original, self.release, self.source, self.chart, lambda _: self.data)

    def test_ready(self):
        self.assertEqual(self.verify(), self.version)

    def test_mixed_revision(self):
        spec = self.release["spec"]
        spec.pop("chartRef")
        spec["chart"] = {"spec": {"sourceRef": {"kind": "GitRepository", "name": "cluster-desk"}}}
        with self.assertRaises(ValueError):
            self.verify()

    def test_release_coordinates_are_explicit(self):
        spec = self.release["spec"]
        for key in ("releaseName", "storageNamespace", "targetNamespace"):
            original = spec.pop(key)
            with self.subTest(missing=key), self.assertRaises(ValueError):
                self.verify()
            spec[key] = "elsewhere"
            with self.subTest(changed=key), self.assertRaises(ValueError):
                self.verify()
            spec[key] = original
        for key, value in [("kubeConfig", {"secretRef": {"name": "peer"}}),
                           ("valuesFrom", [{"kind": "Secret", "name": "override", "targetPath": "image.digest"}])]:
            spec[key] = value
            with self.subTest(extra=key), self.assertRaises(ValueError):
                self.verify()
            del spec[key]

    def test_wrong_or_stale_source(self):
        for key, obj, v in [
            ("suspend", self.source["spec"], True),
            ("observedGeneration", self.chart["status"], 1),
            ("status", self.chart["status"]["conditions"][0], "False"),
            ("observedGeneration", self.source["status"]["conditions"][0], 1),
            ("revision", self.source["status"]["artifact"], "sha1:" + "b"*40),
            ("observedSourceArtifactRevision", self.chart["status"], "sha1:" + "b"*40),
            ("name", self.chart["spec"]["sourceRef"], "cluster-desk"),
            ("name", self.release["spec"]["chartRef"], "old"),
            ("namespace", self.release["spec"]["chartRef"], "other"),
            ("digest", self.release["spec"]["values"]["image"], digest(b"old")),
            ("digest", self.chart["status"]["artifact"], digest(b"bad")),
            ("path", self.chart["status"]["artifact"], "../unrelated"),
            ("revision", self.chart["status"]["artifact"], "1.5.0-rc.100"),
        ]:
            saved = obj.copy()
            obj[key] = v
            with self.subTest(key=key, value=v), self.assertRaises(ValueError):
                self.verify()
            obj.clear()
            obj.update(saved)

    def test_tampered_chart_even_with_matching_status_digest(self):
        for data in [archive(self.version, b"modified"), archive(self.version, extra="Chart.yaml"),
                     archive(self.version, extra="templates/injected"), archive("1.5.0-rc.100")]:
            self.data = data
            self.chart["status"]["artifact"]["digest"] = digest(data)
            with self.assertRaises(ValueError):
                self.verify()

    def test_changed_release_file(self):
        self.original = archive("1.5.0-rc.101", b"changed")
        with self.assertRaises(ValueError):
            self.verify()

    def test_optional_file_still_requires_the_live_digest(self):
        with TemporaryDirectory() as root:
            archive_path = Path(root) / "source.tgz"

            def verify():
                return gate.verify(self.report, self.original, self.release, self.source,
                                   self.chart, lambda _: gate.read_artifact(archive_path))

            archive_path.write_bytes(self.data)
            self.assertEqual(verify(), self.version)
            archive_path.write_bytes(b"stale")
            with self.assertRaisesRegex(ValueError, "digest mismatch"):
                verify()
            archive_path.write_bytes(bytes(gate.LIMIT + 1))
            with self.assertRaisesRegex(ValueError, "oversized chart"):
                verify()
