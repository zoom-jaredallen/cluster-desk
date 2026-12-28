#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -r "$out"' EXIT
version=$(awk '$1=="version:" {print $2}' deploy/chart/Chart.yaml)
if [[ ${GITHUB_REF_TYPE:-} == tag && ${GITHUB_REF_NAME:-} != "v$version" ]]; then
  echo "Update chart and app versions before tagging a release" >&2
  exit 1
fi
repo=ghcr.io/example/cluster-desk
digest=sha256:$(printf '%064d' 1)
bash scripts/package-chart.sh "$version" "$repo" "$digest" "$out"
chart=$out/cluster-desk-$version.tgz
values=$out/cluster-desk-values.yaml
helm template desk "$chart" -f "$values" >"$out/rendered"
grep -Fq "image: \"$repo@$digest\"" "$out/rendered"
helm template desk "$chart" -f "$values" --set-string 'clusterName=Sydney lab' >"$out/named"
grep -Fq 'name: CLUSTERDESK_CLUSTER_NAME, value: "Sydney lab"' "$out/named"
if grep -q CLUSTERDESK_CLUSTER_NAME "$out/rendered"; then
  echo 'The default release should use the browser hostname' >&2
  exit 1
fi
grep -q 'type: ClusterIP' "$out/rendered"
grep -Fq 'ingress: []' "$out/rendered"
if grep -Eq 'allow-writes=true|^kind: (Ingress|ClusterRoleBinding|RoleBinding)$' "$out/rendered"; then
  echo 'The default evaluation release must stay private and read-only' >&2
  exit 1
fi
if grep -Eq 'CLUSTERDESK_(CUSTOM_RESOURCES|NAMESPACE_PROFILE_DIR)' "$out/rendered"; then
  echo 'Platform settings must be opt-in' >&2
  exit 1
fi
helm template desk "$chart" -f "$values" --set-string customResources=widgets.example.test:conditions \
  --set-string namespaceProfilesConfigMap=limits >"$out/platform"
grep -Fq 'name: CLUSTERDESK_CUSTOM_RESOURCES, value: "widgets.example.test:conditions"' "$out/platform"
grep -Fq 'name: CLUSTERDESK_NAMESPACE_PROFILE_DIR, value: "/etc/clusterdesk/namespace-profiles"' "$out/platform"
grep -Fq 'key: profiles.json, path: profiles.json' "$out/platform"
if grep -Eq '^kind: (Role|ClusterRole|RoleBinding|ClusterRoleBinding)$' "$out/platform"; then
  echo 'Platform settings must not add permissions' >&2
  exit 1
fi
# Outbound isolation is explicit. Never silently ignore an allowlist.
grep -Fq 'policyTypes: ["Ingress"]' "$out/rendered"
helm template desk "$chart" --set networkPolicy.egress.enabled=true >"$out/isolated"
grep -Fq 'policyTypes: ["Ingress", "Egress"]' "$out/isolated"
grep -Fq 'egress: []' "$out/isolated"
cat >"$out/egress.yaml" <<'VALUES'
networkPolicy:
  egress:
    enabled: true
    rules:
      - to:
          - ipBlock: {cidr: 192.0.2.10/32}
        ports:
          - {protocol: TCP, port: 6443}
VALUES
helm template desk "$chart" -f "$out/egress.yaml" >"$out/allowed"
grep -Fq 'cidr: 192.0.2.10/32' "$out/allowed"
grep -Fq 'port: 6443' "$out/allowed"
grep -Fq 'ingress: []' "$out/allowed"
awk '/^## Restrict outbound traffic/{section=1} section && /^```yaml/{copy=1; next} copy && /^```/{exit} copy' docs/helm.md >"$out/egress-example.yaml"
helm template desk "$chart" -f "$out/egress-example.yaml" >"$out/dns"
grep -Fq 'k8s-app: kube-dns' "$out/dns"
grep -Fq 'protocol: UDP' "$out/dns"
for setting in networkPolicy.enabled=false networkPolicy.egress.enabled=false \
  'networkPolicy.egress.rules[0].to=null' 'networkPolicy.egress.rules[0].ports=null'; do
  if helm template desk "$chart" -f "$out/egress.yaml" --set "$setting" >/dev/null 2>&1; then
    echo "Unexpected acceptance of $setting" >&2
    exit 1
  fi
