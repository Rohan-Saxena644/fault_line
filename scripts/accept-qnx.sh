#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 || $1 == -* ]]; then
    printf 'Usage: %s ssh-destination [accept flags]\n' "$0" >&2
    exit 2
fi
destination=$1
shift
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

mkdir -p build/qnx
probe_session=$(mktemp -d build/qnx/acceptance-probe.XXXXXXXX)
FAULTLINE_PROBE_EVIDENCE_DIR="$probe_session/probe" bash scripts/probe-qnx.sh "$destination"
bash scripts/deploy-qnx.sh "$destination"
(cd host && go build -o ../build/faultline ./cmd/faultline)
build/faultline accept -ssh "$destination" -port "${FAULTLINE_SSH_PORT:-0}" \
    -agent "${FAULTLINE_AGENT_PATH:-/data/home/qnxuser/faultline/faultline-target}" \
    "$@" -probe-transcript "$probe_session/probe/transcript.txt"
