---
title: "Versionsstand & Roadmap"
description: "Was die aktuelle Version v0.6.0 liefert, was v0.7.0 mit einem nativen Apple-Client ergänzt und welche Folgearbeiten danach kommen."
sidebar:
  label: "Roadmap"
---

> **Kurzfassung:** v0.6.0 ist die aktuelle Version. v0.7.0 ergänzt einen nativen SwiftUI-Client für
> iPadOS und iOS, beschränkt auf das, was der Browser nicht kann. Kleinere Folgearbeiten für Home
> Assistant, Homelab-Installationen und die typisierten Plugins laufen parallel.

Jede Version ist als GitHub-Meilenstein mit ihren Issues geplant; diese Seite erklärt die Richtung
und verlinkt sie. Die einzelnen Änderungen stehen im [Changelog](../../en/changelog.mdx). Die verlinkten
Anleitungen gibt es teils nur auf Englisch.

## Aktuelle Version: v0.6.0

v0.6.0 ([Meilenstein](https://github.com/KroegerLeif/Alfheim/milestone/3?closed=1), 32 Issues)
macht Alfheim von einer Sammlung von Haushalts-Apps zu einer Zentrale für die Dienste, die ein
Haushalt ohnehin betreibt.

| Bereich | Was v0.6.0 liefert | Mehr dazu |
| --- | --- | --- |
| Lean Core | Eine Standardinstallation aus Caddy, PostgreSQL, Zitadel, RustFS, Dashboard und Haushalts-App; jede weitere App ist ein Modul, das du mit `alfheim-setup apps enable <name>` einschaltest. | [ADR 0007](../../en/explanation/decisions/0007-lean-core-app-set.md), [Apps verwalten](../../en/how-to/manage-apps.md) |
| App-Launcher | Besitzer und Admins eines Haushalts fügen dem Dashboard Links zu Home Assistant, Jellyfin, Navidrome, YouTube oder jeder http(s)-Adresse hinzu. | [App-Launcher hinzufügen](../../en/how-to/add-external-app-launcher.md) |
| Typisierte Plugins | Dashboard-Plugins mit verschlüsselten Haushalts-Zugangsdaten und einer Allowlist für ausgehende Hosts: Home Assistant (angeheftete Entitätszustände über REST, ein MCP-Proxy für ALFI, signierte Webhooks, die Aufgaben anlegen), Jellyfin und Navidrome („Läuft gerade“) und die ALFI-Anbieterkarte. | [ADR 0010](../../en/explanation/decisions/0010-integration-architecture.md), [Home Assistant](../../en/how-to/connect-home-assistant.md), [Medienserver](../../en/how-to/connect-media-server.md), [ALFI-Modell](../../en/how-to/connect-alfi-local-model.md) |
| APIs für native Clients | Eingecheckte OpenAPI-3.1-Spezifikationen für Household-, Dashboard- und Chat-Backend mit Drift-Prüfung sowie eine native Zitadel-Anwendung mit PKCE-Anmeldung. | [ADR 0011](../../en/explanation/decisions/0011-headless-api-contract.md), [API-Referenz](../../en/reference/api.md) |
| iPad-Kiosk | Die Ansicht `/kiosk`: ein bildschirmfüllendes, für Touch gebautes Kontrollzentrum für ein iPad an der Wand. | [iPad-Kontrollzentrum einrichten](../../en/how-to/set-up-an-ipad-control-center.md) |
| Installer | `alfheim-setup` prüft den Host, bevor es etwas schreibt, zeigt den Fortschritt, nennt nach einem Fehler einen Rücksetzbefehl und läuft unter Linux sowie unter macOS mit Docker Desktop oder OrbStack. | [Installationsanleitung](../how-to/homelab-deployment.md), [Installer-CLI](../reference/installer-cli.md) |

## Als Nächstes: v0.7.0, ein nativer Apple-Client

Das Web-Dashboard und die Ansicht `/kiosk` in Safari mit geführtem Zugriff decken das meiste ab, was
ein Haushalt auf einem iPad braucht. v0.7.0 ([Meilenstein](https://github.com/KroegerLeif/Alfheim/milestone/6))
ergänzt eine SwiftUI-App für iPadOS und iOS nur für das, was ein Browser nicht kann:

- **Apple Music**-Wiedergabe und AirPlay-Steuerung über `MusicKit`
  ([#969](https://github.com/KroegerLeif/Alfheim/issues/969)).
- **Widgets** für Home- und Sperrbildschirm, **Siri und App Intents** sowie ein **schreibgeschützter
  Offline-Cache** für die Zeit, in der der Server nicht erreichbar ist
  ([#970](https://github.com/KroegerLeif/Alfheim/issues/970)).
- Ein **iPad-Kontrollzentrum** auf Basis der Kiosk-Zusammenfassung
  ([#968](https://github.com/KroegerLeif/Alfheim/issues/968)).

Die App nutzt die OpenAPI-Spezifikationen und den PKCE-Client aus v0.6.0
([#967](https://github.com/KroegerLeif/Alfheim/issues/967)); ihr Umfang wird zuerst in einem ADR
festgehalten ([#966](https://github.com/KroegerLeif/Alfheim/issues/966)), und eine Anleitung erklärt,
wie native Clients Alfheim im LAN erreichen ([#897](https://github.com/KroegerLeif/Alfheim/issues/897)).
Ab der ersten nativen Version binden die Versionsregeln aus
[ADR 0011](../../en/explanation/decisions/0011-headless-api-contract.md) jede API-Änderung.

## Laufend: Homelab und Plugins

Arbeit, die verfeinert, was v0.6.0 begonnen hat, verfolgt im Meilenstein v0.7.0 und im
[Backlog](https://github.com/KroegerLeif/Alfheim/milestone/5):

- **Home-Assistant-Entitäten schalten:** angeheftete Entitäten im Dashboard und im Kiosk umschalten,
  wenn der Haushalt `allow_control` eingeschaltet hat ([#989](https://github.com/KroegerLeif/Alfheim/issues/989)).
- **Homelab-Härtung:** laufende Installationen auf Proxmox betreiben und die Erkenntnisse in den
  Installer und die [Installationsanleitung](../how-to/homelab-deployment.md) zurückführen.
- **Plugin-Verfeinerungen:** mehr Daten und Aktionen jedes Dienstes hinter demselben typisierten
  Plugin-Framework, ohne zu erweitern, was ein Plugin erreichen darf.
