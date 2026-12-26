# Cluster Desk engineering review after RC88

24 December 2026 · Source `d57af82` · Baseline `0f73211` (RC85)

**Fix restore verification and storage decisions first.** The largest measured performance problem occurs when a large installation journal crosses an index threshold. For a small lab, eliminating redundant polling and protecting inventory from a hung metrics provider should pay off sooner.

Five reviewers working in parallel covered KubeVirt and CDI, Longhorn and persistence, core inventory, the web console, and optional integrations. The review included the release diff, source call paths, journal measurements and isolated failure fixtures. The scope is Cluster Desk's own integration code. Upstream controller internals and third-party chart code were outside this review.

This historical review describes RC88. For the work that followed, see [RC89–90](rc89-90.md), the [RC92 review](rc92-post-release-review.md) and the [RC98 priorities](rc98-post-release-review.md). Source links below point to the reviewed revision.

## How to read the ranking

Risk of data loss, incorrect recovery or an unintended write comes first. Remaining items balance frequency, resource cost, scope and delivery effort. Each estimate includes focused tests for one engineer familiar with the project. The efforts overlap. Request reductions apply only to the scenario specified and cannot be summed into a host-wide RAM or CPU percentage.

- **Reproduced** means a focused offline fixture exposed the current behaviour. A proposed fix still needs verification.
- **Measured** means a benchmark of the current implementation. A target is an acceptance criterion for future work.
- **Model** means a call count or bound derived from code with explicit workload assumptions. **Inspection** means the risk was traced through code without exercising a live mutation.

Keep the existing Marketplace Discover layout and signed catalog, preserve actor and namespace boundaries, and keep application upgrades opt-in. Never reuse cached display data to authorize a write. The source anchors below refer to the reviewed revision.

## Decision table

| Rank | Change | Days | Expected improvement in the case reviewed |
|---:|---|---:|---|
| 1 | Backup verification with built-in accounts | 1–2 | Valid restore verifies on first attempt, allowing retention to resume |
| 2 | Account-aware restore revisions | 1–2 | Cover four additional buckets when restoring accounts |
| 3 | VM clone-source checks | 1–2 | Block deletion during dependent copies with no extra LISTs |
| 4 | Kubernetes error classification | 1–2 | Correct four missing-resource decisions across storage and PKI |
| 5 | Shared bounded pagination | 3–5 | Stop a three-response cursor loop and reject incomplete write evidence |
| 6 | VM and disk ownership rules | 3–5 | Reject prohibited persistent writes consistently across editors |
| 7 | VM action outcomes | 2–4 | No automatic replay or false completion on ambiguous results |
| 8 | Isolate missing telemetry | 1–2 | Usable inventory in ~2 s under a metrics stall, down from a 20 s failure |
| 9 | Limit inventory concurrency | 2–3 | Bound 240 simultaneous first-page requests to 24 in a burst |
| 10 | Persistent operation index | 4–7 | Target under 5 ms and 1 MiB allocated versus 296 ms and 50 MiB beyond the cap |
| 11 | Longhorn task subscription and index | 3–5 | Halve overlapping poll requests and skip settled tasks |
| 12 | Separate certificate status from consumer inventory | 3–5 | Avoid 56 repeat LISTs in a minute of pending issuance |
| 13 | ExternalDNS snapshot reuse | 4–6 | 25 → 5 source LISTs for 500 records |
| 14 | Server-side Activity filters | 3–5 | At most 10 rows returned for DNS history, down from 10,000 |
| 15 | Flux kind filter | 2–4 | 60 → 10 LISTs across ten namespaces |
| 16 | One mixed load balancer target scan | 2–3 | 20 → 15 LISTs for 500 Pods and ten other kinds |
| 17 | Workload refresh at exactly 500 rows | 1–2 | 10 → 1 LIST for a Job-only change |
| 18 | Query-aware search | 2–3 | 5 → 0 resource GETs on page-only searches |
| 19 | MCP named lookup | 2–4 | 5 → 1 LIST and address certificates beyond row 500 |
| 20 | First-party workspace imports | 3–5 | Up to 16.3 KiB less compressed JavaScript on a cold Certificates visit |

## Ranked improvements

### 1. Restore built-in roles correctly during backup verification

**1–2 engineer-days · Reproduced · Recovery and storage**

