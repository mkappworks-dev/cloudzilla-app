FROM golang:1.27-alpine AS builder

# libstdc++ and libgcc: the Tailwind CLI's musl build links them dynamically
RUN apk add --no-cache make curl libstdc++ libgcc

WORKDIR /app
COPY . .

# The musl builds, since this stage runs on Alpine.
RUN ARCH=$(uname -m) && \
    if [ "$ARCH" = "aarch64" ]; then \
      TW=tailwindcss-linux-arm64-musl; SHA=564dad3028c029b0c69042c66a7a79873ed7289b73fcb7b37973fbf79cb9a32f; \
    else \
      TW=tailwindcss-linux-x64-musl; SHA=bb050edd13f15006d872a9bb1772b908618a8df6806d30bf095cba26a09e640b; \
    fi && \
    mkdir -p bin cmd/server/frontend/static && \
    curl -sLf "https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/${TW}" \
      -o bin/tailwindcss && \
    echo "${SHA}  bin/tailwindcss" | sha256sum -c - && \
    chmod +x bin/tailwindcss && \
    bin/tailwindcss -i tailwind/input.css -o cmd/server/frontend/static/main.css --minify

RUN curl -sLf https://cdn.jsdelivr.net/npm/mermaid@12.0.0/dist/mermaid.min.js \
      -o cmd/server/frontend/static/mermaid.min.js && \
    echo "28fca7ae6ebc7ed7bb63bde63136a74bfef14f296a57e403657eeb8b32836073  cmd/server/frontend/static/mermaid.min.js" | sha256sum -c - && \
    curl -sLf https://unpkg.com/htmx.org@4.0.2/dist/htmx.min.js \
      -o cmd/server/frontend/htmx.min.js && \
    echo "fd25ba3fe5e44768756f23862a6daa4f928192199a121e825e882e719bc8aabd  cmd/server/frontend/htmx.min.js" | sha256sum -c -

# Declared here, not at the top: a new VERSION re-runs every RUN after the ARG.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=${VERSION}" -o dist/cloudzilla ./cmd/server/. && \
    CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=${VERSION}" -o dist/cz-admin ./cmd/cz-admin/.

FROM alpine:3.25

# ca-certificates: needed for Google OAuth outbound HTTPS
# tzdata: correct timestamps in commits/issues/PRs
# postgresql18-client: pg_dump and pg_restore for `cz-admin backup` and `restore`; its major must be at least the server's (compose runs postgres:18)
RUN apk add --no-cache ca-certificates tzdata postgresql18-client

WORKDIR /app
COPY --from=builder /app/dist/cloudzilla     /app/cloudzilla
COPY --from=builder /app/dist/cz-admin /app/cz-admin

# The server parses untrusted packs, archives and YAML, so it runs unprivileged. A fixed UID lets an upgrade chown an
# existing root-owned volume to it (docs/deployment.md); a new named volume copies /data's ownership from the image.
RUN addgroup -g 1000 -S cloudzilla && adduser -u 1000 -S -G cloudzilla -H -h /data cloudzilla && \
    mkdir -p /data/git-repos /data/storage && chown -R cloudzilla:cloudzilla /data
ENV CZ_STORAGE_LOCAL_ROOT=/data/storage

EXPOSE 8080 2222

# Liveness, not readiness: a restart fixes neither a database outage nor a pending migration.
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -q -Y off -O /dev/null "http://127.0.0.1:${CZ_SERVER_PORT:-8080}/healthz" || exit 1

USER cloudzilla:cloudzilla
ENTRYPOINT ["/app/cloudzilla"]
