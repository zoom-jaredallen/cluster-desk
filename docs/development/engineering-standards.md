# Engineering standards

Apply these standards to the console, API, automation, SDKs and first-party
integrations, including KubeVirt, CDI, Longhorn, Flux and cert-manager. Start
with the [operator's goal](../../PRODUCT.md) and the [existing implementation](architecture.md).
Protect data and the ability to recover before optimizing throughput or adding features.

## Plan a change

- Reproduce a defect with the smallest failing test. For a new capability,
  describe the first useful result, a failure and how the user can recover.
  Keep a small correction focused. Use a [phased brief](feature-template.md)
  for cross-module work.
- Compare alternatives on the same workload, privileges, failure modes and
  maintenance cost. Recommend one and identify the trade-off. Record material
  choices in [decisions](decisions.md), including what would change the decision.
- Reuse the smallest existing boundary. Extract shared behavior when callers
  agree on scope, error semantics and lifetime. Keep provider-specific checks
  explicit. A generic mutation helper must never erase an ownership check.
- Agree on contracts, file ownership, performance limits and acceptance tests
  before splitting work. Follow the [integration sequence](README.md#from-brief-to-integrated-change)
  for parallel changes. Keep generated artifacts with their source.

## Go and Kubernetes

| Concern | Review question |
| --- | --- |
| Dependencies | Does the existing transport or [upstream client](clients.md) support the operation? Register new direct modules and justify replacements across affected modules. |
| Ownership of work | Can each goroutine, queue, ticker, watch and stream terminate on cancellation or shutdown? Bound concurrency and payloads. Test blocked reads and release resources on every exit. |
| Error handling | Pass caller context through clients and storage. Preserve causes with `%w` where callers need `errors.Is` or `errors.As`. Distinguish denial, timeout, conflict, missing data and invalid responses. Redact provider errors before display or logging. |
| Reads | Select only required resources. Bound pages and handle continuation, cancellation and partial failures. Scope shared reads to the same cluster, effective identity, namespace and request. Reconcile ambiguity before relying on stale evidence. |
| Persistence | Keep transactions short. Validate state before committing it. Bound log and history growth while preserving pending operations, receipts and recovery material. Test interrupted migration, restart and rollback. |

Keep the OpenAPI schema authoritative. Regenerate and inspect clients after
contract changes. Test affected REST, Go, TypeScript and MCP callers together.
Preserve unknown provider fields and support older readers where required.
Use deterministic clocks, test servers and race tests for concurrency problems.
Measure allocations and live heap separately before introducing a cache or pool.

## Safe changes and recovery

1. **Review.** Show the target, owner, scope, affected data and exposure.
   Separate permission to inspect from permission to act. A plan or dry run
   cannot establish that the controller will complete the work.
2. **Confirm.** Recompute the authorized intent on the server. Recheck UID,
   resourceVersion, ownership and relevant prerequisites immediately before
   writing. Reject stale plans and incomplete evidence required for safety.
   Keep externally managed resources under their reconciler.
3. **Observe.** Record the accepted operation and any partial effects.
   Distinguish submission, reconciliation, readiness and verified reachability.
   After an ambiguous timeout, inspect live state before retrying. Deduplicate
   repeated submissions and preserve a safe route back to the operation.
4. **Recover.** Exercise failure after a partial write, restart, retry and
   cleanup. Check surviving data and unrelated objects. Delete only resources
   proved to belong to the operation. Explain any irreversible effect before
   confirmation.

## Browser and optional integrations

- Reuse shared controls and the [design process](../../DESIGN.md#design-review).
  Keep one validated draft across guided and advanced views. Preserve user
  input on correction. Restore focus, filters and navigation on return.
- Load workspaces on demand. Cancel obsolete reads, discard late responses
  after scope changes and remove timers and listeners on unmount. Reconnect
  with one catch-up read. Never replay writes on focus or reconnect.
- Keep stock K3s usable when an extension is disabled, missing, forbidden or
  unresponsive. Test these states separately. For example, a failed Longhorn
  lookup must keep ordinary PVCs visible and mark capacity as unknown.
- Check keyboard, pointer and touch workflows in both themes on the integrated
  revision. Inspect actual requests, console output and rendered screenshots.

## Review and delivery

For a comprehensive review, target **9/10 in each applicable category** using
the [scoring precedent](rc96-quality.md#loop-and-scoring). Evaluate duplication,
resource use, responsiveness, error handling and hardening, code quality,
maintainability and Go practices separately. A 9 needs independent review,
representative failure or scale coverage, integration evidence and no unresolved
material correctness finding in that category. Identify untested areas. A
single average can hide a release blocker.

Rank findings by harm, frequency and measured cost. Include the affected path,
reproduction, effort, expected impact, confidence and acceptance check. Label
estimates and avoid invented percentages. If the owner requests a review team,
use up to ten agents within available capacity, separate independent assessment
from integration and report any coverage gaps.

Run the [applicable checks](testing.md) on the integrated revision. Reproduce
and retest findings before moving to the next phase. Compare [resource costs](performance-budgets.md),
inspect the final diff and record limitations. Update the [handoff](../../HANDOFF.md)
when the milestone changes. Remove only verified, redundant worktrees after
checking merged history, local edits, untracked files and retained evidence.