done
# Flux Revision strategy appends SemVer build metadata to the chart version.
flux_version="$version+0123456789ab"
helm package deploy/chart --version "$flux_version" --destination "$out"
helm template desk "$out/cluster-desk-$flux_version.tgz" -f "$values" >"$out/flux"
grep -Fq "helm.sh/chart: \"cluster-desk-${version}_0123456789ab\"" "$out/flux" || {
  echo 'Flux chart build metadata must render as a valid Kubernetes label' >&2
  exit 1
}
for args in "0.0.0-wrong $repo $digest" "$version $repo sha256:bad" "$version $repo:latest $digest"; do
  read -r v r d <<<"$args"
  if bash scripts/package-chart.sh "$v" "$r" "$d" "$out/invalid" 2>/dev/null; then
    echo 'Unexpected acceptance of invalid release metadata' >&2
    exit 1
  fi
done

# Only the explicit trusted ingress profile may mount a rotating API token.
if grep -q 'serviceAccountToken:' "$out/rendered"; then exit 1; fi
cat >"$out/viewer.yaml" <<'VALUES'
proxyViewerUser: operator
env:
  - name: CLUSTERDESK_PUBLIC_URL
    value: https://desk.example
networkPolicy:
  allowedPeers:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: ingress
      podSelector:
        matchLabels:
          app: ingress
VALUES
helm template desk "$chart" -f "$out/viewer.yaml" >"$out/viewer"
grep -q 'mode=proxy-viewer' "$out/viewer"
grep -q 'serviceAccountToken:' "$out/viewer"
for setting in allowWrites=true networkPolicy.enabled=false 'networkPolicy.allowedPeers[0].podSelector.matchLabels=null'; do
  if helm template desk "$chart" -f "$out/viewer.yaml" --set "$setting" >/dev/null 2>&1; then
    echo "Unexpected acceptance of viewer setting $setting" >&2
    exit 1
  fi
done

cat >"$out/managed.yaml" <<'VALUES'
proxyViewerUser: ""
allowWrites: true
tls:
  secretName: serving
managed:
  enabled: true
  clientCertificateSecret: ingress-client
  roles:
    operator: administrator
  writeNamespaces: [lab]
  activityClaim: history
service:
  annotations:
    traefik.ingress.kubernetes.io/service.serverstransport: lab-backend@kubernetescrd
VALUES
helm template desk "$chart" -f "$out/viewer.yaml" -f "$out/managed.yaml" >"$out/managed"
for value in mode=managed serviceAccountToken: CLUSTERDESK_INGRESS_CERT CLUSTERDESK_ROLES CLUSTERDESK_WRITE_NAMESPACES CLUSTERDESK_ACTIVITY_FILE 'claimName: "history"' 'type: Recreate' 'lab-backend@kubernetescrd'; do
  grep -Fq "$value" "$out/managed" || { echo "Missing $value"; exit 1; }
done
# Preserve existing explicit lists. New installs with an empty operator list
# give administrators cluster scope, subject to separately installed RBAC.
grep -A1 'name: CLUSTERDESK_ALL_NAMESPACE_ADMINS' "$out/managed" | grep -q 'value: "false"'
helm template desk "$chart" -f "$out/viewer.yaml" -f "$out/managed.yaml" --set-json 'managed.writeNamespaces=[]' > "$out/wide"
grep -A1 'name: CLUSTERDESK_ALL_NAMESPACE_ADMINS' "$out/wide" | grep -q 'value: "true"'
for setting in managed.administratorScope=invalid tls.secretName= managed.clientCertificateSecret= managed.roles=null managed.writeNamespaces=null networkPolicy.enabled=false proxyViewerUser=reader; do
  if helm template desk "$chart" -f "$out/viewer.yaml" -f "$out/managed.yaml" --set "$setting" >/dev/null 2>&1; then
    echo "Unexpected acceptance of managed setting $setting" >&2
    exit 1
  fi
