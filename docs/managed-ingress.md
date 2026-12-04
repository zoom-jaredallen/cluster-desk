# VM administration through an authenticating ingress

Use this optional profile for a small group of trusted operators sharing one Kubernetes service account. Keep the default caller profile when each person needs independent Kubernetes RBAC. The chart starts with writes disabled and creates no management grants.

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

## Configure the chart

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

The application keeps the newest 500 write-route records, including console access and denied operations that reach the handler. Each records actor, route, namespace, available resource name, time, request ID and HTTP outcome. A stream appears when it closes. An accepted request can fail later in Kubernetes. Check observed state after a disconnect. Activity omits request bodies, credentials, console contents and upload bytes. Records are also emitted to process logs. A persistence failure is logged and does not undo a completed operation.

Users see their own records. Managed administrators can see all. Caller-token sessions use an opaque identifier that changes with the credential. Kubernetes sees the shared service account in managed mode. Keep independent Kubernetes audit logs where durable evidence is required.

To suspend changes, disable allowWrites and remove the namespace grants. For rollback restore the previous chart, image, service transport, authentication profile and RBAC together. Keep the history volume until its retention requirements are satisfied.
