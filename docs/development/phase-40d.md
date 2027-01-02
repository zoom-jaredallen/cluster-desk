# Phase 40D · Cold workload navigation and idle reclamation

## Plan and decision rules

Keep the [Phase 40C](phase-40c.md) validators and bounded scratch storage.
Profile the six watch bootstraps, stream setup, list decoding and connection
reuse before optimising. Preserve caller scope, cancellation, freshness,
complete lists, warning handling, timeouts, authentication and HTTP/1.1
WebSocket upgrades. Avoid storing responses or credentials.

- Compare RC103 (`cc02aac`) to one candidate with explicit reclamation
  disabled and enabled. Keep compiler, sources and image filesystem identical
  between modes. Only the environment switch may differ. Test probes privately
  first, then run two ordinary three-way comparisons in opposite mode order.
- Require the [two-hour gate](testing.md#two-hour-endurance) for each run,
  at least 1 MiB lower final idle working set in each ordinary comparison,
  about 0.70 MiB live heap savings and at least 20% lower scoped, all-namespace
  and reconnect allocations against RC103. Check paging separately.
- Compare initial and active working set, faults, CPU, request counts, first
  use, median and p95. Flag adverse movements. Keep forced collection off
  unless it saves another 1 MiB in both ordinary comparisons without a
  material performance cost. Separate probe evidence from ordinary windows.
- Run local regression, race, transport and browser checks and native CI
  where authorised. Restrict live changes to the dedicated Pi5. Verify image,
  identities, health, permissions and PVC before each switch. Stop on drift,
  verify saved Helm history, restore RC103 from revision 70 or the verified
  intervening restoration, then remove only the trial resources.

## Transport decision

The Phase 40C client used a custom dialer and TLS configuration. In the
local test it negotiated HTTP/1.1 even when the server supported HTTP/2.
Enable HTTP/2 negotiation only on the in-cluster client. Retain HTTP/1.1
fallback. Use separate ALPN settings for the console WebSocket upgrade,
leaving storage providers, Unix proxy and per-request credentials alone.
The default server leaves collection to Go. The private comparison image
sets `CLUSTERDESK_IDLE_RECLAIM=1` to opt into the existing one-shot policy.
No new chart option or API endpoint is required.

Use the [private probe installer](../../scripts/endurance/_phase40d/instrument.py)
only in a disposable worktree. It extends Phase 40C with numeric transport
records during the post-window replay. Each P40D record contains start
milliseconds, stage (1 SDK, 2 watch bootstrap, 3 stream), status, HTTP major
version, automatic decompression flag, connection reuse flag and microseconds
until response headers or failure. These include optional resource discovery.
They do not expose request paths, identities or response data.
