#!/usr/bin/env bash
# One entry point for evtest. Uses Go when it is installed, otherwise Docker
# (force one with EVTEST_RUNNER=go|docker).
#
#   ./run.sh demo              end-to-end demo against an in-process mock CPMS
#   ./run.sh demo --buggy      the same against a degraded CPMS (expect FAIL)
#   ./run.sh smoke             mock CPMS + examples/smoke.yaml
#   ./run.sh mock              start the mock CPMS on :9000
#   ./run.sh evtest <args>     any evtest command, e.g. ./run.sh evtest scenarios
#   ./run.sh test              go test ./...
#   ./run.sh build             build ./bin/evtest (Go) or the evtest:local image (Docker)
set -euo pipefail
cd "$(dirname "$0")"

IMAGE=evtest:local

pick_runner() {
  if [ -n "${EVTEST_RUNNER:-}" ]; then echo "$EVTEST_RUNNER"; return; fi
  if command -v go >/dev/null 2>&1; then echo go; return; fi
  if command -v docker >/dev/null 2>&1; then echo docker; return; fi
  cat >&2 <<'MSG'
evtest needs Go (1.24+) or Docker, and neither was found.
  Docker: https://docs.docker.com/get-docker/
  Go:     https://go.dev/dl/   (macOS: brew install go)
MSG
  exit 2
}
RUNNER=$(pick_runner)

docker_image() {
  if [ -z "$(docker images -q "$IMAGE" 2>/dev/null)" ] || [ "${EVTEST_REBUILD:-}" = 1 ]; then
    echo "Building Docker image $IMAGE (first run takes about a minute)..." >&2
  fi
  docker build -q -t "$IMAGE" . >/dev/null
}

# docker_run <extra docker args...> -- <command...>
docker_run() {
  local extra=()
  while [ "$1" != "--" ]; do extra+=("$1"); shift; done
  shift
  local host_dir tty=()
  host_dir=$(pwd -W 2>/dev/null || pwd) # Git Bash on Windows needs a Windows path
  if [ -t 0 ] && [ -t 1 ]; then tty=(-it); fi
  local user=()
  if [ "$(uname -s)" = Linux ]; then user=(--user "$(id -u):$(id -g)"); fi
  # ${a[@]+"${a[@]}"} keeps empty arrays working under `set -u` in bash 3.2 (macOS).
  MSYS_NO_PATHCONV=1 docker run --rm ${tty[@]+"${tty[@]}"} ${user[@]+"${user[@]}"} \
    -v "$host_dir:/work" -w /work ${extra[@]+"${extra[@]}"} "$@"
}

# evtest <args...>: run the CLI with the selected runner.
evtest() {
  if [ "$RUNNER" = go ]; then
    go run ./cmd/evtest "$@"
  else
    docker_image
    docker_run -- "$IMAGE" "$@"
  fi
}

# with_mock <evtest args...>: start the mock CPMS, run evtest, stop the mock.
with_mock() {
  if [ "$RUNNER" = go ]; then
    mkdir -p bin
    go build -o bin/evtest ./cmd/evtest
    ./bin/evtest mock-cpms --addr 127.0.0.1:9000 --ping-interval 10s >/dev/null &
    local mock=$!
    trap 'kill $mock 2>/dev/null || true' EXIT
    sleep 1
    CPMS_URL=ws://127.0.0.1:9000/ocpp ./bin/evtest "$@"
  else
    docker_image
    docker_run -e CPMS_URL=ws://127.0.0.1:9000/ocpp --entrypoint sh -- "$IMAGE" -c \
      'evtest mock-cpms --addr 127.0.0.1:9000 --ping-interval 10s >/dev/null & sleep 1; exec evtest "$@"' evtest "$@"
  fi
}

cmd=${1:-help}
shift || true
case "$cmd" in
  demo)   evtest demo "$@" ;;
  smoke)  with_mock run -f examples/smoke.yaml "$@" ;;
  mock)
    if [ "$RUNNER" = go ]; then go run ./cmd/evtest mock-cpms --addr :9000 "$@"
    else docker_image; docker_run -p 9000:9000 -- "$IMAGE" mock-cpms --addr :9000 "$@"; fi ;;
  evtest) evtest "$@" ;;
  test)
    if [ "$RUNNER" = go ]; then go test ./... "$@"
    else docker_run -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod -- golang:1.24 go test ./... "$@"; fi ;;
  build)
    if [ "$RUNNER" = go ]; then mkdir -p bin && go build -o bin/evtest ./cmd/evtest && echo "built bin/evtest"
    else EVTEST_REBUILD=1 docker_image && echo "built image $IMAGE"; fi ;;
  help|-h|--help) sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//' ;;
  *) echo "unknown command: $cmd (try ./run.sh help)" >&2; exit 2 ;;
esac
