# Build Stage
FROM golang:1.22-alpine AS builder

# Set crucial environment flags ensuring the binary has 0 host dependencies
ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64

WORKDIR /app

# Dependency resolution
COPY go.mod go.sum* ./
RUN go mod download

# Source Injection & Compilation
COPY . .
RUN go build -ldflags="-w -s" -o watchdog ./cmd/ads-agent

# Production Stage (Ultra-lite container ~15-20MB)
FROM alpine:latest

# TLS Handshake Certificates required for Meta/Telegram APIs
RUN apk --no-cache add ca-certificates tzdata

WORKDIR /root/
COPY --from=builder /app/watchdog .
COPY config.yaml .

# Standardizing runtime
CMD ["./watchdog"]
