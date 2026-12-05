# Certificate administration

Open **Networking → Certificates**. Start in one namespace if your account has namespaced access. The directory distinguishes unavailable APIs, denied reads, partial coverage and an empty result. Narrow the scope when the paged inventory reaches 2,000 resources. A date in the renewal calendar is a controller target. Actual issuance and the certificate currently served by an application can differ.

See the [mixed-architecture qualification report](certificate-qualification.md) for tested workflows, lab fixtures and remaining release checks.

## Set up a signer

1. Open **Issuers** and create an Issuer for one namespace or a ClusterIssuer for the cluster. Give it an explicit name and choose the provider. Review scope carefully. A ClusterIssuer may be usable from every namespace.
2. For an internal test CA, create a SelfSigned bootstrap issuer. Use advanced issuance to create a CA Certificate with a subject, CA signing usages and an explicit destination. Create a CA Issuer pointing at that Secret in the same namespace. Verify readiness and issue a disposable leaf. Distribute the public trust anchor separately. Plan root rollover and client trust overlap before expiry.
3. For ACME, test the staging directory first. Configure the account, solver selection and credential references. Use DNS-01 for wildcard names. For HTTP-01 verify the ingress class and public challenge path. Treat DNS credentials and ACME account keys as signing privileges. Provide the narrowest possible hosted-zone permissions. Test a new signer alongside the old one before moving certificates.
4. Review the rendered changes, confirm the exact name and wait for the current Ready condition. Inspect requests, Orders, Challenges, UID-linked events and logs if reconciliation stalls. Retiring a signer can strand consumers on their next renewal.

ClusterIssuer credentials live in the controller's cluster resource namespace, which may differ from its installation namespace. Set both explicitly. The credential workflow is optional. Use a separately managed Secret reference for GitOps deployments. Keep credential values out of repository changes, reports and screenshots. External issuers, unrecognized settings and third-party solver schemas may require their own controller or a source edit.

## Operate certificates

- **Issue** using the simple DNS form or the advanced policy editor. Use an allocated destination unless an application requires a specific new Secret name. Existing destinations are rejected. The conflict check and Certificate creation are separate Kubernetes operations. Admission policy must protect reserved destinations and issuer use against concurrent or independent clients.
- **Edit** names, signing policy, usages, validity, renewal or output settings. A destination change requires replacement. The server computes a narrow merge patch, checks identity and revision, and runs admission in dry-run mode. A review expires. Refresh and review again after conflicts. Preserve any fields that the form cannot represent.
- **Renew** requests reissuance through the cert-manager status condition. **Rotate** requires an explicit Always policy. A normal renewal under Always also changes the key. Check the revision, serial and public-key fingerprint after reconciliation. Acceptance alone says nothing about delivery. Batch operations submit sequentially from the open browser. Inspect each outcome before retrying. Closing the page can interrupt unsent work.
- **Verify delivery** reads the referenced TLS Secret only on demand. Check the leaf, references and the endpoint independently. Configure fixed TLS targets in Helm to compare the exact served DER leaf. Matching bytes and system trust are separate results. A single endpoint observation cannot prove that every replica reloaded.
- **Review requests** against the requester, signer, signed names, usages, lifetime, CA intent and fingerprint. Approval and denial are terminal decisions. They need a separate switch and signer grant. An installed approver can decide before you do. Never disable a shared approver just to exercise the UI.
- **Plan renewals** in month or agenda view. Download the filtered calendar snapshot again after changes. An exported file does not update automatically. Treat hostnames, namespace names and schedules as internal data.
- **Export** public PEM, DER, chain or CA files. Encrypted PKCS#8 and PKCS#12 require a separate policy, individual passkey verification, confirmation and persistent Activity. Read the [enrollment and security guide](certificate-exports.md) before enabling them.
- **Retire** only after moving consumers. Direct retirement checks local Ingress, Gateway, Pod, workload template and CA Issuer references. Missing coverage blocks deletion. Check cross-namespace Gateways, external consumers, custom resources, ClusterIssuers and copied material separately. A Certificate owner reference on the destination Secret also blocks retirement. Deleting a Certificate stops future renewal and does not revoke issued certificates. Use the issuing CA's revocation procedure for compromise.

## Git ownership and diagnostics

For Flux, Helm or parent-controlled configuration, review the proposed fields in the browser. Follow the verified source link when available. Locate the exact overlay, release values, Ingress or Gateway that owns the resource. Adapt the change there, review the repository diff and submit it in the Git provider. Check the applied revision in Delivery and return to the live object for readiness. Revert the source change through the same review process if needed. A directory link cannot identify a generated file or prove a merge. The console has no repository write token. Manual renewal is an operational status action and can run separately from a source change.

