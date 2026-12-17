# Private installation qualification on K3s and Flux

17 December 2026 · Host integration · Restricted pilot · [Phase 6](phase-06.md)

## Decision

The server checks an operator-signed, reproducible render and its exact controller inputs on review and on confirmation. Helm runs in disposable containers on a review workstation. No shell, container socket, renderer endpoint or additional Kubernetes credential is available to the web application. The server uses the existing caller transport and Go SDKs. No new Go module is required.

The opt-in applies only to first installs through the K3s Helm controller or a reviewed direct Flux HelmRelease, using a dedicated tokenless account. A serving profile has one Deployment or StatefulSet and a private ClusterIP. The reviewed K3s broker profile also has a headless discovery Service. The K3s path also accepts a suspended CronJob without a Service. The K3s installer Job uses cluster-admin. Flux uses a separate, restricted installer account. The application account has no Kubernetes permission grant. Keep the signer outside the publisher and host. Never enable this path on a target where another principal can change controller inputs or override HelmChartConfig after review. Git, shared controller changes, upgrades and removal have separate gates. A direct HelmRelease requires a target outside Git reconciliation.

## Evidence to prepare

1. Start with the administrator-approved [planning inputs](phase-05.md). Use a trusted root revision, exact package, locked Helm archive, reviewed template and fresh namespace and claim UIDs. Keep the release and Helm storage namespace identical to the approved target. First install means revision 1. Check the complete chart, enabled dependencies and branches. Reject active lookup, random or time-dependent output, install hooks, CRDs, mutable image downloads and implicit value sources. Review inactive branches again on any values change.
2. Collect the server version and both aggregated discovery lists using the same identity as the installation. Request `application/json;g=apidiscovery.k8s.io;v=v2;as=APIGroupDiscoveryList` on `/api` and `/apis`. Require current discovery for every version. An empty current `custom.metrics.k8s.io/v1beta1` group requires a second discovery read at `/apis/custom.metrics.k8s.io/v1beta1`. Require a matching, nonempty APIResourceList of MetricValueList resources. Reject stale discovery. Include a line for each group/version and each group/version/response-kind, omitting the empty core group prefix. The [server](../../../internal/app/application_qualification.go) sorts, deduplicates and hashes these lines as a canonical JSON array. Never use a partial list. Helm has built-in capabilities too. Review capability-sensitive branches against the controller.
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

## Existing Secret and ConfigMap attachments

The template declares the purpose, keys and Helm binding path. The administrator selects each immutable object in the approved namespace. Put the following section in the private operator grant, using the current UID and resource version. The browser cannot supply or override these entries. Use a separate attachment for each required configuration input.

```json
{
  "attachments": {
    "acl": {
      "kind": "Secret",
      "name": "credentials",
      "uid": "observed-object-uid",
      "resourceVersion": "observed-revision",
      "keys": ["default"]
    }
  }
}
```

- Require the declared host read and a caller-scoped named GET. Kubernetes returns the object contents to the server. The checker returns only the outcome and an identity derived from the approved metadata. Never grant a namespace-wide Secret list for this workflow. Restrict read permission with `resourceNames`. The object must be unowned, active and immutable. Require an Opaque Secret or text ConfigMap with exactly the declared nonempty keys.
- Use a dedicated namespace where untrusted principals cannot replace objects between review and use. Kubernetes mounts reference a name. A UID check cannot lock a mount atomically. Plan, review and confirmation recheck the reference. A later mismatch sends the operation to investigation. Rotate through a new approval. No credential creation, rotation, export or deletion is included.
- Keep attachment names out of user-editable Helm values. The signed render must consume every required key. Whole environment imports must have distinct keys. A Secret volume must be read-only. An explicit key projection keeps its original filename. A ConfigMap subpath must match one declared key. A PVC subdirectory requires the exact single label declared as `subPath` for that mount.
- Chart-generated ConfigMaps are Helm-owned resources. The adapter admits text-only maps up to 256 KiB, verifies consumption and fingerprints content for admission and runtime comparison. The browser preview includes identity only. Review all scripts in the pinned chart separately. A content hash provides drift detection only. Chart-generated Secrets remain blocked.
- Sign the full isolated render, including tests. For credentialed K3s installs the inventory excludes standalone Helm test Pods only. Never run `helm test` under this approval. Mixed and lifecycle hooks stop packaging.

### Retained application account

Set `permissions.existingServiceAccount` to the dedicated name and include `serviceaccounts` in `hostReads`. Exclude that resource from the installer inventory. This field is separate from the Flux installer. The account must already exist with token automount explicitly disabled, no Secret or image pull references, and no owner or pending deletion. Review namespace and cluster role bindings separately. The account check does not enumerate grants.

