# Phase 4 · Signed discovery

16 December 2026 · Platform and API · Host base `4ecabe2` · [Ledger](../app-marketplace.md#phase-ledger)

Catalog candidate remains `e93dcc3`. No production UI, stable root or real deployment. Fixtures use synthetic, ephemeral authorities. New OpenAPI GET routes and generated models expose read-only summaries, search, revision-bound paging and lazy detail. Every entry remains unavailable for install. Existing v1 inventory remains restricted to its administrative audience.

## Staging and rollback

Use the existing read-only repository and publisher policy mounts. Stage connected downloads or disconnected media outside the host. Do not give a publisher write access to a live mount. For each authorized repository put `applications/<repository>/root.json` and its base64 Ed25519 signature `root.json.sig` beside content-addressed shard and package objects in `blobs/sha256/<lowercase hex>` at the mount root. Write immutable blobs before switching roots. The [test publisher](../../../internal/catalog/discovery_test.go) demonstrates the exact signed format. List IDs ascending across shards with descending version triples. Sign exact root bytes. Never share test trust with installations.

The reader validates new roots on startup and demand, at most once per 30 seconds during requests. It performs no background network work. Invalid refreshes preserve previously trusted summaries. Unavailable details fail independently. Replacing policy requires registry reload. Persist a current minimum revision in external trust configuration across restarts. Withdraw a signer there even when offline. Remove the application mount and restart to disable this path while leaving prior inventory and releases intact.

## Verification

Initial direct API test returned unknown operation. Ran `python3 api/generate.py`, `make contracts`, `make framework` and `go test -race ./internal/catalog ./internal/app ./internal/modules ./sdk/marketplace/... ./cmd/deskapp`. Checked malformed and missing shards, signature and revision substitution, withdrawal, publisher collisions, concurrent readers, cancellation, cache eviction on withdrawal, altered packages and stale cursors. No dispatches. In bearer mode the existing caller identity check is needed before serving mounted data. No per-application cluster queries.

Cross-compiled the two test packages with `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -ldflags='-s -w'` and ran `-test.v -test.run 'TestDiscoveryScale|TestApplicationSearchScale'` separately on the identity-checked dedicated Pi 5. Verified executable checksums, temporary binaries removed and host Pod identity unchanged. Synthetic names, two publishers, three versions per app, long titles. No shared environment. All eight counts passed (20, 100, 256, 257, 500, 512, 513, 1,000).

| Pi 5 sample | Result |
| --- | --- |
| 1,000 apps, source verification, single-app refresh | 38.32 ms cold, 20.50 ms changed publisher |
| 100 mixed queries including JSON | 0.183 ms p95, maximum 19,313 bytes per default page |
| Process resident / high water before and after 1,000 test | 24,256 to 25,996 KiB resident, 27,280 to 28,592 KiB high water. Entire scale suite 0.551 user and 0.043 system seconds. |
| Full local HTTP handler using temporary mounted sources | 43.03 ms cold, 100 first pages at 1.31 ms p95 and 100 searches at 0.44 ms p95. First page 19,261 bytes. Zero upstream calls. |
| Chrome 159 on Mac over loopback SSH forwarding | 85 ms first navigation, 100 page fetches at 13.6 ms p95 and 100 searches at 8 ms p95 including JSON parsing. Temporary GET-only test listener. |

The browser sample uses the API directly. Phase 0 measured the old rendered screen with intercepted data, so these timings do not establish a UI speedup. The memory figures are test-process observations. Retest the release binary and final UI during qualification.

## Standards

Two findings on `4ecabe2...05573a7`. Removed restricted repository names from viewer warnings. Exercised bearer-mode rejection for both a failed identity query and an anonymous upstream identity on populated list and detail routes. Each returns 401.

## Spec

Three findings. Preserved distinct legacy version and architecture offers, reused unchanged search indexes and moved version history to lazy detail with typed bounds, defaults and visibility conditions. Confirmed failing mixed-source regressions before repair. Corrected head `ea7acc6` passed `go test -race ./internal/app ./internal/catalog ./internal/modules -run 'Discovery|ApplicationSearchScale|ScopedTrust'` and `make contracts`. Performance figures above were collected before removing version history from pages. Accept isolated read-only discovery for Phase 5. Trusted release installation remains disabled.
