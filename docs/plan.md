# PocketDesk v1 plan

> This file is copied to `docs/plan.md` in the repo as the first step after approval.

## Context

The user's LibreDesk PR for WhatsApp BSUID support (abhinavxd/libredesk#864) probably won't land in time, so they want their own smaller help desk. **PocketDesk** keeps only two things from LibreDesk:

1. **WhatsApp messaging.** Meta Cloud API webhooks come in, replies go out, with contacts, conversations and an agent inbox.
2. **Automations with AI agents.** Agents, tools, and rules or triggers that run them on conversations.

Decisions the user made during planning:

- **Backend:** Go on **PocketBase v0.40.6, used as a Go framework**. SQLite replaces Postgres, and there is no Redis.
- **LLM providers:** the Claude API (default) and an OpenAI-compatible adapter, both behind one Go interface.
- **Sign-in:** agents and admins sign in to the inbox. PocketBase superusers keep the `/_/` dashboard.
- **pnpm:** pin 10.33.2, the version installed here.
- **Frontend:** SvelteKit with shadcn-svelte.

Repo: `C:\Users\Sebas\Documents\Dev\pocketdesk` (empty, branch `main`). LibreDesk at `C:\Users\Sebas\Documents\Dev\libredesk` is read only, and its `fix/whatsapp-bsuid` branch is the source.

## License (AGPL-3.0)

PocketDesk ports LibreDesk code, so:

- the repo is **AGPL-3.0**, with LibreDesk's `LICENSE` text copied verbatim;
- the README has a "Credits" section: "PocketDesk is derived from LibreDesk (https://github.com/abhinavxd/libredesk), Copyright the LibreDesk authors, licensed AGPL-3.0";
- every ported file starts with `// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.` followed by `// SPDX-License-Identifier: AGPL-3.0-or-later`. LibreDesk has no per-file headers except the listmonk ones, and we port no listmonk code;
- for AGPL §13, the app footer and "About" link to the source repo.

## Architecture

One binary, `pocketdesk`, serves everything:

- the **PocketBase REST and realtime (SSE) API** at `/api/`;
- custom routes at `/api/pd/...`;
- the **WhatsApp webhook** at `/webhooks/whatsapp/{inboxId}`;
- the **superuser dashboard** at `/_/`;
- the **SvelteKit SPA**, built with `adapter-static` and a fallback and embedded with `go:embed`, at `/`.

Data lives in `pb_data/` (SQLite plus uploaded files). S3 storage is available through PocketBase settings.

```
cmd/pocketdesk/main.go        PocketBase app: register migrations, hooks, routes, cron, workers
internal/whatsapp/            PORT of libredesk internal/whatsapp: types, webhook parse, VerifySignature, IsBSUID, Client (to→recipient), media
internal/crypto/              PORT of libredesk internal/crypto (AES-256-GCM "enc:" prefix)
internal/jobs/                durable job queue on a SQLite table (replaces Redis Streams + in-memory queues)
internal/keyedlock/           PORT of the refcounted per-key mutex from cmd/whatsapp_ingester.go
internal/ingest/              webhook → job → contact/conversation/message; identity + number-change logic (PORT of cmd/whatsapp_webhook.go)
internal/outbound/            outbound send worker, 24h window, read receipts, status updates
internal/store/               typed helpers over PocketBase records (contacts, identities, conversations, messages)
internal/llm/                 Provider interface + anthropic/ + openaicompat/ adapters
internal/agents/              runtime loop, tool registry, built-in tools, HTTP tools, guardrails, handoff, run logs
internal/automation/          rule model, evaluator, event dispatch, time triggers
internal/api/                 custom /api/pd routes (send reply, take over, approve tool call, test inbox, run agent)
migrations/                   Go migrations (PocketBase migrate API)
web/                          SvelteKit app (pnpm), built into web/build and embedded
```

Every slow operation runs as a job: webhook payload processing, outbound sends, automation evaluation and AI runs. The `jobs` table holds `kind`, `payload`, `status` (pending/running/done/dead/dropped), `attempts`, `run_after`, `locked_until`, `last_error` and `dedupe_key`.

