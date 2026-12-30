## Operator outcome

What can the operator do or diagnose now? Link the issue or brief. Remove sections that do not apply.

## Integration decisions

- Upstream API, official Go package and compatibility evidence. Explain any fallback and update the direct module register.
- Required permissions, namespace boundaries, ownership and handling of sensitive data.
- Behaviour on stock K3s, missing optional controllers and resource-constrained hosts.

## Evidence

Record commands, results and skipped checks. Distinguish browser fixtures, native builds and live operations. Include redacted desktop and mobile evidence for UI changes.

| Scenario | Environment and architecture | Result |
| --- | --- | --- |
| Intended operation | | |
| Denial, conflict or failure recovery | | |
| Regression and cleanup | | |

### Engineering review

Compare like-for-like [quality reports](../docs/development/phase-12-verification.md) for affected areas. Record a disposition for each new clone of at least 80 tokens and six lines, new complexity score above 30 or increase above that threshold, Dashboard gzip growth of 1,000 bytes or more, and coverage drop over 0.5 percentage points. Explain any retry or missing case.

## Rollout and recovery

List configuration changes, persistent effects, verification steps and rollback. Keep credentials and private lab details out of this report.
