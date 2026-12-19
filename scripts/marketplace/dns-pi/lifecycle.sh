#!/bin/sh
# Shared browser sequence after offline verification on the isolated target.
set -eu
: "${DNS_PI_KEY:?Set a fresh test-only gate key file}"
: "${DNS_PI_OBSERVE:?Set the test fixture log reader}"
# The lab supplies an executable that runs verify-flux.sh in the Pi test directory.
# Pass only the public action, fixture name and reviewed Git revision.
if [ -n "${DNS_PI_FLUX:-}" ]; then
  test "$DNS_PI_FLUX" = cd-dns-flux/dns
  : "${DNS_PI_RECONCILE:?Set the Pi reconciliation verifier}"
fi
gate() {
  result=$(node web/tests/dns-pi.mjs "$@")
  printf '%s\n' "$result"
  if [ -n "${DNS_PI_FLUX:-}" ]; then
    case "$1" in
      connect|rotate|retire|rollback|remove)
        commit=$(printf '%s\n' "$result" | awk '/^Git commit / {print $3}')
        test -n "$commit"
        "$DNS_PI_RECONCILE" "$1" "$2" "$commit"
        if [ "$1" = remove ]; then
          node web/tests/dns-pi.mjs finish "$2"
        fi
        ;;
    esac
  fi
}

# Enable when the test server, resolver and provider fixture include Cloudflare.
cloudflare_enabled() {
  test "${DNS_PI_CLOUDFLARE:-0}" = 1
}

check_cloudflare() {
  if cloudflare_enabled; then
    printf '%s\n' "$entries" | grep -Fq "Cloudflare write $generation A gate.cloud.desk.test $address" &&
    printf '%s\n' "$entries" | grep -Fq "Cloudflare write 1 TXT k8s.a-gate.cloud.desk.test" &&
    { test "$generation" = 1 || printf '%s\n' "$entries" | grep -Fq "Cloudflare replace 2 A gate.cloud.desk.test"; }
  fi
}

wait_for_provider_writes() {
  generation="$1"
  address="$2"
  checks=0
  while [ "$checks" -lt 30 ]; do
    entries=$("$DNS_PI_OBSERVE")
    if printf '%s\n' "$entries" | grep -Fq "UniFi write $generation A_RECORD gate.private.desk.test $address" &&
       printf '%s\n' "$entries" | grep -Fq "UniFi write $generation TXT_RECORD k8s.a-gate.private.desk.test" &&
       printf '%s\n' "$entries" | grep -Fq "AWS write $generation A gate.public.desk.test $address" &&
       printf '%s\n' "$entries" | grep -Fq "AWS write $generation TXT k8s.a-gate.public.desk.test" && check_cloudflare; then
      if [ -n "${DNS_VERIFY_RUNTIME:-}" ]; then
        "$DNS_VERIFY_RUNTIME"
      fi
      echo "Provider writes verified for credential generation $generation"
      return
    fi
    checks=$((checks + 1))
    sleep 5
  done
  echo "Provider writes did not converge" >&2
  exit 1
}

test -z "$("$DNS_PI_OBSERVE" | grep ' write ' || true)"
gate install
gate connect qaunifi
gate connect qaaws
if cloudflare_enabled; then gate connect qacf; fi
if cloudflare_enabled; then
  : "${DNS_PI_CLEAR_TEST:?Set a fixture-only helper that clears the reviewed A and TXT}"
  gate verify-dns qacf
  "$DNS_PI_CLEAR_TEST" qacf
  gate confirm-cleanup qacf
fi
gate create qaunifi
gate create qaaws
if cloudflare_enabled; then gate create qacf; fi
gate blocked qaunifi
wait_for_provider_writes 1 192.0.2.45
gate rotate qaunifi
gate rotate qaaws
if cloudflare_enabled; then gate rotate qacf; fi
gate update qaunifi
gate update qaaws
if cloudflare_enabled; then gate update qacf; fi
wait_for_provider_writes 2 192.0.2.46
gate rollback qaunifi
gate retire qaunifi
gate retire qaaws
if cloudflare_enabled; then gate retire qacf; fi
gate delete qaaws
if cloudflare_enabled; then gate delete qacf; fi
gate delete qaunifi
gate remove qaaws
if cloudflare_enabled; then gate remove qacf; fi
gate remove qaunifi
gate uninstall
gate core
gate create qapods
gate resolve
# Reinstall against the retained shared API and ensure the built-in zone survives.
gate install
gate uninstall
gate resolve
