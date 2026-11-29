#!/usr/bin/env bash
# ==============================================================================
# alfheim: Bootstrap Installer
# ==============================================================================
# Downloads the alfheim-setup binary matching this host's architecture, the
# static stack assets it needs alongside it, verifies their checksums and
# hands over to the binary.
#
#   curl -fsSL https://raw.githubusercontent.com/KroegerLeif/Alfheim/main/install.sh | bash
#
# Every argument is forwarded to alfheim-setup, so a headless install reads:
#
#   curl -fsSL .../install.sh | bash -s -- --non-interactive --domain example.com --tls internal
#
# By default only *stable* releases are installed. Tags marked as pre-releases
# (-rc, -beta, -alpha) are never picked up automatically; opt into them with
# ALFHEIM_CHANNEL=prerelease, or pin an exact tag with ALFHEIM_VERSION.
# ==============================================================================

set -euo pipefail

REPO="${ALFHEIM_REPO:-KroegerLeif/Alfheim}"
VERSION="${ALFHEIM_VERSION:-latest}"
CHANNEL="${ALFHEIM_CHANNEL:-stable}"
BINARY="alfheim-setup"
SELF_URL="https://raw.githubusercontent.com/${REPO}/main/install.sh"

BOLD="\033[1m"; GREEN="\033[0;32m"; CYAN="\033[0;36m"; RED="\033[0;31m"; RESET="\033[0m"
log_info()    { printf "${CYAN}▶${RESET}  %s\n" "$*"; }
log_success() { printf "${GREEN}✔${RESET}  %s\n" "$*"; }
log_error()   { printf "${RED}✖${RESET}  %s\n" "$*" >&2; }

# Reports whether a controlling terminal can actually be opened. /dev/tty
# exists on a CI runner too, but opening it fails there, and a failed
# `exec < /dev/tty` would end this script.
tty_available() { { : < /dev/tty; } 2>/dev/null; }

# Verifies file against the checksum SHA256SUMS lists under name. Shared by
# the binary download and the standalone stack assets below.
verify_checksum() {
  local file="$1" name="$2" sums="$3" expected actual
  expected="$(grep " ${name}\$" "${sums}" | awk '{print $1}' | head -n 1)"
  if [[ -z "${expected}" ]]; then
    log_error "SHA256SUMS does not list ${name}. Refusing to use an unverified file."
    exit 1
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "${file}" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${file}" | awk '{print $1}')"
  else
    log_error "Neither sha256sum nor shasum is available. Refusing to use an unverified file."
    exit 1
  fi
  if [[ "${expected}" != "${actual}" ]]; then
    log_error "Checksum mismatch for ${name}."
    log_error "  expected ${expected}"
    log_error "  actual   ${actual}"
    exit 1
  fi
}

# ------------------------------------------------------------------------------
# Cleanup
# ------------------------------------------------------------------------------
WORKDIR=""
# Returns 0 unconditionally: as the EXIT trap, its own status would otherwise
# become the script's exit status on paths that fall off the end.
cleanup() { [[ -n "${WORKDIR}" && -d "${WORKDIR}" ]] && rm -rf "${WORKDIR}"; return 0; }
trap cleanup EXIT

# ------------------------------------------------------------------------------
# 1. Prerequisites
# ------------------------------------------------------------------------------
for tool in curl uname mktemp; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    log_error "${tool} is required but was not found."
    exit 1
  fi
done

# ------------------------------------------------------------------------------
# 1b. Re-exec from a file when piped
# ------------------------------------------------------------------------------
# `curl | bash` feeds this script to bash on fd 0 (`bash -s`). Section 5 below
# needs to reattach fd 0 to the controlling terminal so the wizard gets a TTY,
# but bash also reads the *remainder of this script* from fd 0 while it is
# still running from a pipe. Redirecting fd 0 there yanks script parsing out
# from under bash: everything after that point is read from the terminal
# instead of from the script, and whatever the user has typed or buffered
# gets executed as a shell command.
#
# Downloading a copy of this script to disk and re-executing bash on that
# file moves script parsing off fd 0 entirely, so the later `exec < /dev/tty`
# no longer disturbs it. The env var guards against re-downloading forever
# once we are already running from that file.
#
# A script started from a file (`bash install.sh`) is already parsed from
# that file, so it is not re-downloaded.
if [[ ! -t 0 && -z "${_ALFHEIM_INSTALL_REEXEC:-}" && ! -f "${BASH_SOURCE[0]:-}" ]]; then
  SELF_COPY="$(mktemp)"
  if ! curl -fsSL "${SELF_URL}" -o "${SELF_COPY}"; then
    log_error "Could not download a local copy of install.sh from ${SELF_URL}."
    exit 1
  fi
  export _ALFHEIM_INSTALL_REEXEC=1
  exec bash "${SELF_COPY}" "$@"
fi

