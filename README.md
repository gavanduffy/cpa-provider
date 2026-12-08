# CPA provider plugins for Mistral Vibe, Command Code Go and OpenExtra

Two native CLIProxyAPI v8 plugins that translate CPA's OpenAI chat-completions requests into the wire format each upstream CLI uses, plus one plugin that exposes OpenAI-compatible extra endpoints (TTS, STT, images).

| Plugin | Provider key | Upstream |
| --- | --- | --- |
| `vibe` | `vibe` | `https://api.mistral.ai/v1/chat/completions` |
| `command` | `command` | `https://api.commandcode.ai/alpha/generate` |
| `openextra` | `openextra` | Any OpenAI-compatible base URL (default `https://api.openai.com`) |

All plugins are built from this directory. No separate GitHub repositories were created, per the workspace instruction.

## Build

```sh
make build
```

The shared libraries land in `build/`:

- `vibe.so` (`.dylib` on macOS, `.dll` on Windows)
- `command.so`
- `openextra.so`

Copy them into CPA's plugin directory and enable the plugin ids in CPA's `config.yaml`:

```yaml
plugins:
  enabled: true
  dir: /path/to/plugins
  configs:
    vibe:
      enabled: true
    command:
      enabled: true
    openextra:
      enabled: true
      claim_speech_models: true # route /v1/audio/speech here; off by default
```

## Authentication

### Vibe

The plugin reproduces the Vibe CLI browser sign-in. CPA's OAuth entry starts `POST {browser_auth_api_base}/vibe/sign-in` with a PKCE challenge, returns the Mistral sign-in URL, polls for completion, and exchanges the one-time token for an API key.

For a headless CPA host, import an existing Mistral API key instead:

```sh
curl -X POST http://127.0.0.1:8317/v0/management/plugins/vibe/accounts \
  -H 'Content-Type: application/json' \
  -d '{"api_key":"...","label":"work"}'
```

An auth file can also be placed in CPA's auth directory:

```json
{"type":"vibe","api_key":"...","label":"work"}
```

### Command Code Go

