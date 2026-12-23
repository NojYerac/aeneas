ARG GO_VERSION=1.27.5
# ── build stage ───────────────────────────────────────────────────────────────
FROM golang:${GO_VERSION}-alpine AS builder

WORKDIR /src

# Cache module downloads separately from source compilation.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build \
    -ldflags="-s -w \
      -X github.com/nojyerac/go-lib/version.semVer=$(cat VERSION 2>/dev/null || echo 0.0.0) \
      -X github.com/nojyerac/go-lib/version.gitSHA=$(git rev-list -1 HEAD 2>/dev/null || echo unknown)" \
    -o /out/aeneas \
    ./cmd/aeneas

# The config loader needs its directory to exist, even with no files in it.
RUN mkdir /out/config

# ── runtime stage ─────────────────────────────────────────────────────────────
FROM scratch

COPY --from=builder /out/aeneas /aeneas
# Empty by default; config.* files mounted here are loaded. Env vars take precedence.
COPY --from=builder /out/config /config

# Default: no-TLS, port 8080.  Override at runtime via env vars.
ENV AENEAS_CONFIG_DIR=/config \
    AENEAS_NO_TLS=true \
    AENEAS_PORT=8080 \
    AENEAS_LOG_LEVEL=info \
    AENEAS_EXPORTER_TYPE=noop \
    AENEAS_HEALTHCHECK_CHECK_INTERVAL=30s

EXPOSE 8080

ENTRYPOINT ["/aeneas"]
