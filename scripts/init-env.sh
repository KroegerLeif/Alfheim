#!/usr/bin/env bash
# ==============================================================================
# alfheim: Development Environment Initialization & Secret Generator
# ==============================================================================
# Generates the .env of the local development stack (scripts/up.sh) from
# .env.example with cryptographically strong random passwords, encryption keys,
# and single-root URL derivation for all frontend and API microservice endpoints.
#
# Development only: a production .env comes from alfheim-setup
# (tools/installer), and scripts/test-prod-startup.sh tests compose.prod.yaml
# against the .env alfheim-setup renders, never against this script's output.
#
# Usage:
#   ./scripts/init-env.sh                                   # Interactive mode
#   ./scripts/init-env.sh --auto                            # Non-interactive generation (default: https://alfheim.loegien.de)
#   ./scripts/init-env.sh --base-url https://my.os          # Set base URL non-interactively
#   ./scripts/init-env.sh --domain my.os                    # Set target domain (backwards compatible)
#   ./scripts/init-env.sh -f / --force                      # Overwrite existing .env
# ==============================================================================

set -euo pipefail

# Everything this script creates (the .env with all generated secrets) must be
# readable by the owner only, from the moment it exists.
umask 077

# ------------------------------------------------------------------------------
# Terminal Formatting & UI Utilities
# ------------------------------------------------------------------------------
BOLD="\033[1m"
GREEN="\033[0;32m"
YELLOW="\033[0;33m"
CYAN="\033[0;36m"
MAGENTA="\033[0;35m"
RED="\033[0;31m"
DIM="\033[2m"
RESET="\033[0m"

log_info()    { echo -e "${CYAN}▶${RESET}  $*"; }
log_success() { echo -e "${GREEN}✔${RESET}  $*"; }
log_warn()    { echo -e "${YELLOW}⚠${RESET}  $*"; }
log_error()   { echo -e "${RED}✖${RESET}  $*" >&2; }

# ------------------------------------------------------------------------------
# Resolve Working & Template Paths
# ------------------------------------------------------------------------------
TARGET_DIR="${ALFHEIM_INSTALL_DIR:-$(pwd)}"
TEMPLATE_FILE="${TARGET_DIR}/.env.example"
OUTPUT_FILE="${TARGET_DIR}/.env"

# If running inside repo or external directory, fallback to script directory parent
if [[ ! -f "$TEMPLATE_FILE" ]]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
  if [[ -f "${REPO_ROOT}/.env.example" ]]; then
    TEMPLATE_FILE="${REPO_ROOT}/.env.example"
    OUTPUT_FILE="${TARGET_DIR}/.env"
  fi
fi

# DOCKER_SOCKET_GID detection shared with up.sh and test-prod-startup.sh.
# shellcheck source=lib/docker-socket-gid.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/docker-socket-gid.sh"

# ------------------------------------------------------------------------------
# Cryptographic Random Generators
# ------------------------------------------------------------------------------
# Minimum length of every generated secret, in characters.
readonly MIN_SECRET_LENGTH=32

# random_alnum prints exactly <length> random characters from [a-zA-Z0-9] read
# from /dev/urandom. It fails (instead of falling back to anything guessable)
# when the system cannot supply them.
random_alnum() {
  local length="$1" out
  # base64 of 3x the bytes always holds >= length alphanumerics after the
  # '+', '/' and '=' characters are dropped; the pipeline is not truncated by
  # head, so no SIGPIPE can make pipefail report a spurious failure.
  out="$(head -c "$((length * 3))" /dev/urandom | base64 | LC_ALL=C tr -dc 'a-zA-Z0-9')" || true
  if (( ${#out} < length )); then
    log_error "Could not read ${length} random characters from /dev/urandom."
    return 1
  fi
  printf '%s' "${out:0:length}"
}

# generate_secret prints a random alphanumeric secret of at least
# MIN_SECRET_LENGTH characters (shorter requests are raised to the minimum).
generate_secret() {
  local length="${1:-$MIN_SECRET_LENGTH}"
  if (( length < MIN_SECRET_LENGTH )); then
    length="$MIN_SECRET_LENGTH"
  fi
  if command -v openssl >/dev/null 2>&1; then
    local out
    out="$(openssl rand -hex "$(((length + 1) / 2))")" || return 1
    printf '%s' "${out:0:length}"
  else
    random_alnum "$length"
  fi
}

generate_base64_32() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -base64 32
  else
    head -c 32 /dev/urandom | base64 | tr -d '\n'
  fi
}

# Zitadel requires a masterkey that is exactly 32 bytes long.
generate_masterkey() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 16
  else
    random_alnum 32
  fi
}

# Zitadel's default password complexity policy requires at least one uppercase
# letter, one lowercase letter, one digit and one symbol. Prefixing a random
# base with "Aa1!" guarantees all four classes are present.
generate_zitadel_password() {
  local base
  base="$(generate_secret 32)" || return 1
  printf 'Aa1!%s' "$base"
}

# urlencode percent-encodes its argument (RFC 3986), used for
# GRAFANA_SIGNOUT_REDIRECT_URL's post_logout_redirect_uri query parameter.
# Mirrors what the Go installer does with url.QueryEscape in env.tmpl.
urlencode() {
  local string="$1" length=${#1} pos c encoded=""
  for (( pos = 0; pos < length; pos++ )); do
    c="${string:$pos:1}"
    case "$c" in
      [-_.~a-zA-Z0-9]) encoded+="$c" ;;
      *) printf -v c '%%%02X' "'$c"; encoded+="$c" ;;
    esac
  done
  printf '%s' "$encoded"
}

# ------------------------------------------------------------------------------
# Example Secret Replacement
# ------------------------------------------------------------------------------
# A key is secret-like when its name matches this pattern. It mirrors
# secretKeyPattern in tools/installer/internal/features/security/policy_test.go.
readonly SECRET_KEY_RE='^[A-Z0-9_]*(PASSWORD|SECRET|MASTERKEY|ENCRYPTION_KEY|TOKEN)[A-Z0-9_]*$'

# Secret-shaped keys that are not credentials (allowedUngenerated in the same
# test): the key version labels must keep their example values.
readonly NON_SECRET_KEYS=" CHAT_ENCRYPTION_KEY_ID INTEGRATIONS_ENCRYPTION_KEY_ID "

# Keys that must hold the same value as another key (mirror:source), because
# compose wires both to one credential.
readonly SECRET_MIRRORS=(
  "ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORD:ZITADEL_ADMIN_PASSWORD"
  "S3_SECRET_KEY:S3_ROOT_PASSWORD"
)

