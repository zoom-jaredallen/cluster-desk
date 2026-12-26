# Export a certificate

Open **Networking → Certificates**, select the certificate and choose **Export**. The drawer identifies the live TLS Secret, revision, validity and SHA-256 fingerprints. If it cannot verify that revision, refresh after cert-manager finishes issuing. A pruned request can make export unavailable.

| File | Contents |
| --- | --- |
| Leaf PEM or DER | The current public certificate |
| Full chain | The leaf followed by certificates supplied in `tls.crt`, in order |
| CA certificates | Public CA certificates supplied in `ca.crt`, when present. Compare their fingerprints with a trusted source before installing them. |
| Private key | An encrypted PKCS#8 PEM |
| PKCS#12 bundle | A password-protected PFX with the matching key, leaf and supplied chain |

For private files, choose your named exporter, review the exact certificate, type `namespace/name`, confirm a unique file password and verify with your approved passkey. Use 16–128 printable ASCII characters with upper and lower case, a number, a symbol and at least eight distinct characters. Avoid leading or trailing spaces. Keep the file and password separate. Check your browser's download list to confirm the save. After an interruption, start a new review.

The [qualification report](certificate-qualification.md) describes the browser and OpenSSL checks on ARM64 and AMD64, including the remaining ingress and hardware checks.

## Configure access

Exports are off until an administrator supplies a policy. Enable the Certificates workspace and application writes. Use one replica, HTTPS through to the application and a fixed `CLUSTERDESK_PUBLIC_URL` matching the browser origin. Preserve the Host and Origin headers. Exclude the export routes from request and response body logging, tracing, analytics, caches and proxy disk buffering. Verify those settings at every hop.

Mount an independently controlled JSON policy read-only and point `CLUSTERDESK_PKI_EXPORT_POLICY` at the file. For a projected Kubernetes volume, mount the directory so updates can propagate. Avoid a subPath mount. Protect both the Git source and its deployed copy from exporter edits.

```json
{
  "grants": [
    {
      "actor": "admin",
      "namespace": "lab",
      "certificate": "leaf",
      "public": true,
      "exporter": "alice"
    }
  ]
}
```

The actor is the exact authenticated name shown in Activity. In managed mode the actor must be an administrator for that namespace. The existing proxy viewer has no export access. Local mode uses `local`. Caller-token modes use the opaque Activity actor, which can change on token rotation. Omit `certificate` only to grant the namespace, including future certificates. Names match exactly. Each named exporter can appear once per matching scope. For public-only access omit `exporter` and keep private export disabled.

Allow the effective Kubernetes identity to get the namespace, get and list Certificates, list CertificateRequests and get the named destination Secret. Restrict Secret reads with `resourceNames` where possible. Export never lists Secrets. Private checks also require cert-manager API discovery, listing Issuers in scope and listing ClusterIssuers. Set `CLUSTERDESK_PKI_CLUSTER_RESOURCE_NAMESPACE` to the controller's actual cluster resource namespace.

### Retain evidence before first issuance

If you need private downloads after renewal, set `spec.revisionHistoryLimit` on the Certificate **before first issuance**. Allow enough revisions for its planned lifetime, including manual renewals, and review the limit before it fills. cert-manager v1.21 defaults to retaining one request. With that default the first renewal can remove the evidence required for private export.

Private export requires one verifiable issued CertificateRequest for every revision of this Certificate UID. Ambiguous, incomplete or in-progress owned requests also block private export. The server checks the public key against retained signing requests, issued signing certificates and supplied CA chains, including known matches elsewhere in the namespace. A reused signing key remains blocked even after its certificate expires or the current policy changes to `Always`. The current setting cannot establish how an earlier key was generated. cert-manager can create a temporary Secret for either a reused key or a fresh one. A different leaf key can qualify when history is complete. Ordinary leaf renewals can also qualify when they retain the same non-signing key.

If history has gaps, public downloads can still use the verified current revision. Raising retention cannot restore pruned evidence. For private access, issue a separate leaf Certificate with a fresh key, an unused Secret destination and sufficient retention. Verify the new public key and migrate consumers. Do not copy the previous key or reconstruct missing requests. Keep admission controls on imported and reused Secrets, especially at first issuance. The server cannot prove how a key was used before this Certificate existed or outside visible history.

