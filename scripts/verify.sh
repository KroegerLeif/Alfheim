#!/usr/bin/env bash
# ==============================================================================
# alfheim: Local Quality Gate & Pre-Flight Verification Runner
# ==============================================================================
# Automates comprehensive static analysis, linting, formatting, type checking,
# test execution, and security scans across all monorepo stacks.
#
# Usage:
#   ./scripts/verify.sh          # Runs all verification gates (--all)
#   ./scripts/verify.sh --all    # Runs Python, Go, Frontend, Security, and Smoke tests
#   ./scripts/verify.sh --python # Runs Ruff, Ty, and Pytest (apps and packages/backend-shared)
#   ./scripts/verify.sh --go     # Runs Go tests, race detector and coverage gates (incl. tools/installer)
#   ./scripts/verify.sh --frontend # Runs TSC typecheck, ESLint and Vitest suites with coverage floors
#   ./scripts/verify.sh --security # Runs secret leakage scans and non-mutating pre-commit checks
#   ./scripts/verify.sh --smoke  # Runs production compose startup smoke test (--prod-startup)
#
# Options:
#   --allow-missing-gitleaks     # Warn instead of failing --security when gitleaks
#                                # is not installed (constrained environments only)
# ==============================================================================

set -euo pipefail

# ------------------------------------------------------------------------------
# Terminal Colors & UI Utilities
# ------------------------------------------------------------------------------
BOLD="\033[1m"
GREEN="\033[0;32m"
RED="\033[0;31m"
YELLOW="\033[0;33m"
CYAN="\033[0;36m"
MAGENTA="\033[0;35m"
NC="\033[0m"

log_banner() {
    echo -e "\n${BOLD}${MAGENTA}==============================================================================${NC}"
    echo -e "${BOLD}${CYAN}  $1${NC}"
    echo -e "${BOLD}${MAGENTA}==============================================================================${NC}\n"
}

log_section() {
    echo -e "\n${BOLD}${CYAN}==>${NC} ${BOLD}$1${NC}"
}

log_success() {
    echo -e "${GREEN}✔ $1${NC}"
}

log_fail() {
    echo -e "${RED}✖ $1${NC}" >&2
}

log_warn() {
    echo -e "${YELLOW}▲ $1${NC}"
}

# Resolve Workspace Root Directory
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

# Flags
RUN_PYTHON=false
RUN_GO=false
RUN_FRONTEND=false
RUN_SECURITY=false
RUN_SMOKE=false
ALLOW_MISSING_GITLEAKS=false
USAGE="Usage: ./scripts/verify.sh [--all | --python | --go | --frontend | --security | --smoke | --prod-startup] [--allow-missing-gitleaks]"

# Argument Parsing
if [[ $# -eq 0 ]]; then
    RUN_PYTHON=true
    RUN_GO=true
    RUN_FRONTEND=true
    RUN_SECURITY=true
fi

while [[ $# -gt 0 ]]; do
    case "$1" in
        --all)
            RUN_PYTHON=true
            RUN_GO=true
            RUN_FRONTEND=true
            RUN_SECURITY=true
            RUN_SMOKE=true
            shift
            ;;
        --python)
            RUN_PYTHON=true
            shift
            ;;
        --go)
            RUN_GO=true
            shift
            ;;
        --frontend)
            RUN_FRONTEND=true
            shift
            ;;
        --security)
            RUN_SECURITY=true
            shift
            ;;
        --smoke|--prod-startup)
            RUN_SMOKE=true
            shift
            ;;
        --allow-missing-gitleaks)
            ALLOW_MISSING_GITLEAKS=true
            shift
            ;;
        -h|--help)
            echo "$USAGE"
            exit 0
            ;;
        *)
            log_fail "Unknown argument: $1"
            echo "$USAGE"
            exit 1
            ;;
    esac
done

ERRORS=0

