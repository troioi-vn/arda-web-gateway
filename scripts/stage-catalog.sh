#!/usr/bin/env bash
# Stage on the same filesystem. Signalling the service is a separate step.
set -euo pipefail
if [[ $# != 3 ]]; then
    echo 'usage: stage-catalog.sh GATEWAY CANDIDATE CONFIGURED_FILE' >&2
    exit 2
fi
gateway=$1
candidate=$2
active=$3
umask 077
if [[ ! -f "$active" || -L "$active" || ! -f "$candidate" ]]; then
    echo 'Expected an existing regular catalog and candidate' >&2
    exit 1
fi
stage=$(mktemp -d -- "$(dirname -- "$active")/.catalog.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
cp -- "$candidate" "$stage/next"
"$gateway" catalog check "$stage/next"
cp -- "$active" "$stage/before"
# A damaged file must never overwrite a good rollback copy.
if "$gateway" catalog check "$stage/before" >/dev/null; then
    mv -fT -- "$stage/before" "$active.previous"
fi
mv -fT -- "$stage/next" "$active"
echo "Staged $active. Send SIGHUP to the configured gateway and verify active_id."