- **Claiming:** a worker pool started on `OnServe` claims jobs with `UPDATE … RETURNING`.
- **Retries:** backoff, then `dead` after N attempts.
- **Crashes:** a stale `locked_until` makes the job reclaimable.
- **What this fixes in LibreDesk:** its in-memory queues drop work when they are full, and its webhook queue needs Redis.
- **Scope:** one node. SQLite makes that the natural limit, and the README says so.

## Borrow from LibreDesk / drop

**Borrow:**

- `internal/whatsapp` nearly verbatim, with its tests;
- the identity model, contact upsert, phone-first outbound, the `user_changed_number` / `user_changed_user_id` logic and the keyed locks;
- the monotonic status ranks;
- media download host allow-list and size cap;
- encryption of inbox secrets and masked-secret merge on update;
- the automation rule JSON shape (groups / any-all / field-operator-value / actions) and the operator set;
- the AI tool shape (`ai_tools`: name, description, method, url, headers, JSON-schema params, requires_approval);
- handoff semantics, SSRF guard for HTTP tools (`abhinavxd/ssrfguard`), webhook HMAC;
- frontend UX: three-pane inbox, collapsed composer, reply / private note tabs, contact side panel, theme tokens, Geist font.

**Drop:** email/IMAP, livechat widget, help center, SLA, CSAT, teams, roles and permission strings (replaced by admin/agent), macros, views, reports, OIDC, business hours, the Redis/fastglue/koanf/stuffbin/sqlx/goyesql stack (PocketBase replaces it), copilot, embeddings/RAG, i18n (English only, strings kept in one place).

**Improve on LibreDesk's known risks:**

- a **unique** `(inbox, wa_message_id)` index for dedupe, instead of relying on the lock alone;
- status updates **scoped by inbox**;
- identity changes take the exclusive side of an RWMutex that normal ingestion holds shared, so they also serialize against messages;
- AI approvals are persisted in the database, not an in-memory map;
- AI runs are fully logged.

## Data model (PocketBase collections, created by Go migrations)

| Collection | Key fields |
|---|---|
| `users` (auth) | name, email, password, `role` (admin/agent), avatar, `available` |
| `inboxes` | name, enabled, phone_number_id, waba_id, api_version, `access_token`/`app_secret`/`verify_token` (encrypted, **hidden** fields, admin-only rules) |
| `contacts` | name, phone (never a BSUID), email, notes, `blocked` |
| `contact_identities` | contact→, channel (`whatsapp`), identifier. **UNIQUE(channel, identifier)**, index(contact) |
| `conversations` | contact→, inbox→, status (open/pending/resolved), assignee→users, `ai_agent`→, `ai_paused`, `needs_human`, tags (json), last_inbound_at, last_message_at, last_message_preview, unread_count |
| `messages` | conversation→, direction (in/out/note/activity), sender_type (contact/user/ai/system), sender_user→, sender_ai→, kind (text/image/audio/video/document/sticker/location/interactive/template/unsupported), body, attachments (file), wa_message_id, reply_to_wa_id, status (pending/sent/delivered/read/failed), error, meta (json). **UNIQUE(inbox, wa_message_id)** where set |
| `wa_templates` | inbox→, name, language, status, components (json). Synced from Meta |
| `jobs` | described in Architecture |
| `ai_providers` | name, kind (anthropic/openai_compat), base_url, `api_key` (encrypted, hidden) |
| `ai_agents` | name, enabled, provider→, model, effort, instructions, guardrails, builtin_tools (json list), tools→ai_tools (multi), mode (`auto_reply` / `draft`), max_steps, max_replies_per_run, max_ai_turns, handoff_assignee→users |
| `ai_tools` | name, description, method, url, headers (encrypted), params_schema (json), requires_approval, timeout_ms, enabled |
| `ai_runs` | agent→, conversation→, trigger (rule→ / manual / event), status (running/awaiting_approval/completed/handed_off/failed/refused), model, stop_reason, input/output/cache_read/cache_write tokens, error, started_at, finished_at |
| `ai_run_steps` | run→, seq, kind (llm_call/tool_call/tool_result/approval/handoff/note), name, input (json), output (json), is_error, duration_ms, tokens |
| `automation_rules` | name, enabled, trigger (event), conditions (json), actions (json), mode (all/first_match), position |
| `automation_runs` | rule→, conversation→, event, matched, actions_result (json), error |
| `settings_pd` | single row: ai_enabled (global kill switch), default_ai_agent |

