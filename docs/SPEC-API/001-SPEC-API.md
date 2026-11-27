# SPEC-API-001: pannelAI Gateway API v1

|                                |                                                                                                                                                                                                                  |
| ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Spec ID**                    | 001-SPEC-API                                                                                                                                                                                                     |
| **Status**                     | Closed                                                                                                                                                                                                           |
| **Date**                       | 2026-09-11                                                                                                                                                                                                       |
| **Organization**               | KENTANG TECH                                                                                                                                                                                                     |
| **Author**                     | Dodi Rusmana <rusmanadodi@kentangtech.com>                                                                                                                                                                       |
| **GitHub**                     | https://github.com/rusmanadodi2598                                                                                                                                                                               |
| **Source Rewrite (Reference)** | `/home/rusmanadodi/ai-gateway` (9Router, Next.js monolith)                                                                                                                                                       |
| **Target**                     | `pannelAI/` → `app-serv/` (Go API) + `app-ui/` (Svelte panel)                                                                                                                                                    |
| **Governance**                 | `AGENTS.md` (root): mandatory for all implementation work                                                                                                                                                        |
| **Companion spec**             | [`docs/SPEC-UI/001-SPEC-UI.md`](../SPEC-UI/001-SPEC-UI.md) (panel contract; wire shapes remain normative here)                                                                                                   |
| **OpenAPI source**             | [`docs/CONTRACT/001-CONTRACT-API-V1.yaml`](../CONTRACT/001-CONTRACT-API-V1.yaml) (schema-first source); [`docs/CONTRACT/001-CONTRACT-API-V1.md`](../CONTRACT/001-CONTRACT-API-V1.md) (manual endpoint reference) |

> **SPEC FIRST.** This document is the contract of record for API v1. Implementation starts only against
> what is written here. Any deviation requires editing this spec in the same PR. The machine-readable
> OpenAPI 3.1 source: [`../CONTRACT/001-CONTRACT-API-V1.yaml`](../CONTRACT/001-CONTRACT-API-V1.yaml), with the manual endpoint reference at [`../CONTRACT/001-CONTRACT-API-V1.md`](../CONTRACT/001-CONTRACT-API-V1.md). The generated JSON is served at `/api/v1/openapi.json`.

---

## 1. Purpose

Rewrite the 9Router AI gateway as a clean two-app system:

- **`app-serv`**: Go 1.26 API server. Management plane + OpenAI-compatible data plane. PostgreSQL + Redis.
- **`app-ui`**: Svelte panel (Bun toolchain). Consumes `app-serv` management APIs only. No direct DB access.

The reference is a single Next.js app (SQLite, JS). We port the **routing engine concepts**, not the code:
format translation, multi-provider registry, combos/fallback, quota tracking, token savers, logging.

## 2. Scope

### 2.1 KEEP (ported into v1)

| Feature                                      | Reference source                                                                                               | v1 owner                                                                                                     |
| -------------------------------------------- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Endpoint & Keys (client-facing gateway keys) | `src/app/api/keys/*`, `apiKeysRepo.js`                                                                         | app-serv                                                                                                     |
| Providers (registry + upstream endpoints)    | `open-sse/providers/registry/*` (120+ entries), `connectionsRepo.js`                                           | app-serv                                                                                                     |
| Multi API Key per upstream endpoint          | extension of `connectionsRepo.js` (1 conn = 1 key) → **N keys per endpoint**                                   | app-serv (new)                                                                                               |
| Combo & Vision Adapter                       | `open-sse/services/combo.js`, `capacityAdapter.js`, `settingsRepo.capacityAdapter.vision`                      | app-serv                                                                                                     |
| Usage                                        | `src/app/api/usage/*`, `usageRepo.js`                                                                          | app-serv                                                                                                     |
| Quota Tracker                                | `quotaAutoPing.js`, provider quota windows                                                                     | app-serv                                                                                                     |
| Token Saver                                  | RTK / Headroom / Caveman / Ponytail flags (`settingsRepo.js`)                                                  | app-serv (config only in v1; `caveman` is DEPRECATED per §7.9; native + customizable engine is a later spec) |
| Media Provider                               | `src/app/api/media-providers/*`, `sse/handlers/{tts,stt,imageGeneration,videoGeneration,search,embeddings}.js` | app-serv                                                                                                     |
| Proxy Pools                                  | `src/app/api/proxy-pools/*`, `proxyPoolsRepo.js`                                                               | app-serv                                                                                                     |
| Logs                                         | `requestDetailsRepo.js`, `consoleLogBuffer.js`, `ENABLE_REQUEST_LOGS`                                          | app-serv                                                                                                     |
| English                                      | all client-facing strings/errors in English                                                                    | both                                                                                                         |
| Settings                                     | `settingsRepo.js` (subset, see §7.14)                                                                          | app-serv                                                                                                     |

### 2.2 NOT PORTED (left out on purpose: do not spec, do not build)

Cloud sync, tunnels (Cloudflare/Tailscale), MITM router, pxpipe, CLI-tools config writers
(`src/app/api/cli-tools/*`), the translator playground page, headroom process manager
(start/stop/restart; v1 only calls an external Headroom URL), proxy-pool cloud deployers
(Cloudflare/Deno/Vercel), SAML/OIDC/SSO, MCP, shutdown/update endpoints, i18n framework.
Anything not listed in §2.1 is assumed **not wanted**; it may be added later via a new spec only.

The 2026-09-20 endpoint audit ([`../DRAFT/003-ENDPOINT-READINESS.md`](../DRAFT/003-ENDPOINT-READINESS.md))
pulled four items back into scope by owner decision: **skills**, the **chat playground**, **API
docs**, and a **changelog surface**. They are not reference ports; §7.16 to §7.18 specify them from
the reference's surface behavior, and phase P4 builds them. The translator playground stays excluded.

## 3. Architecture & Data Flow

```
CLI tools (Claude Code, Codex, Cursor, ...)          Browser (app-ui)
        │  OpenAI/Anthropic/Gemini wire format               │  fetch /api/v1/... (session cookie)
        ▼                                                    ▼
┌────────────────────────────── app-serv (Go) ─────────────────────────┐
│  Data plane   /api/v1/chat/completions, /messages, /embeddings, ...  │
│  Mgmt plane   /api/v1/{providers,endpoints,keys,combos,...}          │
│  layers:      schema → domain → repository → service → handler → router │
└───────┬─────────────────────────────┬────────────────────────────────┘
        │ upstream HTTPS (per-provider format, proxy pool aware)       │
        ▼                                                             ▼
  Provider upstreams (api_key / oauth / no-auth)              PostgreSQL (state)
                                                       Redis (rate limit, sticky RR,
                                                       key circuit state, quota counters,
                                                       login limiter, session revocation)
```

- Reference storage was SQLite (`src/lib/db/*`); v1 uses **PostgreSQL** (schema in `app-serv/migrations/`).
- OAuth token refresh, quota re-check, log flushing run as **workers** with explicit retry policy and
  panic recovery (`AGENTS.md` §1.6).

## 4. General Conventions

