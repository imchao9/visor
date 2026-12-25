#!/bin/sh
set -eu
umask 077
if [ -z "${VISOR_API_KEY:-}" ]; then
    if [ ! -s /data/.admin ]; then
        head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > /data/.admin
    fi
    VISOR_API_KEY="$(cat /data/.admin)"
    [ "${#VISOR_API_KEY}" -eq 64 ] || exit 1
    export VISOR_API_KEY
fi
exec relay -db /data/visor.db -artifacts /data/artifacts
