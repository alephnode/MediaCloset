# Build stage
FROM golang:1.27.4-alpine AS builder

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Version reported by /health. Pass --build-arg VERSION=...; otherwise Railway's
# commit SHA is used (Railway only exposes it to builds that declare the ARG).
ARG VERSION=dev
ARG RAILWAY_GIT_COMMIT_SHA

# Static binary: distroless/static has no libc.
RUN if [ "$VERSION" = "dev" ] && [ -n "$RAILWAY_GIT_COMMIT_SHA" ]; then VERSION="$RAILWAY_GIT_COMMIT_SHA"; fi && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/server ./cmd/server

# Runtime stage: no shell or package manager; includes CA certs and runs as
# the nonroot user (uid 65532).
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/server /server

# Expose port (Railway will set PORT env var)
EXPOSE 8080

USER nonroot:nonroot

ENTRYPOINT ["/server"]