done

# Built-in accounts: the app signs browsers in and trusts no ingress identity.
cat >"$out/accounts.yaml" <<'VALUES'
allowWrites: true
env:
  - name: CLUSTERDESK_PUBLIC_URL
    value: https://desk.example
persistence:
  enabled: true
managed:
  enabled: true
  authentication: accounts
  roles:
    ops: operator
  writeNamespaces: [lab]
VALUES
helm template desk "$chart" -f "$out/accounts.yaml" >"$out/accounts"
if grep -Eq 'CLUSTERDESK_(PROMOTIONS|FLEET_FILE)' "$out/accounts"; then
  echo "Unexpected default federation or promotion capability" >&2
  exit 1
fi
helm template desk "$chart" -f "$out/accounts.yaml" --set fleetSecret=peers,imageRegistrySecret=profiles,operations.promotions=true,managed.administratorScope=all >"$out/fleet"
grep -Fq 'CLUSTERDESK_PROMOTIONS, value: "true"' "$out/fleet"
grep -Fq 'CLUSTERDESK_FLEET_FILE, value: "/etc/clusterdesk/fleet/fleet.json"' "$out/fleet"
grep -Fq 'name: fleet, mountPath: /etc/clusterdesk/fleet, readOnly: true' "$out/fleet"
grep -Fq 'secretName: "peers"' "$out/fleet"
if helm template desk "$chart" -f "$out/accounts.yaml" --set operations.promotions=true >"$out/invalid" 2>&1; then exit 1; fi
grep -Fq 'Promotions require' "$out/invalid"
if helm template desk "$chart" -f "$out/accounts.yaml" --set imageRegistrySecret=profiles --set-string operations.promotions=false >/dev/null 2>&1; then exit 1; fi
for value in mode=managed 'name: CLUSTERDESK_AUTH, value: accounts' CLUSTERDESK_DATABASE CLUSTERDESK_ROLES serviceAccountToken: 'type: Recreate'; do
  grep -Fq "$value" "$out/accounts" || { echo "Missing $value in accounts profile"; exit 1; }
done
if grep -Eq 'CLUSTERDESK_INGRESS_CERT|ingress-client|CLUSTERDESK_RESET_ADMIN' "$out/accounts"; then
  echo 'Built-in accounts must not mount or trust an ingress identity' >&2
  exit 1
fi
helm template desk "$chart" -f "$out/accounts.yaml" --set managed.resetAdmin=admin | grep -Fq 'name: CLUSTERDESK_RESET_ADMIN, value: "admin"'
for setting in persistence.enabled=false proxyViewerUser=reader 'env[0].value=http://desk.example' managed.authentication=basic 'managed.resetAdmin=Bad_Name' managed.administratorScope=listed,managed.writeNamespaces=null; do
  if helm template desk "$chart" -f "$out/accounts.yaml" --set "$setting" >/dev/null 2>&1; then
    echo "Unexpected acceptance of accounts setting $setting" >&2
    exit 1
  fi
done
if helm template desk "$chart" -f "$out/viewer.yaml" -f "$out/managed.yaml" --set managed.resetAdmin=admin >/dev/null 2>&1; then
  echo 'resetAdmin must require built-in accounts' >&2
  exit 1
fi

