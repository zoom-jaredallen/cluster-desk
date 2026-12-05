# Certificate qualification

Test date 5 December 2026. The integrated application and chart were tested from local main at `449a45f`. The release then updated version metadata and test coverage. These results apply to local builds. The subsequent [RC17 release and rollout](validation.md) used the signed multi-architecture image. The earlier mixed-host trials used local binaries.

## Automated checks

The development suite passed, including 141 browser cases. The separate certificate platform browser check passed and now runs under `make verify-development`. The focused race suite also passed with the WebAuthn browser test enabled. Repeat the latter with Chrome and OpenSSL 3 available.

```sh
CLUSTERDESK_TEST_EXPORT_BROWSER=1 CLUSTERDESK_TEST_OPENSSL="$(command -v openssl)" \
  go test -race ./internal/app -run 'TestPKI|TestCertificate'
```

## Kubelab

K3s v1.36.3+k3s1 ran cert-manager v1.21.3. Both candidates served the production web bundle from a cross-compiled Linux binary on native hardware. Each ran in a unique namespace, with its own service account, short-lived TLS credentials, loopback port forward and disposable Activity file. Chrome presented the pinned test client certificate and a test identity. A virtual authenticator exercised WebAuthn. Enrollment approval updated a separate projected ConfigMap outside Cluster Desk.

| Check | ARM64 | AMD64 |
| --- | --- | --- |
| Controller readiness, bounded logs and denied viewer log request | Pass | Pass |
| Browser creates a reviewed SelfSigned ClusterIssuer | Pass | Pass |
| API creates a root Certificate and namespaced CA Issuer | Pass | Pass |
| Browser requests a leaf using the advanced policy form | Pass | Pass |
| Stale edit rejected, then wildcard edit succeeds | Pass | Pass |
| Browser renewal and API rotation, independent serial and key comparison | Pass | Pass |
| Issuance trace, Activity and request status | Pass | Pass |
| Calendar snapshot contains the leaf, desktop and phone layout checks | Pass | Pass |
| Public chain, PEM, DER and CA downloads checked against the disposable Secret | Pass | Pass |
| Approved encrypted PKCS#8 and PKCS#12 downloads, OpenSSL key comparison and wrong-password rejection | Pass | Pass |
| Missing signer recovered, standalone CSR issued, disabled manual approval rejected | Pass | Pass |
| Dormant workload blocks retirement, ownership label forces Git handoff, direct retirement retains Secret | Pass | Pass |

The ARM64 binary SHA-256 was `abd6785b1ca611a8ac2ee877c8c24a41742a0a6af1d889b09815369bccfa185c`. The AMD64 binary SHA-256 was `f1cee1439d89baad2772ba3500c70eee2f97a1e1d6f3ee7a06628e6a7d3a7134`. These identify test executables. Rebuild from the intended release commit before publishing.

Both runs removed their temporary resources. A final inventory found no matching test namespaces, ClusterIssuers, roles or bindings. The installed Cluster Desk deployment stayed available, the original ClusterIssuer was Ready and the inventory returned to 28 Certificates. The disposable control plane used below was removed after recovery.

### Repeat the mixed-cluster check

Review [the fixture](../scripts/e2e/certificates.py) and use an explicitly selected lab. Set `KUBECONFIG` to its configuration. Independently verify the target and set `EXPECTED_UID` to the known kube-system namespace UID. Use Go, Node, Chrome, kubectl, Python and OpenSSL 3. Set `CHROME_BIN` if needed.

```sh
(cd web && npm ci && npm run build)
export OUT="$(mktemp -d)"
for arch in arm64 amd64
do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$OUT/$arch" ./cmd/clusterdesk
  python3 -B scripts/e2e/certificates.py --kubeconfig "$KUBECONFIG" \
    --cluster-uid "$EXPECTED_UID" --arch "$arch" --binary "$OUT/$arch" \
    --openssl "$(command -v openssl)" --browser || break
done
```

The test creates its own namespace, temporary RBAC including a diagnostics reader in cert-manager, a SelfSigned ClusterIssuer and disposable keys. Kubernetes cannot limit ClusterIssuer create to a single name using resourceNames. Only run this in a trusted lab. It requires the normal approver and independent TLS Secret retention. Keep the recorded fixture prefix until namespace termination and verify that cluster roles, bindings, the test ClusterIssuer and controller namespace grants are gone. An interrupted process may require manual cleanup. Do not delete similarly named resources without verifying identity.

## Disposable control plane

We used a separate Docker-backed ARM64 K3s v1.34.13 cluster with cert-manager chart v1.21.3 and its CRDs. Provisioning and Helm lifecycle tests used the test harness and shell. The actual administrator operations below used Cluster Desk. Do not change a shared cluster's approval policy to repeat these checks.

- With automatic approval disabled on the disposable release, the application created a signing credential, CA Issuer and two real requests. Browser approval produced an issued request. Browser denial produced a denied request. We restored the normal approver through Helm rollback.
- With normal approval, a private Pebble v2.10.3 directory registered an account. The test exercised an opaque credential create and rotation plus admission of a Route 53 solver with dummy references on a disjoint zone. A real HTTP-01 challenge went through Traefik v3.7.1. The trace included the request, Order and Challenge. The served leaf initially differed from the issued certificate. After configuring the test Ingress it matched. The console correctly reported that the local Pebble chain was untrusted.
- The test did not contact Route 53 or use a public ACME account. A successful admission check cannot establish IAM permissions or public DNS propagation.
- After Helm uninstall with CRD retention, the test Certificate remained and the TLS Secret kept its UID. Reinstalling the same chart restored Ready status for the Issuer and Certificate with the same Secret UID. This exercised recovery with retained resources. A backup restore after CRD loss remains untested.

