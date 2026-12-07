# PocketDesk roadmap (after v1)

v1 is in production: WhatsApp in and out, the agent inbox, AI agents with tools, approvals and handoff, automations, CI and Dokploy. This document proposes what comes next, compared against LibreDesk and other help desks.

## What similar products offer

| Product | Notable features PocketDesk lacks |
|---|---|
| **LibreDesk** (our upstream) | AI knowledge base ("snippets") with embeddings, help-center articles as AI knowledge, FAQ mining from resolved chats, tag suggestions by embeddings, macros, SLA, CSAT, business hours, teams, custom attributes, saved views, reports, activity log, outgoing webhooks, global search |
| **Chatwoot** (Captain) | Several assistants per inbox, documents as knowledge, learns from past chats, FAQ suggestions, an agent copilot (draft, rewrite, summarize), custom tools, canned responses |
| **respond.io** | Scheduled WhatsApp broadcasts with delivery stats, visual workflows (branch, ask a question, wait, assign), AI agents with files and websites as knowledge on a re-sync schedule, AI-to-AI routing |
| **Intercom Fin** | Content (articles, PDFs, web pages, synced sources) scoped by audience, "Guidance" (policies in plain language), "Procedures" (multi-step playbooks), simulations, content suggestions from conversations Fin couldn't resolve |
| **WhatsApp Cloud API** | Interactive buttons and lists, reactions, typing indicator, Flows (forms inside WhatsApp), catalog and product messages, ad-referral data on click-to-WhatsApp chats |

The pattern: in 2026 a help desk wins on **AI that answers from your own knowledge** and **tools that make humans fast**. On WhatsApp specifically, it also wins on **outbound** (templates, broadcasts) and **interactive messages**.

## Phase 1: Knowledge base and RAG (first)

The AI's answers currently come only from the agent's instructions and its tools. This phase gives it a searchable knowledge base.

### What admins get

- **AI → Knowledge:** items of these kinds:
  - **Snippet:** a title plus Markdown, the LibreDesk equivalent; for policies, FAQs and prices.
  - **File:** PDF, DOCX, TXT or MD, uploaded with its text extracted.
  - **Web page / site:** one URL or a sitemap, re-crawled on a schedule.
