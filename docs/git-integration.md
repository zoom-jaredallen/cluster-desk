# GitHub and Flux administration

Cluster Desk marks VMs and CDI DataVolumes with a branch icon when both Flux Kustomization tracking labels are present. Hover or focus the icon to identify the owner. Labels are a hint. Each VM commit also checks the live inventory, GitRepository, branch, applied revision, permissions and VM identity.

## Connect one repository

Use this feature only with trusted cluster administrators and an HTTPS deployment. Install Sealed Secrets and point Flux at a directory containing an explicit `kustomization.yaml` for Cluster Desk. Pin the controller's public sealing certificate from a trusted connection, for example with `kubeseal --fetch-cert` and the controller's actual name and namespace. Refresh the pin before expiry or after key replacement. Keep controller recovery keys secure.

```yaml
gitIntegration:
  enabled: true
  repository: example/lab
  branch: main
  directory: clusters/lab/apps/cluster-desk
  certificate: |
    -----BEGIN CERTIFICATE-----
    ...public sealing certificate...
    -----END CERTIFICATE-----
```

1. Create an expiring fine-grained GitHub token restricted to that repository with **Contents** read and write. Branch rules must allow direct commits. Use manual Git review when pull requests are required.
2. Open **Settings → Git**, enter the token, type the repository name and select **Save as SealedSecret**. The server uses the submitted token for this first commit. Only ciphertext and public manifest metadata enter Git. The first commit adds the manifest to the directory's resource list.
3. Follow the commit in GitHub. Wait for Flux, the controller and Kubernetes volume projection. Refresh Settings. Mounted means a token file exists. A VM review tests read access, and GitHub enforces write permissions on submission.
4. Rotate with a new token in the same form. Check the controller's sync status and allow time for the new file to propagate. Revoke the previous token in GitHub and verify a fresh review. To disconnect, revoke access, remove the encrypted manifest and its resources entry through Git, verify removal of the generated Secret and disable the chart option. Revocation also protects against replay of old ciphertext from Git history.

The integration is off by default. It supports writable local mode and managed cluster-wide administrators. The PAT reaches the server transiently over HTTPS. Disable request-body capture at proxies and tracing systems. The UI clears the field on submission and never returns the stored value. The Bitnami controller decrypts into `cluster-desk-github` in the release namespace, key `token`. The app reads the optional, read-only projection for each operation. Protect Secret reads, pod creation and exec, backups, controller keys and the ability to change the pinned repository, certificate or deployment. Kubernetes Secrets require their own access controls and encryption at rest. Anyone with the token has its GitHub privileges, which can affect every resource Flux applies from that repository. Use a dedicated identity. No additional Kubernetes permissions are granted by this chart option.

## Review a VM operation

Select one marked guest and choose Start, Stop or Delete. Enter the VM file relative to the owning Flux root. Check the repository, branch, file, proposed edit and any disk references. Type the guest name to commit. Check Git history before retrying a timeout. Confirm reconciliation in GitOps and the VM inventory. A successful commit can still fail repository checks or reconciliation.

- Stop changes `Always` to `Halted`. Start changes `Halted` to `Always`. Review other run strategies manually. Stopping a guest leaves separate CDI uploads pending.
- Stop first and wait for the instance to disappear before removing a guest. Delete removes its explicit Kustomize resource entry. Flux pruning removes the VM. The inactive source file remains in Git. Check repository-specific tests, DNS, Services, dependents and backups. Restoring the entry can recreate the VM.
- Deletion requires pruning and a fresh storage review. VM-owned disks and disk templates require manual review. Avoid concurrent edits until reconciliation completes. Git checks the expected branch head atomically. Kubernetes can still change between review, commit and pruning.
- Only plain local resource chains and single-document VM files with explicit identities are supported. Keep another resource in the final Kustomization. Use Git directly for generated manifests, overlays with transforms, remote clusters, Helm ownership, unsupported formatting or ambiguous paths. Cluster Desk does not automatically merge conflicts, bypass protection or issue a parallel live deletion.
- For standalone guests waiting on a disk, Stop rechecks the pending instance and revisions. After the instance disappears a halted guest can show Stopped in inventory while KubeVirt reports Provisioning for its disk. Inspect the separate DataVolume before restarting. New local uploads default to filesystem storage with a single writer. Select the desired storage class explicitly where several defaults exist. Existing uploads are unchanged.

## Review a cert-manager version change

The Marketplace can commit an upgrade or rollback to the connected branch
when Flux owns both the cert-manager HelmRelease and OCIRepository in
`flux-system`. Enable Certificates and connect the repository as described
above. The Git directory setting locates Cluster Desk's sealed credential.
The controller file path comes from its owning Flux Kustomization.

Use a dedicated source directory containing the exact curated
`cert-manager.yaml` and this `kustomization.yaml` file.

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - cert-manager.yaml
```

Both objects must be Ready and listed in the same Kustomization inventory.
The Kustomization and GitRepository must have applied the configured branch
head. Review the chart and five image digests, the destination and the branch.
Type `cert-manager` to approve within five minutes. A changed actor, branch
head, owner, resource revision or dependency check requires a fresh review.
The server checks the source file against the signed recipe or its pinned
predecessor and submits one conditional commit. The UI receives only the
public pin summaries and source coordinates.

Wait for the owning Kustomization to apply the returned commit, then check
the HelmRelease revision and readiness. Check Git history before retrying
an interrupted submission. If reconciliation fails, inspect the Flux
conditions and review a revert in Git. Use manual Git review for overlays,
custom values, installations, removal and protected branches requiring a pull
request. See [Marketplace maintenance](marketplace.md) for version limits
and retention checks.
