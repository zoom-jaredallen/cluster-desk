# VM administration through an authenticating ingress

Use this optional profile for a small group of trusted operators sharing one Kubernetes service account. Keep the default caller profile when each person needs independent Kubernetes RBAC. The chart starts with writes disabled and creates no management grants.

## Choose access

| Role | Allowed operations |
| --- | --- |
| viewer | Read the inventory and details available to the service account. |
| operator | Also create guests and disks, upload, use consoles, change hardware and networking, request recovery operations and control power. |
| administrator | Also edit administration settings and template YAML, publish and withdraw [guest Services](networks.md), delete eligible resources and see other users' activity. |

All writers share one namespace list. Reads can span the cluster and expose guest configuration. VM creation, guest input, network changes and placement Jobs are powerful permissions even without delete access. Reserve both writer roles for trusted users. Use [VM administration](vm-administration.md) to review retention, restart effects and concurrency limits. Bulk operations can succeed for some guests and fail for others. Check individual results before retrying.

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
  writeNamespaces: [guests]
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
2. Use HTTPS from Traefik to the service. Configure a ServersTransport with the correct server name, trusted server CA and a dedicated TLS client certificate. Reference it on the service. Keep TLS verification enabled. Only Traefik needs the client private key. The application mounts the public leaf, checks its validity and exact match on requests, and requires a known username. Only GET /healthz is exempt inside the backend. Coordinate renewal on both ends. Requests can briefly fail while the two projections change.
3. Grant inventory reads separately. Bind management permissions to the release service account with a RoleBinding in **each selected namespace**. Include only required KubeVirt subresources, VM and CDI operations, snapshot/clone requests and optional placement Jobs. Grant get on the named CDI signer ConfigMap (`cdi-uploadproxy-signer-bundle`) in the CDI namespace for uploads. The proxy verifies the current CA for each transfer. Omit the upload variables and grant if unused. Missing permissions can disable individual actions and diagnostics.
4. Optionally pre-create a small writable claim for history. Omit activityClaim for memory-only history. A claim uses one replica with Recreate, so upgrades interrupt the UI and open streams. Avoid upgrading during uploads. Running guests continue independently.
5. Verify the anonymous challenge and inspect /api/v1/session after login. Confirm role, writable flag and exact namespaces. Test first with disposable resources. Keep the ingress NetworkPolicy enforced.

## Activity and rollback

The application keeps the newest 500 write-route records, including console access and denied operations that reach the handler. Each records actor, route, namespace, available resource name, time, request ID and HTTP outcome. A stream appears when it closes. An accepted request can fail later in Kubernetes. Check observed state after a disconnect. Activity omits request bodies, credentials, console contents and upload bytes. Records are also emitted to process logs. A persistence failure is logged and does not undo a completed operation.

Users see their own records. Managed administrators can see all. Caller-token sessions use an opaque identifier that changes with the credential. Kubernetes sees the shared service account in managed mode. Keep independent Kubernetes audit logs where durable evidence is required.

To suspend changes, disable allowWrites and remove the namespace grants. For rollback restore the previous chart, image, service transport, authentication profile and RBAC together. Keep the history volume until its retention requirements are satisfied.
