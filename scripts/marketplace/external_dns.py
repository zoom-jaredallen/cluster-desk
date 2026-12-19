"""Rebuild the unsigned, offline controller bundle from verified release inputs."""

import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import yaml

base = Path(sys.argv[1])
chart = base / "chart.tgz"
digest = hashlib.sha256(chart.read_bytes()).hexdigest()
if digest != "6d149b9b04db1dc9e46b3693a4eca4ac90d6bba5e3b2a0fdd067ce3f7bfbc31e":
    raise ValueError("Unexpected chart")
images = []
for name, ref, pin in [
    (
        "dns",
        "ghcr.io/zoom-jaredallen/cluster-desk-external-dns:v0.23.0-cd.2",
        "6cd881dfd58e69677c6bd6f4edda7be0ff2f98b27fd1c85eda75994aca68b8c7",
    ),
    (
        "webhook",
        "ghcr.io/zoom-jaredallen/cluster-desk-unifi-webhook:0.10.14-cd.1",
        "4d60c9007087252522e63f8ff49ce575146746c8b8dc4b3e983c11cba08d8590",
    ),
]:
    data = (base / (name + ".json")).read_bytes()
    if hashlib.sha256(data).hexdigest() != pin:
        raise ValueError("Incorrect image index")
    images.append(
        dict(
            ref=ref + "@sha256:" + pin,
            platforms={
                m["platform"]["architecture"]: m["digest"]
                for m in json.loads(data)["manifests"]
                if m["platform"]["os"] == "linux"
                and m["platform"]["architecture"] in ("arm64", "amd64")
            },
        )
    )


def env(key):
    return dict(name=key, valueFrom=dict(secretKeyRef=dict(name="provider", key=key)))


def image(i):
    repo, tag = images[i]["ref"].split(":", 1)
    return dict(repository=repo, tag=tag)


def probes(port, ready_path):
    return dict(
        livenessProbe=dict(
            httpGet=dict(path="/healthz", port=port),
            periodSeconds=10, timeoutSeconds=5, failureThreshold=6,
        ),
        readinessProbe=dict(
            httpGet=dict(path=ready_path, port=port),
            periodSeconds=5, timeoutSeconds=5, failureThreshold=2,
        ),
    )


