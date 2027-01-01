# syntax=docker/dockerfile:1

# Build stage: compile a static binary. go.mod/go.sum are copied first so the
# dependency layer is cached until dependencies change.
FROM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/web ./cmd/web

# Runtime stage: only the binary, CA certificates for outbound TLS (SMTP, S3),
# and a non-root user. Templates and static assets are embedded in the binary.
FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 app

WORKDIR /app

COPY --from=builder /out/web /app/web

USER app

EXPOSE 8000

ENTRYPOINT ["/app/web"]
