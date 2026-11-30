#!/usr/bin/env bash
# ==============================================================================
# alfheim: Production Stack Preflight & Startup Smoke-Test Runner
# ==============================================================================
# Renders the production .env with alfheim-setup (the env users actually get),
# validates compose.prod.yaml against it for the Lean Core and for every app,
# launches core infrastructure (postgres-core, zitadel, caddy, storage, telemetry),
# polls healthcheck states, asserts DNS resolution, and performs clean teardown.
#
# Usage:
#   ./scripts/test-prod-startup.sh               # Run smoke test and tear down
#   ./scripts/test-prod-startup.sh --keep        # Keep test containers running
#   ./scripts/test-prod-startup.sh --timeout 120 # Custom timeout in seconds
#   ./scripts/test-prod-startup.sh --bind-mounts # Same run, data in host directories
#
# Requires Go to build alfheim-setup from tools/installer, unless
# ALFHEIM_SETUP_BIN points at a built binary. The repository's own .env is
# never read or written.
# ==============================================================================

set -euo pipefail

# ------------------------------------------------------------------------------
# Terminal Formatting
# ------------------------------------------------------------------------------
BOLD="\033[1m"
GREEN="\033[0;32m"
YELLOW="\033[0;33m"
CYAN="\033[0;36m"
RED="\033[0;31m"
DIM="\033[2m"
RESET="\033[0m"

log_info()    { echo -e "${CYAN}▶${RESET}  $*"; }
log_success() { echo -e "${GREEN}✔${RESET}  $*"; }
log_warn()    { echo -e "${YELLOW}⚠${RESET}  $*"; }
log_error()   { echo -e "${RED}✖${RESET}  $*" >&2; }
stage_step()  { echo -e "\n${BOLD}${CYAN}━━━ Stage $1: $2 ━━━${RESET}"; }

# ------------------------------------------------------------------------------
# Paths & Flags
# ------------------------------------------------------------------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
COMPOSE_FILE="${REPO_ROOT}/compose.prod.yaml"
# shellcheck source=lib/docker-socket-gid.sh
source "${SCRIPT_DIR}/lib/docker-socket-gid.sh"

KEEP_CONTAINERS=false
BIND_MOUNTS=false
BIND_ROOT=""
TIMEOUT=180
# WORK_DIR holds the alfheim-setup binary and the rendered env files; ENV_FILE
# is the one the stack is started with, once it exists.
WORK_DIR=""
ENV_FILE=""
SETUP_BIN=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --keep|-k)
      KEEP_CONTAINERS=true
      shift
      ;;
    --bind-mounts)
      BIND_MOUNTS=true
      shift
      ;;
    --timeout|-t)
      TIMEOUT="$2"
      shift 2
      ;;
    -h|--help)
      echo "Usage: $0 [OPTIONS]"
      echo "Options:"
      echo "  --keep, -k       Keep containers running after successful test"
      echo "  --bind-mounts    Store postgres, rustfs and telemetry data in host directories"
      echo "                   (ALFHEIM_*_DATA_PATH) instead of named volumes"
      echo "  --timeout, -t    Maximum wait timeout in seconds (default: 180)"
      echo "  -h, --help       Show this help message"
      exit 0
      ;;
    *)
      log_error "Unknown option: $1"
      exit 1
      ;;
  esac
done

cd "${REPO_ROOT}"

# ------------------------------------------------------------------------------
# Signal & Cleanup Trap
# ------------------------------------------------------------------------------
_SPINNER_PID=""

spin_start() {
  local label="$1"
  local start_time
  start_time=$(date +%s)
  if [[ ! -t 1 ]]; then
    echo -e "  ${CYAN}…${RESET}  ${label}"
    return 0
  fi
  local frames=('⠋' '⠙' '⠹' '⠸' '⠼' '⠴' '⠦' '⠧' '⠇' '⠏')
  (
    local i=0
    while true; do
      local now
      now=$(date +%s)
      local elapsed=$(( now - start_time ))
      printf "\r  ${CYAN}%s${RESET}  %s ${DIM}(%ds)${RESET} " "${frames[$((i % ${#frames[@]}))]}" "$label" "${elapsed}"
      i=$((i + 1))
      sleep 0.1
    done
  ) &
  _SPINNER_PID=$!
  disown "${_SPINNER_PID}" 2>/dev/null || true
}