# env_value prints the last value of <key> in <file> without surrounding quotes.
env_value() {
  local file="$1" key="$2" line
  line="$(grep -E "^${key}=" "$file" | tail -n 1)" || true
  line="${line#*=}"
  line="${line%\"}"; line="${line#\"}"
  line="${line%\'}"; line="${line#\'}"
  printf '%s' "$line"
}

# set_env_value replaces every <key>= line in <file> with <key>=<value>. awk
# reads the value from the environment, so no character in it is special.
set_env_value() {
  local file="$1" key="$2" value="$3" tmp
  tmp="$(mktemp "${file}.XXXXXX")"
  KEY="$key" VALUE="$value" awk '
    index($0, ENVIRON["KEY"] "=") == 1 { print ENVIRON["KEY"] "=" ENVIRON["VALUE"]; next }
    { print }
  ' "$file" > "$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$file"
}

# bootstrap_pat_expiry prints the expiry for the PAT Zitadel creates for the
# provisioning machine user on first init: one week from now, in UTC.
# `alfheim-setup provision` revokes that PAT on its first run (issue #789).
bootstrap_pat_expiry() {
  date -u -d '+7 days' +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -v+7d +%Y-%m-%dT%H:%M:%SZ
}

# ensure_bootstrap_pat_expiry fills ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE in
# <file> when it is missing, empty or already past; compose.prod.yaml requires
# it, and Zitadel refuses to create an already expired PAT on first init (a
# reused .env against a fresh database). Same-format UTC timestamps compare
# correctly as strings. Returns 1 when the value was left alone.
ensure_bootstrap_pat_expiry() {
  local file="$1" current
  current="$(env_value "$file" ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE)"
  if [[ -n "${current}" && ! "${current}" < "$(date -u +%Y-%m-%dT%H:%M:%SZ)" ]]; then
    return 1
  fi
  if grep -q '^ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE=' "$file"; then
    set_env_value "$file" ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE "$(bootstrap_pat_expiry)"
  else
    printf 'ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE=%s\n' "$(bootstrap_pat_expiry)" >> "$file"
  fi
}

# generate_for_key prints a fresh value in the format <key> needs.
generate_for_key() {
  case "$1" in
    ZITADEL_MASTERKEY) generate_masterkey ;;
    ZITADEL_ADMIN_PASSWORD) generate_zitadel_password ;;
    CHAT_ENCRYPTION_KEY|INTEGRATIONS_ENCRYPTION_KEY) generate_base64_32 ;;
    ALFHEIM_INTERNAL_TOKEN|CHAT_ATTACHMENT_URL_SECRET) generate_secret 64 ;;
    *) generate_secret 32 ;;
  esac
}

# replace_example_secrets regenerates every secret-like key in <env-file> that
# still holds its <template> value, so no well-known placeholder survives. A
# value the user changed is never touched, which makes the step idempotent.
# Keys whose example value is empty (operator-supplied tokens), a ${...}
# reference or __PROVISIONED__ (filled in by alfheim-setup provision) are
# skipped. Only key names are printed, never values.
replace_example_secrets() {
  local env_file="$1" template="$2"
  local line key example current old fresh pair mirror src
  local replaced=()

  while IFS= read -r line; do
    [[ "$line" =~ ^([A-Z0-9_]+)=(.*)$ ]] || continue
    key="${BASH_REMATCH[1]}"
    example="${BASH_REMATCH[2]}"
    [[ "$key" =~ $SECRET_KEY_RE ]] || continue
    [[ "$NON_SECRET_KEYS" == *" $key "* ]] && continue
    case "$example" in
      ""|'${'*|__PROVISIONED__) continue ;;
    esac
    grep -qE "^${key}=" "$env_file" || continue
    current="$(env_value "$env_file" "$key")"
    [[ "$current" == "$example" ]] || continue

    old="$current"
    fresh="$(generate_for_key "$key")" || return 1
    set_env_value "$env_file" "$key" "$fresh"
    replaced+=("$key")

    for pair in "${SECRET_MIRRORS[@]}"; do
      mirror="${pair%%:*}"
      src="${pair##*:}"
      if [[ "$src" == "$key" ]] && grep -qE "^${mirror}=" "$env_file" \
        && [[ "$(env_value "$env_file" "$mirror")" == "$old" ]]; then
        set_env_value "$env_file" "$mirror" "$fresh"
        replaced+=("$mirror")
      fi
    done
  done < "$template"

  if (( ${#replaced[@]} > 0 )); then
    log_warn "Replaced ${#replaced[@]} example secret(s) in $(basename "$env_file"): ${replaced[*]}"
    log_warn "A stack that already ran with the old values needs a clean reset to pick them up."
  fi
}

# ------------------------------------------------------------------------------
# CLI Arguments Parsing
# ------------------------------------------------------------------------------
AUTO_MODE=false
FORCE=false
CUSTOM_BASE_URL=""
CUSTOM_DOMAIN=""
CUSTOM_ADMIN_EMAIL=""
CUSTOM_REGISTRY=""
CUSTOM_REPO=""
CUSTOM_TAG=""

show_help() {
  cat << USAGE
Usage: $(basename "$0") [OPTIONS]

Options:
  -a, --auto                  Run non-interactively and generate secure defaults
  -b, --base-url <url>        Configure root base URL (default: https://alfheim.loegien.de)
  -d, --domain <domain>       Configure domain / host (backwards compatible)
  -e, --admin-email <email>   Zitadel administrator e-mail / login name (default: admin@<domain>)
  -r, --registry <registry>   Configure container registry (auto-derived from Git remote if omitted)
  --repo <repo>               Configure image repository (auto-derived from Git remote if omitted)
  --tag <tag>                 Configure container image tag (default: latest)
  -f, --force                 Overwrite existing .env file
  -h, --help                  Show this help message
USAGE
  exit 0
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -a|--auto)
      AUTO_MODE=true
      shift
      ;;
    -b|--base-url)
      CUSTOM_BASE_URL="$2"
      shift 2
      ;;
    --base-url=*)
      CUSTOM_BASE_URL="${1#*=}"
      shift
      ;;
    -d|--domain)
      CUSTOM_DOMAIN="$2"
      shift 2
      ;;
    --domain=*)
      CUSTOM_DOMAIN="${1#*=}"
      shift
      ;;
    -e|--admin-email)
      CUSTOM_ADMIN_EMAIL="$2"
      shift 2
      ;;
    --admin-email=*)
      CUSTOM_ADMIN_EMAIL="${1#*=}"
      shift
      ;;
    -r|--registry|--image-registry)
      CUSTOM_REGISTRY="$2"
      shift 2
      ;;
    --registry=*|--image-registry=*)
      CUSTOM_REGISTRY="${1#*=}"
      shift
      ;;
    --repo|--image-repo)
      CUSTOM_REPO="$2"
      shift 2
      ;;
    --repo=*|--image-repo=*)
      CUSTOM_REPO="${1#*=}"
      shift
      ;;
    --tag|--image-tag)
      CUSTOM_TAG="$2"
      shift 2
      ;;
    --tag=*|--image-tag=*)
      CUSTOM_TAG="${1#*=}"
      shift
      ;;
    -f|--force)
      FORCE=true
      shift
      ;;
    -h|--help)
      show_help
      ;;
    *)
      log_error "Unknown option: $1"
      show_help
      ;;
  esac
