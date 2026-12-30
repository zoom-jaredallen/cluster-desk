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

## Browser and route evidence

The original entry contained 16,047 lines. Its replacement registers 91 original [offline suites](../../web/tests/offline/README.md) and delegates lifecycle, requests and seed data to [fixtures](../../web/tests/fixtures/). The largest original suite after the move has 1,420 lines. Certificate platform and developer preview retain their own commands. Both local and CI verification now include the dedicated fixture tests. The Phase 11 manifest expanded to 36 commands on each path, with no differences.

| Chrome run | Cases passed | Skipped or cancelled | Wall time |
| --- | ---: | ---: | ---: |
| Prior runner, 1cfad02 | 641 | 0 | 1,089.0 s |
| Extracted, ccf6617 | 641 | 0 | 1,086.8 s |
| Extracted, same revision with DESK_BROWSER_SEED=phase12 | 641 | 0 | 1,087.4 s |

The SHA-256 of the sorted names, each followed by LF, was `03ef7e8481e258cd359046ac147f6c282cc999d7d90e9876f7bb68281568320a` in each run. Independent review matched 2,414 moved registration, assertion, diagnostic, wait and skip lines after whitespace normalization. Both extracted orders ran concurrently in separate processes. Neither time is evidence of a speed gain. Both used 654 contexts and 368 inventory requests. The shuffled run fetched a load balancer and a custom resource once more each, with identical test results and no extra writes. These are full-suite counts, separate from the matched route trace below.

Review caught an override of the fixture proxy. The new test observed two requests to a second disposable loopback listener before the fix and zero after it. At `0329b8b`, seven lifecycle, ordering and denial tests passed on five consecutive runs. Pending cancellation now checks the browser context count after cleanup. The transport covers Playwright traffic using the supplied factories. It cannot constrain arbitrary Node code in a test. Keep trusted offline suites separate from other runners.

The [Operations entries](../../web/src/console-routes.ts) declare a scope key, shell inventory policy, refresh owner and screen. A disposable build based on `37a3ef3` assigned an existing nonmember page to the application trace screen with one table entry. A newly discovered test opened that bookmark, saw the deferred screen, observed no shell inventory request and found no toolbar refresh. No runner, main or navigation edit was necessary. A genuinely new screen still needs its implementation, page identity and visible navigation.

The first migration at `081a6ca` failed cold VM delivery at 250,158 gzip bytes. Sharing the existing workspace fallback, using lazy components directly for compatible props and moving the maintenance action to its diagnostics owner cut 295 bytes. The limit stayed at 250,000. At `37a3ef3`, all 61 selected routing, lifecycle, delivery and recovery cases passed. All 59 context request multisets matched the original run, covering 509 API calls including 40 inventory reads. Only method, path and query key names were counted. Order, parameter values, bodies and timing were outside this comparison. The [Operations cases](../../web/tests/offline/operations-routing.suite.mjs) independently check scope values, loss of grants, disabled Workloads, deep links, Back, reconnect, embedded custom resources and maintenance access.

## Worker experiment

After serial parity, a disposable harness sorted the measured cases by descending duration, assigning each to the lighter of two groups. Each process used an anchored test-name filter, an independent browser and its own loopback server. The harness compared the observed name set with each assigned group and rejected any failed process. The 641-case run at `0329b8b` took 548.25 seconds across two workers. There were no missing cases or retries. The full serial comparison above took 1,086.8 seconds. These are single wall times on the development Mac.

To check repeatability, the harness took every 24th case from the duration-sorted list, giving 27 cases across the timing range. Five paired runs alternated which mode went first. Serial times were 42.41, 42.76, 43.80, 42.23 and 43.50 seconds. Two-worker times were 21.61, 22.60, 22.00, 21.80 and 22.42 seconds. The median fell 48.5%, from 42.76 to 22.00 seconds. All 270 case executions passed without a retry. Other local checks ran concurrently, so these results do not isolate host load.

Keep serial execution for now. The sample cleared the 20% threshold but a single full pair cannot establish a full-suite median, and a hosted runner may have less CPU or memory. A build owner can repeat the experiment on comparable hosted runners before changing CI. No parallel switch or timing manifest ships with this change.

## Settings recovery