Both scripts below require a disposable loopback kubeconfig with administrative access. Build the local executable with `go build -o "$OUT/local" ./cmd/clusterdesk` after building the web assets.

1. For the [decision test](../scripts/e2e/certificate_decisions.py), set the disposable Helm value `disableAutoApproval=true` and wait for the controller rollout. Run `python3 -B scripts/e2e/certificate_decisions.py --kubeconfig "$TEST_CONFIG" --binary "$OUT/local" --openssl "$(command -v openssl)"`. Restore the prior Helm revision before testing HTTP-01.
2. For the [ACME test](../scripts/e2e/certificate_acme.py), expose Traefik through the internal Service `traefik.kube-system` on ports 80 and 443 with ingress class `traefik`. Ensure the test DNS name `traefik.kube-system.svc.cluster.local` resolves from cert-manager and Pebble. Reserve this name for the test.
3. Deploy Pebble in namespace `trial-acme`. Start with its test configuration, set HTTP validation to port 80 and TLS validation to 443, supply a test server certificate for `pebble.trial-acme.svc.cluster.local` and expose its directory on port 14000. Use a private test CA. Keep validation enabled. The management port needs no Service. Set `PEBBLE_VA_NOSLEEP=1` and `PEBBLE_WFE_NONCEREJECT=0` for repeatability.
4. Run `python3 -B scripts/e2e/certificate_acme.py --kubeconfig "$TEST_CONFIG" --binary "$OUT/local" --pebble-ca "$TEST_CA_PEM"`. Remove the disposable cluster and its keys when finished.

## RC17 Route 53 staging

On 5 December 2026 the deployed RC17 console completed a public DNS-01 trial with the Let’s Encrypt staging directory. The administrator used the authenticated application API for reviewed changes and the browser for inspection. Separate checks inspected live Kubernetes objects and public DNS. This trial did not require a new hosted zone, delegation, IAM identity or a change to the production ClusterIssuer.

1. Confirm the public hosted zone matches its authoritative delegation. Reserve a random test subtree with no challenge records. Review credentials and authorisation before repeating. This lab referenced the existing Route 53 Secret in place. A dedicated restricted test identity is preferable where available.
2. Create a temporary namespaced ACME Issuer in the credential namespace. Use a fresh account Secret, an explicit hosted zone ID, the staging directory and a DNS zone selector limited to the test subtree. A selector controls solver choice. It does not reduce IAM permissions.
3. Request `*.trial.example.test` and `app.deep.trial.example.test`, substituting the reserved subtree. The first trial requested a single-level host already covered by the wildcard. The CA rejected that redundant name. Editing the policy through Cluster Desk to use the deeper hostname recovered issuance.
4. Observe the CertificateRequest, Order and both Challenges while validation runs. We saw both TXT records in Route 53 and from an authoritative server. Both Challenges became valid. After automatic cleanup, the browser still showed the issued request and valid Order. Challenge objects are transient.
5. Compare the issued chain against the TLS Secret, match the CSR public key to the leaf, and verify the leaf signature against the supplied staging intermediate and both hostnames. All checks passed with OpenSSL 3. The staging chain is unsuitable for production trust.
6. Retire the temporary Certificate and Issuer through the application. Remove only the generated test account and output Secrets, checking their UIDs. Verify the production issuer is Ready and the test resources are gone. Both TXT records disappeared from Route 53 and all four authoritative servers. The original credentials stayed in place. Removing local material does not erase CA records or revoke the staging certificate.

## Scale and release boundaries

The local Apple M1 benchmark served pre-encoded pages covering 100 namespaces over loopback. Five iterations averaged 8.50 ms for 500 Certificates and 47.07 ms for 2,000. Allocations were 4.45 MB and 19.03 MB per request respectively. These are backend projection measurements. They exclude real cluster latency, browser rendering and steady-state memory. Repeat with `go test ./internal/app -run '^$' -bench '^BenchmarkPKIInventory$' -benchtime=5x`.

Before enabling private export, verify the [privilege boundary](certificate-exports.md#privilege-boundary), retention, backup and Activity durability under the actual ingress. Test a physical passkey, proxy body logging and buffering, and access through other administrator features. The isolated fixture bypasses the installed ingress and uses ephemeral storage. Keep private downloads off until those checks pass.

The lab evidence covers manual renewal and rotation. Still exercise automatic renewal over time, key retention under Never, CA rollover with overlapping trust, PFX import into another application and interruption during a batch. Repeat the mixed API and browser journeys entirely through the browser before claiming every administrative path has been exercised there.

Remaining provider qualification includes production ACME, Cloudflare DNS-01, Gateway HTTP-01, Vault and Venafi. A real reviewed repository merge, rollback and post-merge tracking remain outside the label-based Git handoff trial. Trust distribution and alert delivery need their own operators and end-to-end checks. The [platform view](certificate-platform.md) prepares reviewed changes and links to installed management workflows. Standalone controller installation, arbitrary upgrades and destructive teardown still require separate platform administration. Raspberry Pi performance, production trust and private exports through the installed ingress remain unqualified.
