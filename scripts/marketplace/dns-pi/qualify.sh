#!/bin/sh
# Use a fresh, isolated Pi fixture, a loopback SSH tunnel and a new gate key.
# DNS_PI_OBSERVE is an executable that reads only this run's fixture log.
set -eu
scripts/marketplace/check-external-dns.sh "${1:?Offline input directory required}"

exec scripts/marketplace/dns-pi/lifecycle.sh
