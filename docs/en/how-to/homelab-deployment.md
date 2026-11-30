---
title: "Self-Hosting & Installation Guide"
description: "Deploy, configure and maintain Alfheim in production on a home server or homelab, via the automated installer or a manual walkthrough."
sidebar:
  label: "Homelab Deployment"
---

Welcome to the **Alfheim Home Server OS** installation guide. This document provides everything you need to deploy, configure, and maintain Alfheim in production on your home server or homelab.

---

## 📋 System Requirements & Prerequisites

### Hardware Specifications

This is the one place the hardware tiers are listed; other pages link here. The memory columns are the sums of the `deploy.resources` reservations and limits in `compose.prod.yaml`, which follow measured idle use with limits at about twice that.

| Tier | What runs | Reserved RAM | Sum of limits | Host RAM | CPU |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Lean Core** | Caddy, PostgreSQL, Zitadel, RustFS, dashboard, household | 752 MB | 1.5 GB | 2 GB (plus 1 GB swap) | 2 cores |
| **Lean Core + N apps** | plus each app you enable | 752 MB + 176–288 MB per app | 1.5 GB + 352–544 MB per app | 3 GB for up to two apps, 4 GB for up to five | 2 cores |
| **Full** | every optional app, telemetry off | 2.75 GB | 5.6 GB | 4 GB (plus 2 GB swap), 8 GB recommended | 4 cores |
| **Full + telemetry** | every app plus VictoriaMetrics, VictoriaLogs, Collector, Vector and Grafana | 3.2 GB | 6.5 GB | 6 GB minimum, 8 GB recommended | 4 cores |

Each app's share is listed in the `Memory` column of [the apps catalog](../reference/apps-catalog.md) and in the installer wizard (chat 176 MB; shopping, budget, chores and workout 240 MB; pantry, library and maintenance 288 MB; telemetry 448 MB). Every tier runs on x86_64 or arm64 and needs 10 GB of SSD storage (20 GB or more for the full stack) and an ordinary 100 Mbps network.