# ------------------------------------------------------------------------------
# 1. Python Quality Gates
# ------------------------------------------------------------------------------
if [[ "$RUN_PYTHON" == true ]]; then
    log_banner "1. Python Verification (Ruff, Ty, Pytest Matrix)"

    log_section "Workspace Environment Synchronization"
    if uv sync --all-packages --all-groups --locked; then
        log_success "Workspace environment synchronized across all packages & dependency groups"
    else
        log_fail "Failed to synchronize uv workspace"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Ruff Linter Check"
    if uv run ruff check .; then
        log_success "Ruff linter passed (0 diagnostics)"
    else
        log_fail "Ruff linter found issues"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Ruff Formatter Check"
    if uv run ruff format --check .; then
        log_success "Ruff formatter passed"
    else
        log_fail "Ruff format checks failed"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Ty Static Type Checker"
    if uv run ty check; then
        log_success "ty type checker passed (0 errors)"
    else
        log_fail "ty type checking failed"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Pytest Test Matrix Across Python Microservices"
    PYTHON_SERVICES=()
    while IFS= read -r service_dir; do
        if [[ -f "$service_dir/pyproject.toml" ]]; then
            PYTHON_SERVICES+=("$service_dir")
        fi
    done < <(find apps core -maxdepth 3 -mindepth 2 -type d \( -name "backend" -o -name "service*" \) | sort)

    for service in "${PYTHON_SERVICES[@]}"; do
        echo -e "\n${BOLD}--> Running tests in ${service}...${NC}"
        if (cd "$ROOT_DIR/$service" && uv run pytest --cov --cov-report=term-missing --cov-fail-under=95); then
            log_success "Pytest suite for $service passed"
        else
            log_fail "Pytest suite for $service failed"
            ERRORS=$((ERRORS + 1))
        fi
    done

    # packages/backend-shared holds the auth and household-membership code every
    # backend depends on; CI runs its suite too (python-ci.yml, shared-tests).
    echo -e "\n${BOLD}--> Running tests in packages/backend-shared...${NC}"
    if (cd "$ROOT_DIR/packages/backend-shared" && uv run pytest --cov --cov-report=term-missing); then
        log_success "Pytest suite for packages/backend-shared passed"
    else
        log_fail "Pytest suite for packages/backend-shared failed"
        ERRORS=$((ERRORS + 1))
    fi
fi

# ------------------------------------------------------------------------------
# 2. Go Quality Gates
# ------------------------------------------------------------------------------
if [[ "$RUN_GO" == true ]]; then
    # Unset stale GOROOT if pointing to a non-existent directory (e.g. after Homebrew upgrade)
    if [[ -n "${GOROOT:-}" ]] && [[ ! -d "$GOROOT" ]]; then
        unset GOROOT
    fi

    if command -v go >/dev/null 2>&1; then
        GO_SERVICES=()
        while IFS= read -r service_dir; do
            if [[ -f "$service_dir/go.mod" ]]; then
                GO_SERVICES+=("$service_dir")
            fi
        done < <({ find apps core -maxdepth 3 -mindepth 2 -type d -name "backend" | sort; echo packages/go-shared; echo tools/installer; })

        for service in "${GO_SERVICES[@]}"; do
            # Container builds run without go.work, so check each module on its own
            # (the same check go-ci.yml runs); go.work.sum would hide the gap otherwise.
            log_section "Go Module Tidiness Outside the Workspace ($service)"
            if (cd "$ROOT_DIR/$service" && GOWORK=off go mod tidy -diff); then
                log_success "go.mod and go.sum are tidy in module mode ($service)"
            else
                log_fail "go.mod or go.sum is stale; run 'GOWORK=off go mod tidy' in $service"
                ERRORS=$((ERRORS + 1))
            fi

            # Tests with the race detector plus the module's coverage gate (#813),
            # the same script go-ci.yml runs.
            log_section "Go Tests & Coverage Gate ($service)"
            if "$ROOT_DIR/scripts/check-go-coverage.sh" "$service"; then
                log_success "Go test suite passed with race detector and coverage gate ($service)"
            else
                log_fail "Go tests or coverage gate failed ($service)"
                ERRORS=$((ERRORS + 1))
            fi

            # Doc-comment rule (revive "exported") is the enforced baseline; CI runs the same command.
            if command -v golangci-lint >/dev/null 2>&1; then
                log_section "Go Doc Comments (revive exported) - $service"
                if (cd "$ROOT_DIR/$service" && golangci-lint run --enable-only revive); then
                    log_success "Exported identifiers are documented ($service)"
                else
                    log_fail "Exported identifiers without doc comments ($service)"
                    ERRORS=$((ERRORS + 1))
                fi
            else
                log_warn "golangci-lint is not installed; skipping the Go doc-comment check (CI runs it)."
            fi

            if command -v golangci-lint >/dev/null 2>&1; then
                log_section "Go Linter (golangci-lint) - $service"
                if (cd "$ROOT_DIR/$service" && golangci-lint run); then
                    log_success "golangci-lint passed ($service)"
                else
                    log_fail "golangci-lint found issues ($service)"
                    ERRORS=$((ERRORS + 1))
                fi
            fi
        done
    else
        log_warn "Go is not installed on this environment; skipping Go checks."
    fi
fi

