# ExternalDNS 1.0.3 image rebuild

**Publication is on hold.** This development package uses two locally built images. Their GHCR names identify the intended repositories. No image, signature or listing was pushed. A fresh node needs the offline images before it can start a provider. The Admin UI still handles package installation and provider management. The Marketplace installer cannot migrate an earlier installation automatically.

## Controller health checks

Version 1.0.3 keeps both image digests from 1.0.2. The pinned Helm chart supports readiness and liveness. The [package builder](../../../scripts/marketplace/external_dns.py) adds a startup probe to each rendered container before signing. Reproduce the package with the builder so the startup probes are included in both delivery modes.

The startup probe checks `/healthz` every five seconds for up to 60 failures. After startup, six consecutive liveness failures at ten-second intervals trigger a restart. Readiness checks run every five seconds with a two-failure threshold. The webhook uses `/readyz` for readiness and the controller uses `/healthz`. Recreate preserves a single writer during credential changes. Retirement still requires the current deployment generation to be available.

## Reproduce the images

The [source build](../../../scripts/marketplace/build-dns-images.sh) checks the archived source digests for ExternalDNS 0.23.0 and the UniFi webhook 0.10.14. It updates `golang.org/x/net` to v0.64.0 in both projects. For the controller it also pins OpenTelemetry Go and its trace module to v1.47.0 to address [CVE-2026-128085](https://pkg.go.dev/vuln/GO-2026-6974). The build checks the resulting go.mod and go.sum hashes before compiling and verifies the module cache afterwards. It builds static Linux binaries with Go 1.27.5. The [OCI builder](../../../scripts/marketplace/dns_oci.py) adds a pinned certifi 2026.11.20 CA bundle, the project licenses and a non-root entry point. Each image contains one provider component. Neither contains a package manager or a shell.

Run from the Cluster Desk root with Go 1.27.5, Python 3.11 or later, Helm 3.19.0, PyYAML, curl, tar, shasum and Trivy. Use fresh paths. The build fetches public module and source inputs. The scanner checks the two image indexes against the package, extracts each verified platform into a separate temporary OCI layout and fails if the patched dependencies are absent or any medium, high or critical finding remains. The controller must contain the reviewed trace version even if a scanner database omits the advisory.

```sh
scripts/marketplace/build-dns-images.sh "$BUILD"
curl -fsSL --proto '=https' --proto-redir '=https' \
  https://github.com/kubernetes-sigs/external-dns/releases/download/external-dns-helm-chart-1.23.0/external-dns-1.23.0.tgz \
  -o "$BUILD/chart.tgz"
scripts/marketplace/check-external-dns.sh "$BUILD"
python3 scripts/marketplace/scan_dns_images.py "$BUILD" "$REPORTS"
```

The reviewed package digest is `sha256:beafea7d7df9cc839fddfcec5e9ddd481b160538c8d7dd6bb803cbd4440d190c`. A release reviewer can use [unsigned staging](../../../scripts/marketplace/prepare-external-dns.sh) with this digest and jsonschema. Verify the signed package independently before trusting the supplied indexes. An image or package change requires a fresh review and requalification.

## Offline qualification

On the dedicated Pi, verify both OCI tar checksums against the reviewed handoff. Load the archives into K3s containerd in the k8s.io namespace and verify the image tags and digest references point to the exact indexes in the signed lock. Unpack the Linux ARM64 manifests. The offline import can create an outer OCI index with a different digest. Verify its sole child is the signed index, then check the running container's image configuration against the signed ARM64 manifest. Never treat a tag alone as proof of identity.

Run the [Pi gate](../../../scripts/marketplace/dns-pi/qualify.sh) with the matching input directory and isolated simulator. Install the app through Marketplace. Record image and workload identities, check both credential generations, then remove only test-owned resources and imported references. See [qualification evidence](external-dns-qualification.md) for the separation between offline delivery and published catalog verification.
