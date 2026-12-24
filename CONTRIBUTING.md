# Contributing

Thanks for your interest in Budgestify. The project is pre-alpha, so the best contributions right now are bug reports,
ideas and small, focused pull requests.

## Before you start

- Read [`GLOSSARY.md`](GLOSSARY.md): the code, the API and the UI use its terms (Household, Member, Shared, Due item,
  Left to live…). New terms go into the glossary first.
- Read the decisions in [`docs/adr/`](docs/adr). Money is always an integer amount of minor units plus a currency code,
  never a float.
- For anything bigger than a bug fix, open an issue first so we can agree on the approach.

## Workflow

- Branch from `develop`, one branch per issue: `feat/<issue>-short-name` or `fix/<issue>-short-name`.
- Open the pull request against `develop`. `master` only receives releases.
- Use [Conventional Commits](https://www.conventionalcommits.org) (`feat(ledger): …`, `fix(web): …`).
- The OpenAPI spec in `api/openapi.yaml` comes first; run `make generate` after changing it.

## Checks

```sh
make generate-check   # generated code matches the spec
make lint             # gofmt, go vet, golangci-lint, prettier, eslint
make test             # go test -race, svelte-check, translation check
make build            # Docker image
```

CI runs the same targets on every pull request.

## Tests

Tests go through public interfaces (a module's API, or HTTP through the real router), with literal expected values from
a worked example, not values recomputed the way the code does.

## Translations

Correcting a text or adding a language needs no code: see [`locales/README.md`](locales/README.md). In the code, never write a
text people read: give it a key in `locales/en`, and a French one in `locales/fr`.
