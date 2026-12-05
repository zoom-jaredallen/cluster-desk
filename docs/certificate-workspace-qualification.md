# Certificate workspace qualification

On 5 December 2026 the source committed as `6a23999` was tested in Kubelab. These initial tests ran alongside RC17. The [RC18 publication and rollout record](validation.md) covers subsequent testing on the installed release.

## Changes under test

[Certificate administration](certificates.md) covers the new Inventory and Health views, scoped History, renewal windows, request guidance and deployment restrictions. The existing cert-manager and Kubernetes Go clients supply the evidence. The candidate adds no controller, database, dependency or Kubernetes permission.

## Local verification

- Go 1.27.4, Node 26.3.0, Helm 3.19.0 and Chromium. Clean npm install, production build, Go and MCP race suites and vet, 20 frontend unit cases, 144 browser cases and one separate platform browser case, generated API freshness, framework checks, chart and release validation, Python test suites and compatibility checks. The OpenAPI comparison against the RC17 checkout reported no breaking changes.
- Browser fixtures exercise a 500-item inventory, page selection under filters, partial access, a trusted endpoint serving a different leaf, issuer protection, retained actions bound to object identity and explicit wildcard cleanup. Unit cases cover Sydney daylight saving changes and invalidation of delivery evidence.
- A loopback read-only candidate used the live cluster and local settings mirroring its signer admission policy. The production issuer showed registered from its current condition and protected from direct changes. Keyboard navigation restored page two and focus. Inventory, Health, History, Renewals and Issuers fit 320, 390 and 720 CSS pixels. Desktop fixtures used 1440 × 900. These checks did not include a screen reader or physical phone.

## Mixed-architecture lab

K3s v1.36.3+k3s1 with cert-manager v1.21.3. Build with `CGO_ENABLED=0 GOOS=linux GOARCH=<arch> go build -trimpath -ldflags="-s -w" -o <binary> ./cmd/clusterdesk`. Run `scripts/e2e/certificates.py` using the explicit lab kubeconfig, expected cluster UID, architecture, binary, OpenSSL 3 and `--browser`. The harness uses disposable scopes, its own signer and loopback mutual TLS.

| Candidate | SHA-256 |
| --- | --- |
| linux/arm64 | `cc6627fed040ee9099e52e12b13859abe122dd3d9126bf432ba7e01151fdd89f` |
| linux/amd64 | `b22abb88db2db722afedad8088d36ae03330a505efee5e3772fc6d84ca40d577` |

Both architectures exercised the browser Health and History views, signer setup, issuance, policy edits, renewal and rotation. Each changed serial and key was checked. The API compared the current owned request to the stored leaf. OpenSSL verified the public downloads, encrypted private key and PKCS#12 material, including wrong-password rejection. Recovery from a missing signer, CSR submission, stale review rejection, Git ownership and Secret retention also passed. The port forward logged occasional closed connections during browser navigation. Both harnesses completed their assertions.

Both the first pass and final build used fresh fixtures on each architecture. After cleanup, all four namespaces, their ClusterIssuers, cluster roles and bindings, and the temporary cert-manager diagnostic roles and bindings were absent. The installed Cluster Desk deployment remained available.

## Promotion boundaries

- Mirror the existing lab admission policy with `pki.managedIssuersOnly` and the reserved production name in `pki.reservedIssuerNames` when updating the HelmRelease. Retain Kubernetes admission. The UI cannot predict arbitrary webhook decisions.
- No external ACME order, live Traefik certificate replacement, private trust anchor installation or production private export was attempted. Live endpoint coverage requires approved SNI and literal address pairs. TLS fixtures cover matching, mismatching, untrusted and incomplete handshakes.
- The dashboard is an on-demand view. History and delivery evidence are bounded. Inventory still caps reads at 2,000 and reports incomplete coverage. Scheduled probing, long-term history, alert routing and tracking a Git change through reconciliation remain future work.
- The local binary hashes above identify the qualification fixtures. Use the separately attested release artifacts for deployment.