spin_stop() {
  if [[ -n "${_SPINNER_PID}" ]]; then
    kill "${_SPINNER_PID}" 2>/dev/null || true
    wait "${_SPINNER_PID}" 2>/dev/null || true
    _SPINNER_PID=""
    if [[ ! -t 1 ]]; then
      echo ""
    else
      printf "\r\033[K"
    fi
  fi
}

TEST_SERVICES=(caddy zitadel otel-collector victorialogs victoriametrics rustfs postgres-core)

cleanup() {
  local exit_code=$?
  spin_stop
  if [[ "${KEEP_CONTAINERS}" == "false" ]]; then
    log_info "Tearing down core smoke-test containers..."
    if [[ -n "${ENV_FILE}" ]]; then
      compose down -v >/dev/null 2>&1 || true
    fi
    log_success "Cleaned up test containers and networks"
    remove_bind_root
    [[ -n "${WORK_DIR}" ]] && rm -rf "${WORK_DIR}"
  else
    log_warn "Containers left running (--keep specified); their env file is ${ENV_FILE}"
  fi
  exit "${exit_code}"
}

# compose runs docker compose against compose.prod.yaml with the env file
# alfheim-setup rendered, never the repository's own .env.
compose() {
  docker compose --env-file "${ENV_FILE}" -f "${COMPOSE_FILE}" "$@"
}

# build_setup builds alfheim-setup from this checkout, so the smoke test
# validates the env the installer under test ships.
build_setup() {
  if [[ -n "${ALFHEIM_SETUP_BIN:-}" ]]; then
    SETUP_BIN="${ALFHEIM_SETUP_BIN}"
    return 0
  fi
  if ! command -v go >/dev/null 2>&1; then
    log_error "Go is needed to build alfheim-setup (or set ALFHEIM_SETUP_BIN to a built binary)."
    exit 1
  fi
  SETUP_BIN="${WORK_DIR}/alfheim-setup"
  (cd "${REPO_ROOT}/tools/installer" && go build -o "${SETUP_BIN}" ./cmd/alfheim-setup)
}

# render_env renders a .env with `alfheim-setup --dry-run` for an empty
# installation root (which sees this checkout's compose.prod.yaml and
# infrastructure/ through symlinks, and is never written to) and prints the
# path of the rendered file. A dry run applies the same .env repairs as an
# update, so this is the file an installed or upgraded host runs with.
render_env() {
  local label="$1"; shift
  local root="${WORK_DIR}/${label}/root" tmp="${WORK_DIR}/${label}/tmp" out
  mkdir -p "${root}" "${tmp}"
  ln -s "${COMPOSE_FILE}" "${root}/compose.prod.yaml"
  ln -s "${REPO_ROOT}/infrastructure" "${root}/infrastructure"
  if ! TMPDIR="${tmp}" "${SETUP_BIN}" --dry-run --non-interactive --install-dir "${root}" \
      --domain alfheim.example.test --admin-email ops@example.test "$@" \
      > "${WORK_DIR}/${label}/setup.log" 2>&1; then
    log_error "alfheim-setup --dry-run failed for ${label}:"
    cat "${WORK_DIR}/${label}/setup.log" >&2
    exit 1
  fi
  out="$(find "${tmp}" -maxdepth 1 -type d -name 'alfheim-dry-run-*' | head -n 1)"
  if [[ -z "${out}" || ! -f "${out}/.env" ]]; then
    log_error "alfheim-setup rendered no .env for ${label} (see ${WORK_DIR}/${label}/setup.log)"
    exit 1
  fi
  printf '%s\n' "${out}/.env"
}

