"""Read-only Kubelab gate. Input is the retained output of verify-candidate.sh."""
import argparse
import hashlib
import io
import json
from pathlib import Path
import re
import subprocess
import sys
import tarfile

APP = "cluster-desk"
REPO = "zoom-jaredallen/cluster-desk"
LIMIT = 8 << 20


def require(condition, message):
    if not condition:
        raise ValueError(message)


def read_artifact(path):
    with path.open("rb") as stream:
        data = stream.read(LIMIT + 1)
    require(len(data) <= LIMIT, "oversized chart")
    return data


def contents(data):
    """Compare files without extracting. Flux repackages the release chart."""
    require(len(data) <= LIMIT, "oversized chart")
    files = {}
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as chart:
        for item in chart:
            require(item.isfile() and item.name not in files and item.offset_data + item.size <= LIMIT,
                    "invalid or duplicate chart entry")
            files[item.name] = chart.extractfile(item).read()
    return files


def ready(obj, kind, name):
    meta, spec, status = obj["metadata"], obj["spec"], obj.get("status", {})
    generation = meta["generation"]
    require(obj["kind"] == kind and meta["name"] == name and meta["namespace"] == APP
            and not meta.get("deletionTimestamp") and not spec.get("suspend"),
            f"wrong or inactive {kind}")
    conditions = [c for c in status.get("conditions", []) if c["type"] == "Ready"]
    require(status.get("observedGeneration") == generation and len(conditions) == 1
            and conditions[0]["status"] == "True" and conditions[0].get("observedGeneration") == generation,
            f"{kind} is not Ready at its current generation")


def verify(report, original, release, source, chart, download):
    commit, version = report["commit"], report["tag"].removeprefix("v")
    name = APP + "-" + commit[:12]
    revision = version + "+" + commit[:12]
    package = f"{APP}-{version}.tgz"
    require(hashlib.sha256(original).hexdigest() == report["sha256"][package],
            "local chart differs from the verified distribution")
    spec = release["spec"]
    require(release["kind"] == "HelmRelease" and release["apiVersion"] == "helm.toolkit.fluxcd.io/v2"
            and release["metadata"]["namespace"] == release["metadata"]["name"] == APP
            and all(spec.get(k) == APP for k in ("releaseName", "storageNamespace", "targetNamespace"))
            and "kubeConfig" not in spec and not spec.get("valuesFrom")
            and not spec.get("suspend") and "chart" not in spec
            and spec.get("chartRef") == dict(kind="HelmChart", name=name),
            "expected the release-specific chartRef")
    image = spec["values"]["image"]
    require(image["repository"] == "ghcr.io/" + REPO and re.fullmatch(r"sha256:[0-9a-f]{64}", image["digest"])
            and image["repository"] + "@" + image["digest"] == report["image"],
            "image differs from verified index")
    ready(source, "GitRepository", name)
    ready(chart, "HelmChart", name)
    git = source["spec"]
    require(git["url"] == f"https://github.com/{REPO}.git" and git["ref"] == {"commit": commit}
            and source["status"]["artifact"]["revision"] == "sha1:" + commit,
            "Git source differs from reviewed commit")
    status = chart["status"]
    artifact = status["artifact"]
    path = f"helmchart/{APP}/{name}/{APP}-{revision}.tgz"
    require(chart["spec"]["sourceRef"] == dict(kind="GitRepository", name=name)
            and chart["spec"]["chart"] == "./deploy/chart"
            and chart["spec"]["reconcileStrategy"] == "Revision"
            and status["observedSourceArtifactRevision"] == "sha1:" + commit
            and artifact["revision"] == revision and artifact["path"] == path,
            "staged chart differs from reviewed revision")
    data = download(path)
    require("sha256:" + hashlib.sha256(data).hexdigest() == artifact["digest"],
            "Flux chart digest mismatch")
    expected = contents(original)
    key = APP + "/Chart.yaml"
    # Only the commit suffix on the top-level version may change.
    line = f"\nversion: {version}\n".encode()
    require(expected[key].count(line) == 1, "unexpected release chart version")
    expected[key] = expected[key].replace(line, f"\nversion: {revision}\n".encode())
    require(contents(data) == expected, "Flux chart files differ from verified distribution")
    return revision


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--evidence", type=Path, required=True)
    parser.add_argument("--release", type=Path, required=True, help="proposed rendered HelmRelease JSON")
    parser.add_argument("--artifact", type=Path,
                        help="chart fetched through a local port-forward to the source controller")
    args = parser.parse_args()
    report = json.loads((args.evidence / "local.json").read_bytes())
    require(report["repository"] == REPO and re.fullmatch(r"[0-9a-f]{40}", report["commit"])
            and re.fullmatch(r"v[0-9][0-9A-Za-z.-]*", report["tag"]), "invalid candidate evidence")
    name = APP + "-" + report["commit"][:12]
    package = APP + "-" + report["tag"][1:] + ".tgz"
    original = (args.evidence / "files" / package).read_bytes()
    release = json.loads(args.release.read_bytes())

    def read(*params):
        return subprocess.check_output(["kubectl", "--context", args.context, "--request-timeout=20s",
                                        "get", *params], timeout=30, stderr=subprocess.DEVNULL)

    def resource(kind):
        return json.loads(read(kind + ".source.toolkit.fluxcd.io", name, "-n", APP, "-o", "json"))

    def download(path):
        # Never follow a controller-supplied host or send credentials to an artifact URL.
        if args.artifact is not None:
            return read_artifact(args.artifact)
        return read("--raw", "/api/v1/namespaces/flux-system/services/http:source-controller:80/proxy/" + path)

    revision = verify(report, original, release, resource("gitrepositories"), resource("helmcharts"), download)
    print(f"Verified {name} chart {revision} with {report['image']}")


if __name__ == "__main__":
    try:
        main()
    except (OSError, subprocess.SubprocessError, KeyError, ValueError, TypeError, tarfile.TarError) as err:
        sys.exit(f"Stop before switching. {err if type(err) is ValueError else type(err).__name__}")