# Quickstart: one host value gives a working single-node install. The first
# visitor creates the administrator without a code for 30 minutes per start.
quick=(--set quickstart.host=pi5.example.test)
helm template desk "$chart" -n lab -f "$values" "${quick[@]}" >"$out/quickstart"
for value in mode=managed allow-writes=true 'name: CLUSTERDESK_AUTH, value: accounts' 'value: https://pi5.example.test' \
  'kind: Ingress' 'host: "pi5.example.test"' 'kind: ClusterRoleBinding' 'name: cluster-admin' \
  'name: CLUSTERDESK_OPEN_SETUP, value: "30m"' 'kind: PersistentVolumeClaim' 'kubernetes.io/metadata.name: kube-system' \
  'app.kubernetes.io/name: traefik' CLUSTERDESK_DATABASE; do
  grep -Fq "$value" "$out/quickstart" || { echo "Missing $value in quickstart profile" >&2; exit 1; }
done
if grep -Eiq 'cd-setup-|codeHash|kind: Secret' "$out/quickstart"; then
  echo 'Quickstart must not create or render a setup code' >&2
  exit 1
fi
if grep -Fq CLUSTERDESK_OPEN_SETUP "$out/accounts"; then
  echo 'Only quickstart may open setup without a code' >&2
  exit 1
fi
# A site certificate changes only the Ingress TLS entry. Replay the saved
# values with upgrade semantics and check the default on explicit removal.
if grep -q 'secretName:' "$out/quickstart"; then echo 'Unexpected default TLS Secret' >&2; exit 1; fi
cat >"$out/site.yaml" <<'SITE'
quickstart:
  host: pi5.example.test
  tlsSecretName: pi5.example-tls
SITE
awk '{print} /^        - "pi5.example.test"$/ {print "      secretName: \"pi5.example-tls\""}' "$out/quickstart" >"$out/expected"
grep -q '^      secretName: "pi5.example-tls"$' "$out/expected"
helm template desk "$chart" -n lab -f "$values" -f "$out/site.yaml" >"$out/site"
diff -u "$out/expected" "$out/site"
helm template desk "$chart" -n lab -f "$values" -f "$out/site.yaml" --is-upgrade >"$out/reused"
diff -u "$out/site" "$out/reused"
helm template desk "$chart" -n lab -f "$values" -f "$out/site.yaml" --set-string quickstart.tlsSecretName= --is-upgrade >"$out/reset"
diff -u "$out/quickstart" "$out/reset"
if helm template desk "$chart" --set-string quickstart.tlsSecretName=desk-tls >/dev/null 2>&1; then
  echo 'A quickstart certificate requires a host' >&2; exit 1
fi
for bad in 'Bad_Name' 'desk..tls' 'ns/tls' '-tls' 'tls-' false 123 "$(printf '%0254d' 1)"; do
  if helm template desk "$chart" "${quick[@]}" --set "quickstart.tlsSecretName=$bad" >/dev/null 2>&1; then
    echo "Unexpected acceptance of quickstart.tlsSecretName=$bad" >&2; exit 1
  fi
done
# helm template omits NOTES, so render it through tpl in a throwaway copy.
cp -R deploy/chart "$out/notes-chart"
cp deploy/chart/templates/NOTES.txt "$out/notes-chart/notes.tpl"
printf '%s\n' 'apiVersion: v1' 'kind: ConfigMap' 'metadata: {name: notes}' 'data:' '  notes: {{ tpl (.Files.Get "notes.tpl") . | quote }}' >"$out/notes-chart/templates/zz-notes.yaml"
helm template desk "$out/notes-chart" -n lab -f "$values" "${quick[@]}" >"$out/quick-notes"
for value in 'https://pi5.example.test\n' 'kubectl -n lab rollout restart deploy/desk' '30 minutes'; do
  grep -Fq "$value" "$out/quick-notes" || { echo "Quickstart notes must include $value" >&2; exit 1; }
