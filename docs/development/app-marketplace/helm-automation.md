# Shared Marketplace Preview

[Implementation phases](../app-marketplace.md#automated-helm-qualification-and-shared-preview) · [Catalog source](https://github.com/zoom-jaredallen/cluster-desk-apps) · [Daily checks](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/workflows/helm-watch.yml)

## Publishing

The catalog repository checks 12 feeds daily at 02:17 UTC. Preview revision 1 contains 11 packaged applications. Homarr remains outside the package set. Plex remains pending. [Run 50024697797](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50024697797) tested Headlamp, Jellyfin and Stirling PDF on disposable native Linux AMD64 and ARM64 K3s clusters. These tests exercise controller installation, HTTP response, restart, upgrade, rollback, retention where applicable and cleanup. They do not certify every user journey or satisfy the 20-app Stable gate.

[Revision 2](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50031833391) qualified seven more pinned profiles in 14 native jobs. EMQX, Open WebUI, Renovate, RustFS, Valkey and VictoriaMetrics Single used the K3s Helm controller. Seerr used Flux with a digest-pinned OCI source. The [test matrix](https://github.com/zoom-jaredallen/cluster-desk-apps#native-preview-qualification) describes the tasks and limitations. The same 11 cards remain visible with Plex blocked. No installed release or local permission changed.

[Revision 3](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50177219797) qualified the [native Seerr package](upstream-helm.md#seerr) on ARM64 and AMD64. It replaces the Flux profile for new installs and retains the previous package in history. No other application changed.

Ten profiles can now advance automatically. Changes to chart contents beyond the chart version, locked images, dependencies or rendered effects require review. The isolated assembly job repeats the comparison and matches the input hashes from both successful native jobs. The publisher uses a Preview-only Ed25519 key in the main-only GitHub environment. Rehearsals have no publication path. Enrollment exercises a repacked baseline for K3s and repeated reconciliation of the same immutable digest for Flux. Future promotions must test the real update and return to the previous chart. Renovate 47.35.2 changed the application version and defaults, so 47.31.1 remains the qualified chart. A later eligible upstream promotion remains unobserved.

The public OCI reference is `ghcr.io/zoom-jaredallen/cluster-desk-apps:preview`. Revision 3 has manifest digest `sha256:2119db33e3e609f6604c3e02f0db2feb5e2fd6d465f5414df6e34c93d3979e7e` and signed layer `sha256:251efa075c47b39ebc3fd6fa2c9cfe2f709b4ff9d1b7b953f1c3a2c0cb47024a`. Revision 2 has manifest digest `sha256:d8141b394c6b209fea5fd653633574ae650123b8c8d3167337baf9c12700a60c` and signed layer `sha256:3b7b9c2161450bb3210d033bffd7ccfb835cfdcff9cebb17ae32c9fc99b8336b`. Revision 1 has manifest digest `sha256:6d345aee82de4dad2ace2520aa3115e21b93f494c7f704566073e56f872d5ac5`. Its signed layer is `sha256:36bec1e525a74cce0eb7d3ac9be95d6a852ffdf2318d71b1daedf196c7337d5e`. No cluster credentials, namespace grants, signing seeds or private icon assets travel with it.

## Host behavior

Cluster Desk checks GHCR anonymously at startup and every six hours. Discover issues no background registry requests. Set `marketplace.preview=false` or `CLUSTERDESK_PREVIEW=off` for disconnected or mounted-only use. Persistent chart installations retain the last verified signed snapshot in `/var/lib/clusterdesk/preview.json`. Without storage the cache and revision floor last for the process lifetime. A fresh host requires access to GHCR or an existing local mirror. An unavailable registry cannot revoke a previously cached offer until the host reconnects. Disable local authorization immediately in an emergency.

The client pins the Preview key independently of local signers. It verifies the layer digest, signature, revision, signed metadata, every package, profile and embedded blob before switching. A conflicting or older revision leaves the last good snapshot intact. A matching lab entry retains its exact local grant identity and private icon. A withdrawal removes that offer. Independent repositories stay separate.

Catalog membership conveys no write permission. Existing grants require the cluster, namespace UID, approved values, release, resources, controller, signed snapshot and admission checks to match. The lab-only `marketplace.allowEquivalentCharts=true` setting can carry a valid local K3s baseline forward to an equivalent signed pilot chart for a new install. It defaults to false. The host rechecks the baseline signature, compares package scope and the original render apart from chart labels, verifies current capabilities and repeats server dry runs at review and confirmation. Kubelab admission also binds the archive digest. An unlisted digest requires an independent GitOps policy change. Pi5 independently checks the exact Seerr chart and values at admission. No host can sign, publish, automatically upgrade or modify an installed release through this feed.

## Keeping local installation approvals through a host upgrade

Preview metadata and permission to install are independent. A host can show eleven cards while missing every local approval. For a Helm-managed host, keep the following settings in the release values or in the host's protected values file. Use the already reviewed ConfigMaps and public key for that cluster.

| Helm value | Purpose |
| --- | --- |
| `clusterName` | Match the exact identity in the signed approval. |
| `publisherPolicyConfigMap` | Mount the local publisher trust policy, independently of the catalog. |
| `repositoryConfigMap` and `marketplace.repositoryItems` | Restore the signed local repository and the key-to-path projections for its metadata, packages and icons. |
| `marketplace.approvalsConfigMap` | Mount the existing grants, renders and qualifications read-only. |
| `marketplace.qualificationPublicKey` | Verify qualifications using the cluster's Ed25519 public key encoded as 64 lowercase hexadecimal characters. Never supply a signing seed. |

Use a chart that supports these values. A chart with an older deployment template can silently omit the mounts even if Helm retains the values. Both RC71 installations use chart values for projections. Kubelab retains a post-renderer for node affinity only. Configure each mount once.

1. Verify the target identity, live image digest, release owner, current revision, signed snapshot and immutable ConfigMap contents. Record the previous release for recovery.
2. Render the next host upgrade with the intended saved values and run a server-side dry run. Compare the actual environment, volume paths, item projections and read-only flags. Stop on a changed controller, missing approvals or any unexpected edits.
3. After rollout, verify the Deployment and ready Pod, then check the host's verified Preview revision. Rehearse a subsequent Helm upgrade with the saved values alone. No signing, grant renewal or application upgrade is needed to restore a missing mount.
4. Run plan and review against the approved namespace and claim identities. The scoped lab consumer retries a single HTTP 200 `unverified` timeout at most twice with a new plan each time. It stops on denial, additional blockers or repeated timeouts. Confirmation stays outside the retry loop.
5. For an authorized install test, use an empty release namespace, a temporary operation journal and the host service account. Verify the controller UID and operation marker before removal. Record application readiness or a suspended schedule, check duplicate submission against the original owner, then verify removal and retained claim UIDs. Never remove a pre-existing release or reset a claim to retry a test.

## Opening a private web application

By default, a private chart has no browser route. Provision a dedicated HTTPS Ingress, DNS, trusted certificate, authentication and network policy independently. Protect first-run setup before installing the app. Keep the application on a different origin from the console. Verify the route and the intended audience before adding it to the host chart.

```yaml
marketplace:
  launchRoutes:
    - namespace: media
      release: demo
      packageDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
      ingress: demo-web
      uid: replace-with-ingress-uid
      generation: 1
      host: media.example.org
```

Use the digest of the approved Marketplace package and the live Ingress UID and generation. The chart passes this list through `CLUSTERDESK_APPLICATION_ROUTES`. An empty list disables the feature. Limit configuration to four routes per namespace and 100 per host.

The scoped launcher reads the current actor's journal for the namespace UID and verifies the release, live workload, Service and endpoints. A route must have an assigned address, one TLS host, one matching rule and one root Prefix path to the observed Service and numeric port. It cannot have a default backend. Missing access or a different release, package, Ingress identity or generation suppresses the link. Recheck the route after an upgrade. The launcher never fetches an application URL or forwards console credentials. The browser still verifies DNS and TLS. Review middleware and network policy independently, including any edit that leaves the Ingress generation unchanged.

## Revision 3 lab verification on 18 December 2026

[RC71 qualification](../../validation.md#15-rc71--seerr-installation-and-private-access) supersedes the earlier access result. Kubelab’s private ingress policy blocked the source addresses used by the Kubernetes service proxy. A disposable HTTP service reproduced the 502 with the policy applied and returned 200 after a scoped exception. Allow only the verified control-plane proxy sources to reach the selected Seerr pods on TCP 5055. Recheck them when replacing control-plane nodes. The private browser route uses a separate rule for Traefik pods.

For a ready install, check `/api/v1/namespaces/seerr/services/http:seerr-seerr-chart:http/proxy/api/v1/settings/public` through each API server. Set a deadline on the calling process. The kubectl request timeout flag adds a query parameter that Seerr rejects with HTTP 400. Three rounds across three servers returned HTTP 200 and valid settings JSON. Check the private browser link separately. The installer and signed values still use a ClusterIP Service.

### Earlier RC70 test

Kubelab and Pi5 initially ran [RC70](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50178812603). Both verified revision 3 with eleven listings. Each lab has ten until-revoked K3s approvals. Plex remains blocked and installed apps never upgrade automatically. The new Seerr approval binds the namespace, existing `settings` claim, controller image, archive, values and render. [Kubelab retired the Flux pilot exception](https://github.com/zoom-jaredallen/kubelab/commit/2e86c1ee00250d155b889e48325bb91335214813) and [moved approval mounts to chart values](https://github.com/zoom-jaredallen/kubelab/commit/0b302de0ac4778f6768099a73fb0c825aaa71222). Both labs rejected an altered volume in server dry runs. Pi5 uses a new 256 MiB local-path claim. Kubelab reuses its 2 GiB claim.

The scoped test used the RC70 handlers and an isolated journal on each lab. It checked plan, review, confirmation and a duplicate confirmation, observed the native HelmChart and ready Seerr endpoints, then checked the public settings API over a private connection.

Both lab Pods ran on ARM64. The publication workflow separately exercised AMD64 and ARM64. On Kubelab the Kubernetes service proxy returned 502. A loopback port forward and an allowed client using both the service IP and DNS name succeeded. Cleanup removed only the test releases, retained both claims and left the live Marketplace journals available for first installs. Neither lab needs a Seerr account or a Flux migration for this test.

## Revision 2 lab verification on 18 December 2026

Both hosts verified signed Preview revision 2 with eleven applications and ten qualified profiles. Plex remains blocked. At revision 2, Seerr required Flux and was available only on Kubelab. Automatic upgrades remain disabled.

The lab consumer recovered from a deliberately delayed six-second namespace lookup on Kubelab. The server kept its five-second discovery deadline. The retry applies only to the lab client's read-only plan. A conflict still requires a fresh plan and review.

Pi5 Helm revision 39 had lost the local policy mounts while the immutable ConfigMaps remained intact. Revision 40 restored the bindings as Helm values and preserved the running test image. During testing, the ExternalDNS API appeared on Pi5. The original signed capability snapshot correctly stopped review. Two isolated renders of each of the nine pinned charts matched the previously approved bytes. Only the capability evidence and signatures changed. Revision 41 switched the approval ConfigMap reference. When that API disappeared, discovery matched the original inventory again. All nine reviews passed with the original signed inputs, so revision 42 restored the original reference. A server-side dry run with `--reuse-values` reproduced the entire manifest.

If Kubernetes discovery changes again, compare the API inventory, rerender against it and reverify the signed inputs before switching evidence. Stop for a new scope review if any chart, settings, resource identity, rendered output or requested permission changes. A standing approval does not bypass these checks.

| Lab | Successful installs | Controller and result |
| --- | --- | --- |
| Kubelab | 10 of 10 | Nine K3s releases and Seerr through Flux. Nine had ready endpoints and Renovate stayed suspended. |
| Pi5 | 9 of 9 | Nine K3s releases. Eight had ready endpoints and Renovate stayed suspended. |

Both labs installed EMQX, Headlamp, Jellyfin, Open WebUI, Renovate, RustFS, Stirling PDF, Valkey and VictoriaMetrics Single. The tests used the Marketplace handlers with a temporary journal, the host service account and real controllers. Duplicate confirmation returned the same operation and controller UID. The tests removed only their own releases and verified the original claims remained bound. These checks cover installation and readiness. They do not test every application feature.

Kubelab advanced from RC68 to RC69 independently. Its new image matched the registry digest. All ten plans and reviews passed again through authenticated ingress, including a fresh plan after a Valkey conflict. Pi5 kept its existing image. Seven Pi5 installs ran before the temporary API appeared. Open WebUI and the first Stirling PDF install ran with the additional API present. All nine passed another review against the final policy. The first Stirling PDF image pull took 8 minutes 47 seconds. Startup exceeded the nine-minute observer window, so the test verified the original endpoints and repeated the installation with the image cached.

## Operations

- Run `CLUSTERDESK_TEST_PUBLIC_PREVIEW=1 go test -count=1 ./internal/catalog -run TestPreviewPublic -v` to exercise the public path. Inspect the host logs for the verified revision or a refresh failure. Compare the deployed image, mounted ConfigMaps and live app reviews independently.
- To withdraw an offer, change its state to `withdrawn` in the catalog decision file, review and merge, then dispatch the normal workflow. Retain the original pins. Never move a revision tag back or delete the cache to bypass a replay check.
- Suspend the workflow if evidence or publisher integrity is in doubt. For a key compromise, disable the subscription, revoke affected grants, rotate the environment secret and ship the reviewed replacement public key before resuming. For ordinary recovery publish corrected content at a higher revision.
- The former Mac polling agent and private publisher are retired after the lab cutover. Keep existing signed mounts for local policy and RC67 recovery. The old scripts remain for historical recovery only. Do not run two publishers.