**Access rules:** agents can list and view conversations, messages and contacts while authenticated. They write through `/api/pd` routes, so side effects (sends, events) go through Go. Admins manage inboxes, AI and automations. Secrets never leave the server: they are hidden fields, and the masked value `••••` keeps the stored secret on update.

## WhatsApp flow

**Inbound**

1. `GET /webhooks/whatsapp/{inboxId}` performs the verify-token handshake.
2. `POST` to the same path:
   1. Read the raw body and check `X-Hub-Signature-256` against the inbox `app_secret`. If it fails, return 403.
   2. Insert a `whatsapp_payload` job with the raw body and return 200.
   3. If the insert fails, return 503 so Meta retries.
3. The job worker processes the payload:
   - It parses the payload (`ParsePayload`, `ExtractMessages`, `ExtractStatuses`).
   - **Malformed or unusable entries are dropped permanently**, logged, and the job is marked done. That covers undecodable JSON, a message with no id, no sender identity, unknown or ignored types (reaction / ephemeral / request_welcome), an unroutable inbox and a blocked contact.
   - Only transient errors (database, media 5xx/429) retry.
4. For each message, `ingest.Message`:
   1. **Shared** side of the identity RWMutex, then the per-sender lock (BSUID if present, else phone).
   2. Dedupe on `(inbox, wa_message_id)`.
   3. **Resolve the contact by any identity**: `[phone, BSUID]`, phone first.
   4. Create the contact if none is found, and link the identities it lacks. A phone that arrives later is linked and set as `contacts.phone`, never a BSUID.
   5. If the phone and the BSUID belong to different contacts, log a warning and use the phone's contact.
   6. Upgrade the placeholder name.
   7. Find or create the open conversation (lock keyed by `contact:inbox`).
   8. Store the message and media (download with host allow-list and cap) and advance `last_inbound_at`.
   9. Emit a `message.incoming` event (and `conversation.created` for a new conversation) to automations.
5. **System events** `user_changed_number` / `user_changed_user_id` run under the **exclusive global identity lock**. The port of `applyWhatsAppSystemEvent`:
   1. Resolve the contact by the **old** identifiers, phone first.
   2. Only if none resolves, try the new ones (redelivery).
   3. Rename old→new in place, or link the new identifier if the old one is unknown.
   4. **If a message from the new identifier already linked it to the same contact, delete the retired identifier.**
   5. If another contact owns it, warn and skip.
   6. Every step is idempotent.
6. **Statuses** (sent/delivered/read/failed) use monotonic ranks, and failure is sticky. They match on `(inbox, wa_message_id)`. If the message is unknown and the event is more than 30 minutes old, it is dropped; otherwise it retries.

**Outbound**

1. A reply from an agent, automation or AI inserts a `messages` row with `status=pending` and an `outbound_send` job.
2. The worker resolves the target with the identity query that **prefers the phone** (`ORDER BY identifier GLOB '[A-Z][A-Z].*'`).
3. The client sends a BSUID in the **`recipient`** field instead of `to`.
4. Free-form messages are blocked outside the 24-hour window (`last_inbound_at`) with a clear error. Templates work outside the window: basic support syncs the approved templates and sends one with body params.
5. 429 and 5xx retry; other errors mark the message failed with Meta's message.
6. Incoming messages are marked read when an agent opens the conversation.

**Inbox setup UI:** fields for phone_number_id, waba_id, token, app secret and verify token. It shows the callback URL with a copy button, and has "Test credentials" (port of `ValidateCredentials`) and "Subscribe webhook".

## Agents and tools

**Provider interface** (`internal/llm`):

```go
type Provider interface {
    Complete(ctx context.Context, req Request) (*Response, error)
}
// Request{Model, System, Messages []Message, Tools []ToolDef, MaxTokens, Effort}
// Message{Role, Blocks []Block}  Block = text | tool_use{ID,Name,Input} | tool_result{ToolUseID,Content,IsError} | opaque (provider-native, e.g. thinking)
// Response{Blocks, StopReason (end_turn|tool_use|max_tokens|refusal|other), Usage{Input,Output,CacheRead,CacheWrite}, Raw json}
```

