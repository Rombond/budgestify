# Translating Budgestify

Every text of the web app and of the mobile apps is in this folder. You do not need to know how to code: the files are edited
as text, on GitHub if you like, and no code changes for a new language.

| File | What it holds |
|---|---|
| `languages.json` | the languages people can choose |
| `<code>/web.json` | the web app, and the texts the mobile apps share with it |
| `<code>/app.json` | what only the iOS app says, or says otherwise |
| `<code>/mobile.json` | what only the Android app says (keys start with `m.`) |

English (`en`) is the source: it decides which texts exist.

## Correct a text

Find it in the files of `<code>/`, change what is on the right of the `:`, and open a pull request against `develop`.

## Add a language

1. Add a line to `languages.json`: its `code` (`es`, or `pt-BR` when the region matters), its `name` in that language, and its
   `tag`, the code with a usual region (`es-ES`).
2. Create `<code>/web.json`, `<code>/app.json` and `<code>/mobile.json`. Start small if you want, even with `{}`: a text you leave out is shown in English.
3. Open a pull request against `develop`. The web app then offers the language in its menu, and Android in the settings of the app; for iOS, a maintainer with Xcode
   runs `make generate-ios`.

## Rules

- Never change the key, on the left of the `:`. Leave a text out rather than empty.
- Keep what is between braces as it is: `{name}` is replaced by a name. You can move it in the sentence.
- Some texts change with a number. Translate only the words inside the inner braces, and use the forms your language needs
  (`one`, `few`, `many`, `other`…, [listed here](https://www.unicode.org/cldr/charts/latest/supplemental/language_plural_rules.html)); `other` is always needed and `#` is the number:
  `{count, plural, one {# day ago} other {# days ago}}`. With `select`, keep the words before the braces: the app chooses with them.
- Do not write dates, amounts or currencies yourself: the app writes them the way of the language.
- Use one word for one thing. [`GLOSSARY.md`](../GLOSSARY.md) says what Household, Cap, Due item or Left to live mean. Choose your word
  for each and keep it everywhere.
- Keys starting with `Siri.` are sentences said to Siri, separated by `;`: as many as people would say, each with `{app}`.
- Speak to one person, simply. French says "tu". Keep buttons short: phones are narrow.

## Check

GitHub checks every pull request: valid files, known keys, the same names between braces as English. On your computer, with Node:

```sh
cd frontend && npm ci
npm run check:i18n                # what is wrong, and how much is not translated yet
npm run check:i18n -- --missing   # the texts still to translate, ready to copy; "-- de" for one language
```

## Not here yet

The server writes a few texts itself, in English and French only: the alerts sent to ntfy, Telegram and the mobile apps
(`backend/internal/notify/messages.go`, `deployments/push-relay-budgestify.yaml`). In another language they are in English.
The Android app also guesses the icon of a category you named yourself from French and English words (`Looks.kt`).
