#!/usr/bin/env bash
# Builds the Minecraft server image, starts it, waits until it accepts
# connections, then stops it with no players and checks that the
# announce delay was skipped.
set -euo pipefail

readonly IMAGE="${MINECRAFT_TEST_IMAGE:-discord-minecraft-server-minecraft:test}"
CONTEXT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly CONTEXT_DIR
readonly GAME_PORT=25565
readonly HEAP_FOR_TEST="1G"
readonly READY_TIMEOUT_SECONDS=600
readonly POLL_SECONDS=5
readonly STOP_TIMEOUT_SECONDS=120
# STOP_SERVER_ANNOUNCE_DELAY (30s) より十分短い上限。省略されていなければ超える。
readonly MAX_EMPTY_STOP_SECONDS=20
readonly SKIP_DELAY_FLAG="--stop-server-skip-delay-when-empty"

container_id=""

cleanup() {
  if [[ -n "${container_id}" ]]; then
    docker rm -f "${container_id}" >/dev/null 2>&1 || true
  fi
}

fail() {
  echo "FAIL: $*" >&2
  if [[ -n "${container_id}" ]]; then
    docker logs --tail 50 "${container_id}" >&2 || true
  fi
  exit 1
}

build_image() {
  echo "Building ${IMAGE}"
  docker build -t "${IMAGE}" "${CONTEXT_DIR}"
}

start_server() {
  container_id="$(docker run -d -e EULA=TRUE -e MEMORY="${HEAP_FOR_TEST}" "${IMAGE}")"
  echo "Started container ${container_id}"
}

wait_until_ready() {
  local waited=0
  until docker exec "${container_id}" mc-monitor status --host localhost --port "${GAME_PORT}" >/dev/null 2>&1; do
    if ((waited >= READY_TIMEOUT_SECONDS)); then
      fail "server did not accept connections within ${READY_TIMEOUT_SECONDS}s"
    fi
    sleep "${POLL_SECONDS}"
    waited=$((waited + POLL_SECONDS))
  done
  echo "PASS: server accepts connections"
}

assert_runner_has_flag() {
  local commands
  commands="$(docker exec "${container_id}" sh -c 'for f in /proc/[0-9]*/cmdline; do tr "\0" " " < "$f"; echo; done' 2>/dev/null)"
  if ! grep -q -- "mc-server-runner ${SKIP_DELAY_FLAG}" <<<"${commands}"; then
    fail "mc-server-runner was not started with ${SKIP_DELAY_FLAG}"
  fi
  echo "PASS: mc-server-runner has ${SKIP_DELAY_FLAG}"
}

assert_empty_stop_is_quick() {
  local started finished elapsed
  started="$(date +%s)"
  docker stop --time "${STOP_TIMEOUT_SECONDS}" "${container_id}" >/dev/null
  finished="$(date +%s)"
  elapsed=$((finished - started))
  if ((elapsed > MAX_EMPTY_STOP_SECONDS)); then
    fail "empty server took ${elapsed}s to stop (limit ${MAX_EMPTY_STOP_SECONDS}s)"
  fi
  echo "PASS: empty server stopped in ${elapsed}s"
}

main() {
  trap cleanup EXIT
  build_image
  start_server
  wait_until_ready
  assert_runner_has_flag
  assert_empty_stop_is_quick
}

main "$@"