The [pure workflow](../../web/src/settings-workflow.ts) owns the draft, submitted policy, one-use review and readback outcomes. The [hook](../../web/src/use-settings-workflow.ts) claims an effect synchronously, uses the existing single-attempt transport and retires pending work on unmount. The view owns file selection, typed confirmation and focus. The [transition tests](../../web/tests/settings-workflow.test.ts) count effects without rendering. The [storage browser cases](../../web/tests/offline/qa-storage.suite.mjs) verify the controls and actual requests.

| First failing behavior | Verified outcome |
| --- | --- |
| A lost restore response allowed immediate verification of the same file | Consume the review ticket on dispatch. Check the current state first. A failed check offers a read-only retry. A new review requires fresh confirmation. A status read cannot establish that a restore succeeded or that the user can still sign in. |
| A 409 enabled another Save against an old revision | Hold the fresh GET, fail it, retry it and return a newer policy. The draft stays visible and only one PUT is sent. |
| An acknowledged edit or a matched readback left later changes on the old revision | Advance the draft revision only when the submitted fields match. A divergent result remains a conflict. A second save requires explicit intent. |
| A delayed 401 from the previous session could expire the next session | Retiring the workflow aborts the request. No expiry event reaches the new session. |
| A denied post-save read left controls visible | A 401 or 403 clears the fallback. A pending retry or subsequent 503 cannot reveal the old settings. |
| A transient poll failure removed the backup recovery view | Preserve the last authorized snapshot during submission. A lost reply and failed readback still leave Check again available. The retry reads history. One backup POST is sent. |

The final 61-case trace contained 508 calls. Inventory remained at 40. Two restore cases account for the difference from the 509-call shell comparison. Reviewing an archive no longer refreshes unchanged settings, and the extended regression requests a fresh review after recovering. No extra apply was sent.

## Measurements

All limits are unchanged. The first four rows count same-origin JavaScript and CSS requests. The last two count asset files.

| Cold page | Phase 11 gzip bytes | Phase 12 gzip bytes | Requests or files | Limit on this check |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,481 | 148,639 | 6 | 150,000 |
| Marketplace fallback | 167,827 | 167,988 | 15 | 205,000 |
| Signed catalog | 175,925 | 176,081 | 21 | 215,000 |
| Installed directory | 184,330 | 184,486 | 24 | 225,000 |
| Virtual machines | 249,712 | 249,869 | 26 | 250,000 |
| Certificates | 204,351 | 204,508 | 9 | 205,000 |

Dashboard grew by 158 bytes. The VM screen has only 131 bytes of headroom. Recheck both on the merge candidate. There is no claim of a 5–10 kB reduction.

The pinned comparison against `1cfad02` found no new or growing production functions above 30. Console fell from 457 to 440, Administration from 47 to 45. The first settings transition scored 48. After separating acknowledgement and observation, the transition scores 27 and its submission handler 20. Total TypeScript bodies over 30 stayed at 109. Those over 50 fell from 47 to 46. The source graph contains 264 web files, 78 dynamic edges and no static runtime cycles. The production build also passed its [shell graph check](../../web/scripts/shell-graph.mjs).

Production clone matches fell from six to five. Test matches stayed at 27. Eleven test fingerprints were new relative to the original paths. Ten involve relocated scenario setup or assertions in registry, viewer, update, VM, Apps, Marketplace, SSH and evacuation tests. Keep those fixtures isolated. The additional retention match sets the same field and waits for a read in two cases. The cases deliberately contrast a rejected revision with an acknowledged one. Keeping the request ordering visible is useful for these regressions.

| Node unit coverage | Phase 11 | Phase 12 |
| --- | ---: | ---: |
| Lines | 92.63% | 93.13% |
| Branches | 87.29% | 87.91% |
| Functions | 89.44% | 87.92% |

The function drop of 1.52 percentage points required review. All 34 previously measured modules retained the same line, branch and function percentages. Three new modules entered the denominator. Tab navigation and settings transitions both reached 100% function coverage. Route policy reached 57.14% function coverage and 100% branch coverage. Node does not mount lazy JSX screens. The production browser suite exercises those loaders. No exclusions were added.

## Checkpoint