# ------------------------------------------------------------------------------
# 1c. Detect update mode
# ------------------------------------------------------------------------------
# An owner's one-liner for every later release is:
#
#   curl -fsSL .../install.sh | ALFHEIM_VERSION=vX.Y.Z bash -s -- update
#
# which this script recognises by the leading "update" argument alone (it is
# simply forwarded to alfheim-setup like every other argument). ALFHEIM_UPDATE=1
# is the same switch for a caller that would rather not depend on argument
# order, and an existing installation with no arguments at all is treated the
# same way, so re-running this exact one-liner from cron or a shell alias
# keeps working without editing it first.
UPDATE_MODE=0
if [[ "${ALFHEIM_UPDATE:-0}" == "1" ]]; then
  UPDATE_MODE=1
fi
if [[ $# -gt 0 && "$1" == "update" ]]; then
  UPDATE_MODE=1
fi
if [[ ${UPDATE_MODE} -eq 0 && $# -eq 0 && -f .alfheim.installed ]]; then
  UPDATE_MODE=1
fi

# ------------------------------------------------------------------------------
# 2. Detect platform
# ------------------------------------------------------------------------------
os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "${os}" in
  linux) ;;
  darwin)
    # On macOS the containers run in the Linux VM of Docker Desktop or
    # OrbStack; alfheim-setup only drives `docker compose` against it, so
    # that is the one prerequisite to check before downloading anything.
    if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
      log_error "On macOS Alfheim needs Docker Desktop or OrbStack with 'docker compose'."
      log_error "Install and start one of them, check 'docker compose version', then run this again."
      exit 1
    fi
    ;;
  *)
    log_error "Alfheim installs onto Linux or macOS hosts; this system reports '${os}'."
    exit 1
    ;;
esac

case "$(uname -m)" in
  x86_64|amd64)  arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *)
    log_error "Unsupported architecture: $(uname -m). Only amd64 and arm64 are released."
    exit 1
    ;;
esac
log_success "Detected ${os}/${arch}"

# ------------------------------------------------------------------------------
# 3. Resolve the release
# ------------------------------------------------------------------------------
API="https://api.github.com/repos/${REPO}"

# Both helpers swallow curl failures so that "no such release" and "GitHub is
# unreachable" arrive here the same way: as empty output. Under `pipefail` an
# unguarded curl would abort the script before we could explain anything.
tag_from() {
  { curl -fsSL "$1" 2>/dev/null || true; } \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
    | head -n 1
}

# /releases/latest excludes pre-releases; /releases lists newest first and
# includes them. Drafts are invisible to unauthenticated callers.
latest_stable()     { tag_from "${API}/releases/latest"; }
latest_prerelease() { tag_from "${API}/releases?per_page=1"; }

if [[ "${VERSION}" == "latest" ]]; then
  case "${CHANNEL}" in
    stable)
      log_info "Resolving the latest stable release of ${REPO}..."
      VERSION="$(latest_stable)"
      if [[ -z "${VERSION}" ]]; then
        candidate="$(latest_prerelease)"
        if [[ -n "${candidate}" ]]; then
          log_error "${REPO} has no stable release yet — only pre-releases, which are"
          log_error "never installed automatically. The newest one is ${candidate}."
          log_error ""
          log_error "To install it anyway, pick one of:"
          log_error "  curl -fsSL ${SELF_URL} | ALFHEIM_CHANNEL=prerelease bash"
          log_error "  curl -fsSL ${SELF_URL} | ALFHEIM_VERSION=${candidate} bash"
        else
          log_error "${REPO} has published no releases, or the GitHub API is unreachable."
          log_error "Check your network, or set ALFHEIM_REPO if you are installing from a fork."
        fi
        exit 1
      fi
      ;;
    prerelease)
      log_info "Resolving the latest release of ${REPO}, pre-releases included..."
      VERSION="$(latest_prerelease)"
      if [[ -z "${VERSION}" ]]; then
        log_error "${REPO} has published no releases, or the GitHub API is unreachable."
        log_error "Check your network, or set ALFHEIM_VERSION to pin an exact tag."
        exit 1
      fi
      ;;
    *)
      log_error "Unknown ALFHEIM_CHANNEL '${CHANNEL}'. Use 'stable' (default) or 'prerelease'."
      exit 1
      ;;
  esac
fi
log_success "Installing ${BINARY} ${VERSION}"

ASSET="${BINARY}_${os}_${arch}"
# ALFHEIM_RELEASE_BASE_URL serves the release assets from somewhere else, for
# example a local directory the end-to-end CI job serves over HTTP. The
# checksums are verified exactly the same way.
BASE_URL="${ALFHEIM_RELEASE_BASE_URL:-https://github.com/${REPO}/releases/download/${VERSION}}"

