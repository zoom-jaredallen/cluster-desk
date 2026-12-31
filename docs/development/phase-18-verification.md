# Phase 18 · Backup status and promotion recovery

31 December 2026 AEDT · [Criteria and recovery](rc101-review/roadmap.md#phase-18) · [Score ledger](refactoring-to-nine.md)

Local revision `b34abc7` includes the Phase 17 web candidate. The status comparison uses control `eb98d97` with the same benchmark as the working implementation in `92c5ab1`. The changes preserve all persisted formats. RC102 contains neither change.

## Backup status

The [read projection](../../internal/app/remote_status.go) operates on the same committed bytes in the same transaction. The JSON decoder validates the complete document. The projection checks both string maps without retaining their entries and uses the original types for displayed status and verification tags. It accepts null string values, duplicate fields and escapes in the same cases as the ownership reader. Restore, retention, upload receipts and deletion continue to require the full reader. No durable index, background task, network request or write was added. A malformed record fails the read.

Run [BenchmarkRemoteStatusPaths](../../internal/app/remote_status_test.go) with 10 iterations and BenchmarkRemoteS3Sync with three iterations in precompiled application test binaries. Use two Go processors and nine alternating pairs on Darwin ARM64. Values below are medians, with startup excluded for the first read after reopening the database. A warm read still verifies the content hash and checks pending receipts.

| Owned files | Database bytes | Warm ms, before → after | Cold ms, before → after | Cold bytes/op, before → after | Reopen ms, before → after | Reopen bytes/op, before → after |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 100 | 262,144 | 0.0080 → 0.0082 | 0.0458 → 0.0408 | 32,319 → 20,629 | 0.102 → 0.070 | 31,844 → 19,824 |
| 10,001 | 1,048,576 | 0.360 → 0.335 | 2.355 → 1.414 | 1,968,905 → 20,629 | 2.638 → 1.759 | 1,968,370 → 19,824 |
| 87,600 | 8,388,608 | 1.860 → 2.028 | 14.659 → 7.963 | 16,119,501 → 20,629 | 17.105 → 10.179 | 16,118,960 → 20,156 |

All warm runs allocated 5,136 bytes in 18 allocations. Large cold reads used 69 allocations, previously 88,203. The 6,054,268-byte record still costs about 2.07 ms to hash independently, compared with 1.96 ms before. The isolated receipt check took 1.28 µs versus 1.04 µs. Neither helper changed. Warm large reads were 9% slower in this run. Recheck on a quiet host before attributing this to the change. Five separate ten-read samples after GC showed process heap deltas between −14,976 and −12,808 bytes. These noisy deltas establish no retained memory saving. Three synthetic backups and synchronizations followed by 20 polls each yielded 57 hits and three misses. Live miss frequency is unknown.

| S3 fixture | ms/op, before → after | B/op, before → after | Maximum candidate B/op |
| ---: | ---: | ---: | ---: |
| 10,001 | 86.99 → 88.66 | 34,238,872 → 34,232,266 | 34,261,397 |
| 87,600 | 385.39 → 387.27 | 296,933,141 → 296,938,813 | 296,949,762 |

The small sync stayed within 5% and large sync below 300 million bytes. The cold read passed its one-million-byte target. Tests exercised corrupt input, failed transactions, rollback, busy state, mutation after return, concurrent reads and interrupted upload receipts. The differential fuzzer ran 177,554 cases in 30 seconds without a mismatch. If validation changes, revert the projection call and read the unchanged full journal. Verify status and ownership before enabling pruning.

## Promotion history

Run `CLUSTERDESK_PROMOTION_DIAGNOSTIC=1 go test ./internal/app -run '^TestPromotionJournalMeasurements$' -count=1 -v` on Darwin or Linux. The default test uses ten operations. The opt-in synthetic test uses local temporary storage, 500 paired changes and reversals, nine reopens, then 25 reads each of the first and last operations. It reports aggregate measurements only. No live promotion is performed.

| Operations | Receipt bytes | Largest receipt | Head bytes | Database bytes | Available filesystem bytes |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 0 | 0 | 0 | 131,072 | 408,181,149,696 |
| 10 | 44,196 | 4,719 | 1,730 | 262,144 | 408,180,981,760 |
| 100 | 442,437 | 4,726 | 17,380 | 1,048,576 | 408,179,941,376 |
| 1,000 | 4,430,237 | 4,731 | 174,780 | 16,777,216 | 409,252,786,176 |

The stored key and value digest, entry count and file size remained stable. Zero update transactions occurred during the 50 reads. Exactly 1,000 upstream changes reached the fixture. [Commit fault tests](../../internal/app/promotion_commit_test.go) inject ENOSPC at the transaction boundary. Failure to reserve left no head, no receipt and zero submissions. Lost commits after admission and during reversal produced unconfirmed results. Reading the same IDs after restart reconciled both links. Retrying the same IDs produced no repeated patch. An overlapping attempt received 409. Review 129 received 429 until one review expired, and the expired review could not apply.

**Capacity decision.** This fixture needs roughly 9.7 KB of logical payload to rewrite two maximum observed receipts and a head. Even a hypothetical 128 such pairs would total only about 1.24 MB of payload. The 128 bound applies to reviews in memory. Lifecycle writes serialize within one instance. Neither observation bounds the number of outstanding receipts or the largest Git, stack or probe outcome. Database page copies, concurrent readers, allocator growth and unrelated disk users can dominate the payload. A free-space threshold derived here would give false assurance. Keep the diagnostic only and keep writes disabled on uncertain storage. This test simulates commit failures without filling the host disk.

### Whole database recovery

1. Disable new promotion writes, stop competing writers and record outstanding operation IDs privately. Preserve the existing volume and obtain a consistent snapshot of the quiesced application database and its installation configuration. Protect the recovery key separately. The portable settings archive excludes this journal.
2. Restore the entire database to a private disposable volume with the matching installation, version, ownership and permissions. Keep the original untouched. Check database integrity, identity, original and reversal links and the most recent audit records before switching a stopped instance to the restored copy.
3. Resume observation with writes disabled. Check each outstanding ID against the destination UID, revision, running images or Git proposal. Resolve newer operations missing from the snapshot with the owner. A missing receipt cannot prove a submission never happened. Never replay or delete a receipt to clear uncertainty.
4. Check health, readiness, login, grants and retained state. Re-enable writes only after reconciliation and sufficient storage are independently confirmed. If a check fails, stop the instance and preserve both volumes for investigation.

## Combined verification

At `b34abc7`, `make verify-development` passed, including 136 web unit tests, 661 Chromium cases and the companion modules. `make performance-local` passed. The full quality run recorded 1,127 root Go passes, ten conditional skips and 73.65% statement coverage. Generated files were clean and contracts compatible with RC102. The comparison against Phase 16 reported no new duplicate fingerprints or increased complexity above the review limit. These measurements use disposable local data. Keep live promotion writes disabled.
