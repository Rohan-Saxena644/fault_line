#!/bin/sh
set -eu

if [ "$(uname -s)" != QNX ]; then
    printf '%s\n' 'Run this script on QNX 8.0.' >&2
    exit 1
fi
case $(uname -r) in
    8.0 | 8.0.*) ;;
    *) printf '%s\n' 'Expected QNX 8.0.' >&2; exit 1 ;;
esac

printf '%s\n' '$ uname -a'
uname -a
if [ -r /system/bin/qconn ] && command -v use >/dev/null 2>&1; then
    printf '%s\n' '$ use -i /system/bin/qconn'
    use -i /system/bin/qconn || true
fi

server_pid=
client_pid=
cleanup() {
    for pid in "$client_pid" "$server_pid"; do
        if [ -n "$pid" ]; then
            kill "$pid" 2>/dev/null || true
            wait "$pid" 2>/dev/null || true
        fi
    done
}
trap cleanup 0
trap 'exit 1' HUP INT TERM

for mode in healthy send reply; do
    printf '\n=== %s ===\n' "$mode"
    server_log="server-$mode.log"
    client_log="client-$mode.log"
    printf '$ ./ipc-server %s\n' "$mode"
    ./ipc-server "$mode" >"$server_log" 2>&1 &
    server_pid=$!

    chid=
    attempts=0
    until [ -n "$chid" ]; do
        chid=$(awk '/^server ready / {sub(/^chid=/, "", $5); print $5; exit}' "$server_log" 2>/dev/null || true)
        attempts=$((attempts + 1))
        if [ "$attempts" -ge 40 ] || ! kill -0 "$server_pid" 2>/dev/null; then
            cat "$server_log" >&2
            printf '%s\n' 'The server did not publish a channel.' >&2
            exit 1
        fi
        [ -n "$chid" ] || sleep 0.05
    done
    case $chid in
        *[!0-9]*) printf '%s\n' 'Invalid server channel ID.' >&2; exit 1 ;;
    esac

    printf '$ ./ipc-client %s %s\n' "$server_pid" "$chid"
    ./ipc-client "$server_pid" "$chid" >"$client_log" 2>&1 &
    client_pid=$!
    client_status=0
    wait "$client_pid" || client_status=$?
    client_pid=
    server_status=0
    wait "$server_pid" || server_status=$?
    server_pid=
    cat "$server_log" "$client_log"
    if [ "$client_status" -ne 0 ] || [ "$server_status" -ne 0 ]; then
        printf 'Process failure (client=%s, server=%s)\n' "$client_status" "$server_status" >&2
        exit 1
    fi
    awk -v mode="$mode" -f probe-assert.awk "$server_log" "$client_log"
done
