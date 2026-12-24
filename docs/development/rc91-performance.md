# RC91 background activity and Pi5 performance

The RC91 candidate uses the RC90 code plus its qualification notes as a baseline. This is a private ARM64 lab build. The Marketplace home screen, signed catalog, Kubernetes permissions and automatic upgrade policy are unchanged.

## What changed

- Longhorn shares task observations across the tray, task dialog and history. The server updates pending markers in the task transaction. The worker rebuilds the markers from task history when it starts. The update safety check continues to read the underlying history.
- Certificate progress requests use `view=issuance` to skip consumer discovery. The Consumers tab records its observation time. Material inspection, the default API response and retirement checks retain their own coverage.
- Global search uses loaded data immediately, waits 180 ms for typing to settle before searching across resource types and limits section searches to their data source. Saved resource links still need identity checks.
- Returning online schedules a full inventory refresh immediately. Ordinary event bursts retain the existing batching and throttling.

## Verification

`make verify-development` passed, including Go race and vet checks, API generation, charts, 78 web unit tests, 324 main browser cases, the certificate platform case and the developer preview case. All four existing browser performance budgets passed.

The browser fixture reproduced two initial Longhorn task reads on RC90 and one on RC91. The Apps fixture with no saved links opened search without fetching resource inventories and used one inventory read for the VM section. The certificate fixture refreshed issuance while leaving consumer discovery on demand. These are scoped checks. The Pi5 endurance journey does not drive Longhorn actions or issue certificates.

The 12 illustrated Marketplace Discover captures matched the RC90 files byte for byte at 390, 1440 and 2880 CSS pixels in light and dark themes, with both the signed and fallback catalog. The Apps and Marketplace icon containment checks passed.

## Deployment and recovery

Pi5 Helm revision 13 runs `17ec3e2d61b53a3a42cfee8203871043e5ab3a66` with private ARM64 digest `sha256:82679483969586fb3f47919a8b3f1c51f4ccf2a2c2ebae230c80597610f8f67d`. The server dry run matched all six resources after normalising version and image. HTTPS, protected requests, the bound volume, the catalog digest and the other six running pods matched the baseline.

For recovery, verify the Pi5 context, Helm history and volume before restoring revision 12. RC90 ignores the derived Longhorn markers. RC91 rebuilds them when its worker starts again. Confirm the previous image, TLS, sign-in, catalog and storage after recovery. No Kubelab promotion or public publication is part of this candidate.

## Comparison method

Use [RC90's accepted run](../candidate-qualification.md#15-rc90-recovery-and-efficiency) as the reference. The same Chrome runner exercises the dashboard, refresh, namespace and all-workload views, pagination, reconnection and Marketplace. It performs 20 cycles five minutes apart after ten idle minutes. The observer takes 241 readings at 30-second intervals and checks 25 health and anonymous inventory pairs. Times include browser automation. Peak working set includes the initial idle window. The active and recovery measurements start at minute ten.

### Isolated ARM64 inventory comparison

RC91 ran the same loopback fixture on Pi5 before the authenticated run. RC90 ran it after its endurance window. Both used separate test processes, two logical CPUs, the same synthetic inventory and no live Kubernetes traffic. Times cover successful responses.

| Scenario | RC90 p50 / p95 | RC91 p50 / p95 | Successful / throttled on each build | Upstream LISTs on each build |
| --- | ---: | ---: | ---: | ---: |
| 40 sequential requests | 3.62 / 5.98 ms | 3.49 / 5.84 ms | 40 / 0 | 320 |
| Five batches of eight matching requests | 4.71 / 10.12 ms | 4.61 / 8.32 ms | 40 / 0 | 40 |
| Three batches of 40 distinct namespaces | 51.44 / 85.99 ms | 53.59 / 85.27 ms | 96 / 24 | 768 |

Both builds accepted ordinary reads without throttling. The deliberate overload produced the expected eight HTTP 429 responses per batch. The ARM64 sign-out test rejected reuse of a logged-out session. This single comparison shows broadly similar inventory performance. It cannot establish the effect of browser polling changes.

## Two-hour Pi5 result

**Passed** on 24 December 2026 from 17:00:55 to 19:00:55 AEDT. Authenticated Chrome verified Apps reload and Marketplace navigation before the window. All 20 scheduled cycles passed including pagination. All 241 samples and 25 pairs of HTTPS probes passed. Health returned 200 and anonymous inventory returned 401. The same seven pods stayed ready, with no new restarts, alerts, OOM kills, lost leases or slow SQL. Peak CPU temperature was 49.6 °C and no throttling was recorded. The observer recorded no SD writes.

| Pi5 metric | RC90 | RC91 |
| --- | ---: | ---: |
| Browser step median | 79.5 ms | 69.5 ms |
| Browser step p95 | 1,430 ms | 1,482 ms |
| Reconnect median | 1,422.5 ms | 1,449.5 ms |
| Discover median | 32.5 ms | 44 ms |
| Successful API reads in scheduled checks | 561 | 574 |
| Health p95 | 17.8 ms | 16.9 ms |
| Console CPU mean | 0.676 mCPU | 0.661 mCPU |
| Working set mean | 16.98 MiB | 16.88 MiB |
| Working set peak | 45.09 MiB | 45.15 MiB |
| Peak from minute ten | 19.66 MiB | 19.26 MiB |
| Median working set change between hours | −0.81 MiB | +0.34 MiB |
| Final idle median | 14.18 MiB | 14.11 MiB |

The median browser step improved by 12.6%. Tail latency rose 3.6% and API reads rose 2.3%. Reconnection accounted for the slowest steps. Only the first RC91 cycle recovered in 73 ms. The runner waits for the next successful workload response after switching offline and back, without proving which event triggered that response. These two single runs do not establish a sustained improvement in reconnect or CPU. Keep both metrics under observation and instrument the event path before attributing the change.

### Reconnect follow-up

After the endurance run, an instrumented Chrome session repeated the same read-only journey twelve times at shorter intervals, with a listener on both connectivity events. In eleven trials Chrome reported online during dispatch of the offline event. The hook skipped the transition and the median time to the next workload response was 1,288 ms. In the other trial the offline event saw the offline state and recovery took 56 ms. A controlled browser fixture reproduced the missing immediate request with the queued events. Keep these short diagnostics separate from the endurance sample.
