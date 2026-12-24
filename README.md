<p align="center">
  <img src="frontend/static/icon.svg" alt="Budgestify logo" width="112" height="112">
</p>

<h1 align="center">Budgestify</h1>

<p align="center">
  A self-hosted budget app for households: shared and personal money in one place,<br>
  what is left to live this month, who owes whom, and your investments.
</p>

<p align="center">
  <a href="https://github.com/Rombond/budgestify/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Rombond/budgestify/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="AGPL-3.0 license" src="https://img.shields.io/badge/license-AGPL--3.0-blue"></a>
  <img alt="Status: alpha" src="https://img.shields.io/badge/status-alpha-orange">
</p>

> [!WARNING]
> **Alpha.** Budgestify is used every day by its author, and still changes quickly. Databases are upgraded from one
> version to the next, never back: keep copies (see [self-hosting](docs/self-hosting.md#back-up-and-restore)).

Budgestify is a single Go binary with the web app built in, plus native iOS and Android apps later. It is made for
people who share part of their money: a couple, a flat share, or friends on a trip. Each person keeps private accounts,
the household shares joint accounts and common expenses, and Budgestify tells everyone what is left to live this month
once the recurring charges are counted.

## Features

Legend: ✅ done · 🚧 in progress · 📅 planned for 1.0

- ✅ **Households and members**: one person can belong to several households (home, a trip with friends). Members join
  by invitation and accept it.
- ✅ **Accounts**: personal or joint, any currency, checking, savings, credit card, loan, investment, with the balance
  expected over the next weeks.
- ✅ **Transactions and transfers**: categories in an unlimited tree, tags, notes, search, transfers across currencies, and
  a full change history. Personal lines stay private; every line on a joint account is visible to the household, with a
  "personal charge" marker for what one member owes back.
- ✅ **Recurring charges and "left to live"**: rent, salaries, subscriptions with real periodicities, a monthly-equivalent
  view, your part of the shared costs, and scenarios ("what if one salary stops?").
- ✅ **Caps** per category, at any depth of the tree, with alerts.
- ✅ **Splitting**: equal, income-proportional, fixed shares or exact amounts; member balances and settlements.
- ✅ **Bank connections** through [Plaid](https://plaid.com) (bring your own keys), with categorisation rules and
  suggestions.
- ✅ **Investments**: positions, operations, prices, TFSA/RRSP/FHSA contribution room, net worth.
- ✅ **Reports and cashflow**: spending by category, planned vs actual, savings per member, net worth over time.
- ✅ **Sign-in**: local accounts and OpenID Connect (Authelia, Authentik, Keycloak…), closed registration with
  invitations.
- ✅ **Web app**: installable PWA, English and French, light and dark; alerts by Web Push, ntfy or Telegram.
- 📅 **PostgreSQL, CSV/OFX import, attachments, export.**
- 📅 **Native iOS and Android apps** with push notifications.

## Run it

Budgestify is not released yet. To try the current development build:

```sh
git clone https://github.com/Rombond/budgestify.git
cd budgestify
make dev        # backend on 127.0.0.1:8080, web on http://localhost:5173
```

Requires Go (see `backend/go.mod`) and Node 24. The first person to open the app creates the admin account.

To run it on a server, with HTTPS, banks, upgrades and backups: **[docs/self-hosting.md](docs/self-hosting.md)**. Every
setting: **[docs/configuration.md](docs/configuration.md)**.

## Tech

Go (chi, oapi-codegen, SQLite) · SvelteKit + shadcn-svelte · OpenAPI 3.1 as the single source of truth for the server
and every client · money stored as integer minor units ([ADR 0001](docs/adr/0001-money-as-integer-minor-units.md)).

Architecture decisions live in [`docs/adr/`](docs/adr), the domain vocabulary in [`GLOSSARY.md`](GLOSSARY.md).

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md). To correct a text or add a language, no code is needed: see
[locales/README.md](locales/README.md). Please report vulnerabilities privately, as described in
[SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0](LICENSE). If you run a modified Budgestify as a service for others, you must
share your changes with them.
