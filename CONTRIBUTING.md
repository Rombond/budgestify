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

You do not need to write code, nor a Mac: every text of the web app and the native apps is in `locales/<lang>/`.

- `web.json`: the web app, and most of the native apps. `app.json`: the native apps only.
- English is the source. A text that is not translated yet shows in English, so an incomplete language is welcome.
- Texts use [ICU MessageFormat](https://unicode-org.github.io/icu/userguide/format_parse/messages/). Keep what is
  in braces as it is (`{name}`), move it where your language needs it, and use the plural forms your language has:
  `{count, plural, one {# day} few {# days} other {# days}}`.
- Keys starting with `Siri.` are sentences said to Siri, separated by `;`. Write as many as people would say, each with `{app}`, the name of the
  app.
- The words of the domain are in `GLOSSARY.md`: pick one translation for each and keep it everywhere.

**To correct a text**, change it in its file and open a pull request.

**To add a language** (German here):

1. Add a line to `locales/languages.json`: `{ "code": "de", "name": "Deutsch", "tag": "de-DE" }`.
2. Create `locales/de/web.json` and `locales/de/app.json`, each with `{}`.
3. `cd frontend && npm ci && npm run --silent check:i18n -- de` prints what is left to translate, in English. Copy
   the texts into the two files and translate them, a few at a time if you like.
4. `npm run check:i18n` finds a broken message or a changed placeholder, and counts what is missing.

The web app picks the language up by itself. For the iOS app, a maintainer with Xcode runs `make generate-ios`; the
app then offers it in the iPhone's settings. The server still writes alerts and the names of the first Categories in
English or French only (`backend/internal/notify/messages.go`, `backend/internal/ledger/categories.go`): any other
language gets English there.
