# Independent QA backlog after Milestone 8

Start with the 66 open rows in the 28 December register at QA commit
`ff7e5da`. Baseline the main build at `554aa69`. Keep the original
harnesses and raw evidence in the independent QA worktree.

1. Address the five P1s first. Separate writers own snapshot and rollout
   identity, archive recovery, and exact configuration values. The integrator
   owns public-key storage, shared navigation, test registration and local K3s.
2. Group P2s by editor, recovery flow and scope. Finish with P3 corrections.
   Keep the current API, optional modules, ownership checks and reviewed writes.
   Record existing fixes, blocked cases and unmatched reproductions separately.
3. Require a failing case before implementation and rerun with the fix. Check
   both themes and phone/desktop for UI paths. Cover stale and denied controls
   where relevant. Run race tests, production builds, verify-development and
   the GitHub workflows for each integrated main revision.

Use only loopback browser fixtures and labelled disposable Docker Desktop
resources. No external lab or release actions. Stop on a mismatched fixture
identity. Recover through the labelled lab teardown. Revert a faulty batch
with a new commit on main after checking intervening changes. Never replace
a live record to repair a test or rewrite published history.
