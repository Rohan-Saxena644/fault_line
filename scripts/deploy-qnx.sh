#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 1 || ! $1 =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.:@-]*$ ]]; then
    printf 'Usage: %s ssh-destination\n' "$0" >&2
    exit 2
fi
destination=$1
agent=${FAULTLINE_AGENT_PATH:-/data/home/qnxuser/faultline/faultline-target}
if [[ ! $agent =~ ^/[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)+$ || /$agent/ == *'/../'* || /$agent/ == *'/./'* ]]; then
    printf '%s\n' 'FAULTLINE_AGENT_PATH must be an absolute guest path without traversal components.' >&2
    exit 2
fi
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
make --always-make conveyor

ssh_command=(ssh -T -o ConnectTimeout=5)
if [[ -n ${FAULTLINE_SSH_PORT:-} ]]; then
    ssh_command+=(-p "$FAULTLINE_SSH_PORT")
fi
stage="$agent.upload.$$.${RANDOM}"
timeout 60s "${ssh_command[@]}" -- "$destination" \
    "umask 077 && mkdir -p '${agent%/*}' && cat > '$stage' && chmod u+x '$stage' && mv -f '$stage' '$agent' && '$agent' identify" \
    <build/qnx/faultline-target
