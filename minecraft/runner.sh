#!/usr/bin/env bash
# Wraps mc-server-runner to skip the stop announcement and delay when no
# players are online. itzg's start script runs ${SERVER_RUNNER} with its
# own flags; this wrapper prepends ours.
set -euo pipefail

exec mc-server-runner --stop-server-skip-delay-when-empty "$@"