| Topic                     | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Base URL                  | `http://localhost:8080` (dev), configurable via typed `Config` env struct (fail fast at boot)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Versioning prefix         | **`/api/v1`** for everything (management + data plane). Breaking change ⇒ `/api/v2`, old version kept ≥ 1 release cycle with `Deprecation` + `Sunset` headers                                                                                                                                                                                                                                                                                                                                                                                                                             |
| JSON                      | `snake_case` keys. IDs are ULID strings with type prefixes (`ep_`, `uky_`, `gky_`, `cmb_`, `prx_`). Timestamps RFC3339 UTC. Money/cost as decimal strings (`"cost_usd":"0.0042"`), tokens as integers                                                                                                                                                                                                                                                                                                                                                                                     |
| Management auth           | Dashboard session: `POST /api/v1/auth/login` (password, bcrypt hash in DB) → HttpOnly cookie (HMAC-signed, Redis-tracked, revocable). Login is Redis rate-limited (mirrors reference `loginLimiter.js`)                                                                                                                                                                                                                                                                                                                                                                                   |
| Data plane auth           | `Authorization: Bearer <gateway key>` (`sk-...`). Enforced when `settings.security.require_api_key = true` (default `true`)                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Key masking               | Keys are never returned in full after creation; responses carry `key_hint` = `"sk-…abcd"`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Management error envelope | `{"error":{"code":"NOT_FOUND","message":"..."}}`: `code` machine-parseable, `message` English (AGENTS §1.3)                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Data plane error envelope | OpenAI shape for client compatibility: `{"error":{"message":"...","type":"invalid_request_error","code":"..."}}`                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| Pagination                | `?page=1&per_page=25` (max 100) on list endpoints → `{"data":[...],"meta":{"page":1,"per_page":25,"total":123}}`                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| Streaming                 | SSE passthrough (`text/event-stream`), heartbeat disabled by default, `X-Accel-Buffering: no`; usage chunk emitted when `stream_options.include_usage=true`. The status line and SSE headers are committed on the first frame, so a relay failure with no frame yet answers an ordinary HTTP error (the §4 envelope and its status) rather than a success status carrying an error body. After the first frame the status is fixed and a failure ends the stream without `[DONE]`, because that marker is the client's only signal that the answer is complete (register F3 of draft 009) |
| Timeouts                  | Every upstream call runs under `context` timeout: connect 10s, total 120s default (streaming: no total cap, idle-read 300s); per-provider override in registry                                                                                                                                                                                                                                                                                                                                                                                                                            |
| Retries                   | Default `{max_attempts:3, backoff:"exponential", jitter:true}` on 429/5xx/network; per-provider override; never retry a non-idempotent POST beyond 1 attempt, unless the upstream refused it before any byte of the answer reached the caller (a refusal read out of the first frame of a wrapped stream), which leaves no answer to duplicate and so uses the full budget                                                                                                                                                                                                                                                                                                                                                                                                       |
| Token saver bypass        | Request header `X-Token-Saver: off` skips all savers for that request (renames reference `X-9Router-Token-Saver`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| Rate limiting             | Gateway-level limit on all public endpoints (Redis token bucket); login endpoint stricter; limits documented in config, not hardcoded                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| Idempotency               | Data plane is naturally idempotent-free (proxy); OAuth callbacks carry `state` replay-guard via Redis (single-use, TTL 10m)                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Observability             | `slog` structured logs, every request tagged with `request_id`; internal logs may be Indonesian, client payloads never                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

## 5. Terminology (Ubiquitous Language)

| Term                  | Meaning                                                                                    | Reference equivalent                  |
| --------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------- |
| **Provider**          | Upstream vendor definition (registry entry: transport, auth, models)                       | `open-sse/providers/registry/{id}.js` |
| **Upstream Endpoint** | One configured account/connection at a provider                                            | `providerConnections` row             |
| **Upstream Key**      | One API key credential under an upstream endpoint (multi-key per endpoint: new capability) | `connection.apiKey` (was 1:1)         |
| **Gateway Key**       | Client-facing key CLI tools use against pannelAI                                           | `apiKeys` row                         |
| **Combo**             | Ordered model list with a strategy used as a model string                                  | `combos` table                        |
| **Vision Adapter**    | Capability fallback: routes image-bearing requests to vision-capable models                | `capacityAdapter.vision`              |
| **Quota Window**      | Usage window per endpoint (5h / daily / weekly / monthly) with reset instant               | provider quota tracking               |
| **Data plane**        | OpenAI-compatible proxy endpoints consumed by CLI tools                                    | `src/app/api/v1/*`                    |
| **Management plane**  | Panel/admin endpoints consumed by app-ui                                                   | `src/app/api/*` (non-v1)              |

## 6. Data Model (PostgreSQL)

| Table                | Key columns                                                                                                                                                                          | Notes                                                                                                                        |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| `upstream_endpoints` | `id, provider_id, label, auth_type, priority, status, oauth(jsonb, redacted on read), test_status(jsonb), rate_limited_until, consecutive_errors, last_selected_at, quota_cooldown_until, created_at, updated_at`                                | replaces `providerConnections`; unique `(provider_id, label)`. `rate_limited_until` is this account's OWN breaker and is written only for an endpoint that holds no key row (§7.5)                                                                |
| `provider_nodes`     | `id, type, name, prefix, api_type, base_url, created_at, updated_at`                                                                                                                 | custom OpenAI/Anthropic-compatible providers (§7.4); `prefix` is **UNIQUE** and must not collide with a registry id or alias |
| `upstream_keys`      | `id, endpoint_id→upstream_endpoints, label, value_encrypted, key_hint, priority, status, last_used_at, last_selected_at, last_error, last_error_class, consecutive_errors, consecutive_auth, consecutive_ratelimit, consecutive_billing, rate_limited_until, created_at, updated_at`   | **N per endpoint**; value encrypted at rest (AES-GCM, key from env). `last_selected_at` is when rotation CHOSE the credential and `last_used_at` when it last SERVED; rotation orders by the former                                                       |
| `gateway_keys`       | `id, name, value_hash, key_hint, status, last_used_at, request_count, created_at, revoked_at`                                                                                        | SHA-256 hash lookup, plaintext shown once; `name` is **UNIQUE** (duplicate ⇒ `CONFLICT`)                                     |
| `combos`             | `id, name, strategy, sticky_limit, judge_model, models(jsonb), created_at, updated_at`                                                                                               | `models`: `[{ref, priority}]`                                                                                                |
| `model_aliases`      | `alias, target, created_at`                                                                                                                                                          | alias → `provider/model` or combo name                                                                                       |
| `models_custom`      | `id, provider_id, model_id, display_name, capabilities(jsonb), created_at`                                                                                                           | user-added models                                                                                                            |
| `models_disabled`    | `provider_id, model_id, disabled_at`                                                                                                                                                 | hidden from catalog/routing                                                                                                  |
| `usage_records`      | `id, request_id, ts, endpoint_id, provider_id, gateway_key_id, model, combo, tokens_in, tokens_out, tokens_cache_read, tokens_cache_write, cost_usd, latency_ms, status, error_code` | monthly partitioning is the target, not the current shape; a worker deletes rows older than `USAGE_RETENTION_DAYS`; index `(ts)`, `(provider_id, ts)`, `(endpoint_id, ts)` |
| `quota_windows`      | `endpoint_id, window, used_units, limit_units, resets_at, source`                                                                                                                    | window ∈ `5h                                                                                                                 | daily | weekly  | monthly`; counters cached in Redis, flushed to PG |
| `request_logs`       | `id, request_id, ts, gateway_key_id, endpoint_id, model, status, latency_ms, request_body, response_body, error`                                                                     | `id` is the server primary key; `request_id` is a caller trace value and is not unique; bodies stored only when capture enabled; retention job deletes > `retention_days` |
| `proxies`            | `id, label, protocol, host, port, username, password_encrypted, enabled, status(jsonb), created_at, updated_at`                                                                      | protocol ∈ `http                                                                                                             | https | socks5` |
| `quota_caps`         | `endpoint_id, monthly_cost_usd, monthly_tokens, updated_at`                                                                                                                          | optional budget caps; a router stops picking an exhausted endpoint (§7.12)                                                   |
| `settings`           | `key (pk), value(jsonb), updated_at`                                                                                                                                                 | typed accessors, defaults merged at read (mirrors `mergeWithDefaults`)                                                       |

Every table in the schema belongs to the role that owns `gateway_keys`: the application role the gateway
connects as. A migration runs as whichever role boots the process, so a superuser boot would otherwise
create tables the application role cannot read (measured live: `media_provider_settings` and `proxies`
answered `permission denied` while every other table worked). Migration `000011` re-owns those two to the
anchor role, and a refusal it cannot carry out is a warning at boot naming the statement to run rather
than a boot failure.

Provider **registry is static config embedded in the Go binary** (YAML generated from the reference
registry port), not a DB table. DB rows reference registry IDs; unknown provider ID ⇒ `VALIDATION_ERROR`.
The document carries the owner's curated provider set (2026-09-26): the 34 providers on the owner's
KEEP list, enforced by the generator's allowlist so a regeneration cannot reintroduce one the owner
removed. `tokenrouter` joined the set by the owner's own request (2026-10-12) and `vertex` joined the same
day (PORT 012), so the served set is 36. A provider outside that set is unknown in every sense above.
`vertex`'s catalog is the four Veo video models only, because its chat models speak a wire this gateway has
no translator for, and its credential is a service-account JSON (`auth_type: service_account`, §7.5).

## 7. Endpoint Catalog

Legend: **Auth** `S` = session cookie · `K` = gateway key (data plane) · `P` = public.
All management endpoints are session-gated; data plane endpoints are gateway-key-gated when
`require_api_key=true`.

### 7.1 System

| Method | Path              | Auth | Description                              | Phase |
| ------ | ----------------- | ---- | ---------------------------------------- | ----- |
| GET    | `/api/v1/health`  | P    | Liveness + DB/Redis reachability         | P0    |
| GET    | `/api/v1/version` | P    | Build version, commit, registry revision | P0    |

### 7.2 Auth (dashboard session)

| Method | Path                           | Auth | Description                                                               | Phase |
| ------ | ------------------------------ | ---- | ------------------------------------------------------------------------- | ----- |
| POST   | `/api/v1/auth/login`           | P    | `{password}` → sets session cookie; Redis-limited (5 fails → 15m lockout) | P0    |
| POST   | `/api/v1/auth/logout`          | S    | Revokes session                                                           | P0    |
| GET    | `/api/v1/auth/status`          | P    | `{authenticated, require_login, password_configured}`                     | P0    |
| POST   | `/api/v1/auth/change-password` | S    | `{current_password, new_password}`                                        | P0    |

### 7.3 Gateway Keys (Endpoint & Key)

| Method | Path                        | Auth | Description                                                                                                              | Phase |
| ------ | --------------------------- | ---- | ------------------------------------------------------------------------------------------------------------------------ | ----- |
| GET    | `/api/v1/gateway-keys`      | S    | List (hints only)                                                                                                        | P0    |
| POST   | `/api/v1/gateway-keys`      | S    | `{name}` → returns **full key once**, in `plaintext_key` (absent on every other response, which carries `key_hint` only) | P0    |
| GET    | `/api/v1/gateway-keys/{id}` | S    | Detail (hint only)                                                                                                       | P0    |
| PATCH  | `/api/v1/gateway-keys/{id}` | S    | `{name?, status?}`; `status` accepts only `active` or `disabled` (`revoked` is reached only through DELETE)              | P0    |
| DELETE | `/api/v1/gateway-keys/{id}` | S    | Revoke (soft)                                                                                                            | P0    |

**Design decisions (owner, 2026-09-24).** Three reference behaviours are deliberately not ported,
recorded here so their absence reads as a decision rather than a gap
(`docs/PORT/001-PORT-ENDPOINT-KEYS.md` F3/F4):

- **Keys are opaque and machine-independent.** The reference key embeds a `machineId` and a CRC over it;
  ours is `GATEWAY_KEY_PREFIX` plus 48 random characters, and it validates at any gateway sharing the
  database. Binding a key to the host that minted it would break the multi-host deployment this gateway
  targets.
- **No auto-provision of a first key.** The reference creates a `Default Key` itself when the list is
  empty; the panel shows an empty state and asks the operator to create one, because minting a credential
  without operator intent is the wrong default.
- **Remote exposure (Cloudflare Tunnel, Tailscale Funnel) is out of scope.** The reference's API Endpoint
  card, its security gate, and its seven `/api/tunnel/*` routes have no equivalent in `app-serv` or
  `app-ui`; the panel shows the read-only base address only. An operator who needs remote exposure runs
  the tunnel in front of the gateway.

### 7.4 Providers (registry + OAuth)

| Method | Path                                             | Auth | Description                                                                                                                                                                         | Phase                                                                |
| ------ | ------------------------------------------------ | ---- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| GET    | `/api/v1/providers`                              | S    | Registry list: `{id, name, category, auth_type, routability, endpoint_count, status_summary}`; filter `?category=apikey                                                             | oauth                                                                | free | media | local`, `?routability=native | connector`, `?q=<term>`: case-insensitive substring over id and display name, blank means no filter, over 120 characters refused (PORT 002 D1-D3, 2026-09-25) | P1  |
| GET    | `/api/v1/providers/{provider_id}`                | S    | Registry detail incl. transport defaults, model catalog summary, `routability` ∈ `native                                                                                            | connector`, and `media` (per-kind base URL and credential placement) | P1   |
| GET    | `/api/v1/providers/{provider_id}/models`         | S    | Full model list; `?suggested=true` returns suggested set                                                                                                                            | P1                                                                   |
| POST   | `/api/v1/providers/{provider_id}/models/test`    | S    | `{model_id}` probes one model through the data plane; answers one row: `{model_id, name, ok, latency_ms, endpoint_id?, status?, error_code?, error?}` (draft 017 §4.10)              | P1                                                                   |
| POST   | `/api/v1/providers/{provider_id}/test-models`    | S    | `{limit?}` sweeps the provider's chat models in catalog order; answers `{provider_id, source, warning?, tested, total, stopped?, results[]}`                                              | P1                                                                   |
| POST   | `/api/v1/providers/{provider_id}/oauth/start`    | S    | `{redirect_uri?}` → `{authorize_url, state}` (OAuth providers only)                                                                                                                 | P2                                                                   |
| GET    | `/api/v1/providers/{provider_id}/oauth/callback` | P    | Completes flow (validates `state` replay-guard), creates upstream endpoint + tokens; `302` redirect for browsers, `200` JSON body for headless callers (`Accept: application/json`) | P2                                                                   |
| GET    | `/api/v1/providers/{provider_id}/oauth/status`   | S    | Token expiry / refresh state per endpoint, plus the dead-letter's next visit                                                                                                                                           | P2                                                                   |
| POST   | `/api/v1/providers/{provider_id}/oauth/refresh`  | S    | Force token refresh (worker also auto-refreshes at `refresh_lead`)                                                                                                                  | P2                                                                   |
| POST   | `/api/v1/providers/{provider_id}/oauth/device/start` | S | `{}` → `{device_code, verification_url, user_code?, interval_seconds, expires_in}` (device-flow providers: the registry entry declares no authorize URL; `user_code` rides only with a round whose flow mints a short code)                            | P2                                                                   |
| POST   | `/api/v1/providers/{provider_id}/oauth/device/poll`  | S | `{device_code}` → `{status: "pending"}` while the operator is still authorizing, then `{status: "connected", endpoint_id, token_hint, created}`                                        | P2                                                                   |

**A model test answers per model, and a refusal is not an error.** `POST /models/test` and
`/test-models` ask a question the connectivity test cannot: not "does this credential reach the provider"
but "does this model answer". The probe is the real data plane call (`dataplane.Engine.Ping`, one chat turn,
`max_tokens=1024`), so a model the gateway cannot route never reports healthy from a route it would not
take. A model that failed is therefore a **row in a 200 answer**, carrying the data plane's own machine
code; only a malformed request is 4xx. Budget: probes run **sequentially**, 20s each, 90s for a whole sweep
(under the server's 120s write timeout), the sweep defaults to 6 models and clamps a larger `limit` to 20:
one click has a stated worst-case cost against the provider account's quota. `tested < total` says the sweep
was cut short, and `stopped="deadline"` names why. Nothing is persisted: the verdict belongs to the last
probe, not to a stored row, which is the same rule `POST /provider-nodes/{id}/test` follows. A model the
registry declares non-chat (an embedding or image kind) is refused with `VALIDATION_ERROR`, because the chat
probe's failure would describe the probe rather than the model.

**The set a sweep walks is the provider's own, in both halves.** `GET /providers/{id}/models` resolves a
compatible node's list from its upstream, and that answer is empty when the node is unreachable (§7.4,
draft 017 §4.2). The rows the operator declared in `models_custom` are routable and are on the node's screen,
so the sweep walks the resolved list **plus** those rows, deduped by model id, resolved rows first. Where
both name one model the resolved row is kept, because it carries the kind that decides whether the chat
probe can reach it at all; the declared row supplies a display name only where the resolved row is silent.
A declared row is chat-routable by the catalog's own rule (§7.6 gives custom rows no kind), so it is offered
to the probe like any other.

**The callback's two answers.** `GET .../oauth/callback` is the one route in §7.4 that is **public**: the
provider redirects a browser to it, and a browser cannot present the dashboard session cookie for that
redirect. Its replay guard is the single-use `state` (§4), not a session. It answers by audience:

- `Accept: application/json` → `200` with `{endpoint_id, provider_id, label, account_email?, token_hint,
created}`; a failure is the §8 envelope at its own status.
- anything else (a browser) → `302` to `{origin}/providers/{provider_id}` carrying the outcome as query
  parameters: `?oauth=connected&endpoint_id=ep_…` on success, and
  `?oauth=error&oauth_error=<english reason>` on failure. The reason is the `apperror` message, never a
  wrapped chain.

`origin` is the configured `PUBLIC_BASE_URL` when one is set; otherwise the origin the flow staged from
its `redirect_uri`, and only when that is an absolute http(s) URL. With neither, the callback answers the
JSON shape rather than redirecting to a host it cannot vouch for, which is what keeps this route from
being an open redirect.

**The device flow has no callback.** A provider whose registry `oauth` block declares a
`device_token_url` and a `login_url` but no `authorize_url` (Qoder, Qoder CN) never redirects a browser
through the gateway: the operator opens the vendor's own device page. `POST .../oauth/device/start` mints
the round (a PKCE pair, a nonce, and a machine id) stages the private context under the nonce with a
six-minute TTL, and answers the verification URL carrying the S256 challenge plus the `device_code`, the
display-only `user_code` (the nonce's first eight characters, uppercased), and the cadence the reference
uses: `interval_seconds: 2`, `expires_in: 300`. **The verifier and the machine id never leave the
gateway**: the panel's only handle is the device code, which is unguessable, single-use, and bound to the
provider that staged it. A wrong-provider or spent code is a `VALIDATION_ERROR`, as is a code the gateway
never minted.

**A round can also be minted by the vendor.** A provider whose `oauth` block declares a `state_url` and a
`token_url` (CodeBuddy CN, CodeBuddy) authorizes through the same two routes, but the handle is the
vendor's own: `.../oauth/device/start` asks the vendor's state endpoint, stages the round under the state
it returned, and answers that state as `device_code` with the vendor's authorization page as
`verification_url`. This shape has **no short code**, because nothing in the vendor's flow asks the
operator to enter one: the `user_code` key is **absent** rather than empty, and minting a display string
out of the state would put a value on the screen that no party can act on. A round whose flow does mint a
code always carries it non-empty. `interval_seconds` and `expires_in` keep the same meaning for both
shapes: the cadence the panel waits at, and the window within which the staged round can still be
approved.

`POST .../oauth/device/poll` performs **exactly one** upstream attempt per call, so the panel's cadence is
the only thing deciding how often the vendor is asked. The upstream's `202` and `404` both mean
"not yet" and answer `{status: "pending"}` with the staged round left intact; any other non-2xx is a
terminal `UPSTREAM_ERROR` (quoting the vendor's own `message` when it sends one) and still leaves the round
retryable. Only a success consumes the state, and it consumes **before** writing, so a token the vendor
hands out twice is stored once. The connected account then follows the same identity match as the callback
(§7.4's dedup), with one deliberate difference: the device flow reads `user_info_url` **fail-open** (an
unreadable identity must not void a login the vendor already granted), and falls back to the synthetic
`qoder-user-<user_id>` email the match still recognizes. The machine id the round minted is persisted on
the account, because every later signed request replays it.

The refresh worker's dead letter is not a grave with no exit. Five consecutive failures on one account move it to
`error` and open a **retry ladder**: the worker visits it again an hour later, then on a window that doubles per
failed visit up to once a day (`refresh_retry_at`, `refresh_retry_rounds` on migration 000018, both shown by
`GET .../oauth/status` and absent on a live account). The ladder exists because a dead-lettered token is expired,
so the account reads `due` on every tick: without a window, sweeping these accounts would re-spend the whole
five-attempt budget, with its sleeps, on a vendor that had already answered `invalid_grant`. A grant the vendor
accepts ends the dead letter, clears the ladder, and returns the account to `active` on the token's own clock; the
operator's `POST .../oauth/refresh` reaches these accounts too, which is the second exit and the one that needs no
window. Nothing here changes serving: an `error` account is not selected, and a revisit that fails leaves it
buried with the reason replaced by what this attempt hit (draft `050` T2 decision ii).

A device token's expiry arrives in any of four shapes (a millisecond epoch as number or numeric string, an
RFC3339 string, or `expires_in` seconds) and is parsed in that order, falling back to thirty days and
floored at one day so a skewed upstream cannot store an already-dead token. Those tokens are **not
refreshable**: the vendor refuses the refresh the panel's worker would attempt, so `oauth/refresh` answers
`VALIDATION_ERROR` for a provider with no `token_url`, and re-running the device login is the renewal path
(`docs/DRAFT/036-QODER-AUTH-READINESS.md` §3, reference `src/lib/oauth/services/qoder.js`,
`src/lib/oauth/providers/qoder.js`).

`POST .../oauth/refresh` has two shapes and they answer differently. Naming an `endpoint_id` fails fast:
the refusal is the concrete reason that action was asked for, and it reaches the caller as the error the
account actually got. Omitting it sweeps every due account of the provider, and there one account's refusal
must not cancel the rest, because each account that did rotate is already committed by the time the sweep
stops; aborting the batch would report work that happened as though none of it had. The sweep therefore
answers `200` with `refreshed`, `endpoint_ids`, and `skipped[]`, one entry per account it passed over
carrying `{endpoint_id, reason}`. The reason is the same English client-facing text that account's error
would have produced on its own, so the operator can act on one account without the batch being re-run for
everybody.

**Custom endpoints (owner requirement).** Besides the embedded registry, an operator defines their
own OpenAI-compatible or Anthropic-compatible base URL. A provider node is that definition: it is
not an endpoint, because a node has no credential of its own. Its id carries the type prefix
(`openai-compatible-…` / `anthropic-compatible-…`), and its `prefix` is the model-string namespace
(`prefix/model`), so a node becomes routable exactly like a registry provider. A node prefix that
collides with a registry id or alias is refused (`CONFLICT`): two providers answering to one model
string is unresolvable. Nodes are P1 because the owner list places them beside the registry
providers; the reference implements the same feature at `POST /api/provider-nodes`.

| Method | Path                               | Auth | Description                                                                                                                                                                                                      | Phase |
| ------ | ---------------------------------- | ---- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| GET    | `/api/v1/provider-nodes`           | S    | List custom provider nodes; `?type=openai-compatible\|anthropic-compatible`                                                                                                                                      | P1    |
| POST   | `/api/v1/provider-nodes`           | S    | `{name, prefix, type, api_type?, base_url}` → node. `type=openai-compatible` requires `api_type` ∈ `chat\|responses`; `type=anthropic-compatible` refuses `api_type`. `base_url` must be an absolute http(s) URL | P1    |
| GET    | `/api/v1/provider-nodes/{id}`      | S    | Node detail                                                                                                                                                                                                      | P1    |
| PATCH  | `/api/v1/provider-nodes/{id}`      | S    | `{name?, prefix?, base_url?}`; a prefix that would collide is refused                                                                                                                                            | P1    |
| DELETE | `/api/v1/provider-nodes/{id}`      | S    | Remove the node, the endpoints that reference it and its model rows; keys go with their endpoints; refused (`CONFLICT`) while a combo or a model alias still points at it                                        | P1    |
| POST   | `/api/v1/provider-nodes/{id}/test` | S    | Validate that `base_url` answers `/models` (or the Anthropic equivalent) with the node's credential                                                                                                              | P1    |

### 7.5 Upstream Endpoints & Multi API Keys (core new capability)

An **upstream endpoint** holds **1..N API keys**. Routing walks the provider's endpoints in the order
that provider's **credential rotation policy** fixes (§7.14): `fill-first` (the default) walks
priority order and starts every request from the first usable endpoint, `round-robin` advances the
shared cursor and keeps one endpoint for `sticky_limit` consecutive requests. Inside the chosen
endpoint `round-robin` asks a second counter, one per account, for the position to start at and walks
forward over the keys it may spend; `fill-first` takes the first healthy key by priority and reads no
counter at all. Both skip parked keys. The position is a bare integer in Redis and the modulo is taken
by the router, because the divisor is how many keys are spendable RIGHT NOW, a fact the domain owns and
the store has no business knowing; a key that gets parked leaves the rotation and the counter stays
valid. Each selection also stamps the credential's `last_selected_at`, and that stamp is the fallback
order when Redis cannot answer: it advances on every choice, including a choice whose call then failed
at the network, so a degraded deployment still spreads a burst within one round instead of
re-choosing the key that has never succeeded. Ordering by `last_used_at` alone was the defect this
replaced: a success-only stamp is identical across concurrent requests, so a burst of N requests picked
one credential, and a key refused before it could answer stayed the oldest key forever. The policy is a
per-provider override over a global default (`routing.fallback_strategy` plus
`routing.provider_strategies`), and a policy that cannot be read degrades to `fill-first`, because
rotation is an optimisation and not a correctness input. Within one request a
failed credential is followed by the provider's next healthy credential before the next model is
tried (credential-first failover, §7.7). A leg reads the provider's accounts, its policy and its
budget ONCE and walks that snapshot, so neither a reload nor a cursor step happens per attempt. This
generalizes the reference 1-connection-1-key model.

| Method | Path                                   | Auth | Description                                                                                            | Phase |
| ------ | -------------------------------------- | ---- | ------------------------------------------------------------------------------------------------------ | ----- |
| GET    | `/api/v1/endpoints`                    | S    | List; `?provider_id=&status=`; sorted by `priority`                                                    | P1    |
| POST   | `/api/v1/endpoints`                    | S    | `{provider_id, label, auth_type, priority?, keys: [{label?, value}]}` (≥1 key for `auth_type=api_key` or `service_account`; a `service_account` endpoint also states `sa_project_id` + `sa_location`) | P1    |
| GET    | `/api/v1/endpoints/{id}`               | S    | Detail incl. keys summary + test status                                                                | P1    |
| PATCH  | `/api/v1/endpoints/{id}`               | S    | `{label?, priority?, status?}`: priority change reorders siblings transactionally                      | P1    |
| DELETE | `/api/v1/endpoints/{id}`               | S    | Delete endpoint + its keys                                                                             | P1    |
| POST   | `/api/v1/endpoints/{id}/test`          | S    | Connectivity test; `{key_id?}` targets one key else the first key the operator has not disabled (a key inside its backoff is testable on purpose); updates `test_status` and the key's circuit | P1    |
| POST   | `/api/v1/endpoints/{id}/keys`          | S    | Add key `{label?, value}`                                                                              | P1    |
| GET    | `/api/v1/endpoints/{id}/keys`          | S    | List keys (hints only) with health fields: `last_selected_at` (when rotation chose it) beside `last_used_at` (when it last served), `consecutive_errors` with the per-class runs it sums, `rate_limited_until`, and the parking provenance triple `last_error_class` / `reset_source` / `signature_id` (failure classes, below) | P1    |
| PATCH  | `/api/v1/endpoints/{id}/keys/{key_id}` | S    | `{label?, value?, priority?, status?}`: value is write-only                                            | P1    |
| DELETE | `/api/v1/endpoints/{id}/keys/{key_id}` | S    | Remove key (endpoint must keep ≥1 key the operator has not disabled if the auth type stores keys: `api_key` or `service_account`; a parked key counts, because its window ends by itself) | P1    |

**Failure classes and what each one pays.** A status alone does not say who is at fault, and that answer is
what decides the park: one vendor's 429 lifts in minutes, another's is a spent period that does not lift
until the date its own body prints. Nine classes (`domain.FailureClass`) sit above the parking ladders
rather than replacing them: `KeyFailureClass` still owns the window, the class owns the meaning, and the
mapping is one way.

| Class                | What it is                                                  | Action | Park                                                                      |
| -------------------- | ----------------------------------------------------------- | ------ | ------------------------------------------------------------------------- |
| `RATE_LIMIT_TEMPORARY` | a throttle the vendor expects to lift on its own          | park   | 2s ladder to a 5m ceiling, honouring the vendor's `Retry-After`            |
| `QUOTA_EXHAUSTED`      | an allowance spent for the period                         | park   | 15m → 1h → 6h → 24h; a stated reset overrides the ladder, ceiling 30d      |
| `AUTH_INVALID`         | a credential the upstream refused, 401/403 with no quota or billing signal | park | 2m ladder to a 1h ceiling                                            |
| `BILLING_EXHAUSTED`    | an account with no credit left                            | park   | 15m ladder to a 6h ceiling                                                 |
| `SERVER_TRANSIENT`     | an upstream 5xx that says nothing about the credential    | park   | flat 30s                                                                   |
| `UNKNOWN`              | no signature and no status rule recognised it             | park   | flat 30s, the transient ladder                                             |
| `TARGET_UNREACHABLE`   | the call never reached the upstream, or a 404             | rotate | parks nothing                                                              |
| `GATE_BLOCKED`         | the upstream refuses this gateway, not this credential    | rotate | parks nothing                                                              |
| `REQUEST_INVALID`      | refused on the request's own shape, where every credential fails alike | stop | ends the chain                                                     |

A refusal is recognised by a signature registry the connector layer owns (`internal/provider`), not by the
core: patterns are seeded for the refusals measured in production, more can be added at boot, and the last
registered wins. Where nothing matches, the class falls back to what the status alone can carry.

The window a key is parked for resolves in one order: the reset the vendor stated in its own body, else
`now + clamp(Retry-After, class ceiling)`, else `now + class cooldown`. `reset_source` names which of
the three answered (`body` / `header` / `default`), so a wait the gateway guessed never reads as one the
vendor warranted. `signature_id` names the pattern that claimed it. Both are absent on a key parked before
the classifier existed.

Two answers are deliberately coarser than the class behind them. A `QUOTA_EXHAUSTED` refusal reaches the
client as the §8 code `BILLING_EXHAUSTED`, because both are the account's own condition and neither clears
on a backoff the client controls. And three classes are refused as configuration in
`routing.failure_classes`: `TARGET_UNREACHABLE`, `GATE_BLOCKED` and `REQUEST_INVALID` park nothing, so a
window written for them is dead configuration. How an action then moves the failover walk is
`SYSTEM_MAP.md` §3.5c.

**Multi-account and bulk onboarding (owner requirement).** Every provider is multi-account: an
account is one endpoint, so N accounts are N endpoints under one `provider_id`, distinguished by
label and, for OAuth, by the account identity (`email` / `workspace_id`). Three routes cover the
onboarding paths the owner listed. They are **all-or-nothing**: a batch is validated in full and
applied in one transaction, so a rejected row never leaves a half-imported account list. Each row's
outcome is reported by index, which is why the response carries `results` rather than a bare list.

| Method | Path                                         | Auth | Description                                                                                                                                                                                                                                                                                                                     | Phase |
| ------ | -------------------------------------------- | ---- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| POST   | `/api/v1/endpoints/bulk`                     | S    | Create several endpoints in one call. Body `{provider_id, auth_type, sa_project_id?, sa_location?, endpoints: [{label, priority?, keys: [{label?, value}]}]}`. Returns `{created: [...], results: [{index, id?, error?}]}`                                                                                                    | P1    |
| POST   | `/api/v1/endpoints/{id}/keys/bulk`           | S    | Add several API keys to one endpoint. Body `{keys: [{label?, value, priority?}]}`. Duplicate labels within the batch are `VALIDATION_ERROR`                                                                                                                                                                                     | P1    |
| POST   | `/api/v1/providers/{provider_id}/oauth/bulk` | S    | Import already-obtained OAuth credentials as endpoints (the path for accounts on a machine with no browser callback). Body `{accounts: [{label?, access_token, refresh_token?, expires_at?, scopes?, account?}]}`. `access_token` is encrypted at rest and never returned; the response carries `key_hint`-style summaries only | P1    |

`POST /api/v1/endpoints` also accepts a `keys` array so a single account with several keys is one
request; `/endpoints/bulk` is for several accounts at once. Both go through the same validation, so
the invariant below holds whichever path is used.

A **`service_account`** endpoint is Google's fourth credential shape: the JSON key file is a credential
like any other (write-only, sealed in the keys table, hint on read), while `sa_project_id` and
`sa_location` are the non-secret address its calls name in the path. The pair is required together with
that auth type, refused on every other one rather than ignored, and each half must be a single plain path
segment (`.`, `..`, and slashes are refused) because the values are spliced into the upstream URL. The
gateway exchanges the JSON for a short-lived bearer before a call (the media plane's credential seam) and
never presents the JSON itself; a deployment wired without a minter refuses such a call instead.

Key health model (parking per key, class-aware): the first upstream failure parks the key with a
window sized by its class: 401/403 ⇒ exponential `2m × 2^(n-1)` capped at 1h (`n` = consecutive failures, reset by a successful call); 402 ⇒ exponential `15m × 2^(n-1)` capped at 6h, its own
basket because an account out of credit is a condition measured in hours and the operator fixes it by buying
credit, not by the key being retried; 429 ⇒ exponential `2s × 2^(n-1)` capped at 5m
(`n` = consecutive failures, reset by a successful call); an answered 5xx ⇒ 30s. Those four numbers are the
defaults of `routing.key_park` (§7.14), which retunes each class per provider; no ceiling is
configurable, because a park an operator can extend without limit is a state nothing then heals. A failure the
credential did not cause parks nothing (402 does cause it: the credential is valid but the account behind it cannot serve,
so its key leaves rotation while the chain walks on to the next account): an upstream 404 (this account does not serve that model) and a call that never
reached the upstream (DNS, TLS, dial, deadline) are **target-shaped**, recorded on the endpoint's connection
state while the chain keeps walking to the next credential, because another account may serve the model the
first refused and a credential that was never sent cannot have failed. Any other 4xx records nothing because
the request, not the credential, is the cause. `consecutive_errors` counts every parked failure for
display, and it is NOT the ladder's step: each class keeps its own run
(`consecutive_auth`, `consecutive_ratelimit`, `consecutive_billing`) and only that run advances, so a
run of 429s lengthens the rate-limit ladder and leaves the credential ladder counting the strikes it
actually took. One shared counter for all classes was the defect this replaced. A successful call resets
every run. Where the vendor names its own wait in `Retry-After`, a rate limit parks for that wait rather
than for the ladder step, clamped into the class's own floor and ceiling: a 429 that says "come back in
two minutes" and is answered with a two-second park is a credential put straight back into a limiter, and
a vendor that asks for a day is heard for five minutes because the ceiling is what keeps one header from
burying an account. The same bounded number is handed back to the client as its `Retry-After`, so the
wait a caller plans around and the wait the gateway really parks for cannot disagree. The write runs after
the client's answer is on the wire and under its own bounded context, so a client that closes the
connection the moment the answer lands cannot erase the health row its call produced; the same rule the
usage rows already follow. The opposite case is just as bounded: a stream the caller abandoned MID-answer
records neither a success nor a failure, because a leg that stopped arriving proved nothing about the
credential, and treating it as served would clear a park another request had just earned. A 429 also
stamps the endpoint's quota cooldown,
which is read by the published-quota poller alone and never by selection (§7.12). The health lives on the key row; only
the rotation cursors are Redis-backed. A keyed endpoint parks its key and never its account, because a
throttle on one credential must not withhold the healthy ones beside it. An endpoint that owns NO key row
is its own credential: an OAuth or no-auth account parks on its own `rate_limited_until` with its own
failure run, which is the breaker such an account never had, and whose absence kept a dead token in
rotation being chosen over and over. `test_status`, the endpoint's own connectivity column, is
display-only: routing
never reads it, because a probe answers when an operator last pressed the button and the parking above already carries
every real upstream outcome.

**Status is not the failure.** One status carries two failures only the vendor's own words can separate, and the
park must know which it got: a 429 that says the service is "under heavy load" lifts in minutes, while a 429 that
says "you've used this period's free allowance" does not lift until the date printed in the same sentence. The
gateway therefore classifies each refusal into a `FailureClass` (§7.14) before it decides anything, recognising
the vendor's wording where a connector knows it and falling back to the status alone where nobody has taught it
yet. The class is stamped once, in the transport, where the status, the headers and the body are still in hand, so
the park and the walk and the client's error cannot disagree about one failure. A recognised `QUOTA_EXHAUSTED`
parks to the reset the vendor stated rather than to the five-minute rate-limit ceiling, and is reported to the
client as the account's own condition (`BILLING_EXHAUSTED`), because a caller that backs off for five minutes is
spending a request the vendor has already refused for the rest of the period. A refusal that closes *this gateway*
rather than the credential (`GATE_BLOCKED`, the free tier reachable only from the vendor's own client) retries
nothing and parks nothing, since no key on the account changes it.

Rest precedence is therefore `COALESCE(reset the vendor stated, now + clamp(Retry-After, class ceiling), now +
class ladder)`, and the class's own action decides what the chain does next: park and move on, rotate without
withholding, or stop the request. Every key row records how its current rest was arrived at (`reset_source` is
`header`, `body`, or `default`, and `signature_id` names the recogniser), both nullable and read by no router:
they exist so an operator opening a parked key can tell a wait the vendor promised from one the gateway guessed.
(draft `052`)

### 7.6 Models (catalog, custom, alias, disabled)

| Method    | Path                         | Auth | Description                                                           | Phase                |
| --------- | ---------------------------- | ---- | --------------------------------------------------------------------- | -------------------- |
| GET       | `/api/v1/models/catalog`     | S    | Merged catalog across providers; `?provider_id=&capability=vision     | tools&q=&active=true | false`; excludes disabled. `active=true`answers only rows whose provider the router can serve right now: a provider holding ≥1 active upstream endpoint (the router's own candidate population, `selection.go` selects status`active` under the canonical id), **or** a credential-free (`no_auth`) provider the router serves on a synthesized virtual endpoint with no row stored (draft 029 §4.8 F8: `opencode/space-bunny-free` answers 200 on an empty endpoint table).`active=false`and absent narrow nothing; any other spelling is`VALIDATION_ERROR` (draft 025, draft 031) | P1  |
| GET       | `/api/v1/models/custom`      | S    | List custom models; `?provider_id=`                                   | P2                   |
| POST      | `/api/v1/models/custom`      | S    | `{provider_id, model_id, display_name, capabilities?}`                | P2                   |
| DELETE    | `/api/v1/models/custom/{id}` | S    | Remove custom model                                                   | P2                   |
| GET / PUT | `/api/v1/models/aliases`     | S    | `[{alias, target}]`; PUT replaces full set (validated: target exists) | P2                   |
| GET / PUT | `/api/v1/models/disabled`    | S    | `{provider_id, model_id}` list; PUT replaces set                      | P2                   |

### 7.7 Combos

| Method | Path                       | Auth | Description                                                                                                                                                       | Phase       |
| ------ | -------------------------- | ---- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| GET    | `/api/v1/combos`           | S    | List                                                                                                                                                              | P1          |
| POST   | `/api/v1/combos`           | S    | `{name, strategy, models:[{ref, priority}], sticky_limit?, judge_model?}`: `ref` = `provider/model`, combo name, or alias (one deref level); strategy ∈ `fallback | round_robin | fusion`. A `provider/model`ref is accepted in every form the router resolves (provider id, registry alias, node prefix) and must name a model the chat plane serves: a provider with no chat translator or a media model is`VALIDATION_ERROR` naming the reason | P1  |
| GET    | `/api/v1/combos/{id}`      | S    | Detail                                                                                                                                                            | P1          |
| PATCH  | `/api/v1/combos/{id}`      | S    | Update any field                                                                                                                                                  | P1          |
| DELETE | `/api/v1/combos/{id}`      | S    | Delete (references in aliases must be cleaned first → `CONFLICT`)                                                                                                 | P1          |
| POST   | `/api/v1/combos/{id}/test` | S    | Sends a 1-token ping through the combo chain, reports per-model result                                                                                            | P2          |

Strategy semantics (ported from `combo.js`):

- `fallback`: within one model the router first spends that provider's healthy credentials (next
  endpoint, then next key, in the order the provider's rotation policy fixes, §7.14) before moving to the next model in priority order. A request-scoped 4xx
  (any 4xx except 401/402/403/404/429) stops the chain and is returned to the client, because the
  same body would be rejected identically everywhere. When every model fails, the client receives
  the first failure's status with the last failure's message.
- `round_robin`: distribute; `sticky_limit` = consecutive requests kept on one model before rotating.
- `fusion`: fan out to N models, `judge_model` synthesizes the final answer.

The fusion execution the reference fixes, and the gateway implements:

- Panel calls are **forced non-streaming and carry no tools** (the judge needs complete prose, and a member
  that called a tool would return none). The panel answers are read back in the client's own wire format.
- The judge receives the **client's original request plus one appended user turn** carrying the directive,
  so the client's stream flag and tool declarations survive to the served call. Sources are anonymized
  (`[Source N]`) and the judge is told not to mention the panel.
- Degradation: **0 panel answers** is an upstream error (the panel's own failure is reported, so a
  validation failure stays a validation failure); **exactly 1 answer** is served directly, with no judge
  call, and a client that asked for SSE is re-issued the surviving member with its own request, because a
  streamed client must receive a stream rather than the panel's prose-only answer; a member that no longer
  resolves costs its own slot, not the request.
- A member's tokens are spent but are **not folded into the served request's usage row**, which records the
  judge's accounting: one row per request stays the accounting unit.

`round_robin` execution: the engine asks `ComboService.Order` through the `dataplane.ComboOrderer` seam,
for the order, which reaches the rotation store with the **combo's own `sticky_limit`** (not the data plane
default); it serves the returned leader and fails over through the rest of the rotated order. Rotation is an
optimisation: an order that cannot be produced, or one of a different length, serves the stored priority
order instead of failing the request.

**A member that answers nothing (2026-09-29).** A member can succeed on the wire and still have nothing to
show: a reasoning model that spends the whole output ceiling on thinking answers 200 with an empty message
and `finish_reason: length`. The walk treats that as worth continuing over (the next member is tried before
the body is served), and it is **not** an error: the credential answered, so it is recorded as a success and
is not parked, and the rotation cursor advances once per request, not once per attempt. When no member has
an answer, the last empty body is served with its ceiling stop intact, in preference to any member's error,
because that is the response the first member would have produced and it tells the client the truth: the
ceiling was too small. A streamed client is never re-walked: its frames have already been delivered, so the
answer it started on is the answer it keeps.

### 7.8 Vision Adapter

| Method | Path                     | Auth | Description                                                                                                                             | Phase |
| ------ | ------------------------ | ---- | --------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| GET    | `/api/v1/vision-adapter` | S    | `{enabled, round_robin, models, updated_at}`                                                                                            | P1    |
| PUT    | `/api/v1/vision-adapter` | S    | Replace config; `models` entries validated against catalog (`vision` capability, and the entry must name a model the chat plane serves) | P1    |

Behavior (ported from `capacityAdapter.vision`): when a request carries image content, the router asks
the adapter about **every** reference the request could be served by (a combo contributes its whole
member list, not the member the rotation happened to put first), and the adapter is inserted after
every candidate that reads images itself and before every candidate that cannot. Nothing is inserted
when no candidate is blind, and the adapter's rotation is not spent on a request that did not need it.
A blind candidate still puts the adapter first, because a candidate that answers 200 without seeing the
image ends the walk before anything behind it is tried. An adapter model that serves is stripped from the
response identity and recorded under the model the caller addressed, and because that is exactly where the
substitution stops being visible, the outcome carries `VisionAdapted` and the chat recorder writes it as a
structured warning naming the request, the combo, the addressed model and the serving endpoint. The gateway
can prove which model it handed the image to; it cannot prove what that model did with the image, so this is
an operator's log line and not a client-facing field.

Capability is answered by the catalog rather than by a model-id pattern alone: a custom row its operator
declared `vision` is believed (the lever no pattern can supply, because a pattern cannot know a model an
operator created), and a model no catalog row covers falls back to the resolver asked **with** its provider
id, so the per-provider override layer is actually reached. A row that merely does not mention vision is
**not** read as denying it: every custom node's models are such rows, and reading silence as denial made
`omp-agent`'s `deepseek-v4.1-flash` (listed vision-capable by the reference itself) route its images to
the adapter. Measured live 2026-09-29: the configured adapter model answered a solid-red image as `gray`
and once narrated that it had no visual access, while `opencode/space-bunny-free`, which no table knows
about, answered `Red` three times out of three; the same adapter model later answered `Red` twice, which is
why the ported tables were left at the reference's answer rather than corrected: see the 2026-09-29
entries recording both the correction and its reversal. Owner decision 2026-09-29: Muse Spark reads images,
and what varies is the free lane carrying them, so `vision: true` stands and the tables stay at reference
parity. This is deliberately **not** `modelHasCapability`,
the panel's `?capability=vision` filter predicate, which treats a custom row's declared set as the whole
answer and can veto: on a screen a declaration is a statement, while on the route a wrong answer ships
live image content to the wrong model. v1 ships **vision only**; the adapter framework is
capability-generic internally (pdf/audio/video adapters from the reference are **not** ported).

### 7.9 Token Saver

The configuration surface is here; what the engine does with it is
[`002-TOKEN-SAVER.md`](./002-TOKEN-SAVER.md) (SPEC-API-002), the P3 spec that ships the native engine.

| Method | Path                  | Auth | Description                | Phase |
| ------ | --------------------- | ---- | -------------------------- | ----- |
| GET    | `/api/v1/token-saver` | S    | Full config (below)        | P2    |
| PUT    | `/api/v1/token-saver` | S    | Replace config (validated) | P2    |

```json
{
  "rtk": { "enabled": false, "filters": [] },
  "headroom": {
    "enabled": false,
    "url": "http://localhost:8787",
    "compress_user_messages": false
  },
  "caveman": { "enabled": false, "level": "full" },
  "ponytail": { "enabled": false, "level": "full" }
}
```

- `rtk` is the native engine's compressor group: `enabled` turns the pass on, and `filters` is the
  allowlist of the twelve canonical filter names, where an empty list means every filter is eligible
  (SPEC-API-002 §4). It carries no level; the allowlist is its strength.
- `headroom` calls the external `/v1/compress` endpoint with a 5s timeout; **fails open** on error
  (SPEC-API-002 §7.4, §7.5).
- The example above is also the delivered default: every saver ships **off** (owner decision,
  2026-09-19), so the request path is byte-neutral until an operator enables a group.
- `caveman` is **DEPRECATED** (owner decision, 2026-09-16). The key stays accepted so a configuration
  exported from the reference still round-trips, and it is frozen at the default shown above. No new
  client code must set it, `app-ui` never renders a control for it (its spec is
  [`docs/SPEC-UI/001-SPEC-UI.md`](../SPEC-UI/001-SPEC-UI.md) §6.7 and §13.6), and it is removed in the
  next breaking version (`/api/v2`, §4).
- `X-Token-Saver: off` per-request bypass (§4).

### 7.10 Media Providers

| Method | Path                                    | Auth | Description                                                         | Phase |
| ------ | --------------------------------------- | ---- | ------------------------------------------------------------------- | ----- |
| GET    | `/api/v1/media-providers`               | S    | Media-capable providers by kind: `tts                               | stt   | embedding | image | video | search`; `?kind=` | P2  |
| GET    | `/api/v1/media-providers/{provider_id}` | S    | Detail incl. models + per-endpoint `base_url` (self-hosted support) | P2    |
| PATCH  | `/api/v1/media-providers/{provider_id}` | S    | Set default model / per-endpoint `base_url` override                | P2    |

Data-plane media endpoints (OpenAI-compatible shapes, gateway-key auth, format per reference handlers):

| Method | Path                           | Phase |
| ------ | ------------------------------ | ----- |
| POST   | `/api/v1/audio/speech`         | P2    |
| POST   | `/api/v1/audio/transcriptions` | P2    |
| GET    | `/api/v1/audio/voices`         | P2    |
| POST   | `/api/v1/embeddings`           | P1    |
| POST   | `/api/v1/images/generations`   | P2    |
| GET    | `/api/v1/media-models`         | P2    |
| POST   | `/api/v1/media/estimates`      | P2    |
| POST   | `/api/v1/media/uploads`        | P2    |
| POST   | `/api/v1/videos/generations`   | P2    |
| GET    | `/api/v1/videos/{task_id}`     | P2    |
| POST   | `/api/v1/search`               | P2    |

Self-hosted media providers read `base_url` from their upstream endpoint (exact `/v1`-inclusion rule
from the reference README is preserved in adapter docs); no silent cloud fallback: missing `base_url`
⇒ `VALIDATION_ERROR`.

`POST /audio/transcriptions` keeps the OpenAI-compatible multipart passthrough for OpenAI-shaped providers.
A caller that wants one shape from every provider asks with `?canonical=true`: the route then leaves the
provider's answer whole, because the readers that reduce it to `{text}` drop exactly the members the canonical
shape reports, and answers `{text, language?, duration?, segments?[], provider, model}`. A member the provider
does not report stays absent rather than being invented from what the audio's length might have been.
The first provider-specific adapter is Deepgram STT: the gateway sends the uploaded audio bytes with a
sanitized audio MIME type, `model`, `smart_format=true`, `punctuate=true`, and either `language` or
`detect_language=true`, authenticates as `Authorization: Token`, and normalizes
`results.channels[0].alternatives[0].transcript` to `{text}`. `POST /audio/speech` also has the first
provider-specific TTS adapter, NVIDIA NIM: `{input:{text}, voice, model}`, `Authorization: Bearer`, and
WAV output, with provider voice default `default`. Cartesia TTS is also adapted: `{model_id, transcript,
voice?, output_format}`, `X-API-Key`, `Cartesia-Version: 2024-06-10`, and fixed MP3 output.

Seven further TTS formats are adapted from the same reference handlers. ElevenLabs sends `{text,
model_id, voice_settings}` with `xi-api-key` and the voice id as the target's last path segment. MiniMax
and MiniMax CN send `{model, text, stream:false, language_boost, output_format:"hex", voice_setting,
audio_setting}` with `Authorization: Bearer` and decode the hex answer. Inworld sends `{text, voiceId,
modelId, audioConfig}`, authenticates with `Authorization: Basic`, and decodes a base64 answer. PlayHT
sends `{text, voice, voice_engine, output_format, speed}` and splits one `userId:apiKey` credential into
`X-USER-ID` and `Authorization: Bearer`. Coqui and Tortoise are self-hosted and send `{text, voice?}`
with no credential, returning WAV bytes. Gemini TTS puts the model in the path (`…/models/{model}
:generateContent`), the credential in the `key` query parameter, and wraps the base64 PCM answer in a
RIFF/WAVE container.

`POST /audio/transcriptions` has a second provider-specific adapter, Gemini STT, on the same
`…/models/{model}:generateContent` surface: the credential rides in the `key` query, the uploaded audio
travels inline as base64 `inline_data` with its `mime_type`, and the prompt is the caller's own `prompt`
field or the reference's transcript instruction, with `Language: <lang>.` appended when the caller set a
language. The answer joins the first candidate's text parts into `{text}`; an answer with no candidate is
an empty transcript rather than a refusal, because silence transcribes to nothing.

`POST /videos/generations` is an async job rather than one answer. The creation rewrites the caller's
`model` to the upstream's id (every other member travels as written, so a provider's own `duration` or
resolution reaches it) and answers the normalized envelope `{task_id, status, url?, b64_json?, progress?,
error?, provider?, model?}`, whose `status` is `queued`, `in_progress`, `succeeded`, or `failed` whichever provider answered;
a state no mapping knows is passed through lower-cased rather than reported as a terminal one. The endpoint
the job was created on travels back in `X-PannelAI-Endpoint-Id`, and `GET /videos/{task_id}?provider=`
reads the job: `provider` is required because a poll carries no model, and `?endpoint=` pins the poll to
the account that created the job, falling back to the provider's own selection when absent. A poll records
its usage and log rows but writes no endpoint health: a stale task id answering 404 would otherwise park a
healthy key, the same reasoning the reference applies to its request-scoped 400s. Each provider's own id
member and status vocabulary are mapped here: xAI's `request_id` with `pending|processing|done|failed`,
OpenRouter's `id` with `unsigned_urls`, and TokenRouter's `data.task_id` with
`QUEUED|SUBMITTED|IN_PROGRESS|SUCCESS|FAILURE`. Vertex (Veo) is the fourth dialect and the one that
translates both directions: the creation posts to
`…/projects/{project}/locations/{location}/publishers/google/models/{model}:predictLongRunning` under the
endpoint's own `service_account` project and location, rebuilding the body as
`{instances:[{prompt, image?, video?}], parameters:{…}}` (a data URL becomes `bytesBase64Encoded` +
`mimeType`, another string a `gcsUri`, and the Vertex-native object passes through); the poll posts the
operation name to `…/{modelPath}:fetchPredictOperation`. Its `task_id` is the operation name
base64url-encoded so it stays one path segment, and the decode refuses any id that does not re-encode to
itself or whose operation shape and segments are not a plain resource path, because the decoded name is
spliced into a URL. Its credential is exchanged for a bearer before each phase. A completed generation
whose asset came back inline (no storage URI) carries it in `b64_json` instead of `url`.

Agnes AI is the fifth dialect: the creation posts to the block's `/v1/videos`, and the poll reads
`GET /agnesapi?video_id=…&model_name=…` on the same host, because keyframe and reference tasks are refused
without the model name while a poll carries no model. The creation therefore answers a task id that encodes
the retrieval id and the model (base64url), and the poll decodes both; a client polling with the provider's
own video id is accepted and the model parameter is omitted, which the provider reads for text-mode jobs.
`completed` and `failed` map onto the envelope's terminal states, the asset arrives in `url`, and progress
is read when the answer carries it.

`POST /images/generations` follows the rule the video route already follows: the caller's own body is the
payload. The `model` is rewritten to the upstream id, the canonical members (`prompt`, `n`, `size`, `ratio`,
`quality`, `style`, `response_format`, `seed`, `reference_images`) always travel, and a member the contract
does not name reaches the provider only when that kind's block lists it in `body_fields`. An undeclared
member is dropped rather than forwarded, because an image API reading a knob it does not define answers a
refusal the caller would read as an outage. Re-encoding a typed body instead is what dropped the members the
providers disagree on (`ratio` at Agnes, `aspect_ratio` at Higgsfield, an `image` array for an edit), which
left a client no choice but to know each provider's spelling. The answer normalizes to
`{created, data:[{url|b64_json|revised_prompt|width|height|mime_type}], provider, model}`; the last two name
who answered, so a client can report a result without reading the gateway's logs.

Agnes is the first image dialect (`media_image_agnes.go`): a pixel `size` is resolved against the tier table the
provider publishes, taking the smallest tier that still fits what the caller asked for beside the nearest named
shape, because the vendor says an unsupported size is normalized rather than refused; `response_format:
"b64_json"` becomes the `return_base64` flag the provider reads (it refuses the member at the top level); and
`reference_images` is sent under the name `image`. A tier the caller wrote itself, and a shape the table does not
list, are forwarded as written rather than guessed at.

Higgsfield is the second dialect and the first whose image kind is a job: the generation is posted to the model
path itself (`POST https://api.higgsfield.ai/marketing-studio/image/sunburst`, with an `Idempotency-Key` the
gateway generates because a retried POST would otherwise create a second paid job), and both kinds are read back
at `GET /requests/<id>/status`. The image route waits for the asset, bounded by the block's own `timeout_ms`, and
answers the OpenAI envelope: a client that asked for a picture receives a picture, because handing it a job id
would put this provider's shape back on the client's side. Its credential is the console's `KEY_ID:KEY_SECRET`
pair under the `Key` scheme, which the block declares with `auth_prefix` rather than a provider case in Go. The
model paths carry slashes and the vendor publishes no model feed, so the entry passes ids through instead of
cataloguing them, and its transport format is `higgsfield`, which the chat plane reports as needing a connector:
a chat request naming this provider is refused by name rather than dialed at an API that serves no chat. Its body
is spoken in the vendor's names too: a `ratio`, or a pixel `size` read for its nearest named shape, becomes
`aspect_ratio` and those two canonical names retire, while a `resolution` is never invented, because the catalog
spells the same tier `2K` on one model and `2k` on another and the entry carries no per-model parameter list to
choose between them; a caller that wants one sends it, and the block forwards it. The presigned upload route is
served by `POST /media/uploads`, whose PUT destination is confined to the kind block's `upload_hosts`, its own
host and subdomains, rather than taken on trust from the upstream response (`docs/RULLES/SSRF.md`). A drawing this
route gives up on, because its wait ran out or the caller hung up, is told to stop at `/requests/<id>/cancel`: the
vendor finishes what it was told to draw and charges for finishing it, so an abandoned job is money left behind.
Every exit that is not a terminal job state asks for that stop, including a status read that broke or answered
something unreadable, because an unknown job is still a billable one. A provider whose dialect names no cancel verb
is left as it is, and a timeout whose stop was refused says so in its message rather than reporting a clean timeout.

`GET /media-models?kind=image|video|tts|stt` answers which models the media routes can serve, read from the
registry: a provider contributes a model only when it declares the block for that kind, because naming a model the
route would refuse is worse than naming none, and a chat model is never offered for a media kind. Each row carries
the `params` the registry declares for it, which is how a client offers a provider's knobs without holding a table of
its own. A provider that passes model ids through names none of them, so its absence from the list is not a refusal
and a client is expected to allow a typed id. `kind` is required: the four kinds are different answers and a client
asking for all of them would get a list it cannot use.

`POST /media/estimates` prices one generation through the provider's own quote route (`estimate_prefix` on the
kind's block, e.g. Higgsfield's `/estimate/<model path>`). The body names the `kind` being priced and carries the
payload that would be sent, because a price depends on those parameters; the gateway rewrites only the model,
drops the `kind` word it routed on, and returns `{provider, model, credits?, usd?, unit}`. A provider that
declares no quote route is refused
`PROVIDER_NOT_ROUTABLE` rather than answered with a price nobody quoted, and a provider that quotes nothing answers
with both numbers absent, which is a different fact from a zero. An estimate writes usage but no endpoint health: a
vendor refusing this model or these parameters says nothing about the credential, the same rule the video poll
follows.

`POST /media/uploads` takes a file as base64 and performs the provider's presigned-slot exchange on the
caller's behalf (`upload_url` on the kind's block, e.g. Higgsfield's `/files/generate-upload-url`), then writes
the bytes with the headers the vendor asked for and answers `{provider, kind, url, content_type, bytes}`. The
slot's write address arrives in an upstream response body rather than from the registry, which `docs/RULLES/
SSRF.md` does not cover, so the route writes only to the block's own host, a subdomain of it, or a host the
block lists in `upload_hosts`; anything else is refused before a byte leaves. A provider that declares no upload
route is refused `PROVIDER_NOT_ROUTABLE`. The slot exchange is the one provider call: it writes usage and
health, while the storage write is the caller's own transport and records neither.

A provider format without an adapter remains an explicit `PROVIDER_NOT_ROUTABLE` refusal naming the
format; this is the incremental G5 boundary, not a claim that all reference adapters are present. Five
formats stay on that boundary, registered as G21 in the P2 gap register: AssemblyAI STT (upload →
submit → poll), AWS Polly (SigV4 signing, which the reference does not implement), Edge TTS and Google
TTS (a token scraped from a vendor HTML page, whose registry `base_url` is a marker rather than a URL),
and Local Device TTS (spawns host binaries).

### 7.11 Proxy Pools

| Method | Path                        | Auth | Description                                                                                                        | Phase |
| ------ | --------------------------- | ---- | ------------------------------------------------------------------------------------------------------------------ | ----- |
| GET    | `/api/v1/proxies`           | S    | List                                                                                                               | P2    |
| POST   | `/api/v1/proxies`           | S    | `{label, protocol, host, port, username?, password?}`                                                              | P2    |
| PATCH  | `/api/v1/proxies/{id}`      | S    | Partial update: omitted fields keep stored values, `{}` is refused, `password` write-only (empty keeps the secret) | P2    |
| DELETE | `/api/v1/proxies/{id}`      | S    | Remove                                                                                                             | P2    |
| POST   | `/api/v1/proxies/{id}/test` | S    | Connectivity test → `{state, latency_ms, checked_at}`                                                              | P2    |
| POST   | `/api/v1/proxies/test`      | S    | Test an unsaved `{protocol, host, port, ...}` candidate                                                            | P2    |

Proxy assignment rides on `settings.network.outbound_proxy_*` (the global switch and URL) plus
`settings.network.provider_proxies` (per provider, §7.14) in v1. Per-endpoint binding is deferred: the
`upstream_endpoints.proxy_pool_id` column is stored and validated but no request path reads it. The
reference binds per provider for a provider with no auth (`settings.providerStrategies[providerId]`,
`auth.js:45-71`) and per connection for a keyed one (`providerSpecificData.proxyPoolId`,
`AddApiKeyModal.js:31`, resolved at `connectionProxy.js:66-187`), so the earlier claim here that the
reference assigns pools only globally was wrong on the connection half.

**The pool rows are the route (PORT 008, 2026-09-26).** While `outbound_proxy_enabled` is on, an
outbound call walks the pool's rows in the order `outbound_proxy_strategy` picks: `fallback` (the
default; the stored order, which is the operator's own) or `round_robin` (each request starts at the
next row in line, with the cursor in Redis so replicas share it), and `outbound_proxy_url` is the
**last-resort attempt after the pool**, never before a row. Two things hand the call to the next
candidate: a connect stage that failed, and an upstream that answered **429**. A 429 names the
address rather than the request and was refused before anything was generated, so another address is
worth the round trip: measured on OpenCode's free lane (2026-10-15), one address answered 429 while a
second, carrying the same session and the same model, served three requests in a row and was still
usable eleven seconds later while the first kept refusing. Every other answer, and a caller that
cancelled, ends the walk, because re-sending a request the wire may already have delivered is not a
failover; a request whose body cannot be rebuilt is never re-sent either, and its refusal goes back to
the client exactly as the upstream stated it. The walk is bounded at three attempts per request; a
candidate is parked for what its failure stated: the vendor's own `Retry-After` trimmed to the
two-minute cooldown for a refusal, the full cooldown for a dead connect stage. A parked candidate is
skipped while any unparked candidate remains (a fully parked pool still serves, because a
cooldown is a hint about the past); a row whose stored test is a failure is not a candidate until it
is re-tested; and an empty pool with no URL dials direct exactly as before. The strategy is a closed
set (`fallback`, `round_robin`), and an empty stored value reads as `fallback`, so a document that
predates the key keeps working.

**Per-provider binding (PORT 009, 2026-09-26).** `provider_proxies[<provider_id>]` binds one
provider's egress. `pool_id` is a stored row id (the **pin**: the first candidate of every walk for
that provider), the sentinel `__none__` (**None**: dial direct, which also bypasses a global switch
that is on), or absent (**Global**: follow `outbound_proxy_*`). `strategy` overrides the walk order
for that provider (`fallback` | `round_robin`), and absent inherits `outbound_proxy_strategy`. A pin
is the FIRST candidate and the other usable rows follow with the provider's strategy, so a pin never
disables multi-pool failover; it also works while the global switch is off, because it is an explicit
per-provider instruction. The static `outbound_proxy_url` joins the walk only while the global switch
is on, because it belongs to the global setting. The rotation cursor is per provider
(`pannelai:proxy:rotation:<provider_id>`, `global` for a caller with no provider), because two
providers can now run two orders over one pool. A write refuses a `pool_id` that names no stored row
and an entry that sets neither field.

The settings are read per request, so enabling a proxy takes effect on the next outbound call rather than
the next boot. `outbound_no_proxy` exempts hosts from both the pool and the static URL: a comma-separated
list of hosts or domain suffixes, with `*` exempting everything. A proxied call still has its destination
validated against the egress allowlist (§9), because the dialer's guard sees the proxy's address rather
than the destination's; a settings read or a proxy URL that fails refuses the call rather than dialing
direct, since quietly bypassing a proxy the operator enabled is the failure this setting exists to
prevent.

### 7.12 Usage & Quota Tracker

| Method | Path                                 | Auth | Description                                                                                                                              | Phase                                                               |
| ------ | ------------------------------------ | ---- | ---------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| GET    | `/api/v1/usage/summary`              | S    | Totals + group-by; `?from=&to=&group_by=provider                                                                                         | model                                                               | endpoint | gateway_key` | P1  |
| GET    | `/api/v1/usage/timeseries`           | S    | Buckets; `?granularity=hour                                                                                                              | day&from=&to=`                                                      | P1       |
| GET    | `/api/v1/usage/records`              | S    | Paginated raw records; filters as summary                                                                                                | P1                                                                  |
| GET    | `/api/v1/usage/records/{request_id}` | S    | Single request detail (joins request log if captured)                                                                                    | P1                                                                  |
| GET    | `/api/v1/usage/live`                 | S    | Server-sent events: the requests in flight now, the requests that just finished, and the provider the gateway last reported an error for | P1                                                                  |
| GET    | `/api/v1/quotas`                     | S    | Quota windows, paged over provider groups: `{endpoint_id, provider_id, window, used, limit, resets_at, source}`; `source` ∈ `computed    | reported`; `?page=&per_page=`(house bounds §4) with the`meta` block | P1       |
| GET    | `/api/v1/quotas/{endpoint_id}`       | S    | Windows for one endpoint                                                                                                                 | P1                                                                  |
| PUT    | `/api/v1/quotas/{endpoint_id}`       | S    | Set budget caps `{monthly_cost_usd?, monthly_tokens?}`: router stops picking exhausted endpoints                                         | P2                                                                  |
| GET    | `/api/v1/quotas/{endpoint_id}/usage` | S    | The provider's own answer for one connection, served from the worker's cache; `?force=1` asks the provider at this instant: `{endpoint_id, provider_id, plan?, fetched_at, message?, cached?, failures?, last_attempt_at?, data[]}`: amounts as decimal strings, `total` absent for an unbounded bucket | P2 |

A summary's `groups[]` carries at most the 100 busiest groups, ordered by request count and then by key; `totals` still covers every row in the filtered window (`AGENTS.md` §1.7). A window with more dimension values than that is answered rather than refused, and the cap is a display bound, not a filter.

Quota worker re-checks windows per provider cadence (5h/daily/weekly/monthly), refresh countdowns,
and records `resets_at`. Cost figures are estimates for display only (reference parity).

**The published answer is cached, never fetched by the screen (2026-10-02).** A background worker
polls providers and writes their answers to `quota_published_state` + `quota_published_window`
(migration 000013); `GET /api/v1/quotas/{endpoint_id}/usage` serves from that cache, and
`GET /api/v1/quotas` carries the page's answers as an additive `published[]` in **one** batched query.
The reason is the owner's standing rule for this screen at its stated scale of hundreds to thousands
of keys per provider: asking each provider during a page read is one outbound call per account, which
§1.7 of AGENTS.md blocks outright. `?force=1` is the operator's explicit press on one card and costs
one call for that one account; any other value stays a cache read, so a stale bookmark cannot turn a
page load into provider traffic.

**A throttled account is skipped by the poller, not by the router (2026-10-13).** When the vendor
answers 429 to real traffic, the endpoint records a quota cooldown: `quota_cooldown_until` (migration
000017) is stamped fifteen minutes out and `DueForRefresh` excludes it in the `WHERE`, before the sweep's
`LIMIT`, so a throttled account cannot occupy an oldest-due slot and spend budget the accounts behind it
need. Three rules belong to it. It is a **separate column** from `rate_limited_until`, which is an input to
`Available()`: a 429 arrives on one credential of an endpoint that holds 1..N keys (§7.5) and the key that
took it is already parked by the health model, so withholding the whole account from serving would punish
the keys that never failed. It only ever **extends**: a second 429 pushes the deadline out, an earlier one
cannot pull it back, and the database takes `GREATEST`, the same shape draft 050 T7 fixed for a key's park.
And nothing **clears** it early, not even a served call: a request the model endpoint accepted says nothing
about whether the vendor will answer a usage read, so the window expires on its own and no sweeper exists.

**A page is grouped by accounts, not by counters.** `published[]` carries one entry per account
belonging to the provider groups on the page (the endpoints in `upstream_endpoints`) and the same
group selection feeds both the window rows and the account list, so a page number never means two
different sets of providers. This matters because an endpoint that has routed no traffic has no
`quota_windows` row at all: grouping cards by counted windows hid a provider that was configured,
polled, and answering, purely because nothing had been sent through it yet. Two consequences are part
of the contract:

- an account whose provider publishes no quota (`features.usage` false, and the credential-free
  virtual lane) is **absent** from `published[]` rather than answered. Its card is its counted rows.
- an account that is capable but has not been polled yet answers `never_polled: true`, with no
  numbers and no `fetched_at` to print. Absence of an answer and an answer of absence are different
  claims; the first is a queue, the second is what `message` carries.
- `failures` and `last_attempt_at` are how the reference's two failure policies survive a cache. The
  reference lets some families throw and others answer with a sentence, and a throw had somewhere to
  land: a caller that could render an error row. Under a poll worker there is no caller at that instant,
  and the worker deliberately keeps the last good figures rather than wiping them, so a literal error
  row would be a lie about data that is still on screen. The pair is the honest equivalent: the figures
  stay, and the card states that the last attempt produced nothing and when it was made. `last_attempt_at`
  is a different instant from `fetched_at` for exactly this reason: a failed poll moves the attempt and
  leaves the figures' stamp where they were said.
- `fetched_at` dates the **figures**, not the attempt. A soft answer (a `message` with `data: []`)
  is written by the scheduler, which stores the provider's sentence without touching the numbers, so
  the stored instant stays whatever the row was created with (the zero time, which serializes as
  `0001-01-01T00:00:00Z`) until a read that carried figures replaces it. Readers must not print that
  placeholder as a stamp: an attempt is not an answer, and figures can outlive the read that failed to
  refresh them, so dating them by the failure would be wrong in the other direction.

When the cache itself cannot be read, the counted windows still answer with `published_note` naming
the gap, because their truth is independent of it.

`truncated` says the page's **rows** were cut by the read ceiling, and it is always present. Paging walks
provider groups, so one group is one unit of the walk; a second ceiling bounds the rows inside the page
because a single provider holding many accounts would otherwise make one screen read unbounded (§9). The two
ceilings are different numbers and only the second can be reached without the page looking wrong: without the
flag a cut page reads as accounts that routed nothing, which is the same misstatement `published_note` exists
to avoid. Either of the page's two reads can be cut, and the page is incomplete when either was.

The cache is not `quota_windows`, and the two are never merged. A `quota_windows` row is this
gateway's own count of traffic it routed, over a closed set of window kinds with integer units and no
unit name; a published row is a provider's word for its own allocation, labelled in the provider's
vocabulary (`"Claude & GPT (Weekly)"`), and frequently not a count at all: a credit balance, a
percentage, an allowance with no ceiling. Forcing one shape into the other would render a money
balance as a percentage of something it is not. So `total` is nullable with two meanings kept apart
(NULL = no ceiling published, `0` = a ceiling fully spent), and `unit`, `unlimited`, and
`is_credit_balance` travel as separate flags. No percentage is stored: it is a display rule, and the
panel owns display rules.

Coverage is 18 of the 18 registry providers flagged `features.usage: true`, enforced by a test in both
directions rather than a list someone maintains: every fetcher key resolves to a real registry id, and
every usage-flagged provider has a fetcher. Family names are the registry provider id, read off the
endpoint's own row, so no separate family column exists.

**The collection read pages over provider groups (PORT 006, 2026-09-26).** `GET /api/v1/quotas`
carries the house pagination (`?page=&per_page=`, §4 bounds, refusal not clamping) and the `meta`
block, but on this route `per_page` counts **provider groups**, not rows: one page carries every
window of the page's groups, so a provider's card never splits across pages however many keys it
holds (the owner's monitoring scale: hundreds to thousands of keys per provider). `meta.total`
counts groups, and the provider-less lane (windows whose endpoint row is gone, the credential-free
virtual endpoint) is one group like any other. Groups are ordered by their smallest endpoint id
(first-seen in the endpoint ordering), windows keep the endpoint-then-kind order, so a client
grouping the page first-seen reproduces the server's group order. Defaults are the house ones
(page 1, per_page 25); the panel sends its card page size explicitly. The per-endpoint routes are
unchanged.

**The live stream (draft 013 F4, 2026-09-22; the combo name is draft 043 F1, 2026-10-03).**
`GET /api/v1/usage/live` is the one Usage read that is
not a period window: an in-flight request exists only between two reads, so no poll can state one, and
the route carries the three facts a window cannot. Each frame is **full state**, not a delta, for
`active` (the requests being routed right now, oldest first), `recent` (the requests that just finished,
newest first), and `error_provider` (the provider the gateway last reported an error for, or an empty
string). An `active` entry carries `combo` beside `model`: the name of the model combo the client
addressed, or an empty string when the request addressed a single model. The two are different facts about
one call (the combo is what the caller named and `model` is the member that answered), which is why the
field is added alongside rather than replacing anything, and it is always present, so "no combo" is stated
rather than left as a missing key. The field is additive and v1's shape is unchanged otherwise; `recent`
carries no combo, because nothing on the panel reads a finished row's combo from the stream. Both lists are always arrays and never `null`: an empty in-flight set is a fact, and `null`
would be a second spelling of it. The frame is sent when that state changes, and an idle connection
receives an SSE comment (`: ping`) rather than a frame, so a client counting frames is never told a
change happened. The status line and the SSE headers are committed with the first frame, which is the
§4 rule every stream in this API follows: a failure before that point is an ordinary HTTP error in the
management envelope, and the session gate answers before any of it. Both reads behind the frame are
bounded: `recent` is a fixed window (5 minutes) and a fixed row limit (20), and `active` is bounded by
the marker set it reads, so the frame has a fixed maximum size however busy the gateway is. Nothing on
this path aggregates and the frame has no field for a total, so the stream is structurally unable to
restate what `summary` and `timeseries` returned. The in-flight set is a Redis sorted set
(`pannelai:usage:active`) scored by each request's start instant, written by the chat, media, and
embeddings planes at their outbound seam and removed when the call returns; a marker older than 60
seconds is treated as stale and pruned, so a gateway that dies mid-request cannot leave a node lit
forever. The 60 second window matches the panel's own guard, so both halves of that rule use one
figure. Only the chat plane names a combo on a marker: the media, embeddings and SystemOne planes refuse a
combo before they mark anything, so their markers carry an empty one. A member the reading build cannot
decode is skipped and **left in the set**, not removed: the payload crosses a Redis instance more than one
process writes to, and deleting a value the reader does not recognize would let a build with no idea what
it erased suppress another process's live request. The score prune the same read runs collects a genuinely
dead member inside the 60 second window, and the decoder still refuses to return a foreign member, so the
A08 posture on a shared value is unchanged.

**Aggregate latency is a sum (draft 010 F3, 2026-09-22).** `latency_ms` on a `UsageTotals` block,
which is the summary's own totals, every `groups[]` row, and every `buckets[]` point, is the **sum**
of the matched requests' own durations, so it grows with the request count and is not comparable
between two windows of different traffic. It is deliberately not a mean: the field is the sum the
projection already computes, and changing it would silently restate every stored comparison. The
per-request picture is `latency_p50_ms` and `latency_p95_ms`, computed over the same rows by the
database; `latency_ms` on a single `UsageRecordResponse` is that one request's own duration. The
contract states all three semantics on the fields themselves, so a consumer that only reads the
served OpenAPI document learns them without this section.

**Free-text `q` scope (draft 010 F8, 2026-09-22, owner decision D4 = expand).** `q` is a
case-insensitive substring match over the row's identity and failure fields as well as its model,
because the panel's placeholder promises a request id and an error code and an operator searching
the id visible on screen must not read an empty table. Usage reads (`summary`, `timeseries`,
`records`) match `request_id`, `id`, `error_code`, and `model`; `logs/requests` matches
`request_id`, `error`, and `model`. The value is still one bind parameter bounded to 200 characters,
so the pattern is never built from caller text (OWASP A05), and a value matching nothing answers an
empty `200` rather than an error.

**Ingest and enforcement (register G22, 2026-09-20).** A served request advances the
Redis window counters for the endpoint it resolved to: chat and embeddings advance by the
tokens the upstream billed, media and the models list advance by one per call (no token
usage), and a call refused before an upstream attempt advances nothing. Counters advance
in the accounting sites (`service/chat_record.go`, `service/dataplane_record.go`) through the
`QuotaRecorder` seam, which is the one path a nil store leaves empty rather than failing
the call. The flush worker drains counters into `quota_windows.used_units` by endpoint and
window, overwriting not adding so a retried batch is not double-counted.

The budget cap is the enforcement half: the selector consults `QuotaCap.Exhausted` over
`MonthlyUsage` before returning an endpoint, and skips any whose month-to-date spend has
reached its stored cap. A missing cap is never exhausted, "uncapped" and "used up" are
distinct, and a failed cap read fails open, so a control-plane outage cannot lock the data
plane out. The quota re-check worker remains deferred to P2 (§10); a cap is enforced on the
next request as soon as one is written, with no separate re-check needed until a provider
reports its own windows.

**Cap write bounds (draft 005 F2/F5, 2026-09-20).** `PUT /api/v1/quotas/{endpoint_id}`
refuses an endpoint id the gateway does not have configured with `NOT_FOUND`, because a cap
on an endpoint no selector reads is a typo the caller should see rather than a row nothing
uses; the existence read is the same `upstream_endpoints` row §7.5 serves. Both cap amounts
are validated against one rule set shared by the wire boundary and the domain constructor,
so the two cannot return different errors for one body: non-negative, at most 1,000,000,000
USD for the cost and at most 1,000,000,000,000 tokens for the token cap (a value past either
is a typo, not a budget), and a zero cost cap with no token cap beside it is refused.

**The published read is not a window (draft 036 §7, 2026-09-28).** `GET
/api/v1/quotas/{endpoint_id}/usage` asks the provider what it sells this connection, and it
is a separate body from the routes above rather than another row among them. The reason is
the shape of `quota_windows`: `window` is a closed enum of reporting cadences, `used` and
`limit` are integers, and there is no unit column (Q15). A Qoder `credits` balance with one
reset does not fit that without being recorded as a percentage of something it is not, and
the two answers legitimately disagree: a gateway counter knows what it sent, a provider
knows what it sold. So neither corrects the other.

Rules of the route: the endpoint's `auth_type` decides which sealed secret is opened, exactly
as routing decides it, and an account token is never handed over as an `APIKey` or the reverse.
A provider whose registry entry lacks `features.usage`, a key account under a provider whose
usage endpoint reads an account token (`features.usageApikey` false), and an account with no
stored credential are all refused before any outbound call, so the answer is this gateway's
fact rather than the provider's 401. Amounts cross the wire as decimal strings at the
precision the provider reported (§4 applies to reported money too), `total` is **absent** for a
bucket the provider leaves unbounded (which is a different state from a ceiling of zero), and
`resets_at` is the refill instant, or the expiry for a pack that never refills. A provider that
answers with an error, a refusal, or nothing publishable is a `200` carrying `message` and an
empty `data`, because the card renders that sentence rather than failing the page; only the
refusals above are non-2xx.

### 7.13 Logs

| Method | Path                                 | Auth | Description                                                      | Phase |
| ------ | ------------------------------------ | ---- | ---------------------------------------------------------------- | ----- |
| GET    | `/api/v1/logs/requests`              | S    | Paginated; `?from=&to=&status=&endpoint_id=&model=&q=`           | P1    |
| GET    | `/api/v1/logs/requests/{request_id}` | S    | Full captured req/resp (if capture enabled)                      | P1    |
| DELETE | `/api/v1/logs/requests`              | S    | Purge (respects retention config)                                | P1    |
| GET    | `/api/v1/logs/console`               | S    | In-memory ring buffer (last N lines, mirrors `consoleLogBuffer`) | P1    |
| DELETE | `/api/v1/logs/console`               | S    | Clear buffer                                                     | P1    |

Body capture governed by `settings.logging` (§7.14): off by default; when on, truncated to
`capture_body_max_bytes`.

### 7.14 Settings

| Method | Path               | Auth | Description                                    | Phase |
| ------ | ------------------ | ---- | ---------------------------------------------- | ----- |
| GET    | `/api/v1/settings` | S    | Typed settings object (secrets never returned) | P1    |
| PATCH  | `/api/v1/settings` | S    | Partial update, validated per key              | P1    |

v1 settings surface (subset of reference `DEFAULT_SETTINGS`):

```json
{
  "security": { "require_login": true, "require_api_key": true },
  "routing":  { "combo_strategy": "fallback", "combo_sticky_limit": 1, "sticky_limit": 3, "fallback_strategy": "fill-first", "provider_strategies": {}, "key_park": { "auth_seconds": 120, "rate_limit_seconds": 2, "transient_seconds": 30 }, "failover": { "total_ms": 30000, "max_attempts": 8 } },
  "network":  { "outbound_proxy_enabled": false, "outbound_proxy_url": "", "outbound_no_proxy": "", "outbound_proxy_strategy": "fallback", "provider_proxies": {} },
  "token_saver": { "see §7.9" },
  "reasoning": { "provider_thinking": {} },
  "logging":  { "request_capture_enabled": false, "retention_days": 2, "capture_body_max_bytes": 65536, "observability_max_records": 1000 }
}
```

`routing.failover` bounds one client request's whole credential walk: `total_ms` is the wall clock the
PRE-COMMIT walk may spend (default 30000, stored bounds 1000..120000) and `max_attempts` how many
credentials it may spend (default 8, bounds 1..200). Both exist because the chain is a product, not a
sum: a combo of 64 members, 100 accounts each, 100 keys each, each with a transport retry above it, and
every one of those steps carried its own per-call deadline with nothing above it. The attempt count is
the bound a deadline cannot give, for an upstream that answers instantly with an error on every key it
holds. Neither bound ever turns an answer the caller received into a failure: once a frame has reached
the client the stream is committed and the idle guard owns it. A walk cut short after it had reached an
upstream is `UPSTREAM_TIMEOUT`; one stopped before it reached any is `NO_PROVIDER_AVAILABLE`, and no new
§8 code is added for either. A budget that cannot be read applies the documented one, the same rule
rotation follows, because a settings outage must not hand a caller an unbounded walk and must not refuse
a request it could serve. Env knobs are not offered for either bound, the rule `DATA_PLANE_STICKY_LIMIT`
already established: this settings document is the only source.

`routing.fallback_strategy` (`fill-first` | `round-robin`, default `fill-first`) is the credential
rotation default for every provider, and `routing.provider_strategies` overrides it per provider id,
the reference's own `providerStrategies` shape: `{"<provider_id>": {"fallback_strategy": "...",
"sticky_limit": N}}`. An absent entry inherits the global default; an absent `sticky_limit` inherits
`routing.sticky_limit` (default 3). The policy governs the credential walk of any request through
that provider (§7.5), not only combo members; the combo's own rotation stays `combo_strategy` /
`combo_sticky_limit`. `provider_strategies` is written whole, like the reference's PATCH, so a
read-modify-write is what changes one provider.

`routing.key_park` holds the key-parking budget the health model applies (§7.5): `auth_seconds` (1..900,
default 120) is the first credential-shaped failure's window, `rate_limit_seconds` (1..300, default 2) the
first 429's, `billing_seconds` (1..3600, default 900) the first 402's, and `transient_seconds` (1..300,
default 30) the flat window an answered 5xx takes. Each window
is PATCHed on its own, because retuning one failure class must not reset the other two, and a provider entry
may name the same three keys to retune one account family alone: `{"<provider_id>": {"key_park":
{"transient_seconds": 45}}}`. An entry that names no window inherits every one from the group, and an entry
that sets nothing at all is refused like the rotation rule refuses an empty entry. The windows are read per
failure, so a retune takes effect on the next parked key without a restart. The ceilings (1h, 5m) and the
doubling rule are not configurable: they are what bounds how long a dead credential can stay out of rotation
after the last successful call.

`routing.failure_classes` retunes what the router *does* with a failure it recognised (§7.5), keyed by class
name: `action` is one of `park` (withhold the credential for its rest, then move on), `rotate` (move on and
withhold nothing), or `stop` (end the request on this failure, because no other credential answers it
differently); `ceiling_seconds` (1..2592000) bounds a wait the gateway computed itself, and
`default_cooldown_seconds` (1..2592000) replaces the class ladder with a flat park. Each field is optional on
its own, a provider entry merges over the group over the documented default, and only the six classes that
implicate a credential may be named: `TARGET_UNREACHABLE`, `GATE_BLOCKED`, and `REQUEST_INVALID` park nothing,
so an entry for one of them would be configuration read by nobody and the write refuses it. The classes the
gateway recognises are `RATE_LIMIT_TEMPORARY`, `QUOTA_EXHAUSTED`, `AUTH_INVALID`, `BILLING_EXHAUSTED`,
`SERVER_TRANSIENT`, `TARGET_UNREACHABLE`, `GATE_BLOCKED`, `REQUEST_INVALID`, `UNKNOWN`. A reset the vendor
stated in its own body outranks every window here: the class ceiling is what bounds a misread date, not what
shortens a promise.

An emptied URL clears the stored value: `network.outbound_proxy_url: ""` and
`token_saver.headroom.url: ""` both store the clear, because the panel sends `""` when the operator
empties the field and the value is only writable through this PATCH. A malformed URL is still
refused, and enabling headroom with no destination is still refused (`url is required when
headroom is enabled`). Enabling the outbound proxy with no URL is accepted: since PORT 008 the pool
rows are the route and the URL is the last resort, so a pool-only deployment stores `""` and the
panel states the pool (or, with an empty pool, direct) rather than refusing the save.

`network.outbound_proxy_strategy` (`fallback` | `round_robin`, default `fallback`) picks the pool
walk's order (§7.11). The read answers the effective value, never a blank: a document stored before
the key reads as `fallback`. The write is the closed set (the reference's `random` is deliberately
not ported), and a non-nil empty string is refused at the boundary, unlike the URL fields, because
the strategy has no empty member: the reset lever is sending `fallback`, the default's own name.

`network.provider_proxies` binds proxy pools per provider (PORT 009, §7.11), the reference's own
per-provider shape: `{"<provider_id>": {"pool_id": "<row id>" | "__none__", "strategy": "fallback" |
"round_robin"}}`. Both fields are optional because an absent one inherits the global setting:
`pool_id` absent means **Global** (follow `outbound_proxy_*`), the sentinel `__none__` means **None**
(dial direct, past a global switch that is on), and a stored row id is a **pin** that leads the
provider's walk with the other usable rows after it. `strategy` absent inherits
`outbound_proxy_strategy`. The map is written whole, like `provider_strategies`, so a read-modify-write
changes one provider, and deleting an entry returns that provider to the global setting. An entry that
sets neither field is refused (`pool_id` and `strategy` both empty), and a `pool_id` that names no
stored row is refused by name, so a binding cannot be stored against a row that does not exist (a row
deleted later leaves the binding in place, and the walk simply skips it).

`reasoning.provider_thinking` sets one reasoning mode per provider, the reference's own
`providerThinking` shape: `{"<provider_id>": {"mode": "<word>"}}`. The vocabulary is ten words: the
two fixed states `on` (ask for thinking, the reference's 10000-token budget) and `off` (ask for no
thinking), and the level names `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, and
`thinking` (z.ai's own word for the same request). The mode is normalized onto the resolved model's
wire format when a request reaches that model (§7.15), so one stored word means the same intent
across OpenAI, Claude, Gemini, and the vendor dialects. A level the resolved model does not accept is
answered there with the nearest level it does, so one stored word never names a control a model was
never offered. An absent entry follows the reasoning setting each request already carries; the panel's
picker offers `auto` for that state and deletes the entry,
which is the reference's own rule (`saveThinkingConfig`). The levels a picker offers are the ones the
provider's models accept, read from the model rows rather than stored here: the provider detail
carries their union as `thinking_levels` (§7.4) and each catalog and custom-model row carries its own
set (§7.6). Both halves of a provider's model set feed that union (the registry's declared models and
the rows the operator declared), because a custom node has no registry models at all and a registry
provider's declared rows are callable models too. The map is written whole, like `provider_strategies`
and `provider_proxies`, so a read-modify-write changes one provider, and a mode outside the vocabulary
is refused by name.

### 7.15 Data Plane (OpenAI/Anthropic/Gemini-compatible, gateway-key auth)

Model string resolution order (mirrors reference `getComboModels` + aliases):
`combo name → alias → provider/model → 404 MODEL_NOT_FOUND`.

| Method | Path                                                   | Wire format      | Description                                             | Phase |
| ------ | ------------------------------------------------------ | ---------------- | ------------------------------------------------------- | ----- |
| GET    | `/api/v1/models`                                       | OpenAI           | `{object:"list", data:[...]}`: routable models + combos | P1    |
| POST   | `/api/v1/chat/completions`                             | OpenAI           | Chat, stream + non-stream                               | P1    |
| POST   | `/api/v1/responses`                                    | OpenAI Responses | Responses API                                           | P3    |
| POST   | `/api/v1/messages`                                     | Anthropic        | Claude messages, stream + non-stream                    | P1    |
| POST   | `/api/v1/messages/count_tokens`                        | Anthropic        | Token counting                                          | P3    |
| POST   | `/api/v1/embeddings`                                   | OpenAI           | Embeddings                                              | P1    |
| POST   | `/api/v1/systemone`                                    | Native           | System One (Jev) decision models                        | P2    |
| POST   | `/api/v1/audio/*`, `/images/*`, `/videos/*`, `/search` | OpenAI-ish       | See §7.10                                               | P2    |

`GET /api/v1/models` lists what this table calls *routable*, and the word has one definition: a model
the resolver in this section could place on a request. Three rules follow from that, and they are the
router's own rules rather than a listing policy invented beside it.

- A provider lists when it holds at least one endpoint the selector would pick, or when it needs no
  credential and the selector synthesizes an endpoint for it. `ActiveProviders` is the same candidate
  predicate the selection path narrows by, so a backoff window keeps a provider listed and a disabled
  or errored one drops it: an endpoint in a backoff window is served again when the window closes,
  while an errored one is a configuration the operator has to change.
- A model an operator added through §7.6 lists beside the provider's declared models. This matters most
  for a custom node, whose upstream may refuse to enumerate itself: the operator's own rows are then the
  only true statement about what the node serves.
- An id is spelled the way a client sends it. A custom node is addressed by the prefix its operator
  chose; a registry provider by its id. Both resolve, and only the first is a string a human typed.

A provider with no translator, a non-chat model kind, and a pair in the disabled set stay excluded, and
a combo lists whatever its members' providers are doing, because a combo is addressed by name and the
selector walks its members per request.

Request pipeline (port of `sse/handlers/chat.js` + `open-sse`):

```
auth → schema validation → bypass detection (naming/warmup) → model resolve
  → required-capability detection → combo/adapter augmentation (§7.7, §7.8)
  → format translation (OpenAI↔Claude↔Gemini) → reasoning control (§7.14)
  → token savers (§7.9)
  → endpoint+key selection (cursor, parked keys, quota; per-request credential
    failover within the provider, §7.7) → upstream call
  (timeout/retry/proxy) → response translation → usage + quota + log recording
  → SSE passthrough / JSON response
```

The translation and the reasoning control both run once per leg, before any credential is spent, and
the token savers run after them: a saver that rewrites messages sees the body the upstream will
actually receive, thinking fields included. That is the reference's own order (`chatCore.js` applies
thinking inside translation, then runs the savers on the final body).

**What a served answer names as its model (2026-09-28, extended 2026-09-29).** `POST /chat/completions`
and `POST /messages` report the model the caller asked for, not the name the upstream echoed in its
answer. An upstream is entitled to answer a routed model under its own label (Qoder answers every model
it serves as `auto`), and that label is frequently not something the caller can send back: a client that
reads `auto` off the answer and retries it reaches a pool the vendor refuses with `429`.

When the model string addressed a **combo**, the answer carries the combo's name. A combo is a model
name the operator wrote and the client sends, and a `round_robin` combo hands the same client a
different member on every request, so naming the resolved member answers the caller with a routing fact
it cannot use and cannot re-send. Resolution stays a backend concern: the usage row, the quota window,
and the rotation are still keyed by the member that actually served the call, and the combo name travels
separately as the log's combo identity. The Responses-emulating client route names the answer by its own
resolved id rather than the upstream's echo, and a combo overrides that too.

Where the client's wire already matches the upstream's, the body is forwarded as written apart from this
one name, which is stamped onto it: a gateway that re-encoded the answer to relabel it would drop fields
its schema does not model, and a gateway that forwarded it untouched would hand back the vendor's label
and answer the whole rule nowhere on the most-travelled path.

**The smallest ceiling a model can answer within (2026-09-29).** A model entry may declare
`min_output_tokens` in the registry: the output ceiling it still answers within. A connector raises a ceiling
the client sent to that floor (and never below the wire's own minimum) instead of forwarding one the model
spends entirely on thinking. This is the one case the gateway writes a number the upstream would have
accepted, so it is bounded three ways: it applies only to a ceiling the client already sent, never to an
absent one; the floor is declared per model, so a model that does not declare one is untouched; and it
raises rather than replaces, so a ceiling above the floor is forwarded byte for byte. The raise applies on
either wire: the Responses path renames the ceiling to `max_output_tokens` and bounds it, and the chat path
bounds `max_completion_tokens` or `max_tokens` in place, following the same precedence between the two keys
the upstream reads. Because a raise is the one number the gateway writes larger than the client sent, it
stops at half the model's declared `context_length`, at its declared `max_output_tokens`, and at 4096 when
the model declares no window at all: asking above the window is answered 400, so a floor that cannot be
raised to is skipped and the client's own ceiling travels. Declared floors, each the smallest ceiling that
finished a `write_file` tool call against the live upstream (measured 2026-09-28 and 2026-10-16): Muse Spark
1.3 Contributor Free 2048, DeepSeek V4.1 Flash Free 2048, Space Bunny Free 1024. A floor is a mitigation and
not a cure: one of those models spent 2499 of a 2500 token ceiling on thinking and answered with nothing, so
a larger ceiling can still be consumed whole.

**A tool call the ceiling cut is a length stop.** A Responses answer whose status is incomplete for
`max_output_tokens` while a call is still open reports `finish_reason: length` (and a Responses client is
closed with `response.incomplete` carrying that reason), not `tool_calls`: the arguments never closed, so the
client cannot dispatch it and must be told the answer was cut. A call the answer closed before the stop is
still reported as `tool_calls`, because dropping a complete call would discard a request the client can make.
The stream reads the cut off the item lifecycle (`output_item.added` without its `output_item.done`) and the
fold reads it off the arguments themselves (absent, blank, or not a JSON object), through one function, so the
two directions cannot disagree about one answer.

Authentication runs first, before the body is read or validated: an unauthenticated caller is refused
with `401 UNAUTHORIZED` whatever its body looks like, so a malformed payload cannot be used to probe the
request schema, and an oversized body is never read for a caller who has presented no credential
(register F2 of draft 009).

**The reasoning control and the `(level)` suffix.** A client may append a suffix to the model string
it asks for: `model(high)`, `model(none)`, `model(auto)`, or `model(<budget>)` with an integer token
budget. The suffix is stripped before resolution (the registry and the catalog know the bare id),
and carried as this call's override, so every leg of a combo and the fusion judge see it. Precedence
is suffix over the request's own reasoning setting over the stored provider mode (§7.14), the
reference's own order (`thinkingUnified.js` `applyThinking`): a request that already carries a
reasoning setting is never overridden by the stored mode, and a suffix always wins. The resolved mode
is written into the translated upstream body in the model's own format (a `thinking` object with a
budget, a `reasoning_effort` level, Gemini's `thinkingConfig`, or a vendor dialect such as z.ai's
`thinking` object), and the levels map onto budgets and efforts through the reference's own tables.
One stored mode is applied to every model on that provider, so before either OpenAI shape writes a
level the model's own accepted list (§7.6, the same list the picker reads) is asked: a level it carries
travels unchanged, one it does not becomes the nearest accepted level below, or the nearest above when
nothing below is accepted. `none` is never that fallback, because disabling thinking is a different
decision from spending less of it, and a model with no declared list keeps the level as named: guessing
vocabulary for a model the tables do not know would rewrite a control its own provider documented.
A model the registry does not report as reasoning is left exactly as the client sent it, because a
field its upstream does not read is a request the upstream may refuse, and so is a body the gateway
cannot parse.

**The panel playground is a §7.15 client, not a route group.** The reference serves its basic-chat
page from the same origin; pannelAI's panel is a separate app, so its playground calls the routes
above with `Authorization: Bearer <gateway key>` it creates through §7.3, exactly like a CLI tool.
No playground-specific endpoint exists, and the page's contract lives in SPEC-UI.

### 7.16 Skills (agent skill catalog)

The reference's `/dashboard/skills` page is a static catalog of **agent skill documents**: one
`SKILL.md` per gateway capability, hosted in the product's own repository, whose raw URL the user
copies into any AI agent so the agent learns the capability without the operator explaining it.
pannelAI ports the same shape: the gateway serves the catalog, the documents live in the owner's
skills repository, and the panel renders what the route returns. The catalog is embedded static
data (Locked Decision 3's registry rule), carries no database table, and lists one entry per
capability endpoint this gateway actually serves, the entry skill first.

| Method | Path             | Auth | Description                                                                                            | Phase |
| ------ | ---------------- | ---- | ------------------------------------------------------------------------------------------------------ | ----- |
| GET    | `/api/v1/skills` | S    | `{data: [{id, name, description, endpoint, entry, raw_url, blob_url}]}`; `entry` marks the index skill | P4    |

`endpoint` is the §7.15 path the skill teaches (`/chat/completions`, `/images/generations`,
`/audio/speech`, and the rest); `raw_url` and `blob_url` derive from the repository constants
beside the catalog, the same derivation `src/shared/constants/skills.js` performs. The documents
themselves are owner-authored content in that repository: the route serves metadata and links,
never a `SKILL.md` body, so no capability doc can drift from what the gateway serves.

### 7.17 API Docs (machine-readable contract)

The reference keeps its docs in an external gitbook; pannelAI serves the contract itself, because
a self-hosted gateway's panel cannot assume internet access, and the egress guard (§9) exists to
notice when it tries.

| Method | Path                   | Auth | Description                                                                | Phase |
| ------ | ---------------------- | ---- | -------------------------------------------------------------------------- | ----- |
| GET    | `/api/v1/openapi.json` | S    | The OpenAPI document of both planes; `application/json`, no error envelope | P4    |

The document is embedded at build from the same source of truth as this spec and names every
registered route of §7; a route missing from it is a build failure, not a doc lag. The response is
the document itself, so a reader can diff the served contract against the spec that produced it.

### 7.18 Changelog (served release notes)

The reference's `ChangelogModal` fetches a GitHub changelog URL from the browser. pannelAI serves
its own history instead: the binary carries the release notes it was built from, the panel reads
them over the management API it already has, and nothing external is fetched.

| Method | Path                | Auth | Description                                             | Phase |
| ------ | ------------------- | ---- | ------------------------------------------------------- | ----- |
| GET    | `/api/v1/changelog` | S    | `{data: [{version, date, title, notes}]}`, newest first | P4    |

Entries are embedded at build from the repository's changelog file. The route is read-only and has
no database table, because the changelog describes the binary and the binary carries it.

## 8. Error Codes (management envelope)

| Code                    | HTTP | Meaning                                                                                                               |
| ----------------------- | ---- | --------------------------------------------------------------------------------------------------------------------- |
| `VALIDATION_ERROR`      | 400  | Payload failed schema validation                                                                                      |
| `UNAUTHORIZED`          | 401  | Missing/invalid session or gateway key                                                                                |
| `FORBIDDEN`             | 403  | Authenticated but not permitted                                                                                       |
| `NOT_FOUND`             | 404  | Unknown resource (incl. unknown `provider_id`)                                                                        |
| `MODEL_NOT_FOUND`       | 404  | Data plane: the model string resolved to nothing (§7.15's last resolution step)                                       |
| `METHOD_NOT_ALLOWED`    | 405  | Verb is not registered for that path (router-level rejection)                                                         |
| `CONFLICT`              | 409  | Uniqueness / referential conflict (e.g. deleting last key)                                                            |
| `RATE_LIMITED`          | 429  | Gateway or login rate limit hit                                                                                       |
| `NO_PROVIDER_AVAILABLE` | 503  | Data plane: all endpoints/keys for the model are unhealthy or quota-exhausted                                         |
| `BILLING_EXHAUSTED`     | 503  | Data plane: every account that could serve the request answered 402, so the vendor credit behind the gateway is out  |
| `UPSTREAM_ERROR`        | 502  | Upstream returned unrecoverable error                                                                                 |
| `UPSTREAM_REJECTED`     | 400  | Data plane: the upstream rejected the request itself (a 4xx other than 401/402/403/404/429); the failover chain stops |
| `UPSTREAM_TIMEOUT`      | 504  | Upstream timeout after retries                                                                                        |
| `INTERNAL_ERROR`        | 500  | Unexpected; logged with `request_id`                                                                                  |

`PROVIDER_NOT_ROUTABLE` is a **data-plane** code, so it is returned in the OpenAI error envelope
(§4), not the management one: the caller is a CLI tool, not the panel. It is returned when a request
names a provider whose wire format the gateway does not translate and for which no connector is
registered. It exists so that case is a named, actionable error rather than a 502 that reads like an
upstream outage. Which providers are in that set is published by `GET /api/v1/providers` as a
`routability` field (§7.4), computed from the registry entry's format, so the panel can warn before a
user configures an endpoint that can never answer.

### 8.1 Wire shapes settled before the endpoint DTOs

These decisions were taken before the schema layer was written, because each one changes the shape a
client sends and rewriting it later would mean rewriting the DTOs and every caller.

| Question                                                          | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | Reason                                                                                                                                                                                                      |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| How is a credential's auth type expressed?                        | The API accepts `api_key`, `oauth`, `no_auth`. The registry's own vocabulary (`apikey`, `none`, `cookie`) is **mapped at the boundary**, not leaked: `apikey`→`api_key`, `none`→`no_auth`, and `cookie` is rejected with `VALIDATION_ERROR` because a browser-session credential is not a supported auth type in v1 (§2.2 leaves its tooling out).                                                                                                                                                                     | Two vocabularies exist for real reasons, but only one may cross the wire; leaking both would make every client branch.                                                                                      |
| Does bulk change the single-create shape?                         | No. `POST /endpoints` takes `{provider_id, label, auth_type, priority?, keys:[…]}`; `POST /endpoints/bulk` takes the same fields per element of an `endpoints` array. The single route is the array-of-one case, so one validator serves both.                                                                                                                                                                                                                                                                         | Duplicate shapes drift; one shape with two entry points does not.                                                                                                                                           |
| Bulk OAuth credential import shape                                | `POST /providers/{provider_id}/oauth/bulk` takes `{accounts:[{access_token, refresh_token?, expires_at?, scopes?, label?, account?}]}`. `access_token` and `refresh_token` are **required to be non-empty** when present, are sealed immediately, and are never returned; the response carries the endpoint id, label, and account identity only. `account` is `{name?, email?, machine_id?, workspace_id?}` and, with the provider's auth modes, decides whether a re-import updates an existing account or adds one. | The tokens are the only fields whose secrecy matters, so the response shape is defined by what it must _not_ carry.                                                                                         |
| Are partial bulk failures allowed?                                | No: a batch is validated in full and applied in one transaction. The response reports every row by index (`{index, id?, error?}`) so a client can show which row was rejected, but nothing is written unless all rows pass.                                                                                                                                                                                                                                                                                            | A half-imported account list is harder to reason about than a refused batch.                                                                                                                                |
| Can a media service use the provider's chat credential placement? | No: each media kind carries its own `auth_type`/`auth_header`, and `auth_header: key` means a **query parameter**, not a header.                                                                                                                                                                                                                                                                                                                                                                                       | Measured in the reference: Gemini's embedding config uses a query-param key while its chat transport uses a header. Reusing the transport's placement authenticates incorrectly rather than failing loudly. |

## 9. Non-Functional Requirements (from AGENTS.md, binding)

1. Files ≤ 250 lines (generated exempt); headers per §1.2; `gofmt`, `golangci-lint`, `go vet`,
   `go test -race`, `gitleaks`: all wired via `scrypts/` hooks/gates (pre-commit, pre-push).
2. Layer flow `schema → domain → repository → service → handler → router`; no `net/http` in service.
3. No `any`/`interface{}` outside declared decode boundaries; env → typed validated `Config` at boot.
4. Every goroutine recovers panic; workers state retry policy + dead-letter behavior in code docs.
5. No unbounded queries; `usage_records`/`request_logs` always paginated; indexes per §6.
6. Pool limits set explicitly; Redis required for limiter/sticky/circuit state.
7. Cross-service imports forbidden; shared code goes to a shared module, never vendored.
8. `SYSTEM_MAP.md` updated in the same PR when topology/data flow changes; PR description states
   whether docs were reviewed.
9. Every outbound dial goes through the process-wide egress guard (`internal/netguard`,
   `EGRESS_ALLOWED_TARGETS`): the chat/embeddings/media data plane, the connectivity probe, the
   OAuth token client, and the proxy test share one guard and one guarded HTTP client. Loopback
   and private ranges are refused unless the operator names them in the allowlist: a self-hosted
   upstream (§7.10) needs its address listed, and a malformed entry fails the boot.

## 10. Delivery Phases

| Phase  | Content                                                                                                                                                                                                        | Exit criteria                                                                                                   |
| ------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| **P0** | Go skeleton, config, migrations, health/version, auth, gateway keys, `scrypts` gates                                                                                                                           | login + key CRUD tested (happy/validation/auth per route)                                                       |
| **P1** | Provider registry port (YAML), upstream endpoints + multi-key, models catalog, combos (fallback/round_robin), vision adapter, chat data plane (OpenAI + Anthropic), embeddings, usage + quotas, logs, settings | CLI tool completes a request through combo fallback; `-race` clean                                              |
| **P2** | OAuth providers + refresh worker, fusion strategy, combo test, media providers + media data plane, proxies, token-saver config, budget caps, custom/alias/disabled models                                      | OAuth provider round-trip; TTS/embeddings passthrough verified                                                  |
| **P3** | Responses API, count_tokens, native token-saver engine (new spec: `002-TOKEN-SAVER`)                                                                                                                           | parity spot-checks vs reference (002 §9 records their status)                                                   |
| **P4** | Skills catalog, openapi.json, changelog routes (§7.16 to §7.18); panel playground (SPEC-UI page over §7.15, no new route)                                                                                      | the three routes tested (happy/validation/auth per route); the served openapi.json names every registered route |

_Changelog 2026-09-17: §7.4 publishes `routability` (`native` / `connector`) and the per-kind `media` block; §8.1 records the five wire shapes settled before the endpoint DTOs (auth-type mapping, one create shape for single and bulk, the OAuth bulk import shape, all-or-nothing batch semantics, and per-kind credential placement). Rationale: four providers on the owner's list speak protocols P1 does not translate, so "configured but always failing" needed to become a value the panel reads, and the bulk routes needed a shape before their DTOs existed._

## 11. Locked Decisions

1. Single version prefix `/api/v1`; data plane lives under it (clients set `base_url = http://host:8080/api/v1`).
2. Multi-key-per-endpoint is a **new** capability not present in the reference (explicit user requirement).
3. PostgreSQL + Redis replace SQLite; provider registry is embedded static config, not DB rows.
4. Token saver = config surface in §7.9; the native engine ships in P3 under
   [`002-TOKEN-SAVER.md`](./002-TOKEN-SAVER.md) (this decision is amended by that spec, as §10's P3 row
   always planned).
5. `app-ui` never touches PostgreSQL/Redis; management API is its only surface.

## 12. Open Questions (resolve before P1 code)

1. Default listen port for `app-serv` (reference used 20128): propose **8080**.
2. Session token format: opaque random nonce + HMAC-SHA256 signature in `pannel_session`; Redis stores the nonce digest with TTL for revocation. JWT is not used because immediate revocation is required.
3. Registry port scope: all 120+ providers in P1, or apikey-category first (~40) and OAuth set in P2?
   **Resolved 2026-09-26:** neither: the owner's KEEP list fixes the served set at 34 providers (see §6
   and the changelog); the generator's allowlist is where the set lives.

---

_Changelog 2026-09-11: initial draft (feature mapping from reference `~/ai-gateway` @ 9Router 0.5.55); same day: added 002 OpenAPI companion cross-link + OAuth callback headless mode._
_Changelog 2026-09-17: P0 auth contract implemented: `/api/v1` session routes, HMAC-signed `pannel_session`, Redis revocation/lockout, and session-gated gateway-key CRUD._
_Changelog 2026-09-16: marked the `caveman` token-saver key DEPRECATED with removal scheduled for `/api/v2`, to match the owner decision; linked the panel contract at `docs/SPEC-UI/001-SPEC-UI.md`._
_Changelog 2026-09-16: §8 adds `METHOD_NOT_ALLOWED` (405): the router registers routes method-aware, so a wrong verb is rejected before any handler runs and needs a code that maps to 405 rather than borrowing `VALIDATION_ERROR` (which §8 binds to 400). §6 records that `gateway_keys.name` is unique._
_Changelog 2026-09-17: §7.4 and §7.5 add the two routes the owner requirements name and the spec lacked: custom provider nodes (OpenAI-compatible / Anthropic-compatible) in §7.4, and multi-account bulk onboarding (endpoint batch, key batch, OAuth credential import) in §7.5. Both are P1, because the reference ships the node feature at the same surface level and every provider is multi-account by requirement._
_Changelog 2026-09-19: §7.4 records the callback's two answers and the redirect-origin rule, because the panel (SPEC-UI §6.3) has to read the outcome the browser lands with. The callback is public by necessity and its origin never comes from the request: a configured `PUBLIC_BASE_URL` wins, the staged `redirect_uri` origin is only a fallback, and with neither the route answers JSON instead of redirecting._
_Changelog 2026-09-19: §7.7 records the fusion execution the reference fixes, now that the data plane runs it: a non-streamed tool-less panel, the judge receiving the client's request plus the directive, the 1-answer and 0-answer degradations, and that panel spend stays outside the request's usage row. Also: a combo whose leading reference no longer resolves now starts from the first reference that does, instead of failing the whole combo: the engine already skipped such members._
_Changelog 2026-09-19: §7.7 records round_robin execution: the engine asks `ComboService.Order` for the order through the `dataplane.ComboOrderer` seam, so the distribution rule stays in one place and the combo's own `sticky_limit` is what reaches the store. An order that cannot be produced falls back to priority order, because rotation is an optimisation, not a correctness input. Before this, `ComboService.Order` had no production caller and the engine walked the stored order for every strategy._
_Changelog 2026-09-19: §7.7's combo test route now fixes its answer: `{combo_id, combo, strategy, results:[{ref, role, ok, provider_id, model_id, endpoint_id, latency_ms, error_code, error}]}`, one entry per stored reference with a fusion combo's judge last (`role: "judge"`). Each probe is a one-token non-streaming chat sent through the normal pipeline, so an alias or a nested combo resolves the way a real request would, and a failed probe is a `results` entry rather than a route error: refusing the whole answer because one member is down would hide the members that are up. Only an unreadable combo is 404. Probes run sequentially, so one click spends one account at a time and the reported order is the stored one. Probe spend is not written to `usage_records`: the route carries no gateway key or request id, and its spend is an operator diagnostic rather than client traffic._
_Changelog 2026-09-19: §7.11 records the proxy pool's shapes and rules, now that the surface is implemented: the password is write-only (`has_password` in the response; an empty value on PATCH keeps the stored secret), and both test routes answer `{state: "ok"|"fail", latency_ms, checked_at}` plus an additive `message`. A failed probe is a 200 carrying that fail state rather than an error, because "does this candidate work" was the question. `POST /proxies/{id}/test` stores its finding so the list reports the same proof; `POST /proxies/test` stores nothing. A repoint or a credential change clears the stored status: a proof measured against the old address is not a proof of the new one: while saving an unchanged form does not. Every test runs under the new egress guard (`internal/netguard`, OWASP A01): the candidate's host is resolved and every answer validated before any dial and re-validated at connect time, loopback and private ranges are refused unless the operator names them in `EGRESS_ALLOWED_TARGETS`, and the fetched URL is the server's `PROXY_TEST_URL`, never a request field._
_Changelog 2026-09-19: §7.10 records the media surface now that both planes are implemented. Management: overrides are stored per provider **and** kind (`media_provider_settings`, PK `(provider_id, kind)`), and every resolved value reports its own source (`registry`|`override`) rather than one flag for the pair, because a provider may have its `base_url` overridden while its default model still comes from the registry. A PATCH that would leave no `base_url` from either source is refused (`VALIDATION_ERROR`): the "no silent cloud fallback" rule above, enforced at save time rather than discovered as a dial to the wrong host. Data plane: the six routes keep the reference's wire shapes: `POST /audio/speech` answers bytes as `audio/{fmt}` unless `?response_format=json` asks for `{audio: base64, format}`; `POST /audio/transcriptions` forwards the upstream's answer verbatim (JSON as `application/json`, anything else as `text/plain`) because re-encoding would drop the fields the caller asked for with `response_format`, and it forwards `language`/`prompt`/`response_format`/`temperature` only to OpenAI-compatible providers, which is where the reference forwards them; `GET /audio/voices` serves the catalog the block declares in the registry (`voices:`), and a provider declaring none is refused by name; `POST /images/generations` normalizes to `{created, data:[{url|b64_json}]}`; `POST /videos/generations` is registered but refuses `PROVIDER_NOT_ROUTABLE`, because no provider declares `video`: reference parity, where `videoConfig` is recognized and nothing defines it; `POST /search` builds its payload from the block's declared `query_param`/`max_results_param` (GET reads them as query parameters, POST as a body), because search APIs disagree on `q`/`query` and `num`/`count`. Model strings are `provider/model`, split on the first slash so slash-carrying ids (`openrouter`'s `openai/gpt-4o-mini-tts`) resolve to their provider and keep the whole model; the reference's `provider/model/voice` shorthand is deliberately not carried, because it cannot be told apart from such an id. A provider declaring a media format the gateway has no adapter for is refused by name (`PROVIDER_NOT_ROUTABLE`) instead of being dialed with a wrong-shaped payload: an honest gap rather than an outage-shaped one. Media routes authenticate the gateway key before reading any body: a 25 MB multipart upload is never parsed, or spilled to disk, for a caller without a key._
_Changelog 2026-09-19: §9 makes the egress policy binding for every upstream dial, not only the proxy test. The chat, embeddings, and media transports, the connectivity probe, and the OAuth token client now share the process's `internal/netguard` guard, its `EGRESS_ALLOWED_TARGETS` allowlist, and the one HTTP client built on its dialer; a probe of a refused address reports the refusal (`the upstream address was refused: …`) instead of an unreachable host. A self-hosted upstream on loopback or a private range therefore needs its address allowlisted, and a malformed entry fails the boot rather than widening what the gateway may reach._
_Changelog 2026-09-19: §7.12/§7.13 record the media plane's accounting now that it is wired (register G6, D3 = usage + log + request_count). Every §7.10 media call and every `POST /embeddings` writes exactly one `usage_records` row and one `request_logs` row, both under the router's request id so the pair is reachable from either surface; a call that fails is recorded too (`status: error`, `error_code` set), because the row is what makes a failure visible in the panel rather than only in the gateway's own log. Tokens are 0: a media answer reports no token usage: a search call's `cost_usd` is the registry's `cost_per_query` and its `model` column carries the provider id because the route names no model, and the log row's error text is `CODE: message` without the wrapped cause: a media URL may carry the credential as a query parameter (§8.1), so an upstream's message is quoted but our own error chain is not. Log bodies stay empty for media, because the reference records request detail for chat only. A recording failure never fails a call the client already got an answer to, the same rule the chat plane follows. §7.3's `request_count` and `last_used_at` now advance once per authenticated data-plane call: chat, models list, media, embeddings: written at the single authentication choke point, so one call counts exactly once, and the counter advances in the database (`request_count = request_count + 1`) rather than by read-modify-write, so concurrent calls do not lose counts._
_Changelog 2026-09-19: §7.12 records the budget cap's read-back (owner decision D5 = b, register G12): `GET /api/v1/quotas/{endpoint_id}` now answers `{endpoint_id, cap, data}`, where `cap` is the stored cap or `null` when none is set, so a client that just wrote a cap reads the same values back before any usage window exists: the case that previously answered `{"data":[]}`. The field is an explicit `null` rather than an omitted key, because "no cap" is a state the panel renders as an empty form and an absent field could not be told apart from a response that forgot it. The collection route `GET /api/v1/quotas` stays windows-only, since a cap belongs to one endpoint, and its body is unchanged._
_Changelog 2026-09-19: §9 records what a failed request leaves in the gateway's own log (register G9): the existing `request handled` line gains a `code` field carrying the machine error code beside the request id and status: the same envelope code §8 already binds to the response, so the operator reads "why" from the one line that already says "what". The field is absent on a served request, so its presence means the request failed; 404 and 405 from the router's own envelope carry their code too. Only the code is logged, never the error message: a data-plane failure's message can quote an upstream's text back, and that text can carry the credential (§8.1). The panic path keeps its id + panic value, which is operator-only text and never leaves the process._

_Changelog 2026-09-19: §7.12/§7.13 record the chat plane's accounting now that it is wired end to end (register G17/G18). Every chat call: `POST /chat/completions` and `POST /messages`, streamed or not: leaves one `request_logs` row under the router's request id, carrying the client's request body and the served answer for the capture rule to decide about, so capture stays one decision in `LogService.Record` and a call refused before the pipeline ran (an unknown model, an invalid body) is visible in the Logs screen too. A call that reached an upstream attempt also leaves one `usage_records` row, on success and failure alike: the engine now builds the call's identity before anything can fail, so a failed call's row carries the provider, endpoint, model, and combo it was attempted against with `status: error` and the error code: before this, every failure path returned a zero identity, the aggregate rejected the row, and the rejection was swallowed. A call refused before any attempt leaves no usage row: the aggregate requires a provider and a model, and the write is skipped deliberately rather than left to fail validation. Fusion combos follow the same rule: a failed panel reports the first member's identity, the failure the client receives, and a failed judge reports the judge's. The chat log row's error text is the code alone, never the `CODE: message` the media row stores: a chat upstream's rejection quotes the presented credential back in its message, and a stored row must not hold a secret._
_Changelog 2026-09-19: §7.12/§7.13 record the refusal row now that the media and embeddings planes write it (register G20). A call refused before any upstream attempt: an unknown provider, an untranslated media format, a provider with no base URL, no usable account, an unresolvable model, a combo on the embeddings route: leaves one `request_logs` row under the router's request id, with `status: error` and the error's code alone; it leaves no `usage_records` row, because nothing was spent and the aggregate requires a provider and a model, which is the same deliberate skip the chat plane makes for a request refused before the pipeline ran. The row names the provider and model resolution had reached: a media model string is split so `nope/model` names both columns, a search call that named only a provider is named by it, and a request whose provider never resolved carries no identity rather than a guessed one. A refusal the handler itself answers (an invalid body, a bad key) writes nothing, the same boundary the chat plane keeps._
_Changelog 2026-09-19: §7.10 records the first incremental G5 adapter: Deepgram STT now accepts the raw uploaded audio bytes, derives a safe audio MIME type from the multipart part or sanitized filename, sends `model`, `smart_format`, `punctuate`, and `language`/`detect_language` query parameters, uses `Authorization: Token`, and normalizes Deepgram's nested transcript to the OpenAI-compatible `{text}` answer. Provider aliases resolve before the adapter is selected (`dg/nova-2` and `deepgram/nova-2` are equivalent). The remaining non-OpenAI media formats stay explicit `PROVIDER_NOT_ROUTABLE` refusals until their own adapters are ported; AWS Polly is not invented because the reference has no builder for it._
_Changelog 2026-09-19: §7.10 records G5's second incremental adapter: NVIDIA NIM TTS now sends `{input:{text}, voice, model}` with `Authorization: Bearer`, defaults the provider voice to `default`, and labels its raw answer as WAV (including `format: "wav"` in the base64 JSON form). The remaining non-OpenAI media formats stay explicit `PROVIDER_NOT_ROUTABLE` refusals until their own builders are ported._
_Changelog 2026-09-19: §7.10 records G5's third incremental adapter: Cartesia TTS now sends `{model_id, transcript, voice?, output_format}` with `X-API-Key` and `Cartesia-Version: 2024-06-10`; omitted voices stay omitted, the requested output is fixed MP3 (`128000` bit rate, `44100` sample rate), and the route labels both raw and base64 answers `mp3`. The remaining non-OpenAI media formats stay explicit `PROVIDER_NOT_ROUTABLE` refusals until their own builders are ported._

_Changelog 2026-09-19: §7.10 records G5's fourth slice, seven TTS adapters in one pass (register G5): ElevenLabs, MiniMax and MiniMax CN, Inworld, PlayHT, Coqui, Tortoise, and Gemini TTS. Each is the reference's own wire shape rather than a generic guess, and the differences are the point: the credential is a declared header for some (`xi-api-key`), a raw-base64 `Basic` value for Inworld, one `userId:apiKey` string split across two headers for PlayHT, and a `key` query parameter for Gemini; the model is a path segment for ElevenLabs (the voice) and Gemini (the model, before `:generateContent`); and the answer arrives as raw bytes, hex, base64, or base64 PCM that needs a RIFF/WAVE header. A provider format without an adapter is still an explicit `PROVIDER_NOT_ROUTABLE` refusal naming the format._

_Changelog 2026-09-19: §7.10 and the P2 gap register record G21, the five formats deliberately left unadapted: AssemblyAI STT (upload → submit → poll up to 120s), AWS Polly (SigV4 signing, which the reference does not implement at all), Edge TTS and Google TTS (a token scraped out of a vendor HTML page and cached, with a registry `base_url` that is a marker rather than a URL), and Local Device TTS (spawns host binaries: macOS `say`, Windows SAPI, ffmpeg). They are not one builder away from the current pipeline: each needs a second request, a signing scheme, or a host process: so they stay refused by name until a seam for multi-step adapters is designed. Gemini STT remains ordinary G5 work: it is a single `generateContent` with inline audio._

_Changelog 2026-09-19: §7.11 records that the proxy settings are now honored on the dial path (register G4, owner decision D2 = a): `settings.network.outbound_proxy_*` is read per request and decides the route for every outbound call the shared client makes, so an operator's proxy takes effect on the next call rather than the next boot, and `outbound_no_proxy` exempts hosts by exact name or domain suffix (`*` for all). The security half is stated in the section because it is the reason the check lives where it does: a proxied request never dials its destination, so the destination is validated against the egress allowlist before the route is returned: otherwise enabling a proxy would switch the A01 policy off for every call: and a settings read or proxy URL that fails refuses the call rather than dialing direct. Per-endpoint binding stays deferred._

_Changelog 2026-09-19: §6 records the schema's ownership rule (register G19): every table belongs to the role that owns `gateway_keys`. A migration runs as whichever role boots the process, so a superuser boot created `media_provider_settings` and `proxies` owned by that superuser while the application role could not read them: measured live as `permission denied for table media_provider_settings` on `PATCH /media-providers/{id}` and on every §7.11 route, while all other tables answered. Migration `000011` re-owns the two to the anchor role, and because a role that does not own a table cannot re-own it, a refusal is a boot warning naming the statement to run instead of a boot that never comes up._

_Changelog 2026-09-19: §7.10 records G5's last adapter, Gemini STT, which closes the G5 register item: the transcription route now speaks Gemini's `generateContent` surface. The model is a path segment before `:generateContent` and the credential stays in the `key` query parameter, both as in the TTS adapter; the audio travels inline as base64 `inline_data` with the `mime_type` the upload's own resolver produced, so a non-audio content type is never copied through; and the prompt is the caller's `prompt` when it wrote one, the reference's transcript instruction otherwise, with `Language: <lang>.` appended when a language was set. The answer joins the first candidate's text parts into `{text}`, and an answer with no candidate is an empty transcript rather than a refusal: silence transcribes to nothing. The five remaining formats stay `PROVIDER_NOT_ROUTABLE` refusals by name under G21._

_Changelog 2026-09-19: §7.15's `count_tokens` route is implemented, the first P3 slice. `POST /api/v1/messages/count_tokens` answers `{"input_tokens": N}` from the reference's estimate: the characters of every message's text content are summed (a bare-string body and an array of text blocks measure the same, and non-text blocks count nothing) and divided by four, rounded up. The route dials no upstream and resolves no model, so it writes no `usage_records` and no `request_logs` row (the same boundary the models list keeps) while the presenting key's `request_count` still advances once through the §4 choke point. It enforces the §4 gateway-key rule (either credential header) and refuses a body that fails the Anthropic contract (`model` required, message roles limited to `user`/`assistant`, tools validated) with `VALIDATION_ERROR`, while tolerating the members the gateway does not model (`betas`, `metadata`) because the caller is a CLI tool. The estimate deliberately counts message text only (`system` and `tools` are not measured) because §10's exit criterion for P3 is a parity spot-check against the reference, and the reference counts text parts only; a tokenizer would report a different number than the client would have received from the reference._

_Changelog 2026-09-19: §7.15 records the Responses API as a routable upstream target, the second P3 slice, so the set §8 refuses as `PROVIDER_NOT_ROUTABLE` shrinks by one format. `targetFormat` now maps `registry.FormatOpenAIResponses` onto `TargetResponses`, so a custom node declaring `api_type: responses` resolves and is translated instead of being refused by name; Gemini stays deliberately absent, because the registry reports every provider declaring it as `connector` and a format with no reachable route must not decode as translatable. The request direction is one mapping per pair rather than one per combination: an OpenAI chat request becomes a Responses request directly, and an Anthropic messages request reaches the same vocabulary through the OpenAI chat request, which is the pivot the reference's registry uses. The rules the API enforces are the reference's: the first `system` or `developer` turn becomes `instructions` and later ones are dropped (the API has one instruction field, and joining turns would tell the model something the client never asked for); a `user` or `assistant` turn with content becomes one `message` item whose text parts are `input_text` for a non-assistant role and `output_text` for an assistant one, since the API splits text by who wrote it; a tool result becomes a `function_call_output` item; an assistant turn's calls become `function_call` items emitted after its message item; `store` is always `false`; `max_tokens` is omitted when the client set none rather than sent as zero, which some providers read as "produce nothing"; tool declarations are flattened out of OpenAI's `function` wrapper and gain an empty object schema when they carry none; and a `call_id` is clamped to 64 characters while a nameless call is skipped, because the API rejects both outright. The answer direction reads one decoded form for both client wires: text is the `output_text` parts joined with newlines, reasoning is a `reasoning` item's summary with a `content` fallback for providers that report it there, a nameless call is dropped because the client could not dispatch it, and the finish reason is `tool_calls` when a call is present, `length` when the answer is `incomplete` for `max_output_tokens`, and `stop` otherwise. Accounting follows the reference's note that `input_tokens` already includes the cached tokens, so the cached split is reported as a detail rather than added to the prompt count; the Anthropic envelope then subtracts it, because Anthropic's input count excludes what OpenAI's includes. The stream is a named-event stream rather than a chunk stream, so each event is mapped onto the OpenAI chunk vocabulary the two existing client stream states already consume, which is what keeps this slice from being two more translators: text and reasoning deltas become `content` and `reasoning_content`; `response.output_item.added` opens a call (with a deterministic `call_pannelai_<n>` id when the provider omits one) and `response.output_item.done` advances the index, so a second call does not overwrite the first; `response.completed` and `response.done` close the answer with its accounting; `response.failed` and `error` surface as content carrying `[Error] <message>`, which is the reference's behaviour and the only channel a client mid-stream has; and every other event produces no frame at all, because an empty frame makes a client that counts frames mis-count the answer. The `POST /api/v1/responses` client route itself is the next P3 slice._

_Changelog 2026-09-19: §7.15's `POST /api/v1/responses` route is served, the third P3 slice, so a coding agent on the Responses wire reaches every provider the registry offers. The request direction pivots through the OpenAI chat request: `instructions` becomes the leading system turn; the `input` union (a bare string or an item array) becomes the message list; an item's `type` decides its role with the `role` fallback the CLI tools rely on; a `function_call` item becomes an assistant turn's tool call and a `function_call_output` item becomes a tool result whose JSON string is unwrapped, so the model reads the payload rather than a quoted copy of it; `image_url` is read as the bare string this wire carries; `max_output_tokens` becomes `max_tokens` and is omitted when the client set none, because a zero ceiling reads as "produce nothing"; a tool declaration still carrying OpenAI's `function` wrapper is flattened, a nameless one is skipped, and an object schema without `properties` gains one; and the fields only the Responses API knows are dropped rather than leaked into a chat body. A streamed answer always asks the upstream for usage (`stream_options.include_usage`), because this wire reports accounting in its closing event rather than behind a client flag, and the reference omits the request and so reports none. The stream is the API's named-event lifecycle: `response.created` and `response.in_progress` open it once; an item opens before its content and closes after it, through `response.output_item.added`, the part-added event, the deltas, and the part-done and item-done closers; `response.completed` closes it and `data: [DONE]` ends it; and `sequence_number` increases by one across the whole stream. Reasoning, message, and function-call items open lazily on the first delta that needs them, each at its own output index, so a reasoning item and the message that follows it do not share one as they do in the reference, which keys items by the OpenAI choice index. Inline `<think>` markup is routed to the reasoning item and stripped from the answer either way, and text that follows a tool call opens a fresh message item rather than feeding deltas to one the client already saw close. Item ids are `rs_<response>_<index>`, `msg_<response>_<index>`, and `fc_<call_id>`, with a deterministic `call_pannelai_<index>` call id when the provider omits one and `{}` for a call that never reported arguments. The closing event reports the assembled items and the accounting, which the official API does and the reference omits, so the streamed and non-streamed answers describe the same object. Accounting for an Anthropic upstream now merges rather than replaces, because that provider reports the prompt side once and the output side cumulatively, and replacing the block reported a prompt of zero for every Claude call, which the reference avoids by accumulating._

_Changelog 2026-09-19: §7.9's native token-saver engine is built and wired, the fourth P3 slice, governed by the new [`002-TOKEN-SAVER.md`](./002-TOKEN-SAVER.md) it cites. Three savers run in the reference's order (RTK, then Headroom, then Ponytail) inside the relay, on the already translated upstream body before the transport call, so a rewrite cannot be undone by a later format conversion and only the provider ever sees one; the pipeline covers streamed and non-streamed calls alike. `rtk` on the wire trades its `level` for `filters`, the allowlist of the twelve canonical filter names (an empty list means every filter is eligible), because the allowlist is the compressor's strength; `ponytail.level` stays. Every saver ships off by default (owner decision, 2026-09-19), so the request path is byte-neutral until an operator enables a group, and Locked Decision 4 is amended accordingly. The document is read per request, so a settings change takes effect on the next call rather than the next boot. `X-Token-Saver: off` (§4) now reaches the pipeline as a per-request bypass: only the exact case-insensitive value `off` opts out, and every other value keeps the stored configuration active. The failure direction is fail-open everywhere: a settings read error, a proxy failure, a malformed transform, or a filter panic returns the latest body and the call proceeds, because a saver is an optimization and no request may fail or grow because of one. Headroom's external call shares the process's guarded HTTP client (§9), so a self-hosted compression proxy needs its address in `EGRESS_ALLOWED_TARGETS` exactly like a self-hosted provider, and its endpoint is redacted in errors. The savers write no accounting of their own: the relayed call keeps the one usage row and one log row §7.12/§7.13 already give it._

_Changelog 2026-09-20: the endpoint audit ([`../DRAFT/003-ENDPOINT-READINESS.md`](../DRAFT/003-ENDPOINT-READINESS.md)) lands. §7.6 adds the `GET /api/v1/models/custom` list route the router already served and tested but the table lacked, closing the one drift the audit found between the registered routes (90) and the contract (89). §2.2 records the owner decision pulling four items back into scope: skills, the chat playground, API docs, and a changelog surface. §7.16 to §7.18 specify them from the reference's surface behavior rather than invention: the reference's skills page is a static catalog of agent skill documents (`src/shared/constants/skills.js`), so §7.16 is one read-only catalog route over embedded data; the reference serves docs from an external gitbook and fetches its changelog from a GitHub URL in the browser (`ChangelogModal.js`), so §7.17 and §7.18 serve both from the binary itself, because a self-hosted panel cannot assume internet access and §9 exists to notice when it tries; and the playground needs no endpoint at all, so §7.15 records it as a data plane client carrying a gateway key. §10 adds P4 to carry the build. The translator playground stays excluded._

_Changelog 2026-09-20: P4 is built and 001 closes. The three static routes are live: GET /api/v1/skills serves the embedded agent-skill catalog (§7.16), GET /api/v1/openapi.json serves the machine-readable contract from the binary (§7.17), and GET /api/v1/changelog serves the delivery phases' release notes (§7.18). The contract's completeness holds by construction: the mux records each pattern as it registers (routeRecorder), and the router test walks that list against the served document in both directions, so a route added without updating the document fails the build, and so does a stale entry. The routes are tested through the real mux in the session-gated management pattern: 401 without a session, 200 with one, 405 for an unregistered verb. Gates: go build, go test -race ./..., go vet, and staticcheck clean, every touched file under the §1.1 warning threshold._

_Changelog 2026-09-20: the OpenCode Free discovery fix lands (ported from the reference's PR #4073, OpenCode half). §7.15's list is "routable models + combos", and opencode proved the property could hold in name only: the port had dropped the reference's declared model list, so the provider's free models answered any request through passthrough yet appeared in no models list, and resolved onto the provider's chat-completions wire instead of the per-model formats the reference declares. The registry entry regains those three models (muse-spark-1.2-contributor-free and muse-spark-1.3-contributor-free on openai-responses, union-alpha on claude), which is what makes the list tell the truth again: every declared model is listed, translated to its own wire, and passthrough stays, so an id beyond the list remains answerable rather than 404. The reference's other two mechanisms for this list are deliberately absent: the noAuth virtual connection exists there because the list is connection-gated, which this port's registry-driven list never was, and modelsFetcher (a live upstream /models query) stays unported, since dynamic discovery is the compatible-provider behavior PR #4073's third part fixes, not a property this list has. The PR's first part, per-key model access and token quotas, is a schema, enforcement, and dashboard feature that touches §7.3 and §8; it needs its own spec line before any code, so it is not in this change._

_Changelog 2026-09-20: §7.12 closes the quota vertical from read-only to enforced (register G22). §7.12's pipeline now has its full write side: every served data-plane call advances the Redis window counters for the endpoint it resolved to (chat and embeddings by the tokens the upstream billed, media and the models list by one call, and a refusal before an upstream attempt by nothing) through the `QuotaRecorder` seam that the accounting recorders (`service/chat_record.go`, `service/dataplane_record.go`) share, so a nil store leaves the screen empty without failing the call rather than the reverse. The read side is enforced too: the selector consults `QuotaService.Exhausted` over `MonthlyUsage` before returning an endpoint and skips any whose month-to-date spend reached its stored cap (the budget gate in `SelectorDeps.Gate`), a missing cap is never treated as exhausted, and a failed cap read fails open so a quota table outage cannot lock the data plane out. The quota re-check worker stated in §6/§7.6 stays deferred to P2; a cap takes effect on the next request as soon as it is written, because enforcement is a selection read against the durable `quota_caps` row, not a separate re-check. The `QuotaWindow.NextReset` and `domain.AccountingKinds` rules are pinned by tests. G22 is registered in the P2 gap register (`docs/DRAFT/001-P2-GAPS.md` §2) as "quota counter, advanced per served request"._
_Changelog 2026-09-22: §7.12/§7.13 close the status filter's closed set (draft `010-USAGE-ENDPOINT-READINESS.md` F2 + F9). The `status` query parameter on `summary`, `timeseries`, `records`, and `logs/requests` is now an enum on the wire (`success`|`error`, contract YAML and served OpenAPI regenerated) and a domain value object in code (`domain.UsageStatus` on `UsageFilter`/`UsageFilterInput`, `domain.RequestLogStatus` on `LogFilter`/`LogFilterInput`, checked at `DecodeUsageFilter` and again at each filter's `Validate`): before, a value outside the set was accepted and the read predicate's "empty means unfiltered" rule turned it into a silently empty 200 instead of a 400, so an operator typing `SUCCESS` read "no failed requests" where the filter was simply unknown. The panel already validated this field as a Zod enum, so the gateway now enforces the same set the panel promised. Both members still filter: an integration test against PostgreSQL seeds three failed and two successful rows and proves `success` reads two, `error` reads three, and the unfiltered read counts five, with the summary's `error_count` agreeing._

_Changelog 2026-09-20: the quota cap write path closes two audit findings (draft `005-QUOTA-TRACKER-CLOSURE.md`). The `NOT_FOUND` refusal for an endpoint id the gateway does not hold now ships in `QuotaService.SetCap` ahead of any cap validation, with the endpoint existence read carried by a new `EndpointFinder` seam rather than a direct cross-package reach (AGENTS.md §1.5), and a lookup or store failure is wrapped as `INTERNAL_ERROR`, never as `NOT_FOUND`. The cap amount rule set is now single-sourced in `domain.ValidateQuotaCapValues` and shared by the wire validator, so a body and its constructor cannot disagree about what a legal cap is, with explicit upper ceilings that reject a typo (1,000,000,000 USD, 1,000,000,000,000 tokens) before it reaches the driver. The quota flush worker's `batchIdentity` is now keyed by `endpoint_id/window` per endpoint, so one failing batch cannot be dead-lettered against another batch's failures, and the worker file is split into lifecycle, policy, and drain concerns, each under the §1.1 threshold. Handler tests are table-driven (TDD.md §2.5) covering the happy write, the read-back, the unknown-endpoint refusal, and every cap-boundary, and the three routes are session-gated by the whole-table sweep (`router_session_sweep_test.go`)._
_Changelog 2026-09-22: §7.12's Usage surface gains its live stream (draft `013-USAGE-NODE-MOTION-READINESS.md` F4): `GET /api/v1/usage/live` answers `text/event-stream` with full-state frames of `{active, recent, error_provider}`, session-gated like the four reads beside it. The route existed only as a plan in draft 010 §10.3 and the panel built against it anyway (drafts 012 and 013), so the panel's live half was verified against a contract double until now. The three facts have three sources, and each is bounded: `active` is a Redis sorted set scored by start instant, written at each plane's outbound seam (chat through the relay leg, media, and embeddings) and removed when the call returns, with a 60 second staleness prune; `recent` is a 5 minute window and a 20 row limit over the durable rows; `error_provider` is derived from that same recent read inside a 10 second window, so the node the panel marks in error and the failure it lists cannot disagree about which request they came from. An idle connection gets an SSE comment rather than a frame, so a client counting frames is never told a change happened. A failed read ends the stream rather than answering an empty frame, because "nothing is running" is a claim a failed read cannot support (R-36). The frame carries no aggregate field, so the stream cannot restate `summary` or `timeseries`._
_Changelog 2026-09-22: §4's pagination rule and §7.12/§7.13's filter contract are now stated by the machine-readable contract and enforced by one boundary (draft `010-USAGE-ENDPOINT-READINESS.md` F6 + F7, owner decision D3 = refuse). `per_page` above 100 is a `VALIDATION_ERROR` rather than a silent clamp to 100, matching the refusal the boundary already gave values below 1, so the three layers agree: the panel's Zod `min(1).max(100)`, the gateway's `DecodePage`, and the contract, which now declares `page` as `integer, minimum 1, default 1` and `per_page` as `integer, minimum 1, maximum 100, default 25` on `providers`, `endpoints`, `usage/records`, and `logs/requests` (two declarations that read `type: string` are corrected to `integer`, which is what the decoder parses). The usage window parameters `from`/`to` carry `format: date-time` and `group_by`/`granularity` carry their closed-set enums (`provider|model|endpoint|gateway_key`, `hour|day`) on every read that accepts them, so a generated client learns the rules the boundary already enforced. The served OpenAPI document is regenerated from the YAML by `tools/openapi-gen`, never hand-edited, and the parity is pinned by three new contract tests over the served document: every `from`/`to` is a date-time, the enum parameters match the domain sets, and every `page`/`per_page` declaration carries the documented bounds._

_Changelog 2026-09-22: §7.12 states two semantics the wire was already sending but never named (draft `010-USAGE-ENDPOINT-READINESS.md` F3 + F8, owner decisions D1 = document and D4 = expand). The aggregate `latency_ms` on a `UsageTotals` block (the summary's own totals, every `groups[]` row, every `buckets[]` point) is the sum of the matched requests' own durations, so it grows with the request count and two windows of different traffic are not comparable through it; the per-request picture is `latency_p50_ms`/`latency_p95_ms`, and `latency_ms` on a single `UsageRecordResponse` is that one request's duration. The contract now carries all three statements on the fields themselves, so a consumer that reads only the served OpenAPI document learns them, and a PostgreSQL integration test seeds 100/200/300 ms rows so the sum (600) and the mean (200) are different numbers: the existing arithmetic test seeded three equal rows, where both readings are 300 and neither is pinned. The free-text `q` filter now matches what the panel's placeholder already promised: `summary`, `timeseries`, and `records` search a case-insensitive substring of `request_id`, `id`, `error_code`, and `model`, while `logs/requests` searches `request_id`, `error`, and `model` (a log row carries error text where a usage row carries an error code, so the two scopes differ and are stated separately). An operator searching the request id visible on screen no longer reads an empty table, the value is still one bind parameter bounded to 200 characters, and a value matching nothing still answers an empty `200`. The `coalesce` the first draft wrapped around the nullable error columns was removed after a mutation check showed it could not fail: `false OR NULL` excludes a row exactly as `false` does and `TRUE OR NULL` is `TRUE`, so the OR can only add a match._

_Changelog 2026-09-23: §7.7's combo write path, §7.8's adapter, and §7.6's two filters now agree with the router about what a model reference names (draft `024-COMBO-VISION-READINESS.md` F1-F4). The data plane resolves three spellings of the first segment (provider id, registry alias, node prefix), while every write path read only the id form, measured live: `cc/claude-…` and `oczen/big-pickle` were refused with "does not resolve" by the same gateway that routes them. One canonicalizer now backs `ModelExists`, the combo ref and judge checks, the alias-target check, the vision adapter, and both `provider_id` filters, so a name the router routes is a name the API accepts, and `GET /models/custom?provider_id=` (documented since P2 and ignored by its handler) narrows by every spelling with the two-way match a prefix-stored row needs. A combo member that is itself a combo now resolves at runtime: `resolveMember` skipped the combo path, so a nested member saved (the write path accepts one deref level, including a combo name) and then answered `MODEL_NOT_FOUND` as a leading member while working as a later one; resolution follows one link with a depth bound, so a stored cycle terminates instead of recursing, and the answered identity stays the combo the client addressed rather than the inner one. Finally, a combo member, judge, or adapter model must be **servable by the chat plane**: a provider whose wire format has no translator and a media model both resolved and then failed the first request (measured: `PROVIDER_NOT_ROUTABLE`, and a chat selector that never reaches an `image` row), so both are now refused at write time with the reason named, which is the same property §7.15's list already held: listed and answerable are one property. What is deliberately unchanged: the reference validates no combo reference at all (its picker offers only active connections), and this port keeps its documented write-time validation; "filter by active provider" is the panel's picker concern and stays in `app-ui`._

*Changelog 2026-09-24: §7.6's catalog read gains the `active` filter (draft `025-CATALOG-ACTIVE-FILTER.md`), which moves the reference's picker rule to the server. The reference offers only active providers because its picker filters `activeProviders` in the client; this port's catalog listed every model the registry declares, measured live as 587 rows across 67 providers while exactly one provider held an active endpoint, so 586 rows were offered that answer `NO_PROVIDER_AVAILABLE` on the first request (`opencode/muse-spark-1.2-contributor-free` and `mmf/gpt-5` both measured as 503 with no endpoint configured). `?active=true` now narrows the answer to rows whose provider holds at least one endpoint in status `active`, which is the router's own candidate population (`selection.go` selects `ProviderID: resolution.Provider.ID, Status: active`), and the predicate is asked once per read through the same `EndpointStatusCountsByProvider` roll-up the provider list already uses. "Active" is the status, not the moment: a rate-limited active endpoint keeps its provider active because the runtime skip is a rotation, not a configuration, while disabled and errored endpoints do not. `active=false` and an absent parameter both narrow nothing, so the default read is unchanged; `yes`, `1`, and `TRUE` are `VALIDATION_ERROR` rather than silently unfiltered, which is the same refusal the usage status filter already gives and the reason it was made a closed set. A deployment that wires no counter refuses the narrowed read by name instead of answering the whole catalog under a parameter that promised the opposite, and the plain read keeps working without the seam. What is deliberately not in this change: the panel's picker (the caller side, `app-ui`) and a virtual no-auth connection like the reference's, which this port's router does not have: `no_auth` without an endpoint is measured as unservable here, so it is not counted as active.

_Changelog 2026-09-24: §7.5, §7.7, §7.15, and §8 re-state the failover order the data plane now implements (draft `028-FALLBACK-CREDENTIAL-PARITY.md` F1-F4, owner decision: the reference's semantics for all four). The order a failed request walks is credential-first: the provider's next healthy endpoint or key is tried inside the same request before the next combo member is, which is the account loop the reference runs (`chat.js` `excludeConnectionIds`) and this port never had. The first upstream failure parks a key for a class-specific window instead of the fixed three-strike circuit: 401/402/403/404 for 2 minutes, 429 exponentially 2s to a 5m cap driven by consecutive failures and reset by a served call, 5xx/network/timeout for 30s, and a request-scoped 4xx parks nothing because the request, not the credential, is the cause; healthy keys inside one endpoint rotate least-recently-used first so an idle second key is no longer dead weight. A request-scoped 4xx also stops the chain and answers as `UPSTREAM_REJECTED` (400), a new §8 code the panel's closed enum now carries, because the same body would be refused identically by every other member. When every member fails the client receives the first failure's status with the last failure's message, and only a member that actually reached an upstream call may own the recorded identity or the usage row, so a stale combo member (a provider whose endpoints were deleted, a model that no longer resolves) can no longer name itself in the client's error or the accounting; deleting such a provider is refused by name while a combo still references it. Deliberate deviations from the reference, recorded in the draft: parking is per key, not per key-and-model pair (`modelLock_${model}`), the failure-text rules are not ported, and media/embeddings keep their own single-call error shape because they run no chain._

_Changelog 2026-09-24: §7.5 and §7.14 add the per-provider credential rotation policy (draft `030-CREDENTIAL-ROTATION-POLICY.md`), the reference's own switch read from `auth.js:139` (`providerOverride.fallbackStrategy || settings.fallbackStrategy || "fill-first"`) and edited per provider from its Connections card and globally from its profile page. Measured before the change: this port had no `fill-first` mode at all, and the panel's `routing.sticky_limit` was stored and validated but never read by the data plane, whose selector took its limit from the `DATA_PLANE_STICKY_LIMIT` environment knob, so the only rotation switch that actually reached the router was the combo's. `routing.fallback_strategy` (`fill-first` | `round-robin`, default `fill-first`) is now the global default and `routing.provider_strategies` overrides it per provider id (whole-map writes, absent entry inherits). `fill-first` serves priority order and starts every request from the first usable endpoint, picking the first healthy key by priority; `round-robin` keeps the sticky endpoint cursor and rotates keys least-recently-used first. The policy is consulted per selection, so it governs every request through a provider and not only combo members, and a policy that cannot be read degrades to `fill-first`, the same priority-order degradation the cursor already had. The environment knob is removed: the document is the single source, and it was never declared in `.env.example`._

_Changelog 2026-09-24: §7.15 adds `POST /api/v1/systemone`, the System One (Jev) decision route, and §7.15's data-plane table records it (draft `029-OPENCODE-PROVIDER-PARITY.md` F6). The reference serves a decision model as `kind: "systemone"` on a native endpoint rather than as a chat model (`registry/opencode.js:31`, `systemoneConfig` on the entry, `src/sse/handlers/systemone.js`, `open-sse/handlers/systemoneCore.js`), because the payload is the provider's own vocabulary: `state` plus a `questions` map, forwarded untouched, with no chat translation layer. Measured before the change: this port had no such route, and `opencode/jev-1.13-free` resolved onto the chat wire and was served as a chat completion, so a chat body was sent to an endpoint that answers a decision payload. The route is gateway-key authenticated like every §7.15 route and follows the media plane's shape rather than the chat plane's: one call, no combo chain, one usage row and one log row under the router's request id. Its payload is validated at the boundary (`state` present, `questions` a non-empty object, the model naming a provider that declares a `systemone` endpoint) and forwarded verbatim, because the reference forwards it verbatim and a gateway that reshaped it would answer a different question than the one it was asked. The identity headers the reference sends with it (`x-opencode-client`, `User-Agent`) travel with the entry's own block, and the session header the Zen lanes require is written per call, which is what the reference's `generateSessionId()` does there. A model declaring `kind: systemone` is no longer routable through the chat plane: the resolver refuses it by name with `MODEL_NOT_FOUND` and the kind in the message, so the wrong-body failure cannot come back. What is deliberately not ported: the reference's credential-fallback loop for this route, because the free lane needs no credential and a keyed decision model is served by the same selector the media plane uses, which already walks the provider's accounts._

_Changelog 2026-09-25: §7.11 makes PATCH /api/v1/proxies/{id} partial. Before, the patch shared the create body (`ProxyRequest` with required label, protocol, host, port), so a label-only save was refused with 400 before the service was reached. The patch now carries its own shape (`ProxyPatchRequest`, every field a pointer, no required): an omitted field keeps its stored value, an empty `{}` is refused with `nothing to update`, and the write-only password rule is unchanged (absent or empty keeps the stored secret). A repoint or credential change still clears the stored test result while an unchanged save keeps it, and the endpoint PATCH (§7.5) already worked this way, so the pool now matches its sibling. The served contract gains the `ProxyPatchRequest` schema and the PATCH route points at it._

_Changelog 2026-09-27: a custom node's screen carries the reasoning picker. §7.4's `thinking_levels` is the union of the levels the provider's models accept, and the detail read computed it from the registry entry's declared models alone, which a synthesized node does not have, so the field was absent on exactly the screens whose rows copy the `(level)` suffix, and the panel hid the control there (the owner's report, found by clicking the screen the first pass never opened). The union now reads both halves of a provider's model set: the registry's declared models and the rows the operator declared, resolved through the same capability tables and deduplicated the same way. The rows are read through `CustomModelLister`, satisfied by the model catalog service itself, so the two services share one read rather than the provider service growing a second store; the read is optional, and a deployment that wires none answers the registry's own set, which is the union before custom models existed. A read that fails is returned rather than degraded to an empty list, because an empty list is a fact the picker may act on ("this provider declares none"), and a failed read is not that fact; the route already fails when its endpoint roll-up cannot be read. Nothing about the write path changed: the mode is stored and applied per provider as §7.14 and §7.15 already specify, and a node's id is a key like any other._

_Changelog 2026-09-26: §7.14 adds `reasoning.provider_thinking` and §7.15 applies it, so a provider can carry a reasoning mode the request path normalizes onto whatever wire the resolved model speaks. The vocabulary is the reference's own ten words: the fixed states `on` (its 10000-token budget) and `off`, plus the levels `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, and z.ai's `thinking`. The map is written whole like `provider_strategies` and `provider_proxies`: an absent entry follows the reasoning setting each request carries, which is what the panel's picker calls `auto`, and choosing it deletes the entry. The precedence is suffix over the request's own reasoning setting over the stored mode (`thinkingUnified.js` `applyThinking`), and a `model(level)` suffix (a level name, `none`, `auto`, or an integer budget) is stripped before resolution and carried to every leg of a combo and the fusion judge. The resolved mode is written into the translated upstream body in that model's format: a `thinking` object with a budget, a `reasoning_effort` level, Gemini's `thinkingConfig`, or a vendor dialect such as z.ai's `thinking` object, through the reference's own level/budget/effort tables. A model the registry does not report as reasoning, a body the gateway cannot parse, and a settings read that fails all leave the body exactly as the client sent it, because a field an upstream does not read is a request it may refuse. Deliberate divergence from the reference, recorded rather than ported: the request's own intent wins in every field, not only in the exact field the stored mode would write, so a client's `thinking` object is never shadowed by a stored level word: the stored mode is what "follow the request" falls back to when the request carries no intent at all. §7.4 and §7.6 carry the level sets the picker offers: the union of a provider's declared models' levels as `thinking_levels` on the provider detail, and each catalog and custom-model row's own set, both computed from the registry's ported capability tables, with `none` filtered out of a picker's list because it is the absence of a level rather than a choice. The panel's provider screen gains the picker (its title is the reference's own "Appends (level) suffix to copied model names") and the two model tables append `(level)` to the string they copy only where that model accepts the level; the registry catalog table gained the address-and-copy line the custom-model table already had, because a suffix that lives only in the clipboard is a state an operator cannot see. Two corrections travel with this entry: §7.15's pipeline diagram now places the token savers after the format translation and the reasoning control, which is the order the relay has run since the savers landed, and the level sets are read from the registry's ported capability tables rather than invented here._

_Changelog 2026-09-25: §7.14 lets an emptied URL clear what is stored. The panel sends `outbound_proxy_url: ""` when the operator empties the field, and the PATCH answered 400 `failed rule "url"`, so the one route that can write the value was the route that refused the clear; the same shape refused `token_saver.headroom.url: ""`. The cause is the tag layer, not the domain: `omitempty` skips a nil pointer only, so a pointer to `""` was validated as a URL and `isURL` rejects the empty string. Two rules registered on the shared engine (`clearing_url`, `clearing_http_url`) repeat the built-in `url` and `http_url` checks for a non-empty value and pass `""` through, so nothing that was accepted before is refused now and the stored document keeps its documented default (`outbound_proxy_url: ""`) as a reachable state rather than only a seed. The rest of the group is unchanged: a malformed URL is still a `VALIDATION_ERROR` naming the field, enabling headroom with no destination is still refused by the coherence rule in `ValidatePatch`, and the domain's class-level backstop still checks the merged document whichever write path stored the value._

_Changelog 2026-09-26: §7.11 and §7.14 record the proxy pool engine (docs/PORT/008-PORT-PROXY-ENGINE.md), which makes the pool rows the route while proxying is on and demotes `outbound_proxy_url` to the last-resort attempt after them. Before this change the pool was a stored, tested candidate list and only the static URL carried traffic, which made §7.11's own earlier sentence about the pool true for the first time. The strategy is a closed set (`fallback` | `round_robin`, empty reads as `fallback`) written through the §7.14 PATCH and answered as the effective value; round-robin's cursor lives in Redis so replicas share it; a connect-stage failure fails over (bounded at three attempts) and parks the candidate for two minutes; a non-connect failure or a cancelled caller ends the walk, because a request the wire may already have delivered must not be re-sent. The security posture is unchanged and re-stated where the walk owns it: a proxied request never dials its destination, so the planner validates the destination against the egress allowlist once per planned request, and a malformed stored URL refuses the plan rather than being dropped, exactly as the static route refuses it._

_Changelog 2026-09-26: §7.11 and §7.14 add the per-provider proxy binding (docs/PORT/009-PORT-PROVIDER-PROXY.md). `network.provider_proxies[<provider_id>]` holds `{pool_id, strategy}`, both optional: `pool_id` absent is **Global** (follow `outbound_proxy_*`), the sentinel `__none__` is **None** (dial direct, past a global switch that is on), and a stored row id is a **pin** that leads that provider's walk while the other usable rows follow with the provider's strategy, so a pin never disables multi-pool failover; `strategy` absent inherits `outbound_proxy_strategy`. The map is written whole, so a read-modify-write changes one provider and deleting an entry returns it to the global setting; a `pool_id` that names no stored row and an entry that sets neither field are refused. The rotation cursor is now per provider (`pannelai:proxy:rotation:<provider_id>`), because two providers can run two orders over one pool. §7.11's earlier claim that the reference assigns pools only globally is corrected: the reference binds per provider for a no-auth provider and per connection for a keyed one, and this port's per-endpoint column (`upstream_endpoints.proxy_pool_id`) stays stored-but-unread, which is the deferred half._

_Changelog 2026-09-26: §7.7's combo probe raises its ceiling from one token to 1024, and the OpenCode connector clamps the Responses-wire output ceiling to the Console API's floor of 16. Measured live: Muse Spark (OpenCode Free) answered the combo test's probe with `UPSTREAM_REJECTED` because the Console API refuses `max_output_tokens` below 16, so the probe reported a provider failure that was really a probe-shaped request. The probe's ceiling is now the reference's own model-test value (`src/app/api/models/test/ping.js:174`), which also stops the probe from starving a reasoning model, and the connector raises any smaller integer ceiling to the floor rather than forwarding a body the upstream rejects. A ceiling that is not a JSON integer is left exactly as the client wrote it, because the upstream's validation answers for it and rewriting it would hide the client's bug._

_Changelog 2026-09-26: §6 and §7.4 carry the owner's curated provider set. The registry is regenerated from the reference through the generator's KEEP allowlist (34 providers: antigravity, byteplus, cline, clinepass, claude, codebuddy-cn, codebuddy-intl, commandcode, deepgram, deepseek, elevenlabs, gemini, gemini-cli, github, glm, grok-cli, groq, huggingface, kilocode, kimchi, kimi, minimax, nvidia, openai, opencode, opencode-go, opencode-zen, openrouter, qoder, qoder-cn, tencent, xai, xiaomi-tokenplan, zed), and the 87 entries outside it are dropped rather than merely hidden, so no endpoint can be created for them and no model string resolves to them. The two "Compatible" nodes on the owner's list are the custom node types of §7.4, not registry entries. Both generated corpora were regenerated against the curated document (472 provider-model pairs), and the vision override table no longer carries rows for providers outside the set. Open Question 12.3 is resolved by the same decision: the served set is the owner's list, not "all 120+ in P1"._

_Changelog 2026-09-28: §7.12 adds the published-quota read `GET /api/v1/quotas/{endpoint_id}/usage` (draft 036 §7). It is a separate body from the counted windows, not another window: `quota_windows` has a closed `window` enum, integer amounts, and no unit column (Q15), so a provider-reported `credits` balance cannot be written there without being recorded as a percentage of something it is not. The route opens the credential the endpoint's own `auth_type` names, gates on `features.usage` and `features.usageApikey` before any outbound call, renders amounts as decimal strings at the precision the provider reported, omits `total` for an unbounded bucket rather than writing zero, and answers a provider error or an empty publication as `200` with `message` and `data: []` so the panel renders the sentence instead of failing the page._

_Changelog 2026-09-28: §4's POST retry cap gains the one exception it always implicitly assumed. A refusal the connector reports from the first frame of a wrapped stream is a refusal the client never saw an answer for, so repeating it cannot duplicate anything, and the entry's full attempt budget applies instead of the single-POST cap. Measured the same day against Qoder: the free model refused the identical request twice with a nested capacity complaint and served it on the third attempt, which the cap had stopped at two._

_Changelog 2026-09-28: §7.6 states which model name a served answer carries. The chat-completions and messages surfaces now report the model the caller asked for; they had been overwriting it with the upstream's own echo frame by frame, and Qoder answers every model it serves as `auto`, a label that is neither the requested model nor re-sendable, since retrying `auto` reaches a pool the vendor refuses with 429. The Responses-emulating route keeps reporting the answer as the upstream named it, which is that surface's documented convention and is left alone._

_Changelog 2026-09-29: §7.15 gives a model entry the right to declare `min_output_tokens`, and the OpenCode connector now raises a client's ceiling to it. Measured on a three-member round-robin combo: Muse Spark 1.3 Contributor Free spent a 60-token ceiling entirely on reasoning and answered `content: ""` with `finish_reason: length`, a 200 the gateway had no reason to distrust. The floor is 512 for that model and it is declared, not hardcoded, so the other two members are untouched and a model that gains the same behavior is one registry line away. Three bounds keep it from becoming the gateway answering a different question than it was asked: an absent ceiling stays absent, a ceiling above the floor travels unchanged, and the wire's own 16-token minimum is still the floor for every model that declares none. The one licence this borrows from the connector's rewrite rules is stated in them rather than worked around._

_Changelog 2026-09-29: §7.7 records the walk over a member that answers nothing. A combo used to move on only when a member failed, so a round-robin request that landed on the model above was served an empty body as if it had succeeded. An empty ceiling-stopped answer now continues the walk, and continues **without** being an error: `Outcome.Truncated` is a flag on the answer, not a failure, because reading it as one would park a credential that answered exactly as asked. Anything showable counts as an answer: text, a tool call, or reasoning, which the fold already keeps when content is empty. When no member has one, the last empty body wins over any member's error and keeps its `finish_reason: length`, which is the client's own signal that its ceiling was too small; a single-member combo and a streamed client are unchanged, the second because frames already delivered cannot be rewound._

_Changelog 2026-09-29: §7.6 gives a combo its own name back. Three operator-authored combos answered every request with whichever member the rotation had picked (`space-bunny-free`, `mimo-v2.6-flash-free`, `muse-spark-1.3-contributor-free` across four calls on one combo), while `/api/v1/models` listed the combo as a model and the client had sent exactly that. The previous fix moved the name from the vendor's echo to the resolved member, which is the same class of answer: a routing fact the caller cannot re-send, and one that changes per request on purpose. The answer now carries the combo the caller addressed on every surface: translated, folded, re-framed stream, and the same-wire passthrough, which reached no translation step at all and had to be stamped rather than translated. Resolution stays in the backend: the usage row, quota window and rotation are still keyed by the member that ran, and `Outcome.Combo` already carried the combo separately, so nothing that bills or rotates moved. Plain model requests are byte-for-byte what they were; there is no operator-authored name above them to answer with._

_Changelog 2026-09-29: §7.8's capability answer moved to the catalog. Two measured faults, one configuration. The panel's adapter model is declared vision-capable by the ported reference tables (by exact id and by the `*muse*spark*` rule), and answered a solid-red image as `gray`, saying in its own reasoning that it had **no visual access to the image**; three repeats, same result, while `opencode/space-bunny-free`, which no table knows about, answered `Red` three times out of three. So the guard that exists to refuse a blind adapter model had been handed a model the operator could not have justified. Capability is now resolved from the catalog through the same reference canonicalizer `ModelExists` uses, so an operator's declaration is believed for models no pattern can know; a row that does not mention vision is not read as denying it, which is a deliberate divergence from the panel's `?capability=vision` filter and is argued in §7.8 and the entry below; a model no catalog row covers falls back to the resolver asked **with** its provider id, where the per-provider override layer had been unreachable because the call site dropped the provider. The seam is handed every candidate rather than the leading one and places the adapter after anything that can see, and an answer the adapter served (and that no candidate of the request itself covered) is flagged as `Outcome.VisionAdapted` and written to the log, because the response now names the combo and the usage row names the addressed model, so a substitution would otherwise leave no trace at all. Measured on the live gateway with `pi-agent`, `pc-agent`, and `omp-agent`._

_Changelog 2026-09-29: the vision resolver was tested against the live gateway and the ported tables were left alone, for a reason worth recording. `muse-spark-1.3-contributor-free` answered a solid-red image as `white` and narrated **no visual access to the image**, twice, which reads as the reference's `vision: true` being wrong, and the first cut of this change corrected `visionExactIDs` and declared the deviation in the parity test. Repeating it told a different story: the same model, reached as a combo member, answered `Red` on two further calls, and the direct lane alternated between `white` and an empty body at its ceiling. A model that answers correctly sometimes does read images; what is intermittent is the free lane carrying
them. So `vision: true` is a defensible interface claim and the correction was reverted, with the owner
confirming it the same day: `capabilities_corpus.json` and the resolver are byte-identical to the
reference pin again, and this entry is the record of why the change was not made. What the gateway does instead is refuse to let the uncertainty be invisible: `Outcome.VisionAdapted` plus its log line says when an image was handed to a model the caller did not address, and the catalog is now the authority an operator can override in one direction (§7.8 above), which is the only honest place to record "this lane is not trustworthy for images", a routing judgement, not a capability fact._

_Changelog 2026-09-29: a custom catalog row no longer vetoes a capability it does not mention. Resolving §7.8's capability question through the catalog first reused `modelHasCapability`, the panel filter's predicate, which treats a custom row's declared set as the whole answer, but every custom node's models are such rows, and they say nothing about images. Measured on the live gateway: `omp-agent`'s `deepseek-v4.1-flash`, which the reference itself lists as vision-capable, was read as blind, its image was handed to the adapter, and the combo answered `white` for a solid-red image on two runs; making the answer additive (a row can turn a capability on, silence is not denial) restored `Red` on two runs, with no adapter substitution recorded. The panel's filter keeps its veto deliberately: there a declared set is a statement an operator made on a screen, while here a wrong answer routes live image content to the wrong model._

_Changelog 2026-10-03: §8 gains `MODEL_NOT_FOUND`, at 404. The code was named in §7.15's resolution order and by `internal/dataplane/errors.go`'s own comment ("§8's table is where both are published"), but the table never listed it, so the drift gate that compares §8 with the panel's closed enum could not see the disagreement at all: §7.15 said 404, the contract YAML mapped the code to 400, and `statusFor` returned 400, which is what the gateway answered when measured live. The status was settled toward the wire this plane claims compatibility with, because a client's retry policy branches on the status rather than the message: 400 reads as "fix the body and send it again", and re-sending the same model name is a request that can never succeed, while the OpenAI API answers an unknown model with 404 `invalid_request_error`. The `type` stays `invalid_request_error`, so a client that classifies by type is untouched. `PROVIDER_NOT_ROUTABLE` and `UPSTREAM_REJECTED` keep 400 for the reason already recorded beside them.

Eleven data-plane paths gained the 404 response, which is every path whose model string reaches the resolver: the three chat wires, `count_tokens`, `embeddings`, and the six media and search routes that answer `ErrNotFound`. `GET /api/v1/models` deliberately did not, because it resolves nothing. The panel's enum gained the code so the two lists still agree (13 codes), and the artifact was regenerated from the YAML rather than edited. `statusFor` had no unit test before this, which is how the two statuses coexisted for twelve days without a failing test; it now has a table, plus HTTP cases on both wire shapes. Recorded in `../DRAFT/041-MODEL-NOT-FOUND-STATUS.md`, closing the drift that draft 009 §10.10 left open._

_Changelog 2026-10-07: §7.4's node DELETE changes from a refusal to a cascade (draft `046`). An operator could not delete a custom provider that held a connection: the route answered `CONFLICT`, the panel told them to move its endpoints, and no route can move one, because `provider_id` is absent from every endpoint update shape on both sides of the wire. The node's endpoints now go with it, and their credentials go through the `ON DELETE CASCADE` the schema already declares on `upstream_keys.endpoint_id`, together with the published-quota cache rows that cascade the same way. Usage history is untouched: rows recording traffic that actually happened are not the node's to lose. The combo guard stays, and it now runs before the erase, because a member that outlives its provider is attempted on every request and answers about a model the client never named: that refusal is a fact only the operator can resolve, by editing the combo, and a refused delete erases nothing at all. `ErrNodeInUse` is gone with the rule it served._

_Changelog 2026-10-08: §7.4's node DELETE now takes the provider's model rows with it, and a model alias is a second reason a delete is refused (draft `046`, owner decision: nothing may accumulate under a provider that no longer exists). `models_custom` and `models_disabled` key on the provider id rather than reference it, so no database cascade clears them and every delete of a node that had declared models left rows no read path reaches; they are now erased in one transaction by that exact id, which is also why the erase is not a shape match: `opencode`, a registry provider, stores rows in the same two columns. The refusal side grew the same pass. An alias resolves on every request, so deleting the provider under one leaves a client-facing name answering failures; the endpoint refusal had blocked that by accident rather than by rule, and taking the endpoints away made it reachable. A combo naming the node and an alias targeting one of its models are now both refused, each named in the message, both checked before anything is erased. One dereference level is why the two checks together cover every stored target._

_Changelog 2026-10-08: two contract additions from draft `047`, both about a page or a batch saying what it
did not carry. §7.4's `POST .../oauth/refresh` answers `skipped[]` on the provider-wide sweep: a sweep that
hit a refusal used to abort and return nothing, which reported a batch whose earlier accounts had already
committed as though none of it had happened, and the most common reason for one is an account losing a
compare-and-swap to a writer that got there first, a benign race that says nothing about the others. Naming an
`endpoint_id` keeps failing fast, because on that path the refusal is the answer the operator asked for.
§7.12's `GET /api/v1/quotas` answers `truncated`, always present: the page walks provider groups while a
separate ceiling bounds the rows inside it, so a cut page previously read as accounts that routed nothing.
Neither field replaces a count that was already honest, and neither costs a query: the ceiling is read as one
probe row on the statement that was already running._

_Changelog 2026-10-12: §7.10's video surface becomes an async job instead of a refusal. `POST
/api/v1/videos/generations` creates the job and answers the normalized envelope `{task_id, status, url?,
progress?, error?}`, and the new `GET /api/v1/videos/{task_id}?provider=` reads it; the poll requires
`provider` because it carries no model, and its optional `endpoint` pins the read to the account named in
the creation's `X-PannelAI-Endpoint-Id` response header, falling back to the provider's own selection when
absent. The creation forwards the caller's body with one member rewritten (`model` becomes the upstream id,
byte-identical when it already matches), so a provider's own `duration` or resolution reaches it. Three
dialects are mapped: xAI's `request_id` with `pending|processing|done|failed` (the default shape),
OpenRouter's `id` with `unsigned_urls`, and TokenRouter's top-level or `data.task_id` with
`QUEUED|SUBMITTED|IN_PROGRESS|SUCCESS|FAILURE`; a state no mapping knows is passed through lower-cased
rather than reported as terminal, so a client polling for a terminal state is never told a job finished
when it did not. A poll writes no endpoint health (D5): a stale task id answering 404 would otherwise park
a healthy key, which is the reasoning the reference itself applies to request-scoped 400s. The registry now
declares `video` for three providers (`xai`, `openrouter`, `tokenrouter`), each block carrying
`auth_type: apikey` and `auth_header: bearer`, and `tokenrouter` joins as the 35th provider with 22 models
and its own `thinking_format: tokenrouter`, whose dialect maps a level onto `reasoning_effort` and writes
neither `none` nor `auto`. Recorded in `../PORT/011-PORT-VIDEO-ASYNC-JOB.md`._

_Changelog 2026-10-12: §7.5 gains a fourth auth type and §7.10 gains the fourth video dialect, from the
owner's "Perbaiki registrasi provider vertex Veo" (PORT 012). `service_account` is Google's credential
shape: the service-account JSON is stored like a key (write-only, sealed, hinted on read) while
`sa_project_id` and `sa_location` carry the non-secret address its calls name in the path, required
together with that auth type, refused on every other one, and each validated as a single plain path
segment because the values are spliced into the upstream URL. A migration widens the `auth_type` CHECK
and adds both columns `NOT NULL DEFAULT ''`, so rows that predate it read back empty rather than failing
the scan. The gateway exchanges the JSON for a short-lived bearer before the call (RS256 assertion,
jwt-bearer grant, cached with a five-minute buffer against the token's own expiry) in the media plane's
credential seam, so every phase of a job mints the same way and a deployment without a minter refuses
rather than presenting the stored JSON as a bearer. `vertex` becomes the 36th provider with the four Veo
models only, because its chat models speak a wire this gateway has no translator for, and its video block
names `service_account` where the reference's `videoConfig` names no credential at all. Its dialect
translates both directions: `:predictLongRunning` with the body rebuilt as
`{instances:[{prompt, image?, video?}], parameters:{…}}`, and `:fetchPredictOperation` with
`{operationName}`, both under the endpoint's own project and location. Its `task_id` is the operation name
base64url-encoded so it stays one path segment, and the decode refuses any id that does not re-encode to
itself or whose operation shape and segments are not a plain resource path, because the decoded name is
spliced into a URL. The envelope gains `b64_json?` for the inline-bytes answer a Veo call without a
storage URI gets, the same member the reference's own adapter emits. Recorded in
`../PORT/012-PORT-VERTEX-VEO.md`._

_Changelog 2026-10-12: §7.5's health model splits 404 out of the credential-shaped class and moves the
network and timeout failures with it (draft `050` T3, T4). The class was derived from the status alone, so
an upstream 404 for a model one account does not serve parked that credential for two minutes, and the
failover chain walked on to the next credential and parked it too: one request naming a model the provider
does not have emptied every key it touched. A call that never reached the upstream was punished the same
way, on a 30s window, for DNS, TLS, dial and deadline faults inside the gateway's own host, the client's
deadline included. Those two now form a class of their own: the endpoint keeps the connection state the
panel needs, no key earns a window, and the chain keeps walking, which is the reasoning PORT 011 already
applied to the video poll ("a stale task id answering 404 would otherwise park a healthy key"). An answered
5xx still parks the key for 30s, because the credential did carry that request, and the endpoint-level
window that would turn this into a target park is draft `050` T1._

_Changelog 2026-10-13: §7.5's credential window becomes a ladder (draft `050` T5, owner decision D3a). A flat 2m
was re-tried forever: a dead credential parked for 2m, the window expired, `Available()` released it, the router
spent it again, and the cycle repeated without a strike threshold or an escalation, which for a single-key account
meant the provider was empty for two minutes on every round. Each consecutive credential failure now doubles the
window from 2m, capped at 1h, and a successful call returns it to the first step. The ceiling is deliberately
finite and the state deliberately stays `error`, because §7.5 gives `disabled` to the operator and the client-facing
status parser refuses a state the panel cannot set: an escalation that parked an account forever would be the
one-directional grave the OAuth dead-letter already is (draft `050` T2). The transient 5xx window stays a flat 30s:
a target that was briefly unhealthy is not a credential that is dead._

_Changelog 2026-10-13: §7.5's >=1-key invariant is stated as "a key the operator has not disabled" rather than "an
active key" (draft `050` T6). The guard counted `status = active`, and that status is written by the health system
and only ever cleared by a successful call, so an endpoint whose keys were all parked could not have a key removed
or deactivated at all, and one whose keys had recovered but never served again stayed frozen the same way. The floor
the rule defends is that a key-backed endpoint keeps a credential that routing can use again; a park is temporary, so
a parked key satisfies it, and a key the operator disabled does not. The client-facing refusal text is unchanged
(§1.3), so a reader of the message sees "active" where the rule now says "not disabled"._

_Changelog 2026-10-13: §7.5's test route targets "the first key the operator has not disabled" instead of "the first
active key", and states plainly that a probe still writes the key's circuit (draft `050` T6, T9, owner decision b).
The rule was already the file's intent: a key parked inside its backoff is exactly what a manual test is for, because
testing one is how an operator proves a credential they just fixed, and the refusal on the stored `error` status left
no way to prove it since only a served call clears that status. The probe keeps writing health for the same reason,
which means a failed Test now also climbs the credential ladder (2m, 4m, 8m, up to the 1h ceiling): a diagnostic that
repeatedly fails is the same evidence real traffic would give._

_Changelog 2026-10-13: §7.14 adds `routing.key_park` and a provider entry's own `key_park`, and §7.5 names them as
the source of the three parking windows (draft `050` T8). They were compile-time constants, so an operator facing a
vendor whose rate limit or credential refusal needed a different cooldown had no lever: they could not widen a
backoff, shorten a park, or retune one provider without a rebuild. The bases are now per-class seconds with stored
bounds (1..900, 1..300, 1..300) resolved provider-over-group on the rotation rule, patched one window at a time, and
read per failure so a retune takes effect on the next parked key. The ceilings (1h, 5m) stay fixed: a park that can
be configured never to expire is the one-directional grave §7.5 just dug an account out of. Both writers of a parked
key read the same resolved budget, so the Test button and a live request cannot park one credential for different
lengths._

_Changelog 2026-10-13: §7.5 states that `test_status` is display-only and does not filter rotation (draft `050` T10).
The finding was that nothing read the column when choosing an account; the answer is that routing must not. A probe
answers "did this credential work when an operator pressed the button", an event that can be weeks old, while the
health model already consumes every real upstream outcome (§7.5 parking). Making rotation depend on the probe would
let one stale manual test withhold a working account, and would give the panel's own diagnostic a second, stronger
say over routing than the traffic that actually serves customers. The column stays what it is: the panel's last
result, and the signal an operator acts on._

_Changelog 2026-10-13: §5 and §7.12 add `upstream_endpoints.quota_cooldown_until` (migration 000017) and state the
rules it carries (draft `050` T1, owner decision b). The poller's sweep already filtered on `rate_limited_until` and
the filter was inert, because nothing wrote a deadline into that column; the column it reads is also an input to
`Available()`, so filling it with a vendor 429 would have withheld a whole account from serving on the strength of the
one key that took the throttle. Two questions, two columns: the key's park decides who serves, the endpoint's cooldown
decides who gets polled. The cooldown extends only, is taken as `GREATEST` in the database so a concurrent write
cannot shorten it, expires on its own with no sweeper, and is not cleared even by a served call, because a model
endpoint that answered says nothing about whether the usage endpoint will._

_Changelog 2026-10-13: §7.4 gives the OAuth dead letter a retry ladder and `GET .../oauth/status` the two fields that
show it (draft `050` T2 decision ii, migration 000018). Group C had already measured why the obvious fix was wrong:
including `error` accounts in the worker's sweep re-ran the full five-attempt budget on every tick, because a
dead-lettered token is expired and therefore always `due` (the pinned test caught it at `grant calls = 6`). The window
is what makes the account reachable without making it hammered: one hour after the burial, doubling per failed visit
to once a day, stored rather than inferred because a past deadline looks the same whether it is the first visit or the
tenth. A grant that works clears the ladder and the dead letter together, so an account buried by a vendor outage now
recovers with nobody watching it, which is the harm this decision was asked for._

_Changelog 2026-10-13: §7.5 gives an upstream 402 its own failure class and §8 gives it `BILLING_EXHAUSTED` (503)
(draft `050` D2, owner decision c). It had been parked with 401/403 since the health model was written, which said two
false things at once: that the credential is what failed (a 402 arrives with a valid key on an account that simply has
no credit), and that the right remedy is retrying that key on a minutes-scale window while an operator buys credit
elsewhere. The class now parks on its own ladder (15m doubling to 6h, retunable through `routing.key_park.billing_seconds`),
still implicates the credential so the account leaves rotation, and still fails over, because the next account may well
have credit. The client code is 503 rather than 402: the debt is the gateway's account with its vendor, and a client
told to pay would be told to fix something it cannot see._

_Changelog 2026-10-13: §7.5 states that a key's health write outlives the caller's context. Live traffic showed the pair
`key health could not be recorded after a served call` / `releasing an active request failed` on requests that answered 200:
both writes ran under the request context, which the server cancels when the client hangs up after the final chunk, so a
recovered credential stayed parked and a failing one stayed selectable. The usage rows had already been given this rule and
the in-flight marker's release now has it too, each under a five-second bound like the accounting writes beside them. This
also records what the fix exposed in the test doubles: the data plane's fake endpoint repository had been ignoring the
context its writes were handed, so three new tests passed against an unfixed build until the double was made to refuse a
cancelled write the way the driver does._

_Changelog 2026-10-15: §7.5 adds the failure classification layer and the rest precedence, §7.14 adds
`routing.failure_classes` and a provider entry's own table (draft `052`). The trigger was measured, not theorised: TH
Harbor answers a spent free allowance and a busy minute with the same 429, and both parked the key for five minutes
against a reset the vendor's own body printed four days away, so the key returned to rotation to be refused again on
every cycle of four days. Status alone cannot see that difference, so the class is now recognised where the body and
headers are still in hand and stamped once: a spent allowance parks to the vendor's stated reset and reaches the
client as the account's condition, a gate that refuses this gateway parks nothing, and the class's action (`park`,
`rotate`, `stop`) decides whether the credential walk continues at all. `upstream_keys` gains `reset_source` and
`signature_id` (migration 000021), nullable and read by no router, so a parked key can say whether its wait was
promised or guessed. The contract gains the class table on both settings levels and the three provenance fields on
the key response._

_Changelog 2026-10-15: §7.11 lets the proxy walk fail over on an upstream **429**, not only on a connect-stage
failure. Measured on the live OpenCode free lane: bursting one egress address produced 429 while a second address,
carrying the same session id and the same model, served three requests in a row, and the first was still refusing
eleven seconds later. The quota bucket is therefore the address, so a refusal of that status is the walk's business
while capacity sits unused elsewhere; every other status still ends the walk, and a body that cannot be rebuilt is
never re-sent. The candidate that refused now sits out the wait it stated (the vendor's `Retry-After`, trimmed to the
two-minute cooldown) rather than the fixed cooldown alone, so `ReportFailure` carries a duration. The walk also
records the candidate that served and how many it stepped over, because spread is the pool's whole purpose and nothing
else in the process said which address carried a call. Measured at the same sitting: the session id is NOT the unit of
the free tier's quota, which corrects the sentence in `internal/dataplane/transport_sessions.go` that said it was._

_Changelog 2026-10-16: §7.15 extends the declared output floor to the chat wire and states the bound a raise may
not pass, and adds the rule that a tool call the ceiling cut reports `length` rather than `tool_calls`. Measured on
the owner's round-robin combo `pi-agent` over three OpenCode free models: a client ceiling of 2500 spent 2499 tokens
on thinking and answered no content at all, and at 512 and 1024 Muse Spark 1.3 answered `finish_reason: tool_calls`
with an empty `arguments`, so the coding client received a call it could not run and no signal that the answer was
cut. The floor was applied only on the Responses path, so a chat-shaped ceiling reached the upstream unraised, and
three floors are now declared from measurement rather than copied: 2048 for Muse Spark 1.3 (raised from the 512
measured in September, which proved enough for a text answer and not for a tool call), 2048 for DeepSeek V4.1 Flash
Free, 1024 for Space Bunny Free. The cause of the starvation was not in the engine: `settings.reasoning` carried a
stored provider mode of `high` for `opencode`, and §7.15's own precedence puts that mode above an absent client
request, so the gateway was asking the free lane to think at its highest level on every model of the provider. The
setting is cleared and the lane now answers as the provider decides. The same reading left §7.14's stored word
applied blind to the models behind it: only `max`/`ultra` and `none` were asked against a model's own level list, so
`minimal` reached `nemotron-3.5-lightning-free`, which lists none of `minimal`, and `xhigh` reached the models whose
list stops at `high`. Both OpenAI shapes now ask the list before writing (§7.15). The combo walk, the stream
commitment rule and the failover order are unchanged by this entry. Verified live on two instances of this gateway
against the same upstream and the same pool: at client ceilings of 512 and 256 the older binary answered with exactly
that many completion tokens and no tool arguments at all, the current one answered 1382, 1176 and 1024 with the call
closed, and twenty straight `pi-agent` calls at 2500, ten on each binary, every one of them answered with a tool call
whose arguments parse or with visible text._

_Changelog 2026-10-17: §7.15 gains a fourth upstream target. `targetFormat` maps the `gemini` format onto
`TargetGemini`, `registry.nativeFormats` accepts it, and the connector `provider.Gemini` addresses one call,
so a `gemini/…` model string resolves, is translated, and is answered instead of being refused by name. The
wire rules the target owns are the ones the OpenAI-shaped fallback cannot express: the model is a **path
segment** (`{base}/{model}:generateContent`), a stream is a different **action** carrying `?alt=sse` rather
than a body member named `stream`, the system prompt is hoisted out of `contents` into `systemInstruction`,
and the answer arrives under keys no existing reader looks at (`candidates`, `parts`, `finishReason`,
`usageMetadata`). Two of those are silent failures rather than loud ones, which is why they are the pinned
ones: reading `usage` from a body that says `usageMetadata` bills every call at zero, and every per-target
switch in the engine ends in a default that assumes an OpenAI upstream, so a target added to one list and not
the others answers 200 with an empty completion. A model id that is not one path segment is refused at the
connector rather than joined, because a value carrying a separator, a query or a colon would address an
endpoint the entry never declared. `promptFeedback.blockReason` on a body with no candidate answers
`content_filter`, because "no content" is a different claim than "refused". The credential headers are not
restated by the connector: the entry already declares them per family (`x-goog-api-key` raw for a key,
`Authorization: Bearer` for a token) and the fallback applies that declaration. `gemini-cli` and
`antigravity` **stay** refused by name, and this is the entry's correction to draft 061's own plan: both wrap
the same payload in a Cloud Code Assist envelope keyed to a project and drop the model from the path, so a
translator alone would send a body the vendor rejects, and a project id is credential material that no
connector may write into a body (§6, `provider.Request`). `vertex` stays out for its own reason (project and
region in the path). Draft 061 §5 records the measurement; `SYSTEM_MAP.md` §94's example list is unchanged
because those three formats are still reported by `Connectors.Unsupported()`._

_Changelog 2026-10-18 (later same day, supersedes the refusal in the 2026-10-17 entry): the two Cloud
Code Assist families are served. `gemini-cli` and `antigravity` now map onto `TargetGemini` and are
accepted by `nativeFormats`, because the payload they send is the generateContent body this gateway already
translates and the difference between them is a wrapper rather than a second wire format. `provider.CloudCode`
owns that wrapper through the connector seams that already existed: `TransformRequest` builds
`{project, model, request}` (plus `userAgent` and a `requestId` for the IDE product, which are the only
members that differ), `Endpoint` addresses `{base}:generateContent` or `:streamGenerateContent?alt=sse` with
**no model segment**, and `ApplyAuth` sends the client identification the entry declares in `api_client` and
`cli_version`, two members that had been carried in the registry document with no reader at all. The answer
direction unwraps `response` when the vendor nests one, through one helper shared by the candidate reader and
the usage reader, so the two cannot drift apart; a wrapped answer read flat would have billed every call at
zero. `vertex` is the remaining Google format refused by name: its project and region sit in the path, so it
needs its own connector.

Two rules this stage settled rather than worked around. The Cloud project travels in the Credential's
declared **metadata slot** (`MetadataProjectID`), not in `ProjectID`: that field carries the account
workspace a signed provider reads as its user id, and a Google login with both values stored had been
overwriting it, so one field had two meanings. The seam rule that forbids credential material in a body is
unchanged and needs no exception, because the project was never the credential. And the reference's practice
of inventing a project identifier when the account has none is **not** adopted: an unknown project is omitted
from the envelope, and the vendor's own refusal is the signal, following the decision draft 011 §10.11 reached
for a fabricated dedup key. The honest path to a missing project is the `onboardUser` call draft 061 §8
records as still unwritten, not a made-up value._

_Changelog 2026-10-18 (later same day, tool calls): a Gemini answer's tool call now survives being used.
The client-visible half is that a streamed call reported under `index: 0` in one frame no longer reappears as
`index: 0` in the next, a stream that carried a call finishes as `tool_calls` rather than `stop`, and the id a
client answers by is the vendor's when the answer sent one and `call_<name>_<created>_<index>` when it did not,
so the same tool called on two turns arrives as two ids. The upstream half is the agreement Gemini checks: it
validates `functionCall` ids across the whole history and rejects a request where one repeats, so each replayed
call takes the next free id and its `functionResponse` is written under that same id with the name that call
declared, rather than the name the last turn gave the id. Adjacent same-role turns merge into one (parallel tool
results arrive as one message per call), a history opened by the model gets a user turn, and a call the caller
left unanswered is closed with a function response carrying `"Continue."`. Parts marked thinking are still read
into `reasoning_content` and never replayed: Gemini 3 requires a `thoughtSignature` beside a replayed
`functionCall`, no client wire carries one back, and this gateway holds no state between requests, so the first
call of each model turn is signed with the product's known-good filler and its siblings stay unsigned. Draft 061
§5.6 records why the reference's two storage mechanisms were not adopted, and §8 what a live round still has to
confirm._

_Changelog 2026-10-21: §7.4 adds Agnes AI and §7.10 its video dialect. The provider is an OpenAI-compatible
hub (`https://apihub.agnes-ai.com/v1`) whose public catalog carries two chat models, three image models, and
one video model; the documented 2.5-pro, 2.5-pro-beta, and 3.0-pro ids are absent from `GET /v1/models`, so
the entry carries only what the endpoint serves. The reference has no agnes entry, so the whole provider is
an app-serv declaration carried by the generator's `APP_SERV_PROVIDER_ENTRIES` table. The committed document
already diverges from a fresh generation in other providers, so the entry was applied to it directly rather
than by regenerating the file; the generator holds the same declaration so a later regeneration reproduces
it. Its image block declares the bearer placement the reference's image blocks omit, because a block that
names no credential sends none. The video dialect creates at `/v1/videos` and polls
`GET /agnesapi?video_id=…&model_name=…`: a poll carries no model, keyframe and reference tasks require it,
so the creation answers `base64url(video_id + "|" + model)` as the task id and the poll rebuilds both
parameters, accepting a raw video id for the text mode that does not need the model. The two chat models
declare their 512K context and 65,536-token output ceilings; no token price is declared, because the
reference's pricing tables do not know the provider, so usage records zero for these pairs rather than a
guessed rate (the vendor's own page lists all six at $0 under a current promotion), and the regenerated
pricing corpus pins that answer as unpriced._

_Changelog 2026-10-25: §7.10's image route now builds the upstream payload from the caller's own body instead
of re-encoding `ImageBody`, which silently dropped every member the typed struct did not name. The contract
gains `ratio`, `seed`, and `reference_images` as canonical members and `additionalProperties: true`, and the
registry's `body_fields` (declared since the media plane landed, read by nothing until now) becomes the
image route's allowlist that decides whether an undeclared member travels; the video creation still forwards the
caller's body as written, so its blocks declare the field for documentation rather than filtering. `MediaGenerationResponse` gained `provider` and
`model`, and `MediaGenerationObject` gained `width`, `height`, and `mime_type`, all optional, so the change is
additive for every existing caller. `schema.ImageBody` is gone: the canonical request struct is the payload's
shape, and the DTO parity test now maps `ImageRequest` to `schema.ImageRequest`._

_Changelog 2026-10-25 (image dialects): §7.10's image route now runs the caller's canonical body through a
per-provider table (`media_image_plan.go`, mirroring `media_video_plan.go`). Agnes is its first entry: a pixel
size becomes the tier and named shape the provider publishes (`media_size.go`, `media_image_agnes.go`),
`response_format: b64_json` becomes the `return_base64` flag, and `reference_images` travels as `image`. The
Agnes image block declares those three in `body_fields` so a caller that writes the provider's own spelling is
forwarded rather than filtered. Providers absent from the table keep receiving the OpenAI body unchanged._

_Changelog 2026-10-25 (Higgsfield): §7.10 gains a second image dialect and a fourth video dialect. The provider is
an app-serv entry (the reference carries no row for it): generations are posted to the model path, read back at
`/requests/<id>/status`, and its image kind is a job, so the image route waits for the asset within the block's
`timeout_ms`. `MediaConfig` gained `auth_prefix` (the `Key` scheme, declared rather than coded) and
`upload_url`/`estimate_prefix`; the upload route was declared here as unserved, because its PUT destination comes
from an upstream body and `docs/RULLES/SSRF.md` covered registry- and operator-supplied destinations only, and
served later the same day by the estimates-and-uploads pass below, which bounds that write by host._

_Changelog 2026-10-25 (speech dialects): §7.10's speech route answers its three per-format questions from one
table (`media_audio_plan.go`) instead of three parallel switches, the way the image and video routes already do.
No adapter's payload, reader, or output label changed; the table is the same rule with one place to add a
format, and `TestAudioPlans_CoverEveryAcceptedSpeechFormat` fails when the gate accepts a format the table does
not name. §7.10 also gains `POST /media/estimates`: the caller's own payload is priced at the provider's
`estimate_prefix` (Higgsfield's `/estimate/<model path>`), the answer is `{provider, model, credits?, usd?,
unit}`, a provider without a quote route is refused `PROVIDER_NOT_ROUTABLE`, and the call writes usage but no
endpoint health. `POST /media/uploads` follows: a base64 file is exchanged for the provider's presigned slot
and written with the vendor's own headers, and the write is bounded to the block's host, its subdomains, or
`upload_hosts`, because the slot address comes from an upstream body. The SSRF rule now names that surface. At this pass the STT route still forwarded its answer verbatim, the shape
the `response_format` contract describes; the canonical ask that pass left out is the entry below._

_Changelog 2026-10-25 (Higgsfield image shape): the second image dialect now speaks the vendor's shape names
instead of forwarding the contract's. A `ratio`, or a pixel `size` read for its nearest named shape, becomes
`aspect_ratio` and those two members retire; a `resolution` is never invented, because the catalog spells one tier
`2K` on a model and `2k` on another and the entry carries no per-model parameter list, so a caller that wants one
sends it and `body_fields` forwards it. Without this, a canonical drawing request reached Higgsfield carrying
members it reads under other names, and came back in the vendor's default shape._

_Changelog 2026-10-25 (canonical transcription answer): §7.10's STT route answers one shape when asked. The default
stays the provider's own body, because `response_format: text` and `verbose_json` are that contract's own words, and
`?canonical=true` selects `{text, language?, duration?, segments?[], provider, model}` instead. Reading it means
skipping the per-format readers on the way back, since the members the canonical answer reports (a detected language,
the audio length, word timings) live in exactly the parts of a Deepgram or Gemini answer that reducing it to `{text}`
throws away. A provider that reports nothing leaves the member absent: silence transcribes to an empty `text`, not to
an invented duration._

_Changelog 2026-10-25 (media model catalog): §7.10 gains `GET /media-models?kind=`. The data-plane model list is the
chat catalog, so a client that discovered models there and then asked one of them for a picture was refused, and the
alternative was a provider table copied into every client. The registry already names 42 image, 9 video, 19 speech,
and 17 transcription models with the knobs each declares, so the route reads it and answers in the OpenAI list shape.
A model is offered only for a provider that declares that kind's block, and a provider that passes ids through names
none._

_Changelog 2026-10-25 (the wait a throttle promises): a media refusal classified as a temporary throttle now
answers `429` with a `Retry-After` even when the vendor named none. The gateway parks the credential for the
signature's own cooldown in that moment, so the number it enforces is the number it tells; a wait the vendor did
state is still handed on untouched, and the chat plane's own rule is unchanged._

_Changelog 2026-10-25 (the video envelope names who answered): §7.10's `VideoJob` gained the optional `provider`
and `model` the canonical image answer already carried. A client polling by job id had no way to learn which
provider the work belongs to, and the gateway knows it on both routes. A poll that names no model leaves the
member absent rather than inventing one, so the field means "the gateway knows" and never "probably"._

_Changelog 2026-11-27 (Token Harbor registry entry): the embedded registry now carries `tokenharbor`, an
OpenAI-compatible chat provider at `https://tokenharbor.ai/v1` with aliases `th` and `thh`. No route changes:
the entry rides the same data plane as every other API-key chat provider, and its `429` responses keep the two
wordings the classifier already separates._
