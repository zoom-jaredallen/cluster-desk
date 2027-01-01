# Private Pi5 runtime diagnostics

See the [protocol, results and recovery](../../../docs/development/phase-40b-runtime.md).
This directory is ignored by normal Go package discovery. Never include the
probe in a shipped command. It logs only counters and fixed numeric categories.
It has no network listener. Use the same Go version and identical probe in two
isolated checkouts. Copy only probe.go into cmd/clusterdesk. Record the exact
local commits and image digests independently.

On each authorized deployment, preserve the standard observer and browser
schedule. Filter only the lines beginning with P40B and a space into a private
file named `ticks` after the verified window and before profiling. Each row
contains event, Unix milliseconds and the 16 numeric counters in the order in
probe.go. Keep the initial start line and 15-second ticks. No SIGUSR1 is
permitted during the window.

For an isolated replay first check the deployment, exact Pod, container and
binary identities. Use the private process handle to send SIGUSR1 only to the
instrumented process. At each boundary allow the UI to settle (650 ms in
this study). Append the step name to `replay/sites` followed by the four
numeric probe lines before, collected, sites and done. Wait for completion
before the next action. Skip periodic tick lines in this file. See STEPS in
analyse.py for the order. Sign-in includes the landing page, and the final
step returns to Discover. Site pairs are sampled cumulative allocation and
in-use bytes per owner in the order in SITES. Do not store raw application
logs, credentials or user data. Signal-driven collection is intrusive.

Run the independent endurance gate first. Store its accepted JSON output as
`window/verdict.json`. From the repository root run the following commands.

```sh
uv run --managed-python python -B -m unittest discover -s scripts/endurance/_phase40b
uv run --managed-python python -B scripts/endurance/_phase40b/analyse.py "$RUN"
```

The analyser rejects missing data, malformed counters, forced collections
during a window and incomplete or reordered replay checkpoints. Its summaries
are diagnostic only. Follow the project release runbook for recovery.
