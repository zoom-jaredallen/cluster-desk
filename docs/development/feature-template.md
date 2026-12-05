# Feature name and owner

Copy into a named proposal. Replace prompts with decisions. Mark unknowns explicitly.

## Outcome and boundaries

Who performs which operation, on which K3s configurations? What exists today? Define success from the operator's perspective, exclusions, compatibility and the first useful increment.

## Design and contract

Use the [architecture guide](architecture.md) to identify affected layers and their owners.

- Link the [client decision](decision-template.md). Record installed versions, discovery, optional dependencies, ownership and failure isolation.
- Describe resource relationships, selection identity, exact endpoints, DTO examples, pagination, concurrency, idempotency, cancellation, audit and rollback. Specify API and MCP parity or exclusions.
- Include an RBAC matrix by identity, scope, resource, subresource and verb. Cover denied direct requests and secret handling.
- With [interface standards](../../DESIGN.md), sketch the directory, workspace, action review and return path. Show mobile, keyboard, loading, empty, forbidden, unsupported, stale, partial and recovery states. Link mockups for new interaction patterns.
- Set measurable limits against a baseline for API traffic, latency, payload and memory. State how the feature behaves on small nodes with providers disabled.

## Delivery order

| Phase | Owner and exclusive files | Depends on | Exit evidence |
| --- | --- | --- | --- |
| Contract and discovery | Lead | Decision | API fixtures, permission matrix and shared base SHA |
| Vertical implementation | Feature owner | Shared base | Working read and reviewed write where applicable |
| User journey | UI owner | Contract | Browser evidence and accessible recovery |
| Integration and review | Lead, QA and independent reviewer | Merged SHA | Combined tests, findings and fixes |
| Qualification and release | Coordinator | Verified build and authorized scope | Lab evidence, cleanup and rollback |

## Acceptance matrix

Use the [testing standard](testing.md) and [release runbook](release.md). Replace each placeholder with an executable check and expected result. Record command, tested SHA, environment, outcome and residual risk. Include a reason for exclusions.

| Scenario | Setup and expected observation | Result and evidence |
| --- | --- | --- |
| Normal operation on ARM64 and AMD64 | Verify the intended data path | Pending |
| Missing API, incompatible version or denied scope | Preserve unrelated workflows and explain the cause | Pending |
| Concurrent edit, recreated UID or GitOps ownership | Reject stale changes without overwriting state | Pending |
| Timeout, partial write, retry and rollback | Recover without duplicate resources | Pending |
| Large inventory, keyboard and phone | Preserve filters, focus, responsiveness and useful errors | Pending |
| Cleanup and upgrade | Verify fixture ownership, prior workload identities and retained data | Pending |