profiles, renders = [], {}
for provider in ["unifi", "route53", "cloudflare"]:
    values = dict(
        fullnameOverride="external-dns",
        namespaced=True,
        deploymentStrategy=dict(type="Recreate"),
        **probes("http", "/healthz"),
        service=dict(enabled=False),
        image=image(0),
        sources=["crd"],
        domainFilters=["zone.placeholder"],
        managedRecordTypes=["A"],
        labelFilter="clusterdesk.local/dns-profile=ownerplaceholder",
        txtOwnerId="ownerplaceholder",
        policy="upsert-only",
        registry="txt",
        txtPrefix="k8s.",
        resources=dict(
            requests=dict(cpu="25m", memory="64Mi"),
            limits=dict(cpu="250m", memory="128Mi"),
        ),
    )
    if provider == "unifi":
        values["provider"] = dict(
            name="webhook",
            webhook=dict(
                image=image(1),
                **probes("http-webhook", "/readyz"),
                securityContext=dict(
                    runAsNonRoot=True,
                    runAsUser=65534,
                    runAsGroup=65534,
                    allowPrivilegeEscalation=False,
                    readOnlyRootFilesystem=True,
                    capabilities=dict(drop=["ALL"]),
                ),
                resources=dict(
                    requests=dict(cpu="10m", memory="32Mi"),
                    limits=dict(cpu="100m", memory="64Mi"),
                ),
                env=[
                    env("UNIFI_API_KEY"),
                    dict(name="UNIFI_HOST", value="https://host.placeholder"),
                    dict(name="UNIFI_SITE", value="siteplaceholder"),
                    dict(name="UNIFI_SKIP_TLS_VERIFY", value="false"),
                ],
            ),
        )
    elif provider == "cloudflare":
        values.update(
            provider=dict(name="cloudflare"),
            extraArgs=["--zone-id-filter=siteplaceholder"],
            env=[env("CF_API_TOKEN")],
        )
    elif provider == "route53":
        values.update(
            provider=dict(name="aws"),
            extraArgs=["--aws-zone-type=public", "--zone-id-filter=siteplaceholder"],
            env=[
                env("AWS_ACCESS_KEY_ID"),
                env("AWS_SECRET_ACCESS_KEY"),
                dict(name="AWS_REGION", value="us-east-1"),
            ],
        )

    else:
        raise ValueError("Unreviewed provider")

    def render():
        raw = subprocess.check_output(
            [
                "helm",
                "template",
                "external-dns",
                str(chart),
                "--namespace",
                "nsplaceholder",
                "--kube-version",
                "1.34.0",
                "-f",
                "-",
            ],
            input=json.dumps(values).encode(),
        )
        objects = list(yaml.safe_load_all(raw))
        # Chart 1.23.0 exposes readiness and liveness only. Add startup to
        # the signed manifests consumed by both direct and GitOps installs.
        (deployment,) = [o for o in objects if o["kind"] == "Deployment"]
        for container in deployment["spec"]["template"]["spec"]["containers"]:
            if "startupProbe" in container:
                raise ValueError("Review the new chart startup policy")
            container["startupProbe"] = dict(
                httpGet=container["livenessProbe"]["httpGet"],
                periodSeconds=5,
                timeoutSeconds=5,
                failureThreshold=60,
                successThreshold=1,
            )
        return objects

    renders[provider] = render()
    if renders[provider] != render():
        raise ValueError("Nondeterministic render")
    profiles.append(
        dict(
            id=provider,
            resources=dict(workload="Deployment", minimum=None, recommended=None),
            storage=[],
            configuration=dict(inputs=[], distinctInputs=[], fixedValues=values),
            credentials=[],
            dependencies=[],
            networking=dict(endpoints=[]),
            tls=[],
            permissions=dict(
                hostReads=["deployments.apps", "dnsendpoints.externaldns.k8s.io"],
                installerResources=[
                    "serviceaccounts",
                    "roles",
                    "rolebindings",
                    "deployments.apps",
                    "secrets",
                    "namespaces",
                    "customresourcedefinitions",
                    "configmaps",
                ],
                runtimeApiAccess=True,
                elevatedAccess=["dnsendpoints"],
            ),
            health=dict(
                workloads=[dict(kind="Deployment", count=1)],
                checks=[dict(type="ready")],
            ),
            lifecycle=dict(retainExistingClaims=[], backupInputs=[]),
            experience=dict(
                destinations=[],
                onboarding=["Configure a provider in Networking → DNS."],
            ),
            qualification=dict(
                scenarios=["private-site" if provider == "unifi" else "public-zone"],
                exclusions=["sync"],
            ),
        )
    )
distribution = dict(
    name="external-dns",
    version="1.23.0",
    repository="https://kubernetes-sigs.github.io/external-dns/",
    archiveDigest="sha256:" + digest,
)
template = dict(
    apiVersion="marketplace.clusterdesk.local/v1alpha1",
    kind="ApplicationTemplate",
    metadata=dict(
        id="external-dns",
        version="1.4.0",
        title="ExternalDNS",
        description="Connect UniFi, Route 53 and Cloudflare, discover destinations and verify DNS records.",
        categories=["Networking"],
        documentation="https://kubernetes-sigs.github.io/external-dns/",
    ),
    spec=dict(
        distribution=distribution,
        compatibility=dict(
            os="linux", architectures=["amd64", "arm64"], reconcilers=["k3s"]
        ),
        deployment=dict(
            namespace=dict(
                suggestedName="external-dns",
                preferredIsolation="dedicated",
                choices=["create"],
            ),
            profiles=profiles,
        ),
    ),
)
with tarfile.open(chart) as archive:
    crd = yaml.safe_load(
        archive.extractfile("external-dns/crds/dnsendpoints.externaldns.k8s.io.yaml")
    )
print(
    json.dumps(
        dict(
            template=template,
            authentication=["unifi-local", "unifi-cloud", "aws-keys", "aws-stack", "cloudflare-account", "cloudflare-user", "kubernetes-secret"],
            consoleEnv="UNIFI_CONSOLE_ID",
            lock=dict(
                archiveDigest="sha256:" + digest,
                helm="v3.19.0",
                kubernetes="1.34.0",
                images=images,
            ),
            renders=renders,
            crd=crd,
        ),
        sort_keys=True,
        indent=2,
    )
)