# assert_env_ordered fails when a value interpolates a variable the file only
# assigns further down. Compose resolves a .env top to bottom, so such a
# reference silently becomes empty (issue #442). Single-quoted values are
# literal and skipped.
assert_env_ordered() {
  local env_file="$1" label="$2" problems
  problems="$(awk -v q="'" '
    /^[[:space:]]*(#|$)/ { next }
    {
      line = $0
      sub(/^export[[:space:]]+/, "", line)
      eq = index(line, "=")
      if (eq == 0) next
      key = substr(line, 1, eq - 1)
      value = substr(line, eq + 1)
      if (substr(value, 1, 1) != q) {
        rest = value
        while (match(rest, /\$\{?[A-Za-z_][A-Za-z0-9_]*/)) {
          name = substr(rest, RSTART, RLENGTH)
          gsub(/[${]/, "", name)
          if (!(name in assigned)) print "  " key " uses " name " before it is assigned"
          rest = substr(rest, RSTART + RLENGTH)
        }
      }
      assigned[key] = 1
    }' "${env_file}")"
  if [[ -n "${problems}" ]]; then
    log_error "The ${label} .env references variables before assigning them:"
    echo "${problems}" >&2
    exit 1
  fi
  log_success "${label}: every variable is assigned before it is used"
}

# assert_compose_config fails unless `docker compose config` accepts the
# env file without a single "variable is not set" warning, with the compose
# profiles that env file enables.
assert_compose_config() {
  local env_file="$1" label="$2" profiles output
  profiles="$(sed -n 's/^COMPOSE_PROFILES=//p' "${env_file}" | tail -n 1)"
  if ! output="$(COMPOSE_PROFILES="${profiles}" docker compose --env-file "${env_file}" \
      -f "${COMPOSE_FILE}" config --quiet 2>&1)"; then
    log_error "docker compose config rejected the ${label} .env:"
    echo "${output}" >&2
    exit 1
  fi
  if grep -q "variable is not set" <<<"${output}"; then
    log_error "The ${label} .env leaves variables unset (profiles: ${profiles:-none}):"
    grep "variable is not set" <<<"${output}" >&2
    exit 1
  fi
  log_success "${label}: compose.prod.yaml resolves without unset variables (profiles: ${profiles:-none})"
}

# remove_bind_root deletes the host data directories of a --bind-mounts run.
# They are owned by container users, so a throwaway root container removes them.
remove_bind_root() {
  if [[ -n "${BIND_ROOT}" && -d "${BIND_ROOT}" ]]; then
    docker run --rm --network none --user 0:0 -v "${BIND_ROOT}:/data" alpine:3.20 \
      sh -c 'rm -rf /data/* /data/.[!.]* 2>/dev/null || true' >/dev/null 2>&1 || true
    rmdir "${BIND_ROOT}" 2>/dev/null || true
  fi
}

trap cleanup EXIT INT TERM

# ------------------------------------------------------------------------------
# Polling Helper
# ------------------------------------------------------------------------------
wait_for_health() {
  local container="$1"
  local label="$2"
  local max_wait="${3:-120}"
  local elapsed=0
  local status=""

  spin_start "Waiting for ${label} to become healthy …"

  while [[ "${elapsed}" -lt "${max_wait}" ]]; do
    status=$(docker inspect --format='{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "${container}" 2>/dev/null || echo "missing")

    case "${status}" in
      healthy)
        spin_stop
        log_success "${label} is HEALTHY (${elapsed}s)"
        return 0
        ;;
      running)
        # If the container has no healthcheck defined, 'running' is our success condition
        if ! docker inspect --format='{{json .State.Health}}' "${container}" 2>/dev/null | grep -q 'Status'; then
          spin_stop
          log_success "${label} is RUNNING (${elapsed}s)"
          return 0
        fi
        ;;
      unhealthy)
        spin_stop
        log_error "${label} failed healthcheck (UNHEALTHY)!"
        echo -e "${RED}Container logs for ${container}:${RESET}"
        docker logs --tail 40 "${container}" || true
        return 1
        ;;
      exited|dead)
        spin_stop
        log_error "${label} crashed unexpectedly (Status: ${status})!"
        echo -e "${RED}Container logs for ${container}:${RESET}"
        docker logs --tail 40 "${container}" || true
        return 1
        ;;
    esac

    sleep 2
    elapsed=$(( elapsed + 2 ))
  done

  spin_stop
  log_error "Timed out after ${max_wait}s waiting for ${label}."
  docker logs --tail 40 "${container}" || true
  return 1
}

