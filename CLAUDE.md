# Budgestify

Self-hosted household budget app: Go backend, SvelteKit web app (PWA), later native iOS and Android. License AGPL-3.0.

- `backend/` Go, see `backend/CLAUDE.md`. `frontend/` SvelteKit SPA, see `frontend/CLAUDE.md`. `locales/` messages shared by every client (English is the source). `deployments/` Dockerfile and compose. `docs/adr/` decisions. `dev/` throwaway spikes, never imported.
- `api/openapi.yaml` is the source of truth (spec-first). Change it, then `make generate`: Go server types and the TS client are regenerated, never hand-edited. CI fails on drift.
- `make dev | generate | lint | test | build`. CI runs the same checks plus a Docker build.
- `.env` at the root holds secrets (PLAID_*): never print, log or commit it.

## Rules
- Money is a 64-bit integer in minor units plus an ISO 4217 code, never a float (`docs/adr/0001-money-as-integer-minor-units.md`). All arithmetic goes through the one money module.
- The vocabulary of `GLOSSARY.md` is mandatory in code, API, UI and docs; do not use the terms in its "Avoid" column. A new domain term goes into the glossary first.
- TDD only at seams agreed with the owner; do not add speculative tests elsewhere.
- Conventional commits, small. Never push, tag or trigger CI without an explicit ask.
- Never add a Claude co-author line or a "Generated with" footer to commits, PRs or releases.