Leave the RAM above the reservations to the OS and to load peaks. PostgreSQL memory is tuned through `POSTGRES_SHARED_BUFFERS`, `POSTGRES_MAX_CONNECTIONS` and `POSTGRES_WORK_MEM` (see [environment variables](../reference/environment-variables.md#postgresql-database-credentials)). For a small host, see [Run Alfheim on low-spec hardware](./low-spec-setup.md).

**Storage Breakdown:** Fresh Alfheim install requires ~5.5–6.5 GB: container images (≈3.6 GB extracted), base OS + Docker Engine (≈1.5–2.5 GB), fresh volumes (≈0.2 GB). Headroom is for RustFS uploads (budget receipts, library PDFs), unrotated container logs, and backups. Metrics retention is bounded to 14 days, logs to 7 days (configured in `compose.prod.yaml`).

### Supported Operating Systems
* **Linux (Recommended)**: Debian 12 (Bookworm), Ubuntu 22.04 / 24.04 LTS, Fedora Server, Rocky Linux / AlmaLinux 9.
* **Virtualization**: Proxmox VE (Debian VM or LXC container with `nesting=1` and `keyctl=1`).
* **SBCs**: Raspberry Pi 4 / 5 (Debian 64-bit / Raspberry Pi OS 64-bit).
* **macOS**: macOS 14+ (Apple silicon or Intel) with Docker Desktop or OrbStack. The same `install.sh` command installs Alfheim there; no separate Linux VM is needed. See [macOS in the installer reference](../reference/installer-cli.md#synopsis).

### Software Prerequisites
1. **Docker Engine**: Version `25.0.0` or newer (the healthchecks use `start_interval`).
   * [Official Docker Engine Installation Guide](https://docs.docker.com/engine/install/)
2. **Docker Compose**: Version `v2.20.0` or newer (Docker Compose v2 plugin).
   * Verify with: `docker compose version`
3. **cURL**: Standard POSIX `curl` binary.

---

## 🚀 Quickstart: Single-Command Automated Installer

The fastest way to install Alfheim on a home server is using our automated POSIX installer:

```bash
curl -fsSL https://raw.githubusercontent.com/KroegerLeif/Alfheim/main/install.sh | bash
```

### What the installer does automatically
1. **`install.sh`** checks for `curl`, confirms a Linux or macOS `amd64` or `arm64` host (on macOS, that `docker compose` from Docker Desktop or OrbStack works), resolves the release (newest *stable* by default), downloads the matching `alfheim-setup` binary plus the stack assets (`compose.prod.yaml`, telemetry and PostgreSQL init files) into the **current directory**, and verifies each against the release's `SHA256SUMS`. It stops on a missing or mismatched checksum.
2. **`alfheim-setup`** inspects the host (Docker Engine and Compose v2) and detects the mode: *install*, *update* (existing `.env` or `.alfheim.installed`) or *reconfigure* (`--reconfigure`).
3. It asks for the domain, administrator e-mail and TLS strategy in the wizard, or reads them from flags and environment variables with `--non-interactive`.
4. It generates every credential from `crypto/rand` and renders `.env` and `infrastructure/caddy/Caddyfile` into a temporary directory. Values already in `.env` are carried forward, never regenerated.
5. **Preflight:** it checks the files `compose.prod.yaml` needs, `docker compose config` with the rendered `.env`, the images for your architecture, the free disk space and (for DNS-01) the DNS token, and lists every problem at once. Only when all pass does it write `.env` (mode `0600`) and the Caddyfile into the installation directory. A later failure prints the written files and one reset command ([details](../reference/installer-cli.md#recovering-from-a-failed-run)).
6. For the `internal` TLS strategy it creates a local root CA once (`infrastructure/caddy/pki/root.{crt,key}`, public copy `infrastructure/ca/alfheim-root-ca.crt`) and prints its SHA-256 fingerprint.
7. **Phase 1, Edge & Identity:** starts `postgres-core`, `caddy` and `zitadel` and waits for them to become healthy.
8. **Phase 2, Zitadel provisioning:** creates the `Alfheim` project, the web client shared by the dashboard and every app, and the Grafana client through Zitadel's Management API, and writes their IDs into `.env`.
9. **Phase 3, Core & Application Stack:** pulls and starts every remaining service, waits for the dashboard, and prints the access URLs, the administrator login and, for `internal`, how to trust the root CA.

Every strategy serves HTTPS. `hetzner`, `cloudflare` and `desec` obtain Let's Encrypt wildcard certificates, `custom` uses your PEM files, and `internal` signs with the local root CA ([trust it](./trust-local-root-ca.md) on each device).

To install a pre-release, pin a tag or opt into the pre-release channel:

```bash
curl -fsSL https://raw.githubusercontent.com/KroegerLeif/Alfheim/main/install.sh | ALFHEIM_VERSION=v0.1.1-rc.12 bash
curl -fsSL https://raw.githubusercontent.com/KroegerLeif/Alfheim/main/install.sh | ALFHEIM_CHANNEL=prerelease bash
```

---

## 🛠️ Manual Installation Walkthrough

Use this when you want to inspect every file before anything runs, or cannot pipe a script into `bash`. It repeats the steps of `install.sh` by hand; `alfheim-setup` still does the configuration and boot.

### 1. Create the installation directory
```bash
mkdir -p ~/alfheim && cd ~/alfheim
mkdir -p infrastructure/ca infrastructure/caddy/pki \
         infrastructure/telemetry/collector infrastructure/telemetry/vector \
         infrastructure/telemetry/victoriametrics infrastructure/postgres
```

Creating `infrastructure/ca` and `infrastructure/caddy/pki` up front keeps Docker from creating these bind-mount sources owned by root.

### 2. Download and verify the release assets
```bash
TAG="v0.1.1-rc.12"          # the release to install
ARCH="amd64"                # or arm64
BASE="https://github.com/KroegerLeif/Alfheim/releases/download/${TAG}"

curl -fsSLO "${BASE}/SHA256SUMS"
curl -fsSLO "${BASE}/alfheim-setup_linux_${ARCH}"
curl -fsSLO "${BASE}/compose.prod.yaml"
curl -fsSLO "${BASE}/otelcol-config.yaml"
curl -fsSLO "${BASE}/init-multiple-dbs.sh"
curl -fsSLO "${BASE}/vector.toml"
curl -fsSLO "${BASE}/victoriametrics-scrape.yml"

sha256sum --check --ignore-missing SHA256SUMS
```

Every file must report `OK`. From `v0.5.0` on, `SHA256SUMS` is signed by the
release workflow; with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/)
installed you can also prove the checksums come from that workflow (see
[Verify signatures and attestations](verify-release.md#verify-signatures-and-attestations)):

```bash
curl -fsSLO "${BASE}/SHA256SUMS.sigstore.json"
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/KroegerLeif/Alfheim/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Then move the assets to where `compose.prod.yaml` expects them:

```bash
mv otelcol-config.yaml infrastructure/telemetry/collector/config.yaml
mv vector.toml infrastructure/telemetry/vector/vector.toml
mv victoriametrics-scrape.yml infrastructure/telemetry/victoriametrics/scrape.yml
mv init-multiple-dbs.sh infrastructure/postgres/init-multiple-dbs.sh
chmod +x infrastructure/postgres/init-multiple-dbs.sh "alfheim-setup_linux_${ARCH}"
```

### 3. Preview the configuration (optional)
```bash
./alfheim-setup_linux_${ARCH} --dry-run --non-interactive --domain example.com --tls internal
```

A dry run renders `.env` and the Caddyfile without starting a container.

### 4. Run the installer
Interactively:

```bash
./alfheim-setup_linux_${ARCH}
```

Or headless, for example with Hetzner DNS-01:

```bash
ALFHEIM_DNS_API_TOKEN="<token>" ./alfheim-setup_linux_${ARCH} \
  --non-interactive --domain example.com --tls hetzner --admin-email you@example.com
```

The installer runs the same three phases as above and starts the whole stack. Every flag and environment variable is listed in the [installer CLI reference](../reference/installer-cli.md).

### 5. Check the result
```bash
docker compose -f compose.prod.yaml ps
```

Every service reports `running`, and those with a healthcheck report `healthy`. The generated `.env` holds all configuration and credentials; change domain or TLS settings with `alfheim-setup --reconfigure` ([Change the domain](./change-domain.md)) rather than by hand, so the Caddyfile and Zitadel clients stay consistent.

---

## 🌐 Post-Installation Setup & Access

Once the containers report `healthy`:

1. **Alfheim Central Dashboard**:
   * Open your browser and navigate to `https://<your-domain>` (the value of `ALFHEIM_BASE_URL`).
   * Use `https://`. Sign-in needs a secure context, so opening the dashboard over plain `http://` on anything but `localhost` shows *Secure connection (HTTPS) required* instead of the login.
   * With the installer's `internal` TLS strategy, trust the generated root CA first, or accept the certificate warning for both the app host and the auth host. See [Trust the local root CA](./trust-local-root-ca.md).
   * Catch-all root dashboard providing access to all registered household modules (Pantry, Shopping, Chores, Maintenance, Chat, Budget, Workout, Library).

2. **Zitadel IAM Administration**:
   * URL: `https://<your-auth-domain>/ui/console` (set via `ZITADEL_EXTERNALDOMAIN`)
   * Default Username: See `ZITADEL_ADMIN_USER` in your `.env` file.
   * Default Password: See `ZITADEL_ADMIN_PASSWORD` in your `.env` file.

3. **Grafana Observability Stack**:
   * URL: `https://<your-domain>/grafana/`
   * Username: `admin`
   * Password: See `GRAFANA_ADMIN_PASSWORD` in your `.env` file.
   * Zitadel SSO: only with the project role `alfheim_operator`, see [Grant Grafana access](./grafana-access.md).

---

## 🔄 Upgrades & Maintenance

### Pulling Updated Container Images
When a new version is released:

```bash
cd ~/alfheim

# Pull latest prebuilt images
docker compose -f compose.prod.yaml pull

# Recreate containers with zero downtime migration
docker compose -f compose.prod.yaml up -d
```

Image updates stay within the pinned PostgreSQL major version (`postgres:18-alpine`). Moving an
install created on PostgreSQL 16 is covered in
[Update an installation](./update-installation.md#updating-from-v04x).

### Backing Up Persistent Data
All databases, object storage blobs, and telemetry data reside in named Docker volumes:

```bash
# List all Alfheim volumes
docker volume ls | grep alfheim

# Create a full backup archive of volume data
docker run --rm \
  -v alfheim-prod_postgres_core_data:/data/postgres \
  -v alfheim-prod_rustfs_data:/data/rustfs \
  -v alfheim-prod_victoriametrics_data:/data/metrics \
  -v alfheim-prod_victorialogs_data:/data/logs \
  -v $(pwd):/backup \
  alpine tar czf /backup/alfheim-backup-$(date +%Y%m%d).tar.gz /data
```

To put the database or the object storage on its own disk instead of a named volume, see [Plan the storage layout](./storage-layout.md).

### Stopping or Resetting the Platform
```bash
# Graceful stop
docker compose -f compose.prod.yaml stop

# Full teardown (preserves all data volumes)
docker compose -f compose.prod.yaml down

# Teardown AND wipe all persistent data (CAUTION: irreversible data loss!)
docker compose -f compose.prod.yaml down -v
```