**Anthropic adapter** (`github.com/anthropics/anthropic-sdk-go/v2`):

- **Models:** a selector offers `claude-opus-5-5` (default), `claude-sonnet-5-5` and `claude-haiku-5-5`, plus a free-text model id.
- **Thinking and effort:** adaptive thinking, which cannot be disabled on Opus 5.5. Effort goes in `output_config.effort`; the agent setting defaults to `medium`, the model's own default.
- **Tools:** `tool_choice` is always `auto`, because forced choice returns 400 on Opus/Sonnet 5.5. Tools are `strict: true`.
- **Prompt caching:** `cache_control` on the stable prefix (tools + system prompt). The volatile conversation goes after it.
- **Response content:** the full `response.content`, thinking blocks included, is passed back unchanged within a run.
- **Refusals:** server-side `fallbacks: "default"` (beta `server-side-fallback-2026-07-01`), on by default and turned off per provider. A `refusal` stop reason still leads to handoff.
- **Requests:** streaming when `max_tokens` is large; the SDK's own retries.

**OpenAI-compatible adapter** (`github.com/openai/openai-go/v3`, chat completions, configurable `base_url`) maps function calls to the same blocks. It covers OpenAI, OpenRouter, Ollama and vLLM.

**Runtime (manual loop, not the SDK Tool Runner).** We need per-step logs, approvals, handoff interception and provider neutrality. `agents.Run(ctx, agentID, conversationID, trigger)`:

1. **Set up the run:**
   - Refuse if global AI is off, the conversation has `ai_paused`, or another run is active for this conversation. A per-conversation `dedupe_key` coalesces events that arrive during a run into one follow-up run.
   - Build the system prompt from workspace and agent instructions plus the guardrails block, with the tool definitions.
   - Wrap the transcript (last N messages, customer text marked as untrusted data) and contact facts.
2. **Loop, up to `max_steps`** (default 8), within a per-run timeout (90s):
   1. Call `Complete` and log an `llm_call` step with its tokens.
   2. If the stop reason is `tool_use`, validate each input against its schema and execute it (parallel calls run, and all results return in one message). Log `tool_call` and `tool_result` steps.
   3. If the stop reason is `end_turn`, finish.
   4. If it is `max_tokens`, `refusal` or an error, **hand off**.
3. **Approvals:** a tool with `requires_approval` pauses the run as `awaiting_approval`. The pending call is persisted in `ai_run_steps`. An agent approves or declines in the conversation panel (`POST /api/pd/ai/runs/{id}/approve|decline`), and the run resumes as a job.

**Tool registry.** The `Tool` interface has `Name`, `Description`, `Schema`, `Kind` (read/write/terminal) and `Execute(ctx, RunCtx, json.RawMessage)`. `RunCtx` is scoped to the one conversation and contact; no tool can reach other contacts.

Built-in tools:

| Tool | What it does |
|---|---|
| `send_reply` | Sends WhatsApp text. Enforces the 24h window, `max_replies_per_run` and a length cap. In `draft` mode it writes a suggested reply instead. |
| `add_private_note` | Adds a private note. |
| `handoff_to_human(reason, summary)` | Terminal; see Human handoff. |
| `resolve_conversation` | Terminal. |
| `set_status` | Sets the conversation status. |
| `add_tags` / `remove_tags` | Edits tags. |
| `get_contact` / `update_contact` | Reads or edits name, email and notes. |
| `get_conversation_history(before, limit)` | Reads older messages. |
| `list_previous_conversations` | Lists the contact's earlier conversations. |

Admin-defined **HTTP tools** send their arguments as JSON body or query, with encrypted headers, through the SSRF-guarded transport. They have a timeout, and the response is truncated to 16 KB.

**Guardrails:**

- a per-agent tool allow-list;
- free-text guardrails in the prompt;
- hard caps: steps, replies per run, AI turns per conversation (reaching it means handoff), per-run timeout, token budget;
- the 24h window;
- customer content treated as data;
- approval gates on write tools;
- the global kill switch plus `ai_paused` per conversation;
- **a human reply or "Take over" pauses the AI on that conversation automatically.**

