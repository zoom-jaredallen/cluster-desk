# Phase 14 · Measured backup and table work

31 December 2026 AEDT · [Roadmap](engineering-review/roadmap.md#phase-14--optimize-only-measured-work) · [Acceptance criteria](engineering-review/findings.md#r6)

Start from `0cdc975` (Phase 13 and RC100 evidence). Retain `1a4df30` (RC99) as a second control. Build all three from their lockfiles on the same host. Keep the operator workflow, supported APIs, grants, persistent records and deployment unchanged.

| Owner | Scope | Decision |
| --- | --- | --- |
| Backup | Go bucket adapter, reconciliation and backup tests | Try one validated inventory behind the SDK. No new writes or change to receipt ordering. Reject incomplete pages before retention. |
| Web | Resource table, one stable inventory selector and browser fixtures | Defer display conversion until a real search. Reuse the full blank result. Keep the current selection, focus and keyboard behavior. |
| QA | [Six disposable change exercises](engineering-review/evidence.md#repeatable-change-exercises) | Compare equivalent scenarios, separating domain, shared, generated and safety edits. Leave no simulated features installed. |
| Integration | Profiles, quality checks and handbook | Compare the candidate with both controls. Recheck the existing client, request, route, recovery and delivery gates and report actual scores. |

## Accept or discard

- Test 10,001 then 87,600 objects on loopback TLS. Require at most 300,000,000 B/op for the large case, no more than 5% small-case growth, 18 allocations per warm poll and unchanged remote operations. Report sampled live heap separately from allocation, CPU, persisted bytes and recovery. Check duplicate and looping pages, limits, interruption, changed destination or ETag, foreign files and restart. Preserve evidence and ownership when listing fails.
- Count picker display conversions and selector calls for closed, open, empty and filtered inputs. Require zero closed matching work at 5,000 options. Check IME, Escape, focus, page counts, filters, refresh and hidden views. Retain all route limits, Dashboard below 150,000 gzip bytes and median 5,000-host p95 within 10% of the controls on at least five matched runs. Investigate allocation drift over 5%. Keep wall time diagnostic.
- Verify the integrated tree with the combined offline suite, matched profiles, quality gates G1–G9 and a diff review. Record uncertainty, skipped platforms and any negative result. There is no release or live rollout in this step.

Revert a failed experiment independently. Keep the backup adapter and its caller together. Selector stability and lazy filtering can be undone separately. Preserve receipts and the existing database. The pre-phase recovery point is `0cdc975`.
