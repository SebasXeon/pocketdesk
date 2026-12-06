# PocketDesk

A small help desk for WhatsApp, with AI agents and automations.

- **WhatsApp:** Meta Cloud API webhooks in, replies out, contacts, conversations and an agent inbox. Contacts can be identified by phone number or by a business-scoped user ID (BSUID).
- **AI automations:** agents with tools, run logs, guardrails and human handoff, started by automation rules.

PocketDesk is one Go binary built on [PocketBase](https://pocketbase.io) (SQLite), with a SvelteKit + shadcn-svelte frontend. It runs on a single node.

See [docs/plan.md](docs/plan.md) for the design.

## Status

Early development. Not ready for production.

## Development

Requirements: Go 1.27.3, Node 24, pnpm 10.33.2.

```sh
pnpm -C web install
pnpm -C web build                         # SPA into web/build
go run ./cmd/pocketdesk serve             # API + UI on http://127.0.0.1:8090
pnpm -C web dev                           # optional: Vite dev server on :5173, proxied to :8090
```

Checks:

```sh
go vet ./...
go test -race ./...
pnpm -C web check
```

A release binary embeds the frontend: `go build -tags embedui -o pocketdesk ./cmd/pocketdesk` after `pnpm -C web build`. The `Makefile` wraps these commands.

## License

PocketDesk is licensed under the GNU Affero General Public License v3.0. See [LICENSE](LICENSE).

If you run a modified PocketDesk as a network service, the AGPL requires you to offer its source to the users of that service.

## Credits

PocketDesk is derived from [LibreDesk](https://github.com/abhinavxd/libredesk), Copyright the LibreDesk authors, licensed under the AGPL-3.0. Its WhatsApp client and webhook parsing, contact identity handling, automation rule model, AI tool design and frontend theme are adapted from LibreDesk. Files with ported code say so in their header.

PocketDesk is built on [PocketBase](https://github.com/pocketbase/pocketbase) (MIT).