done
if grep -Fq 'cd-setup-' "$out/quick-notes"; then echo 'Quickstart notes must not print a code' >&2; exit 1; fi
helm template desk "$out/notes-chart" -n lab -f "$values" -f "$out/site.yaml" >"$out/site-notes"
grep -Fq 'TLS Secret pi5.example-tls' "$out/site-notes"
grep -Fq 'The ingress uses its default certificate' "$out/quick-notes"
if grep -Fq 'The ingress uses its default certificate' "$out/site-notes"; then echo 'Unexpected default certificate note for site TLS' >&2; exit 1; fi
for setting in quickstart.host=Bad_Host managed.enabled=true,managed.authentication=ingress tls.secretName=desk-tls proxyViewerUser=reader \
  'env[0].name=CLUSTERDESK_PUBLIC_URL,env[0].value=https://other.example'; do
  if helm template desk "$chart" -f "$values" "${quick[@]}" --set "$setting" >/dev/null 2>&1; then
    echo "Unexpected acceptance of quickstart setting $setting" >&2
    exit 1
  fi
done
helm template desk "$chart" -f "$values" "${quick[@]}" --set 'env[0].name=CLUSTERDESK_PUBLIC_URL,env[0].value=https://pi5.example.test' >/dev/null

for profile in rendered viewer managed accounts quickstart; do
  grep -A4 'readinessProbe:' "$out/$profile" | grep -Fq 'path: /readyz'
  grep -A4 'livenessProbe:' "$out/$profile" | grep -Fq 'path: /healthz'
  grep -A4 'startupProbe:' "$out/$profile" | grep -Fq 'path: /healthz'
  grep -Fq 'terminationGracePeriodSeconds: 30' "$out/$profile"
done
grep -A4 'readinessProbe:' "$out/managed" | grep -Fq 'scheme: HTTPS'
helm template desk "$chart" --set legacyReadinessProbe=true >"$out/legacy"
grep -A4 'readinessProbe:' "$out/legacy" | grep -Fq 'path: /healthz'

# Scheduled verification is opt-in and uses a separate workload identity.
helm template desk "$chart" --set verification.enabled=true >"$out/scheduled"
grep -q 'kind: CronJob' "$out/scheduled"
grep -q 'concurrencyPolicy: Forbid' "$out/scheduled"
grep -q 'serviceAccountName: desk-verification' "$out/scheduled"
if helm template desk "$chart" --set verification.enabled=true --set verification.runnerImage=example:latest >/dev/null 2>&1; then exit 1; fi
if grep -q 'desk-verification' "$out/legacy"; then exit 1; fi
helm template desk "$chart" --show-only templates/verification.yaml --set verification.enabled=true --set verification.suspend=true --set verification.runnerConfigMap=fixture --set verification.runnerImage="example/app@sha256:$(printf '%064d' 1)" >"$out/runner"
grep -q 'suspend: true' "$out/runner"
grep -q 'mountPath: /fixture, readOnly: true' "$out/runner"
grep -q 'name: measure$' "$out/runner"
grep -q 'resourceNames: \["desk-verification"\]' "$out/runner"
grep -q 'automountServiceAccountToken: false' "$out/runner"
test "$(grep -c 'mountPath: /var/run/secrets/kubernetes.io/serviceaccount' "$out/runner")" = 1
if helm template desk "$chart" --set verification.enabled=true --set verification.intervalMinutes=59 >/dev/null 2>&1; then exit 1; fi

if helm template desk "$chart" -f "$values" --set-string delivery.reconcile=false >/dev/null 2>&1; then
  echo 'Quoted reconciliation flags must be rejected'
  exit 1
fi
if helm template desk "$chart" -f "$values" --set-string observability.alertSilences=false --set observability.alertmanagerURL=http://alerts.monitoring.svc:9093 >/dev/null 2>&1; then
  echo 'Quoted silence flags must be rejected'
  exit 1
fi
if helm template desk "$chart" -f "$values" --set observability.alertSilences=true >/dev/null 2>&1; then
  echo 'Silences need an Alertmanager origin'
  exit 1
