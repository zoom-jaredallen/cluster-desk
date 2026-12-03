# How Cluster Desk uses the KubeVirt Go client

The Go server uses [kubevirt.io/client-go v1.9.1](https://github.com/kubevirt/client-go/tree/v1.9.1) and its matching API types. The browser, external REST clients and MCP integration still use the [Cluster Desk contract](../api/README.md).

| Operation | Implementation |
| --- | --- |
| Create, start, stop, migrate and hotplug | Generated KubeVirt core v1 client |
| Native sizing profiles | Generated namespace and cluster instance type v1beta1 clients |
| Guest information | Typed VMI and guest OS subresource reads |
| Template YAML | SDK REST client with strict admission preview and revision-checked JSON Patch |
| Settings, networks and disk attachments | Read selected fields through the SDK REST client and send targeted patches through the typed VM client. This preserves unfamiliar fields on newer clusters. |
| Console identity and stopped-instance checks | Typed VM and VMI reads. Console authorization and WebSocket forwarding stay in Cluster Desk. |
| Snapshot, clone and restore to a new VM | Generated snapshot and clone v1beta1 clients with paginated lists |
| Blank disks, upload preparation, status and discard | Generated CDI DataVolume and UploadTokenRequest clients. Image bytes stream directly through the existing proxy path. |
| Inventory, diagnostics, consumer scans and watches | Field projections and streaming HTTP keep broad reads small and support optional modules. |

The [adapter](../internal/kube/sdk.go) builds each client around the caller's existing transport. Local mode uses the kubectl Unix socket. Cluster mode forwards the caller's identity. No extra service account permissions are needed. JSON responses are bounded to 16 MiB, error bodies to 64 KiB. Power actions accept an empty response. A missing DataVolume UID fails creation reporting so the caller can check inventory before retrying.

## Upgrading

Pin the SDK and the KubeVirt API revision together. This version uses CDI API types v1.64.0 and Kubernetes client-go v0.34.3. Keep the kube-openapi replacement aligned in the root and MCP modules because Go ignores replacements in dependencies. Run both modules' tests and repeat the [mixed architecture checks](validation.md) when changing versions. Availability still depends on installed CRDs, controllers, storage and caller permissions.

## Release footprint

Measured from the stripped Linux executables inside both sets of offline images.

| Architecture | rc.2 | rc.3 with generated clients |
| --- | ---: | ---: |
| ARM64 | 9.06 MiB | 26.25 MiB |
| AMD64 | 9.68 MiB | 27.95 MiB |

Executable size measures disk space. See the [qualification record](validation.md) for memory observations during real requests.

## Client choices

| Choice | What it supplies | What stays in the application |
| --- | --- | --- |
| Direct HTTP | Precise control over fields decoded and dependencies | URL construction, upstream types, serialization and response handling |
| [KubeVirt API types](https://github.com/kubevirt/api) | Upstream field names, JSON tags, enums and compiler checks | Transport, paths, watches and response handling |
| [Generated core client](https://github.com/kubevirt/client-go/tree/v1.9.1/kubevirt/typed/core/v1) | Resource methods, options, list/watch calls and typed results | Mapping to UI models, permission handling and operation sequencing |
| [Aggregate kubecli client](https://github.com/kubevirt/client-go/tree/v1.9.1/kubecli) | Broader clients and helpers across KubeVirt and related projects | Application policy, guest workflows, streaming UX and integration tests |

The [typed client constructor](https://github.com/kubevirt/client-go/blob/v1.9.1/kubevirt/typed/core/v1/core_client.go) accepts an existing HTTP client. This allows the application to keep its caller-specific transport. Keep clients scoped to the correct identity. Test cancellation, permission changes, local proxy behavior and partial access when moving an endpoint.

Typed models help catch mistakes against a pinned version. A cluster may serve a different version or have a feature disabled. Continue to discover optional APIs and handle denied operations. Keep narrow projections for large inventories. For edits, preserve unknown fields with targeted patches and UID and resource-version checks. Re-encoding an entire VM through an older model can drop fields.

## Historical size experiment before migration

These are additive build experiments on Cluster Desk commit `8871c5b`, on Linux AMD64 with Go 1.26.11. The SDK version was [v1.9.1](https://github.com/kubevirt/client-go/blob/v1.9.1/go.mod), matching the lab KubeVirt version. These numbers describe the experiment before adoption.

| Build | Stripped binary | Gzip binary | Median idle RSS | Linked dependency modules |
| --- | ---: | ---: | ---: | ---: |
| Existing app | 9.7 MiB | 4.0 MiB | 16.5 MiB | 5 |
| Add official VM type | 13.9 MiB | 5.3 MiB | 21.4 MiB | 29 |
| Add generated core VM client | 27.6 MiB | 9.5 MiB | 23.7 MiB | 51 |
| Add aggregate kubecli client | 54.0 MiB | 15.2 MiB | 38.1 MiB | 59 |

Each variant kept the web assets and existing application code. The types probe decoded a `VirtualMachine` from JSON. Each client probe constructed its client and linked a VM list operation. The Go linker retained reachable code. The downloaded SDK archive size does not account for transitive dependencies or linker elimination. A full migration could remove existing code and add other methods, changing these numbers.

All binaries used `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`. The experiment used the upstream module's replacements for kube-openapi and the OpenShift API in a disposable build directory. The module count comes from the dependency entries in `go version -m`. Gzip figures cover the executable alone.

Each build started three times in the same isolated AMD64 pod. The probe read Linux `VmRSS` after one successful health check, about two seconds after startup. The SDK paths were linked but idle. These figures do not predict peak memory, ARM64 consumption, active watch costs or request latency. No development-time percentage was measured.

## Where time savings end

A typed call can create a snapshot or clone. The application still needs to decide when the snapshot is usable, whether disks were excluded, when it is safe to remove the source and how to tell the operator that storage recovery failed. The lab observed a successful clone status with a destination disk that could not mount. Keep the [disk-content test](../scripts/e2e/recovery.py) regardless of client choice.