# prepare_zitadel_machinekey ensures the host directory compose bind-mounts
# to Zitadel's /machinekey is writable by the container's own user before
# Zitadel ever starts.
#
# The ghcr.io/zitadel/zitadel image (v2 through v4) runs as uid:gid 1000:1000 (the
# "zitadel" user baked into its /etc/passwd). A bind-mount directory that
# does not exist yet is created by the Docker daemon itself, root-owned —
# not by the container — which denies that user the write it needs to save
# its first-instance bootstrap PAT. The result is a crash loop: the first
# start fails the 03_default_instance migration with
# "open /machinekey/pat.txt: permission denied", and every restart after
# that fails again with Errors.Instance.Domain.AlreadyExists because the
# migration is half-applied.
#
# compose.prod.yaml keeps the installer's bind mount, so the directory has to
# be chowned on the host. Doing that from a throwaway root container (the
# same trick the dev stack's zitadel-machinekey-init one-shot uses on its
# named volume) needs neither sudo nor a world-writable directory, and works
# on Linux and on macOS (Docker Desktop) alike.
prepare_zitadel_machinekey() {
  local dir="${REPO_ROOT}/infrastructure/zitadel/machinekey"
  mkdir -p "${dir}"

  if ! docker run --rm --network none --user 0:0 -v "${dir}:/machinekey" alpine:3.20 \
      chown 1000:1000 /machinekey; then
    log_error "Could not hand ${dir} to Zitadel's container user (uid 1000)."
    exit 1
  fi
}

# prepare_bind_mounts creates the host data directories with the owners the
# containers run as (what alfheim-setup does) and exports the variables
# compose.prod.yaml reads. Owners: postgres 70, rustfs 10001, Victoria* root.
prepare_bind_mounts() {
  BIND_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/alfheim-bind-XXXXXX")"
  mkdir -p "${BIND_ROOT}"/{db,objects,metrics,logs}
  docker run --rm --network none --user 0:0 -v "${BIND_ROOT}:/data" alpine:3.20 sh -c \
    'chown 70:70 /data/db && chmod 700 /data/db && chown 10001:10001 /data/objects && chmod 700 /data/objects && chown 0:0 /data/metrics /data/logs' \
    || { log_error "Could not prepare the bind-mount directories under ${BIND_ROOT}"; exit 1; }
  export ALFHEIM_DB_DATA_PATH="${BIND_ROOT}/db"
  export ALFHEIM_OBJECT_DATA_PATH="${BIND_ROOT}/objects"
  export ALFHEIM_METRICS_DATA_PATH="${BIND_ROOT}/metrics"
  export ALFHEIM_LOGS_DATA_PATH="${BIND_ROOT}/logs"
  log_success "Bind-mount data directories prepared under ${BIND_ROOT}"
}