fi
# Provider access and cluster-scoped storage changes require installation choices.
if grep -Eq 'CLUSTERDESK_(STORAGE_|LONGHORN_|NODE_MAINTENANCE|EVACUATIONS|WORKLOAD_PROTECTION|RESOURCE_ADVICE|IMAGE_UPDATES|APPLICATION_STACKS|FLUX_RECONCILE|PROMETHEUS_URL|LOKI_URL|ALERTMANAGER_URL|ALERT_SILENCES)' "$out/rendered"; then
  echo 'Unexpected default optional integration'
  exit 1
fi
helm template desk "$chart" -f "$values" --set allowWrites=true \
  --set observability.alertmanagerURL=http://alerts.monitoring.svc:9093 --set observability.alertSilences=true \
  --set delivery.reconcile=true --set observability.lokiURL=http://loki.monitoring.svc:3100 --set observability.prometheusURL=http://prometheus.monitoring.svc:9090 --set operations.nodeMaintenance=true,operations.evacuations=true,operations.workloadProtection=true,operations.resourceAdvice=true,operations.applicationStacks=true,operations.imageUpdates=true --set storage.clusterAdministration=true \
  --set storage.longhornNamespace=provider-system --set storage.longhornManager=true,storage.longhornService=true --set 'storage.longhornOperations={volumes,protection}' --set storage.longhornDestructive=true --set storage.longhornFlux=true,storage.longhornFluxRelease=longhorn,storage.longhornFluxManifest=helmrelease.yaml \
  --set storage.prometheusURL=http://metrics.monitoring.svc:9090 >"$out/storage"
grep -Fq 'CLUSTERDESK_ALERTMANAGER_URL, value: "http://alerts.monitoring.svc:9093"' "$out/storage"
grep -Fq 'CLUSTERDESK_ALERT_SILENCES, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_NODE_MAINTENANCE, value: "true"' "$out/storage"
for setting in EVACUATIONS WORKLOAD_PROTECTION RESOURCE_ADVICE IMAGE_UPDATES APPLICATION_STACKS; do
  grep -Fq "CLUSTERDESK_${setting}, value: \"true\"" "$out/storage"
done
if helm template desk "$chart" -f "$values" --set operations.evacuations=true --set operations.nodeMaintenance=false >"$out/invalid" 2>&1; then
  echo 'Evacuations without node maintenance must be rejected'
  exit 1
fi
grep -Fq 'Evacuations require operations.nodeMaintenance' "$out/invalid"
grep -Fq 'CLUSTERDESK_STORAGE_CLUSTER_ADMIN'  "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_SERVICE, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_MANAGER, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_OPERATIONS, value: "volumes,protection"' "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_DESTRUCTIVE, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_FLUX, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_LONGHORN_FLUX_MANIFEST, value: "helmrelease.yaml"' "$out/storage"
grep -Fq 'provider-system' "$out/storage"
grep -Fq 'http://metrics.monitoring.svc:9090' "$out/storage"

grep -Fq 'CLUSTERDESK_FLUX_RECONCILE, value: "true"' "$out/storage"
grep -Fq 'CLUSTERDESK_PROMETHEUS_URL, value: "http://prometheus.monitoring.svc:9090"' "$out/storage"
grep -Fq 'CLUSTERDESK_LOKI_URL, value: "http://loki.monitoring.svc:3100"' "$out/storage"
for invalid in 'http://user:password@example.test' 'https://example.test/?token=bad' 'file:///tmp/test'; do
  if helm template desk "$chart" -f "$values" --set "observability.lokiURL=$invalid" >/dev/null 2>&1; then
    echo 'Accepted invalid provider URL'
    exit 1
  fi
done

