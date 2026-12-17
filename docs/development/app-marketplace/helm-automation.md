# Automated Helm checks and private lab delivery

[Marketplace plan](../app-marketplace.md#automated-helm-qualification-and-private-delivery) · [Daily checks](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/workflows/helm-watch.yml) · [Consumer](../../../scripts/marketplace/private_watch.py)

## What runs

The public catalog checks all 12 candidate sources daily at 02:17 UTC. It also accepts a manual scan or a rehearsal. A current source means the pinned release still matches the upstream bytes. It says nothing about whether the application has a working profile. Plex remains pending, Homarr remains outside the packaged catalog and Seerr remains blocked on Pi5.

The private macOS LaunchAgent polls every three hours while the owner is logged in. It reads only the latest scheduled result. It never downloads executable code from a run. It requires the reviewed catalog commit on main, a successful first attempt less than 30 hours old and two matching native jobs for the exact candidate. The proof covers the template, chart versions, both archives, reviewed package, lock, values, normalized render, controller and run mode. Dispatch, rehearsal, stale evidence, failed jobs, partial runs and a changed commit cannot sign a new offer. The job summary reports feed failures individually. A green discovery job alone conveys no authority.

The initial allowlist covers the existing K3s profiles of Headlamp, Jellyfin and Stirling PDF. Both labs use K3s for these profiles. A Flux profile needs its own controller exercise before admission to automation. The existing Seerr Flux proof is preserved. No chart test has access to a lab key or kubeconfig.

| Input | Automatic decision |
| --- | --- |
| Same pinned chart and bytes | No change |
| New stable patch or minor, with only the chart version changed | Run the native matrix, then repeat the comparison privately |
| Changed application version, dependencies, defaults, files, images or permissions | Hold for a new profile and security review |
| Missing or republished pin, changed identity, ambiguous version, major release or unsupported controller | Hold and retain the last good offer |
| 12 retained versions, full ConfigMap, host drift or unfinished local revision | Stop before another rollout and inspect the retained state |

This deliberately narrow first policy rejects even documentation and annotation changes inside the archive. For HTTPS the monitor checks the reviewed origin and index digest. For GHCR it checks the OCI manifest and chart layer. The existing image indexes and both platform digests must remain locked. New upstream application images need separate qualification. The native workers use disposable K3s clusters, the pinned installer, private services and empty test claims. They check the Headlamp page, Jellyfin public server information or Stirling PDF status, restart, upgrade, return to the prior chart, verify a retained marker on writable claims, and remove the fixture. These probes do not exercise logged-in workflows.

## Private delivery

1. The signer independently downloads both archives, repeats rendering and packs twice with the reviewed developer kit. Only the chart label may change in the exact target render. The application and installer effects must match. The previous offer remains selectable. Marketplace package versions increment separately from upstream chart versions.
2. Verify the signed root, cards, prior package membership and every target signature. Keep the evidence keyed by the qualification fields other than root digest and revision. Reissue the root-bound v1 envelope without changing any unrelated grant. Reuse the exact namespace, UIDs, claim identities, values, renderer, controller and expiry. An unrelated edit cannot create a grant.
3. The host-specific verifier runs the real Marketplace plan and review handlers against an isolated journal and the target service account. It checks all 11 offers and never submits a confirmation. The host's admission probes use server dry runs. Existing workload conflicts or a changed capability snapshot can stop the whole target.
4. Kubelab has a second, independent archive allowlist. Stage an immutable parameters ConfigMap, preserving all previous bytes. A single-file GitOps change adds a namespace-specific exact archive alternative to the full spec check. The installer, values, identity checks and deny behavior stay fixed. Wait for Flux, verify live inputs and repeat the consumer test. A failed review requests restoration of the prior policy in Git. Only then can a successful review advance the separate host mount change. No data or signing keys go into Git.
5. Stage the immutable catalog and grants as a pair. Pi5 uses its existing host chart and Helm rollback on failure. Kubelab updates only the post-rendered host mounts through GitOps. Compare the source and live generation again, verify the resulting mounts and repeat the reviews. A new local pointer is written only after success. Neither path upgrades installed apps. Stable publishing and automatic application upgrades are excluded by policy and have no executor here.

## Operation and recovery

The private directory is `~/.config/cluster-desk/helm-watch`. Keep it owner-only. The separately provisioned keys stay in the existing private lab directory. The checker requires the logged-in user's GitHub CLI access, pinned Helm and deskapp binaries, Docker with the reviewed local renderer, Git access to private Kubelab, its explicit kubeconfig and the host-key and namespace-UID checked Pi5 SSH wrapper. The private virtual environment uses Python 3.14, PyYAML 6.0.3 and cryptography 51.0.1. Set TMPDIR to the shared private tmp subdirectory for Colima.

Inspect `checks.log`, `errors.log` and each lab's `current` pointer. Every staged revision has the input maps, mount projection, intent files and run evidence. A pending number above current blocks further publication. For a host change, review the exact image, host chart or GitOps manifest, policy, mounts and controller snapshot. Keep the Pi5 host archive and helm-revision file paired. A stock host chart does not contain the private mounts. Check the trust, catalog and grants volumes after each host rollout. Build the verifier from the corresponding clean host source with web assets, copying [consumer_test.go.txt](../../../scripts/marketplace/consumer_test.go.txt) into internal/app as labroute_test.go in a disposable source copy. Run `go test -c -o "$HOME/.config/cluster-desk/helm-watch/$lab/route" ./internal/app`. Recheck the current signed baseline before resuming. A new catalog commit requires reviewing the workflow and frozen source, replacing the local catalog export and updating the revision pin together. Never follow an arbitrary workflow revision.

Use the following commands from the host checkout for status, suspension and resumption. Only install the agent after provisioning the reviewed private directory.

```sh
label=local.clusterdesk.helm-watch
launchctl print "gui/$(id -u)/$label"
launchctl bootout "gui/$(id -u)/$label"
launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/$label.plist"
```

If delivery stalls, suspend the consumer and check GitOps reconciliation, both immutable maps and the live host image before retrying. Compare the last good and staged directories. Restore the previous paired mount references through their owner if the host has not advanced its replay floor. Otherwise sign the known-good content at a higher revision. Restore the prior admission binding only after reverting the corresponding offer. Preserve prior evidence, workload volumes and installation history. Never clear a pending pointer or replay a lower signed revision to force a retry.

## Evidence on 17 December 2026

- [Catalog revision cc134bc](https://github.com/zoom-jaredallen/cluster-desk-apps/commit/cc134bc76133bbb49f81d17b8fc02dcce120dc94) passed the [existing candidate gate](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50018691269). The [regular scan](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50021039387) found 11 current releases and held Renovate 47.35.1 against 47.31.1. No pilot needed promotion.
- [All six native jobs](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50018690570) passed using repacked current charts to force a controller revision. No new upstream release was qualified by this rehearsal.
- The RC67 Pi5 and Kubelab baselines passed nine and ten plan and review checks respectively. Pi5 revision 36 had lost all three Marketplace mounts. Its API inventory gained 39 entries. Repeating all nine renders twice gave byte-identical results, so the signer refreshed only the capability fingerprint in each proof. Revision 37 restored the three mounts with identical Helm values. The running pod was ready with zero restarts. Temporary keys and simulated chart versions produced three successive paired revisions per target. Pi5 passed staged consumer checks. Kubelab correctly denied the synthetic archives under its original admission pins. Its API accepted the three proposed policy and ConfigMap changes in server dry runs. The live binding was left intact.
- The LaunchAgent started and exited successfully with no scheduled result. The first eligible scheduled update still needs observation through actual signing, GitOps admission reconciliation and both host mount switches. Neither an admission dry run nor a rehearsal proves that rollout.
