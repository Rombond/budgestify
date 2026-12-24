<p align="center">
  <img src="frontend/static/icon.svg" alt="Budgestify logo" width="112" height="112">
</p>

<h1 align="center">Budgestify</h1>

<p align="center">
  The self-hosted budget app for people who share part of their money.<br>
  What is left to live this month, who owes whom, and what you own, on your own server.
</p>

<p align="center">
  <a href="https://github.com/Rombond/budgestify/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Rombond/budgestify/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="AGPL-3.0 license" src="https://img.shields.io/badge/license-AGPL--3.0-blue"></a>
  <img alt="Status: alpha" src="https://img.shields.io/badge/status-alpha-orange">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.webp"><img alt="The home page: left to live this month, and where the money goes" src="docs/images/home-light.webp" width="860"></picture>
</p>

<p align="center">
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/transactions-dark.webp"><img alt="Transactions" src="docs/images/transactions-light.webp" width="200"></picture>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/budget-dark.webp"><img alt="Budget and Caps" src="docs/images/budget-light.webp" width="200"></picture>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/recurring-dark.webp"><img alt="Recurring charges" src="docs/images/recurring-light.webp" width="200"></picture>
  <picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/net-worth-dark.webp"><img alt="Net worth" src="docs/images/net-worth-light.webp" width="200"></picture>
</p>

<p align="center"><sub>The web app, on a computer and on a phone. Every name and amount is invented.</sub></p>

A couple, a flat share, friends on a trip: each person keeps their own accounts private, and the household shares the
joint accounts and the common expenses. Budgestify counts the recurring charges, splits what is shared, and tells
everyone what they can still spend this month.

It is one Go binary with the web app built in and a SQLite database: one container, one directory to back up.

> [!WARNING]
> **Alpha.** Budgestify is used every day by its author, and still changes quickly. Databases are upgraded from one
> version to the next, never back: [keep copies](docs/self-hosting.md#back-up-and-restore).

## Features

**Every day**

- **Left to live**: income, minus recurring charges, minus what is already spent. Yours alone, and your part of each
  household.
- **Recurring charges**: rent, pay and subscriptions with their real periodicity, suggested from your transactions.
- **Caps** on any category, with alerts, in a category tree as deep as you like.
- **Cashflow and reports**: where the money goes, planned vs actual, savings.
- **Scenarios**: "what if one salary stops?", without touching real data.

**Together**

- **Households and trips**: belong to several, invite members, add guests without an account to a trip.
- **Privacy by default**: personal lines stay private; the household sees what is shared and the joint accounts.
- **Splitting**: equal, by income, fixed shares or exact amounts, with balances and settlements.

**Accounts and wealth**

- **Bank sync** through [Plaid](https://plaid.com), with your own keys, or everything by hand.
- **Automatic sorting**: rules and suggestions computed on your server, and every run can be undone.
- **Investments and net worth**: holdings, prices, history, and Canadian contribution room (TFSA, RRSP, FHSA).
- **Several currencies**, with daily rates from the Bank of Canada and the European Central Bank.

**Your server**

- **Sign-in** with local accounts or OpenID Connect (Authelia, Authentik, Keycloak…). Registration is by invitation.
- **Alerts** by Web Push, ntfy or Telegram.
- **English and French**, light and dark. [Add your language](CONTRIBUTING.md#translations) without writing code.

## Apps

| | Status |
| --- | --- |
| **Web** | Available, and installable on a phone or a computer (PWA) |
| **iPhone and iPad** | In development. Built from source with Xcode, not on the App Store: [ios/](ios/README.md) |
| **Android** | In development: [android/](android/README.md) |

Planned for 1.0: PostgreSQL, CSV and OFX import, attachments and export.

## Quick start

No image is published yet: build it from the repository, with Docker.

```sh
git clone https://github.com/Rombond/budgestify.git
cd budgestify
make build
docker run -d --name budgestify -p 127.0.0.1:8080:8080 -v budgestify:/data budgestify:dev
```

Open <http://localhost:8080>. **The first person to register becomes the admin.**

For a real server, with HTTPS, banks, upgrades and backups, follow **[Self-hosting](docs/self-hosting.md)**.

## Documentation

- [Self-hosting](docs/self-hosting.md): install, HTTPS, banks, upgrade, back up and restore
- [Configuration](docs/configuration.md): every setting
- [Architecture decisions](docs/README.md#architecture-decisions): why it is built this way
- [Glossary](GLOSSARY.md): the words used in the app and in the code

## Contributing

Bug reports, ideas, translations and pull requests are welcome: start with [CONTRIBUTING.md](CONTRIBUTING.md). Please
report security problems privately, as described in [SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0](LICENSE). You may use, change and share Budgestify; if you let others use a
modified version over a network, you must offer them its source code.
