# Clusters and application recovery

Open **Workspace → Clusters** to compare installations. Select a row to inspect its stable ID, origin, observed time, available CPU and applications. Two installations can have the same display name. **CPU usage** uses live metrics. **Available CPU** is an estimate based on allocatable capacity and assigned Pod requests on ready, schedulable nodes. A missing measurement stays unknown.

**Find application** searches accessible Deployments and containers. Clear the namespace filter to include other authorized namespaces. Use the UID to distinguish a replacement object. **Partial coverage** means some observations are missing. Narrow the search or select a single installation to continue. A namespace-scoped user can search that scope without receiving cluster-wide capacity. The view requests up to ten peers, three concurrently, with three seconds per peer. Local observations load separately. Results are limited to 100 rows and 512 KiB per response.

## Connect installations

With no directory, the console stays local and makes no peer requests. The Helm chart can mount an existing Secret named by `fleetSecret`. Its `fleet.json` key becomes the file named by `CLUSTERDESK_FLEET_FILE`. Keep it outside source control and restrict Secret access. Use a separate state volume and identity for each installation. The directory can contain up to 100 peers in 64 KiB. Its labels and origins are visible to authorized console users. Omit peers whose existence must be private.

Start with independent sign-in. Set a unique stable lowercase installation ID and the approved HTTPS origins. Use lowercase DNS labels for IDs. Omit paths, query strings, credentials, the default port and trailing slashes. For example, East can link to West with this file.

```json
{
  "id": "east",
  "peers": [
    {"id": "west", "label": "Harbour", "origin": "https://west.example.test"}
  ]
}
```

The peer opens its own console. Sign in there and verify its identity before selecting the destination. A display label never chooses a write target.

### Optional signed reads

Only enable signed reads between managed installations with trusted HTTPS, correct public origins and synchronized clocks. Each side must trust the other's HTTPS issuer. Preserve the original host and the `X-ClusterDesk-Federation` header. A proxy that requires an interactive login or adds bearer credentials or cookies to these signed reads prevents delegation. Keep the usual access controls on all other requests. Treat the two administrators as separate trust boundaries. Read the [trust decision](development/multi-cluster-management/trust.md).

Generate an independent Ed25519 signing key per installation in a protected local directory. The file uses standard base64 of the raw 32-byte seed and of the peer's 32-byte public key. The following example requires OpenSSL 3 or later and writes the private material only to files. Run it once per installation in a fresh directory. Keep the seed in your secret manager. Exchange only the public file over a verified channel.

```sh
umask 077
openssl genpkey -algorithm ED25519 -out signing.pem
openssl pkey -in signing.pem -outform DER | tail -c 32 | openssl base64 -A > seed.b64
openssl pkey -in signing.pem -pubout -outform DER | tail -c 32 | openssl base64 -A > public.b64
```

These are templates for one-way access. Substitute values privately before mounting. The `allow` list at East names the local actors who can request West. West maps each incoming actor to a current local account with an exact expected role. The account must already exist. Use a restricted viewer for ordinary inventory. Only grant export to an administrator who needs to supply verified release evidence.

**East, where the destination runs**

```json
{
  "id": "east",
  "seed": "<east seed>",
  "peers": [{
    "id": "west", "label": "Harbour", "origin": "https://west.example.test",
    "publicKey": "<west public key>", "allow": ["reader", "deployer"]
  }]
}
```

**West, where the source runs**

```json
{
  "id": "west",
  "seed": "<west seed>",
  "peers": [{
    "id": "east", "label": "Harbour", "origin": "https://east.example.test",
    "publicKey": "<east public key>",
    "grants": {
      "reader": {"account": "observer", "role": "viewer"},
      "deployer": {"account": "publisher", "role": "administrator", "export": true}
    }
  }]
}
```