### Approve a named exporter

1. Give the application a [persistent RC20 database](application-storage.md) or a writable legacy `CLUSTERDESK_ACTIVITY_FILE` on storage supporting file sync, atomic rename and directory sync. Set `CLUSTERDESK_PKI_PRIVATE_EXPORT=true` and apply the installation change. Add the person's exporter name to the grant. At this point they can enroll.
2. In the drawer select **Register passkey**. Use a browser with WebAuthn JSON support and complete device verification. The drawer returns a public credential and a SHA-256 fingerprint. Registration alone grants no private download rights.
3. A separate policy administrator verifies the person's identity and intended scope over an independent channel. Compare the fingerprint against SHA-256 of the exact compact public credential text, without a trailing newline. Through the Git web editor, add that JSON object as the grant's `credential` field. Paste it as an object. Approve through the protected repository review process. Never commit assertions, challenges, file passwords or downloaded artifacts.
4. After reconciliation and volume propagation, select **Refresh**. The exporter should show **Approved**. Test a disposable certificate before granting production access.

Remove the credential or grant to revoke it. Confirm that the live mounted policy changed and another private review fails. For a lost device revoke first, then register a replacement and repeat independent verification. For emergency shutdown remove the mounted grants and disable `CLUSTERDESK_PKI_PRIVATE_EXPORT` across the deployment. Restarting invalidates outstanding reviews. An existing copy of a private key remains usable. If compromised, rotate it, migrate consumers and arrange revocation with the issuer.

## What the server verifies

Each review lasts at most two minutes. The server binds the file format and live identities to the actor, secure browser session cookie, origin, cluster and policy. A private download consumes its review and requires a fresh WebAuthn assertion with user verification. Signature counters supplement challenge replay protection within the process. A restart clears pending reviews and returns counters to their enrollment baseline. The policy supports synchronized passkeys. Enrollment does not establish hardware provenance.

The server requires a single approved, issued CertificateRequest owned by the selected Certificate UID at the current revision. It checks the signed request, specification, issuer, Secret association, validity dates, key match, supplied chain signatures and exact issued data. Ambiguous destinations, missing coverage, mismatched material and stale identities block export. Public output is rebuilt from parsed certificates. Private export additionally requires current Ready status, a valid leaf and a built-in issuer. It excludes CA and signing keys, temporary destinations and possible issuer credential references. A matching value in an issuer specification can conservatively block a download. A chain may be incomplete. Independently verify trust and the certificate actually served by consumers.

The process admits two simultaneous operations, 256 outstanding reviews and 60 authorized requests per actor per minute. Each chain is capped at 12 certificates and 256 KiB. It accepts a key up to 32 KiB. Both private formats use AES-256 and PBKDF2 with SHA-256 and 600,000 iterations for key encryption. Files are encoded in process memory. No export endpoint writes a temporary file. The browser clears the form and revokes its object URL. Process memory, browser password managers and downloaded files remain under their respective operators' control.

Activity records authorization before transmission. A failed durable start blocks private bytes. A later entry distinguishes server transmission, interruption or unknown completion. If only authorization survived, treat the transfer as unknown. The [Activity retention policy](managed-ingress.md#activity-and-rollback) keeps up to 10,000 database entries within the configured age limit after cleanup. Legacy JSON history keeps 500. Forward sanitized audit events to protected storage for longer retention. Check ingress security logs for requests denied before route dispatch.

### Privilege boundary

A Kubernetes Secret read exposes every field to its holder. Restrict direct Secret access, workload creation and mounts, exec, impersonation, Helm, RBAC changes, policy edits and modifications to the application, trust volume or audit store. Protect cert-manager status writes and ownership metadata with RBAC and admission. Prevent signing keys and issuer credentials from being copied or reused in leaf Secrets. The reference checks cannot identify every copy or external provider use. An administrator with alternate access can bypass this drawer. Use a narrower backend identity, isolated namespaces and admission enforcement before delegating access. Keep private exports disabled where these controls cannot be established.

See the [implementation decision and local qualification](development/certificate-export-decision.md).
