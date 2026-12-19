# Guided Marketplace installer

December 19, 2026 · Base revision `63d5840` · [Compare the designs](index.html) · [Owner decision](decision.md) · [Impeccable](critique.md) · [Keynote critique](keynote.md)

The [integrated installer](integrated.md) is on the local compatibility branch. The three demos use synthetic resources. [Browser trials](qualification.md) use a local host connected to isolated lab namespaces. Acceptance on the deployed consoles remains open.

## What is being reviewed

Start from the existing signed app detail. Preserve Discover, the selected namespace and the return location. Review an editable install file, the upstream defaults and a separate read-only manifest. The Helm file is the complete override document passed as K3s HelmChart valuesContent. Helm still applies upstream defaults. A claim's size and class belong to the request creating the volume. Helm receives its name. The generated credential never belongs in any YAML shown in the browser.

The offline Grafana exercise uses a real Helm 3 render of chart 15.4.0 for each combination of two Secret names, two claim names and two memory requests. Rebuild with `python3 fixture.py /path/to/grafana-15.4.0.tgz /path/to/grafana/template.yaml` using PyYAML. A new release with the bundled SQLite data store uses one replica. Requesting two demonstrates error recovery. A production control should show the limit up front.

## Signed preparation

1. Independently review each chart, named namespace, release, profile, render, values, installer, cluster discovery snapshot and archive. Keep signing keys off the server. Existing approvals bind exact live identities and retain their previous behavior.
2. A new approval may opt into creating specific resources. Define `provision` entries by input ID. Only new writable filesystem volumes and named, immutable Opaque Secrets with supported keys are eligible. The signed policy chooses names and the set of allowed class and size combinations. Put the recommended choice first. A claim must meet its minimum capacity. Use the actual SSD class UID and provisioner on Pi5. Never infer dynamic provisioning from the name of a class.
3. The following fragment illustrates the additional fields of an offline namespace grant. Replace the example class identity with the independently verified class. Use the chart's exact names and key set. Never apply this fragment to Kubernetes.

```json
{
  "claimUIDs": { "config": "create" },
  "attachments": {
    "keys": {
      "kind": "Secret",
      "name": "admin",
      "uid": "create",
      "resourceVersion": "create",
      "keys": ["admin-user", "admin-password"]
    }
  },
  "provision": {
    "keys": { "kind": "Secret", "name": "admin" },
    "config": {
      "kind": "PersistentVolumeClaim",
      "name": "settings",
      "volumes": [
        {
          "class": {
            "class": "ssd",
            "classUID": "example-only",
            "provisioner": "lab.local/ssd"
          },
          "sizeGi": 8,
          "delayed": true
        }
      ]
    }
  }
}
```

4. The console requests a review at `POST /api/v1/namespaces/{ns}/management/app-installs/resources` with the complete typed intent, omitting the claims to be created, and a volumes array. An empty array selects signed defaults. Show the returned options, affected names, retention, namespace and existing resources. A changed choice needs a new review. Send the same intent, selected volumes and the returned reviewToken only on explicit confirmation. The token expires after five minutes or earlier if the policy expires. A new review never rotates a credential.
5. Creation uses only namespaced create, with a live namespace check and a fresh storage identity check. Each generated password, token or secret-key has 32 random bytes encoded as unpadded URL-safe base64. The supported admin-user key contains admin. Other formats such as ACLs and htpasswd require their own credential recipes. Resource ownership stays independent of Helm. No Secret contents appear in the review, confirmation or journal.
6. Re-read the live resource after creation and use its UID. If one write succeeds and a later one fails, a new review can resume from the recorded UID. A collision or an unrecorded response requires inspection. No replacement, deletion, automatic adoption or blind retry. Once provisioned, a replacement grant should explicitly pin the retained objects. Resource creation requires separately scoped Kubernetes permissions. No new cluster permissions were deployed.
7. The console then requests a new plan with the actual claim names and UIDs. Keep planning, final confirmation and the normal Helm admission checks intact. A previously signed grant cannot authorize new writes implicitly. A release using an existing credential or volume must have the matching policy. The current contract does not switch freely between existing and generated credentials under one grant.

## Advanced settings

Use the eligible K3s plan's helmValuesJson as the authoritative baseline. Keep a single draft in memory. Preserve comments, protected subtrees, fixed lists and exact scalar types. Reject aliases, extra documents, unknown paths, changed references outside the profile, invalid sizes and duplicate keys. Replan every typed edit and discard stale previews. No user document is passed directly to a privileged Helm controller. Compare reviewed values, render and package digests before confirmation. A policy edit needs its own review. The production manifest remains a safe projection. Editing generated Kubernetes objects would need a separate delivery design.

For a second verified combination on an existing-resource profile, set variant to true on its independent K3s grant and stage the output of prepare.py alongside the primary bundle. The alternate file stem includes the exact intent digest. Approval, namespace UID, operator attachment identities, render, archive and signature are independently checked. An unapproved edit stays blocked. An alternate cannot create resources or inherit automatic promotion. A template may explicitly bind an integer input with ID replicas to its chart path. Counts above one require a stateless Deployment, no PVCs, declared bounds, and a separate exact render. The adapter caps this path at eight. Check available and updated replicas, distinct backing pod UIDs and endpoint ownership. Stateful and single-instance profiles retain their one-pod limit.

## Acceptance still required

- Repeat keyboard and mobile checks against each deployed console, including refresh after success, partial provisioning, invalid values and a lost response. Confirm the reviewed request and actual installed spec agree. Distinguish generated and existing credentials, provisioned and reused volumes, and supported and locked replicas. Block a changed identity between review and write.
- Run through the signed-in Cluster Desk browser on Kubelab ARM64, Kubelab AMD64 and Pi5 ARM64. Isolate each release. Use one app at a time on Pi5 with SSD claims only. Pause on controller instability. No runtime migration. Use cluster reads only for independent evidence after browser actions. Keep Plex pending and automatic upgrades off.
- For each release, record host revision, chart digest, namespace, architecture, selected values, resource generation path, readiness, functional authentication, mounted volume, result after refresh in Installed and Apps, and cleanup. Record access by protocol. A web app needs an actual browser destination. A local port-forward alone cannot establish deployed-console Open. Track blocked and unsupported profiles separately in the [workflow register](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/main/intake/labs/WORKFLOWS.md).
