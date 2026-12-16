# Private K3s installation qualification

17 December 2026 · Host integration · Restricted pilot · [Phase 6](phase-06.md)

## Decision

The server checks an operator-signed, reproducible render and its exact controller inputs on review and on confirmation. Helm runs in disposable containers on a review workstation. No shell, container socket, renderer endpoint or additional Kubernetes credential is available to the web application. The server uses the existing caller transport and Go SDKs. No new Go module is required.

The opt-in applies only to first installs through the K3s Helm controller, using private ClusterIP access, a dedicated tokenless account, one Deployment or StatefulSet and existing claims. The installer Job has a broad role. The application account has no Kubernetes permission grant. Keep the signer outside the publisher and host. Never enable this path on a target where another principal can change controller inputs or override HelmChartConfig after review. Flux, Git, shared controller changes, upgrades and removal have separate gates.

## Evidence to prepare

1. Start with the administrator-approved [planning inputs](phase-05.md). Use a trusted root revision, exact package, locked Helm archive, reviewed template and fresh namespace and claim UIDs. Keep the release and Helm storage namespace identical to the approved target. First install means revision 1. Check the complete chart, enabled dependencies and branches. Reject active lookup, random or time-dependent output, install hooks, CRDs, mutable image downloads and implicit value sources. Review inactive branches again on any values change.
2. Collect the server version and both aggregated discovery lists using the same identity as the installation. Request `application/json;g=apidiscovery.k8s.io;v=v2;as=APIGroupDiscoveryList` on `/api` and `/apis`. Require current discovery for every version. Include a line for each group/version and each group/version/response-kind, omitting the empty core group prefix. The [server](../../../internal/app/application_qualification.go) sorts, deduplicates and hashes these lines as a canonical JSON array. Never use a partial list. Helm has built-in capabilities too. Review capability-sensitive branches against the controller.
3. Build a local scratch image containing only `/helm` from the independently checked [Helm 3.19.0 distribution](https://github.com/helm/helm/releases/tag/v3.19.0). Pin the local image ID. The Linux ARM64 release archive SHA-256 used for the pilot was `440cf7add0aee27ebc93fada965523c1dc2e0ab340d4348da2215737fc0d76ad`. Review the exact installer image digest and effective Helm build separately. The workstation must allow the container daemon to read the private temporary input directory. Use a private parent with mode 0700. No credentials, Secret data or untrusted entry point.
4. Use the exact planner values JSON, including its byte representation. The [isolated renderer](../../../scripts/marketplace/render.py) runs twice with no network, a read-only filesystem, one CPU, 192 MiB memory, 32 processes and a 30-second timeout per render. Each run receives just the archive and values. It rejects different bytes, missing output, values above 64 KiB, charts above 512 KiB and renders above 4 MiB. This is a resource ceiling. Peak resident memory on the controller remains unmeasured.

```sh
umask 077
python3 scripts/marketplace/render.py --renderer "$IMAGE_ID" --archive "$CHART_DIGEST" \
  --chart chart.tgz --values values.json --capabilities capabilities.txt \
  --kubernetes "$K3S_VERSION" --namespace "$NS" --release "$RELEASE" \
  --output render.yaml > evidence.json
python3 scripts/marketplace/prepare.py --grant approval.json --evidence evidence.json \
  --render render.yaml --chart chart.tgz --installer "$KLIPPER_IMAGE" \
  --root "$ROOT_DIGEST" --revision "$ROOT_REVISION" --output unsigned
```

5. Independently verify the exact target render, permissions and effects, the chart ConfigMap and controller values in an isolated trial. Rehearse startup, application task, failure, recovery and retained claims on each supported architecture. A prepared request is unsigned. It does not establish that those checks ran. The operator signs the exact `<stem>.qualification.json` bytes with a dedicated Ed25519 key after review. Store the raw 64-byte detached signature in `<stem>.qualification.sig`. The key attests to this single reviewed target and input set. It cannot grant general catalog eligibility. Never sign by default in CI.
6. Mount those files and the matching `<stem>.json`, `<stem>.tgz` and `<stem>.yaml` files in the operator-owned read-only `CLUSTERDESK_APPLICATION_POLICY_DIR`. The public key is a separate 64-character hexadecimal `CLUSTERDESK_APPLICATION_QUALIFICATION_KEY` server setting. The feature ships disabled. No private key belongs on the server. Use persistent local operation storage and a unique cluster identity. Do not share the journal between servers. Leave disabled without independent qualification.

## Enforcement and recovery

The server refreshes the source, checks caller scope, the approval deadline and bindings, recomputes typed values and checks capability, archive and render digests against the signed record. It uses [Kubernetes dry runs](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run) with strict validation for each reviewed child and the exact HelmChart. These require create authorization as the caller. Admission under the controller's identity can differ. A review is valid for at most five minutes. A failed preflight has no durable dispatch. On an uncertain response, use the original operation and observe it before taking further action.

The accepted operation stores resource fingerprints, the archive digest and claim identities. It verifies the staged chart ConfigMap owner and decoded bytes, HelmChart settings, absence of overrides, bound claims, workload and endpoint ownership. Deployment targets require the Pod and ReplicaSet chain. StatefulSets require the reviewed ordinal and revision. Observation requires the corresponding scoped get permissions, including ConfigMaps, Pods and ReplicaSets. The observer never reads Helm storage Secrets. A healthy endpoint still needs an application-level task.

To stop new submissions, withdraw the signed files or unset the verification key and restart the server. Keep the journal and scoped observation available. A lost journal or a replacement host requires reconciliation before enabling new installs. Never force-delete volumes, remove a shared controller or resubmit a timed-out operation as a new install.

## Verification

Run `python3 -B -m unittest discover -s scripts/marketplace` and `go test ./internal/app -run 'Test(InstallationQualification|QualifiedInstallation|ApplicationAdmission|ControllerArchive|ApplicationConfirmation)'`. The [opt-in fixture](../../../internal/app/application_install_live_test.go) uses disposable trust and candidate bytes. Provide the reviewed profile, snapshot digest in `DESK_INSTALL_TEST_CAPABILITIES` the reviewed renderer image digest in `DESK_INSTALL_TEST_RENDERER` and exact values digest in `DESK_INSTALL_TEST_VALUES` in addition to the isolated Phase 6 setup. The test mounts the pinned package under a disposable publisher root, verifies it through discovery and uses the same directory for update comparison. Publisher and installation keys are separate. The fixture still needs independently verified release authority, controller assessment and exact destination evidence for production.
