#!/usr/bin/env node
// Registry generator: reference provider registry -> app-serv/internal/registry/registry.yaml
//
// @file      tools/registry-gen.mjs
// @for       Produces the embedded provider registry YAML from the 9Router reference.
// @uses      node ESM import of the reference registry, node:fs.
// @reason    SPEC-API-001 §6 fixes the registry as embedded static config "YAML
//
//	generated from the reference registry port". A generated file that no
//	one can regenerate is a fork of the reference that drifts silently, so
//	the generator is checked in next to its output and the output carries
//	the reference revision it came from.
//
// Usage:
//   node tools/registry-gen.mjs <path-to-9router-checkout> <output.yaml>
//
// What is emitted: everything P1 reads (identity, display, transport, oauth,
// models, features, thinking config, service kinds). Media config blocks
// (ttsConfig, imageConfig, searchConfig, fetchConfig, embeddingConfig,
// searchViaChat, modelsFetcher) belong to P2 per SPEC-API-001 §7.10 and land
// with the code that reads them; adding them here would write fields no
// caller consumes, and the reference remains the source.

import { writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { resolve } from "node:path";

const [referenceRoot, outputPath] = process.argv.slice(2);
if (!referenceRoot || !outputPath) {
  process.stderr.write("usage: node tools/registry-gen.mjs <9router-checkout> <output.yaml>\n");
  process.exit(2);
}

const registryModule = await import(
  resolve(referenceRoot, "open-sse/providers/registry/index.js")
);
const entries = registryModule.default;

// KEEP_PROVIDERS is the owner's provider set (2026-09-26; vertex added
// 2026-10-12). The port serves these and drops every other entry the
// reference carries, so a regeneration cannot silently reintroduce a provider
// the owner removed. The two "Compatible" nodes on the owner's list are
// custom node types (SPEC-API-001 §7.4), not registry entries, and need no
// row here.
const KEEP_PROVIDERS = new Set([
  "antigravity",
  "byteplus",
  "cline",
  "clinepass",
  "claude",
  "codebuddy-cn",
  "codebuddy-intl",
  "commandcode",
  "deepgram",
  "deepseek",
  "elevenlabs",
  "gemini",
  "gemini-cli",
  "github",
  "glm",
  "grok-cli",
  "groq",
  "huggingface",
  "kilocode",
  "kimchi",
  "kimi",
  "minimax",
  "nvidia",
  "openai",
  "opencode",
  "opencode-go",
  "opencode-zen",
  "openrouter",
  "qoder",
  "qoder-cn",
  "tencent",
  "tokenrouter",
  "vertex",
  "xai",
  "xiaomi-tokenplan",
  "zed",
]);

// kept reports whether the owner's set carries a provider id. The check is on
// the reference's own id, not its display name, because the id is what the
// registry, the routes, and stored endpoints all speak.
const kept = (entry) => KEEP_PROVIDERS.has(entry.id);

// The reference's own default: a provider with no transport.format speaks
// OpenAI's wire format. Resolving it here makes the YAML show the effective
// value instead of leaving a reader to know the default.
const DEFAULT_FORMAT = "openai";

function revision() {
  try {
    const sha = execFileSync("git", ["-C", referenceRoot, "rev-parse", "--short", "HEAD"], {
      encoding: "utf8",
    }).trim();
    const date = execFileSync(
      "git",
      ["-C", referenceRoot, "log", "-1", "--format=%ad", "--date=short"],
      { encoding: "utf8" }
    ).trim();
    return `9router@${sha} (${date})`;
  } catch {
    // A checkout without git metadata still generates; the revision is then
    // recorded as unknown rather than guessed.
    return "9router@unknown";
  }
}

// scalar renders one value as a YAML plain scalar or a quoted one.
//
// A plain scalar is only safe when YAML resolves it back to the same string.
// The header values prove the point: "2023-06-01" is a date, "600" is an
// integer, and "true" is a boolean, so each must be quoted or the value changes
// type on the way in. Quoting is semantically free for a string, so anything
// ambiguous is quoted rather than guessed at; a URL stays plain because a colon
// followed by a slash is not an indicator.
const NEEDS_QUOTES = new RegExp(
  [
    "^\\s", // leading space is stripped by YAML
    "^[>|*&!%@`#,[\\]{}?'\"-]", // leading indicator
    ":\\s|:\\s*$", // embedded or trailing ": "
    "\\s#", // embedded " #"
    "\n",
    "^(?:true|false|null|~|yes|no|on|off|y|n)$", // YAML 1.1 booleans and null
    "^[+-]?(?:\\d[\\d_]*\\.?\\d*|\\.\\d+)(?:[eE][+-]?\\d+)?$", // integer or float
    "^\\d{4}-\\d{2}-\\d{2}", // timestamp
  ].join("|"),
  "i"
);

function scalar(value) {
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  const text = String(value);
  if (text === "") return '""';
  return NEEDS_QUOTES.test(text) ? JSON.stringify(text) : text;
}

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

// emit renders a value as YAML lines at the given indent. Object keys keep
// insertion order, which the mapping functions below control, so the output is
// stable across runs and a diff shows only real changes.
//
// An explicitly empty list or object is emitted as `[]` / `{}` rather than
// dropped: the reference distinguishes "declared empty" (a model that accepts
// no extra params) from "absent", and collapsing them would lose that.
function emit(value, indent, lines) {
  const pad = " ".repeat(indent);
  if (Array.isArray(value)) {
    for (const item of value) {
      if (isPlainObject(item)) {
        const nested = [];
        emit(item, indent + 2, nested);
        const [first, ...rest] = nested;
        lines.push(`${pad}- ${first.trimStart()}`);
        lines.push(...rest);
      } else if (Array.isArray(item)) {
        lines.push(`${pad}-`);
        emit(item, indent + 2, lines);
      } else {
        lines.push(`${pad}- ${scalar(item)}`);
      }
    }
    return;
  }
  if (isPlainObject(value)) {
    for (const [key, child] of Object.entries(value)) {
      if (child === undefined || child === null) continue;
      if (Array.isArray(child)) {
        if (child.length === 0) lines.push(`${pad}${key}: []`);
        else {
          lines.push(`${pad}${key}:`);
          emit(child, indent + 2, lines);
        }
        continue;
      }
      if (isPlainObject(child)) {
        if (Object.keys(child).length === 0) lines.push(`${pad}${key}: {}`);
        else {
          lines.push(`${pad}${key}:`);
          emit(child, indent + 2, lines);
        }
        continue;
      }
      lines.push(`${pad}${key}: ${scalar(child)}`);
    }
    return;
  }
  lines.push(`${pad}${scalar(value)}`);
}


const DROPPED_TRANSPORT_KEYS = new Set([
  // Copied into the runtime provider by the reference loader from its oauth
  // block, so carrying them here too would create two sources for one value.
  "clientId",
  "clientSecret",
  "tokenUrl",
  "refreshUrl",
  // The reference never reads transport.modelsFetcher; the equivalent P2
  // surface is the registry's own model list (SPEC-API-001 §7.10).
  "modelsFetcher",
]);

// TRANSPORT_KEYS is the allowlist of transport members the Go Transport struct
// reads. The generator is the only writer of this document and the loader
// decodes it strictly, so a member the struct does not carry is a boot failure
// rather than a silent drop. Listing the keys here makes that failure
// impossible by construction, and the keys the reference declares beyond this
// list are reported at the end of the run so the drift stays visible instead of
// disappearing.
//
// A new reference member is added here together with its Go field, in one
// change; that is what keeps "generated from the reference" true.
const TRANSPORT_KEYS = new Set([
  "baseUrl",
  "baseUrls",
  "format",
  "urlSuffix",
  "forceStream",
  "timeoutMs",
  "stallTimeoutMs",
  "validateUrl",
  "responsesUrl",
  "chatPath",
  "authType",
  "noAuth",
  "headers",
  "auth",
  "quirks",
  "retry",
  "usage",
  "reasoningInject",
  "regions",
  "defaultRegion",
  "thinkingFormat",
  "cliVersion",
  "clientVersion",
  "apiClient",
  "authUrl",
  "copilot",
]);

// MODEL_KEYS is the same allowlist for one model entry.
const MODEL_KEYS = new Set([
  "id",
  "name",
  "upstreamModelId",
  "kind",
  "params",
  "capabilities",
  "quotaFamily",
  "strip",
  "targetFormat",
  "supportedFormats",
  "dimensions",
  "thinking",
  "description",
  "contextLength",
  "maxOutputTokens",
  "rateMultiplier",
  "imageGen",
]);

// PROVIDER_KEYS is the same allowlist for the entry itself.
const PROVIDER_KEYS = new Set([
  "id",
  "priority",
  "alias",
  "aliases",
  "uiAlias",
  "hidden",
  "category",
  "authType",
  "authModes",
  "authHint",
  "hasOAuth",
  "noAuth",
  "hasFree",
  "passthroughModels",
  "hasProviderSpecificData",
  "credentialFallback",
  "display",
  "transport",
  "oauth",
  "models",
  "features",
  "thinkingConfig",
  "media",
  "serviceKinds",
  "transports",
  "mediaPriority",
  "hiddenKinds",
]);

// QUIRK_KEYS is the allowlist for the transport's quirks block.
const QUIRK_KEYS = new Set([
  "cloakToolsOnOAuth",
  "dropClientMetadata",
  "dropOutputConfig",
  "forceAutoToolChoiceModels",
  "preserveCacheControl",
]);

// dropped records every reference key the allowlists left out, so the run
// reports the drift instead of hiding it. A silent drop is how the port would
// stop being a port without anyone noticing.
const dropped = new Map();

function noteDropped(where, key) {
  const bucket = `${where}: ${key}`;
  dropped.set(bucket, (dropped.get(bucket) || 0) + 1);
}

// pick copies the allowlisted members of one object, renamed to the YAML
// spelling, and records every key it skipped.
function pick(source, allowed, where) {
  const out = {};
  for (const [key, value] of Object.entries(source)) {
    if (value === undefined || value === null) continue;
    if (!allowed.has(key)) {
      noteDropped(where, key);
      continue;
    }
    out[snake(key)] = value;
  }
  return out;
}

// MEDIA_KEYS are the per-kind service blocks a registry entry may declare, and
// the registry key each maps to. They are carried because a media service
// frequently authenticates differently from the same provider's chat transport
// (Gemini reads a query-param key for embeddings while its chat transport uses
// a header), so dropping them would make an embeddings call send the wrong
// credential form. SPEC-API-001 §7.10 lists embeddings as P1.
const MEDIA_KEYS = new Map([
  ["embeddingConfig", "embedding"],
  ["imageConfig", "image"],
  ["imageToTextConfig", "imageToText"],
  ["ttsConfig", "tts"],
  ["sttConfig", "stt"],
  ["searchConfig", "webSearch"],
  ["fetchConfig", "webFetch"],
  ["videoConfig", "video"],
  ["musicConfig", "music"],
]);

// APP_SERV_MEDIA_EXTENSIONS are media blocks app-serv serves that the reference
// does not declare. TokenRouter documents its own video API
// (https://www.tokenrouter.com/docs/how-to-use-video-models, measured
// 2026-10-12): create POSTs /v1/video/generations and answers a task_id, and
// GET /v1/video/generations/{task_id} reports the task's status and result_url.
// The reference carries no videoConfig for tokenrouter, so the block is
// declared here rather than hand-written into a generated file. An extension
// only fills a kind the reference left empty, so a videoConfig the reference
// adds later wins over this table.
const APP_SERV_MEDIA_EXTENSIONS = {
  tokenrouter: {
    video: { base_url: "https://api.tokenrouter.com/v1/video/generations" },
  },
};

// APP_SERV_MEDIA_OVERRIDES amends a media block the reference does declare,
// field by field, where app-serv serves the kind with a different setting. It
// is separate from the extensions table because the two make opposite claims:
// an extension fills a kind the reference left empty and yields to a block the
// reference adds later, while an override is app-serv's own declaration and
// wins over the reference's value for the fields it names.
//
// vertex's videoConfig names its base URL and no credential form, because the
// reference's video proxy always builds `Authorization: Bearer` from the
// account token (videoCore.js:39-45). app-serv authenticates vertex with a
// service-account JSON it exchanges for a bearer before the call, so the block
// names service_account instead of the bearer default.
//
// gemini's and huggingface's image blocks name the shape the gateway cannot
// speak: Gemini's image endpoint is its native `…/v1beta/models/{model}` surface
// (credential in the `key` query, as its other kinds already declare) and
// HuggingFace's router reads a `model_map` path and a task rather than an OpenAI
// body. Naming the format is what makes `mediaFormatSupported` refuse them by
// name instead of dialing an OpenAI payload at an API that would answer a
// confusing 400.
const APP_SERV_MEDIA_OVERRIDES = {
  vertex: {
    video: { auth_type: "service_account" },
  },
  gemini: {
    image: { auth_type: "apikey", auth_header: "key", format: "gemini-image" },
  },
  huggingface: {
    image: { format: "huggingface" },
  },
};

// VIDEO_AUTH is the credential placement the reference's video proxy always
// applies: videoCore.js:39-45 builds `Authorization: Bearer` from the account's
// token for every provider, so the reference's videoConfig blocks declare no
// auth fields of their own. app-serv's media plane sends no credential at all
// when a block declares none (dataplane/media_credential.go), so the placement
// is written into every video block here.
const VIDEO_AUTH = { auth_type: "apikey", auth_header: "bearer" };

// IMAGE_AUTH is the same rule for the image blocks the reference leaves
// nameless: its image proxy builds `Authorization: Bearer <key>` for every
// OpenAI-shaped provider (imageProviders/openai.js), and a block naming no
// credential made app-serv send an unauthenticated generation request. Agnes is
// the one block that already names it, which is why it was the only image
// provider that could answer at all.
const IMAGE_AUTH = { auth_type: "apikey", auth_header: "bearer" };

// mapMedia collects the per-kind blocks into one keyed map: the reference's own
// blocks first, then app-serv's extensions for the kinds it left empty.
function mapMedia(entry) {
  const out = {};
  for (const [key, kind] of MEDIA_KEYS) {
    const block = entry[key];
    if (!isPlainObject(block)) continue;
    const renamed = rename(block);
    if (isPlainObject(renamed.models)) {
      renamed.models = renamed.models.map((model) => rename(model));
    }
    if (Object.keys(renamed).length > 0) out[kind] = renamed;
  }
  for (const [kind, block] of Object.entries(APP_SERV_MEDIA_EXTENSIONS[entry.id] || {})) {
    if (out[kind] === undefined) out[kind] = { ...block };
  }
  for (const [kind, fields] of Object.entries(APP_SERV_MEDIA_OVERRIDES[entry.id] || {})) {
    if (out[kind] !== undefined) out[kind] = { ...out[kind], ...fields };
  }
  if (isPlainObject(out.video)) out.video = { ...VIDEO_AUTH, ...out.video };
  if (isPlainObject(out.image)) out.image = { ...IMAGE_AUTH, ...out.image };
  return Object.keys(out).length > 0 ? out : undefined;
}

// The general camelCase rule splits runs on case boundaries, which mangles
// tokens written as one word: "OAuth" would split into "O" and "Auth" (giving
// cloak_tools_on_o_auth), and "APIKey" would become a_p_i_key. The overrides
// below name those joined forms before the split, so a key added to the
// reference next month still lands in snake_case without an edit here. A
// hand-maintained rename table is what previously let deprecationNotice and
// kindNotice through unchanged, which the round-trip check caught.
const KEY_OVERRIDES = new Map([
  // The Go field is UpstreamModelID, so the tag uses the initialism.
  ["upstreamModelId", "upstream_model_id"],
  ["onlyWithFormat", "only_with_format"],
  ["cloakToolsOnOAuth", "cloak_tools_on_oauth"],
  ["usageApikey", "usage_apikey"],
  ["apiKeyUrl", "api_key_url"],
  ["clientId", "client_id"],
]);

function snake(key) {
  if (KEY_OVERRIDES.has(key)) return KEY_OVERRIDES.get(key);
  // Split on a lower->upper boundary, and on the last upper of an upper run
  // that is followed by a lower (so "APIKeyURL" -> API, Key, URL), then
  // lowercase every token.
  return key
    .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1_$2")
    .toLowerCase();
}

function rename(object) {
  const out = {};
  for (const [key, value] of Object.entries(object)) {
    if (value === undefined) continue;
    out[snake(key)] = value;
  }
  return out;
}

function mapAuth(auth) {
  if (!isPlainObject(auth)) return undefined;
  const out = {};
  // `authQuery` is carried because the reference reads a credential from the
  // query string for the gemini family (models/route.js:189, :634-637) and
  // app-serv's AuthConfig has a field for it. Without this entry the generic
  // rename in mapTransport would have kept it and this allowlist would drop it:
  // the allowlist runs last, which is why a key missing here is silently lost.
  for (const key of ["header", "scheme", "authQuery"]) {
    if (auth[key] !== undefined) out[key] = auth[key];
  }
  // anthropicVersion marks the endpoint that needs the Anthropic wire's own
  // version header. It is declared on the transport in the reference
  // (registry/opencode-go.js:31-35) and read by the executor, so dropping it
  // would leave that endpoint without the header it requires.
  if (auth.anthropicVersion !== undefined) out.anthropic_version = auth.anthropicVersion;
  if (Array.isArray(auth.source)) out.source = auth.source;
  if (auth.combined !== undefined) out.combined = auth.combined;
  if (Array.isArray(auth.hooks)) out.hooks = auth.hooks;
  for (const family of ["oauth", "apiKey"]) {
    if (isPlainObject(auth[family])) {
      const target = family === "apiKey" ? "api_key" : family;
      const scheme = {};
      if (auth[family].header !== undefined) scheme.header = auth[family].header;
      if (auth[family].scheme !== undefined) scheme.scheme = auth[family].scheme;
      out[target] = scheme;
    }
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

// Retry: the reference uses a bare count, a per-status count, and a per-status
// {attempts} object. All three normalise to {status: attempts}.
function mapRetry(retry) {
  if (retry === undefined || retry === null) return undefined;
  if (typeof retry === "number") return { default_attempts: retry };
  if (!isPlainObject(retry)) return undefined;
  const out = {};
  for (const [status, value] of Object.entries(retry)) {
    if (typeof value === "number") out[status] = value;
    else if (isPlainObject(value) && typeof value.attempts === "number") out[status] = value.attempts;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

function mapTransport(transport) {
  if (!isPlainObject(transport)) return undefined;
  const out = { format: transport.format ?? DEFAULT_FORMAT };
  const rest = {};
  for (const [key, value] of Object.entries(transport)) {
    if (DROPPED_TRANSPORT_KEYS.has(key) || key === "format") continue;
    if (value === undefined || value === null) continue;
    if (!TRANSPORT_KEYS.has(key)) {
      noteDropped("transport", key);
      continue;
    }
    rest[key] = value;
  }

  const renamed = rename(rest);
  // Nested blocks with their own camelCase keys need the same rename pass; an
  // empty block is dropped rather than emitted, so the YAML only shows blocks
  // that carry a value.
  for (const key of ["quirks", "usage", "copilot", "reasoning_inject"]) {
    if (!isPlainObject(renamed[key])) {
      delete renamed[key];
      continue;
    }
    const allowed =
      key === "quirks" ? QUIRK_KEYS : null;
    renamed[key] = allowed ? pick(transport.quirks, allowed, "quirks") : rename(renamed[key]);
    if (Object.keys(renamed[key]).length === 0) delete renamed[key];
  }
  if (isPlainObject(renamed.headers) && Object.keys(renamed.headers).length === 0) delete renamed.headers;
  if (isPlainObject(renamed.auth)) {
    const auth = mapAuth(renamed.auth);
    if (auth) renamed.auth = auth;
    else delete renamed.auth;
  }
  if (renamed.retry !== undefined) {
    const retry = mapRetry(renamed.retry);
    if (retry) renamed.retry = retry;
    else delete renamed.retry;
  }
  Object.assign(out, renamed);
  return out;
}

// mapTransportEndpoint renders one `transports[]` entry: the wire it answers,
// its URL, and its own credential placement. The auth block is mapped by
// mapAuth so the endpoint's header, scheme, and the Anthropic wire's version
// flag are carried the same way the provider-level auth is.
function mapTransportEndpoint(endpoint) {
  const out = {};
  if (endpoint.format !== undefined) out.format = endpoint.format;
  if (endpoint.baseUrl !== undefined) out.base_url = endpoint.baseUrl;
  if (isPlainObject(endpoint.headers) && Object.keys(endpoint.headers).length > 0) {
    out.headers = { ...endpoint.headers };
  }
  if (endpoint.urlSuffix !== undefined) out.url_suffix = endpoint.urlSuffix;
  const auth = mapAuth(endpoint.auth);
  if (auth) out.auth = auth;
  return out;
}

function mapDisplay(display) {
  if (!isPlainObject(display)) return undefined;
  const out = rename(display);
  if (isPlainObject(out.notice)) out.notice = rename(out.notice);
  else delete out.notice;
  if (isPlainObject(out.kind_notice)) out.kind_notice = { ...out.kind_notice };
  else delete out.kind_notice;
  return Object.keys(out).length > 0 ? out : undefined;
}

function mapModels(models) {
  if (!Array.isArray(models) || models.length === 0) return undefined;
  return models.map((model) => {
    if (!isPlainObject(model)) return rename({ id: model });
    return pick(model, MODEL_KEYS, "model");
  });
}

// oauthClientFields are the credential fields a provider may declare on its
// transport instead of its oauth block. The reference loader copies these into
// the runtime OAuth provider (`OAUTH_INJECT_FIELDS`, providers/index.js), so
// reading only the oauth block loses the client id for xai, gemini, kimi-coding
// and kiro, whose flows then cannot be started at all.
const OAUTH_TRANSPORT_FIELDS = ["clientId", "tokenUrl", "refreshUrl", "authUrl"];

// RUNTIME_CLIENT_PROVIDERS are the entries whose OAuth client belongs to the
// deployment rather than to this document. The two Google installed-app families
// ship a client secret together with their id, and the reference publishes both,
// so carrying either half here would put a live client credential in git history:
// GitHub's secret scanning reads the id and the GOCSPX secret as a verified pair
// and refuses the push. Their flows read both halves from typed config
// (internal/config/oauth_clients.go) and refuse to start when it states nothing.
// `gemini` joins because its whole oauth block is that one published id; with the
// id stripped the block declares nothing and disappears.
const RUNTIME_CLIENT_PROVIDERS = new Set(["antigravity", "gemini-cli", "gemini"]);

// mapOAuth carries the flow configuration with two deliberate omissions.
//
// clientSecret is dropped rather than copied: the reference checkout holds live
// third-party credentials and this YAML is a committed artifact, so copying one
// would put a real secret in git history and trip the secrets gate. A flow that
// needs a secret reads it from typed config where the flow is implemented (P2).
//
// transportTokenURL/refreshURL are dropped from the oauth block because the
// transport block already carries them for the same providers; keeping both
// would give one value two sources that can drift apart.
function mapOAuth(entry) {
  const source = entry.oauth;
  const transport = isPlainObject(entry.transport) ? entry.transport : {};
  if (!isPlainObject(source) && !OAUTH_TRANSPORT_FIELDS.some((key) => transport[key] !== undefined)) {
    return undefined;
  }

  const out = isPlainObject(source) ? rename(source) : {};
  for (const key of OAUTH_TRANSPORT_FIELDS) {
    const tag = snake(key);
    if (transport[key] !== undefined && out[tag] === undefined) out[tag] = transport[key];
  }
  delete out.client_secret;
  if (RUNTIME_CLIENT_PROVIDERS.has(entry.id)) {
    delete out.client_id;
  }
  // Offline consent is the port's declaration, so it lands after the reference's
  // own members and a provider that ever states the parameter itself keeps its
  // value rather than being overwritten by a default.
  const consent = APP_SERV_OAUTH_CONSENT[entry.id];
  if (consent) {
    out.extra_params = { ...consent, ...(isPlainObject(out.extra_params) ? out.extra_params : {}) };
  }
  // scopes arrives as a string for some providers and a list for others; the
  // Go StringList accepts both, so the shape is preserved as written.
  return Object.keys(out).length > 0 ? out : undefined;
}

// APP_SERV_PROVIDER_EXTENSIONS are provider-level declarations app-serv serves
// that the reference does not state. They replace the reference's value where
// both name the same key, because they describe what this port serves rather
// than what the reference could serve.
//
// vertex is video-only here: its chat models speak the `vertex` wire, which
// this gateway has no translator for (registry.ChatRoutability reports that
// entry as needing a connector), so the four Veo models are the catalog that
// answers and service_kinds names only that kind. Its credential is a
// service-account JSON exchanged for a bearer, which is neither of the two
// auth types the reference derives from the entry, so the type is declared by
// name.
const APP_SERV_PROVIDER_EXTENSIONS = {
  vertex: {
    auth_type: "service_account",
    auth_modes: ["service_account"],
    service_kinds: ["video"],
  },
};

// APP_SERV_PROVIDER_ENTRIES are whole provider entries app-serv serves that the
// reference carries no entry for. Agnes AI (https://www.agnes-ai.com, measured
// 2026-10-21) is an OpenAI-compatible hub at https://apihub.agnes-ai.com/v1
// whose catalog mixes chat, image, and video models. Its video API is
// asynchronous: POST /v1/videos creates a task, and
// GET /agnesapi?video_id=<id>&model_name=<model> reports it, which is why the
// service carries an agnes video plan rather than the collection path alone.
// The catalog lists exactly the ids GET /v1/models advertises; the documented
// 2.5-pro, 2.5-pro-beta, and 3.0-pro ids are absent from that feed and stay out
// until the endpoint serves them.
const APP_SERV_PROVIDER_ENTRIES = {
  agnes: {
    priority: 340,
    alias: "agnes",
    aliases: ["agnesai", "agnes-ai"],
    uiAlias: "agnes",
    category: "apikey",
    passthroughModels: true,
    display: {
      name: "Agnes AI",
      icon: "hub",
      color: "#0F766E",
      textIcon: "AG",
      website: "https://www.agnes-ai.com",
      notice: {
        text: "OpenAI-compatible gateway for chat, image, and video models.",
        apiKeyUrl: "https://www.agnes-ai.com",
      },
    },
    transport: {
      format: "openai",
      baseUrl: "https://apihub.agnes-ai.com/v1/chat/completions",
      validateUrl: "https://apihub.agnes-ai.com/v1/models",
    },
    models: [
      {
        id: "agnes-2.5-flash",
        name: "Agnes 2.5 Flash",
        contextLength: 512000,
        maxOutputTokens: 65536,
        description: "General-purpose model with tool calling and image understanding.",
      },
      {
        id: "agnes-3.0-flash",
        name: "Agnes 3.0 Flash",
        contextLength: 512000,
        maxOutputTokens: 65536,
        description: "Faster 3.0 generation with tool calling and image understanding.",
      },
      {
        id: "agnes-image-2.0-flash",
        name: "Agnes Image 2.0 Flash",
        kind: "image",
        params: ["size", "ratio", "image", "return_base64"],
        capabilities: ["textToImage", "edit"],
      },
      {
        id: "agnes-image-2.1-flash",
        name: "Agnes Image 2.1 Flash",
        kind: "image",
        params: ["size", "ratio", "image", "return_base64"],
        capabilities: ["textToImage", "edit"],
      },
      {
        id: "agnes-image-2.5-flash",
        name: "Agnes Image 2.5 Flash",
        kind: "image",
        params: ["size", "ratio", "image", "return_base64"],
        capabilities: ["textToImage", "edit"],
      },
      {
        id: "agnes-video-2.5-flash",
        name: "Agnes Video 2.5 Flash",
        kind: "video",
        params: [
          "mode",
          "seconds",
          "size",
          "aspect_ratio",
          "seed",
          "first_frame",
          "last_frame",
          "images",
          "audios",
          "videos",
        ],
      },
    ],
    imageConfig: {
      base_url: "https://apihub.agnes-ai.com/v1/images/generations",
      auth_type: "apikey",
      auth_header: "bearer",
      // The members Agnes names for itself, which the canonical contract does
      // not: an edit's input images, the inline-bytes flag, and the escape hatch
      // its documentation tells callers to use for response formatting.
      body_fields: ["image", "return_base64", "extra_body"],
    },
    videoConfig: { base_url: "https://apihub.agnes-ai.com/v1/videos" },
    serviceKinds: ["llm", "image", "video"],
  },
  // Higgsfield is the drawing and animating service motionStory's built-in path
  // uses today (measured 2026-10-25 against https://api.higgsfield.ai). Both of
  // its media kinds are async jobs created at the model path itself
  // (`POST /marketing-studio/image/sunburst`) and read back at
  // `GET /requests/<id>/status`, and a reference image is uploaded through a
  // presigned slot rather than a body field. Its catalog is 48 slash-carrying
  // model paths whose parameter sets change, so the entry passes ids through
  // rather than duplicating a list the vendor does not publish as a feed; the
  // transport format is `higgsfield`, which the chat plane reports as needing a
  // connector, so a chat request naming it is refused by name rather than
  // dialed at an API that serves no chat.
  higgsfield: {
    priority: 345,
    alias: "hgs",
    aliases: ["higgsfield-ai"],
    uiAlias: "higgsfield",
    category: "apikey",
    passthroughModels: true,
    display: {
      name: "Higgsfield AI",
      icon: "hub",
      color: "#1F2937",
      textIcon: "HF",
      website: "https://higgsfield.ai",
      notice: {
        text: "Image and video generation by model path. The key is the console's `KEY_ID:KEY_SECRET` pair, copied as one value.",
        api_key_url: "https://higgsfield.ai/activate/console",
      },
    },
    // baseUrl, not base_url: transport is the one block mapTransport filters
    // through an allowlist, so a snake-cased spelling here is dropped and only
    // reported at the end of the run. The media blocks below are renamed rather
    // than allowlisted, which is why they take the YAML spelling directly.
    transport: {
      format: "higgsfield",
      baseUrl: "https://api.higgsfield.ai",
    },
    imageConfig: {
      base_url: "https://api.higgsfield.ai",
      auth_type: "apikey",
      auth_header: "bearer",
      auth_prefix: "Key",
      format: "higgsfield",
      // A drawing is a job here, so this is how long the image route may hold the
      // caller's request while it waits for the asset.
      timeout_ms: 300000,
      upload_url: "/files/generate-upload-url",
      // The vendor's own domain, not a measured storage host: the presigned slot
      // has never been fetched from this gateway. It is declared wide enough for
      // the CDN the vendor serves from and narrow enough to refuse any other
      // organization, and it should be narrowed once a real slot is observed.
      upload_hosts: ["higgsfield.ai"],
      estimate_prefix: "/estimate",
      body_fields: [
        "prompt",
        "image_urls",
        "refs",
        "aspect_ratio",
        "resolution",
        "num_images",
        "quality",
        "style",
        "seed",
        "moderation",
        "preset_id",
        "upscale",
      ],
    },
    videoConfig: {
      base_url: "https://api.higgsfield.ai",
      auth_type: "apikey",
      auth_header: "bearer",
      auth_prefix: "Key",
      format: "higgsfield",
      poll_url: "/requests",
      upload_url: "/files/generate-upload-url",
      upload_hosts: ["higgsfield.ai"],
      estimate_prefix: "/estimate",
      body_fields: [
        "prompt",
        "image_url",
        "image_urls",
        "refs",
        "aspect_ratio",
        "resolution",
        "duration",
        "num_frames",
        "seed",
        "camera_type",
        "shots",
        "style",
        "motion",
      ],
    },
    serviceKinds: ["image", "video"],
  },
  // Token Harbor (https://tokenharbor.ai) is an OpenAI-compatible aggregator:
  // one key reaches every model, ids are bare, and the catalog rotates, so the
  // six ids here are the offline fallback and passthroughModels carries the
  // rest. The reference added its own entry after this port's pinned revision
  // 39e36d3d, which is why the declaration is app-serv's; a later pin bump puts
  // tokenharbor in KEEP_PROVIDERS and this entry yields to the reference's.
  tokenharbor: {
    priority: 120,
    alias: "tokenharbor",
    aliases: ["th", "thh"],
    uiAlias: "tokenharbor",
    category: "apikey",
    authType: "apikey",
    passthroughModels: true,
    display: {
      name: "Token Harbor",
      icon: "anchor",
      color: "#0F766E",
      textIcon: "TH",
      website: "https://tokenharbor.ai",
      notice: {
        text: "OpenAI-compatible aggregator. One API key reaches every model, billed per-token from a prepaid wallet. Model ids are bare (e.g. claude-opus-5.5, gpt-6-astra, deepseek-v4.1-flash:free) and are fetched live from the provider.",
        apiKeyUrl: "https://tokenharbor.ai/dashboard",
      },
    },
    transport: {
      format: "openai",
      baseUrl: "https://tokenharbor.ai/v1/chat/completions",
      validateUrl: "https://tokenharbor.ai/v1/models",
      retry: { 429: 2 },
    },
    models: [
      { id: "claude-opus-5.5", name: "Claude Opus 5.5" },
      { id: "claude-sonnet-5", name: "Claude Sonnet 5" },
      { id: "gpt-6-astra", name: "GPT-6 Astra" },
      { id: "gpt-6-sol", name: "GPT-6 Sol" },
      { id: "deepseek-v4.1-flash:free", name: "DeepSeek V4.1 Flash (Free)" },
      { id: "grok-4.7", name: "Grok 4.7" },
    ],
  },
};

// APP_SERV_MODEL_KINDS narrows a provider's catalog to the model kinds this
// port serves. vertex declares four chat models and four video models, and
// only the video half has a wire this gateway speaks; listing a chat model the
// router can never route would offer a request that always fails. A model that
// declares no kind is a chat model, so a filter naming only "video" drops it,
// which is the intended reading for vertex. A provider absent from the table
// keeps its whole catalog.
const APP_SERV_MODEL_KINDS = {
  vertex: new Set(["video"]),
};

// APP_SERV_OAUTH_CONSENT names the providers whose authorization must ask for
// offline consent: Google returns no refresh token without `access_type=offline`,
// and a login that stores no refresh token dies when the access token expires,
// which the panel then reports as a provider that keeps disconnecting.
//
// The reference states this in its authorize builder rather than in its entry
// data, so there is nothing for this generator to copy: the rule is declared
// here as the port's own knowledge about the vendors it serves, and reaches the
// document as the entry data the flow reads.
const APP_SERV_OAUTH_CONSENT = {
  "antigravity": { access_type: "offline", prompt: "consent" },
  "gemini-cli": { access_type: "offline", prompt: "consent" },
};

// modelsFor applies the per-provider kind filter before the allowlist pass.
function modelsFor(entry) {
  const kinds = APP_SERV_MODEL_KINDS[entry.id];
  if (!kinds || !Array.isArray(entry.models)) return entry.models;
  return entry.models.filter((model) => isPlainObject(model) && kinds.has(model.kind));
}

function mapEntry(entry) {
  const out = {
    id: entry.id,
    priority: entry.priority,
    alias: entry.alias,
    aliases: entry.aliases,
    ui_alias: entry.uiAlias,
    hidden: entry.hidden,
    category: entry.category,
    auth_type: entry.authType ?? entry.transport?.authType,
    auth_modes: entry.authModes,
    auth_hint: entry.authHint,
    has_oauth: entry.hasOAuth,
    no_auth: entry.noAuth ?? entry.transport?.noAuth,
    has_free: entry.hasFree,
    passthrough_models: entry.passthroughModels,
    has_provider_specific_data: entry.hasProviderSpecificData,
    credential_fallback: entry.credentialFallback,
    display: mapDisplay(entry.display),
    transport: mapTransport(entry.transport),
    oauth: mapOAuth(entry),
    models: mapModels(modelsFor(entry)),
    features: isPlainObject(entry.features) ? { ...entry.features } : undefined,
    thinking_config: isPlainObject(entry.thinkingConfig)
      ? { options: entry.thinkingConfig.options, default_mode: entry.thinkingConfig.defaultMode }
      : undefined,
    media: mapMedia(entry),
    // transports is a top-level entry member in the reference (not part of
    // `transport`), and it is what makes a multi-endpoint provider selectable
    // per client wire without translation.
    transports: Array.isArray(entry.transports)
      ? entry.transports.map((endpoint) => mapTransportEndpoint(endpoint))
      : undefined,
    service_kinds: entry.serviceKinds,
    // SystemOne is the native decision-model endpoint. It is carried as its own
    // block because its payload is the provider's vocabulary rather than a chat
    // body, so it is served by the systemone route and never translated.
    systemone: isPlainObject(entry.systemoneConfig)
      ? {
          base_url: entry.systemoneConfig.baseUrl,
          headers: isPlainObject(entry.systemoneConfig.headers)
            ? { ...entry.systemoneConfig.headers }
            : undefined,
        }
      : undefined,
    media_priority: entry.mediaPriority,
    hidden_kinds: entry.hiddenKinds,
  };
  // The app-serv extension replaces whatever the reference stated for the keys
  // it names; every key it sets already exists in `out`, so the emitted order
  // stays the struct's order rather than following the table.
  if (APP_SERV_PROVIDER_EXTENSIONS[entry.id]) {
    Object.assign(out, APP_SERV_PROVIDER_EXTENSIONS[entry.id]);
  }
  for (const key of Object.keys(entry)) {
    if (!PROVIDER_KEYS.has(key) && !MEDIA_KEYS.has(key) && key !== "systemoneConfig") {
      noteDropped("provider", key);
    }
  }
  for (const [key, value] of Object.entries(out)) {
    if (value === undefined || value === null) delete out[key];
  }
  return out;
}

// Sort by priority then id: the reference order is incidental, and the router
// reads priority explicitly. A deterministic order keeps the diff honest.
const providers = [
  ...entries.filter(kept).map(mapEntry),
  // An app-serv entry yields to a reference entry the KEEP set later carries,
  // the same precedence the media extensions use.
  ...Object.entries(APP_SERV_PROVIDER_ENTRIES)
    .filter(([id]) => !kept({ id }))
    .map(([id, entry]) => mapEntry({ id, ...entry })),
].sort((a, b) => (a.priority ?? 9999) - (b.priority ?? 9999) || a.id.localeCompare(b.id));

const droppedProviders = entries.filter((entry) => !kept(entry)).map((entry) => entry.id);

// extendedProviders names the kept providers carrying an app-serv declaration
// the reference does not state (a provider-level extension, a media block, or
// a media field override), so the generated header names the deviations
// instead of leaving a reader to compare two checkouts.
const extendedProviders = providers
  .filter(
    (provider) =>
      APP_SERV_PROVIDER_ENTRIES[provider.id] ||
      APP_SERV_PROVIDER_EXTENSIONS[provider.id] ||
      APP_SERV_MEDIA_EXTENSIONS[provider.id] ||
      APP_SERV_MEDIA_OVERRIDES[provider.id]
  )
  .map((provider) => provider.id);

const lines = [
  "# pannelAI provider registry (SPEC-API-001 §6, §7.4).",
  "#",
  "# Generated by app-serv/tools/registry-gen.mjs from the 9Router reference.",
  "# Do not edit by hand: edit the generator, or the reference, and regenerate.",
  "# Provider set: the owner's KEEP list (2026-09-26), enforced in the generator.",
  ...(extendedProviders.length > 0
    ? [`# App-serv declarations beyond the reference: ${extendedProviders.join(", ")}.`]
    : []),
  `revision: ${scalar(revision())}`,
  "providers:",
];
for (const provider of providers) {
  // Keys are emitted at indent 4 and the dash at indent 2, so the first key
  // sits two columns right of its dash like every following key.
  const nested = [];
  emit(provider, 4, nested);
  const [first, ...rest] = nested;
  lines.push(`  - ${first.trimStart()}`);
  lines.push(...rest);
}
lines.push("");

writeFileSync(outputPath, lines.join("\n"), "utf8");
process.stdout.write(`wrote ${providers.length} providers to ${outputPath}\n`);

// The dropped-provider report keeps the curation visible: the reference carries
// providers this port deliberately does not serve, and a run that hid the list
// would make the owner's set unverifiable from the output alone.
if (droppedProviders.length > 0) {
  process.stdout.write(`\nreference providers outside the KEEP set (${droppedProviders.length}):\n`);
  for (const id of droppedProviders.sort()) process.stdout.write(`  ${id}\n`);
}

// The dropped-key report is the generator's honesty check: the loader decodes
// strictly, so a member the Go struct does not carry cannot reach the YAML, and
// a run that silently left one behind would report "generated from the
// reference" while serving less than the reference declares. Printing the list
// keeps that gap in the open, where a reader can decide whether the field is
// work to do or a deliberate omission.
if (dropped.size > 0) {
  const sorted = [...dropped.entries()].sort((a, b) => a[0].localeCompare(b[0]));
  process.stdout.write(`\nreference members not carried (${dropped.size}):\n`);
  for (const [key, count] of sorted) {
    process.stdout.write(`  ${key}${count > 1 ? ` (x${count})` : ""}\n`);
  }
}