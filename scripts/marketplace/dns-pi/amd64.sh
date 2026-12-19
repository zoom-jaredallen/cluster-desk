#!/usr/bin/env bash
# Run only on a fresh GitHub-hosted VM in the private qualification project.
set -euo pipefail
umask 077
trap 'echo "AMD64 check failed at line $LINENO" >&2' ERR
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
[[ ${GITHUB_REPOSITORY:-} == zoom-jaredallen/cluster-desk-qualification ]]
[[ ${GITHUB_REF:-} == refs/heads/codex/externaldns-amd64-* ]]
[[ ${GITHUB_RUN_ID:-} =~ ^[0-9]+$ && ${RUNNER_ARCH:-} == X64 ]]
[[ $(uname -sm) == "Linux x86_64" && $(dpkg --print-architecture) == amd64 ]]
[[ ! -e /etc/rancher/k3s && ! -e /var/lib/rancher/k3s && ! -e /usr/local/bin/k3s ]]
unset KUBECONFIG K3S_URL K3S_TOKEN K3S_DATA_DIR DNS_PI_FLUX DNS_PI_RECONCILE
node="dns-amd64-$GITHUB_RUN_ID"
lab="$PWD/scripts/marketplace/dns-pi"
export CHROME=$(command -v google-chrome)
test -x "$CHROME"
echo "Native $(uname -sm), $RUNNER_ENVIRONMENT $RUNNER_ARCH"
echo "16d18b9b6f9f5d918c3679b5862b088bc828ebe0197c34d977c72b27ad77522d  review.zip" | sha256sum -c -
sha256sum -c inputs.sha256
unzip -q review.zip -d offline
(cd offline && sha256sum -c SHA256SUMS)
cmp internal/catalog/externaldns/package.json offline/package.json
curl -fsSL --retry 3 https://get.helm.sh/helm-v3.19.0-linux-amd64.tar.gz -o helm.tar.gz
echo 'a7f81ce08007091b86d8bd696eb4d86b8d0f2e1b9f6c714be62f82f96a594496  helm.tar.gz' | sha256sum -c -
tar -xzf helm.tar.gz linux-amd64/helm
export PATH="$PWD/linux-amd64:$PATH"
/usr/bin/python3 offline/build/external_dns.py offline >repeat.json
cmp repeat.json offline/package.json
sha256sum repeat.json
for bin in check aws.test webhook.test; do
  gzip -dc "$bin.gz" >"$bin"
  chmod 700 "$bin"
  file "$bin" | grep 'ELF 64-bit.*x86-64'
done
for provider in aws webhook; do
  (cd "provider/$provider" && "../../$provider.test" -test.v -test.timeout=180s) >"$provider.log" 2>&1
  grep -qx PASS "$provider.log"
  echo "$provider upstream tests passed $(grep -c '^--- PASS' "$provider.log"), skipped $(grep -c '^--- SKIP' "$provider.log" || true)"
done
curl -fsSL --retry 3 https://github.com/k3s-io/k3s/releases/download/v1.37.3%2Bk3s1/k3s -o k3s
echo '08ff1663d3e1aa392785c3d8928a33b296ccb6753037e00b490ce35a9810ec3c  k3s' | sha256sum -c -
sudo -n install -m755 k3s /usr/local/bin/k3s
k() { sudo -n /usr/local/bin/k3s kubectl --kubeconfig=/etc/rancher/k3s/k3s.yaml "$@"; }
ctr() { sudo -n /usr/local/bin/k3s ctr -n k8s.io "$@"; }
pids=()
clean() {
  if [[ -e browser.err ]]; then
    grep -Eo 'TimeoutError(: [a-zA-Z.]+: Timeout [0-9]+ms)?|AssertionError|Controller rollout timed out|[a-zA-Z.]+[.]mjs:[0-9]+:[0-9]+' browser.err | head -5 || true
    grep -Eo '"action":"[A-Z]+ /api/v1/(marketplace|dns)/[a-z/-]+","status":[0-9]+' check.log | tail -5 || true
  fi
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  sudo -n systemctl stop desk-dns-test.service || true
  rm -f gate.key ca.key fixture.key
}
trap clean EXIT
sudo -n systemd-run --unit=desk-dns-test --property=KillMode=control-group /usr/local/bin/k3s server \
  --node-name="$node" --disable=traefik,servicelb,local-storage,metrics-server
for i in {1..100}; do
  if k get node "$node" >/dev/null 2>&1; then break; fi
  sleep 2
