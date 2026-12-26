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

1. Confirm the target context and deployment repository. Pin the chart's source commit and the verified multi-architecture image digest together. Use the release commit even if later documentation commits are on main.
2. Render with target values, build the Kustomization, inspect changes including RBAC, and check admission where available. Keep private values and credentials out of evidence.
3. Commit the scoped GitOps change. Reconcile or observe Flux. Verify the intended Git source, applied revision, Helm chart and deployment rollout. Match the running image to the verified index or appropriate platform digest.
4. Check health, readiness, protected ingress, authenticated access, effective allowed and denied verbs, logs, restarts, retained storage and relevant scheduled jobs. Exercise the feature through the intended identity. Record actual data path results separately from readiness.
5. Clean up fixtures. Record the release, artifact hashes, GitOps commit, Helm revision, tested hardware, remaining gaps and recovery coordinates in [validation](../validation.md) and [qualification](../candidate-qualification.md). Refresh [HANDOFF.md](../../HANDOFF.md).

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

Revert the scoped GitOps change to the previous compatible chart, image, configuration and grants. Reconcile through Flux and repeat the deployment checks, including data integrity and address release where applicable. If a schema or data change prevents safe downgrade, keep promotion stopped and use the documented forward repair or tested restore procedure. Record the outcome.
