# Managed VM administration

Use this optional profile for a small group of trusted operators sharing one Kubernetes service account. People sign in with [built-in accounts](#built-in-accounts). The older [authenticating ingress](#configure-an-authenticating-ingress-deprecated) remains available but is deprecated. Keep the default caller profile when each person needs independent Kubernetes RBAC. The chart starts with writes disabled and creates no management grants.

## Choose access

| Role | Allowed operations |
| --- | --- |
| viewer | Read the inventory and details available to the service account. |
| operator | Also create guests and disks, upload, use consoles, change hardware and networking, request recovery operations and control power. |
| administrator | Also manage [SSH keys](ssh-keys.md), edit administration settings and template YAML, manage [guest Services and bridges](networks.md), import and expand disks, roll back snapshots, manage [VM pools](vm-pools.md), cancel eligible migrations, delete eligible resources and see other users' activity. |

Administrators can manage existing and future namespaces. Operators remain limited to the explicit workload list. Viewers remain read-only. Reads can span the cluster and expose guest configuration. VM creation, guest input, network changes and placement Jobs are powerful permissions even without delete access. Reserve both writer roles for trusted users. Use [VM administration](vm-administration.md) to review retention, restart effects and concurrency limits. Bulk operations can succeed for some guests and fail for others. Check individual results before retrying.

## Scope management permissions

The [example namespace Role](../examples/managed/guest-role.yaml) illustrates optional management grants. Remove unused rules, especially consoles, Jobs, publishing, network changes and deletion. Review Service types and allowed images with your cluster administrator. Restrict them using admission policy where appropriate. For a restricted installation, bind the trimmed Role separately in each approved namespace. For cluster-wide administration, bind a reviewed ClusterRole containing just the required workload resources and verbs. The chart creates no such grant automatically. Broad pod creation, exec and Secret reads make the service account highly privileged. Protect its identity, ingress and admission controls accordingly.

| `managed.administratorScope` | Administrator workload scope |
| --- | --- |
| `auto` (default) | All namespaces with the default empty list. Preserves existing nonempty lists on upgrade. |
| `all` | All namespaces, including newly created ones |
| `listed` | Only the nonempty `managed.writeNamespaces` list |

Operators always use `managed.writeNamespaces`. An empty list leaves them read-only. Pin the mode explicitly when changing an existing list. Outside Helm, set `CLUSTERDESK_ALL_NAMESPACE_ADMINS=true` and supply the operator list as JSON, such as `[]`. Namespace selection filters the view. Kubernetes authorization, ownership checks, admission and separate Helm installer permissions still apply.

The example omits cluster inventory reads, signer access, pod logs and bridge deletion. Bridge removal needs a separate review of consumers across namespaces. The application blocks removal if those checks are unavailable. Use the [network guide](networks.md) before enabling it. Test optional APIs and permissions with disposable objects before exposing the application.

## Built-in accounts

Cluster Desk stores accounts in its own database and signs people in with a username and password. No ingress authentication or client certificate is needed. Set `managed.authentication: accounts`:

```yaml
allowWrites: true
tls:
  secretName: desk-server
managed:
  enabled: true
  authentication: accounts
  roles:            # optional: imported once, at first-run setup
    observer: viewer
    maintainer: operator
  administratorScope: all
  writeNamespaces: [guests]
  activityClaim: desk-history   # required: accounts live on this volume
env:
  - name: CLUSTERDESK_PUBLIC_URL
    value: https://desk.example.org
```

The chart refuses accounts without `activityClaim`, an HTTPS `CLUSTERDESK_PUBLIC_URL` or operator namespaces, and with `proxyViewerUser` set. Sign-in cookies are bound to the public origin, so serve the application only at that URL. Keep `networkPolicy` limited to the ingress controller.

1. **First run.** For a new database, run `kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code` from a trusted terminal. Adjust the namespace and Deployment name as needed. Open the one-time link within 30 minutes. Issuing another link replaces it. Keep terminal output private. The server no longer prints codes to pod logs. [Quickstart](helm.md#quickstart-on-one-node) still supports code-free first setup for 30 minutes after each start while no account exists.
2. **Imported users.** Each `managed.roles` entry becomes an account with that role and a temporary password, shown once on the setup screen. Hand them over out of band. Each person must choose a new password before they can do anything else. Traefik BasicAuth passwords are not imported.
3. **Passwords** need at least 12 characters, must not contain the username and must not be a common password.
4. **Sessions** end after 12 hours idle or 7 days in total, on sign-out, on a password change (other sessions) and on any database restore.
5. **Throttling.** Repeated failures delay further attempts for that account, source address and setup screen, starting at 30 seconds and doubling to 15 minutes. Behind an ingress every request shares the controller's address, so the source limit applies to the whole route. Throttling resets when the pod restarts.

### Reset an administrator password

Set `managed.resetAdmin` to the existing administrator username and upgrade. Run `kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code` for a fresh one-time reset link. Open it privately and set the new password. The reset ends that account’s other sessions. Immediately clear `managed.resetAdmin` and upgrade again. Leaving the value set reopens recovery on restart. Restrict pod exec access to trusted operators.

### Backups

[Encrypted backups](application-storage.md) include account records with password hashes, identities, roles and bindings. They exclude sessions and setup tokens. Restoring an archive that contains accounts replaces the current accounts and access grants. An archive without accounts preserves the current accounts. Every restore signs everyone out. Review restored users and permissions before reopening access.

### Migrate from ingress authentication

1. Add every BasicAuth username to `managed.roles`, including a `proxyViewerUser`, which becomes a `viewer` entry.
2. Remove `proxyViewerUser` and `clientCertificateSecret`, set `managed.authentication: accounts` and make sure `activityClaim` is set.
3. Remove the BasicAuth middleware and the ServersTransport client certificate from the route. Keep HTTPS to the service.
4. Upgrade, complete setup and hand over the temporary passwords.

## Configure an authenticating ingress (deprecated)

`managed.authentication: ingress` and `proxyViewerUser` are deprecated and will be removed in a later release. Prefer [built-in accounts](#built-in-accounts).


Supply the release image values and an override like the following. Replace the names and configure the ingress separately.

```yaml
allowWrites: true
tls:
  secretName: desk-server
managed:
  enabled: true
  clientCertificateSecret: desk-ingress-client
  roles:
    observer: viewer
    maintainer: operator
    owner: administrator
  administratorScope: all
  writeNamespaces: [guests]  # operator access
  activityClaim: desk-history
networkPolicy:
  enabled: true
  allowedPeers:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: kube-system
      podSelector:
        matchLabels:
          app.kubernetes.io/name: traefik
env:
  - name: CLUSTERDESK_PUBLIC_URL
    value: https://desk.example.org
  - name: CLUSTERDESK_UPLOAD_PROXY
    value: https://cdi-uploadproxy.cdi.svc
  - name: CLUSTERDESK_CDI_SIGNER_NAMESPACE
    value: cdi
```

1. Terminate browser HTTPS at Traefik. Apply BasicAuth to every route, replace `X-ClusterDesk-User` with the authenticated username and remove Authorization. Use distinct DNS-label usernames and keep password material outside chart values. Preserve the public Host and support streaming and WebSocket upgrades.
2. Use HTTPS from Traefik to the service. Configure a ServersTransport with the correct server name, trusted server CA and a dedicated TLS client certificate. Reference it on the service. Keep TLS verification enabled. Only Traefik needs the client private key. The application mounts the public leaf, checks its validity and exact match on requests, and requires a known username. Only GET /healthz and GET /readyz are exempt inside the backend. Keep browser ingress authentication on both paths. Coordinate renewal on both ends. Requests can briefly fail while the two projections change.
3. Grant inventory reads separately and bind the reviewed workload permissions for your chosen scope.
4. Optionally pre-create a small writable claim for history. Omit activityClaim for memory-only history. A claim uses one replica with Recreate, so upgrades interrupt the UI and open streams. Avoid upgrading during uploads. Running guests continue independently.
5. Verify the anonymous challenge and inspect /api/v1/session after login. Confirm the role and writable flag. Cluster-wide administrators receive allNamespaceAdmin=true and omit writeNamespaces. Listed users receive the exact namespaces. Test first with disposable resources. Keep the ingress NetworkPolicy enforced.

See the [operations guide](operations.md) for probes, recovery and staged Flux upgrades.

## Activity and rollback

Database maintenance keeps the newest 10,000 Activity entries within the configured age limit (90 days by default). Cleanup runs hourly. Without persistent storage the database is lost on restart. The standalone legacy JSON file holds only the newest 500 entries. The 500-row API page limit is independent of database retention.

Activity records write routes, including console access and denied operations that reach the handler. Each records actor, route, namespace, available resource name, time, request ID and HTTP outcome. A stream appears when it closes. An accepted request can fail later in Kubernetes. Check observed state after a disconnect. Activity omits request bodies, credentials, console contents and upload bytes. Records are also emitted to process logs. A persistence failure is logged and does not undo a completed operation.

Users see their own records. Managed administrators can see all. Caller-token sessions use an opaque identifier that changes with the credential. Kubernetes sees the shared service account in managed mode. For durable attribution, forward application Activity events with actor and request ID to protected storage outside the cluster. Keep Kubernetes audit logs independently. Match events using time, resource and action. Alert on Activity persistence failures and verify that a known action remains traceable after log rotation or restore.

To suspend changes, disable allowWrites and remove the namespace grants. For rollback restore the previous chart, image, service transport, authentication profile and RBAC together. Keep the history volume until its retention requirements are satisfied.
