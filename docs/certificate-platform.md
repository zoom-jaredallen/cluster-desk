# Certificate platform administration

Open **Networking → Certificates → Diagnostics → Installation and optional controllers**. Expand the section when you need cluster-wide checks. Refresh after a change. The global namespace seeds a draft destination. Controller workloads use the configured cert-manager namespace.

## Install, upgrade and recover

1. Review the Marketplace owner, catalog version, permissions and compatibility. A blocked or partial report requires investigation. On an eligible fresh Flux installation, inspect and download the pinned manifest. Confirm the active repository path and include the file in the owning Kustomization. Review the Git diff and merge through the repository.
2. For an existing release, open its delivery history. Matches by chart or release name are leads. Confirm the actual installation, especially with renamed charts or remote targets. The Git directory link requires a local Flux inventory match and matching applied and Git artifact revisions. It supports straightforward GitHub branch paths. Confirm the actual file and current revision there.
3. For a direct chart version pin, a later stable catalog patch in the same minor can appear as a field comparison. Verify the publisher, chart digest, image overrides, Kubernetes compatibility and migration notes independently. Preserve existing values. Review CRD storage versions, webhook availability and cluster RBAC before merging. Use existing Helm actions only where the release supports them.
4. Follow delivery and controller rollouts. Review a restart from the rollout if eligible. CRD establishment and webhook CA presence are configuration signals. Test admission and issue a disposable leaf to verify recovery. Check data compatibility before reverting source or reviewing rollback.
5. Before removal, inventory certificates, issuers, Secret owner references, consumers and trust across all namespaces. Back up configuration and credentials securely and rehearse recovery in isolation. Keep CRDs and issued Secrets. Incomplete coverage blocks a safe removal decision.

The panel has no standalone Job launcher, arbitrary chart executor or teardown action. Standalone changes stay with the separate installation operator. This workflow has only been exercised with local fixtures.

## Optional Git drafts

**Prepare trust bundle** checks the [trust-manager Bundle API](https://cert-manager.io/docs/trust/trust-manager/), the destination namespace, name collisions and the public source ConfigMap. Enter the actual trust namespace. Verify each CA fingerprint independently. The server accepts up to 16 currently valid CA certificates in `ca.crt` and returns only references and fingerprints. The Bundle targets one namespace by its standard name label. Restrict source writers because updates propagate automatically. Check sync, reload consumers, verify both trust paths during rotation and retire old roots only after migration.

**Prepare expiry alert** creates a PrometheusRule draft for one namespace and a threshold of 1–90 days. Check the [cert-manager metrics](https://cert-manager.io/docs/devops-tips/prometheus-metrics/) scrape, especially name and namespace relabeling. The rule groups replicas by certificate identity, excludes zero timestamps and waits 15 minutes. Monitor missing series separately. Add required rule selector labels in Git. Configure routing, grouping, resolved notifications and bounded silences in the existing Alertmanager. Test delivery and recovery independently.

Both drafts are snapshots. Recheck identity, access, name availability and admission in the source review before merging. The panel never submits either manifest. [Approver policy](https://cert-manager.io/docs/policy/approval/approver-policy/) discovery is informational. Manage rules and signer bindings through their owner.

## Access and coverage

The installation report uses local mode or a managed all-namespace administrator. Draft review also requires writes enabled in the app. All upstream requests use the caller transport. No additional Kubernetes mutation permissions are needed.

* Existing Marketplace, diagnostics, delivery and rollout permissions apply on their respective screens.
* Allow discovery and list on the supported HelmRelease, Bundle, CertificateRequestPolicy, PrometheusRule, Alertmanager and admission webhook APIs as appropriate. The report reads one page of up to 100 objects per API and marks incomplete lists. It gets the six named cert-manager and ACME CRDs. At most four candidate releases receive extra Kustomization and GitRepository lookups.
* Drafts need get on the destination Namespace and proposed Bundle or PrometheusRule. Trust review also needs get on the source and destination ConfigMaps. Denied optional checks leave unrelated checks usable.

Run `go test -race ./internal/app -run TestPKIPlatform` and, from web, `node --test tests/certificate-platform.test.mjs` for isolated regression checks.
