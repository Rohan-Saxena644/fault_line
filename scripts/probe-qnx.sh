#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 1 || $1 == -* ]]; then
    printf 'Usage: %s ssh-destination\n' "$0" >&2
    exit 2
fi
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
destination=$1
scratch="/tmp/faultline-probe.$(date +%s).$$"
if [[ -n ${FAULTLINE_PROBE_EVIDENCE_DIR:-} ]]; then
    record=$FAULTLINE_PROBE_EVIDENCE_DIR
    mkdir -m 700 -- "$record"
else
    mkdir -p build/qnx
    record=$(mktemp -d build/qnx/probe-evidence.XXXXXXXX)
fi
socket="/tmp/faultline-ssh-$$.%C"
ssh_options=(-o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=2 -S "$socket")
if [[ -n ${FAULTLINE_SSH_PORT:-} ]]; then
    ssh_options+=(-p "$FAULTLINE_SSH_PORT")
fi
ssh_command=(ssh "${ssh_options[@]}" -o ControlMaster=auto -o ControlPersist=1m -- "$destination")
trap 'timeout 3s ssh "${ssh_options[@]}" -O exit -- "$destination" >/dev/null 2>&1 || true' EXIT

run_probe() {
    set -x
    make --always-make probe || return
    "${QCC:-qcc}" -V || return
    if command -v ntox86_64-gcc >/dev/null 2>&1; then
        ntox86_64-gcc --version || return
    fi
    if command -v qemu-system-x86_64 >/dev/null 2>&1; then
        qemu-system-x86_64 --version || return
    fi
    timeout 30s "${ssh_command[@]}" "umask 077 && mkdir '$scratch'" || return
    for spec in build/qnx/probe/ipc-server build/qnx/probe/ipc-client scripts/probe-target.sh scripts/probe-assert.awk; do
        timeout 30s "${ssh_command[@]}" "cat > '$scratch/${spec##*/}'" <"$spec" || return
    done
    timeout 45s "${ssh_command[@]}" "cd '$scratch' && chmod u+x ipc-server ipc-client && sh probe-target.sh"
}

status=0
run_probe 2>&1 | tee "$record/transcript.txt" || status=$?
printf '\nProbe status %s. Transcript saved to %s/transcript.txt\n' "$status" "$record"
exit "$status"
