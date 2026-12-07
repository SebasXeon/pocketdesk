# PocketDesk

[![CI](https://github.com/SebasXeon/pocketdesk/actions/workflows/ci.yml/badge.svg)](https://github.com/SebasXeon/pocketdesk/actions/workflows/ci.yml)

A small help desk for WhatsApp, with AI agents and automations.

- **WhatsApp:** Meta Cloud API webhooks in, replies out, contacts, conversations and an agent inbox. Contacts can be identified by phone number or by a business-scoped user ID (BSUID).
- **AI agents:** Claude (default) or any OpenAI-compatible model, with built-in and HTTP tools, human approval for risky tools, guardrails, run logs and handoff to a human.
- **Knowledge base:** snippets the AI searches before answering, by meaning (embeddings) and by keywords.
- **Automations:** rules that react to conversation events or to waiting time, and can run an AI agent.
- **For the team:** saved replies typed with `/`, an AI copilot that drafts, rewrites, translates and summarizes, transcribed voice notes, and sound and browser notifications.

PocketDesk is one Go binary built on [PocketBase](https://pocketbase.io) (SQLite), with a SvelteKit + shadcn-svelte frontend. It runs on a single node.

See [docs/plan.md](docs/plan.md) for the design.

## Status

Early development. Not ready for production.

## Quick start

Requirements to build: Go 1.27.3, Node 24, pnpm 10.33.2.

```sh
make build                                   # builds the UI and ./pocketdesk with it embedded
export PD_ENCRYPTION_KEY=$(openssl rand -hex 32)   # keep it: stored secrets need it
export PD_PUBLIC_URL=https://desk.example.com      # where Meta can reach you
./pocketdesk superuser upsert you@example.com 'a-long-password'   # PocketBase dashboard at /_/
./pocketdesk user add --email you@example.com --name You --role admin   # prompts for a password
./pocketdesk serve --http 0.0.0.0:8090
```

Open the app at `PD_PUBLIC_URL` (or `http://127.0.0.1:8090`) and sign in with the user you added. Data lives in `./pb_data` (`--dir` changes it): back it up together with `PD_ENCRYPTION_KEY`.

There is no public sign-up. Admins add agents and admins in **Settings → Users**, or with `pocketdesk user add`. The PocketBase superuser dashboard at `/_/` is for low-level data access only.

### Configuration

| Variable | Required | Meaning |
|---|---|---|
| `PD_ENCRYPTION_KEY` | yes | 32-byte key (64 hex chars, base64 or raw) that encrypts WhatsApp tokens, AI keys and tool headers. The app refuses to start without it. |
| `PD_PUBLIC_URL` | for WhatsApp | The public base URL, used for the webhook callback URL shown in inbox settings. |
| `PD_TRUSTED_PROXY_HEADERS` | behind a proxy | Header with the client IP set by your reverse proxy, such as `X-Forwarded-For`. Rate limits and logs use it. `none` clears it. |
| `PD_WORKERS` | no | Background job workers (default 4). |
| `PD_SOURCE_URL` | no | Link to this instance's source code, shown in the footer (AGPL). Defaults to the upstream repository; set it if you run a modified version. |
| `PD_WHATSAPP_BASE_URL` | no | Replaces `https://graph.facebook.com`. For tests and local fakes only. |
| `PD_AI_TOOLS_ALLOW_PRIVATE` | no | `1` lets HTTP tools call private and local addresses. Development only: it disables the SSRF guard. |

PocketBase's own flags (`--http`, `--dir`, `--https` …) and settings (SMTP, S3 storage, backups, rate limits) work as usual.

## Connect WhatsApp (Meta Cloud API)

1. In [Meta for Developers](https://developers.facebook.com/), create a **Business** app and add the **WhatsApp** product. Note the **phone number ID** and the **WhatsApp Business Account ID** shown under *WhatsApp → API Setup*.
2. Create a **permanent access token**: in Business Settings, add a *system user*, give it the app and your WhatsApp account, and generate a token with `whatsapp_business_messaging` and `whatsapp_business_management`. (The temporary token from API Setup expires within a day.)
3. Copy the **app secret** from *App settings → Basic*. PocketDesk uses it to check that webhooks come from Meta.
4. In PocketDesk, go to **Settings → WhatsApp inboxes → New inbox** and fill in the phone number ID, the account ID, the access token, the app secret and a verify token (any random string; the page can generate one). Then press **Test credentials**.
5. Register the webhook, either way:
   - press **Subscribe webhook** in the inbox settings, which points your app at the inbox's callback URL; or
   - in Meta, under *WhatsApp → Configuration*, set the callback URL shown in the inbox settings (`PD_PUBLIC_URL/webhooks/whatsapp/<inbox id>`) and the verify token, then subscribe to the **messages** field.

   Meta must reach the callback URL over HTTPS. For local testing use a tunnel, or the simulator below.
6. Press **Sync templates** to load your approved message templates. Customers who have not written in the last 24 hours can only receive templates; the composer offers them when the window is closed.

Contacts who hide their phone number arrive with a BSUID only. PocketDesk keys contacts by every identity it has seen, prefers the phone number when sending, and follows number changes.

## Set up AI

1. **AI → Model providers:** add Anthropic (Claude) with an API key, or an OpenAI-compatible endpoint (OpenAI, OpenRouter, Ollama, vLLM …) with its base URL. Keys are stored encrypted and never shown again.
2. **AI → Agents:** create an agent, pick the provider and model, write its instructions and guardrails, and choose its tools. New agents start in *draft* mode, where replies are written as private notes for a human to send; switch to *replies on its own* when you trust it.
3. **AI → HTTP tools** (optional): let agents call your own APIs, such as an order lookup. Tools can require a human to approve each call from the conversation's AI tab.
4. **AI → Knowledge** (recommended): write snippets with your policies, prices and FAQs. Under *Embeddings*, choose an OpenAI-compatible embedding model (OpenAI `text-embedding-3-small`, Voyage AI, Ollama `nomic-embed-text` or Gemini) so agents find answers by meaning; without one, search matches keywords only. *Search preview* shows what an agent would read for a question. Each agent chooses, under *Knowledge base*, whether it uses the search tool, also gets the best matches automatically, or ignores the knowledge base.
5. **Settings → General:** turn AI on and choose the default agent. The switch stops every run at once.
6. Run an agent by hand from a conversation's **AI** tab, or let a rule run it (next section).
7. **Settings → General → Voice notes** (optional): pick an OpenAI-compatible provider with an `/audio/transcriptions` API (OpenAI `whisper-1` or `gpt-4o-mini-transcribe`, Groq `whisper-large-v3-turbo`). Customers' voice notes are then transcribed, shown in the thread and read by agents. An agent can also see the customer's latest photos: turn on *See the customer's photos* on the agent (the model must accept images).

## Helping your team write

- **Saved replies:** under **Settings → Saved replies**, everyone can keep their own replies and admins can share replies with the team. Type `/` in the composer, or press the speech-bubble button, to insert one. Replies can use `{{contact.name}}`, `{{contact.first_name}}`, `{{contact.phone}}`, `{{agent.name}}` and `{{agent.first_name}}`, and can add tags or set a status after sending.
- **AI copilot:** the ✨ button in the composer suggests a reply from the conversation and the knowledge base, rewrites your draft (friendlier, shorter, more formal, fixed spelling, or your own instruction), translates it, or summarizes the conversation for a teammate. Nothing is sent until you send it, and **Undo AI** brings your draft back. It uses the model under **Settings → General → Copilot**, or the default agent's, and follows the AI switch.
- **Notifications:** PocketDesk plays a sound for new customer messages in your and unassigned conversations, assignments to you and AI handoffs. Turn on browser notifications under **Account** to be alerted while the tab is in the background.

A human reply or **Take over** pauses the AI on that conversation. The AI hands off to a human when it asks to, when it refuses, when it hits a limit, or when something fails. Handed-off conversations appear under **Needs human**. Every run is logged step by step under **AI → Run log**.

## Automations

**Automations → Rules:** each rule has a trigger, optional conditions and a list of actions.

- **Triggers:** a customer message, a new conversation, a reply sent, a status or assignee change, an AI handoff, a customer waiting N minutes for a reply, or no activity for N minutes.
- **Conditions:** message text and type, contact name and phone, inbox, status, assignee, tags, AI paused, needs a human, first message, minutes since the customer wrote. Group them with *all of* / *any of*.
- **Actions:** run an AI agent, assign, set status, add or remove tags, send a reply, add a note, hand off, pause or resume the AI.

A disabled rule, *Let the AI answer new messages*, is included: enable it to have the default agent answer every incoming message until a human takes over. Matched runs are listed under **Automations → Run log**. Rules never trigger themselves, and chains of rules and AI steps stop after three levels.

## Try it without Meta

The simulator signs fake webhooks like Meta does and posts them to a local PocketDesk. Create an inbox with any phone number ID and app secret first.

```sh
go run ./scripts/simulate-webhook -url http://127.0.0.1:8090 -inbox <inbox id> -pnid <phone number id> -secret <app secret> -text "Where is my order?"
go run ./scripts/simulate-webhook ... -scenario demo     # BSUID only, then phone, then a number change
```

Replies need somewhere to go: point `PD_WHATSAPP_BASE_URL` at a fake Graph API, or they fail with Meta's error. Use fake numbers such as `1555000xxxx` only.

## Deploy

CI publishes an image to `ghcr.io/sebasxeon/pocketdesk` on every push to `main`. [docs/deploy.md](docs/deploy.md) explains how to run it on Dokploy (or any Docker host): environment, data volume, domain and HTTPS, first sign-in, backups and updates.

```sh
docker run -d -p 8090:8090 -v pocketdesk-data:/pb_data \
  -e PD_ENCRYPTION_KEY=<your key> -e PD_PUBLIC_URL=https://desk.example.com \
  ghcr.io/sebasxeon/pocketdesk:latest
docker exec -it <container> pocketdesk user add --dir /pb_data --email you@example.com --role admin
```

Generate the key once with `openssl rand -hex 32` and keep it: stored secrets need it. `docker-compose.yml` and `.env.example` set up the same thing with Compose.

## Development

```sh
pnpm -C web install
pnpm -C web build                         # SPA into web/build
go run ./cmd/pocketdesk serve             # API + UI on http://127.0.0.1:8090
pnpm -C web dev                           # optional: Vite dev server on :5173, proxied to :8090
```

Checks:

```sh
go vet ./...
go test -race ./...                       # -race needs a recent C compiler (cgo)
pnpm -C web check
```

Without the `embedui` build tag the binary serves `web/build` from disk, so Go builds and tests work without a frontend build. `make build` embeds it.

## License

PocketDesk is licensed under the GNU Affero General Public License v3.0. See [LICENSE](LICENSE).

If you run a modified PocketDesk as a network service, the AGPL requires you to offer its source to the users of that service. Set `PD_SOURCE_URL` to where they can get it.

## Credits

PocketDesk is derived from [LibreDesk](https://github.com/abhinavxd/libredesk), Copyright the LibreDesk authors, licensed under the AGPL-3.0. Its WhatsApp client and webhook parsing, contact identity handling, automation rule model, AI tool design, AI knowledge base (snippets and in-memory vector search) and frontend theme are adapted from LibreDesk. Files with ported code say so in their header.

PocketDesk is built on [PocketBase](https://github.com/pocketbase/pocketbase) (MIT).
