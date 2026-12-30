# Phase 12 · Keep a change in one place

The [implementation plan](phase-12-plan.md) covers the offline test runner, Operations routing and settings recovery. The comparison starts at [Phase 11 on main](https://github.com/zoom-jaredallen/cluster-desk/commit/1cfad02dde90d2e34208aecd41f7284e6eef37f2). Its [verification workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52686212493) and [signed workspace workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52686212420) passed on their first attempt. The ten most recent successful main pushes through that commit had a median contracts time of 1,296.5 seconds, up 1.2% from 1,281.5. Chromium accounted for a median 1,247 seconds. The latest contracts job took 1,440 seconds including 1,242 seconds of Chromium. The extra time in that single run came primarily from other steps. This sample is too small for a reliable tail estimate.

## Review method

Use clean worktrees with the same tool versions, production web builds and test inputs. Keep full analyzer output under ignored `bin/`. Run the pinned [Phase 11 setup](phase-11-verification.md#reproduce) once. From each worktree, set `TOOLS` to the absolute analyzer directory and `REPORT` to a new private file. Set `MISE_NODE_VERSION=24` on the development Mac.

```sh
CGO_ENABLED=0 mise exec -- uv run --managed-python python -B scripts/quality/static.py --tools "$TOOLS" > "$REPORT"
```

Use the two full reports as inputs. The summary format omits the per-function scores needed for review.

```sh
uv run --managed-python python -B scripts/quality/review.py "$BASE_REPORT" "$CANDIDATE_REPORT"
cd web
mise exec -- node --experimental-strip-types --experimental-test-coverage \
  '--test-coverage-include=src/**/*.ts' --test --test-reporter=spec tests/*.test.ts
DESK_QUALITY_PROFILE=1 mise exec -- node --test --test-reporter=spec \
  --test-name-pattern='^performance budget ' tests/browser.test.mjs
```

- G2 and G3 flag new clone fingerprints, including repeated occurrences, and new or growing scores above 30. The parser matches file and symbol names, comparing repeated names in descending score order. Review moved code and groups of anonymous callbacks in the diff. An equal score can hide a different implementation.
- G4 retains the four hard delivery caps. Review Dashboard growth of at least 1,000 gzip bytes even below the cap.
- G7 counts the TypeScript modules exercised in the Node unit run. It excludes JSX and browser execution. Compare lines, branches and functions separately. Investigate drops over half a percentage point, checking whether the module set changed. Keep Go statement coverage separate.
- G8 checks the bundler's static source edges in production builds. Cycles fail even in deferred code. An optional package entry reachable through static imports from the shell fails with its import path. Dynamic edges remain valid. Continue reviewing the pinned source graph for modules outside the build.
- G9 compares the same workflow, runner and job. Record cache status, attempts and failures separately. Use the serial command as the recovery path.

## Interface decisions

The Deployment, namespace profile and application lifecycle tabs share just the destination index for Left, Right, Home and End. Dirty state, route changes, selection and focus placement remain with their owners. The first two screens navigate before restoring focus while lifecycle focuses a tab directly. This distinction matters when a draft blocks navigation.