done

# ------------------------------------------------------------------------------
# Verification & Prerequisites
# ------------------------------------------------------------------------------
if [[ ! -f "$TEMPLATE_FILE" ]]; then
  log_error "Template file '$TEMPLATE_FILE' not found!"
  exit 1
fi

# ------------------------------------------------------------------------------
# Legacy Environment Migration
# ------------------------------------------------------------------------------
migrate_existing_env() {
  local env_file="$1"
  local migrated=false

  # 1. Migrate legacy database host: postgres-iam -> postgres-core
  if grep -q "postgres-iam" "$env_file"; then
    sed -i.bak -e 's|postgres-iam|postgres-core|g' "$env_file" && rm -f "${env_file}.bak"
    migrated=true
    log_warn "Migrated legacy database host 'postgres-iam' -> 'postgres-core' in $(basename "$env_file")"
  fi

  # 2. Migrate legacy IAM database name & user
  if grep -qE '^KC_DB_URL=.*keycloak_db' "$env_file"; then
    sed -i.bak -e 's|/keycloak_db|/alfheim_iam|g' "$env_file" && rm -f "${env_file}.bak"
    migrated=true
    log_warn "Migrated legacy IAM database 'keycloak_db' -> 'alfheim_iam' in $(basename "$env_file")"
  fi
  if grep -qE '^KC_DB_USERNAME=alfheim_admin' "$env_file"; then
    sed -i.bak -e 's|^KC_DB_USERNAME=alfheim_admin|KC_DB_USERNAME=iam_user|g' "$env_file" && rm -f "${env_file}.bak"
    migrated=true
    log_warn "Migrated legacy KC_DB_USERNAME 'alfheim_admin' -> 'iam_user' in $(basename "$env_file")"
  fi
  if grep -qE '^POSTGRES_DB=keycloak_db' "$env_file"; then
    sed -i.bak -e 's|^POSTGRES_DB=keycloak_db|POSTGRES_DB=postgres|g' "$env_file" && rm -f "${env_file}.bak"
    migrated=true
  fi

  # 3. Migrate legacy app database names
  local legacy_dbs=(
    "DASHBOARD_POSTGRES_DB=dashboard_db:DASHBOARD_POSTGRES_DB=alfheim_dashboard"
    "PANTRY_POSTGRES_DB=pantry:PANTRY_POSTGRES_DB=alfheim_pantry"
    "SHOPPING_POSTGRES_DB=shopping:SHOPPING_POSTGRES_DB=alfheim_shopping"
    "MAINTENANCE_POSTGRES_DB=maintenance:MAINTENANCE_POSTGRES_DB=alfheim_maintenance"
    "CHORES_POSTGRES_DB=chores:CHORES_POSTGRES_DB=alfheim_chores"
    "BUDGET_POSTGRES_DB=budget:BUDGET_POSTGRES_DB=alfheim_budget"
    "CHAT_POSTGRES_DB=chat_db:CHAT_POSTGRES_DB=alfheim_chat"
    "WORKOUT_POSTGRES_DB=workout:WORKOUT_POSTGRES_DB=alfheim_workout"
    "LIBRARY_POSTGRES_DB=library:LIBRARY_POSTGRES_DB=alfheim_library"
  )

  for pair in "${legacy_dbs[@]}"; do
    local old_val="${pair%%:*}"
    local new_val="${pair##*:}"
    if grep -q "^${old_val}" "$env_file"; then
      sed -i.bak -e "s|^${old_val}|${new_val}|g" "$env_file" && rm -f "${env_file}.bak"
      migrated=true
    fi
  done

  # 4. Migrate legacy app database users (postgres -> <app>_user)
  local legacy_users=(
    "DASHBOARD_POSTGRES_USER=postgres:DASHBOARD_POSTGRES_USER=dashboard_user"
    "PANTRY_POSTGRES_USER=postgres:PANTRY_POSTGRES_USER=pantry_user"
    "SHOPPING_POSTGRES_USER=postgres:SHOPPING_POSTGRES_USER=shopping_user"
    "MAINTENANCE_POSTGRES_USER=postgres:MAINTENANCE_POSTGRES_USER=maintenance_user"
    "CHORES_POSTGRES_USER=postgres:CHORES_POSTGRES_USER=chores_user"
    "BUDGET_POSTGRES_USER=postgres:BUDGET_POSTGRES_USER=budget_user"
    "CHAT_POSTGRES_USER=postgres:CHAT_POSTGRES_USER=chat_user"
    "WORKOUT_POSTGRES_USER=postgres:WORKOUT_POSTGRES_USER=workout_user"
    "LIBRARY_POSTGRES_USER=postgres:LIBRARY_POSTGRES_USER=library_user"
  )

  for pair in "${legacy_users[@]}"; do
    local old_user="${pair%%:*}"
    local new_user="${pair##*:}"
    if grep -q "^${old_user}" "$env_file"; then
      sed -i.bak -e "s|^${old_user}|${new_user}|g" "$env_file" && rm -f "${env_file}.bak"
      migrated=true
    fi
  done

  # 5. Inject Zitadel provisioning keys compose.prod.yaml now requires
  #     (issue #452), if this .env predates them. Only appended when absent,
  #     so an already-provisioned value (a real client id/secret) is never
  #     touched.
  if ! grep -q "^ZITADEL_ADMIN_EMAIL=" "$env_file"; then
    echo "ZITADEL_ADMIN_EMAIL=admin@$(grep -E '^DOMAIN=' "$env_file" | tail -n 1 | cut -d= -f2-)" >> "$env_file"
    migrated=true
    log_warn "Added missing ZITADEL_ADMIN_EMAIL to $(basename "$env_file"); review and adjust it."
  fi
  if ! grep -q "^ZITADEL_BOOTSTRAP_USERNAME=" "$env_file"; then
    printf "ZITADEL_BOOTSTRAP_USERNAME=bootstrap\nZITADEL_BOOTSTRAP_PAT=\n" >> "$env_file"
    migrated=true
  fi
  if ensure_bootstrap_pat_expiry "$env_file"; then
    migrated=true
  fi
  if ! grep -q "^ZITADEL_PROJECT_ID=" "$env_file"; then
    echo "ZITADEL_PROJECT_ID=__PROVISIONED__" >> "$env_file"
    migrated=true
  fi
  if ! grep -q "^ALFHEIM_WEB_CLIENT_ID=" "$env_file"; then
    echo "ALFHEIM_WEB_CLIENT_ID=__PROVISIONED__" >> "$env_file"
    migrated=true
  fi
  if ! grep -q "^GRAFANA_SIGNOUT_REDIRECT_URL=" "$env_file"; then
    echo "GRAFANA_SIGNOUT_REDIRECT_URL=__PROVISIONED__" >> "$env_file"
    migrated=true
  fi

  # 5c. Household app (core/household). Appended only when absent, and the
  #     internal token only filled when empty, so existing values survive a
  #     re-run. A fresh password here is fine: household-db-init applies it
  #     to household_user on every start.
  if ! grep -q "^HOUSEHOLD_POSTGRES_USER=" "$env_file"; then
    echo "HOUSEHOLD_POSTGRES_USER=household_user" >> "$env_file"
    migrated=true
  fi
  if ! grep -q "^HOUSEHOLD_POSTGRES_DB=" "$env_file"; then
    echo "HOUSEHOLD_POSTGRES_DB=alfheim_household" >> "$env_file"
    migrated=true
  fi
  if ! grep -q "^HOUSEHOLD_POSTGRES_PASSWORD=" "$env_file"; then
    local household_pw
    household_pw="$(generate_secret 32)"
    echo "HOUSEHOLD_POSTGRES_PASSWORD=${household_pw}" >> "$env_file"
    migrated=true
  fi
  # An empty value or the .env.example placeholder counts as missing.
  if ! grep -qE "^ALFHEIM_INTERNAL_TOKEN=.+" "$env_file" \
    || grep -qxF "ALFHEIM_INTERNAL_TOKEN=change-me-internal-token" "$env_file"; then
    local internal_token
    internal_token="$(generate_secret 64)"
    if grep -q "^ALFHEIM_INTERNAL_TOKEN=" "$env_file"; then
      sed -i.bak -e "s|^ALFHEIM_INTERNAL_TOKEN=.*|ALFHEIM_INTERNAL_TOKEN=${internal_token}|" "$env_file" && rm -f "${env_file}.bak"
    else
      echo "ALFHEIM_INTERNAL_TOKEN=${internal_token}" >> "$env_file"
    fi
    migrated=true
    log_warn "Generated missing ALFHEIM_INTERNAL_TOKEN in $(basename "$env_file")"
  fi
  # Signs the short-lived chat attachment download URLs; compose.prod.yaml requires it.
  if ! grep -qE "^CHAT_ATTACHMENT_URL_SECRET=.+" "$env_file"; then
    local attachment_secret
    attachment_secret="$(generate_secret 64)"
    if grep -q "^CHAT_ATTACHMENT_URL_SECRET=" "$env_file"; then
      sed -i.bak -e "s|^CHAT_ATTACHMENT_URL_SECRET=.*|CHAT_ATTACHMENT_URL_SECRET=${attachment_secret}|" "$env_file" && rm -f "${env_file}.bak"
    else
      echo "CHAT_ATTACHMENT_URL_SECRET=${attachment_secret}" >> "$env_file"
    fi
    migrated=true
    log_warn "Generated missing CHAT_ATTACHMENT_URL_SECRET in $(basename "$env_file")"
  fi

  # 6. Rename legacy identity-provider variables (issue #358).
  #    ADR 0003 replaced Keycloak with Zitadel; the variable names followed in
  #    this release. Old names are rewritten in place so existing installations
  #    keep booting after an upgrade.
  local legacy_auth_vars=(
    "KEYCLOAK_PUBLIC_URL:OIDC_ISSUER_URL"
    "KEYCLOAK_PUBLIC_ISSUER:OIDC_ISSUER_URL"
    "KEYCLOAK_BASE_URL:OIDC_INTERNAL_URL"
    "KEYCLOAK_URL:OIDC_INTERNAL_URL"
    "KEYCLOAK_JWKS_URL:OIDC_JWKS_URL"
    "NEXT_PUBLIC_KEYCLOAK_URL:NEXT_PUBLIC_OIDC_ISSUER"
  )
  for pair in "${legacy_auth_vars[@]}"; do
    local old_var="${pair%%:*}"
    local new_var="${pair##*:}"
    if grep -qE "^${old_var}=" "$env_file" && ! grep -qE "^${new_var}=" "$env_file"; then
      sed -i.bak -e "s|^${old_var}=|${new_var}=|" "$env_file" && rm -f "${env_file}.bak"
      migrated=true
      log_warn "Renamed legacy auth variable '${old_var}' -> '${new_var}' in $(basename "$env_file")"
    elif grep -qE "^${old_var}=" "$env_file"; then
      sed -i.bak -e "/^${old_var}=/d" "$env_file" && rm -f "${env_file}.bak"
      migrated=true
      log_warn "Dropped legacy auth variable '${old_var}' (superseded by '${new_var}') in $(basename "$env_file")"
    fi
  done

  # 7. KEYCLOAK_REALM has no Zitadel equivalent: the JWKS URI comes from discovery.
  if grep -qE "^KEYCLOAK_REALM=" "$env_file"; then
    sed -i.bak -e "/^KEYCLOAK_REALM=/d" "$env_file" && rm -f "${env_file}.bak"
    migrated=true
    log_warn "Dropped obsolete 'KEYCLOAK_REALM' (Zitadel has no realms) in $(basename "$env_file")"
  fi

  # 8. Drop the old per-app NEXT_PUBLIC_*_API_URL / NEXT_PUBLIC_API_GATEWAY_URL
  #    values. They pointed at ${ALFHEIM_BASE_URL}/api/..., which Caddy does
  #    not route (e.g. /api/api/v1 -> 404); compose now derives every
  #    frontend's API URL from ALFHEIM_BASE_URL instead.
  local api_url_re='^NEXT_PUBLIC_((PANTRY|SHOPPING|CHORES|MAINTENANCE|CHAT|DASHBOARD|WORKOUT|LIBRARY|BUDGET)_API_URL|API_GATEWAY_URL)='
  if grep -qE "$api_url_re" "$env_file"; then
    sed -E -i.bak -e "/${api_url_re}/d" "$env_file" && rm -f "${env_file}.bak"
    migrated=true
    log_warn "Dropped obsolete NEXT_PUBLIC_*_API_URL entries (now derived from ALFHEIM_BASE_URL) in $(basename "$env_file")"
  fi

  # 6. Host docker group id for the socket proxy in compose.prod.yaml. Older
  #    .env files predate it; a value that already exists is never changed.
  if ! grep -qE '^DOCKER_SOCKET_GID=[0-9]+[[:space:]]*$' "$env_file"; then
    if ! ensure_docker_socket_gid "$env_file"; then
      exit 1
    fi
    log_success "Set DOCKER_SOCKET_GID in $(basename "$env_file") from the host docker socket."
  fi

  if [[ "$migrated" == true ]]; then
    log_success "Successfully migrated legacy database configuration in $(basename "$env_file")"
  fi
}

