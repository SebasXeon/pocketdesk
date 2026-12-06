.PHONY: web dev build test check

web:
	pnpm -C web install
	pnpm -C web build

dev:
	go run ./cmd/pocketdesk serve

build: web
	go build -tags embedui -o pocketdesk ./cmd/pocketdesk

test:
	go vet ./...
	go test -race ./...

check: test
	pnpm -C web check
