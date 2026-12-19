#!/bin/sh
# Run only in the private onboarding simulator directory, after source removal.
set -eu
case "${1:-}" in
  qaunifi|qaaws|qacf) profile=$1 ;;
  *) exit 1 ;;
esac
test "$(cat cluster.uid)" = "$(sudo -n k3s kubectl get ns kube-system -o jsonpath='{.metadata.uid}')"
test "$(cat "$profile.uid")" = "$(sudo -n k3s kubectl get ns "cd-dns-$profile" -o jsonpath='{.metadata.uid}')"
test "$(readlink "/proc/$(cat fixture.pid)/cwd")" = "$PWD"
test -z "$(sudo -n k3s kubectl -n "cd-dns-$profile" get dnsendpoints.externaldns.k8s.io -o name)"
test ! -e clear-test
name=$(sudo -n k3s kubectl -n kube-system get cm clusterdesk-dns-profiles -o json | python3 -c '
import json, re, sys
zones = {"qaunifi":"private", "qaaws":"public", "qacf":"cloud"}
profile = sys.argv[1]
test = json.loads(json.load(sys.stdin)["data"]["managed."+profile])["Profile"]["testName"]
if not re.fullmatch(r"cd-check-[0-9a-f]{16}\."+zones[profile]+r"\.desk\.test",test):
    raise ValueError("Unexpected DNS test")
print(test)
' "$profile")
printf '%s\n' "$name" >clear-test.tmp
mv clear-test.tmp clear-test
for attempt in 1 2 3 4 5; do
  sleep 1
  if test ! -e clear-test; then
    grep -Fx "Simulator cleared A and TXT $name" fixture.log
    exit
  fi
done
exit 1