A grant permits signed summary and search requests, plus release evidence when explicitly enabled. Each request is bound to its audience, actor, origin, URI, time and a single-use nonce. The receiving console accepts no remote writes. It applies its own role and namespace policy. A change to either grant takes effect on the next read of the mounted file. Allow for Kubernetes Secret projection delay. Refresh the workspace after revocation. A new peer or change to an ID, key or origin requires administrator verification and a restart. Keep the same installation ID when renaming the display label.

## Promote a release

1. Work in the **destination** console. Choose its Deployment and container, then **Compare release**. If it belongs to a peer, open that console and sign in there. For a same-installation promotion, choose a different namespace or Deployment.
2. Choose a known-good source and select **Review promotion**. The source must be healthy and running an immutable digest. Check the destination image, index and platform manifest, local settings, owner and recovery availability. Both installations need approved [registry profiles](development/application-deployment/registry.md) for the repository and namespace. Pull access is separately checked at the destination.
3. Resolve missing binding slots, permissions, quota, capacity or incompatible platforms at their owner. A credential may have a different Secret name and key at each site. The application must still receive the expected environment variable or mount. Evidence contains logical binding fingerprints. It excludes Secret values and volume contents. A matching slot cannot prove the application accepts the credentials or data format.
4. Enter the displayed installation ID and namespace exactly. Review expires within two minutes. Applying rechecks the source and the destination. Changed objects or expired evidence require another review. An accepted standalone operation patches one image field with UID, resource version and container preconditions. A supported Flux change opens a draft in the authorized Git repository. An unsupported Git stack offers a downloadable comparison for its owner. It cannot submit a change.
5. Save the request ID and check **History**. A draft, approval, merge, Flux observation, rollout, ready endpoints and running image are separate evidence. Check the [configured route probes](route-diagnostics.md) and verify application behavior. Without a configured probe, a verified rollout gives no assurance about external reachability.

### Enablement and access

Promotion writes default off. The managed chart requires `managed.enabled`, cluster-wide administrator scope, `allowWrites`, retained persistence, `imageRegistrySecret` and `operations.promotions: true`. Keep the feature off where these privileges are inappropriate. The server switch is `CLUSTERDESK_PROMOTIONS=true`. Local mode also requires enabled writes and persistent state. The chart does not grant additional Kubernetes permissions. Use the existing [workload proposal configuration](evidence/gitops-automation.md) for draft submissions.

Allow only required reads, including namespace identity, Deployments, ReplicaSets, Pods, nodes, Services, EndpointSlices, Ingresses, ServiceAccounts, quotas, limits and any referenced configuration, claims and storage classes. Check access to Flux ownership evidence. Use named Secret reads wherever practical. A standalone patch also needs permission to patch that Deployment, including server-side dry-run. A peer export never grants these rights. Inventory works independently of the write switch.

## Recover or disconnect

If an acknowledgement is lost, check the destination receipt before retrying. **Retry original request** reuses the original intent and ID. A tab remembers up to 20 receipt references. Use the namespace and request ID to look up older work after closing the tab. The destination database retains the operation, including its original outcome after a later reversal. Keep the installation ID, namespace identity and operator account stable. Enrol the destination before its first promotion. Operations made under the implicit ID `local` remain scoped to that ID. When disconnecting, keep the installation's ID in the directory and remove its peers. Monitor disk space because accepted promotion receipts do not expire automatically. They are local operational state. A portable settings backup does not carry this journal.

To recover a stateless application, choose **Review restore** on the receipt. Check the previous verified target image and confirm a separate change through the same owner. Source availability is unnecessary after submission. A PVC-backed destination requires current [recovery evidence](resilience-and-infrastructure.md) for forward changes. Automatic reversal is withheld where data compatibility is unknown. Never treat an older container image as a data restore.

To suspend changes, turn off promotions, retain the database and reconcile accepted requests and open PRs. Remove the peer grants at both ends, refresh and confirm that neither side returns remote observations. Removing a peer leaves local applications, history, storage, users and the other installation intact. For a replacement installation, use a fresh ID and independently verify its origin and key.

See the [qualification record](evidence/multi-cluster-management.md) before enabling this on a shared installation.
