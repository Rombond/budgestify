# Contributing to Budgestify

Thanks for helping. Bug reports, ideas, translations, documentation and code are all welcome.

- **Bugs and ideas**: open an [issue](https://github.com/Rombond/budgestify/issues/new/choose). Remove account numbers,
  tokens and real amounts from what you paste.
- **Security problems**: never in a public issue, see [SECURITY.md](SECURITY.md).
- **Translations**: no code needed, see [Translations](#translations).
- **Anything bigger than a bug fix**: open an issue first, so we agree on the approach before you spend time on it.

By contributing you agree that your work is released under the [AGPL-3.0](LICENSE), and you follow the
[code of conduct](CODE_OF_CONDUCT.md).

## Development setup

You need Go (version in `backend/go.mod`), Node 24 and Make. Docker is only for `make build`.

```sh
(cd frontend && npm ci)
make dev        # server on 127.0.0.1:8080, web app on http://localhost:5173
```

The database is created in `data/`. No bank or key is needed. To start with invented data instead (a household, two
people, six months of transactions; in French):

```sh
python3 ios/Tools/demo/demo.py    # API on 127.0.0.1:8090, login camille, password demo-password
```

That one serves the API for the native apps; nothing is kept when it stops.

## Layout

| Path | Contents |
| --- | --- |
| `api/openapi.yaml` | The API, source of truth for the server and every client |
| `backend/` | Go server. Migrations in `backend/internal/store/migrations` |
| `frontend/` | SvelteKit web app, embedded in the server's binary |
| `ios/`, `android/` | Native apps |
| `locales/` | Every text, shared by all clients |
| `docs/` | Documentation, and the architecture decisions in `docs/adr/` |
| `design/` | Screens and design rules of the native apps |
| `deployments/` | Dockerfile and Compose files |
| `tools/categoriser/` | Builds the model behind category suggestions |

## Rules of the code

- **Money** is an integer in minor units with its currency, never a float
  ([ADR 0001](docs/adr/0001-money-as-integer-minor-units.md)). Arithmetic goes through `backend/internal/money`.
- **Words** come from the [glossary](GLOSSARY.md), in code, API, UI and docs. A new term goes there first.
- **The API spec comes first**: change `api/openapi.yaml`, run `make generate`, commit the result. Never edit generated
  files.
- **Migrations** are never edited once merged: add a new one, in SQL that SQLite and PostgreSQL both accept.
- **Texts** go in `locales/en/` (and `fr/` if you can), never in the code.
- **A lasting technical choice** gets a short record in `docs/adr/`.

## Tests and checks

```sh
make lint             # gofmt, go vet, golangci-lint, prettier, eslint
make test             # Go tests with the race detector, type checks, translations, web unit tests
make test-e2e         # a few journeys in Chrome against the real binary
make generate-check   # the generated code matches the spec
```

CI runs the same targets on pull requests, except those that only change documentation.

Tests go through public interfaces (a module's API, or HTTP through the real router), with literal expected values from
a worked example, not values recomputed the way the code does. They never call Plaid, a price provider or any other
real service.

## Pull requests

1. Branch from `develop`: `feat/<issue>-short-name` or `fix/<issue>-short-name`. `master` only receives releases.
2. Keep to one topic, and update `docs/` when behaviour changes.
3. Use [Conventional Commits](https://www.conventionalcommits.org): `feat(ledger): …`, `fix(web): …`, `docs: …`.
4. Open the pull request against `develop` and fill in the template.

## Translations

You do not need to write code, nor a Mac: every text of the web app and the native apps is in `locales/<lang>/`. The rules in full: [`locales/README.md`](locales/README.md).

- `web.json`: the web app, and most of the native apps. `app.json`: the iOS app only. `mobile.json`: the Android app only.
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
2. Create `locales/de/web.json`, `locales/de/app.json` and `locales/de/mobile.json`, each with `{}`.
3. `cd frontend && npm ci && npm run --silent check:i18n -- de` prints what is left to translate, in English. Copy
   the texts into these files and translate them, a few at a time if you like.
4. `npm run check:i18n` finds a broken message or a changed placeholder, and counts what is missing.

The web app and the Android app pick the language up by themselves. For the iOS app, a maintainer with Xcode runs `make generate-ios`; the
app then offers it in the iPhone's settings. The server still writes alerts and the names of the first Categories in
English or French only (`backend/internal/notify/messages.go`, `backend/internal/ledger/categories.go`): any other
language gets English there.
