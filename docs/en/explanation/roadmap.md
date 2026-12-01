---
title: "Release Status & Roadmap"
description: "What the current release v0.6.0 delivers, what v0.7.0 adds with a native Apple client, and the follow-up work after it."
sidebar:
  label: "Roadmap"
---

> **TL;DR:** v0.6.0 is the current release. v0.7.0 adds a native SwiftUI client for iPadOS and iOS,
> limited to what the browser cannot do. Smaller follow-ups for Home Assistant, homelab installs and
> the typed plugins run alongside it.

Every release is planned as a GitHub milestone with its issues; this page explains the direction
and links to them. The per-change record is the [changelog](../changelog.mdx).

## Current release: v0.6.0

v0.6.0 ([milestone](https://github.com/KroegerLeif/Alfheim/milestone/3?closed=1), 32 issues)
turns Alfheim from a set of household apps into a hub for the services a household already runs.

| Area | What v0.6.0 delivers | Read more |
| --- | --- | --- |
| Lean Core | A default install of Caddy, PostgreSQL, Zitadel, RustFS, the dashboard and the household app; every other app is a module you switch on with `alfheim-setup apps enable <name>`. | [ADR 0007](decisions/0007-lean-core-app-set.md), [manage apps](../how-to/manage-apps.md) |
| App launchers | Household owners and admins add links to Home Assistant, Jellyfin, Navidrome, YouTube or any http(s) address to the dashboard. | [Add an app launcher](../how-to/add-external-app-launcher.md) |
| Typed plugins | Dashboard plugins with encrypted household credentials and an outbound host allowlist: Home Assistant (pinned entity states over REST, an MCP proxy for ALFI, signed webhooks that create chores), Jellyfin and Navidrome ("Now playing"), and the ALFI provider card. | [ADR 0010](decisions/0010-integration-architecture.md), [Home Assistant](../how-to/connect-home-assistant.md), [media servers](../how-to/connect-media-server.md), [ALFI model](../how-to/connect-alfi-local-model.md) |
| Native-ready APIs | Committed OpenAPI 3.1 specs for the household, dashboard and chat backends with a drift gate, and a native Zitadel application that signs in with PKCE. | [ADR 0011](decisions/0011-headless-api-contract.md), [API reference](../reference/api.md) |
| iPad kiosk | The `/kiosk` view: a full-screen, touch-first control center for an iPad on the wall. | [Set up an iPad control center](../how-to/set-up-an-ipad-control-center.md) |
| Installer | `alfheim-setup` checks the host before it writes anything, shows progress, prints a rollback hint after a failure, and runs on Linux and on macOS with Docker Desktop or OrbStack. | [Self-hosting guide](../how-to/homelab-deployment.md), [installer CLI](../reference/installer-cli.md) |

## Next: v0.7.0, a native Apple client

The web dashboard and the `/kiosk` view in Safari with Guided Access already cover most of what a
household needs on an iPad. v0.7.0 ([milestone](https://github.com/KroegerLeif/Alfheim/milestone/6))
adds a SwiftUI app for iPadOS and iOS only for what a browser cannot do:

- **Apple Music** playback and AirPlay control through `MusicKit`
  ([#969](https://github.com/KroegerLeif/Alfheim/issues/969)).
- **Widgets** for the home and lock screen, **Siri and App Intents**, and a **read-only offline
  cache** for when the server is out of reach ([#970](https://github.com/KroegerLeif/Alfheim/issues/970)).
- An **iPad home control center** built on the kiosk summary
  ([#968](https://github.com/KroegerLeif/Alfheim/issues/968)).

The app consumes the OpenAPI specs and the PKCE client that v0.6.0 ships
([#967](https://github.com/KroegerLeif/Alfheim/issues/967)); its scope is recorded in an ADR first
([#966](https://github.com/KroegerLeif/Alfheim/issues/966)), and a how-to explains how native clients
reach Alfheim on the LAN ([#897](https://github.com/KroegerLeif/Alfheim/issues/897)). From the first
native release on, the versioning rules of [ADR 0011](decisions/0011-headless-api-contract.md) bind
every API change.

## Ongoing: homelab and plugins

Work that refines what v0.6.0 started, tracked in the v0.7.0 milestone and the
[Backlog](https://github.com/KroegerLeif/Alfheim/milestone/5):

- **Home Assistant entity toggles:** switch pinned entities from the dashboard and the kiosk when
  the household turned `allow_control` on ([#989](https://github.com/KroegerLeif/Alfheim/issues/989)).
- **Homelab hardening:** run live installs on Proxmox and fold what they teach back into the
  installer and the [self-hosting guide](../how-to/homelab-deployment.md).
- **Plugin refinements:** more of each service's data and actions behind the same typed plugin
  framework, without widening what a plugin may reach.
