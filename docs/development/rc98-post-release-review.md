# Cluster Desk after RC98

26 December 2026 · [Reviewed source](https://github.com/zoom-jaredallen/cluster-desk/tree/a009d18985338c5775c68751a1f10f2f39fc7214) · [Qualification](../candidate-qualification.md#15-rc98-mixed-architecture-qualification) · [Release and recovery](../validation.md#15-rc98-mixed-architecture-qualification)

**Keep RC98 in the labs. Prioritise data protection before wider deployment.** Five new tests reproduced gaps on the tagged source. None required a live write. Avoid deleting a disk that could supply a future workload clone, reusing a Service name when route evidence is incomplete or relying on S3 retention after a local cert-manager installation until the corresponding checks pass. S3 was disabled on both labs. These findings do not establish data loss or a failure of the running lab consoles.

## Ranked implementation scope

Priority reflects the consequence of a wrong decision first, then frequency and measured resource cost. Effort is engineering days for one contributor including focused tests, excluding soak time. Targets are proposed acceptance criteria. Only the baseline values below have been measured.

| Rank | Improvement | Effort | Expected effect |
|---:|---|---:|---|
| 1 | Protect future PVC clones during CDI disk deletion | 1–2 d | Detect both currently missed template references before deletion, even with zero running pods |
| 2 | Verify restored installer history correctly | 1–2 d | Both valid archives pass a scratch restore and altered provenance or content still fails |
| 3 | Block release reuse on incomplete Ingress evidence | 1–2 d | Zero writes for malformed or incomplete route lists |
| 4 | Keep pending VM operations visible | 1–2 d | All authorised pending tasks remain observable with a fixed 100-row recent response |
| 5 | Distinguish missing Longhorn evidence from zero capacity | 2–3 d | No false complete total or positive scheduling verdict from malformed evidence |
| 6 | Promote chart and image together through Flux | 2–4 d | Two Helm revisions per promotion fall to one, with no intermediate mixed pair |
| 7 | Validate extension list identity and simplify paging | 2–3 d | Both decoding paths reject conflicting resource identities and share one options contract |
| 8 | Separate S3 status reads from archive ownership | 3–5 d | At least 95% less allocation per large status read and no full ownership rewrite on unchanged sync |
| 9 | Reduce storage capacity allocation churn | 2–4 d | At least 30% lower allocation for the 4,000-object request while retaining 40 LIST calls or fewer |
| 10 | Make endurance testing repeatable on mixed hardware | 2–3 d | Catch unsupported metric formats before the window and preserve valid raw readings for diagnosis |

### First pass — prevent irreversible mistakes

**1. Check source claims as well as generated names.** [Consumer matching](../../internal/app/storage_core_trace.go#L65) recognises direct mounts and generated claims. [Deletion review](../../internal/app/disk_management.go#L355) also checks existing claims. A scaled-to-zero StatefulSet can refer to a source PVC before any destination claim exists. The fixture missed both a StatefulSet template using `dataSource` and an ephemeral volume template using `dataSourceRef`.

Extract a typed source matcher shared by the two templates and pending claims. Respect kind, API group, effective namespace and the existing bound-claim rule. Treat ambiguous evidence as incomplete. Apply the check at review and again immediately before a write. Cover both source fields, a non-PVC source, same-name unrelated claims, a late template change and an unavailable dependency page. Assert zero delete requests when blocked. The reproduction exercises the matcher, without deleting a disk.

**2. Verify the intended restored representation.** [Restoration](../../internal/app/installation_recovery.go#L83) sets a private `importedInstaller` flag to prevent imported events from driving local recovery. [Verification](../../internal/app/desk_verify.go#L65) compares Activity bytes literally. The control archive passed. Adding a local installer start produced `restored record mismatch`. [Remote sync](../../internal/app/desk_remote.go#L452) pauses retention on that error.

Use an explicit Activity verification rule. Require the expected flag on imported transitions, preserve all other fields including unknown fields and compare ordinary rows exactly. Keep the verifier independent enough to catch a broken merge. Test start, terminal, already imported, ordinary and tampered events with a real seal, scratch merge, close and reopen. Prove successful retention on a disposable bucket, failed verification preventing deletion, and zero resumed operations from imported history.

**3. Require trustworthy Ingress evidence before a Service name is reused.** [The shared pager](../../internal/app/network_pages.go#L74) checks namespace. [The route guard](../../internal/app/market_publish.go#L101) inspects summary rules. The synthetic API returned an Ingress with only the namespace and the guard accepted it. The test demonstrates the missing check. It makes no claim about how often a real API returns such a row.

Validate identity and supported backend shapes on the write path before extracting references. Inspect the default backend and every HTTP path. Keep valid resource backends distinct from malformed Service references. Cover a malformed second page, missing name, missing backend, mismatched scope, repeated cursor and valid unrelated Ingress. Repeat at confirmation and verify the release is untouched on refusal.

### Second pass — trustworthy status and predictable deployment

**4. Reserve room for outstanding VM tasks.** [The server](../../internal/app/desk_tasks.go#L98) takes the newest 100 visible rows. [The browser](../../web/src/vm-tasks.tsx#L154) treats a successful result as authoritative. One Requested task disappeared behind 100 newer terminal records in the fixture.

Read the existing pending index and recent history in one transaction. Apply the same owner and namespace rules to both, deduplicate, reserve space for up to the 50-task queue limit and fill the balance with newest terminal rows. Preserve ordering. Ensure the final observation for a long-running task can be fetched by ID when it ages out. Check denied access, two owners, 5,000 retained tasks and a browser reconnect. Polling must stop on a confirmed terminal state or loss of access.

**5. Pass complete Longhorn evidence to the browser.** [The Go adapter](../../internal/app/longhorn_workspace.go#L78) converted a string-valued disk map to `{}` without an incomplete flag. [The UI](../../web/src/longhorn-disks.ts#L88) can count it as a legitimate zero-disk node. Preserve absent, malformed, truncated and explicitly empty states. Unify handling of contradictory Ready and Schedulable conditions across node and disk projections. Verify the wire response and UI together on one valid node plus one malformed node, legitimate diskless nodes and an over-provisioned disk. Show known per-node data but withhold incomplete cluster totals. Keep button eligibility consistent with the evidence.

**6. Eliminate the intermediate Flux revision.** The [Kubelab promotion](https://github.com/zoom-jaredallen/kubelab/commit/dbea8efdf8fff10fcc48eb02a7764d1b4f4a3da0) changed both pins in one commit. Helm revision 192 still paired the RC92 chart with the RC98 image for about 19 seconds before revision 193 converged. This was compatible because both renders were equivalent apart from version and image. A future chart may need new settings or permissions.

Start in Kubelab's deployment repository. Stage an immutable release-specific chart source, wait for the exact artifact and switch the HelmRelease source reference and image digest in one spec change. Retain the prior source through verification. Exercise delayed fetch, failed verification, interrupted reconciliation and rollback in a disposable Flux namespace. Require one successful Helm revision, no mixed pair anywhere in history and the old pair still serving on a failed fetch. Verify rollback against the last known good chart and image pair. No production Flux change is part of this scope.

**7. Enforce one resource page contract.** [The Kubernetes client](../../internal/kube/clients.go#L124) accepts a non-empty extension list kind. [The viewer fallback](../../internal/modules/custom_page.go#L49) can drop the type metadata. Validate reported group, version and list kind against the discovered contract before projecting either form. Account for supported list-kind overrides. Reject conflicting item types. Preserve exact-case handling and scope filters. Replace the broad list-options input to `pageBytes` with only the supported fields or explicitly reject unsupported options. Test typed and fallback paths, malformed cursors and valid nonstandard CRD list kinds with no extra LIST calls.

### Third pass — make large clusters affordable

**8. Stop decoding the ownership ledger to read status.** [Remote status](../../internal/app/desk_remote.go#L132) calls `journal()`, reading every ownership entry and receipt. Store a small, revisioned status summary separately. Keep receipts durable per upload, update ownership incrementally and checkpoint in bounded batches. Make migration restartable and support rollback before retiring the old representation. Use one retention eligibility predicate for verification and deletion. Preserve destination isolation and conditional deletion. A partial inventory must never authorise pruning.

For the 87,600-key fixture aim for less than 1 MB allocated per status call, no ownership writes on a no-change pass and bounded receipt recovery after interruption. Compare the same SDK benchmark separately. Much of that work comes from XML and network processing. Test 100 missing uploads, repeated conflicts, overflow, restart between receipt and commit, and the Pi5 peak working set before making any host memory claim.

**9. Reduce temporary allocations while calculating storage capacity.** The [capacity handler](../../internal/app/storage_core.go#L467) already projects claims and volumes per page. Profile the SDK decode, transport buffers and test server separately before changing any types. Try a narrow, read-only projection that discards bulky annotation data early. Preserve UID-based binding, exact quantities, partial failures, scope, page limits and cancellation. Keep the complete object path for changes.

Compare 2,000 PVCs and 2,000 PVs with 4 KiB annotations. Target at most 47.7 MB allocated per request, at most 1 MiB retained by the existing projection benchmark, no additional LISTs and no p95 latency regression on Pi5. Discard the alternative if the saving comes only from modifying the fixture.

**10. Bring the mixed-architecture qualification checks into [performance tooling](../../scripts/performance).** A private observer stopped after 19 successful browser cycles when it required CPU in nanocores and memory in KiB. The exact failing quantity was not retained. Accept valid Kubernetes quantities, retain raw and converted values, reject missing, stale or invalid observations, and run parser fixtures and a short authenticated probe first. Bind every sample to the expected host, pod, container and image. Separate application failures, host throttle events and observer errors.

Replay the 241-sample window, test a mid-run format change, loss of SSH, browser exit and a new throttle event. Confirm an interrupted window never passes. Verify restoration after a failed test and keep host policy changes explicitly opt-in. Split warm and cold Discover timings from other browser steps, compare at least 100 visits with the same catalog and require identical Marketplace captures in both themes. The AMD64 pass under `balance_power` does not establish a cooling fix.

## Measurement notes

Local Go benchmarks ran on Darwin ARM64 at `GOMAXPROCS=4`. The table gives medians of three runs. Status used three iterations per run, the others one. MB is decimal cumulative allocation, including fixture work. It does not measure process resident memory.

| Local benchmark | Median time | Bytes allocated per operation |
|---|---:|---:|
| Remote status, 100 owned keys | 0.204 ms | 22,354 |
| Remote status, 10,000 owned keys | 9.88 ms | 2,430,114 |
| Remote status, 87,600 owned keys | 55.76 ms | 20,305,442 |
| Full SDK sync, 87,600 keys and one replacement | 703 ms | 325,844,832 |
| Storage capacity HTTP, 4,000 objects | 55.0 ms | 68,181,920 |
| Network inventory, 500 pods | 27.1 ms | 9,494,968 |

The storage projection retained a median 0.7604 MiB after GC in its separate retention benchmark. Profile allocation churn first. For acceptance use repeated runs on identical hardware and fixture sizes, then compare peak memory, CPU and browser p95 in the labs. Keep Marketplace Discover unchanged, Plex pending and automatic app upgrades disabled.

### Reproduce the five observations

Use a clean checkout of the reviewed code with the built web assets. The [standalone Go fixture](rc98/review_test.go.txt) is loaded with a temporary Go overlay so the intentionally failing cases stay outside the normal suite. Run from the repository root. The first test command is expected to fail in all five cases on RC98. No cluster credentials are needed. Convert each case into a permanent regression test when implementing the corresponding fix.

```sh
work=$(mktemp -d)
python3 - "$work/overlay.json" <<'PY'
import json, pathlib, sys
root = pathlib.Path.cwd()
target = root / "internal/app/rc98_review_test.go"
fixture = root / "docs/development/rc98/review_test.go.txt"
assert not target.exists() and fixture.exists()
pathlib.Path(sys.argv[1]).write_text(json.dumps({"Replace": {str(target): str(fixture)}}))
PY
export GOMAXPROCS=4
go test -overlay "$work/overlay.json" ./internal/app -run '^TestRC98' -count=1 -v
go test -overlay "$work/overlay.json" ./internal/app -run '^$' -bench '^BenchmarkRC98RemoteStatus$' -benchmem -benchtime=3x -count=3
go test ./internal/app -run '^$' -bench '^Benchmark(RemoteS3Sync|StorageCapacityHTTP|StorageCapacityRetention|NetworkInventory)$' -benchmem -benchtime=1x -count=3
```

## Independent review of RC92 through RC98

The two read-only reviews used the diff spanning 50 commits and 117 changed files. Their findings below are separate from the priority decisions above. Independent integration testing reproduced the first five items in the ranked list. No destructive or live fault tests were run.

## Standards

[Testing and recovery](testing.md) require archive integrity checks. The Activity comparison in `restoredRecord` conflicts with the imported marker written by `restoreActivity`. [Architecture](architecture.md) calls for complete evidence before writes and correct resource identity. The Ingress visitor permits missing identity and the extension list fallback loses type information.

Three maintainability observations merit follow-up. The remote journal repeats cutoff checks. [Activity history](../../internal/app/activity_history.go#L20) and [Marketplace](../../web/src/marketplace.tsx#L67) classify the same action strings. Share compatibility fixtures before changing the format. The page helper accepts more list options than it forwards.

## Spec

The [RC93–95 plan](rc93-95-foundation.md) calls for checking references without running pods, keeping pending tasks visible and validating Longhorn totals. The template clone, task truncation and malformed disk cases leave those requirements incomplete. The [RC96–98 review](rc96-quality.md) targeted 1,000 receipts for 1,000 acknowledgements. Ten 100-upload passes still encode 5,500 cumulative ownership entries in addition to those receipts. The reviewer identified no material scope expansion.

The standards review found three correctness issues and three maintainability concerns, led by restore verification. The specification review found three incomplete behaviours and one partial target, led by clone-source protection.
