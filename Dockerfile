# SPDX-License-Identifier: AGPL-3.0-or-later

# Frontend
FROM node:24-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# Binary with the frontend embedded. SQLite is pure Go, so no cgo.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
RUN CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags="-s -w" -o /pocketdesk ./cmd/pocketdesk

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 pocketdesk \
	&& mkdir /pb_data && chown pocketdesk /pb_data
COPY --from=build /pocketdesk /usr/local/bin/pocketdesk
USER pocketdesk
VOLUME /pb_data
EXPOSE 8090
ENTRYPOINT ["pocketdesk"]
CMD ["serve", "--http", "0.0.0.0:8090", "--dir", "/pb_data"]
