# Build from the repository root: docker build -f deployments/Dockerfile .

# 1) build the SvelteKit SPA (same on every architecture, so always built natively)
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
# the web app reads the translation files from ../locales
COPY locales/ /app/locales/
RUN npm run build

# 2) build the Go binary with the SPA embedded (pure Go, no CGO), cross-compiled for the target
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS backend
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend /app/frontend/build ./internal/web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X github.com/Rombond/budgestify/backend/internal/api.Version=${VERSION}" \
    -o /budgestify ./cmd/budgestify
RUN mkdir /data-empty

# 3) tiny runtime, non-root
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=backend /budgestify /budgestify
COPY --from=backend --chown=65532:65532 /data-empty /data
# settings come from the environment (compose env_file); an optional /data/.env is read too
ENV BUDGESTIFY_ADDR=:8080 BUDGESTIFY_DATABASE_URL=sqlite:/data/budgestify.db BUDGESTIFY_ENV_FILE=/data/.env
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/budgestify", "healthcheck"]
ENTRYPOINT ["/budgestify"]
