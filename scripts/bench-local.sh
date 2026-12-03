#!/bin/sh
# Measure the existing local HTTP process. No Kubernetes mutations are performed.
set -eu
base=${CLUSTERDESK_URL:-http://127.0.0.1:8077}
pid=${1:?Pass the Cluster Desk server PID}
samples=${SAMPLES:-60}
interval=${INTERVAL:-10}
printf 'epoch,rss_kib,lifetime_cpu_percent,inventory_seconds\n'
i=0
while [ "$i" -lt "$samples" ]; do
 stats=$(ps -p "$pid" -o rss=,%cpu= | awk '{printf "%s,%s",$1,$2}')
 elapsed=$(curl --fail --silent --output /dev/null --write-out '%{time_total}' --max-time 30 "$base/api/v1/inventory")
 printf '%s,%s,%s\n' "$(date +%s)" "$stats" "$elapsed"
 i=$((i+1))
 if [ "$i" -lt "$samples" ]; then sleep "$interval"; fi
done
