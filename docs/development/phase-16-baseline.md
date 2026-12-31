# Phase 16 preparation

31 December 2026 AEDT · [Phase 16 acceptance and rollback](rc101-review/roadmap.md#phase-16) · [RC102 qualification](../candidate-qualification.md#rc102-on-kubelab)

Parent `630e221` on main contains the same application code as RC102. This is a control for the three server changes. At capture time the Pi5 upgrade was outstanding. See the [release record](../validation.md#rc102-on-kubelab) for subsequent deployment and the [candidate measurements](phase-16-verification.md) for the local branch.

## R3 · Application assessment

Start with [assessApplication](../../internal/app/application_evidence.go). Keep live reads in their existing order and compare the whole assessment, evidence digests, first reason, prepared data and read trace in both review and recheck. Use a fresh cluster client on each pass. Cover these branches before extracting policy.

| Observation | Expected decisions and read boundary |
| --- | --- |
| Existing claim with no answer or UID | Return needsInput for storage before fetching the claim. A UID differing from the approval instead blocks on claim-identity. |
| Bound claim with new live UID or unsuitable access | Mark the binding incompatible even if the controller is healthy. Skip the PV read. Continue collecting other evidence. |
| Accepted bound claim | Check bound, live PV and exact namespace, name and UID in the claim reference. Hash claim UID, claim revision, PV UID and PV revision in order. Include the PV in placement. Add capacity only for writable claims. |
| Delayed binding | Check namespace, name, UID, approved class and reconciler before the class read. A failed class read is unverified. A failed policy check blocks. On success bind the claim and class UIDs and revisions, retain the observation and count requested storage. |
| StatefulSet template | Check approved class, reconciler, template and capacity. Require explicit absence of the generated PVC before reading the class. An existing claim or a denied absence check blocks adoption. Class errors are unverified. Hash class UID, revision and template descriptor. |
| Failure or contradictory evidence | A missing, denied or indeterminate retained claim read produces distinct evidence under `binding/<input>/<name>`. Check the final binding counts before quota. An existing LimitRange means unknown and skips ResourceQuota. Preserve a 403 quota read as denied. Never reinterpret a failed read as an empty list. |

Evaluate each storage input once. Follow controller and attachment evidence with storage, quota, placement and Service checks. Verify call order within a binding and avoid depending on iteration order across independent map entries. Cancel before the next read and check the write trace is empty. Compare a one-rule claim change and its fixture before reverting the experiment.

## R6 · DNS operations

Freeze the nine [registered routes](../../internal/app/testdata/routes.tsv) and their middleware. The [handler](../../internal/app/dns.go) uses a separate grant store for the GET and POST setup aliases at `/api/v1/dns/setup` and `/api/v1/marketplace/external-dns`. Keep that store independent of the remaining operations under `/api/v1/dns`.

| Method | Checks at the HTTP boundary |
| --- | --- |
| GET destinations and records | Administrator and scoped reader, denied access, filtering by namespace, duplicate query parameters, provider errors and timeout. |
| POST lookup | Authorize first. Reject malformed input. Compare request 60 and 61 inside a minute and reset the clock deterministically. |
| POST review | Check normalized intent, mode, audit fields and provider call order. Only a writable direct plan can issue a five-minute ticket. Test the limit of 128 pending reviews. |
| POST apply | Decode before taking the ticket. Taking a ticket consumes it even on actor mismatch. Check confirmation, destination lookup, normalization, replanning, digest and executable before the one allowed write. Test wrong actor, replay, concurrent redemption, expiry, changed destination and revoked access. |
| Setup aliases | Compare both methods through both paths, including setup denial, redaction and attempts to exchange setup and record tickets. |

Capture status, sanitized audit and provider calls. A denial must make zero mutations. A Git plan must never become a direct write. Preserve response codes even if two messages look similar.

## R7 · Longhorn recovery

In [lhChange and resolve](../../internal/app/longhorn_change.go), retain fresh identity and management checks before planning. Preserve review versions in encounter order. A blank target resolves to default. A missing, unavailable or deleting target must never yield an executable recovery plan.

- For backup target deletion, protect the default and check volumes, backup volumes and backup backing images for references. Stop at the first failure. Capture update and sync bodies separately.
- For backup volumes, check the selected target before setting the sync field. Verify exact resource identity on recheck. Preserve unknown fields on native updates.
- For backups, require completion, size and source for recovery. Test invalid locations independently for reveal, standby and restore. Capture the current reveal validation and signed source without printing the URL. On restore or standby verify the new volume name is unused. Block in-progress deletion.
- Exercise rejected admission and interrupted task observation against a fake controller. Compare the intended payload and actual calls in memory using synthetic locations. Keep task identity after uncertain submission. Never repeat a restore or delete on timeout.

## Reproduction

After the standard web build, capture a fresh parent profile before moving code. Use Go 1.27.5 on Darwin ARM64 and keep both revisions on the same toolchain. The first run used an M5 Max.

```sh
out=$(mktemp -d)
go test -race -count=1 -json -run 'Application|Longhorn|DNS|QualifiedInstallation|Stateful|Claim|Quota|Marketplace|Routes|PlacementPod' ./internal/app >"$out/race.jsonl"
CGO_ENABLED=0 GOMAXPROCS=2 go test -count=1 -coverprofile="$out/parent.cover" ./internal/app
go tool cover -func="$out/parent.cover"
CGO_ENABLED=0 GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkApplicationEvidenceHeavy$' -benchmem -benchtime=30x -count=9 ./internal/app
```

The focused race run passed 167 top-level tests and skipped live planning and installation. The full application package coverage run passed 827 and skipped seven opt-in tests covering appearance, live planning and installation, MinIO recovery, PKI export, advice admission and volume relay. Package statement coverage was 74.5%.

| Parent function | Cognitive complexity | Function statements hit | Source file statements hit |
| --- | ---: | ---: | ---: |
| assessApplication | 200 | 153/237 (64.6%) | 325/437 (74.4%) |
| registerDNS | 184 | 50/133 (37.6%) | 116/243 (47.7%) |
| lhPlan.resolve | 166 | 63/147 (42.9%) | 244/520 (46.9%) |

Use the project gocognit tool for the same functions. The function counts use the original ranges in the coverage profile, starting at lines 45, 217 and 400 respectively. After extraction count the caller and moved branches together. The DNS handler has 83 unexecuted statements. Add failure tests before moving branches so a smaller handler cannot conceal a gap.

| Heavy placement case | LISTs | Median ms per operation | Bytes allocated | Allocations |
| --- | ---: | ---: | ---: | ---: |
| 500 Pods | 2 | 4.137 | 745,641 | 4,271 |
| 501 Pods | 3 | 4.073 | 776,861 | 4,412 |

These are nine standalone parent samples of 30 iterations each. Repeat nine alternating parent and candidate rounds to evaluate the 10% budget. Keep every sample and identify unrelated load. Recheck the full route matrix, review and apply traces, offline browser journeys and developer suite before integration. Revert any changed operation together with its caller if identity, error precedence or write behavior differs. Retain its characterization tests.