# Trust is administered separately from the signed content. An empty viewer
# set with a mounted public key must support first install and final removal.
helm template desk "$chart" -f "$values" --set moduleTrustConfigMap=trust >"$out/trust-only"
grep -q CLUSTERDESK_MODULE_PUBLIC_KEY "$out/trust-only"
if grep -q CLUSTERDESK_MODULE_DIR "$out/trust-only"; then
  echo "Trust-only bootstrap mounted a viewer directory" >&2
  exit 1
fi
if helm template desk "$chart" -f "$values" --set modulesConfigMap=same,moduleTrustConfigMap=same >/dev/null 2>&1; then
  echo "Viewer content must not supply its own trust anchor" >&2
  exit 1
fi

# Privileged certificate features require explicit configuration.
if grep -q CLUSTERDESK_PKI_PRIVATE_EXPORT "$out/rendered"; then exit 1; fi
pki=(desk "$chart" -f "$out/viewer.yaml" -f "$out/managed.yaml" --set pki.privateExport=true,pki.exportPolicyConfigMap=approved-exports)
helm template "${pki[@]}" --set pki.managedIssuersOnly=true --set 'pki.reservedIssuerNames={primary,backup}' >"$out/pki"
grep -Fq CLUSTERDESK_PKI_MANAGED_ISSUERS_ONLY "$out/pki"
grep -Fq CLUSTERDESK_PKI_RESERVED_ISSUERS "$out/pki"
grep -Fq primary,backup "$out/pki"
grep -Fq /etc/clusterdesk/exports/policy.json "$out/pki"
grep -Fq 'name: "approved-exports"' "$out/pki"
for invalid in managed.activityClaim= pki.exportPolicyConfigMap= 'env[0].value=http://insecure.example' pki.namespace=../bad; do
  if helm template "${pki[@]}" --set "$invalid" >/dev/null 2>&1; then
    echo "Unsafe certificate setting accepted $invalid" >&2
    exit 1
  fi
done

# RC20 keeps storage optional, reuses existing claims and mounts only the key.
helm template desk "$chart" -f "$values" --set persistence.enabled=true,persistence.storageClass=longhorn,backup.enabled=true,backup.existingSecret=recovery >"$out/persistent"
for value in 'kind: PersistentVolumeClaim' 'helm.sh/resource-policy: keep' 'storageClassName: "longhorn"' 'claimName: "desk-data"' 'type: Recreate' 'CLUSTERDESK_DATABASE' 'CLUSTERDESK_BACKUP_KEY_FILE' 'secretName: "recovery"'; do
  grep -Fq "$value" "$out/persistent"
done
helm template desk "$chart" -f "$values" --set persistence.existingClaim=restored >"$out/reused"
grep -Fq 'claimName: "restored"' "$out/reused"
if grep -q 'kind: PersistentVolumeClaim' "$out/reused"; then exit 1; fi
for invalid in backup.enabled=true backup.existingSecret=missing database.path=/tmp/db database.driver=unsupported; do
  if helm template desk "$chart" -f "$values" --set "$invalid" > /dev/null 2>&1; then
    echo "Unexpected acceptance of $invalid" >&2
    exit 1
  fi
done

# Remote storage stays off unless a separate destination and Secret are supplied.
if grep -q CLUSTERDESK_S3 "$out/persistent"; then exit 1; fi
remote="persistence.enabled=true,backup.existingSecret=recovery,backup.s3.enabled=true,backup.s3.existingSecret=object-credentials,backup.s3.endpoint=https://storage.example.org:9000,backup.s3.bucket=archives,backup.s3.prefix=lab/desk"
helm template desk "$chart" -f "$values" --set "$remote" >"$out/remote"
for value in CLUSTERDESK_S3_VERIFY_DAYS CLUSTERDESK_S3_RETENTION_DAYS CLUSTERDESK_S3_PATH_STYLE 'secretName: "object-credentials"' 'mountPath: /etc/clusterdesk/s3, readOnly: true'; do
  grep -Fq "$value" "$out/remote"