**30 December 2026 AEDT · application at `a9304b3`, build checks at `088ff90` · macOS arm64.** Separate QA, shell and settings owners used isolated worktrees. Each implementation received an independent read-only review and a scoped recheck of fixes. The integration branch is `codex/phase-12`.

| Check | Phase 11 | Phase 12 local result |
| --- | --- | --- |
| Weighted quality | 72.4 after remote verification | 76.5 estimated against a 77.1 target |
| Unused TypeScript diagnostics | 0 | 0 |
| Offline topologies | Six and seven Pods | Both retained |
| Offline suite parity | 35 matching commands | 36 matching commands, original 641 cases preserved |
| Shell and runner change exercise | Four policy sites and manual registration | One policy entry and zero runner edits |
| Delivery errors and claim reads | Characterized | Unchanged, retained for Phase 13 |
| Dashboard and remote sync | Dashboard below 150,000 bytes | Dashboard below cap. No change to Go sync, no new allocation claim |
| Recovery revision | `1cfad02` | Use `1cfad02` for a full rollback |

The [scorecard](engineering-review/scorecard.md) is an engineering assessment. The first hosted Phase 11 result supports 8 for local and CI parity. For Phase 12, use the proposed scores with two exceptions. Oversized modules receive 6 instead of 7 because the browser runner is smaller but Console and the server handler still carry substantial complexity. Design system consistency stays at 7 because the tab pilot shares only key movement. The unrounded weighted result is 76.5417. Phase 13 remains separate.

### Verification and recovery

On the final implementation, 20 focused Firefox cases passed under the managed wrapper, including Quickstart, Discover, route grants and recovery. Another eight restore checks passed in Firefox and eight in Chrome across both themes at 320, 390, 1,440 and 5,120 CSS pixels. They checked focus after verification, Tab, Escape, focus return, viewport overflow, one review, no apply, console errors and failed requests. The existing namespace test uses Chromium's debugging protocol to simulate desktop zoom at 390. That specific assertion is Chromium-only. The native Firefox viewport check at 390 passed.

Revert discovery separately at `ccf6617` if needed, carrying forward any later suites in the explicit list. Revert Operations as a unit from `4092c5b` through `37a3ef3`, including the shell bindings. Roll back the entire settings change from `cac7cf4` through `a9304b3` together. Always check current state before repeating an uncertain operation. No server API, schema, credential, chart or data migration changed. No release, cluster operation, live backup, restore or endurance test was performed for Phase 12. Pi5 revision 47 remains the performance reference.

The full local command on `a9304b3` was `mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python`. It passed on the first run of that revision. The test counts below refer to this run only.

| Group | Result |
| --- | --- |
| Verification, contracts, updater and packaging | 206 Python cases passed. Offline manifest parity, generation checks, module checks, updater tests and vet, chart tests, Helm lint and rendering passed. |
| Go | Root and MCP race suites and vet passed. |
| Web | Locked installation, production build, strict TypeScript checks and 130 unit cases passed. |
| Browser | Seven fixture checks, 650 unique primary cases in 1,105.6 seconds, one certificate platform case and one developer preview case passed. No missing baseline cases, skips, failures or cancellations. Four new routing and five new recovery cases. |
| Developer tools | Three SDK viewer cases, SDK type checks, developer build, viewer and preview Go checks passed. |

Vite reported existing lucide-react module directive warnings. Helm recommended a chart icon. Neither changed the result. The build and browser checks are local. The new branch has no GitHub Actions result yet.


### Final build review

The independent whole-branch review found that the shell build could not see a cycle confined to an optional package. At `088ff90`, the [build plugin](../../web/scripts/shell-graph.mjs) also runs inside each of the four workspace builds. A [production packager regression](../../web/tests/shell-graph.test.ts) demonstrated that a certificate-only cycle previously passed. The same fixture now rejects the cycle and accepts type-only and deferred references. The reviewer confirmed the correction.

All 131 unit tests, the production build, the paired static checks and eight focused Chrome cases for delivery and SSH passed after this build-only change. The 383 UI artifacts matched the earlier build byte for byte. Of the four additional SSH assets, the generator WASM and its compressed copy differed. The binary embeds the Git revision and build time. The two SSH cases passed on the rebuilt worker. The six measured delivery totals were unchanged. The 650-case suite ran on the application revision above. It was not repeated after this build-only change.
