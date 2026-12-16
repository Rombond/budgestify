#!/bin/sh
# Serves the built web app from the real binary, on a new database. Expects `npm run build` (make test-e2e does it).
set -e
cd "$(dirname "$0")/../../backend"
data=$(mktemp -d)
cp -R ../frontend/build/. internal/web/dist/
go build -o "$data/budgestify" ./cmd/budgestify
exec env BUDGESTIFY_ADDR="127.0.0.1:$PORT" BUDGESTIFY_DATABASE_URL="sqlite:$data/e2e.db" BUDGESTIFY_ENV_FILE="$data/none" \
	BUDGESTIFY_CONNECTOR=fake BUDGESTIFY_PRICES=fake BUDGESTIFY_FX_FETCH=off BUDGESTIFY_TIMEZONE=America/Toronto \
	"$data/budgestify"