done
for invalid in backup.s3.endpoint=http://unsafe backup.s3.endpoint=https://user:pass@example.org backup.s3.prefix=../other backup.s3.retentionDays=0 backup.s3.verifyDays=91 backup.s3.existingSecret=recovery backup.existingSecret=; do
  if helm template desk "$chart" -f "$values" --set "$remote,$invalid" >/dev/null 2>&1; then
    echo "Unexpected remote setting accepted" >&2
    exit 1
  fi
done
# DNS is opt-in, carries no credentials and adds no automatic access grants.
helm template desk "$chart" -f "$values" >"$out/dns-default"
! grep -q CLUSTERDESK_DNS "$out/dns-default" || exit 1
helm template desk "$chart" -f "$values" --set-json 'dns.destinations=[{"id":"pods","kind":"core","zone":"pods.home.arpa","audience":"pods","mode":"git"}]' >"$out/dns"
grep -q CLUSTERDESK_DNS "$out/dns"
grep -q pods.home.arpa "$out/dns"

if grep -Eq 'CLUSTERDESK_GIT_|cluster-desk-github' "$out/rendered"; then exit 1; fi
git_opts=(--set gitIntegration.enabled=true,gitIntegration.repository=org/repo,gitIntegration.directory=apps/desk)
if helm template desk "$chart" -f "$values" "${git_opts[@]}" >"$out/missing" 2>&1; then exit 1; fi
grep -q 'gitIntegration.certificate is required' "$out/missing"
helm template desk "$chart" -n desk -f "$values" "${git_opts[@]}" --set gitIntegration.certificate=test-public-cert >"$out/git"
grep -q 'CLUSTERDESK_GIT_NAMESPACE, value: "desk"' "$out/git"
grep -q 'secretName: cluster-desk-github' "$out/git"
grep -q 'mountPath: /etc/clusterdesk/github, readOnly: true' "$out/git"

# Trust and publisher-controlled content must never share a volume.
helm template desk deploy/chart --set publisherPolicyConfigMap=trust,repositoryConfigMap=offers | grep 'CLUSTERDESK_REPOSITORY_DIR' >/dev/null
for values in repositoryConfigMap=offers publisherPolicyConfigMap=same,repositoryConfigMap=same publisherPolicyConfigMap=same,modulesConfigMap=same; do
  if helm template desk deploy/chart --set "$values" >/dev/null 2>&1; then
    echo "unsafe marketplace settings were accepted" >&2
    exit 1
  fi
done

# Reused Helm values must restore the independently signed installation policy.
cat >"$out/approvals.yaml" <<'YAML'
clusterName: testlab
publisherPolicyConfigMap: trust
repositoryConfigMap: catalog
marketplace:
  repositoryItems:
    - {key: root, path: applications/lab/root.json}
  approvalsConfigMap: grants
  qualificationPublicKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
YAML
helm template desk "$chart" -f "$out/cluster-desk-values.yaml" -f "$out/approvals.yaml" >"$out/approved"
grep -q CLUSTERDESK_APPLICATION_POLICY_DIR "$out/approved"
grep -q CLUSTERDESK_APPLICATION_QUALIFICATION_KEY "$out/approved"
grep -q 'path: applications/lab/root.json' "$out/approved"
grep -q 'mountPath: /etc/clusterdesk/application-policy' "$out/approved"
if grep -q CLUSTERDESK_APPLICATION_POLICY_DIR "$out/rendered"; then exit 1; fi
for invalid in 'marketplace.approvalsConfigMap=trust' 'marketplace.qualificationPublicKey=bad' 'marketplace.qualificationPublicKey=' 'marketplace.approvalsConfigMap=' 'clusterName=' 'repositoryConfigMap='; do
  if helm template desk "$chart" -f "$out/cluster-desk-values.yaml" -f "$out/approvals.yaml" --set-string "$invalid" >/dev/null 2>&1; then
    echo "Accepted invalid approval configuration: $invalid" >&2
    exit 1
  fi
done