done
test "$(k config current-context)" = default
test "$(k config view --minify -o jsonpath='{.clusters[0].cluster.server}')" = https://127.0.0.1:6443
test "$(k get nodes -o name)" = "node/$node"
test "$(k get node "$node" -o jsonpath='{.status.nodeInfo.architecture}')" = amd64
k wait --for=condition=Ready "node/$node" --timeout=120s
k get nodes
k -n kube-system wait --for=create deployment/coredns --timeout=100s
k -n kube-system rollout status deployment/coredns --timeout=180s
ip -4 addr show cni0 | grep -q '10.42.0.1/'
k get ns kube-system -o jsonpath='{.metadata.uid}' >cluster.uid
k -n kube-system get cm coredns -o jsonpath='{.data}' | sha256sum >core.hash
test -z "$(k get ns cd-dns-qaunifi cd-dns-qaaws cd-dns-fixture-qtyui --ignore-not-found -o name)"
test -z "$(k get crd dnsendpoints.externaldns.k8s.io --ignore-not-found -o name)"
test -z "$(k -n kube-system get cm clusterdesk-dns-profiles coredns-custom --ignore-not-found -o name)"
for name in dns webhook; do
  pin="sha256:$(sha256sum "offline/$name.json" | cut -d' ' -f1)"
  tag=$(python3 -c 'import json,sys;print(next(i["ref"].split("@")[0] for i in json.load(open("offline/package.json"))["lock"]["images"] if i["ref"].endswith("@"+sys.argv[1])))' "$pin")
  ref="${tag%:*}@$pin"
  ctr images import --platform linux/amd64 "offline/$name.oci.tar" >"$name.import" 2>&1
  test "$(ctr images ls | awk -v t="$tag" '$1==t{print $3}')" = "$pin"
  if ! ctr images ls -q | grep -Fx "$ref"; then ctr images tag "$tag" "$ref"; fi
  for i in {1..30}; do
    if sudo -n k3s crictl inspecti "$ref" >/dev/null 2>&1; then break; fi
    sleep 2
  done
  sudo -n k3s crictl inspecti "$ref" >/dev/null
done
DESK_DNS_KUSTOMIZE=1 ./check -test.v -test.run '^TestDNSGitLifecycle$' >git.log 2>&1
grep -E '^( *--- PASS|PASS$)' git.log
openssl rand -hex 32 >gate.key
sh "$lab/tls.sh" >tls.log 2>&1
k create -f "$lab/fixture.yaml"
k -n cd-dns-fixture-qtyui get service fixture -o jsonpath='{.spec.clusterIP}' >service
python3 "$lab/fixture.py" >fixture.log 2>&1 & pids+=("$!")
for profile in qaunifi qaaws; do
  k -n "cd-dns-$profile" get pods --watch --output-watch-events \
    -l app.kubernetes.io/name=external-dns \
    -o go-template='{{.type}} {{.object.metadata.name}}{{range .object.status.containerStatuses}} {{.name}}={{.restartCount}}:{{.ready}}{{end}}{{"\n"}}' \
    >"$profile.pods" 2>"$profile.err" &
  pids+=("$!")
done
DESK_AMD64_GATE=1 ./check -test.v -test.run '^TestExternalDNSAMD64$' -test.timeout=35m >check.log 2>&1 & pids+=("$!")
for i in {1..30}; do grep -q 'AMD64 qualification gate ready' check.log && break; sleep 1; done
grep -q 'AMD64 qualification gate ready' check.log
for pid in "${pids[@]}"; do kill -0 "$pid"; done
# Confirm the installed host can read the fresh cluster before opening the UI.
python3 - <<'READY'
import hashlib, json, urllib.request
from pathlib import Path
url = 'http://127.0.0.1:18736/api/v1/marketplace/external-dns'
req = urllib.request.Request(url, headers={'X-Gate': Path("gate.key").read_text().strip()})
with urllib.request.urlopen(req, timeout=30) as response:
    state = json.load(response)
assert not state["installed"]
assert state["digest"] == "sha256:" + hashlib.sha256(Path("offline/package.json").read_bytes()).hexdigest()
print("Verified development package on the empty cluster")
READY
printf '#!/bin/sh\ncat fixture.log\n' >observe
chmod 700 observe
export DNS_PI_KEY="$PWD/gate.key" DNS_PI_OBSERVE="$PWD/observe" DNS_VERIFY_RUNTIME="$lab/verify-runtime.py"
"$lab/lifecycle.sh" 2>browser.err | tee browser.log
test "$(grep -c '^PASS ' browser.log)" -eq 24
# Check the emitted manifest/executable pairs independently for each generation.
python3 - <<'CHECK'
import json
from pathlib import Path

images = json.loads(Path("offline/review/scan.json").read_bytes())["images"]
expected = {}
for image in images:
    if image["platform"] == "linux/amd64":
        name = "webhook" if "unifi-webhook" in image["name"] else "external-dns"
        expected[name] = f'{image["manifest"]} {image["binary"]}'
order = [("qaunifi", "external-dns"), ("qaunifi", "webhook"), ("qaaws", "external-dns")]
lines = Path("browser.log").read_text().splitlines()
if [s for s in lines if s.startswith("Verified qa")] != [
    f"Verified {profile} {name} amd64 {expected[name]}" for profile, name in order * 2
]:
    raise SystemExit("Runtime evidence differs from the reviewed AMD64 manifests")
CHECK
for profile in qaunifi qaaws; do
  if [[ -n $(k -n "cd-dns-$profile" get pods -o name) ]]; then
    k -n "cd-dns-$profile" wait --for=delete pod --all --timeout=120s
  fi
  test ! -s "$profile.err"
  test -z "$(k -n "cd-dns-$profile" get deploy,pods,secrets,role,rolebinding,dnsendpoints -o name)"
done
python3 scripts/marketplace/verify_dns_rollouts.py .
test -z "$(k get dnsendpoints -A -o name)"
k -n kube-system get cm coredns -o jsonpath='{.data}' | sha256sum | cmp - core.hash
k -n kube-system rollout status deployment/coredns --timeout=60s
echo 'Native amd64 direct qualification passed. Disposing of isolated K3s.'