# ------------------------------------------------------------------------------
# 3. Frontend Quality Gates
# ------------------------------------------------------------------------------
if [[ "$RUN_FRONTEND" == true ]]; then
    log_banner "3. Frontend Verification (TypeScript, ESLint & Vitest Coverage)"

    if command -v pnpm >/dev/null 2>&1; then
        # Mirrors the root `check-types` script. The docs portal is an Astro project: a bare
        # `tsc --noEmit` fails there because `astro:content` types only exist after `astro sync`,
        # so it runs its own `astro check`. --no-bail reports every failing package, not just the first.
        log_section "TypeScript Type Checking (tsc --noEmit across workspace, astro check for the docs portal)"
        if pnpm -r --no-bail --filter '!@alfheim/docs-portal' exec tsc --noEmit \
            && pnpm --filter @alfheim/docs-portal run check-types; then
            log_success "TypeScript type checking passed across all frontends & packages"
        else
            log_fail "TypeScript type checking failed"
            ERRORS=$((ERRORS + 1))
        fi

        # --no-sort: in topological order a failing @alfheim/shared would skip every frontend.
        # Every frontend and @alfheim/shared lint with the shared flat config
        # (packages/shared/eslint.preset.mjs). Errors fail the gate; warnings are reported only.
        log_section "ESLint (every frontend and @alfheim/shared)"
        if pnpm -r --no-bail --no-sort --filter './core/*/frontend' --filter './apps/*/frontend' --filter @alfheim/shared run lint; then
            log_success "ESLint passed with no errors"
        else
            log_fail "ESLint reported errors"
            ERRORS=$((ERRORS + 1))
        fi

        # Bound Vitest parallelism (#636). Unbounded, pnpm runs 4 packages at
        # once and every Vitest run starts (CPU count - 1) workers, so an
        # 8-core machine ran ~28 jsdom workers and async tests timed out under
        # load. Run 2 packages at a time with half the CPUs as workers each,
        # so the total stays near the CPU count. Override with
        # VERIFY_FRONTEND_CONCURRENCY and VITEST_MAX_WORKERS.
        cpu_count="$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 4)"
        frontend_concurrency="${VERIFY_FRONTEND_CONCURRENCY:-2}"
        vitest_max_workers="${VITEST_MAX_WORKERS:-$(( cpu_count / frontend_concurrency > 0 ? cpu_count / frontend_concurrency : 1 ))}"

        # With --coverage, each package fails below the floor set in its vitest.config.ts
        # (`thresholds`, #385); @alfheim/shared enforces 90 %.
        log_section "Vitest Test Suites with coverage floors (${frontend_concurrency} packages at a time, ${vitest_max_workers} workers each)"
        if VITEST_MAX_WORKERS="$vitest_max_workers" pnpm -r --no-bail --workspace-concurrency="$frontend_concurrency" --no-sort \
            --filter './core/*/frontend' --filter './apps/*/frontend' --filter @alfheim/shared \
            exec vitest run --coverage --coverage.reporter=text-summary; then
            log_success "Vitest suites passed and coverage meets every floor"
        else
            log_fail "Vitest suites failed or coverage is below a floor"
            ERRORS=$((ERRORS + 1))
        fi
    else
        log_warn "pnpm is not installed on this environment; skipping frontend checks."
    fi
fi

