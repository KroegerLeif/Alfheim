---
title: "API Contract"
description: "Where the committed OpenAPI 3.1 specs live, what they cover, how they are generated from Go types and how the drift gate works."
sidebar:
  label: "API Contract"
---

> **TL;DR:** Each Go backend commits its OpenAPI 3.1 document at `api/openapi.yaml`. `make openapi`
> regenerates it from the handlers' Go types; `./scripts/verify.sh --go` and `go-ci` fail when the
> committed file is out of date. Decisions behind it: [ADR 0011](../explanation/decisions/0011-headless-api-contract.md).

---

## Specs

| Backend | Spec | Covers |
| :--- | :--- | :--- |
| `core/household` | [`core/household/backend/api/openapi.yaml`](../../../core/household/backend/api/openapi.yaml) | The caller's profile, their households and one household with its members |
| `core/dashboard` | [`core/dashboard/backend/api/openapi.yaml`](../../../core/dashboard/backend/api/openapi.yaml) | App tiles, enabled apps, app health, capabilities, preferences, launchers, plugins, media, Home Assistant status and states, the kiosk summary |
| `apps/chat` | [`apps/chat/backend/api/openapi.yaml`](../../../apps/chat/backend/api/openapi.yaml) | Conversations, messages, the SSE reply stream, model blocks, attachments |

Not part of any contract: the internal membership API (`/internal/v1/...`), operator-only telemetry
and MCP server registry routes, the Home Assistant webhook, automation rules and MCP proxy. The
FastAPI backends follow with [#894](https://github.com/KroegerLeif/Alfheim/issues/894).

Paths in a spec are the public paths a client calls through Caddy. Every document declares:

- `bearerAuth`: a Zitadel JWT access token in `Authorization: Bearer <token>`.
- `X-Household-ID` as the shared header parameter `HouseholdID` on household-scoped routes.
- The error responses each route answers. `Error` is the default body of the document; dashboard
  and the household checks answer `{"detail": {"code", "message"}}`, household and the chat
  handlers still answer `{"error", "message"}` (`LegacyError`) until
  [#893](https://github.com/KroegerLeif/Alfheim/issues/893).

## Generator

The specs are code-first. `alfheim/go-shared/openapi` reflects the request and response types a
backend registers in its `internal/apispec` package into JSON Schema 2020-12, the way
`encoding/json` encodes them:

| Go | Schema |
| :--- | :--- |
| field without `omitempty` / `omitzero` | listed in `required` |
| pointer | the type or `null` |
| slice or map field without `omitempty` | the type or `null` (Go encodes a nil slice as `null`) |
| `time.Time` | `string`, `format: date-time` |
| `json.RawMessage`, `any` | any JSON value |
| named struct | a component under `components/schemas` |
| struct tag `enum:"a,b"` | `enum: [a, b]` |

Keys are sorted, so a regeneration on a clean tree is byte-identical.

## Regenerate

```bash
cd core/household/backend && make openapi    # or core/dashboard/backend, apps/chat/backend
```

Run it after changing a handler's request or response type, a route or an `internal/apispec`
entry, and commit the changed `api/openapi.yaml` with the code.

## Drift and contract tests

- `TestCommittedSpecIsCurrent` in each `internal/apispec` package compares the committed file with
  a fresh build, so `./scripts/verify.sh --go` fails on drift.
- The `go-ci` step "Check OpenAPI Spec Drift" runs `make openapi` and `git diff --exit-code`.
- `TestContract` calls documented routes with fake services and validates each answer with
  `Document.ValidateResponse`. The check is strict: an undocumented property, a missing required
  one or a wrong type fails, so a handler that changes its response shape breaks the test.