The operator binds the account under `attachments` in the private grant. Use the observed UID and resource version, an empty list of keys and the reserved identifier shown here. Require only a named GET for the application account. Missing, denied, replaced or changed accounts stop planning or trigger investigation. Recheck it when rotating credentials. Do not grant the application permission to change its own account.

```json
{
  "service-account": {
    "kind": "ServiceAccount",
    "name": "emqx-private",
    "uid": "observed-account-uid",
    "resourceVersion": "observed-revision",
    "keys": []
  }
}
```

### Single-node EMQX on K3s

Use one new dedicated volume named `settings` and two separately approved immutable Opaque Secrets. Bind `dashboard` to `emqx-dashboard` with the ordered keys `EMQX_DASHBOARD__DEFAULT_PASSWORD` and `EMQX_NODE__COOKIE`. Use independent random values. Bind `users` to `emqx-users` with the single key `users.csv` mounted read-only under `/etc/broker`. Follow the [EMQX bootstrap file format](https://docs.emqx.com/en/emqx/latest/guides/access-control/authn/mnesia.html). Use a non-superuser test identity. The bootstrap file initializes the database. Changing that file does not rotate existing users. Check the [single-node license terms](https://www.emqx.com/en/content/license-faq) before deployment.

1. Restrict traffic before installation. Allow trusted clients only on TCP 1883. Isolate the dashboard, discovery and distribution ports. No TLS or general LAN exposure is approved. The host does not create or enforce the lab network policy. Keep both Services private.
2. Verify the client Service `emqx` and the StatefulSet governing Service `emqx-headless`. Reject additional or missing Services, unapproved selectors and changed ports. The discovery Service can advertise addresses before readiness. Require the actual Ready Pod and a matching owner, target UID and Pod address on each Service before reporting endpoints.
3. Check dashboard login, rejection of the chart default, MQTT login and denial for anonymous and invalid clients independently. Publish a synthetic retained message. Subscribe from a new client through the private Service, check blocked ports, then replace the fixture Pod by UID and retrieve the message without another publish. Recheck both logins. Keep independent storage restoration and credential rotation as separate qualification tasks.

For the isolated browser harness use `DESK_INSTALL_TEST_PROFILE=emqx`. The standard Secret UID and version variables refer to the dashboard. Supply the user Secret through `DESK_INSTALL_TEST_USERS_UID` and `DESK_INSTALL_TEST_USERS_VERSION`. Supply the application account through `DESK_INSTALL_TEST_ACCOUNT_UID` and `DESK_INSTALL_TEST_ACCOUNT_VERSION`. The browser submits the claim only. The operator grant carries the three retained identities.

### Additional private trials

| Candidate | Retained inputs | Required checks |
| --- | --- | --- |
| Valkey | `settings` claim and `acl` Secret named `credentials` with key `default` | Require the reviewed authenticated PING probe. Test a trusted TCP client on 6379, deny anonymous access and verify GET and SET under `desk:*`. Verify another key prefix and DEL are denied. Recover the saved key after replacement. |
| RustFS | Separate `settings` and `logs` claims and `keys` Secret named `rustfs` with `RUSTFS_ACCESS_KEY` and `RUSTFS_SECRET_KEY` | Restrict S3 on 9000 to intended clients. Deny 9001 even with the console disabled. Check signed upload, anonymous denial and the object digest after restart. |
| Renovate | `repository` Secret named `renovate-config` with `config.json`. No claim. | Confirm the schedule is suspended, concurrency is forbidden and the deadline is at most 300 seconds. Installation starts no Job. A separate dry run requires a disposable repository and a zero-write check. A prior run, active Job or unsuspended schedule requires investigation. |

For these tests pass only the fixture Secret UID and resource version in `DESK_INSTALL_TEST_SECRET_UID` and `DESK_INSTALL_TEST_SECRET_VERSION`. Use `DESK_INSTALL_TEST_PROFILE` with the lowercase candidate ID. Create the declared claims only. The host does not provision network policies or prove client reachability. Use isolated clients and keep unencrypted endpoints on trusted networks. Do not claim release qualification from these tests.

## Optional placement on a reserved worker

A local operator can approve one architecture and one custom taint for this installation. Omit the field for standard scheduling. Keep the candidate package unchanged. This option requires a chart that reads top-level `nodeSelector` and `tolerations` values. The planner rejects collisions with profile settings and user answers.

For example, save the following object as a private `placement.json` and put the same object under `placement` in the operator approval.

```json
{
  "architecture": "amd64",
  "taintKey": "lab.example/worker",
  "taintValue": "media"
}
```

Pass `--placement placement.json` to the isolated renderer with the original base values. The renderer adds the architecture selector and one `Equal` toleration for `NoSchedule`. It accepts a custom domain-qualified key and a nonempty value. The server checks the profile architecture, exact rendered selector, toleration and resulting values digest. Both the grant and the rendered bytes enter the signed qualification. Recheck the placement shown under permissions and issue fresh approval after any change. The setting allows placement on a matching reserved worker. It does not reserve capacity or refer to a specific machine. Check topology and the actual scheduled node independently.

For a browser trial only, pass the same JSON in `DESK_INSTALL_TEST_PLACEMENT`. Leave this variable unset for the standard case. Never add a lab toleration to a published template. The runtime observer rejects changed selectors and unreviewed tolerations. It recognizes the standard 300-second not-ready and unreachable eviction tolerations. Clusters that inject different tolerations require separate review.

## Direct Flux qualification

Use a Flux-only OCI profile and an existing, Ready `OCIRepository` in the target namespace. Verify the exact URL, manifest digest, chart layer media type and `copy` operation. The artifact digest must match the local archive. Record source and installer account names and UIDs in `grant.flux` alongside `url`, `manifest`, `archive` and `git: false`. Use `reconciler: flux` and an empty `installerRole`. Keep the installer separate from the tokenless application account. Scope its role to the reviewed objects, necessary reads and namespace-local Helm storage Secrets. Do not share the namespace with unrelated Secrets.

Review the full role and binding inventory. The server checks positive rights and samples prohibited operations, including RBAC changes, source edits, Pod creation and foreign Secret reads. These probes cannot establish every possible denial. Enforce the scoped role and immutable source through cluster policy before issuing an approval.

Use the same caller and explicit target context throughout. Independently check the running image IDs and deployment specifications for the single-replica helm-controller and source-controller in `flux-system`. Supply both approved digest references to the offline helper. The server verifies each Pod through its ReplicaSet and Deployment on both requests. A rollout or different pair requires a new review.

```sh
pair=$(kubectl --context "$CONTEXT" -n flux-system get deployment helm-controller source-controller -o json |
  go run ./scripts/marketplace -helm-image "$HELM_CONTROLLER_ID" -source-image "$SOURCE_CONTROLLER_ID")
jq --arg pair "$pair" '.snapshot.fluxControllers = $pair' evidence.json > flux-evidence.json
python3 scripts/marketplace/prepare.py --grant approval.json --evidence flux-evidence.json \
  --render render.yaml --chart chart.tgz --installer "$HELM_CONTROLLER_ID" \
  --root "$ROOT_DIGEST" --revision "$ROOT_REVISION" --output unsigned-flux
```

Sign the complete render and the separate `clusterdesk/flux-private-install-v1` record using the same offline process as above. The installer disables tests and hooks. Only single-purpose Helm test Pods are excluded from the active inventory. A mixed or lifecycle hook blocks packaging. Keep excluded images in the review record and prohibit enabling tests on the installed release. For standard chart labels, require the exact name, version and 12-character OCI digest suffix observed on this controller. Qualify other version-dependent chart behavior separately. Never infer compatibility from matching labels alone.

## Enforcement and recovery

The server refreshes the source, checks caller scope, the approval deadline and bindings, recomputes typed values and checks capability, archive and render digests against the signed record. It uses [Kubernetes dry runs](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run) with strict validation for each reviewed child and the exact HelmChart. These require create authorization as the caller. Admission under the controller's identity can differ. A review is valid for at most five minutes. A failed preflight has no durable dispatch. On an uncertain response, use the original operation and observe it before taking further action.

The accepted operation stores resource fingerprints, the archive digest and claim identities. For Flux it verifies the source, release settings, Ready generation and attempted revision digest before checking claims and endpoints. For K3s it verifies the staged chart ConfigMap owner and decoded bytes, HelmChart settings, absence of overrides, bound claims, workload and endpoint ownership. Deployment targets require the Pod and ReplicaSet chain. StatefulSets require the reviewed ordinal and revision. Observation requires the corresponding scoped get permissions, including ConfigMaps, Pods and ReplicaSets. The observer never reads Helm storage Secrets. A healthy endpoint still needs an application-level task.

To stop new submissions, withdraw the signed files or unset the verification key and restart the server. Keep the journal and scoped observation available. A lost journal or a replacement host requires reconciliation before enabling new installs. Never force-delete volumes, remove a shared controller or resubmit a timed-out operation as a new install.

## Verification

Run `python3 -B -m unittest discover -s scripts/marketplace` and `go test ./internal/app -run 'Test(InstallationQualification|QualifiedInstallation|ApplicationAdmission|ControllerArchive|ApplicationConfirmation)'`. The [opt-in fixture](../../../internal/app/application_install_live_test.go) uses disposable trust and candidate bytes. Provide the reviewed profile, snapshot digest in `DESK_INSTALL_TEST_CAPABILITIES` the reviewed renderer image digest in `DESK_INSTALL_TEST_RENDERER` and exact values digest in `DESK_INSTALL_TEST_VALUES` in addition to the isolated Phase 6 setup. The test mounts the pinned package under a disposable publisher root, verifies it through discovery and uses the same directory for update comparison. Publisher and installation keys are separate. The fixture still needs independently verified release authority, controller assessment and exact destination evidence for production.

### Opt-in signed browser trial

Use the [live test](../../../internal/app/application_install_live_test.go) only with an authorized, disposable target. It mounts a disposable signed catalog and a separate installation grant, then runs the actual Marketplace in headless Chrome. The [browser test](../../../web/tests/market-native.mjs) forwards the local session, discovery, detail, plan, review and confirmation through a private Unix socket. It loads the signed files via the production publisher registry, uses the normal HTTP router and passes through the browser request header. The bridge restricts write paths to the disposable namespace. The storage picker, preferences, background tasks, activity and launcher responses use fixtures. This covers local mode. It does not establish a managed identity or an in-cluster login. The server reads the live namespace, claim and volume independently. The browser checks the default namespace, substitutes the disposable namespace, selects the claim, clicks Install and repeats the same confirmation. The server then observes the owner, workload, Service endpoints and installed revision. This covers the installation flow with temporary trust. Test the packaged server's own authentication, authorization, signed release mount and claim listing separately.

1. Build the web assets and use the pinned developer kit to pack the unmodified catalog candidate. Choose `seerr` for direct Flux, `open-webui` for K3s or one of the [additional private trials](#additional-private-trials). Use the application ID for the Helm release. The test checks the candidate bytes against the compiled pins. Use a separate signed trial for each placement. A rebuilt package with embedded scheduling changes cannot qualify the original digest.
2. Set up the [isolated target](phase-06.md). Require a new `cd-mkt-check-` namespace and dedicated, empty, bound filesystem claims where specified. The default claim name is `settings`. Both must carry the label `marketplace.clusterdesk.local/fixture=temporary`. Use 2 GiB and prevent other clients from reaching the application during onboarding. Verify node architecture, storage topology, resource limits and cluster health. Keep the existing kube proxy on a private Unix socket. Place `chart.tgz`, `package.json` and the double-rendered `render.yaml` beside that socket.
3. For Flux, pre-stage the verified OCI source named `verified` and the namespace-scoped installer account named `installer`. Set `DESK_INSTALL_TEST_SOURCE_UID` and `DESK_INSTALL_TEST_ACCOUNT_UID` to their respective observed identities. Both running controllers must match their Deployment and ReplicaSet execution settings and have exactly one Ready Pod. A changed service account, flags, environment, image identity, init container, sidecar or debug container blocks qualification.
4. Set `DESK_PLAN_TEST_NAMESPACE`, `DESK_PLAN_TEST_SOCKET`, `DESK_INSTALL_TEST_UID` (namespace UID), `DESK_INSTALL_TEST_PROFILE` (application ID) and `DESK_INSTALL_TEST_KUBERNETES` (exact server version). Copy `snapshot.capabilities`, `values` and `renderer` from the reviewed evidence to the three digest variables above. Use the 64 hexadecimal digits of `renderDigest` for `DESK_INSTALL_TEST_RENDER`. Invoke the test with `DESK_INSTALL_TEST_BROWSER=isolated go test -count=1 -timeout=12m -v ./internal/app -run '^TestIsolatedApplicationInstall$'`.
5. Confirm the application runs natively. Probe its private Service from a restricted client and check the first useful task separately. Observe removal of the single release owner before deleting only the fixture namespace by UID. Verify cleanup of volumes, installer bindings and policies even on failure. The Go test never owns infrastructure teardown.

The application observer checks the running Pod against the verified workload template. It checks the container list, images, commands, resources, security context, account, environment, mounts and volume sources. Pod admission can default a missing request to a container limit. Other execution changes require investigation. Scheduling and controller-assigned hostnames are outside that comparison.