if [[ -f "$OUTPUT_FILE" && "$FORCE" != true ]]; then
  log_warn "Target environment file '$OUTPUT_FILE' already exists."
  migrate_existing_env "$OUTPUT_FILE"
  replace_example_secrets "$OUTPUT_FILE" "$TEMPLATE_FILE"
  if [[ "$AUTO_MODE" == true ]]; then
    log_info "Keeping every other existing secret. Use --force to regenerate all of them."
    exit 0
  fi
  read -r -p "Do you want to overwrite it? [y/N] " response
  if [[ ! "$response" =~ ^[yY](es)?$ ]]; then
    log_info "Aborted. Existing .env preserved."
    exit 0
  fi
fi

echo -e "\n${BOLD}${MAGENTA}==============================================================================${RESET}"
echo -e "${BOLD}${CYAN}  Alfheim: Production Secret & Environment Initializer${RESET}"
echo -e "${BOLD}${MAGENTA}==============================================================================${RESET}\n"

# ------------------------------------------------------------------------------
# Base URL & Domain Derivation
# ------------------------------------------------------------------------------
DEFAULT_BASE_URL="https://alfheim.loegien.de"
BASE_URL=""

if [[ -n "${CUSTOM_BASE_URL}" ]]; then
  BASE_URL="$CUSTOM_BASE_URL"
