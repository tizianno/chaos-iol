# Multi-stage Dockerfile for chaos-iol
# Stage 1: Build static Go binary
FROM golang:1.25-alpine AS builder

WORKDIR /src

# Download dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build static binary. The version is reported by
# "chaos-iol version"; pass it with --build-arg VERSION=...
ARG VERSION=dev
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /app/chaos-iol \
    ./cmd/chaos-iol

# Stage 2: Minimal runtime image
FROM alpine:3.21

# Install CA certificates and create non-root user
RUN apk --no-cache add ca-certificates tzdata && \
    addgroup -g 10001 appgroup && \
    adduser -u 10001 -G appgroup -s /sbin/nologin -D -H appuser && \
    mkdir -p /tmp/chaos-iol && \
    chown -R appuser:appgroup /tmp/chaos-iol

WORKDIR /app
COPY --from=builder /app/chaos-iol /app/chaos-iol

USER appuser:appgroup

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["/app/chaos-iol"]
CMD ["serve"]
