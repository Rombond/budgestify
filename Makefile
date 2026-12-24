.PHONY: dev dev-backend dev-frontend build test test-backend test-frontend test-e2e lint lint-backend lint-frontend generate generate-check generate-ios test-ios test-android lint-android build-android

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
OPENAPI_TS := npx -y openapi-typescript@7.13.0
GENERATED := backend/internal/api frontend/src/lib/api

# Backend on 127.0.0.1:8080, Vite on localhost:5173 (next free port if taken) proxying /api to it. Ctrl-C stops both.
dev:
	$(MAKE) -j2 dev-backend dev-frontend

dev-backend:
	cd backend && BUDGESTIFY_ADDR=127.0.0.1:8080 BUDGESTIFY_ENV_FILE=../.env BUDGESTIFY_DATABASE_URL=sqlite:../data/budgestify.db go run ./cmd/budgestify

dev-frontend:
	cd frontend && npm run dev

# api/openapi.yaml is the source of truth: Go server types and the TS client are generated from it.
generate:
	cd backend && go generate ./...
	cd frontend && $(OPENAPI_TS) ../api/openapi.yaml -o src/lib/api/schema.d.ts

# The iOS app's client, texts and currency table (needs Xcode, so apart from `generate`): run it after changing api/ or locales/.
IOS_TOOLS := ios/Tools/.build/release
IOS_KIT := ios/Packages/BudgestifyKit/Sources
generate-ios:
	swift build --package-path ios/Tools -c release --product swift-openapi-generator
	swift build --package-path ios/Tools -c release
	$(IOS_TOOLS)/prepare-spec api/openapi.yaml ios/Tools/.build/openapi.yaml
	$(IOS_TOOLS)/swift-openapi-generator generate ios/Tools/.build/openapi.yaml --config ios/Tools/openapi-generator-config.yaml \
		--output-directory $(IOS_KIT)/BudgestifyAPI/Generated
	$(IOS_TOOLS)/string-catalog locales frontend/src/lib/api/currency-digits.json ios/Shared $(IOS_KIT)/BudgestifyValues/CurrencyDigits.swift

# Money, session and offline entries: no simulator needed.
test-ios:
	swift test --package-path ios/Packages/BudgestifyKit

# CI: fails if the generated code differs from what is committed, new untracked files included.
generate-check: generate
	@test -z "$$(git status --porcelain -- $(GENERATED))" || (git status --porcelain -- $(GENERATED); git diff -- $(GENERATED); exit 1)

test: test-backend test-frontend

# PKGS: the packages to test, from backend/ (CI splits them over several jobs)
PKGS ?= ./...
test-backend:
	cd backend && go test -timeout 30m -race -count=1 $(PKGS)

test-frontend:
	cd frontend && npm run check && npm run check:i18n && npm test

# A few journeys in Chrome against the real binary (fake bank and prices, temporary database).
test-e2e:
	cd frontend && npm run build && npm run test:e2e

lint: lint-backend lint-frontend

lint-backend:
	cd backend && test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	cd backend && go vet ./...
	cd backend && $(GOLANGCI_LINT) run ./...

lint-frontend:
	cd frontend && npm run lint

build:
	docker build -f deployments/Dockerfile -t budgestify:dev .

# The Android app, apart from the targets above: it needs a JDK and the Android SDK (android/README.md).
test-android:
	cd android && ./gradlew :client:test

lint-android:
	cd android && ./gradlew :app:lintDebug

build-android:
	cd android && ./gradlew :app:assembleRelease