# assert_bind_mount fails unless the container's destination is a bind mount.
assert_bind_mount() {
  local container="$1" destination="$2" type
  type="$(docker inspect --format "{{range .Mounts}}{{if eq .Destination \"${destination}\"}}{{.Type}}{{end}}{{end}}" "${container}")"
  if [[ "${type}" == "bind" ]]; then
    log_success "${container}:${destination} is a bind mount"
  else
    log_error "${container}:${destination} is mounted as '${type:-nothing}', expected a bind mount"
    exit 1
  fi
}

# ==============================================================================
# Execution Stages
# ==============================================================================
echo -e "\n${BOLD}${CYAN}==============================================================================${RESET}"
echo -e "${BOLD}${CYAN}  Alfheim: Production Startup Smoke-Test & Verification Harness${RESET}"
echo -e "${BOLD}${CYAN}==============================================================================${RESET}\n"

# ------------------------------------------------------------------------------
# Stage 1: Static Configuration & Environment Verification
# ------------------------------------------------------------------------------
stage_step "1/4" "Preflight Configuration & Mount Path Verification"

if [[ "${BIND_MOUNTS}" == "true" ]]; then
  prepare_bind_mounts
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/alfheim-smoke-XXXXXX")"
log_info "Building alfheim-setup from tools/installer..."
build_setup
log_success "alfheim-setup ready: ${SETUP_BIN}"

log_info "Rendering the production .env with alfheim-setup --dry-run..."
LEAN_ENV="$(render_env lean-core --tls internal --apps none)"
ALL_ENV="$(render_env all-apps --tls internal --apps all)"
# The stack below serves this checkout's Caddyfile over plain HTTP on port 80,
# so it starts with a DNS-01 strategy's env, whose CADDY_TLS_DIRECTIVE is
# empty. A dry run never calls the DNS provider, so the token is a stand-in.
ENV_FILE="$(render_env boot --tls hetzner --api-token smoke-test-token --apps all)"

for pair in "Lean Core:${LEAN_ENV}" "All apps:${ALL_ENV}" "Boot:${ENV_FILE}"; do
  assert_env_ordered "${pair#*:}" "${pair%%:*}"
  assert_compose_config "${pair#*:}" "${pair%%:*}"
done

# compose.prod.yaml requires DOCKER_SOCKET_GID for the socket proxy.
if ! ensure_docker_socket_gid "${ENV_FILE}"; then
  log_error "DOCKER_SOCKET_GID is missing from .env and the host docker group id could not be detected."
  exit 1
fi

log_info "Verifying host-mounted config files exist..."
# Zitadel is configured entirely through environment variables and needs no
# host-mounted realm export or provider directory.
REQUIRED_FILES=(
  "infrastructure/caddy/Caddyfile"
  "infrastructure/postgres/init-multiple-dbs.sh"
  "infrastructure/telemetry/collector/config.yaml"
)

for f in "${REQUIRED_FILES[@]}"; do
  full_path="${REPO_ROOT}/${f}"
  if [[ ! -f "$full_path" ]]; then
    log_error "Required config file missing or is directory: ${full_path}"
    exit 1
  fi
  log_success "Verified host mount file: ${f}"
done

# ------------------------------------------------------------------------------
# Stage 2: Staged Core Infrastructure Bring-Up
# ------------------------------------------------------------------------------
stage_step "2/4" "Staged Core Infrastructure Bring-Up"

# Clean up any pre-existing unlabelled networks that could conflict with Compose
ALL_PROD_NETWORKS=(gateway-net infra-net core-net app-chat-net app-pantry-net app-shopping-net app-maintenance-net app-chores-net app-budget-net app-workout-net app-library-net)
for net in "${ALL_PROD_NETWORKS[@]}"; do
  if docker network inspect "$net" >/dev/null 2>&1; then
    label=$(docker network inspect "$net" --format '{{index .Labels "com.docker.compose.network"}}' 2>/dev/null || true)
    if [[ -z "$label" ]]; then
      docker network rm "$net" >/dev/null 2>&1 || true
    fi
  fi
done

log_info "Launching postgres-core and rustfs..."
compose up -d postgres-core rustfs victoriametrics victorialogs otel-collector

wait_for_health "alfheim_postgres_core" "PostgreSQL Core Database" 60
wait_for_health "alfheim_rustfs" "RustFS Central Storage" 30
wait_for_health "victoriametrics" "VictoriaMetrics" 30
wait_for_health "victorialogs" "VictoriaLogs" 30
wait_for_health "otel-collector" "OpenTelemetry Collector" 30

if [[ "${BIND_MOUNTS}" == "true" ]]; then
  assert_bind_mount alfheim_postgres_core /var/lib/postgresql
  assert_bind_mount alfheim_rustfs /data
  assert_bind_mount victoriametrics /victoria-metrics-data
  assert_bind_mount victorialogs /victoria-logs-data
fi

prepare_zitadel_machinekey
log_info "Launching Zitadel Identity Provider (bootstraps first instance on cold start)..."
compose up -d zitadel

wait_for_health "alfheim_zitadel" "Zitadel Identity Provider" "${TIMEOUT}"

# Build Caddy from this checkout instead of pulling the published image: the
# Caddyfile under test may use a module (rate_limit) that an older release
# image lacks, and the image and the Caddyfile ship together.
log_info "Building the Caddy image from infrastructure/caddy..."
compose build caddy

log_info "Launching Caddy Ingress Gateway..."
compose up -d caddy

wait_for_health "alfheim_caddy" "Caddy Ingress Gateway" 30

# ------------------------------------------------------------------------------
# Stage 3: Inter-Service DNS & Network Verification
# ------------------------------------------------------------------------------
stage_step "3/4" "Inter-Service DNS Resolution & Ingress Validation"

log_info "Verifying Zitadel readiness (confirms DB connectivity to postgres-core)..."
if docker exec alfheim_zitadel /app/zitadel ready; then
  log_success "Zitadel reports READY (connected to postgres-core)"
else
  log_error "Zitadel readiness probe failed"
  docker logs --tail 40 alfheim_zitadel || true
  exit 1
fi

log_info "Testing DNS resolution to 'postgres-core' and legacy alias 'postgres-iam' on infra-net..."
for host in postgres-core postgres-iam; do
  if docker run --rm --network infra-net postgres:18-alpine pg_isready -h "${host}" -p 5432 -t 5 >/dev/null 2>&1; then
    log_success "infra-net -> ${host}:5432 resolved and accepting connections"
  else
    log_error "Failed to resolve or reach ${host}:5432 on infra-net"
    exit 1
  fi
done

log_info "Testing Caddy Ingress Gateway /livez healthcheck endpoint..."
CADDY_LIVEZ=$(curl -fsSL http://127.0.0.1:80/livez || echo "FAILED")
if [[ "$CADDY_LIVEZ" == "OK" ]]; then
  log_success "Caddy /livez responded with HTTP 200 (Body: ${CADDY_LIVEZ})"
else
  log_error "Caddy /livez failed or returned: ${CADDY_LIVEZ}"
  exit 1
fi

log_info "Probing Zitadel readiness endpoint via internal service DNS (http://zitadel:8080/debug/ready)..."
if docker exec alfheim_caddy wget -q -T 5 -O /dev/null http://zitadel:8080/debug/ready; then
  log_success "Zitadel /debug/ready responded with HTTP 200 over the container network"
else
  log_error "Zitadel /debug/ready probe failed (expected HTTP 200 from zitadel:8080)"
  exit 1
fi

# ------------------------------------------------------------------------------
# Stage 4: Summary & Success Report
# ------------------------------------------------------------------------------
stage_step "4/4" "Production Readiness Smoke-Test Complete"

echo -e "\n${BOLD}${GREEN}==============================================================================${RESET}"
echo -e "${BOLD}${GREEN}  ✔ Production Infrastructure Core is 100% HEALTHY & READY${RESET}"
echo -e "${BOLD}${GREEN}==============================================================================${RESET}\n"

log_success "Verified: Volume mounts match canonical repository layout"
log_success "Verified: postgres-core and legacy postgres-iam DNS resolution"
log_success "Verified: otel-collector distroless runtime is stable"
log_success "Verified: Caddy ingress /livez health probe operates independently"
log_success "Verified: Zitadel bootstrapped cleanly and serves its readiness endpoint"
echo ""