**Human handoff** (tool, cap, refusal or error):

1. Set `ai_paused` and `needs_human`, with status `open`.
2. Assign `handoff_assignee`, or leave the conversation unassigned.
3. Post a private note with the reason and summary.
4. Record a `handoff` step.
5. The realtime update puts it in the "Needs human" inbox view.

**Run logs:** `ai_runs` and `ai_run_steps` appear in a conversation's "AI" tab and on the `/ai/runs/[id]` timeline (model, tokens, cache hits, tool I/O, errors).

## Automation rules

- **Triggers (events):** `conversation.created`, `message.incoming`, `message.outgoing`, `conversation.status_changed`, `conversation.assigned`, `ai.handoff`, plus **time triggers**: a PocketBase cron job every minute checks "no agent reply for N minutes" and "idle N hours".
- **Conditions:** the LibreDesk shape `{groups:[{logic:"all|any", rules:[{field,op,value}]}], groups_logic}`.
  - Fields: message text, message kind, contact name / phone / has_phone, inbox, status, assignee, tags, ai_paused, needs_human, is_first_message, minutes_since_last_inbound.
  - Operators: equals, not_equals, contains, not_contains, starts_with, set, not_set, gt, lt, in.
- **Actions:** `run_ai_agent(agent)`, `assign(user|unassign)`, `set_status`, `add_tags`, `remove_tags`, `send_reply(text)`, `add_note(text)`, `handoff`, `pause_ai` / `resume_ai`.
- **Engine:**
  - Rules are cached and reloaded on record change. Events become `automation_eval` jobs, which are durable.
  - `mode` is `all` or `first_match`, in `position` order.
  - Loop prevention is borrowed from LibreDesk: an event carries its actor and depth, and events caused by automations or AI stop at depth 1.
  - Every evaluation is written to `automation_runs`.
- **Default rule** (seeded, disabled): "On incoming message, if not ai_paused, run the default AI agent."

## Frontend (SvelteKit 2 + Svelte 5 + Tailwind v4 + shadcn-svelte)

**Stack:**

