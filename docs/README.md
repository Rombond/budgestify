# Documentation

## Run Budgestify

- [Self-hosting](self-hosting.md): install, HTTPS, banks, upgrade, back up and restore, locked out
- [Configuration](configuration.md): every setting

## Work on Budgestify

- [Contributing](../CONTRIBUTING.md): setup, layout, rules, checks, translations
- [Glossary](../GLOSSARY.md): the words used in code, API, UI and docs
- [API](../api/openapi.yaml): the OpenAPI description of the server
- [iPhone and iPad app](../ios/README.md), [Android app](../android/README.md)

## Architecture decisions

| | Decision |
| --- | --- |
| [0001](adr/0001-money-as-integer-minor-units.md) | Money as integer minor units |
| [0002](adr/0002-decimal-library.md) | shopspring/decimal for exact decimals |
| [0003](adr/0003-sessions-and-csrf.md) | Server-side sessions, Origin-checked CSRF defence |
| [0004](adr/0004-ledger-visibility.md) | Ledger visibility and ownership |
| [0005](adr/0005-recurring-charges-and-due-items.md) | Recurring charges and Due items |
| [0006](adr/0006-budget-caps-left-to-live-scenarios.md) | Caps, Left to live and Scenarios |
| [0007](adr/0007-web-push-alerts.md) | Web Push alerts |
| [0008](adr/0008-plaid-connector.md) | Plaid connector and Bank connections |
| [0009](adr/0009-notification-channels.md) | Notification channels and Push relay |
| [0010](adr/0010-scenario-what-if.md) | Scenario what-if comparison |
| [0011](adr/0011-categorisation-rules-and-transfer-detection.md) | Categorisation rules and Transfer detection |
| [0012](adr/0012-exchange-rates.md) | Exchange rates and conversion into the Reference currency |
| [0013](adr/0013-sharing.md) | Sharing: Split rules, Member balances, Settlements, Trips |
| [0014](adr/0014-portfolio-and-net-worth.md) | Portfolio, Contribution room and Net worth |
| [0015](adr/0015-reports.md) | Reports |
| [0016](adr/0016-category-suggestions-merchants-and-runs.md) | Category suggestions, Merchants and Categorisation runs |
| [0017](adr/0017-plaid-investments-holdings.md) | Plaid Investments: Holdings snapshots |
| [0018](adr/0018-bank-balance-and-anchoring.md) | Bank balance, anchoring and Drift |
| [0019](adr/0019-holding-detail-and-price-history.md) | Holding detail, Price history and Canadian symbols |
| [0020](adr/0020-household-time-zone.md) | Household time zone |
| [0021](adr/0021-automatic-sorting.md) | Automatic sorting, and one bank account seen by two Members |
| [0022](adr/0022-description-model.md) | A small model reads the descriptions |
| [0023](adr/0023-app-sessions.md) | App sessions: a token per device for native apps |
| [0024](adr/0024-entries-sent-twice.md) | An entry sent twice is recorded once |
| [0026](adr/0026-gain-history.md) | The gain over time starts when its cost is kept |
| [0027](adr/0027-reported-operations.md) | What a bank reports of an investment Account's past |
