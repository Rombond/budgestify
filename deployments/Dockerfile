# Build from the repository root: docker build -f deployments/Dockerfile .
# The base images are pinned: to update one, put the digest that
# `docker buildx imagetools inspect <image:tag> --format '{{.Manifest.Digest}}'` prints.

# 1) build the SvelteKit SPA (same on every architecture, so always built natively)
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS frontend
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
# the web app reads the translation files from ../locales
COPY locales/ /app/locales/
RUN npm run build

# 2) build the Go binary with the SPA embedded (pure Go, no CGO), cross-compiled for the target
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS backend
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
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=backend /budgestify /budgestify
COPY --from=backend --chown=65532:65532 /data-empty /data
# settings come from the environment (compose env_file); an optional /data/.env is read too
ENV BUDGESTIFY_ADDR=:8080 BUDGESTIFY_DATABASE_URL=sqlite:/data/budgestify.db BUDGESTIFY_ENV_FILE=/data/.env
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/budgestify", "healthcheck"]
ENTRYPOINT ["/budgestify"]
