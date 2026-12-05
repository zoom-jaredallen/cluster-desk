# Certificate export dependencies

Implemented for local qualification on 5 December 2026. Certificate maintainers own this optional workflow. Revisit the design before multi-replica operation, hardware attestation requirements or a change in supported browser and importer versions.

The [export guide](../certificate-exports.md) covers permissions, verification, revocation and recovery. The implementation uses the caller's existing Kubernetes transport, cert-manager v1.21.3 typed clients and upstream `RequestMatchesSpec`. Existing discovery and dynamic lists preserve unknown issuer fields for conservative Secret reference checks. No extra controller, Kubernetes write, polling loop, external signing service or shell command runs in the application.

Go's standard library verifies X.509 signatures and key pairs. It lacks the WebAuthn ceremonies and encrypted output formats needed here. We use these [registered dependencies](clients.md) with the existing Kubernetes 0.36.2 family and KubeVirt pins.

| Dependency | Decision |
| --- | --- |
| [go-webauthn v0.18.2](https://github.com/go-webauthn/webauthn/tree/v0.18.2) | BSD licensed. Verifies registration and assertions against an explicit HTTPS origin and required user verification. Keep only the public credential fields needed for subsequent assertions. |
| [youmark/pkcs8 a2c0da244d78](https://github.com/youmark/pkcs8/tree/a2c0da244d78) | MIT licensed. Writes interoperable PBES2 encrypted PKCS#8. Pass explicit encryption and derivation settings. |
| [SSLMate go-pkcs12 v0.8.0](https://software.sslmate.com/src/go-pkcs12) | BSD licensed. Its Modern2023 profile supports common OpenSSL importers. Set the iteration count explicitly. |
| [fxamacker/cbor v2.9.4](https://github.com/fxamacker/cbor/tree/v2.9.4) | MIT licensed. Also used by WebAuthn. Direct use is confined to constructing signed test authenticator responses. |

Run the following from the repository root after installing the web dependencies and building the embedded assets. Supply a local Chrome binary through `CHROME_BIN` if needed. The optional browser test starts a loopback TLS fixture with disposable keys, creates a virtual authenticator, simulates separate policy approval and tests downloads and revocation. OpenSSL receives test data through pipes. The application never invokes it.

```sh
CLUSTERDESK_TEST_EXPORT_BROWSER=1 \
CLUSTERDESK_TEST_OPENSSL="$(command -v openssl)" \
go test -race ./internal/app -run TestPKIExport
```

Local evidence covers the drawer at 390 and 1440 pixels, both protected formats, matching public keys with OpenSSL 3, wrong passwords, denied access, stale data, replay, missing verification and failed audit persistence. This fixture bypasses the deployment's ingress and cluster. Qualify real identity headers, admission controls, devices, proxy leakage, storage durability, consumer import compatibility and mixed-architecture resource costs separately. Require independent security and dependency review before promotion. Disable private exports and remove the grants before rolling back.

For a local encoder sample run `go test ./internal/app -run '^$' -bench BenchmarkPKIExportEncryption -benchtime=4x -cpu=2`. With two workers on a busy Apple M1, four disposable ECDSA encodes per format averaged 0.61 seconds and 9.9 kB allocated per PKCS#8 operation, and 1.40 seconds and 19.2 MB allocated per PFX operation. These are aggregate throughput timings and cumulative allocations. Measure latency and peak resident memory on the target node before enabling private downloads there.
