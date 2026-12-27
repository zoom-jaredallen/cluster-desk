# Diagnose a request path

Open a Deployment and choose **Network**, then select a Service or Ingress path.
Cluster Desk reads the Ingress rules, Service ports, EndpointSlices and Pod state in
the selected namespace. It shows missing evidence separately from a failed hop.
Ready endpoints, an allocated LoadBalancer address and a configured TLS Secret
are observations. A client request confirms reachability from its own location.

Reads use the current Kubernetes identity. The diagnosis works without
cert-manager. When the Certificate API is enabled and permitted, its Ready
condition is shown as separate evidence. The NetworkPolicy summary cannot
determine the outcome of a connection for every CNI and source. Cluster Desk
does not read Secret values. Controller and provider ownership still govern
Service and Ingress repairs.

## Enable a client check

Configure `routeProbes` in the Helm values, or supply the same list as JSON
through `CLUSTERDESK_ROUTE_PROBES` for a standalone server. An empty list
disables active checks. Only local mode and scoped managed administrators can
run them. The probes add no Kubernetes permission. Allow DNS and the exact
destination in the observer's egress policy according to the deployment.
Use a read-only health path with a short response. Keep credentials out of
configuration and markers.

Choose the Service by namespace, name and live UID. Replace every example
address and identifier with the corresponding approved fixture. The following
check resolves the Service name and accepts only the pinned ClusterIP, on
its TCP Service port.

```yaml
routeProbes:
  - id: private-health
    label: Internal Service health
    location: internal
    namespace: garden
    service: fieldnotes
    serviceUID: "<service-uid>"
    url: http://fieldnotes.garden.svc.cluster.local:8080/healthz
    address: "10.96.2.34"
    marker: fieldnotes-ready
```

Use a separate `location: external` entry to check an Ingress route. Include
`ingress` and `ingressUID`, the same Service identity, the exact HTTPS host,
a path covered by its Exact or Prefix rule and the approved address. For
example, an Ingress with an exact host of `notes.example.test` must have
TLS configured for that host to offer a check of
`https://notes.example.test/healthz`. Wildcard hosts and controller-specific
path matching require separate qualification.

Both probes originate from the Cluster Desk process. Internal checks go to
the Service ClusterIP. External checks traverse the configured Ingress
address and verify the certificate using the process's normal trust store.
An external route result from an in-cluster observer does not establish
reachability from a different network. Test external DNS, load balancer
traffic and NodePort from the intended client location. The passive view
can report declared ports and address allocation for those Service types.

## Read a result

A check expires after two minutes and is bound to the actor, route and
resource versions. After edits or replacement, refresh the diagnosis before
retesting. HTTP status, DNS failure, certificate validation failure, timeout
and a missing configured marker appear as separate outcomes. A 2xx response
must contain the marker when one is configured. The server reads at most
4 KiB plus one byte for a marker check. It presents no response body or provider
error details.

Each check uses a five-second deadline and a single approved destination.
The server checks fresh DNS for an exact IP match and pins the connection,
with an optional direct ClusterIP for a Service that needs no DNS. It uses
no proxy, credentials, redirect follow or shared transport. Remove the entry
and restart Cluster Desk to revoke its approval.
