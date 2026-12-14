# Signed Marketplace repositories

In **Marketplace → Discover**, search by ID, title or publisher. For example,
`flux-sources` and `Flux Sources` find the same viewer. Open **Details** to
compare versions and their permissions, architectures and declared resources.
Only a matching trusted bundled offer can enter viewer review. Check the
namespace and permission changes before exporting a GitOps proposal.

Controller details load a read-only lifecycle report. API detection can
make a resource workspace available even when another tool owns the
controller. Check the owner before planning maintenance. A catalog version
describes the package on offer. A Git pin describes desired configuration.
An unverified installed version means the report lacks reliable evidence.

Browser history retains Marketplace tabs, discovery searches and package
links. Keep secrets out of search fields. A reload never confirms a change.

Cluster Desk reads a common inventory from bundled controller and viewer adapters
and signed directory snapshots. Use **Marketplace → Repositories** as a
write-enabled cluster administrator to inspect publishers, versions,
architectures, requested permissions and artifact hashes. Select a package
for details. The browser receives public inventory only.

The bundled controller planner still recognizes its audited cert-manager
and Flux inputs. An imported name cannot substitute a chart, grant access
or enable a handler. Snapshot entries describe packages. This release
does not download or execute their artifacts, install images or applications,
resolve dependency graphs, or compare minimum versions with a live cluster.
A signature authenticates the index bytes. Verify artifact bytes independently
against their digest before using them.

## Try a local repository

Use OpenSSL 3 with Ed25519 support. On macOS, if `openssl version`
reports LibreSSL, use an installed OpenSSL 3 binary first on PATH.
For Homebrew, run `export PATH="$(brew --prefix openssl@3)/bin:$PATH"`.
Use the extracted developer kit in a temporary directory. In a checkout,
use examples/marketplace instead of starters/marketplace. The Ubuntu Server,
Pi-hole and cert-manager examples use invented requirements, placeholder
digests and reserved example.invalid addresses. Never deploy these fixtures.

```sh
umask 077
mkdir private snapshots trust
openssl genpkey -algorithm ED25519 -out private/key.pem
pub=$(openssl pkey -in private/key.pem -pubout -outform DER | tail -c 32 | openssl base64 -A)
cat >trust/policy.json <<POLICY
{
  "apiVersion":"marketplace.clusterdesk.local/v1",
  "grants":[{
    "publisher":"lab","repository":"examples","publicKey":"$pub",
    "minimumRevision":1,"kinds":["vm-image","application","infrastructure"]
  }],
  "revoked":[]
}
POLICY
cp starters/marketplace/index.json snapshots/examples.json
./deskapp registry sign snapshots/examples.json private/key.pem > snapshots/examples.json.sig
./deskapp registry verify snapshots/examples.json snapshots/examples.json.sig trust/policy.json
```

In real installations provision the approved 32-byte Ed25519 public key
independently, encoded in standard base64. Keep private keys outside the
checkout, distribution and server. The Go package sdk/marketplace supplies
Parse, Encode, Sign, NewStore and Verify. The editor schemas sit beside
the reference index. The Go validator additionally checks duplicate JSON
keys, overlapping releases, field semantics, signatures and size limits.

## Stage Git or OCI snapshots

Use a trusted checkout or an OCI image layout already fetched with your
normal client. The CLI reads Git's root index.json at a full commit ID or
the exact uncompressed JSON layer blob at a SHA-256 digest. Provide the
detached signature and the separately approved policy. These commands
emit the original bytes only after verification. A mutable branch, tag
or OCI manifest digest cannot replace the requested object.

```sh
./deskapp registry git "$checkout" "$commit" "$signature" trust/policy.json > candidate.json
./deskapp registry oci "$layout" "$layerDigest" "$signature" trust/policy.json > candidate.json
```

Choose one source. On success, stage the candidate and matching signature
as REPOSITORY.json and REPOSITORY.json.sig. Never redirect over a live file.
There is no background polling, outbound credential exchange or web fetch.
Use Flux to promote versioned immutable snapshots. A repository can supply
up to 256 offers and 256 KiB of metadata. A directory supports 32 indexes and
512 offers total, subject to the ConfigMap size limit. An invalid index
withholds all imported rows. A malformed trust policy or untrusted loaded
viewer fails startup. Restore the prior validated inputs to recover.

## Trust, rotation and deployment