elif [[ -n "${CUSTOM_DOMAIN}" ]]; then
  if [[ "$CUSTOM_DOMAIN" =~ ^https?:// ]]; then
    BASE_URL="$CUSTOM_DOMAIN"
  else
    BASE_URL="https://${CUSTOM_DOMAIN}"
  fi
elif [[ "$AUTO_MODE" == false ]]; then
  read -r -p "Enter root Base URL [default: ${DEFAULT_BASE_URL}]: " user_url
  if [[ -n "$user_url" ]]; then
    BASE_URL="$user_url"
  else
    BASE_URL="${ALFHEIM_BASE_URL:-$DEFAULT_BASE_URL}"
  fi
else
  BASE_URL="${ALFHEIM_BASE_URL:-$DEFAULT_BASE_URL}"
fi

# Strip trailing slashes
BASE_URL="${BASE_URL%/}"

# Ensure scheme is present (default to https://)
if [[ ! "$BASE_URL" =~ ^https?:// ]]; then
  BASE_URL="https://${BASE_URL}"
fi

# Parse scheme
if [[ "$BASE_URL" =~ ^(https?):// ]]; then
  SCHEME="${BASH_REMATCH[1]}"
else
  SCHEME="https"
fi

# Extract host and optional port
HOST_PORT="${BASE_URL#*://}"
HOST_PORT="${HOST_PORT%%/*}"
HOST_HEADER="$HOST_PORT"

# Extract naked hostname without port for domain calculations
NAKED_HOST="${HOST_HEADER%%:*}"

# Derive apex domain
if [[ "$NAKED_HOST" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  # IPv4 address
  DOMAIN="$NAKED_HOST"
else
  DOT_COUNT=$(awk -F. '{print NF-1}' <<< "$NAKED_HOST")
  if [[ "$DOT_COUNT" -ge 2 ]]; then
    # e.g. alfheim.loegien.de -> loegien.de
    DOMAIN=$(echo "$NAKED_HOST" | sed -E 's/^[^.]+\.//')
  else
    # e.g. loegien.de or localhost
    DOMAIN="$NAKED_HOST"
  fi
fi

log_info "Configuring Base URL:    ${BOLD}${BASE_URL}${RESET}"
log_info "Derived Host Header:     ${BOLD}${HOST_HEADER}${RESET}"
log_info "Derived Apex Domain:     ${BOLD}${DOMAIN}${RESET}"

# ------------------------------------------------------------------------------
# Administrator E-mail — this is also the Zitadel login name
# (ZITADEL_ADMIN_USER=ZITADEL_ADMIN_EMAIL), so the operator logs in with the
# address they entered instead of guessing an admin@auth.<domain> name.
# ------------------------------------------------------------------------------
DEFAULT_ADMIN_EMAIL="admin@${DOMAIN}"
if [[ -n "${CUSTOM_ADMIN_EMAIL}" ]]; then
  ZITADEL_ADMIN_EMAIL="$CUSTOM_ADMIN_EMAIL"
elif [[ "$AUTO_MODE" == false ]]; then
  read -r -p "Administrator e-mail [default: ${DEFAULT_ADMIN_EMAIL}]: " user_email
  ZITADEL_ADMIN_EMAIL="${user_email:-${ALFHEIM_ADMIN_EMAIL:-$DEFAULT_ADMIN_EMAIL}}"
else
  ZITADEL_ADMIN_EMAIL="${ALFHEIM_ADMIN_EMAIL:-$DEFAULT_ADMIN_EMAIL}"
fi
log_info "Configuring Admin E-mail: ${BOLD}${ZITADEL_ADMIN_EMAIL}${RESET}"

# ------------------------------------------------------------------------------
# OIDC Issuer Derivation (Zitadel is served on its own dedicated auth.* host)
#
# The derived host must be one infrastructure/caddy/compose.yml declares as a
# gateway-net alias, because backends resolve the issuer over Docker DNS to
# fetch the discovery document at startup.
# ------------------------------------------------------------------------------
if [[ "$NAKED_HOST" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ || "$NAKED_HOST" == "localhost" ]]; then
  AUTH_HOST="${NAKED_HOST}"
elif [[ "$NAKED_HOST" == *.localhost ]]; then
  # Local development: the *.localhost aliases are full hostnames, so the apex
  # (loegien.localhost) is not routed — auth.alfheim.loegien.localhost is.
  AUTH_HOST="auth.${NAKED_HOST}"
else
  AUTH_HOST="auth.${DOMAIN}"
fi
OIDC_ISSUER_URL="${SCHEME}://${AUTH_HOST}"
# Zitadel sets a token's audience to the provisioned project id (plus each
# authorised client id), not a custom string, so this placeholder is written
# now and overwritten by `alfheim-setup provision` (scripts/up.sh) once the
# project actually exists, the same way env.tmpl renders it for a production
# install.
ZITADEL_PROJECT_ID="__PROVISIONED__"
OIDC_AUDIENCE="__PROVISIONED__"
ALFHEIM_WEB_CLIENT_ID="__PROVISIONED__"

# Zitadel mints tokens for whatever EXTERNALDOMAIN it is told, so it has to be
# the issuer host itself; a disagreement here breaks every token validation.
ZITADEL_EXTERNALDOMAIN="${AUTH_HOST}"
if [[ "$SCHEME" == "https" ]]; then
  ZITADEL_EXTERNALSECURE="true"
  ZITADEL_EXTERNALPORT="443"
else
  ZITADEL_EXTERNALSECURE="false"
  ZITADEL_EXTERNALPORT="80"
fi

log_info "Derived OIDC Issuer URL: ${BOLD}${OIDC_ISSUER_URL}${RESET}"

# URL-encoded ${BASE_URL}/grafana/login, used as Zitadel's end_session
# post_logout_redirect_uri query parameter (compose.prod.yaml).
GRAFANA_SIGNOUT_REDIRECT_URL="$(urlencode "${BASE_URL}/grafana/login")"

# ------------------------------------------------------------------------------
# Image Registry & Repository Derivation
# ------------------------------------------------------------------------------
DEFAULT_REGISTRY="ghcr.io"
DEFAULT_REPO="kroegerleif/alfheim"
DEFAULT_TAG="latest"

IMAGE_REGISTRY="${CUSTOM_REGISTRY:-${IMAGE_REGISTRY:-}}"
IMAGE_REPO="${CUSTOM_REPO:-${IMAGE_REPO:-}}"
IMAGE_TAG="${CUSTOM_TAG:-${IMAGE_TAG:-$DEFAULT_TAG}}"

# Auto-derive registry and repo from Git remote if missing
if [[ -z "$IMAGE_REGISTRY" || -z "$IMAGE_REPO" ]]; then
  if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    GIT_REMOTE_URL=$(git remote get-url origin 2>/dev/null || git config --get remote.origin.url 2>/dev/null || echo "")
    if [[ -n "$GIT_REMOTE_URL" ]]; then
      # Strip protocol / prefix
      CLEAN_REMOTE="${GIT_REMOTE_URL#*://}"
      CLEAN_REMOTE="${CLEAN_REMOTE#git@}"
      CLEAN_REMOTE="${CLEAN_REMOTE%.git}"
      CLEAN_REMOTE="${CLEAN_REMOTE/://}"

      # Extract host and repository path
      REMOTE_HOST="${CLEAN_REMOTE%%/*}"
      REMOTE_PATH="${CLEAN_REMOTE#*/}"
      REMOTE_PATH_LOWER=$(echo "$REMOTE_PATH" | tr '[:upper:]' '[:lower:]')

      if [[ -z "$IMAGE_REGISTRY" ]]; then
        case "$REMOTE_HOST" in
          github.com)
            IMAGE_REGISTRY="ghcr.io"
            ;;
          gitlab.com)
            IMAGE_REGISTRY="registry.gitlab.com"
            ;;
          *)
            IMAGE_REGISTRY="$REMOTE_HOST"
            ;;
        esac
      fi

      if [[ -z "$IMAGE_REPO" && -n "$REMOTE_PATH_LOWER" ]]; then
        IMAGE_REPO="$REMOTE_PATH_LOWER"
      fi
    fi
  fi
fi

# Fallbacks if still unset
IMAGE_REGISTRY="${IMAGE_REGISTRY:-$DEFAULT_REGISTRY}"
IMAGE_REPO="${IMAGE_REPO:-$DEFAULT_REPO}"

log_info "Configuring Registry:    ${BOLD}${IMAGE_REGISTRY}${RESET}"
log_info "Configuring Repository:  ${BOLD}${IMAGE_REPO}${RESET}"
log_info "Configuring Image Tag:   ${BOLD}${IMAGE_TAG}${RESET}"
log_info "Generating cryptographically secure secrets..."

# Generate Secrets
ZITADEL_MASTERKEY="$(generate_masterkey)"
ZITADEL_ADMIN_PW="$(generate_zitadel_password)"
POSTGRES_IAM_PW="$(generate_secret 32)"
S3_PW="$(generate_secret 32)"
DASHBOARD_PW="$(generate_secret 32)"
HOUSEHOLD_PW="$(generate_secret 32)"
INTERNAL_TOKEN="$(generate_secret 64)"
CHAT_ATTACHMENT_URL_SECRET="$(generate_secret 64)"
PANTRY_PW="$(generate_secret 32)"
SHOPPING_PW="$(generate_secret 32)"
MAINTENANCE_PW="$(generate_secret 32)"
CHORES_PW="$(generate_secret 32)"
BUDGET_PW="$(generate_secret 32)"
CHAT_PW="$(generate_secret 32)"
CHAT_ENC_KEY="$(generate_base64_32)"
INTEGRATIONS_ENC_KEY="$(generate_base64_32)"
WORKOUT_PW="$(generate_secret 32)"
LIBRARY_PW="$(generate_secret 32)"
GRAFANA_PW="$(generate_secret 32)"

# Build .env from template with variable replacement
sed \
  -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=${POSTGRES_IAM_PW}|" \
  -e "s|^ZITADEL_MASTERKEY=.*|ZITADEL_MASTERKEY=${ZITADEL_MASTERKEY}|" \
  -e "s|^ZITADEL_ADMIN_EMAIL=.*|ZITADEL_ADMIN_EMAIL=${ZITADEL_ADMIN_EMAIL}|" \
  -e "s|^ZITADEL_ADMIN_USER=.*|ZITADEL_ADMIN_USER=${ZITADEL_ADMIN_EMAIL}|" \
  -e "s|^ZITADEL_ADMIN_PASSWORD=.*|ZITADEL_ADMIN_PASSWORD=${ZITADEL_ADMIN_PW}|" \
  -e "s|^ZITADEL_FIRSTINSTANCE_ORG_HUMAN_USERNAME=.*|ZITADEL_FIRSTINSTANCE_ORG_HUMAN_USERNAME=\${ZITADEL_ADMIN_USER}|" \
  -e "s|^ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORD=.*|ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORD=${ZITADEL_ADMIN_PW}|" \
  -e "s|^ZITADEL_DB_PASSWORD=.*|ZITADEL_DB_PASSWORD=${POSTGRES_IAM_PW}|" \
  -e "s|^ZITADEL_EXTERNALDOMAIN=.*|ZITADEL_EXTERNALDOMAIN=${ZITADEL_EXTERNALDOMAIN}|" \
  -e "s|^ZITADEL_EXTERNALPORT=.*|ZITADEL_EXTERNALPORT=${ZITADEL_EXTERNALPORT}|" \
  -e "s|^ZITADEL_EXTERNALSECURE=.*|ZITADEL_EXTERNALSECURE=${ZITADEL_EXTERNALSECURE}|" \
  -e "s|^S3_ROOT_PASSWORD=.*|S3_ROOT_PASSWORD=${S3_PW}|" \
  -e "s|^S3_SECRET_KEY=.*|S3_SECRET_KEY=${S3_PW}|" \
  -e "s|^DASHBOARD_POSTGRES_PASSWORD=.*|DASHBOARD_POSTGRES_PASSWORD=${DASHBOARD_PW}|" \
  -e "s|^HOUSEHOLD_POSTGRES_PASSWORD=.*|HOUSEHOLD_POSTGRES_PASSWORD=${HOUSEHOLD_PW}|" \
  -e "s|^ALFHEIM_INTERNAL_TOKEN=.*|ALFHEIM_INTERNAL_TOKEN=${INTERNAL_TOKEN}|" \
  -e "s|^CHAT_ATTACHMENT_URL_SECRET=.*|CHAT_ATTACHMENT_URL_SECRET=${CHAT_ATTACHMENT_URL_SECRET}|" \
  -e "s|^PANTRY_POSTGRES_PASSWORD=.*|PANTRY_POSTGRES_PASSWORD=${PANTRY_PW}|" \
  -e "s|^SHOPPING_POSTGRES_PASSWORD=.*|SHOPPING_POSTGRES_PASSWORD=${SHOPPING_PW}|" \
  -e "s|^MAINTENANCE_POSTGRES_PASSWORD=.*|MAINTENANCE_POSTGRES_PASSWORD=${MAINTENANCE_PW}|" \
  -e "s|^CHORES_POSTGRES_PASSWORD=.*|CHORES_POSTGRES_PASSWORD=${CHORES_PW}|" \
  -e "s|^BUDGET_POSTGRES_PASSWORD=.*|BUDGET_POSTGRES_PASSWORD=${BUDGET_PW}|" \
  -e "s|^CHAT_POSTGRES_PASSWORD=.*|CHAT_POSTGRES_PASSWORD=${CHAT_PW}|" \
  -e "s|^CHAT_ENCRYPTION_KEY=.*|CHAT_ENCRYPTION_KEY=${CHAT_ENC_KEY}|" \
  -e "s|^INTEGRATIONS_ENCRYPTION_KEY=.*|INTEGRATIONS_ENCRYPTION_KEY=${INTEGRATIONS_ENC_KEY}|" \
  -e "s|^WORKOUT_POSTGRES_PASSWORD=.*|WORKOUT_POSTGRES_PASSWORD=${WORKOUT_PW}|" \
  -e "s|^LIBRARY_POSTGRES_PASSWORD=.*|LIBRARY_POSTGRES_PASSWORD=${LIBRARY_PW}|" \
  -e "s|^GRAFANA_ADMIN_PASSWORD=.*|GRAFANA_ADMIN_PASSWORD=${GRAFANA_PW}|" \
  -e "s|^GRAFANA_SIGNOUT_REDIRECT_URL=.*|GRAFANA_SIGNOUT_REDIRECT_URL=${GRAFANA_SIGNOUT_REDIRECT_URL}|" \
  -e "s|^ALFHEIM_BASE_URL=.*|ALFHEIM_BASE_URL=${BASE_URL}|" \
  -e "s|^DOMAIN=.*|DOMAIN=${DOMAIN}|" \
  -e "s|^HOST_HEADER=.*|HOST_HEADER=${HOST_HEADER}|" \
  -e "s|^ALFHEIM_HOST=.*|ALFHEIM_HOST=${HOST_HEADER}|" \
  -e "s|^CADDY_TLS_DIRECTIVE=.*|CADDY_TLS_DIRECTIVE=${CADDY_TLS_DIRECTIVE:-}|" \
  -e "s|^IMAGE_REGISTRY=.*|IMAGE_REGISTRY=${IMAGE_REGISTRY}|" \
  -e "s|^IMAGE_REPO=.*|IMAGE_REPO=${IMAGE_REPO}|" \
  -e "s|^IMAGE_TAG=.*|IMAGE_TAG=${IMAGE_TAG}|" \
  -e "s|^NEXT_PUBLIC_FRONTEND_URL=.*|NEXT_PUBLIC_FRONTEND_URL=\${ALFHEIM_BASE_URL}|" \
  -e "s|^OIDC_ISSUER_URL=.*|OIDC_ISSUER_URL=${OIDC_ISSUER_URL}|" \
  -e "s|^ZITADEL_PROJECT_ID=.*|ZITADEL_PROJECT_ID=${ZITADEL_PROJECT_ID}|" \
  -e "s|^OIDC_AUDIENCE=.*|OIDC_AUDIENCE=${OIDC_AUDIENCE}|" \
  -e "s|^ALFHEIM_WEB_CLIENT_ID=.*|ALFHEIM_WEB_CLIENT_ID=${ALFHEIM_WEB_CLIENT_ID}|" \
  -e "s|^NEXT_PUBLIC_OIDC_ISSUER=.*|NEXT_PUBLIC_OIDC_ISSUER=${OIDC_ISSUER_URL}|" \
  -e "s|^S3_PUBLIC_URL=.*|S3_PUBLIC_URL=${BASE_URL}/storage|" \
  "$TEMPLATE_FILE" > "$OUTPUT_FILE"

# Fallback injection if template was missing base URL keys
if ! grep -q '^ALFHEIM_BASE_URL=' "$OUTPUT_FILE"; then
  printf "\nALFHEIM_BASE_URL=%s\nDOMAIN=%s\nHOST_HEADER=%s\n" "${BASE_URL}" "${DOMAIN}" "${HOST_HEADER}" >> "$OUTPUT_FILE"
fi

if ! grep -q '^IMAGE_REGISTRY=' "$OUTPUT_FILE"; then
  printf "IMAGE_REGISTRY=%s\nIMAGE_REPO=%s\nIMAGE_TAG=%s\n" "${IMAGE_REGISTRY}" "${IMAGE_REPO}" "${IMAGE_TAG}" >> "$OUTPUT_FILE"
fi

# Fallback injection if the template was missing the Zitadel provisioning
# keys compose.prod.yaml now requires (an older .env.example checked out
# from a stale template would otherwise render a .env docker compose refuses
# to load).
if ! grep -q '^ZITADEL_ADMIN_EMAIL=' "$OUTPUT_FILE"; then
  printf "ZITADEL_ADMIN_EMAIL=%s\n" "${ZITADEL_ADMIN_EMAIL}" >> "$OUTPUT_FILE"
fi
if ! grep -q '^ZITADEL_BOOTSTRAP_USERNAME=' "$OUTPUT_FILE"; then
  printf "ZITADEL_BOOTSTRAP_USERNAME=bootstrap\nZITADEL_BOOTSTRAP_PAT=\n" >> "$OUTPUT_FILE"
fi
ensure_bootstrap_pat_expiry "$OUTPUT_FILE" || true
if ! grep -q '^ZITADEL_PROJECT_ID=' "$OUTPUT_FILE"; then
  printf "ZITADEL_PROJECT_ID=%s\n" "${ZITADEL_PROJECT_ID}" >> "$OUTPUT_FILE"
fi
if ! grep -q '^ALFHEIM_WEB_CLIENT_ID=' "$OUTPUT_FILE"; then
  printf "ALFHEIM_WEB_CLIENT_ID=%s\n" "${ALFHEIM_WEB_CLIENT_ID}" >> "$OUTPUT_FILE"
fi
if ! grep -q '^GRAFANA_OIDC_CLIENT_ID=' "$OUTPUT_FILE"; then
  printf "GRAFANA_OIDC_CLIENT_ID=__PROVISIONED__\nGRAFANA_OIDC_CLIENT_SECRET=__PROVISIONED__\n" >> "$OUTPUT_FILE"
fi
if ! grep -q '^INTEGRATIONS_CLIENT_ID=' "$OUTPUT_FILE"; then
  printf "INTEGRATIONS_PRINCIPAL_ID=__PROVISIONED__\nINTEGRATIONS_CLIENT_ID=__PROVISIONED__\nINTEGRATIONS_CLIENT_SECRET=__PROVISIONED__\n" >> "$OUTPUT_FILE"
fi
if ! grep -q '^GRAFANA_SIGNOUT_REDIRECT_URL=' "$OUTPUT_FILE"; then
  printf "GRAFANA_SIGNOUT_REDIRECT_URL=%s\n" "${GRAFANA_SIGNOUT_REDIRECT_URL}" >> "$OUTPUT_FILE"
fi

if ! grep -q '^HOUSEHOLD_POSTGRES_PASSWORD=' "$OUTPUT_FILE"; then
  printf "HOUSEHOLD_POSTGRES_USER=household_user\nHOUSEHOLD_POSTGRES_PASSWORD=%s\nHOUSEHOLD_POSTGRES_DB=alfheim_household\n" "${HOUSEHOLD_PW}" >> "$OUTPUT_FILE"
fi
if ! grep -q '^ALFHEIM_INTERNAL_TOKEN=' "$OUTPUT_FILE"; then
  printf "ALFHEIM_INTERNAL_TOKEN=%s\n" "${INTERNAL_TOKEN}" >> "$OUTPUT_FILE"
fi
if ! grep -q '^CHAT_ATTACHMENT_URL_SECRET=' "$OUTPUT_FILE"; then
  printf "CHAT_ATTACHMENT_URL_SECRET=%s\n" "${CHAT_ATTACHMENT_URL_SECRET}" >> "$OUTPUT_FILE"
fi

# Host docker group id for the socket proxy in compose.prod.yaml. The template
# ships a generic placeholder (999) that is not host specific, so it is dropped
# and the detected id is written instead.
sed -i.bak -e '/^DOCKER_SOCKET_GID=/d' "$OUTPUT_FILE" && rm -f "${OUTPUT_FILE}.bak"
if ! ensure_docker_socket_gid "$OUTPUT_FILE"; then
  exit 1
fi

# Safety net for a secret-like key added to .env.example without a matching
# sed rule above: it must not ship with its public example value.
replace_example_secrets "$OUTPUT_FILE" "$TEMPLATE_FILE"

# Restrict file permissions to current user only (0600)
chmod 600 "$OUTPUT_FILE"

log_success "Production environment file generated: ${BOLD}${OUTPUT_FILE}${RESET}"
log_success "File permissions set to 0600 (owner read/write only)"

echo -e "\n${BOLD}Generated Credentials & URL Summary (Stored in .env):${RESET}"
echo -e "  Base URL:                  ${CYAN}${BASE_URL}${RESET}"
echo -e "  Host Header:               ${CYAN}${HOST_HEADER}${RESET}"
echo -e "  Domain:                    ${CYAN}${DOMAIN}${RESET}"
echo -e "  OIDC Issuer URL (Zitadel): ${CYAN}${OIDC_ISSUER_URL}${RESET}"
echo -e "  OIDC Audience:             ${CYAN}${OIDC_AUDIENCE}${RESET}"
echo -e "  Zitadel Admin E-mail:      ${CYAN}${ZITADEL_ADMIN_EMAIL}${RESET}"
echo -e "  Zitadel Admin Password:    ${DIM}stored in ${OUTPUT_FILE} as ZITADEL_ADMIN_PASSWORD${RESET}"
echo -e "  Zitadel Masterkey:         ${DIM}${ZITADEL_MASTERKEY:0:8}...${RESET}"
echo -e "  Grafana Admin User:        ${CYAN}admin${RESET}"
echo -e "  Grafana Admin Password:    ${DIM}stored in ${OUTPUT_FILE} as GRAFANA_ADMIN_PASSWORD${RESET}"
echo -e "  Chat AES-256 Key:          ${DIM}${CHAT_ENC_KEY:0:8}...${RESET}"
echo -e "  Integrations AES-256 Key:  ${DIM}${INTEGRATIONS_ENC_KEY:0:8}...${RESET}"
echo ""
