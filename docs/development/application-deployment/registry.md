# Runtime image registry profiles

Image inspection is disabled by default. Set `imageRegistrySecret` to a dedicated Secret in the Helm release namespace. For a standalone server, set `CLUSTERDESK_IMAGE_REGISTRY_DIR` to a trusted directory. Place `profiles.json` and any referenced CA or reader files in that directory. Each repository entry permits that exact name and its descendants separated by `/`. Assign each profile only to namespaces that should see those repositories.

This profile browses the public Alpine repository on Docker Hub.

```json
[
  {
    "id": "docker-hub",
    "host": "registry-1.docker.io",
    "namespaces": ["garden"],
    "repositories": ["library/alpine"],
    "authEndpoint": "https://auth.docker.io/token",
    "authService": "registry.docker.io"
  }
]
```

- For direct anonymous HTTPS requests, omit `tokenFile`, `authEndpoint` and `authService`.
- For a preissued bearer token, set `tokenFile` to the name of a mounted file containing one read-only bearer token. Omit `authEndpoint` and `authService`.
- For public registries using the Docker Registry bearer flow, configure `authEndpoint` and `authService` together. The endpoint must be a fixed HTTPS URL with no user info, query or fragment. The registry must challenge for that exact endpoint, service and `repository:<selected-repository>:pull` scope. The server requests the token anonymously and uses it only for that repository during the current inspection. [Docker Registry authentication](https://docs.docker.com/reference/api/registry/auth/)
- Use `caFile` when the registry or configured authentication endpoint requires a custom CA bundle. When configured, that bundle supplies the trusted roots for both hosts. Otherwise the server uses system roots.

Removing a profile or revoking its read access stops new successful inspections once the updated configuration or permission takes effect. Apply profile changes through the trusted mount. The registry reader makes no Kubernetes changes. Workload image pull credentials remain namespace-local and separate from registry read credentials.

## Evidence and limits

The console checks Deployment list permission with the current Kubernetes caller in the selected namespace. It reads one page of at most 100 Deployments and, where the actor has cluster-wide visibility, one page of at most 100 nodes. Each Kubernetes page has a 512 KiB cap. The consumer list shows exact digest references in Deployment templates. Cache hints come from node-reported image names. A compatible-node count reflects observed Linux OS and architecture when both the image platform evidence and node page are complete. The count does not account for scheduling constraints or prove that a node can pull the image. Restricted, unavailable and incomplete observations include warnings.

Registry metadata reads share a five-second inspection deadline and a 2 MiB per-response ceiling. Tag pages are limited to 100 entries and 512 KiB. The server verifies the scope of a provider’s next-page link and builds the next request from the last returned tag using the approved repository. Console continuation tokens are bound to the effective actor, cluster, namespace, profile, repository and page size. Registry tags can change between pages. Selecting a tag resolves it to a digest and an expected-digest mismatch requires fresh review. [OCI Distribution Specification 1.1.1](https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md#listing-tags)

The registry reader retrieves the manifest or index and, for a single manifest, its digest-verified image configuration. It rejects redirects from both registry and authentication servers. A registry that redirects its config blobs will report that single-manifest lookup as unavailable. Descriptor URLs and filesystem layers are outside the read path. An image index supplies the declared platforms for its child manifests. Native pulls and scheduling still need separate qualification. [OCI Image Index 1.1.1](https://github.com/opencontainers/image-spec/blob/v1.1.1/image-index.md)
