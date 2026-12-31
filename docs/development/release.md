# Release and rollback

One coordinator owns publication and shared infrastructure changes within the authorized scope. Feature agents hand off reviewed commits and evidence. Documentation, agent or tooling updates can finish on a verified main commit without changing the deployed application.

## Delivery scope

Record the requested outcome before acting. A local commit, push to main,
version tag and image publication, GitHub Release, signed Marketplace
publication and lab promotion have separate effects. A single request may
authorize several. Carry forward applicable standing [lab test permissions](testing.md#project-lab-access).
An earlier RC's temporary exceptions apply only to that exercise.

During development, frequent candidates and explicitly scoped breaking
changes are acceptable. Identify affected consumers, stored data, migration
and recovery steps. Preserve unrelated workloads and installed application
versions. A console rollout leaves automatic application upgrades disabled.

## 1. Prepare the candidate

- Record the reviewed commit and [test results](testing.md). Resolve blocking findings or narrow the documented support claim. Verify the working tree and inspect the exact diff from the previous candidate.
- Align the OpenAPI version, chart version and appVersion, web package and lockfile. Run the combined suite and inspect native CI for that SHA. Check dependency and permission changes, migration order and the limits of downgrade.
- Capture the previous GitOps revision, chart commit, image digest, effective permissions, retained volumes and relevant workload identities. Plan recovery for persistent changes before rollout.
- For a routine candidate, qualify a private build on Pi5 first. Follow the [authenticated checks and endurance schedule](testing.md#authenticated-workflow-checks) and compare with the last qualified build. Verify native AMD64 separately for mixed-architecture claims. Record the exact tested SHA and any differences from the release source. Requalify affected behavior if it changes.
- When publication is authorized, use a new version tag pointing to the reviewed commit. Pushing a version tag triggers the [publication workflow](../../.github/workflows/verify.yml), including GHCR publication. Never move an existing release tag. A failed workflow may have already published an image.

## 2. Verify before promotion

Use an authenticated GitHub CLI with attestation support, Git, jq, Helm, Docker Buildx, Python and registry read access. Fetch the intended tag. Supply the full independently reviewed SHA and the numeric **tag workflow** run ID. The following command only reads remote state and downloads evidence to a new temporary directory.

```sh
scripts/development/verify-candidate.sh "$REPO" "$TAG" "$REVIEWED_SHA" "$RUN_ID"
```

The helper checks the local tag, workflow event, revision and successful contract, native and publication jobs. It downloads the chart, values, both offline archives, the four developer kits from RC38 onward and the workflow report. The [release verifier](../../scripts/verify_release.py) checks provenance against the repository, signing workflow, tag and commit, renders the chart, checks the OCI index and validates offline metadata. Independent results must match the workflow report. Preserve the evidence before temporary files or GitHub artifacts expire.

For an authorized GitHub release, attach all verified files named in local.json and include known limitations. Verify each developer archive against its target OS, architecture and source revision. Run a starter outside the checkout. Mark candidates as prereleases. Check the hosted file names and digests afterwards.

```sh
scripts/development/verify-candidate.sh "$REPO" "$TAG" "$REVIEWED_SHA" "$RUN_ID" --published
```

If workflow downloads have expired, use the retained evidence and verify downloaded release files with the underlying verifier. Identify any missing evidence. Stop promotion on mismatches. A successful check verifies provenance and packaging. Application behaviour needs separate qualification.

## 3. Deploy through Flux

Use this path for Kubelab. For a standalone Pi5 deployment, use its existing
Helm ownership, compare the rendered resources with the last verified revision
and retain the previous values and data claim. After either rollout repeat
the live health, sign-in, application and Marketplace checks against the
published digest. Use [target-specific precautions](lab-environments.md).

### Stage the artifact

1. Confirm installation identity, health, current Helm history, GitOps revision, retained claim, effective grants, image and working rollback pair. Check that the installed HelmRelease v2 supports `spec.chartRef.kind: HelmChart`. Keep the prior source available. For the first migration retain the old GitRepository and the original embedded chart spec.
2. In the separate Kubelab repository, copy the release pair under `clusters/k3s-radxa-cluster/apps/cluster-desk/releases/`. Name both objects `cluster-desk-<first 12 lowercase commit characters>`. Pin the GitRepository to the full reviewed commit and point its HelmChart at `./deploy/chart` with `reconcileStrategy: Revision`. Add the file to the Kustomization. Refuse a name collision or an edit to a previously staged pair.
3. Render and diff against the serving revision. Only the two new sources may appear. Publish this staging commit separately when authorized. Wait for Flux to reconcile the expected GitOps revision and both new objects to become Ready at their current generations. Verify the serving Helm revision and Pod template stayed unchanged. Never squash the staging and switch commits or push both at once.

### Verify before switching

Prepare a separate change to the HelmRelease. Replace `spec.chart` with `spec.chartRef` of kind `HelmChart` and the exact prepared name. Set the verified image repository and index digest in the same edit. Preserve explicit release name, target and storage namespaces, values, grants, claim, post-rendering and drift detection. The gate accepts only this local target with inline values. It rejects remote kubeConfig and valuesFrom overrides. Compare rendered manifests and run strict server-side dry runs against the confirmed context. Stop if post-rendering alters the intended image or permissions.

Use the retained directory printed by `verify-candidate.sh` as `EVIDENCE`. Set `APP_DIR` to the proposed Kubelab application directory and `CONTEXT` to the confirmed context. Run from the Cluster Desk root with yq v4. Keep the private temporary file outside both repositories.

```sh
(
  set -euo pipefail
  umask 077
  candidate=$(mktemp)
  trap 'rm -f "$candidate"' EXIT
  kubectl kustomize "$APP_DIR" |
    yq -o=json 'select(.kind == "HelmRelease" and .metadata.name == "cluster-desk")' > "$candidate"
  uv run --managed-python python -B scripts/development/verify_flux_pair.py \
    --context "$CONTEXT" --evidence "$EVIDENCE" --release "$candidate"
)
```

The [read-only check](../../scripts/development/verify_flux_pair.py) requires access to the two staged objects and the source-controller Service proxy in flux-system. It verifies current readiness, exact source commit, selected chart and image, controller digest and packaged files against the verified distribution. Flux adds a commit suffix to the chart version. No other file differences are accepted. Recheck immediately before the switch after any restart or change. If evidence is unavailable, the artifact is stale or access fails, keep the serving pair and investigate. The check does not validate arbitrary post-render patches or authorize promotion.

If the Service proxy is unavailable, use a temporary loopback forward to the same controller. Check the pinned context and namespace first. In a separate terminal run `kubectl --context "$CONTEXT" -n flux-system port-forward --address 127.0.0.1 service/source-controller 18081:80`. Set `COMMIT` and `VERSION` from the reviewed release, with no leading v. Inside the subshell above, fetch the exact package before running the checker.

```sh
short=$(printf '%.12s' "$COMMIT")
artifact=$(mktemp)
trap 'rm -f "$candidate" "$artifact"' EXIT
curl --noproxy '*' --fail --silent --show-error --max-time 20 --max-filesize 8388608 \
  "http://127.0.0.1:18081/helmchart/cluster-desk/cluster-desk-$short/cluster-desk-$VERSION+$short.tgz" \
  -o "$artifact"
```

Add `--artifact "$artifact"` to the verification command and close the port-forward after use. This replaces only the archive download. The checker still reads the live sources, verifies their generation and compares the downloaded bytes with the current digest and the reviewed files. Fetch a fresh archive on every check. Stop on any mismatch.

### Switch and observe

1. Publish only the scoped HelmRelease change when authorized. Confirm the intended Git revision and application Kustomizations, the observed HelmRelease generation and Ready condition, and the image on the actual worker. Reconcile twice. Inspect **all** Helm history entries since preflight, including failed revisions, each revision’s rendered Deployment template and all new ReplicaSets. Require one successful version upgrade and no mixed pair. A reference-only migration can leave the Helm revision unchanged.
2. Check health, readiness, protected ingress, authenticated access, allowed and denied verbs, logs, restarts, retained storage identity and scheduled jobs. Exercise the feature through the intended identity.
3. Clean up fixtures. Record artifact hashes, GitOps commit, Helm revision, tested hardware, remaining gaps and recovery coordinates in [validation](../validation.md) and [qualification](../candidate-qualification.md). Refresh [HANDOFF.md](../../HANDOFF.md).

## 4. Recover

Stop promotion on readiness failure, broken supported workflows, unexpected permission expansion, data loss or mismatched artifacts. Preserve redacted events, revisions and the failure timeline.

On a confirmed performance regression, stop the test and restore the last
verified build within the authorized scope. Verify the chart and image
together. Flux can apply an intermediate combination, as documented for
[RC98](../validation.md#15-rc98-mixed-architecture-qualification). Check
the actual pair before selecting a recovery revision. For standalone Helm,
verify the previous image is still accessible and the retained state can be
read before restoring the compatible revision.

Identify active routes, jobs, schema changes and data created since the previous version. Secure unintended exposure first. Coordinate any destructive recovery separately. Reverting the console alone leaves Kubernetes resources and their controllers running.

Before switching, remove only a failed staged pair through Git if necessary. After switching, confirm availability of the previous source and revert the HelmRelease change through Git to restore the previous chart reference, image, configuration and grants together. Leave the staged pair available until recovery is verified. Reconcile through Flux and repeat the deployment checks, including data integrity and address release where applicable. If a schema or data change prevents safe downgrade, keep promotion stopped and use the documented forward repair or tested restore procedure. Record the outcome.