See [installation, trust and alert planning](certificate-platform.md) under Diagnostics. Use the issuance trace first. Controller log matching by name and namespace can include earlier objects with the same name. Component reads are bounded to three pods, 200 lines and 80 KiB per pod. Narrow the time window or use your existing historical log service. Redaction is best effort. Treat diagnostics and downloaded logs as sensitive. Global logs require cluster-wide administration in managed mode.

## Deployment controls

The chart grants no application permissions through these switches. Start with visibility, then add individual capabilities and their RBAC. Example values for an internal network follow.

```yaml
pki:
  namespace: cert-manager
  clusterResourceNamespace: cert-manager
  issuerEndpoints: []       # Additional exact provider=https://… entries
  tlsEndpoints:
    - app.example.test=10.0.0.10:443
  issuerCredentials: false
  ca: false
  approvals: false
  exportPolicyConfigMap: ""
  privateExport: false
```

TLS probes use only configured DNS names and literal address/port pairs. The issued leaf must cover the configured name. The server presents SNI, checks the peer chain against its system roots and requires a completed handshake without sending application data. It checks up to three targets in five seconds. Reserve these settings for trusted deployment administrators. Egress policy remains necessary for the console and cert-manager controllers. The issuer editor allows the built-in Let's Encrypt directories and Venafi Cloud endpoint only for their respective providers, plus explicitly configured provider endpoints. For example, add `vault=https://vault.example.test` to `pki.issuerEndpoints` to permit that Vault server. Verify the server and its trust chain before granting access.

### Kubernetes access

Use namespace RoleBindings unless the action truly needs cluster scope. In managed mode Kubernetes sees the application's service account. The server additionally checks the authenticated role and namespace. Only cluster-wide administrators can change a ClusterIssuer in this mode. Separate deployments or Kubernetes admission controls are needed when administrators have different signing privileges. The API checks fresh permissions and live identities on confirmation. Multi-object reads, dry runs and the final write cannot form an atomic transaction.

| Task | Minimum relevant permissions |
| --- | --- |
| Inventory and setup | Discover the served APIs. Get and list Certificates and Issuers in scope. Get Namespaces. Grant ClusterIssuer reads separately. |
| Trace and retirement checks | Get and list CertificateRequests, Orders and Challenges. List core Events, Pods, Ingresses, installed Gateways, Deployments, StatefulSets, DaemonSets, Jobs and CronJobs. Get the named destination Secret. |
| Certificate changes | Add create, patch or delete on Certificates as needed. Manual renewal requires update on certificates/status. Destination checks require Secret get even for metadata. |
| Issuer changes | Add create, patch or delete on Issuers or ClusterIssuers. Reference checks need named Secret reads. Dependency scans may require listing Certificates and CertificateRequests across namespaces for a cluster signer. |
| Credentials | Enable separately. Restrict Secret reads and writes to the correct signing scope. Kubernetes cannot constrain create by resourceNames. Use admission controls for names, types and references. |
| Requests | Create CertificateRequests for CSR submission. For decisions add update on certificaterequests/status, create on SelfSubjectAccessReviews and approve on cert-manager.io signers for the intended exact signer only. Confirm the webhook and approver policy. |
| Diagnostics | In the installation namespace list Deployments and Pods and get pods/log. Grant optional discovery and delivery source reads separately. |
| Export | Follow the separate export policy and Activity requirements. Restrict named Secret access and isolate the policy from anyone it authorizes. |

A Secret metadata check uses the same Kubernetes authorization as a full read. Do not treat an export policy as a cluster-wide barrier for a principal that can already read or mount Secrets, edit RBAC, replace the console, alter its policy or run privileged workloads. Leave protected downloads disabled where this separation cannot be enforced.

## Client decision

The server uses the [official cert-manager v1.21.3 Go client](https://github.com/cert-manager/cert-manager/tree/v1.21.3/pkg/client/clientset/versioned) for Certificate inventory, lifecycle and signing requests, and its ACME client for Orders and Challenges. Both reuse the request's Kubernetes transport. Kubernetes client-go handles discovery, authorization, workloads and Secret access. The existing dynamic adapters remain for exact admission comparisons, issuer provider fields, source metadata and optional APIs that need lossless unknown-field handling. Generated API clients come from the repository OpenAPI contract.

The Kubernetes dependencies were aligned with the cert-manager SDK and tested alongside KubeVirt. No extra certificate controller or mandatory database runs in Cluster Desk. Rolling back the console leaves issued resources under cert-manager control. Disable privileged switches, revoke unused grants and enrollment policy, and retain the Activity volume when rolling back. Previously exported keys remain outside cluster control.