[Scratch verification](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/desk_verify.go#L28) creates an empty database, merges a snapshot and compares every bucket. [Account restore](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/accounts/accounts.go#L553) replaces account data but intentionally leaves role definitions to initialization. The scratch database never runs that initialization. A valid two-account backup carried three roles and the scratch copy had zero. Verification failed twice after one successful upload, pausing remote retention. The no-account control passed. Both RC85 and RC88 reproduced this.

Initialize the scratch database using the same trusted built-in definitions as [account startup](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/accounts/accounts.go#L155). Validate supported legacy archives explicitly. Do not accept arbitrary role definitions from an archive or simply skip comparison. Require one successful verification, no repeated download on the next unchanged cycle and retention only after verification. A corrupt archive must still block pruning.

### 2. Bind restore confirmation to all account data it can replace

**1–2 days · Inspection · Recovery and access**

[configDigest](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/desk_backups.go#L246) includes settings and profiles. A reviewed archive with accounts can also replace four buckets including identities and bindings. A password or binding change between review and confirmation can be lost. Extend the existing revision check to exactly the buckets that the selected archive replaces. Recheck inside the write transaction. Exclude transient sessions, which restore revokes separately.

Target stale confirmation rejection with HTTP 409 and zero overwritten changes for each affected bucket. Keep the five-minute ticket, actor binding, safety backup and legacy archives without accounts.

### 3. Protect VM disks while another volume is being cloned

**1–2 days · Inspection · KubeVirt and CDI**

[VM cascade review](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/administration_delete.go#L69) inspects ownership and attached consumers. A copy can reference a source without an owner reference or running Pod. [Standalone disk deletion](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/disk_management.go#L315) already checks pending CDI and native PVC clone sources. Extract that logic and project the references from the existing two inventories.

Target zero additional LISTs and zero destructive requests when a pending copy is present in the reviewed scope. Test a clone that appears between review and confirmation, completed copies, omitted namespace, explicit namespace, and the option to keep disks. Avoid claiming coverage for cross-namespace dependencies a caller cannot inspect.

### 4. Distinguish missing Kubernetes resources from unreadable ones

**1–2 days · Reproduced · Storage and cert-manager**

[SDK transport](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/kube/sdk.go#L59) wraps non-success responses in the console's error type. [Boot placement](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/storage/boot_placement.go#L44) checks only native Kubernetes errors. In a local HTTP fixture, 403, 404 and 503 all produced unknown placement, which [the compatibility check](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/storage/boot_placement.go#L103) allowed. This demonstrated the guard result only. No VM was created.

Centralize classification of wrapped HTTP and native API statuses. Use it for both claim and volume lookup, [firmware storage](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/storage/firmware_storage.go#L64) and [certificate retirement](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/pki_changes.go#L341). Target confirmed 404 → changed placement and blocked creation. Keep denied and transient results distinct from absence. Exercise both error representations, timeouts and no mutation replay.

### 5. Reject incomplete lists before approving storage or network changes

**3–5 days for the first wave · Model · Shared Kubernetes reads**

[Runtime paging](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/runtime_pages.go#L14) detects only consecutive repeated tokens. Several storage loops implement their own limits. [Longhorn's unused-handle check](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/longhorn_validation.go#L162) needs to distinguish absent items from a verified empty PV list. Move the [bounded page walker](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/network_pages.go#L20) below the app layer. Keep per-feature limits and typed raw-list checks before projection. An empty projected slice can be legitimate.

Start with the 18 runtime/core call sites and storage write guards. A cursor cycle A → B → A should stop on response three instead of running to a timeout or page cap. Test omitted, null and empty arrays, over-limit rows, expired tokens, cancellation and partial RBAC. Require zero approvals on incomplete required evidence.

### 6. Make persistent edits respect the same ownership rules

**3–5 days · Inspection · KubeVirt and storage**

Compare [network edits](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/networks.go#L240), [VM settings](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/vm_settings.go#L112), [template YAML](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/template_yaml.go#L188) and [disk changes](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/storage/disks.go#L107). Management checks differ. Centralize the evidence for controller ownership, Helm, Flux and pool membership, then apply explicit action-specific rules. Preserve permitted runtime actions.

Target zero direct persistent writes in prohibited combinations. Exercise four ownership classes across settings, YAML, network and disk edits, including ownership changing after review. Preserve UID, resource-version and namespace checks.

### 7. Report ambiguous VM power outcomes accurately

**2–4 days · Inspection · KubeVirt and browser**

[Direct requests](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/vm-operations.ts#L61) lose status information and the [task handler](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/vm-tasks.tsx#L258) matches text. A 504 with “timed out” can miss “timeout”. Separately, [stop observation](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/vm-task-state.ts#L32) can mistake a missing instance UID for confirmed absence during incomplete inventory. Match [server task semantics](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/desk_tasks.go#L379) with a typed result and confirmed instance evidence.

Require one submission, no blind retries and no false rejection on 408, 502, 504 or connection loss. Test a true 409, denied VMI lookup, terminating and replaced instances. Only report a successful stop when the intended VM and absence of its running instance are verified.

### 8. Isolate optional telemetry from critical inventory

**1–2 days · Model · Dashboard availability**

[readSnapshot](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/inventory/inventory.go#L134) waits for all readers under a shared 20-second timeout. Existing optional 404/503 handling does not protect against a stalled metrics service. Give metrics a shorter child deadline, return unknown values with a scoped warning on telemetry failure, prioritize authentication errors and cancel sibling work on fatal failures.

With five healthy reads completing within two seconds and one stalled metrics endpoint, target a usable dashboard in roughly two seconds instead of a failed response after 20 seconds. Test malformed responses, parent cancellation, 401 plus stall and recovery on the next refresh.

### 9. Bound concurrent inventory work across sessions

**2–3 days · Model · CPU, memory and API pressure**

[Inventory sharing](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/inventory_reads.go#L42) tracks up to 32 distinct keys. Overflow executes a separate read, so this is not a concurrency bound. Add a fair limit on active leaders, including overflow. Allow identical authorized callers to join existing work. Bound waiting time and return retry guidance on saturation.

Forty distinct concurrent full snapshots with six enabled reads each could initiate 240 first-page calls. Four active leaders would bound that component to 24, a 90% cut in peak fan-out under that workload. Tune on Pi5 and measure p95 latency, cancellations and peak working set. No scope sharing, starvation or abandoned requests.

### 10. Keep journal lookups bounded beyond 16,384 records

**4–7 days · Measured · Installation history**

[The application index](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/application_history.go#L45) stops retaining keys beyond its cap. The fallback scans and [validates matching records](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/application_history.go#L151) on each lookup. A relevant write also [invalidates the generation](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/state/index.go#L68). Use transactional secondary keys for operation ID, scoped release and current membership. Provide a versioned rebuild and corruption checks. Keep history and ambiguity detection intact.

With ten active operations and 16,385 total records, a warm current-list read cost **296 ms and 50.0 MiB allocated per operation**. Target under 5 ms and under 1 MiB at that size on the same fixture, over 98% less allocation. Verify warm and post-write reads, concurrent writers, upgrade, backup and rollback. Do not just raise the in-memory cap.

### 11. Give Longhorn tasks one poller and a pending-only index

**3–5 days · Model · CPU and database reads**

[The task tray](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/vm-tasks.tsx#L93) and [action dialog](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/longhorn-actions.tsx#L719) can independently poll the same URL every five seconds. [Task observation](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/longhorn_tasks.go#L204) can check up to eight tasks per request. Share a scope-bound subscription and preserve the independent server worker. Adapt the [VM pending index](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/desk_tasks.go#L54) so that worker avoids decoding settled tasks.

With a pending dialog and tray open, prompt responses and a full minute, target 24 → 12 periodic GETs and at most 192 → 96 task checks. With 100 settled and one pending task, four worker ticks would decode 4 rows instead of 404 after index warmup. Test dialog closure, hidden tabs, lost connectivity, actor switch, task eviction and restart recovery.

### 12. Keep certificate issuance live without rescanning every consumer

**3–5 days · Model · cert-manager**

[A pending certificate](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/certificates.tsx#L1061) refreshes status and trace on an eight-second interval. [Consumer discovery](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/pki_consumers.go#L32) enumerates multiple workload types and routing resources. Poll only issuance progress. Load consumers on demand, expose observation time and invalidate the view on identity change.

With one page per kind and no Gateway API, seven subsequent polls cost 56 consumer LISTs per visible minute. Target zero repeat consumer scans until requested. Initial trace and issuance reads remain. Test partial permissions, changed UIDs, explicit refresh and hidden tabs. [Retirement](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/pki_changes.go#L323) must independently recheck current consumers.

### 13. Stop rebuilding all ExternalDNS records on each page

**4–6 days · Model · DNS and API traffic**

[The browser](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/dns-api.ts#L59) drains all cursors. [The server](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/dns.go#L234) reconstructs and hashes the inventory for each slice. Provide an opt-in, byte-bounded complete projection or a short-lived, scope-bound snapshot cursor. Preserve peer and ownership conflict detection, explicit overflow and the current paged contract.

One controller with 500 DNSEndpoints mapping to 500 displayed records at 100 per page costs 25 source LISTs. One pass costs 5, an 80% reduction for records alone. Destination discovery is additional. Test 100/101/500, hidden TXT conflicts, peer collisions, changed permissions and fresh review and apply reads.

### 14. Serve scoped Activity history without blocking writers

**3–5 days · Model · Storage, memory and error handling**

[Activity reads](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/activity.go#L117) hold the recording mutex, decode the whole durable log, reverse it and return an empty list on read failure. [DNS history](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/dns.tsx#L123) displays only ten matches. Add optional resource, namespace and cursor filters, enforce actor scope first and use a bounded newest-first read transaction. Add a transactional resource index only if sparse queries warrant it. Make read failures explicit.

For an administrator with 10,000 visible entries, the DNS request can return at most 10 rows instead of 10,000. Without an index it could still inspect all 10,000. Measure decoded rows, response bytes and write wait time separately. Test retention, concurrent writes, corrupt records, stable page boundaries and cross-actor isolation.

### 15. Request just the selected Flux kind

**2–4 days · Model · GitOps**

[Delivery](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/delivery.tsx#L89) sends namespace and filters kind locally. [The backend](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/delivery.go#L31) starts six readers. Use an allowlisted kind on a direct link or refresh. Keep instant filtering when a complete result already exists. Share the same kind definitions with request validation and partial-coverage warnings.

For one kind across ten managed namespaces with one page per kind, target 60 → 10 LISTs, about 83% fewer. No gain is assumed for All kinds. Check absent CRDs, denied scopes, clearing the filter, stale requests and partial pages.

### 16. Share Pod evidence when publishing a load balancer

**2–3 days · Model · KubeVirt and workload networking**

[Mixed targets](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/pool_services.go#L275) independently enumerate Pods for [workloads](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/load_balancer_workloads.go#L167) and [VM pools](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/pool_services.go#L102). Use one request-local, lazy projection of identity, phase, labels, deletion and owner references. Avoid retaining full metadata when unnecessary. Keep fresh write-time checks.

For 500 Pods at 100 per page, target 10 → 5 Pod LISTs. With ten other single-page types this means 20 → 15 total, a 25% reduction. Verify workload-only and VM-only request counts, denied optional APIs, terminal Pods, later-page errors and conflicting selectors.

### 17. Keep workload refresh incremental at the exact result limit

**1–2 days · Model · Kubernetes workloads**

[The module reader](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/modules/reader.go#L96) warns at exactly 500 rows even on the final row of a terminal page. [The console](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/use-console-inventory.ts#L118) then disables scoped refresh. Distinguish real overflow from a complete terminal page. Preserve the full fallback for denied, ambiguous and partial data.

With five Pod pages, five other single-page kinds and no other warnings, a Job-only invalidation can fall from 10 LISTs to 1. A Pod-only change would cost 5 instead of 10. Test 499, 500, 501, unprocessed rows, continuation at the cap and failed subsequent pages.

### 18. Load global search sources only when the query needs them

**2–3 days · Model · Browser and API traffic**

[Navigation](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/desk-navigation.tsx#L141) starts reads before [the palette](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/desk-navigation.tsx#L451) resolves the query and section. Pass intent to source selection. Keep local navigation instant, debounce remote search, abort superseded reads and verify saved resource identities separately.

On fully enabled Apps with no saved links or reusable inventory, target 5 → 0 resource GETs for opening and closing or page-only search, and 5 → 1 for a single resource section. Exclude session and authorization requests. Test rapid typing, namespace changes, stale responses and unrelated session refreshes.

### 19. Resolve named certificates without a 500-row scan in MCP

**2–4 days · Model · Automation and cert-manager**

[Tool and URI reads](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/integrations/mcp/main.go#L219) look for a named item in a capped [module inventory](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/modules/reader.go#L87). Add a validated, namespaced exact-name selector to the certificate projection. Use the existing list permission and field allowlist. Do not fetch Secret contents.

For a 500-item namespace, target 5 → 1 LIST and at most one projected row. A valid item beyond the first 500 must be addressable. Check missing versus denied, wrong names or namespaces in returned data, and parity for local tools, remote tools and resource URIs.

### 20. Split optional workspace dependencies and generate binding declarations

**3–5 days · Static bundle inspection · Browser footprint and maintainability**

[Workspace bindings](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/workspace-bindings.ts#L6) include catalog and VM code even for a cold Certificates view. Generate the dependency declaration from [the workspace builder](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/scripts/workspaces.mjs#L7). Load a narrow built-in binding set while retaining the complete compatible host for installed packages. Avoid another parallel hand-maintained list.

The local static bundle graph attributes 13 chunks and up to 16,671 compressed bytes to the catalog path. Actual transfer savings may be smaller due to cache and shared imports. Target zero catalog or Git VM requests on cold Certificates where unused. Verify cold and warm navigation in both activation orders, disabled packages, integrity failures and third-party compatibility.

## Where duplication matters

A local scan compared 12-line windows after trimming indentation and excluding blank lines, full-line comments, Go tests and generated directories. Across 284 Go files under `internal` and 214 TypeScript files under `web/src`, it found two Go and five web matching runs of at least 12 lines. This narrow test misses equivalent algorithms written with different names or types. For example, [claims](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/storage.tsx#L194) and [volumes](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/web/src/storage.tsx#L269) share 20 lines of table configuration. Extract a typed status and class facet when those tables next change. A wholesale table rewrite would be difficult to justify from these counts.

The more consequential duplication is behavioural. Items 3–7 share checks across independently implemented paths. In particular, [storage inventory](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/storage_core.go#L105), [recovery](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/storage_recovery.go#L93), [Longhorn](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/storage_provider.go#L130) and runtime enumeration each maintain pagination logic. Aim for one tested cursor and budget implementation, with explicit adapters for resource identity, optional CRDs and completeness. Keep permission checks and mutation policy visible in each feature. Items 11 and 16 instead remove duplicated work during a single user action.

## Evidence and delivery sequence

[Pi5 qualification](../candidate-qualification.md#15-rc88-performance-and-reliability) establishes a small-lab baseline of 1.491 millicores on average, 21.039 MiB peak sampled working set and no positive median memory growth over two hours. That leaves little evidence for cutting a fixed fraction of idle process memory. Prioritize correctness, fewer requests per interaction, database growth and peak allocation under load.

The local journal experiment extended [BenchmarkApplicationJournal](https://github.com/zoom-jaredallen/cluster-desk/blob/d57af82abe1c8d39fa756a55997fc06ae8b89791/internal/app/application_journal_bench_test.go#L13) with a temporary Go overlay. It retained ten active records, varied superseded history, warmed the index, then measured a current lookup and a separate same-key rewrite followed by that lookup. Go 1.26.4 on macOS ARM64, two logical processors, three runs of three iterations per case. Values are medians. Allocated bytes count temporary allocation traffic, not retained memory.

| Total records | Warm lookup | Warm bytes/op | Rewrite + lookup | Rewrite + lookup bytes/op |
|---:|---:|---:|---:|---:|
| 1,000 | 0.104 ms | 25,192 | 18.0 ms | 1,847,645 |
| 16,384 | 0.099 ms | 26,120 | 157.2 ms | 28,978,760 |
| 16,385 | 296.4 ms | 52,459,512 | 455.0 ms | 81,412,072 |

The discontinuity is specific to long histories. At 1,000 records the warm path is already inexpensive. Check actual journal cardinality before prioritizing a migration over the cheaper polling changes. The backup and PVC error fixtures used private, temporary Go overlays against both RC85 and RC88. Neither required live-object mutations. The other observations are code and artifact reviews.

1. **Protect recovery and writes.** Start with items 1–4. Add failing regression tests before changing the shared contracts in 5–7. Exercise restore only with a temporary volume and disposable accounts.
2. **Control work on small hosts.** Prioritize 8, 11, 12 and 18 on a single Pi. Add 9 when multiple sessions compete. Collect Kubernetes requests by kind, browser p95, allocated bytes/op, process working set and idle writes. Test each change against the same data and hardware.
3. **Address scale and maintenance.** Use the stress cases in 10 and 13–20. Update OpenAPI and generated clients for new request options. Measure with and without optional APIs and with restricted namespace grants. Retain backward compatibility on unfiltered requests.
4. **Check regressions.** Run Go tests including the race detector, browser fixtures for failure paths, and a two-hour ARM64 soak. Compare signed and fallback Discover at 390, 1440 and 2880 CSS pixels in both themes. For storage, cache or background-worker changes, follow with an extended observation before claiming long-term stability.