- **Per-item controls:** enabled, which agents may use it (empty means all), last indexed time, chunk count and indexing errors.
- **Search preview:** type a question and see the chunks the AI would get, with scores. This is how admins debug "why did it answer that".
- **Learning from humans** (LibreDesk's FAQ mining):
  - When a human resolves a conversation, an LLM extracts reusable Q&A pairs from it. Pairs that duplicate existing snippets (cosine similarity ≥ 0.88) are dropped. The rest land in a *Suggestions* queue to approve, edit or reject.
  - Handoffs for "I don't know" reasons are grouped as **knowledge gaps**.

### How it works

| Piece | Design |
|---|---|
| **Embedding providers** | `ai_providers` gains an embeddings capability through the OpenAI-compatible `/v1/embeddings` shape, which covers OpenAI (`text-embedding-3-small`, with an optional `dimensions`), Voyage AI (Anthropic's recommended partner; Claude has no embeddings endpoint), Ollama (`nomic-embed-text`, fully local), Gemini and OpenRouter. General settings pick the embedding provider, model and dimensions. |
| **Storage** | `knowledge_items` is a PocketBase collection. Chunks live in a raw SQLite table `pd_knowledge_chunks` (item, seq, text, heading path, `embedding BLOB` of little-endian float32, dims, model), created by migration and kept off the REST API. |
| **Chunking** | Markdown- and heading-aware, about 400 tokens with 15% overlap. Each chunk is prefixed with "Title › Heading" so it stands alone. PDF and DOCX are converted to text first. |
| **Indexing** | A job `knowledge_index` per item (deduped on the item id) runs on create and update. The fingerprint is sha256 of content, model and dims, so unchanged items are skipped. A cron job reconciles failed items and re-crawls URLs. Changing the model re-embeds everything. |
| **Search** | **Hybrid:** an in-memory brute-force cosine index, loaded at start as in LibreDesk (about 6 KB per chunk at 1536 dims, so 10k chunks is about 60 MB), plus SQLite **FTS5** keyword search (BM25). The two are merged with reciprocal-rank fusion. Keywords catch SKUs, order formats and product names that embeddings miss. |
| **Agent use** | The tool `search_knowledge_base(query)` returns the top 5 chunks with item titles. An optional per-agent **auto-retrieve** setting adds the top chunks for the customer's latest message to the first LLM call, saving one round trip. The prompt tells the agent to answer only from knowledge and tools, and to hand off when nothing matches. |
| **Logging** | Retrieved chunk ids and scores are saved in the run's steps, so the run timeline shows what the AI read. |

### Done when

- An admin adds a PDF and a snippet; the preview finds them.
- An agent answers a WhatsApp question from them, and the run log shows the chunks.
- Switching the embedding model re-indexes everything.
- With no knowledge match, the agent hands off.

## Phase 2: Human agent essentials

| Feature | Why |
|---|---|
| **Canned responses** | Typing `/` in the composer inserts saved replies with variables (`{{contact.name}}`). They can also run actions (tag, assign, resolve) as LibreDesk macros do. This is the most-used feature in any help desk. |
| **AI copilot** | Buttons that suggest a reply using the knowledge base, rewrite the tone (friendlier, shorter, more formal), translate, and summarize the conversation. The human always sends. |
| **Voice notes and images** | Customers' WhatsApp audio is transcribed (an OpenAI-compatible `/audio/transcriptions`, such as Whisper or Groq) and shown in the thread and to the AI. Images are passed to Claude's vision, so the AI can read screenshots and photos. |
| **Notifications** | Sound and browser notifications for new messages, assignments and handoffs, plus web push so the PWA alerts on phones. |
| **Search** | Full-text search over messages, contacts and phone numbers (FTS5), from a command palette (Ctrl+K). |
| **Snooze** | Hide a conversation until a time, then reopen it automatically. |
| **Mentions** | `@agent` in private notes notifies that person. |
| **Contact data** | Custom attributes (plan, customer id, city) usable in rules and AI context. CSV import and export. Merging duplicate contacts. |

## Phase 3: WhatsApp depth and outbound

| Feature | Why |
|---|---|
| **Interactive messages** | Reply buttons and lists from the composer, from rules, and as an AI tool (`send_choices`). Button replies arrive as normal messages that rules can match. |
| **Reactions, quoting and typing** | Show and send reactions, show quoted replies, and send the typing indicator while the AI works. |
| **Template builder** | Create and submit templates (header media, variables, buttons) and see their approval status. The client already has `SubmitTemplate`, `EditTemplate` and `DeleteTemplate`. |
| **Broadcasts** | A template plus an audience (tag, attribute or CSV) plus a schedule. Sends are paced to stay under rate limits and show sent, delivered, read and failed counts. Opt-out keywords (STOP) are honoured, and an opted-out list blocks marketing sends. |
| **CSAT** | After resolution, a 1–5 rating sent as buttons, with an optional comment. It also serves as a rule trigger and a report metric. |
| **Ad referrals** | Stores the click-to-WhatsApp ad data (`referral`) on the conversation for rules and reports. |
| **Later** | WhatsApp Flows (forms) and catalog messages. |

## Phase 4: Operations and reporting

| Feature | Why |
|---|---|
| **Business hours** | A weekly schedule plus holidays. It works as a rule condition ("outside hours") and enables an away reply. |
| **Auto-assignment** | Round robin among available agents, with a per-agent cap on open chats. |
| **SLA** | First-response and resolution targets, a breach countdown in the list, and a rule trigger on breach. |
| **Reports** | Volume, first response and resolution times, AI resolution rate (resolved without a human), handoff reasons, CSAT, agent stats, and AI token cost per agent and day (from a model price table). CSV export. |
| **Integrations** | Outgoing webhooks (signed with HMAC, one subscription per event) and API tokens for external systems: CRM sync, n8n, Zapier. |
| **Rules v2** | Wait or delay steps, if/else branches, actions to send a template or call a webhook, and a scheduled (cron) trigger. |
| **Security** | PocketBase's built-in MFA (OTP) and OAuth2 sign-in (Google, Microsoft) switched on in settings, an activity log of admin changes, and a data-retention job. |
| **Translations (i18n)** | Strings are already kept in one place; this adds a language switch and a first translation. |

## Phase 5: More channels

Instagram DMs and Messenger use the same Meta Graph webhook and send API as WhatsApp, so they are the cheapest next channels. After them: a web chat widget, Telegram, then email.

## Decided order (2026-12-07)

1. **Phase 1, milestone K1** (done 2026-12-07):
   - knowledge snippets (Markdown) with an OpenAI-compatible embeddings adapter (OpenAI, Voyage, Ollama, Gemini, OpenRouter);
   - hybrid search (vectors + FTS5);
   - the `search_knowledge_base` tool with optional auto-retrieve;
   - the search preview and chunks in the run log.
2. **Phase 2 (agent essentials)** (done 2026-12-07):
   - saved replies with `/`, variables and follow-up tags and status;
   - the AI copilot (suggest with the knowledge base, rewrite, translate, summarize);
   - voice note transcription through an OpenAI-compatible `/audio/transcriptions` API, and photos for agents with `see_images`;
   - sound, tab-title and browser notifications.
   Web push for phones, search, snooze, mentions and contact data remain in Phase 2 for later.
3. **Later, as needed:** the other knowledge sources (files, web pages, FAQ mining and knowledge gaps), and then Phases 3–5.

Each item ships like v1 milestones: migration, Go tests, UI, svelte-check, then a commit, with CI and the Docker smoke test on push.