# ------------------------------------------------------------------------------
# 4. Security & Secret Leakage Scans
# ------------------------------------------------------------------------------
if [[ "$RUN_SECURITY" == true ]]; then
    log_banner "4. Security & Hardcoding Guardrails"

    log_section "Checking for Private Keys, Certificates, and Tokens"
    # Search for accidental private keys or live tokens
    LEAKED_KEYS=$(git grep -inE -- '-----BEGIN (RSA|OPENSSH|EC|DSA|PGP|PRIVATE) KEY-----' ':!*.example' ':!*.md' ':!scripts/verify.sh' || true)
    if [[ -n "$LEAKED_KEYS" ]]; then
        log_fail "Found potential private key files:"
        echo "$LEAKED_KEYS"
        ERRORS=$((ERRORS + 1))
    else
        log_success "No private keys detected"
    fi

    log_section "Checking for TODO/FIXME Without an Issue Reference"
    if ./scripts/check-todo-refs.sh; then
        log_success "Every TODO/FIXME carries an issue reference"
    else
        log_fail "Found TODO/FIXME markers without an issue reference"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Markdown Links and Retired Paths (.ai/ beyond README and workflow)"
    if python3 scripts/check-markdown-links.py; then
        log_success "Markdown links resolve and no retired paths are tracked"
    else
        log_fail "Broken Markdown links or retired paths are tracked"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Checking for Tracked Sensitive .env Files"
    TRACKED_ENVS=$(git ls-files | grep -E '(^|/)\.env(\.[^/]+)?$' | grep -v '\.example' || true)
    if [[ -n "$TRACKED_ENVS" ]]; then
        log_fail "Found uncommitted or tracked live .env files in Git index:"
        echo "$TRACKED_ENVS"
        ERRORS=$((ERRORS + 1))
    else
        log_success "No live .env files are tracked in Git"
    fi

    log_section "init-env.sh Replaces Every Example Secret"
    if ./scripts/tests/test-init-env.sh; then
        log_success "No secret-like key keeps its .env.example value and a second run changes nothing"
    else
        log_fail "init-env.sh left an example secret in place or is not idempotent"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "verify-stack.sh Picks the Running Compose File"
    if ./scripts/tests/test-verify-stack-detect.sh; then
        log_success "verify-stack.sh checks the compose project that is running"
    else
        log_fail "verify-stack.sh picked the wrong compose file"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "down.sh Removes Postgres Data Only With --volumes"
    if ./scripts/tests/test-down-postgres-data.sh; then
        log_success "down.sh -v removes infrastructure/postgres/data, plain down.sh keeps it"
    else
        log_fail "down.sh handled infrastructure/postgres/data wrongly"
        ERRORS=$((ERRORS + 1))
    fi

    # Only the check-type hooks run here. The full pre-commit set also contains
    # fixers (end-of-file-fixer, trailing-whitespace, ruff --fix, gofmt -w) that
    # rewrite files, which a verification run must never do. Formatting is
    # covered read-only by the Python (ruff format --check) and Go gates.
    log_section "Pre-commit Check Hooks (non-mutating)"
    PRECOMMIT_CHECK_HOOKS=(check-yaml check-json check-added-large-files check-merge-conflict detect-private-key)
    PRECOMMIT_FAILED=false
    for hook in "${PRECOMMIT_CHECK_HOOKS[@]}"; do
        if ! uv run pre-commit run "$hook" --all-files; then
            PRECOMMIT_FAILED=true
        fi
    done
    if [[ "$PRECOMMIT_FAILED" == true ]]; then
        log_fail "Pre-commit check hooks failed"
        ERRORS=$((ERRORS + 1))
    else
        log_success "Pre-commit check hooks passed"
    fi

    log_section "Stack Version Pins Match versions.json"
    if ./scripts/sync-versions.sh --check; then
        log_success "Every version pin and VERSIONS.md match versions.json"
    else
        log_fail "Version drift: edit versions.json and run ./scripts/sync-versions.sh --write"
        ERRORS=$((ERRORS + 1))
    fi

    log_section "Compose Guard (bounded logs, memory limits)"
    if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
        if python3 -m unittest discover scripts/tests \
            && python3 scripts/check-compose.py compose.prod.yaml \
            && python3 scripts/check-compose.py --logging-only compose.yaml; then
            log_success "Every compose service has bounded logs; production services have a memory limit"
        else
            log_fail "Compose guard failed"
            ERRORS=$((ERRORS + 1))
        fi
    else
        log_warn "docker compose is not installed; skipping the compose guard (CI runs it in compose-guard.yml)."
    fi

    log_section "Secret Scan (gitleaks)"
    if command -v gitleaks >/dev/null 2>&1; then
        if gitleaks detect --source . --no-banner --redact; then
            log_success "gitleaks found no secrets in the repository history"
        else
            log_fail "gitleaks reported potential secrets"
            ERRORS=$((ERRORS + 1))
        fi
    elif [[ "$ALLOW_MISSING_GITLEAKS" == true ]]; then
        log_warn "gitleaks is not installed; skipping because --allow-missing-gitleaks was passed (CI still runs it in security-scan.yml)."
    else
        log_fail "gitleaks is not installed. Install it (macOS: brew install gitleaks; other: https://github.com/gitleaks/gitleaks#installing) or pass --allow-missing-gitleaks."
        ERRORS=$((ERRORS + 1))
    fi
fi

# ------------------------------------------------------------------------------
# 5. Production Smoke Test & Startup Verification
# ------------------------------------------------------------------------------
if [[ "$RUN_SMOKE" == true ]]; then
    log_banner "5. Production Compose Smoke Test & Startup Verification"

    if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
        log_warn "Docker is not installed or Docker daemon is unreachable. Skipping production smoke test."
    else
        log_section "Executing Production Core Stack Smoke Test (scripts/test-prod-startup.sh)"
        if "${ROOT_DIR}/scripts/test-prod-startup.sh"; then
            log_success "Production core stack smoke test passed"
        else
            log_fail "Production core stack smoke test failed"
            ERRORS=$((ERRORS + 1))
        fi
    fi
fi

# ------------------------------------------------------------------------------
# Final Verification Summary
# ------------------------------------------------------------------------------
echo ""
log_banner "Quality Gate Summary"

if [[ $ERRORS -eq 0 ]]; then
    echo -e "${BOLD}${GREEN}✔ ALL QUALITY GATES PASSED! Workspace is clean and ready to commit/push.${NC}\n"
    exit 0
else
    echo -e "${BOLD}${RED}✖ QUALITY GATES FAILED ($ERRORS errors detected). Fix issues before committing.${NC}\n"
    exit 1
fi
