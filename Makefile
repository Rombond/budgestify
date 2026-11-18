.PHONY: dev dev-backend dev-frontend build test lint generate

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
OPENAPI_TS := npx -y openapi-typescript@7.13.0

# Backend on :8080, Vite on :5173 proxying /api to it. Ctrl-C stops both.
dev:
	$(MAKE) -j2 dev-backend dev-frontend

dev-backend:
	cd backend && BUDGESTIFY_ENV_FILE=../.env BUDGESTIFY_DATABASE_URL=sqlite:../data/budgestify.db go run ./cmd/budgestify

dev-frontend:
	cd frontend && npm run dev

# api/openapi.yaml is the source of truth: Go server types and the TS client are generated from it.
generate:
	cd backend && go generate ./...
	cd frontend && $(OPENAPI_TS) ../api/openapi.yaml -o src/lib/api/schema.d.ts

test:
	cd backend && go test -race -count=1 ./...
	cd frontend && npm run check && npm run check:i18n

lint:
	cd backend && test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	cd backend && go vet ./...
	cd backend && $(GOLANGCI_LINT) run ./...
	cd frontend && npm run lint

build:
	docker build -f deployments/Dockerfile -t budgestify:dev .
