# Phase 0 · Baseline and decisions

16 December 2026 · Cluster Desk lead · [Plan](../app-marketplace.md#phase-ledger)

Base `a28df5d`, design `303cf5b`, browser fixture `3c62d6d`. No catalog yet. No UI changes. RC64 differs from the RC57 proposal in browser controls, with the same application controller code. The owner authorized a public `zoom-jaredallen/cluster-desk-apps` repository with candidate files only. Stable publication, host release and promotion through Flux remain separate.

## What was measured

- Ran `go test -race ./internal/app -run '^TestMarket'`, `go test -race ./sdk/marketplace ./cmd/deskapp` and, from `web`, `node --test --test-name-pattern='Marketplace distinguishes|RC43 review|Apps links to Marketplace' tests/browser.test.mjs`. Passed. The [synthetic administrator fixture](../../../web/tests/browser.test.mjs) in `lab` disables Configure when Flux cannot create. A Ready source enables it. A pending release and an internal HTTP Service are distinguishable. No write occurred. The fixture simulates the Flux response. A live Flux failure was not induced.
- Verified the dedicated Pi 5 by hostname, default context, cluster UID and one ARM64 node running K3s v1.37.3+k3s1. RC64 was Ready, local-path available, zero pending Pods. Used the administrator's K3s Helm controller directly in a new unique namespace. Deployed the three [embedded 1.1.0 archives](../../../internal/app/charts/index.yaml) as HelmCharts with chartContent, standard requests, ClusterIP and separate 1 GiB claims for stateful apps. Reproduce only on an isolated test target under the [lab rules](../testing.md#project-lab-access).
- The Pi-hole Secret existed with an unrelated key. Helm completed, the Pod reported CreateContainerConfigError and its event identified the missing password key. Adding a generated `password` key allowed the same release to recover. All three Deployments became available. Their EndpointSlices were ready. From a Pod, the NGINX welcome page returned HTTP 200, Home Assistant returned 200 on `/onboarding.html` with four pending steps from `/api/onboarding`, and DNS A queries for example.com returned two answers with code 0 over TCP and UDP 53. No real account, LAN route, DHCP, device or public address was created. This establishes private onboarding availability and does not diagnose a particular user's incident.
- Removed the three HelmCharts after checking namespace identity. Both claims remained Bound. The fixture namespace was deleted and the host Pod UID retained. The host showed 1m CPU and 9 MiB working memory via `kubectl top` before and after. No install was made in the shared lab.
- One Chromium measurement on the Mac with the Pi serving RC64 static files, synthetic API responses and private test TLS trust bypassed. Measured from navigation to enabled Configure for Pi-hole via Discover search at 1,559 ms, including 85 ms from filling the search to hiding NGINX. Five API requests including one application list, zero more during six seconds idle. Use as a single reference sample only. Authenticated live API latency, production TLS trust and p95 remain unmeasured.

## Decisions and boundaries

1. Keep the existing `marketapps` HTTP path, generated ManagedChange and ManagedList clients, web workspace and launcher. Preserve v1 `deskapp registry` files, signatures, minimum revisions and the separate viewer and controller policies. Keep both 1.0.0 and 1.1.0 archives and the exact RC43 Flux source. [Recovery](../../application-recovery.md) restores files into a fresh private claim and needs new Secret references and separate publishing. Rollback of requested settings alone cannot restore data.
2. The alpha schema supplies bounded guidance. Host policy alone approves digest, privilege and exposure. Keep the wire examples and [acceptance matrix](../app-marketplace.md#planner-acceptance-criteria) as the Phase 1 contract. Lead owns SDK contracts, API and tests. Independent review covers the fixed commit range. Hold activation until the implementation passes the stated gates.
3. Use a local offline Helm 3 renderer in developer tooling, testing 3.19.0 against Kubernetes 1.34 and the Pi minor. Support only explicitly tested controller versions. For host execution require a separate credential-free renderer with network disabled and bounded resources. No shell in the Go server. No new SDK dependencies in Phase 0. Require exact chart bytes in K3s and immutable digest-bound Flux source verification. Reject mutable-only inputs and unrepeatable rendering. Git-owned changes go through reviewed proposals.
4. Bind durable operations to the existing persisted Activity store with atomic duplicate prevention before dispatch. If durable recording is unavailable, withhold new installs. Recovery reconciles an owned UID and operation ID before retry. Withhold any path that cannot enforce the digest or audit requirement.
5. Candidate signing uses disposable test keys with no installation authority. The release coordinator separately controls promotion keys and revocation. Reference upstream artifacts by URL and digest. Exclude redistributed chart binaries and logos until licenses permit them. Exclude operators and legacy fixtures from the twenty.
6. Revert the new fixture to restore the prior test suite. No runtime migration. Review status and the next phase are recorded in the ledger.

## Controller decision

For both reconcilers, bind chart SHA-256, reconciler and Helm build, sorted API capabilities and Kubernetes version, release name, target and storage namespaces, install or upgrade mode, revision, canonical values, CRD handling and hook policy. Forbid extra values sources, lookup, random output and post-render mutations. Compare a repeated render as canonical objects ordered by group, kind, namespace and name including hooks. Reject duplicates, unknown defaults, differences or an unavailable capability snapshot before requesting review. Recompute on dispatch. Compare observed owned objects after admission, allowing only reviewed server-managed fields. A difference halts further changes. Controller builds without demonstrated parity remain unavailable.

## Standards

One required finding at `303cf5b...1fe1b78`. Added commands and dispositions below.

## Spec

Three findings on the same range. Added the controller comparison, separated controller responses and verified private launch suppression inside the release workspace. The original fixture missed the detail query string. The updated browser run passed all three tests. Updated the ledger. Proceed to Phase 1 on synthetic data only. Product acceptance of UI and live controller parity are outside this baseline.

## Reproduction appendix

Go 1.26.4, Node 26.3.0, Chrome 159.0.8154.59, K3s v1.37.3+k3s1. Passed simulated Flux denial, simulated K3s stall and private workspace. Passed live K3s stall, repair, HTTP, onboarding, both DNS probes and claim retention. Skipped live Flux, LAN and authenticated performance. No signed catalog, policy or package digest applies.

Only after the lab identity checks above, stage the exact three archives from the recorded revision in an empty private scratch directory on the Pi. In that directory run this Bash transcript. It substitutes local base64 reads for the original inline archives. Verify missing password before repair, all endpoints ready, both claims Bound before deletion and no change in host identity. Run `sudo -n k3s kubectl top pod -n cluster-desk` before and after.

```bash
set -eu -o pipefail
k(){ sudo -n k3s kubectl "$@"; }
test "$(k config current-context)" = default
test "$(k get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}')" = arm64
test "$(k get nodes -o name|wc -l)" = 1
test "$(k -n cluster-desk get deploy -o jsonpath='{.items[0].status.readyReplicas}')" = 1
baseline=$(k -n cluster-desk get pods -o jsonpath='{.items[0].metadata.uid}')
ns=cd-mkt-check-$(openssl rand -hex 5)
owner=$(k create ns "$ns" -o jsonpath='{.metadata.uid}')
n(){ k -n "$ns" "$@"; }
cleanup(){
 if test -n "$owner" && test "$(k get ns "$ns" -o jsonpath='{.metadata.uid}')" = "$owner";then
  n delete helmchart desk-nginx desk-home-assistant desk-pihole --ignore-not-found --timeout=150s >/dev/null || return 1
  n get pvc -o custom-columns='STATUS:.status.phase'
  k delete ns "$ns" --timeout=180s >/dev/null && echo "namespace cleaned"
  test "$baseline" = "$(k -n cluster-desk get pods -o jsonpath='{.items[0].metadata.uid}')" && echo "host pod retained"
 fi
}
trap cleanup EXIT
for app in pihole home-assistant; do
 echo '{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":"'$app'"},"spec":{"storageClassName":"local-path","accessModes":["ReadWriteOnce"],"resources":{"requests":{"storage":"1Gi"}}}}' |n create -f -
done
n create secret generic dns --from-literal=unrelated=fixture
n create -f - <<HC
{"apiVersion": "helm.cattle.io/v1", "kind": "HelmChart", "metadata": {"name": "desk-nginx"}, "spec": {"chartContent": "$(base64 -w0 nginx-1.1.0.tgz)", "failurePolicy": "abort", "valuesContent": "{\"service\": \"ClusterIP\", \"size\": \"standard\", \"claim\": \"nginx\", \"secret\": \"dns\", \"revision\": \"test\"}"}}
HC
n create -f - <<HC
{"apiVersion": "helm.cattle.io/v1", "kind": "HelmChart", "metadata": {"name": "desk-pihole"}, "spec": {"chartContent": "$(base64 -w0 pihole-1.1.0.tgz)", "failurePolicy": "abort", "valuesContent": "{\"service\": \"ClusterIP\", \"size\": \"standard\", \"claim\": \"pihole\", \"secret\": \"dns\", \"revision\": \"test\"}"}}
HC
n create -f - <<HC
{"apiVersion": "helm.cattle.io/v1", "kind": "HelmChart", "metadata": {"name": "desk-home-assistant"}, "spec": {"chartContent": "$(base64 -w0 home-assistant-1.1.0.tgz)", "failurePolicy": "abort", "valuesContent": "{\"service\": \"ClusterIP\", \"size\": \"standard\", \"claim\": \"home-assistant\", \"secret\": \"dns\", \"revision\": \"test\"}"}}
HC
for j in {1..60}; do
 reason=$(n get pods -l desk-app=desk-pihole -o jsonpath='{.items[*].status.containerStatuses[*].state.waiting.reason}')
 if test "$reason" = CreateContainerConfigError;then echo "stalled release observed $reason"; break; fi
 sleep 2
done
n get events -o json|python3 -c 'import json,sys;print("missing password:",any("password" in x["message"] for x in json.load(sys.stdin)["items"]))'
openssl rand -hex 16 | tr -d '\n' | n create secret generic dns --from-file=password=/dev/stdin --dry-run=client -o json | n apply -f - >/dev/null
for name in nginx pihole home-assistant; do
 n rollout status "deployment/desk-$name" --timeout=180s
done
n get svc -o custom-columns='TYPE:.spec.type,PORTS:.spec.ports[*].port'
n get endpointslices -o custom-columns='READY:.endpoints[*].conditions.ready'
n exec -i deployment/desk-home-assistant -- python3 - <<'PY'
import urllib.request as r,json,struct,socket
res=r.urlopen('http://desk-nginx/')
print("NGINX",res.status,b'Welcome to nginx' in res.read())
base='http://desk-home-assistant:8123'
print("Home Assistant",r.urlopen(base+'/onboarding.html').status)
print("onboarding steps",[(a['step'],a['done']) for a in json.load(r.urlopen(base+'/api/onboarding'))])
for kind in [socket.SOCK_STREAM,socket.SOCK_DGRAM]:
 with socket.socket(socket.AF_INET,kind) as s:
  s.settimeout(8)
  s.connect(('desk-pihole',53))
  q=bytes.fromhex("123401000001000000000000")+b'\x07example\x03com\x00\x00\x01\x00\x01'
  s.sendall((struct.pack('>H',len(q)) if kind==socket.SOCK_STREAM else b'')+q)
  if kind==socket.SOCK_STREAM:s.recv(2,socket.MSG_WAITALL)
  resp=s.recv(4096)
  print("DNS",kind.name,resp[3]&15,int.from_bytes(resp[6:8],'big'))
  assert resp[:2]==q[:2] and resp[3]&15==0 and int.from_bytes(resp[6:8],'big')>0
PY
```

For the one-off benchmark use the imports, hooks and fixture through line 318 of the recorded browser suite in a temporary sibling file. Use a fresh browser context, an isolated test trust exception for the verified lab host only and no real session. Append this test and run `DESK_MARKET_BASE="$verified_origin" node --test tests/marketbench.mjs` from web. Remove the temporary file afterwards.

```js
test("Marketplace baseline search and first action", {skip: !process.env.DESK_MARKET_BASE}, async (t) => {
  const {page} = await fixture(t);
  const api = [];
  page.on("request", r=>{if(r.url().includes("/api/"))api.push(new URL(r.url()).pathname)});
  for(const path of ["catalog", "extensions", "namespaces/lab/management/marketapps"]) {
    await page.route("**/api/v1/"+path,r=>r.fulfill({json:{entries:[],items:[],packages:[],canCreate:true,sources:["K3s"]}}));
  }
  const start = performance.now();
  await page.goto(process.env.DESK_MARKET_BASE + "/#/marketplace?namespace=lab");
  const find = page.getByRole("searchbox", {name:"Search apps"});
  page.setDefaultTimeout(15000);
  await find.waitFor();
  const search = performance.now();
  await find.fill("Pi-hole");
  await page.getByRole("link",{name:"Browse NGINX"}).waitFor({state:"hidden"});
  const filtered = performance.now();
  await page.getByRole("link",{name:"Browse Pi-hole"}).click();
  const cfg = page.getByRole("button",{name:"Configure Pi-hole"});
  await cfg.waitFor();
  assert.ok(await cfg.isEnabled());
  const action = performance.now();
  const count=api.length;
  await new Promise(resolve=>setTimeout(resolve, 6000));
  console.log({searchMs:Math.round(filtered-search),firstActionMs:Math.round(action-start),calls:count,idleCalls:api.length-count,appReads:api.filter(s=>s.endsWith("/marketapps")).length});
});
```
