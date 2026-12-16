# Phase 3 · Public candidate repository

16 December 2026 · Catalog lead · Host base and kit handoff `d3df99a`, clean kit `ba97a47` · [Ledger](../app-marketplace.md#phase-ledger)

[Public catalog](https://github.com/zoom-jaredallen/cluster-desk-apps) created with the project owner's explicit authorization to push candidate files only. Catalog base `2591b83`, reviewed `99c1951`, [accepted candidate commit](https://github.com/zoom-jaredallen/cluster-desk-apps/commit/e93dcc3af3dbeed0a8af3c683b74a33639f95812). No host publication, release, signing authority, credentials, live changes or UI work. The [source checksums](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/e93dcc3af3dbeed0a8af3c683b74a33639f95812/candidates.lock) identify review inputs only. A published and independently trusted developer kit, platform approval, protected release environment, licensing and native qualification are still needed before promotion. Stable is empty.

## Standards

The inventory check initially failed on the empty checkout. Independent pre-publication review identified stale Jellyfin transport facts in both other pilot scenarios. Corrected TCP 7575 and 32400, added transport consistency and exact reason checks. Rebuilt the development CLI from a clean detached checkout using Go 1.26.4, CGO disabled and trimpath. The catalog enforces clean development binary digests. A mismatched binary failed. Confirmed no secrets or chart archives in Git. Enabled private vulnerability reporting. Verified protected main with required candidates check, fresh code owner review, last push approval, admin enforcement and conversation resolution. [Read-only CI passed](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/49768245305).

## Spec

A second reviewer flagged missing transport proof and the unpublished kit. Downloaded each chart over HTTPS and compared SHA-256 with the reviewed pin. Retrieved Homarr's OCI manifest by digest and verified its chart layer was identical to the HTTPS archive. Checked both Linux platform digests for each pilot image. The Phase 2 real-chart test rejects an altered archive. Independently cloned the public catalog, ran `python3 -I scripts/candidates.py --output out` and `python3 scripts/rehearse.py --kit /trusted/kit`. A second reviewer repeated from a fresh public clone with and without the kit. Reproduced all three hashes, detected package and layer corruption, rejected wrong signer and below-floor revision, rotated from A to B and restored original content at revision three. Disposable OpenSSL 3 Ed25519 keys existed only in the local exercise. No production trust. Separately packaged the public Jellyfin fixture with the verified archive. SHA-256 `d363a2625ac81bf1d3546a6b532e61e3d7f03e4f29987d706c2a31bfefa7d93e` differs from the starter because its documentation differs.

**Decision.** Independent candidate verification passed. Proceed to isolated discovery using test authorities only. Public CI verifies deterministic source bundles. A released validator remains an outstanding promotion control. No signer or stable endpoint is configured. Withdraw unsafe candidates by reviewed change and maintain the prior revision floor.

## Personal project decision

On 16 December the owner waived backup and non-author approval requirements and authorized publishing [the host feature branch](https://github.com/zoom-jaredallen/cluster-desk/tree/codex/app-marketplace) for review without a release. Removed the mandatory review rule, preserving required automated checks and protection against deletion and force pushes. This supersedes the initial protection settings above.
