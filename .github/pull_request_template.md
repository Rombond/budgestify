## What and why

<!-- What does this change, and why? Link the issue: "Closes #123". -->

## How it was tested

<!-- Commands run, screens checked (web, mobile), databases (SQLite / PostgreSQL). -->

## Checklist

- [ ] `make test` and `make lint` pass
- [ ] `make generate` run after API changes, generated files committed
- [ ] New user-facing text is in `locales/en/` (and `fr/`), not hard-coded
- [ ] `GLOSSARY.md` terms used; new domain terms added there first
- [ ] Money stays integer minor units through `internal/money`
- [ ] New migration added (never an applied one edited), portable SQL
- [ ] Tests never call real Plaid, Yahoo, FX or push services
