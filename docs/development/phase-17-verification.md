# Phase 17 · Web delivery, networking and VM placement

31 December 2026 AEDT · [Criteria](rc101-review/roadmap.md#phase-17) · [Score ledger](refactoring-to-nine.md)

The local candidate is `ade6392` with Phase 16 as the parent. No REST, permission, chart or data migration. Neither lab runs these changes.

## Cold delivery

The [build helper](../../web/scripts/compression.mjs) compares ordinary gzip with one deterministic Zopfli iteration on scripts at least 256 KiB. Keep the smaller output and verify the original bytes. The production browser loads no new dependency. The build dependency is pinned in the lockfile and registered in [Clients](clients.md). The application script alone shrank from 128,700 to 124,118 bytes in the compression trial. One iteration cost about 369 ms on the test Mac. Three iterations saved just 124 more bytes and five saved a further 41.

| Cold view | Phase 16 gzip bytes | Final bytes | Requests in both | Target |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,648 | 144,361 | 6 | 148,500 |
| Fallback Marketplace | 167,987 | 163,709 | 15 | 205,000 |
| Signed Marketplace | 176,084 | 171,808 | 21 | 215,000 |
| Installed Marketplace | 184,489 | 180,213 | 24 | 225,000 |
| Virtual machines | 249,877 | 246,209 | 26 | 247,500 |
| Certificates | 204,517 | 200,230 | 9 | 202,950 |

Nine alternating Chromium pairs exercised first Search and Favourites interactions from a fresh offline dashboard. Against the parent, the compression-only trial changed Search median / nearest-rank p95 from 13.8 / 15 to 13.5 / 14.2 ms. Favourites changed from 11.2 / 18 to 11.3 / 17.7 ms. No extra API calls or errors. Nine samples make p95 the maximum. The earlier deferred-import trial increased Search and Favourites medians to 317.4 and 317.5 ms. It was discarded. Keep first actions synchronous. Measure final route changes separately from this timing trial.

## Networking

The [typed definitions](../../web/src/networking-routes.tsx) bind access, detail, refresh, scope, Back behavior and lazy screens. The [fixtures](../../web/tests/offline/networking-routes.suite.mjs) produced five matching parent and candidate traces with 28 GETs, zero inventory reads and zero writes. These covered same-name resources across namespaces, keyboard refresh, Back, denied bookmarks and a lost session. Failed chunks and reconnect recovered. A disposable change reassigned Ingress refresh from shell to screen in one route definition, with zero shell edits. The duplicate shell refresh control disappeared at five widths in both themes. The trial was discarded.

Console complexity fell from 440 to 417. useConsoleNavigation measured 47. The shell still owns other features. Chromium passed 47 focused cases. Chromium and Firefox each passed all ten light and dark checks at 320, 390, 720, 1440 and 5120 CSS pixels, including keyboard refresh. The full browser suite uses Chromium. At 1440 pixels with an additional 200% CSS zoom on the body, both parent and candidate extended to 1570 pixels. A 720-pixel viewport passed. Track the CSS zoom case separately. No manual screen reader session was conducted.

## VM placement

The [decision functions](../../web/src/vm-placement.ts) take the current disk identities, topology, node observations, type and selection. A confirmed host disappearing during review reproduced a stale submission path before the fix. The candidate invalidates the selection. A host listed under contradictory architectures is no longer suggested. The existing admission and expected UID checks remain. CreateVM fell from 144 to 91. The largest new pure helper measured 24 and the existing submit function measured 34.

Three pure cases, 12 focused Chromium cases and 16 combined Firefox networking and VM cases passed. Tests use simulated AMD64 and ARM64 hosts and check blocked as well as accepted payloads, disk replacement and revoked access. No VM was created on a live node. Marketplace Discover remains unchanged.

## Recovery

Revert compression and the build-only dependency together. Restore each networking caller with its refresh and mounting rules. Revert VM placement extraction with the form and media selector, retaining stale identity protection. Repeat the offline traces, cold-route checks and review fixtures. Never automatically retry a create.

## Combined verification

`make verify-development`, `make performance-local` and the quality baseline passed. Chromium passed 661 scenarios, plus separate certificate platform and developer checks, 136 web unit cases, seven fixture checks and four SDK cases. Go race and vet passed. The root coverage run passed 1,120 top-level tests, skipped ten opt-in cases and covered 73.61% of statements. MCP passed 12 tests and updater passed three. The static review found no new duplicate fingerprints, new complex functions, increased high-scoring functions or runtime cycles. Root Go still has 122 functions above 50 cognitive points. The web still has 46 functions above 50. These constraints remain in the [refactoring plan](refactoring-to-nine.md).