The plugin sends inference to the Command Code CLI gateway, `POST /alpha/generate`, and imports CLI credentials. The [Go plan page](https://commandcode.ai/docs/plans/go) lists 61 models, which the plugin intersects with the public catalog. The official [Command Code Pi provider](https://github.com/CommandCodeAI/pi-commandcode-provider) states that Go credentials are not authorized for external tools and requires GOAT or higher. The documented Provider API bills usage against credits, which the Go subscription allowance does not cover. This CLI-gateway implementation is unsupported, so its access and billing are not guaranteed.

The OAuth entry opens:

```
https://commandcode.ai/studio/auth/cli?callback=http://localhost:5959/callback&state=...
```

The Studio page posts `{apiKey, state, userId, userName, keyName}` back to a loopback listener on ports 5959 through 5968. The listener must be reachable from the browser. If CPA runs in a container or on a remote host, forward those ports or import the key directly:

```sh
curl -X POST http://127.0.0.1:8317/v0/management/plugins/command/accounts \
  -H 'Content-Type: application/json' \
  -d '{"api_key":"user_...","label":"work"}'
```

An auth file can also be placed in CPA's auth directory:

```json
{"type":"command","api_key":"user_...","user_name":"Euan"}
```

### OpenExtra

OpenAI-compatible providers have no browser sign-in. Import each key with its upstream base URL:

```sh
curl -X POST http://127.0.0.1:8317/v0/management/plugins/openextra/accounts \
  -H 'Content-Type: application/json' \
  -d '{"api_key":"sk-...","base_url":"https://api.openai.com","label":"work"}'
```

An auth file can also be placed in CPA's auth directory:

```json
{"type":"openextra","api_key":"sk-...","base_url":"https://api.openai.com","organization":"org-...","label":"work"}
```

`base_url` is per credential, so one CPA host can mix OpenAI, OpenRouter, Ollama, vLLM or any other OpenAI-compatible upstream under the same provider key. `api_type` selects the API family per credential:

```json
{"type":"openextra","api_type":"azure","api_key":"...","base_url":"https://my-resource.openai.azure.com","label":"azure"}
```

```json
{"type":"openextra","api_type":"mistral","api_key":"...","base_url":"https://api.mistral.ai","label":"mistral"}
```

Azure credentials address deployments by model name (`openextra/my-deployment`); set `speech_model`, `stt_model` and `image_model` to deployment names. Mistral serves chat, transcription (Voxtral) and speech through OpenAI-compatible endpoints; it offers no image generation, so image calls on a Mistral credential fail with `not_supported`.

### OpenExtra adaptors

Each API family is an `Adaptor` ([adaptor.go](</root/.t3/projects/cmd-provider-plugin/openextra/adaptor.go>)): paths, headers, body shapes, model classification, static seeds, the HTTP allowlist and error mapping. The executor, model discovery, management routes and `executor.http_request` all resolve the credential's adaptor and delegate to it, so they never branch on provider names. Adding a provider means implementing the interface and registering it in an `init` function — copy [adaptor_azure.go](</root/.t3/projects/cmd-provider-plugin/openextra/adaptor_azure.go>), which reuses the OpenAI body logic and only overrides paths, auth and deployment validation.

| `api_type` | Upstream | Notes |
| --- | --- | --- |
| `openai` | any OpenAI-compatible REST API | default; chat, images, speech, transcriptions |
| `azure` | Azure OpenAI | deployment-routed paths with `api-version`, `api-key` header |
| `mistral` | Mistral La Plateforme | Voxtral transcription + speech; no image generation |

### OpenExtra endpoint overrides

Servers that mount the OpenAI API under a prefix or rename a route can be reached without a new adaptor. Map logical names to paths in plugin config or per credential (`endpoints`):

```yaml
plugins:
  configs:
    openextra:
      endpoints:
        chat: /openai/deployments/my-deploy/chat/completions
```

Logical names: `chat`, `completions`, `models`, `images`, `images_edits`, `speech`, `transcriptions`, `embeddings`. The credential's map wins over the plugin config; both fall back to the adaptor default. Overrides are validated (must be `/`-rooted paths) and automatically added to the `executor.http_request` allowlist.

## Configuration

### Vibe fields

| Field | Default | Meaning |
| --- | --- | --- |
| `api_base` | `https://api.mistral.ai` | Mistral API origin |
| `allow_api_billing` | `false` | Explicitly allow third-party inference billed against the API allowance |
| `browser_auth_api_base` | `https://console.mistral.ai/api` | Sign-in and key-exchange origin |
| `browser_base_url` | `https://console.mistral.ai` | Browser sign-in page origin |
| `client_version` | `3.2.0` | Vibe release in the User-Agent |
| `max_tokens` | `32000` | Output budget when the client names none |
| `temperature` | `1.0` | Sampling temperature when the client names none |
| `max_concurrency` | `3` | Simultaneous requests per credential |

### Mistral billing

As of December 1, 2026, Mistral separates the included Vibe and Studio allowance from the API allowance, and classifies third-party tools under API usage. CPA sends Vibe inference directly to Mistral's public chat-completions API, so those requests use the API allowance. A Vibe sign-in key and Vibe User-Agent do not make requests sent by CPA eligible for the Vibe CLI allowance.

Inference is disabled by default to avoid unexpected API charges. Set `vibe_billing: true` in the Vibe plugin configuration to enable API-billed inference through CPA. For a third-party client that should run the official Vibe agent, Mistral documents vibe-acp for ACP-compatible clients. That uses a different integration from this CPA provider.

### Command Code fields

| Field | Default | Meaning |
| --- | --- | --- |
| `api_base` | `https://api.commandcode.ai` | Gateway origin |
| `studio_base` | `https://commandcode.ai` | Authorization page origin |
| `client_version` | `1.31.0` | `x-command-code-version` value |
| `max_tokens` | `64000` | Output budget when the client names none |
| `max_concurrency` | `3` | Simultaneous requests per credential |
| `working_dir` | plugin process cwd | Workspace in the CLI envelope |
| `project_slug` | derived from `working_dir` | `x-project-slug` value |
| `permission_mode` | `standard` | `standard`, `auto-accept`, `plan` |
| `mode` | empty | Optional CLI `mode` field |
| `collect_git` | `true` | Include branch and commit context |
| `memory_file` | empty | Optional text sent as the envelope's `memory` |

### OpenExtra fields

| Field | Default | Meaning |
| --- | --- | --- |
| `api_base` | `https://api.openai.com` | Default API origin; each credential may override it with `base_url` |
| `api_type` | `openai` | Default API family (`openai`, `azure`, `mistral`); each credential may override it with `api_type` |
| `endpoints` | empty | Upstream path overrides by logical name; each credential may override them per account (see below) |
| `organization` | empty | Optional `OpenAI-Organization` header |
| `project` | empty | Optional `OpenAI-Project` header |
| `speech_model` | `tts-1` | Upstream TTS model (CPA normalizes speech requests to xAI names, so the real model comes from here) |
| `stt_model` | `whisper-1` | Default upstream transcription model when the caller names none |
| `image_model` | `gpt-image-1` | Default upstream image model when the caller names none |
| `claim_speech_models` | `false` | Register `tts-1`/`tts-1-hd`/`gpt-4o-mini-tts`/`grok-tts` so `/v1/audio/speech` routes here |
| `max_concurrency` | `3` | Simultaneous requests per credential |

### OpenExtra endpoints

Routed natively through CPA where the host supports it:

- Chat: `/v1/chat/completions` with an `openextra/<model>` name, streaming included.
- Images: `/v1/images/generations` (and JSON `edits`) with an `openextra/<image-model>` name. The plugin registers image models with the registry type CPA's image routes require.
- Speech: `/v1/audio/speech` and `/v1/tts`, but only with `claim_speech_models: true`. CPA's speech route only accepts the generic speech names and normalizes them to xAI names, so the plugin reverse-maps Grok voices back to OpenAI voices and sends the configured `speech_model` upstream. Keep it off when another provider (for example xAI) already serves those names.
- Transcriptions: CPA v8.0.62 exposes no `/v1/audio/transcriptions` route, so classic STT is served through the direct management routes below (and through `executor.http_request` if a future host route delegates to it).

Direct management routes (same credential store, OpenAI-shaped bodies):

- `POST /plugins/openextra/audio/speech` — `{"input","voice","model","response_format","speed"}` returns audio bytes.
- `POST /plugins/openextra/audio/transcriptions` — multipart `file` (+ optional `model`) returns the upstream JSON verdict.
- `POST /plugins/openextra/images/generations` — `{"prompt",...}` returns the upstream JSON document.

Each accepts an optional `"credential"` selector (auth id, label or file name); it is only required when several OpenExtra credentials exist. Speech streaming is not supported: send `stream:false` (OpenAI TTS returns a single audio blob). Chat and image streaming are relayed; when an upstream ignores `stream:true` on an image call and answers with plain JSON, the plugin frames it as a single SSE event so the stream still terminates cleanly.

## Wire fidelity

### Vibe

The request mirrors the Vibe harness adapter:

- `POST {api_base}/v1/chat/completions`
- `Authorization: Bearer <key>`, `Content-Type: application/json`
- `Accept: application/json` for non-streaming and `text/event-stream` for streaming
- `User-Agent: mistral-client-python/Mistral-Vibe/<client_version>`
- `model`, `messages`, `temperature`, optional `top_p`, `max_tokens`, `metadata`, `tools`, `parallel_tool_calls`, `reasoning_effort`, `stream`
- user content is a string or a text and `image_url` array
- assistant reasoning is replayed as `{type:"thinking",thinking:[{type:"text",text}]}`
- tool results use `role: "tool"` with `tool_call_id` and `name`
- OpenAI tool definitions are nested as `{type:"function",function:{name,description,parameters}}`

Streaming and non-streaming responses are normalized into OpenAI chunks and completions, including reasoning content, tool calls, finish reasons and usage.

### Command Code Go

The request mirrors the bundled `command-code` CLI:

- `POST {api_base}/alpha/generate`
- `Content-Type: application/json`
- `User-Agent: cli`
- `x-command-code-version: <client_version>`
- `x-cli-environment: production`
- `x-project-slug: <slug>`
- `x-taste-learning: false`
- `x-session-id: sess_<16 hex>`, stable per conversation
- `Authorization: Bearer <key>`
- envelope `config` carries `workingDir`, `date`, `environment`, `structure`, `isGitRepo`, `currentBranch`, `mainBranch`, `gitStatus`, `recentCommits`
- `memory: null`, `taste: null`, `skills: null`
- `permissionMode` is `standard`, `auto-accept` or `plan`
- optional `threadId` when the client supplies a UUID and optional `mode`
- `params` carries `model`, `messages`, `tools`, `system`, `max_tokens`, `stream: true`, optional `temperature`, `top_p`, `reasoning_effort`
- user content is always an array of `{type:"text"}` and `{type:"image",image,mimeType}` parts
- assistant content is an array of `text`, `reasoning` and `tool-call` parts
- tool results are `{type:"tool-result",toolCallId,toolName,output:{type:"text",value}}`
- tools are `{name,description,input_schema}` with no extra `type` field

The gateway's line-delimited JSON events are translated into OpenAI chunks, including `text-delta`, `reasoning-delta`, `tool-call`, `tool-input-*` and `finish-step` usage.

## Behaviour notes

- Model discovery reads the live catalogs. The Vibe plugin falls back to the catalogue the Vibe client ships, and the Command Code plugin falls back to a small Go-plan list.
- Command Code model IDs keep their provider slash, for example `deepseek/deepseek-v4-pro`. Only `commandcode-go/`, `cmdgo/` and `commandcode/` routing prefixes are removed.
- Command Code image parts use the CLI's `{type:"image",image,mimeType}` shape. The gateway decides whether the selected model accepts them.
- Vibe tool-result images are flattened to text because CPA's OpenAI tool messages carry text content.
- Login flow state lives in memory. If CPA restarts during a browser flow, start the login again.
- None of the upstreams exposes a stable public token-count endpoint for these credentials, so `count_tokens` reports `not_supported` everywhere.
- Vibe and Command Code register quota providers. Vibe reports its plan and available Vibe and API budgets with reset times. It keeps budget data when the Vibe identity endpoint rejects the imported key. Command Code reports credit balances, 5-hour and weekly windows, and billing-period reset information from its CLI billing endpoints. OpenExtra registers no quota provider: generic OpenAI-compatible upstreams expose no standard quota endpoint.

## Tests

```sh
make test
make vet
```

The tests cover request-envelope shapes, header fingerprints, streaming parsers, model filtering, auth parsing and plugin registration. OpenExtra adds speech reshape (Grok voice reverse-mapping), image endpoint selection, multipart model restamping, model classification, executor dispatch and the management media routes.

## Releases

`make package` builds Linux x86-64 store archives in `dist/`:

- `vibe_0.2.4_linux_amd64.zip`
- `command_0.2.4_linux_amd64.zip`
- `openextra_0.2.0_linux_amd64.zip`
- `checksums.txt`

The registry lists all three plugins for GitHub-release installation. Each archive contains only its plugin shared library at the zip root. The release packaging script produces Linux x86-64 artifacts only.
