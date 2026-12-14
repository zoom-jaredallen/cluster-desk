# Executed by the pinned restic worker. Never echo credentials or upstream errors.
set -eu
umask 077
export HOME=/tmp GOMAXPROCS=2 GOMEMLIMIT=240MiB RESTIC_CACHE_DIR=/tmp/cache
export RESTIC_PASSWORD_FILE=/repo/RESTIC_PASSWORD
export AWS_ACCESS_KEY_ID="$(cat /repo/AWS_ACCESS_KEY_ID)"
export AWS_SECRET_ACCESS_KEY="$(cat /repo/AWS_SECRET_ACCESS_KEY)"
export RESTIC_REPOSITORY="$(cat /repo/RESTIC_REPOSITORY)"
case "$RESTIC_REPOSITORY" in s3:https://*/*) ;; *) echo "Expected an HTTPS S3 repository"; exit 1;; esac
if [ -s /repo/ca.crt ]; then export RESTIC_CACERT=/repo/ca.crt; fi
worker() { restic --no-cache "$@" 2>/dev/null; }
trap 'echo "Worker failed during $stage" >&2' EXIT
stage="$ACTION"
case "$ACTION" in
initialize)
  worker init >/dev/null
  ;;
catalog)
  worker snapshots --tag clusterdesk-v1 --json > /tmp/list
  jq -c 'sort_by(.time)|reverse|.[0:12]|map({id:.id,time:.time,profile:(.tags[]|select(startswith("plan-"))|.[5:])})' /tmp/list > /receipt
  ;;
backup)
  mkdir /tmp/plan
  printf '%s' "$PROFILE" > /tmp/plan/release
  cd /tmp
  worker backup --host "$SOURCE" --tag clusterdesk-v1 --tag "plan-$PROFILE" --json plan /data >/tmp/report
  id=$(jq -er 'select(.message_type=="summary")|.snapshot_id' /tmp/report)
  test "${#id}" = 64
  stage=verification
  worker restore "$id" --target /tmp/check --verify >/dev/null
  cmp /tmp/plan/release /tmp/check/plan/release
  printf '%s' "$id" > /receipt
  ;;
restore)
  worker dump "$SNAPSHOT" /plan/release >/tmp/plan
  test "$(cat /tmp/plan)" = "$PROFILE"
  if [ "$STATEFUL" = yes ]; then
    test -z "$(find /restore -mindepth 1 -maxdepth 1 ! -name lost+found -print -quit)"
    worker restore "$SNAPSHOT:/data" --target /restore --verify --overwrite never >/dev/null
  fi
  printf '%s' "$SNAPSHOT" >/receipt
  ;;
*) exit 1;;
esac
trap - EXIT
echo "Completed $ACTION"
