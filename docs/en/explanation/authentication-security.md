---
title: "Authentication & Multi-Tenancy Model"
description: "Architectural explanation of generic OIDC PKCE authentication with Zitadel, JWT token verification, and tenant isolation using household contexts."
sidebar:
  label: "Authentication"
---

> **TL;DR:** Architectural explanation of generic OIDC PKCE authentication with Zitadel, JWT token verification, and tenant isolation using household contexts (`X-Household-ID`).

---

## 📋 Table of Contents
- [Identity Provider Architecture (Zitadel)](#identity-provider-architecture-zitadel)
- [Separation of Concerns: AuthN vs AuthZ](#separation-of-concerns-authn-vs-authz)
- [Authentication Flow (Generic OIDC PKCE)](#authentication-flow-generic-oidc-pkce)
- [JWT Token Claims & User Identity](#jwt-token-claims--user-identity)
- [Installation Operators (`alfheim_operator`)](#installation-operators-alfheim_operator)
- [Multi-Tenancy Isolation (`X-Household-ID`)](#multi-tenancy-isolation-x-household-id)
- [Household-Bound Service Principals](#household-bound-service-principals)
- [FastMCP AI Agent Tenant Safety](#fastmcp-ai-agent-tenant-safety)
- [Frontend Household Context](#frontend-household-context)

---

## Identity Provider Architecture (Zitadel)

Alfheim uses **Zitadel** as its lightweight, Go-based Identity and Access Management (IAM) provider. Zitadel operates as a central OIDC identity server, managing user credentials, primary user profile attributes, and security credentials while running with a minimal memory footprint (<150 MB RAM).

* **Public Issuer Endpoint**: the bare origin of the IAM host — `https://auth.loegien.de` in production, `http://auth.alfheim.loegien.localhost` locally (configured as `OIDC_ISSUER_URL`). Zitadel does not support sub-path hosting.
* **Internal Docker JWKS Endpoint**: `http://zitadel:8080/oauth/v2/keys`
* **Protocol Standard**: Generic OpenID Connect (OIDC) 1.0 & OAuth 2.0 PKCE

### Zitadel version and login UI

Alfheim runs Zitadel v4 (`ghcr.io/zitadel/zitadel:v4.20.3`), pinned in `compose.prod.yaml` and `infrastructure/compose.yml`. Two settings in those files shape every new instance; Zitadel reads `ZITADEL_DEFAULTINSTANCE_*` and `ZITADEL_FIRSTINSTANCE_*` only when it creates an instance, so changing them later has no effect on an existing one:

* **Login V1 stays the login UI** (`ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_REQUIRED=false`). Zitadel v4 would otherwise make new instances send every authorize request to Login V2 at `/ui/v2/login`, a separate Next.js container (`zitadel-login`) that needs its own login-client token. Login V1 is served by the Zitadel binary at `/ui/login`, is still supported in v4, and already renders buttons for external identity providers. It costs no extra container or memory, and Caddy keeps proxying the whole auth host to one upstream.
* **Tokens are signed with RSA web keys** (`ZITADEL_DEFAULTINSTANCE_WEBKEYS_TYPE=rsa`, also v4's default). Since v4, web keys are the only signing keys and the JWKS lists them. Every backend fetches the JWKS from the issuer's discovery document and accepts only `RS256`, so the key type must stay RSA.

The installer and `alfheim-setup provision` configure projects, OIDC applications, project roles, role grants and the provisioning machine user's own keys through Zitadel's v2 services (`zitadel.project.v2`, `zitadel.application.v2`, `zitadel.authorization.v2`, `zitadel.user.v2`), which replace the v1 Management API that Zitadel v5 removes (#915). Three areas still use the v1 Admin and Management APIs because Zitadel 4 has no v2 write API for them yet: the login policy (registration, external login, linked providers), the identity provider templates (Google, Apple) and the SMTP e-mail provider. The [installer reference](../reference/installer-cli.md#zitadel-apis) lists every call.

### How the installer authenticates to Zitadel

Provisioning runs as a dedicated machine user (`ZITADEL_BOOTSTRAP_USERNAME`, IAM owner) that Zitadel creates with its first instance. Earlier releases kept that user's personal access token (PAT) in `.env`, valid until 2519, so a leaked `.env` meant permanent control of the identity provider (issue #789). Since then the installer keeps no long-lived token:

* **First run.** Zitadel writes a PAT to `infrastructure/zitadel/machinekey/pat.txt` once, when it creates the instance. Its expiry is `ZITADEL_BOOTSTRAP_PAT_EXPIRATIONDATE`, one week after the installer rendered `.env`. Provisioning uses the PAT once to register a machine key for the same user, stores it in `infrastructure/zitadel/provisioner/machine-key.json` (directory `0700`, file `0600`, owned by the installer's user), deletes every PAT of the machine user in Zitadel, deletes `pat.txt` and clears `ZITADEL_BOOTSTRAP_PAT` in `.env`.
* **Every run.** The installer signs a JWT with the stored key and exchanges it at Zitadel's token endpoint (JWT profile grant, RFC 7523) for an access token. That token lives only in memory and expires after Zitadel's access token lifetime (12 hours by default). The run then rotates the key: it registers a new key that expires after 90 days, checks that the new key works, replaces the file and deletes every other key of the machine user.
* **Recovery.** When Zitadel rejects the stored key (it expired after 90 days without a run, or belongs to an earlier installation), the installer falls back to a PAT from `pat.txt`, `ZITADEL_BOOTSTRAP_PAT` or `alfheim-setup provision --pat-file`, and migrates again. See [Update an installation](../how-to/update-installation.md#troubleshooting).

Afterwards `.env` holds no Zitadel credential. The machine key is the one long-lived credential the installer keeps, with these limits:

* It never leaves the host except inside a backup, and it lives outside `.env` and outside the directory mounted into the Zitadel container.
* Anyone who can read it can already read `.env`, which holds `ZITADEL_MASTERKEY` and the PostgreSQL superuser password and therefore full access to Zitadel's data. The key adds no new privilege to a host compromise.
* Every installer run (`update`, a re-run, `provision`) revokes the previous key, so a copy taken from an older backup or disk image stops working at the next run, and an untouched key expires on its own after 90 days.
* For manual API calls, `alfheim-setup zitadel-token` prints a short-lived access token instead of exposing the key or a PAT.

### Social login (Google, Apple)

Social login is opt-in per installation: `alfheim-setup` configures Google or Apple as a Zitadel identity provider only when the operator supplies its credentials (see [Set up social login](../how-to/social-login.md)). The policy is recorded in [ADR 0008](./decisions/0008-social-login-policy.md). Local username/password registration stays off either way.

* All frontends share one public PKCE client (`ALFHEIM_WEB_CLIENT_ID`). The identity providers live on the Zitadel instance, not on the client, so redirect URIs, grant types and project roles do not change.
* Login V1 shows a button per provider on the existing login page. The provider redirects back to Zitadel's own callback on the auth host (`/ui/login/login/externalidp/callback`, and `/callback/form` for Apple's form POST); Caddy proxies it unchanged.
* Backends identify users only by the Zitadel `sub`. A user who signs in through Google or Apple is a normal Zitadel user, so household membership and the `alfheim_operator` role work the same way.

First login through a provider:

1. **Provider.** The user authenticates at Google or Apple and is sent back to Zitadel's callback.
2. **Zitadel user.** Zitadel signs in the user already linked to that external identity. Otherwise it links the identity to an existing user whose e-mail is verified on both sides, or creates a new user. An unverified address never links.
3. **Membership check.** The frontend gets ordinary tokens and asks `core/household` for the user's households (`GET /api/v1/households/me`). Every household-scoped call is checked against `core/household`; the token carries no household or role.
4. **Onboarding.** A new user has no household. They accept an invitation or create their own household; until then no household data is reachable.

With social login on, anyone with an account at that provider who reaches the instance can sign in and create their own household. Restrict the audience at the provider if the instance must stay closed (see the ADR).

---

## Separation of Concerns: AuthN vs AuthZ

To ensure clear architectural boundaries and keep external identity infrastructure lightweight, Alfheim strictly decouples authentication from household authorization:

1. **Identity & Authentication (AuthN - Zitadel)**:
   - Zitadel is responsible exclusively for global user identity verification, authentication (passwords, MFA, OIDC tokens), and user profile management (`sub`, `email`, `preferred_username`).
   - Zitadel does not manage microservice application business data or complex household memberships.

2. **Household Authorization & Context (AuthZ - `core/household`)**:
   - The Tier-1 app `core/household` owns households, invitations, member roles (`OWNER`, `ADMIN`, `MEMBER`, `GUEST`), contacts and the user profile. It is the only source of truth for who belongs to which household.
   - Zitadel issues no household or role claims. Backends never read them; they ask `core/household` instead (see [ADR 0006](./decisions/0006-household-authorization-via-membership-api.md)).
   - The dashboard is not involved in household authorization. It serves only the launcher, app catalog, user links and preferences (plus telemetry), and ignores `X-Household-ID` / `X-Household-Role`.

---

## Authentication Flow (Generic OIDC PKCE)

1. **Authorization Grant**: Frontends redirect unauthenticated users to Zitadel using standard generic OIDC Authorization Code Flow with PKCE (`S256`).
2. **Token Exchange**: Zitadel issues an `RS256`-signed JWT access token containing standard identity claims (`sub`, `email`, `preferred_username`).
3. **Session & Header Injection**: Frontends store the access token in session storage and attach `Authorization: Bearer <token>` to outbound API calls. Household-scoped calls also carry `X-Household-ID: <active household UUID>`. Frontends never send `X-Household-Role`.
4. **Token Verification**: Backends accept `RS256` only. The Go middleware of the dashboard, household and chat backends (`internal/shared/middleware/auth.go`) parses tokens with `jwt.WithValidMethods([]string{"RS256"})`, and the Python backends verify with `algorithms=["RS256"]` in `backend_shared`. A token signed with any other algorithm (for example `EdDSA` or `ES256`) is rejected with `401`.

### Native clients

Native apps (iPadOS, iOS, Android; [ADR 0011](./decisions/0011-headless-api-contract.md#5-native-authentication)) sign in with the same authorization code flow and PKCE, through the system browser (`ASWebAuthenticationSession`, Custom Tabs), never an embedded WebView or a password grant. The installer provisions their own public Zitadel application, **Alfheim Native** (type native, no client secret, redirect `alfheim://oauth/callback`, sign-out return `alfheim://oauth/logout`), in the same project as the web client and writes its client id to `ALFHEIM_NATIVE_CLIENT_ID`.

Its tokens carry the project id in `aud` beside the native client id, and `azp` names the native client. The backends check only issuer and audience (`OIDC_AUDIENCE`), so they accept these tokens unchanged; a token whose audience lacks the project id is rejected. Tests on both stacks pin this (`packages/go-shared/auth/native_client_test.go`, `packages/backend-shared/tests/test_dependencies.py`).

The installer sets the instance token lifetimes explicitly instead of relying on Zitadel's defaults: access and ID tokens 1 hour, refresh tokens 30 days idle and 90 days absolute. Web and native clients share them, because Zitadel sets lifetimes per instance. A client that refreshes at least once a month stays signed in for up to 90 days; after that, or after 30 days without use, the user signs in again.

### Cross-Origin Requests (CORS)

The gateway adds no CORS headers, by design. Every frontend calls its API through its own origin (relative `/api/v1/...` paths on the app host, see the [ingress matrix](../reference/ingress-matrix.md)), so browsers never send a cross-origin API request and need no preflight. Reflecting arbitrary origins together with credentials at the gateway would let any website read authenticated responses.

The backends still register a CORS middleware with an exact origin allowlist (#921): `CORS_ORIGINS` in the FastAPI backends (`backend_shared.cors`) and `CORS_ALLOWED_ORIGINS` in the Go backends (`httpmw.ResolveAllowedOrigins`). `compose.prod.yaml` sets both from `ALFHEIM_CORS_ORIGINS`, which the installer renders as the public app origin (`ALFHEIM_BASE_URL`), so a production backend answers a preflight only for its own origin. Unset in production means no cross-origin access at all; the development hosts (`http://localhost:3000`, `:5173`, `:8000`, `http://alfheim.loegien.localhost`, `http://api.alfheim.loegien.localhost`) are only the default outside production. Every entry must be an exact `scheme://host[:port]`: a wildcard, a path or another malformed entry stops the backend at startup instead of widening the list.

---

## JWT Token Claims & User Identity

Zitadel issues standardized OIDC identity tokens:

```json
{
  "iss": "https://auth.loegien.de",
  "sub": "usr_981231f2-8921-4831-a89f-2198129d1092",
  "aud": "alfheim-client",
  "preferred_username": "jules",
  "email": "jules@alfheim.local",
  "email_verified": true
}
```

---

## Installation Operators (`alfheim_operator`)

Household roles (`owner`, `admin`, `member`, `guest`) only apply inside one household, and any user can create a household and become its owner. They therefore never protect resources that belong to the whole installation. Those resources are gated on the Zitadel project role `alfheim_operator` instead:

| Resource | Operator | Everyone else |
| --- | --- | --- |
| Dashboard system metrics and logs (`/api/v1/telemetry/*`) | allowed | `403 operator_required`; the widgets are replaced by a short note |
| Chat MCP registry: enable or disable a server (`PATCH /api/v1/chat/mcp-servers/{id}`) | allowed | `403 operator_required` |
| Chat MCP registry: diagnostics (`GET /api/v1/chat/mcp-servers/diagnostics`) | allowed | `403 operator_required` |
| Chat MCP registry: list (`GET /api/v1/chat/mcp-servers`) | full entries including the internal endpoint URL | id, app slug and enabled state only |
| Grafana | `Admin` | denied |

The Go backends read the role from the validated access token. Zitadel puts it into the claim `urn:zitadel:iam:org:project:roles` (and the project-scoped `urn:zitadel:iam:org:project:<projectId>:roles`), an object keyed by role key. A claim of any other shape grants nothing. This needs access token role assertion on the OIDC application and JWT access tokens, which `alfheim-setup` configures on install and on every update. The dashboard frontend asks `GET /api/v1/user/capabilities` (`{"operator": true|false}`) only to hide controls; the backends enforce the role on every request.

`alfheim-setup` grants the role to the initial administrator. To grant it to further users, see [Grant Grafana access](../how-to/grafana-access.md); the same role covers Grafana, system telemetry and the MCP registry. A user needs a fresh token (sign out and in) after the role was granted.

---

## Multi-Tenancy Isolation (`X-Household-ID`)

`X-Household-ID` only *selects* a household. It grants nothing on its own: every household-scoped backend confirms the caller's membership with `core/household` before it serves the request.

1. **Token validation**: the backend validates the JWT (issuer, signature, audience) and takes the user from `sub`. A missing or invalid token is `401 unauthenticated`.
2. **Header check**: the request must carry `X-Household-ID` as a UUID. Missing is `400 household_required`; not a UUID is `400 household_invalid`.
3. **Membership lookup**: the backend calls the household app's internal API:

   ```text
   GET {HOUSEHOLD_INTERNAL_URL}/internal/v1/memberships/{householdId}/{userSub}
   Authorization: Bearer {ALFHEIM_INTERNAL_TOKEN}
   ```

   `200` returns the member's `role`; `404` means not a member (`403 household_forbidden`). Caddy never routes `/internal/*`, and `ALFHEIM_INTERNAL_TOKEN` never reaches a browser.
4. **Role check**: routes that need a role (for example chat's MCP registry toggle, OWNER or ADMIN) use the role from the membership answer, never a token claim. A member without the role gets `403 household_role_forbidden`.
5. **Query filtering**: repository queries filter every read, write, update and delete by the verified household id.

Python backends implement steps 1–4 with `backend_shared.household.require_household` / `require_role`. The Go backends (chat, and the dashboard's household launchers) use `household.RequireHousehold` from `packages/go-shared` (`alfheim/go-shared/household`), with `household.RequireHouseholdRole` for writes that need `OWNER` or `ADMIN`. Both behave the same:

| Status | `detail.code` | Meaning |
| :--- | :--- | :--- |
| `401` | `unauthenticated` | No valid JWT, or no `sub` |
| `400` | `household_required` | `X-Household-ID` is missing |
| `400` | `household_invalid` | `X-Household-ID` is not a UUID |
| `403` | `household_forbidden` | The user is not a member of that household |
| `403` | `household_role_forbidden` | The user is a member, but the route needs another role |
| `503` | `household_service_unavailable` | The membership API is unreachable, timed out, returned 5xx, rejected the internal token, or the token is not configured. Requests never fail open |

The body is always `{"detail": {"code": "...", "message": "..."}}`.

**Role matrix of the Python apps:** `GUEST` is read-only. Every state-changing route and MCP tool requires `MEMBER` or higher. Deleting shared structures requires `ADMIN` or `OWNER`: budget accounts, pots and plans; library providers and locations; pantry locations and categories; chore templates; household-scoped workout equipment and exercises. Personal resources stay open to every role, because they only ever touch the caller's own data: workout plans, sessions, favorites, preferences and `scope=user` catalog entries, and the shopping Personal List. MCP tools apply the same rule to the caller's role and reject a denied call with a tool error that carries `household_role_forbidden`. The frontends mirror the matrix with `useHouseholdCan` / `useHouseholdPermission` from `@alfheim/shared`: they hide write controls on shared data for `GUEST` (who also sees a read-only notice), and show the admin-only deletes disabled with a tooltip for `MEMBER`. The backend stays the enforcement point.

**Caching:** answers are cached per process, keyed by household and user: members for 30 s, non-members for 5 s. Errors are never cached. Removing a member therefore takes effect within 30 s, without the user signing in again.

**Service-to-service calls:** when one app calls another (for example shopping → pantry, maintenance → budget), it forwards the caller's bearer token and `X-Household-ID`. The target app authorizes the caller itself; there is no service identity that bypasses the membership check. Actions that no user token is available for (a Home Assistant webhook) run as a [household-bound service principal](#household-bound-service-principals), which goes through the same check.

The dashboard backend is not household-scoped: its data (preferences, links) is keyed by the user's `sub`, so it neither validates nor rejects `X-Household-ID`, and it never reads or emits `X-Household-Role`. `core/household` authorizes its own public API from the household id in the URL path and also ignores both headers.

---

## Household-Bound Service Principals

An inbound integration event, such as a Home Assistant webhook, has no user token, yet its action (create a chore) must still go through the target app's public API and its membership check. It runs as a **service principal**: the Zitadel machine user `alfheim-integrations`, which `alfheim-setup` provisions with client credentials and JWT access tokens. The dashboard requests short-lived tokens for it; the decision is recorded in [ADR 0010](decisions/0010-integration-architecture.md) (section 6).

* **Binding.** `core/household` stores which household the principal may act in and with which scopes (`service_bindings`). A household `OWNER` or `ADMIN` creates and revokes bindings through `/api/v1/households/{id}/service-bindings`; the dashboard does this when a plugin that triggers actions is enabled or disabled. Only subjects listed in `ALFHEIM_SERVICE_PRINCIPAL_IDS` can be bound.
* **Membership answer.** For a bound principal the internal membership API answers `200` with `"role": "SERVICE"` and its `scopes`. An unbound principal, or one asking for another household, gets `404` like any non-member.
* **Never a member.** `SERVICE` is not a member role. `household-backend` refuses a configured principal with `403` on its whole public API (households, members, invites, profiles), and a member cannot be bound.
* **Opt-in per endpoint.** `require_household`, `require_role`, `RequireHousehold` and `RequireHouseholdRole` reject `SERVICE` with `403 household_forbidden`. A route admits it only when it opts in with the scope it needs, and the binding must grant every listed scope:
  * Python: `Depends(require_household_access(roles=WRITE_ROLES, allow_service_scopes=["chores:create_instance"]))`. Members still need one of `roles`.
  * Go: `household.RequireHousehold(checker, log, household.AllowServiceScopes("chores:create_instance"))`.

  Handlers check `HouseholdContext.is_service` (Python) or `IsService()` (Go) before acting on the caller's own identity. The MCP endpoint never admits a service principal.
* **Revocation.** Service answers are never cached, neither by the membership clients nor by `household-backend`, so deleting a binding makes the next request fail with `403`, without a restart.

---

## FastMCP AI Agent Tenant Safety

MCP tools never take a household (or user) argument from the LLM. The household comes only from the request context:

* The chat backend forwards the caller's `Authorization: Bearer <token>` and `X-Household-ID` on every JSON-RPC request to an MCP server. Credentials are set per request, so one caller's identity is never reused for another.
* Each Python app wraps its MCP app in `MCPAuthenticationMiddleware`, which runs the same token, header and membership checks as the REST API and the same error contract.
* Tools read the verified context with `get_mcp_household_context()` and call the same service functions as the REST routes, so MCP reads and writes the same household the user has selected.

---

## Frontend Household Context

Frontends take the active household from `@alfheim/shared`:

* `HouseholdProvider` loads the user's households from `GET /api/v1/households/me` (served by `core/household`) and picks the active one: the saved id if it is still a membership, then the default household, then the first one. The choice is stored in `localStorage` under `alfheim_active_household_id` and synced across apps and tabs.
* `useActiveHousehold()` exposes `{ status, householdId, role, ... }`. Household-scoped queries wait for `status === 'ready'` and include the household id in their query keys.
* `HouseholdGate` renders the page only when a household is ready. Otherwise it shows a create-or-join card (linking to `/household/onboarding`), switch buttons after `household_forbidden`, or a retry message after `household_service_unavailable`.
* API clients add the header with `applyHouseholdHeaders` / `householdHeaders` and report household errors with `reportHouseholdErrorResponse`.