# ------------------------------------------------------------------------------
# 4. Download and verify
# ------------------------------------------------------------------------------
WORKDIR="$(mktemp -d)"
log_info "Downloading ${ASSET}..."
if ! curl -fsSL "${BASE_URL}/${ASSET}" -o "${WORKDIR}/${BINARY}"; then
  log_error "Download failed: ${BASE_URL}/${ASSET}"
  exit 1
fi

log_info "Verifying checksum..."
if curl -fsSL "${BASE_URL}/SHA256SUMS" -o "${WORKDIR}/SHA256SUMS" 2>/dev/null; then
  verify_checksum "${WORKDIR}/${BINARY}" "${ASSET}" "${WORKDIR}/SHA256SUMS"
  log_success "Checksum verified"
else
  log_error "SHA256SUMS could not be downloaded. Refusing to run an unverified binary."
  exit 1
fi

chmod +x "${WORKDIR}/${BINARY}"

# ------------------------------------------------------------------------------
# 4b. Standalone stack assets
# ------------------------------------------------------------------------------
# alfheim-setup only ever writes .env and the Caddyfile (see
# tools/installer/internal/features/templating); compose.prod.yaml and the
# static config/init files it bind-mounts are expected to already sit on
# disk. That holds when setup runs inside a checked-out repository, but never
# for this curl | bash flow, which starts from an empty directory. Fetch them
# the same way as the binary, verified against the same SHA256SUMS, so a
# standalone install has everything `docker compose` will look for.
if [[ ! -f compose.prod.yaml ]]; then
  log_info "Fetching the production stack definition..."
  fetch_stack_asset() {
    local asset="$1" dest="$2"
    mkdir -p "$(dirname "${dest}")"
    if ! curl -fsSL "${BASE_URL}/${asset}" -o "${WORKDIR}/${asset}"; then
      log_error "Download failed: ${BASE_URL}/${asset}"
      exit 1
    fi
    verify_checksum "${WORKDIR}/${asset}" "${asset}" "${WORKDIR}/SHA256SUMS"
    mv "${WORKDIR}/${asset}" "${dest}"
  }
  fetch_stack_asset compose.prod.yaml compose.prod.yaml
  fetch_stack_asset otelcol-config.yaml infrastructure/telemetry/collector/config.yaml
  fetch_stack_asset init-multiple-dbs.sh infrastructure/postgres/init-multiple-dbs.sh
  chmod +x infrastructure/postgres/init-multiple-dbs.sh
  fetch_stack_asset vector.toml infrastructure/telemetry/vector/vector.toml
  fetch_stack_asset victoriametrics-scrape.yml infrastructure/telemetry/victoriametrics/scrape.yml
  # alfheim-setup update itself re-fetches and verifies this on every later
  # release; shipping it on a fresh install too means it works right away
  # without waiting for the first update.
  fetch_stack_asset verify-stack.sh scripts/verify-stack.sh
  chmod +x scripts/verify-stack.sh
  # Bind-mount sources for the private root CA (--tls internal). They ship no
  # files; creating them here keeps Docker from creating them root-owned.
  mkdir -p infrastructure/ca infrastructure/caddy/pki
  log_success "Stack assets verified"
fi

# ------------------------------------------------------------------------------
# 5. Hand over
# ------------------------------------------------------------------------------
if [[ ${UPDATE_MODE} -eq 1 ]]; then
  # alfheim-setup update fetches and verifies its own copy of the stack
  # assets for ${VERSION} (backing up whatever is on disk first), so it must
  # not be told to update to whatever this script's binary download happened
  # to resolve to via "latest" or via a stray leading "update" argument.
  forward_args=("$@")
  if [[ ${#forward_args[@]} -gt 0 && "${forward_args[0]}" == "update" ]]; then
    forward_args=("${forward_args[@]:1}")
  fi
  printf "\n${BOLD}Updating Alfheim to ${VERSION}...${RESET}\n\n"
  # Under "curl ... | bash" stdin is the pipe, so the confirmation prompt
  # would read EOF and abort. Reattach the terminal like the install path.
  if [[ ! -t 0 ]] && tty_available; then
    exec < /dev/tty
  fi
  exec "${WORKDIR}/${BINARY}" update --version "${VERSION}" "${forward_args[@]}"
fi

printf "\n${BOLD}Starting the Alfheim setup wizard...${RESET}\n\n"

# When this script is piped into bash, stdin is the pipe rather than the
# terminal, and the interactive wizard would see no TTY and exit immediately.
# Reattaching stdin to the controlling terminal is what makes
# "curl ... | bash" work with a full-screen TUI.
if [[ ! -t 0 ]] && tty_available; then
  exec < /dev/tty
fi

# exec replaces this shell, so the EXIT trap never fires and WORKDIR survives
# for the binary to run from. The directory lives under /tmp and is reclaimed
# by the system; cleaning it here would delete the binary we are about to run.
exec "${WORKDIR}/${BINARY}" "$@"