- `pocketbase` JS SDK for auth, CRUD and realtime subscriptions (this replaces LibreDesk's websocket hub);
- `lucide-svelte`, `svelte-sonner`, `mode-watcher` (dark mode), `paneforge` (Resizable), `sveltekit-superforms` with zod;
- LibreDesk theme tokens (`main.scss`, green primary, `canvas`/`private` tokens) and the Geist font.

**Routes:**

- `/login`
- `/inbox/[view]`, where view is mine / unassigned / needs-human / ai / all / resolved, and `/inbox/[view]/[conversationId]`:
  - a resizable three-pane layout (list | thread + composer | contact and AI panel);
  - on mobile, list and detail switch.
  - The composer has Reply and Private-note tabs, attachments, a 24h window banner with a template picker, and "Take over / Resume AI".
  - The AI panel shows runs, steps and approve/decline for pending tool calls.
- `/contacts`, `/contacts/[id]`: identities (phone + BSUID) and conversations.
- `/settings/inboxes` (+ new and `[id]`), `/settings/users` (admin), `/settings/general` (AI kill switch).
- `/ai/providers`, `/ai/agents` (+ `[id]`), `/ai/tools` (+ `[id]`), `/ai/runs` (+ `[id]`)
- `/automations` (+ `[id]`): the rule builder (field/operator/value rows, any/all, actions list).
- `/account`

**Tooling:** pnpm 10.33.2 (`packageManager`), Node 24. Vite's dev proxy points `/api`, `/_` and `/webhooks` at `127.0.0.1:8090`.

## Auth (minimal)

- PocketBase password auth on the `users` collection, with `role` set to admin or agent. Agents cannot read secrets or admin collections.
- No self sign-up. Only an admin, or a superuser in `/_/`, creates users.
- First run: `pocketdesk superuser upsert EMAIL PASS` (PocketBase built-in) for the dashboard, plus `pocketdesk user add --email … --role admin`, which prompts for the password.
- PocketBase rate limits are turned on for auth routes.

**Config:**

- `PD_ENCRYPTION_KEY` (32 bytes) is required. The app refuses to start without it.
- `PD_PUBLIC_URL` is used for callback URLs.
- PocketBase's `--http` and `--dir` flags apply.
- `.env` and `pb_data/` are gitignored.

## Testing

- **Go:** `go vet ./...` and `go test -race ./...`.
  - Port LibreDesk's `internal/whatsapp` webhook and client tests (BSUID parse, `IsBSUID`, `SendToBSUIDUsesRecipient`, signature, media cap, host allow-list).
  - Ingestion tests on a PocketBase test app (`tests.NewTestApp` with a temp dir and migrations applied), porting `TestIngestWhatsAppMessageBSUIDContact` scenario by scenario:
    - BSUID-only then phone links to one contact;
    - change_user_id;
    - change_number applied twice is idempotent;
    - an early new number retires the old one;
    - a new number owned by someone else is left alone;
    - malformed entries are dropped.
  - Also: lock and job-queue tests with `-race`, status ranks, window checks.
  - Agent runtime with a **scripted fake Provider**: tool loop, approvals, caps → handoff, refusal → handoff, human reply pauses the AI.
  - Anthropic and OpenAI adapters against `httptest` servers that assert the request JSON (tool_choice auto, cache_control, fallbacks, recipient).
  - Automation evaluator table tests. API route tests via `tests.ApiScenario` (rules and roles).
- **Frontend:** `pnpm check` (svelte-check), plus vitest for rule-builder and formatting utilities.
- **Manual end to end:** `scripts/simulate-webhook` (Go) signs synthetic payloads (fake numbers such as `15550001111` and `CO.TEST…`) and posts them to the local server.
- **Data:** no real tokens or customer data in fixtures.

## Milestones (each ends green on vet + test -race + svelte-check, then a local commit)

| | Milestone | Content |
|---|---|---|
| **M0** | Scaffold | `go.mod` (`go 1.27`, `toolchain go1.27.3`), PocketBase app, `LICENSE` (AGPL), README with credits, `.gitignore`, `docs/plan.md`, SvelteKit + shadcn-svelte skeleton embedded in the binary, Makefile targets (`dev`, `build`, `test`, `check`) |
| **M1** | Data and auth | Migrations for all collections, rules, crypto, `users` roles, `user add` command, jobs queue + workers |
| **M2** | WhatsApp in | Port `internal/whatsapp`; webhook verify/receive; ingestion, identities, number-change events, statuses, media; drop-vs-retry |
| **M3** | WhatsApp out | Send route, outbound worker, phone-first / recipient, 24h window, read receipts, template sync + send, inbox test/subscribe |
| **M4** | Inbox UI | Login, three-pane inbox with realtime, composer, contact panel, contacts pages, inbox and user settings |
| **M5** | AI agents | `llm` interface + Anthropic + OpenAI-compatible adapters, tool registry, built-ins + HTTP tools, runtime, approvals, handoff, run logs; AI admin pages and conversation AI panel |
| **M6** | Automations | Engine, event dispatch, cron time triggers, `run_ai_agent`, rule builder UI, automation run log |
| **M7** | Hardening | Simulator script, end-to-end smoke, README setup guide (Meta app setup, env vars), Dockerfile (optional) |

## Verification

1. `go vet ./...`, `go test -race ./...` and `pnpm -C web check` all pass.
2. `make dev`, then create a superuser and an admin user, sign in at `/`, and create a WhatsApp inbox with fake credentials.
3. `go run ./scripts/simulate-webhook` sends a BSUID-only message, then the same user with a phone, then `user_changed_number`. Check in the UI that there is one contact with the right identities and one conversation.
4. Reply from the UI against an `httptest` / mock Meta base URL (`PD_WHATSAPP_BASE_URL`). Check that the phone is used in `to`, or `recipient` for a BSUID-only contact.
5. Configure a provider. A real Claude key is supplied by the user via env; it is never committed. Enable the default rule, send an inbound message, and check the run, steps, reply and handoff in the AI panel.

## Outward-facing steps (ask first)

There will be no GitHub repo creation, no push and nothing else external until the user names the repo, says whether it is public or private, and approves. All work stays as local commits on `main`. A CI workflow file may be written but is not pushed.
