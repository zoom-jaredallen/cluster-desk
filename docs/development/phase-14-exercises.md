# Phase 14 · Change exercises

31 December 2026 AEDT · [Original scenarios](engineering-review/evidence.md#repeatable-change-exercises) · [Acceptance plan](phase-14-plan.md)

All six scenarios passed on extracted copies of RC99 (`1a4df30`), the immediate parent (`0cdc975`) and the integrated Phase 14 code (`d90bb6e`). The [Operations bookmark exercise](phase-12-verification.md#browser-and-route-evidence) also passed. Phase 14 retained the coordination costs observed on its parent.

## Manual edits

Each number counts a decision site touched for that scenario. A viewer manifest or signed listing counts as a domain input. The OpenAPI path, Go client method and UI call are reported separately from registration. Safety tests and browser registration are separate below. The two proposal scenarios shared one browser journey. Each added its own path and call sites.

| Scenario | Domain and contract work per build | RC99 shared production edits | Phase 13 / Phase 14 shared production edits |
| --- | --- | --- | --- |
| Viewer over an existing API | One signed v2 manifest for Velero Backups | 0 shell | 0 shell |
| Existing installer | One signed listing in a disposable feed | 0 discovery | 0 discovery |
| Reviewed workload submission | One OpenAPI path, one Go client method, one UI call, existing review and apply handlers | 1 central Handler registration, 0 audit | 1 proposal registrar entry, 0 central Handler or audit |
| Settings recovery | One decision for an ambiguous 429 after saving | 1 change inside the React callback | 0 callback or transport changes, 1 domain transition |
| Scoped progress read | One OpenAPI path, one Go client method, one UI call, existing status handler | 1 central Handler registration | 1 proposal registrar entry, 0 central Handler or audit |
| Optional read-only controller | One signed resource declaration registered through the existing viewer adapter | 0 other controllers or SDK changes | 0 other controllers or SDK changes |

**Shell and runner check.** Reassign the existing `nodes` bookmark to the lazy application trace screen in an isolated copy. RC99 needed four edits across two files for membership, toolbar refresh, dispatch and page mapping. Each subsequent build needed one [route descriptor](../../web/src/console-routes.ts) with navigation scope, inventory off and screen-owned refresh. Chromium opened the bookmark and found the trace prompt, zero shell inventory or event requests and no toolbar refresh. The bookmark and viewer navigation cases each required one inline addition to RC99's central browser entry. On both later versions two new [automatically discovered suites](../../web/tests/offline/README.md) required **zero runner edits**. A new page identity and navigation item were outside this exercise.

## Verification and scope

| Revision | Focused Go tests | Chromium cases | Model regeneration check |
| --- | ---: | ---: | --- |
| RC99 | 16 passed | 5 passed | Clean |
| Parent | 17 passed | 5 passed | Clean |
| Phase 14 | 17 passed | 5 passed | Clean |

- **Viewer and controller.** Use ephemeral signing keys. Verify the host needs only list access and the package requests no separate installer or runtime access. Reject missing signatures and changed bytes. Refresh the [viewer directory](../../web/tests/offline/viewer-directory.suite.mjs) after installation and removal and confirm the link follows the capabilities. For a synthetic namespaced Widget API, [registry loading](../../internal/modules/registry.go) made zero HTTP requests. The first [read](../../internal/modules/reader.go) made one discovery request and one namespace list. Only the in-scope item survived. Advertising a cluster-scoped API caused one discovery and no list. Disabling the module prevented further calls. This covers a schema-compatible controller on loopback. A compiled provider with a new upstream SDK and background polling was not exercised.
- **Marketplace.** Sign a one-row index for `p14-static` using the [catalog fixture](../../internal/catalog/discovery_test.go). Search for its ID and reject a modified root. Independently add one row to the [guided browser fixture](../../web/tests/offline/market-guided.suite.mjs). Check review, confirmation, an image pull timeout, absence of the launch link, recheck and recovery. The browser used mocked installer responses.
- **Proposal submission and read.** Add `POST …/workload-proposals/submit` and `GET …/workload-proposals/{requestId}/progress` to [the proposal registrar](../../internal/app/route_domains.go) and OpenAPI. Reuse the existing payloads, Git administrator check and handlers. Run the [automation client](../../api/client/automation_test.go) path and invalid-ID checks. Check five HTTP boundary cases for denied writes, disabled routes, invalid paths and missing sessions. On both newer builds add two expected rows to the [route matrix](../../internal/app/testdata/routes.tsv) and verify grants, deadlines, cache and Activity. RC99 predates that test. The [desktop browser journey](../../web/tests/offline/deployment-workspace.suite.mjs) observed two reviews, submission with matching review and request IDs, then a scoped progress read. Existing [proposal tests](../../internal/app/workload_proposal_test.go) covered stale reviews, retries and recovery. These were alternate entry points for existing behavior. No additional mutation semantics or live GitHub writes were tested.
- **Settings.** Inject HTTP 429 at the [settings PUT fixture](../../web/tests/offline/qa-storage.suite.mjs). Treat the outcome as uncertain for the exercise. The [transition](../../web/src/settings-workflow.ts) requested a read. A committed save resolved without a replay. An uncommitted save with a failed read kept Save disabled until a manual check restored the draft. Each branch made one write attempt.

Each copy passed `api/generate.py --check` with the two extra paths. No generated file changed because the payload models were unchanged. The probes used clean lockfile installs, production UI builds and loopback test doubles. The first draft of the catalog probe used `ID` instead of the generated Go field `Id`. The same corrected fixture ran on all three builds. No exercise changes to product code, contracts, test fixtures or deployments were retained. One scenario per change type cannot establish a productivity trend.