An index declares publisher, repository, positive revision and packages.
Each package has an ID, numeric version, type, title, supported architectures,
minimum host version, dependencies, permissions, artifact URI and digest.
CPU in millicores and memory in MiB are optional. Zero means unspecified.
List separate VM images per architecture. Supported kinds are vm-image,
application, infrastructure, extension, viewer and collection. Dependencies
refer to package IDs. Keep publisher and repository identities with every ID.

Each grant authorizes one repository, publisher, allowed kinds and minimum
revision. The minimum is an operator-managed rollback floor. Advance it
when promoting an index. There is no implicit high-water mark. To rotate,
temporarily add the new key with the same owner and minimum revision, sign
the next snapshot, then revoke the old raw key's lowercase SHA-256 hex
fingerprint in revoked. Preserve the revoked grant for an explicit denial.
Trusted keys may sign only the listed kinds. Independently add a viewers
array of exact viewer names to a viewer grant to authorize review and
startup of signed viewer files. A scoped name takes precedence over the
legacy default key, even if all its scoped grants are revoked. Removing the
last grant returns the name to default policy. Re-sign or withdraw affected
viewers before revoking. The controller release key remains independent.

Use separate immutable ConfigMaps for policy.json and repository files.
Set publisherPolicyConfigMap and repositoryConfigMap in the Helm values,
keeping modulesConfigMap and moduleTrustConfigMap separate. For a direct
process set CLUSTERDESK_PUBLISHER_POLICY to the file path and
CLUSTERDESK_REPOSITORY_DIR to the snapshot directory. Policy alone is valid.
Reload by changing the immutable names and rolling out. Browser refresh
reads the running snapshot. Preserve the earlier trusted configuration for
rollback, without re-enabling revoked keys. Before downgrading to RC38,
remove scoped viewers or re-sign them under its single trusted key.

## What an administrator can verify before approval

| Input | Review | Effect |
| --- | --- | --- |
| Signed viewer package/app.json | Use deskapp compatibility on the project. Review signed files in Marketplace for resource types, selected fields, list access and added or removed permissions. | The host lists namespaced resources through the active Kubernetes identity. No Role or binding is created. |
| Signed repository index.json | Select a package in Repositories. Read the publisher's permissions and dependencies alongside the digest. | Informational only. A publisher's statement cannot establish what a Helm release would actually grant. |
| Operator policy.json | Inspect publisher grants, fingerprints, minimum revisions, allowed kinds and scoped viewer names. | Authorizes signatures for the specified inputs. It cannot grant Kubernetes access. |
| Controller installation | Review the pinned chart and effective values or the GitOps handoff. Check the installer identity separately. | The approved installer or GitOps controller applies resources under its own permissions. Review workload service accounts independently. |

For example, the Flux starter declares GitRepository and OCIRepository.
Both imply the list verb in source.toolkit.fluxcd.io/v1. The check uses
all namespaces by default or the namespace you enter during live review. A namespace-specific binding can allow a
scoped read even when the all-namespace check fails. Offline compatibility
reports cluster access as unknown. Managed deployments may use a shared
service account that also has permissions for other features. The viewer's
read-only interface does not narrow that account's Kubernetes grants.

RC40 starters include a generated `permissions.yaml`. Run
`deskapp permissions . > permissions.next` in the starter and compare it
with the report before replacing the original. The report is derived from
the exact manifest bytes. Review uses the signed declaration directly.
A viewer requires host reads and has no separate installer or runtime
identity. Older projects can omit the report.

For a managed deployment, enter one namespace in **Review signed viewer**.
After discovery, denied list checks can produce a separate Role and
RoleBinding download. Inspect the shared service account, scope and rules
before approval in Git. Anyone using that identity could benefit from the
additional access. Unknown checks block export. An all-namespace check
never produces a cluster-wide grant. Nothing applies automatically.

On upgrades and removal, look for the previous digest's grant in every
namespace that was approved. The proposed name is a lookup hint only.
Check ownership and all consumers. The export omits already allowed
resources, including any provided by the old grant. Keep required rules
in place until replacement access is independently verified. Review removal
separately in Git, then retest all affected readers. Restore the prior
binding in Git if a required read fails.

### Recommended follow-up for installation workflows

Generate a structured permissions report from the signed declaration and
rendered Kubernetes objects, bound to the package digest, namespace and
effective values. Separate host reads, installer operations and continuing
workload privileges. Include API groups, subresources, verbs, scope,
subjects and resource names. Compare declared, rendered and current grants.
Highlight differences, wildcard access, Secrets, binding changes and cluster
scope before approval. Mark unresolved permissions as unknown. Recalculate
when values, identities or artifacts change. An exported Role or Git diff
should require a distinct approval before application.
